/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package modeldev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/containers/image/v5/copy"
	"github.com/containers/image/v5/signature"
	"github.com/containers/image/v5/transports/alltransports"
	"github.com/containers/image/v5/types"
	reference "github.com/docker/distribution/reference"
	aniharbor "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/harbor"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	aniresource "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/resource"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	digest "github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"sigs.k8s.io/yaml"
)

type ModelDevImagePlan struct {
	Authority, Project string
	Images             map[string]anishared.ModelDevImage
}

func CheckModelDevOfflineImages(indexBytes []byte, plan *ModelDevImagePlan) error {
	var index ocispec.Index
	if err := json.Unmarshal(indexBytes, &index); err != nil {
		return fmt.Errorf("invalid offline image index")
	}
	entries := map[string]string{}
	for _, item := range index.Manifests {
		entries[item.Annotations[ocispec.AnnotationRefName]] = item.Digest.String()
	}
	for key, item := range plan.Images {
		if entries[item.Source+"-amd64"] == "" {
			return fmt.Errorf("offline image for ModelDev %s is missing", key)
		}
	}
	return nil
}

func ReadModelDevImagePlan(rt connector.Runtime, harborURL ...string) (*ModelDevImagePlan, error) {
	authority, project, err := aniresource.ReadResourceImageProject(rt, harborURL...)
	if err != nil {
		return nil, err
	}
	values, err := ModelDevChartValues(rt)
	if err != nil {
		return nil, err
	}
	raw, err := yaml.Marshal(values)
	if err != nil {
		return nil, err
	}
	var site struct {
		Images        struct{ Service, Webhook, Step string } `json:"images"`
		DatasetImport struct {
			Image string `json:"image"`
		} `json:"datasetImport"`
		Training struct {
			CPU struct {
				Image string `json:"image"`
			} `json:"cpu"`
			GPU struct {
				Image string `json:"image"`
			} `json:"gpu"`
		} `json:"training"`
	}
	if err := yaml.Unmarshal(raw, &site); err != nil {
		return nil, err
	}
	driver, launcher, _, err := anishared.ReadKFPImages(rt)
	if err != nil {
		return nil, err
	}
	sources := map[string]string{"service": site.Images.Service, "webhook": site.Images.Webhook, "step": site.Images.Step, "training-cpu": site.Training.CPU.Image, "training-gpu": site.Training.GPU.Image, "driver": driver, "launcher": launcher}
	plan := &ModelDevImagePlan{Authority: authority, Project: project, Images: map[string]anishared.ModelDevImage{}}
	paths := map[string]bool{}
	for key, source := range sources {
		image, err := anishared.ManagedPlatformImage(authority, project, source)
		if err != nil {
			return nil, fmt.Errorf("invalid ModelDev %s image: %w", key, err)
		}
		name, _ := reference.ParseNormalizedNamed(source)
		repo := path.Base(reference.Path(name))
		if paths[repo] {
			return nil, fmt.Errorf("ModelDev images use duplicate repository %s", repo)
		}
		paths[repo] = true
		plan.Images[key] = image
	}
	// Tenant importer Jobs use the node's registry access and carry no Harbor pull Secret.
	plan.Images["importer"] = anishared.ModelDevImage{Source: site.DatasetImport.Image}
	return plan, nil
}

type PrepareModelDevImages struct{ common.KubeAction }

func (a *PrepareModelDevImages) Execute(rt connector.Runtime) (result error) {
	plan, err := ReadModelDevImagePlan(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
	if err != nil {
		return err
	}
	plan.Images["importer"], err = resolveModelDevRegistryImage(a.KubeConf, plan.Images["importer"].Source)
	if err != nil {
		return fmt.Errorf("resolve ModelDev importer: %w", err)
	}
	_, settings, err := aniharbor.ReadConfiguredHarborValues(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
	if err != nil {
		return err
	}
	client, err := anishared.KubernetesClient(rt)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	h, err := aniharbor.NewHarborAPI(ctx, client.CoreV1(), aniharbor.HarborSettings(settings, ""))
	if err != nil {
		return err
	}
	defer h.HTTP.CloseIdleConnections()
	if h.Authority != plan.Authority {
		return fmt.Errorf("ModelDev Resource project uses a different Harbor")
	}
	project, code, err := h.Project(ctx, plan.Project)
	if err != nil || code != 200 || project.ID <= 0 || project.RegistryID != 0 {
		return fmt.Errorf("Resource platform project is not ready")
	}
	certDir, err := os.MkdirTemp("", "kk-modeldev-harbor-ca-")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, os.RemoveAll(certDir)) }()
	if err = os.WriteFile(filepath.Join(certDir, "ca.crt"), []byte(h.CA), 0600); err != nil {
		return err
	}
	policy, err := signature.NewPolicyContext(&signature.Policy{Default: []signature.PolicyRequirement{signature.NewPRInsecureAcceptAnything()}})
	if err != nil {
		return err
	}
	defer policy.Destroy()
	imageKeys := []string{"service", "webhook", "step", "training-cpu", "training-gpu", "driver", "launcher"}
	for i, key := range imageKeys {
		image := plan.Images[key]
		source, err := alltransports.ParseImageName("oci:" + filepath.Join(rt.GetWorkDir(), "images") + ":" + image.Source + "-amd64")
		if err != nil {
			return err
		}
		destination, err := alltransports.ParseImageName("docker://" + image.Tag)
		if err != nil {
			return err
		}
		logger.Log.Infof("Push ModelDev image [%d/%d]: %s", i+1, len(imageKeys), image.Tag)
		manifest, err := copy.Image(ctx, policy, destination, source, &copy.Options{
			PreserveDigests: true,
			ReportWriter:    rt.(*common.KubeRuntime).InstallOutput,
			DestinationCtx:  &types.SystemContext{DockerCertPath: certDir, DockerAuthConfig: &types.DockerAuthConfig{Username: "admin", Password: h.Password}},
		})
		if err != nil {
			return fmt.Errorf("copy ModelDev %s image to Harbor: %w", key, err)
		}
		actual := digest.FromBytes(manifest).String()
		base := image.Tag[:strings.LastIndex(image.Tag, ":")]
		if (key == "training-cpu" || key == "training-gpu") && strings.Contains(image.Target, "@sha256:") && image.Target != base+"@"+actual {
			return fmt.Errorf("ModelDev %s image digest changed during copy", key)
		}
		image.Target = base + "@" + actual
		plan.Images[key] = image
	}
	if err := EnsureModelDevPull(ctx, client.CoreV1(), h, project); err != nil {
		return err
	}
	a.ModuleCache.Set("modeldev-images", plan)
	return nil
}

// Resource owns the platform project. The installer only creates a scoped
// pull robot for its own setup/service Pods, without adopting that project.
func EnsureModelDevPull(ctx context.Context, core coreclient.CoreV1Interface, h *aniharbor.HarborAPI, project *aniharbor.HarborProject) error {
	const name = "ani-modeldev-harbor-binding"
	secrets := core.Secrets("ani-system")
	stored, err := secrets.Get(ctx, name, metav1.GetOptions{})
	identity := fmt.Sprintf("%s/%s/%d", h.Authority, project.Name, project.ID)
	if apierrors.IsNotFound(err) {
		token, e := aniharbor.HarborRandom()
		if e != nil {
			return e
		}
		password, e := aniharbor.HarborRandom()
		if e != nil {
			return e
		}
		binding := aniharbor.HarborBinding{Identity: identity, Token: token, ProjectID: project.ID, Pull: aniharbor.HarborCredential{ShortName: "kk-" + token[:12] + "-pull", Password: "Aa1-" + password}}
		data, _ := json.Marshal(binding)
		stored, err = secrets.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ani-system", Annotations: map[string]string{aniharbor.HarborBindingAnnotation: identity}}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{"binding.json": data}}, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			stored, err = secrets.Get(ctx, name, metav1.GetOptions{})
		}
	}
	if err != nil {
		return fmt.Errorf("prepare ModelDev Harbor identity: %w", err)
	}
	var binding aniharbor.HarborBinding
	if stored.Annotations[aniharbor.HarborBindingAnnotation] != identity || json.Unmarshal(stored.Data["binding.json"], &binding) != nil || binding.Identity != identity || binding.ProjectID != project.ID || len(binding.Token) != 32 || binding.Pull.ShortName == "" || binding.Pull.Password == "" {
		return fmt.Errorf("ModelDev Harbor identity does not match the Resource project")
	}
	if err := h.EnsureRobot(ctx, &binding, project.Name, false); err != nil {
		return err
	}
	if _, err := aniharbor.SaveHarborBinding(ctx, core, "ani-system", stored, &binding); err != nil {
		return err
	}
	return h.PublishHarborCredential(ctx, core, aniharbor.HarborProjectSpec{Name: project.Name, Namespace: "ani-system"}, "ani-modeldev-harbor-pull", binding.Pull, binding.Token)
}
