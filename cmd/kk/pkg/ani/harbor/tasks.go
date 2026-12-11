/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package harbor

import (
	"context"
	"fmt"
	"os"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/businesssecrets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

type HarborValues struct {
	ExternalURL string `json:"externalURL"`
	Persistence struct {
		PersistentVolumeClaim struct {
			Registry struct {
				StorageClass string `json:"storageClass"`
			} `json:"registry"`
			Trivy struct {
				ExistingClaim string `json:"existingClaim"`
			} `json:"trivy"`
		} `json:"persistentVolumeClaim"`
	} `json:"persistence"`
	Trivy struct {
		InitContainers []struct {
			Image string `json:"image"`
		} `json:"initContainers"`
	} `json:"trivy"`
}

func ReadHarborValues(rts ...connector.Runtime) (map[string]interface{}, HarborValues, error) {
	var config HarborValues
	raw, err := os.ReadFile(anishared.OptionalMaterialPath("ani/charts/harbor/values.yaml", rts...))
	if err != nil {
		return nil, config, err
	}
	var values map[string]interface{}
	if err = yaml.Unmarshal(raw, &values); err != nil {
		return nil, config, err
	}
	if err = yaml.Unmarshal(raw, &config); err != nil {
		return nil, config, err
	}
	if _, _, err = container.RegistryTrustOrigin(config.ExternalURL); err != nil {
		return nil, config, err
	}
	if config.Persistence.PersistentVolumeClaim.Trivy.ExistingClaim == "" || len(config.Trivy.InitContainers) != 1 || config.Trivy.InitContainers[0].Image == "" {
		return nil, config, fmt.Errorf("Harbor scanner storage and seed image are required")
	}
	return values, config, nil
}

func ReadConfiguredHarborValues(rt connector.Runtime, address string) (map[string]interface{}, HarborValues, error) {
	values, config, err := ReadHarborValues(rt)
	if err != nil || address == "" {
		return values, config, err
	}
	if _, _, err = container.RegistryTrustOrigin(address); err != nil {
		return nil, config, err
	}
	values["externalURL"], config.ExternalURL = address, address
	return values, config, nil
}

type HarborProjectSpec struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	PushSecret string `json:"pushSecret"`
	PullSecret string `json:"pullSecret"`
}

type HarborScannerConfig struct {
	CachePVC, StorageClass, Size, SeedImage string
	DB, JavaDB                              ScannerDatabase
}

type HarborConfig struct {
	Name, Namespace, URL, TLSSecret, AdminSecret string
	TimeoutSeconds                               int
	Projects                                     []HarborProjectSpec
	Scanner                                      *HarborScannerConfig
}

func HarborSettings(c HarborValues, seed string) *HarborConfig {
	return &HarborConfig{Name: "ani-harbor", Namespace: "ani-harbor", URL: c.ExternalURL, TLSSecret: "ani-harbor-tls", AdminSecret: "ani-harbor-bootstrap", TimeoutSeconds: 900, Projects: []HarborProjectSpec{{Name: "ani-workloads", Namespace: "ani-system", PushSecret: "ani-harbor-workloads-push", PullSecret: "ani-harbor-workloads-pull"}}, Scanner: &HarborScannerConfig{CachePVC: c.Persistence.PersistentVolumeClaim.Trivy.ExistingClaim, StorageClass: c.Persistence.PersistentVolumeClaim.Registry.StorageClass, Size: "8Gi", SeedImage: seed}}
}

type PrepareHarborSecrets struct{ common.KubeAction }

func (a *PrepareHarborSecrets) Execute(rt connector.Runtime) error {
	c := businesssecrets.Config{Name: "ani-harbor", Namespace: "ani-harbor", GeneratedSecrets: []businesssecrets.Spec{
		{Name: "ani-harbor-bootstrap", Keys: []string{"HARBOR_ADMIN_PASSWORD", "POSTGRES_PASSWORD", "REGISTRY_PASSWD"}, StatefulSet: "ani-harbor-database", PVC: "database-data-ani-harbor-database-0"},
		{Name: "ani-harbor-internal", Keys: []string{"secretKey", "secret", "JOBSERVICE_SECRET", "REGISTRY_HTTP_SECRET"}, Length: 16, StatefulSet: "ani-harbor-database", PVC: "database-data-ani-harbor-database-0"},
		{Name: "ani-harbor-xsrf", Key: "CSRF_KEY", Length: 32, StatefulSet: "ani-harbor-database", PVC: "database-data-ani-harbor-database-0"},
	}}
	return businesssecrets.Prepare(rt, c)
}

type PrepareANIScanner struct{ common.KubeAction }

func (a *PrepareANIScanner) Execute(rt connector.Runtime) error {
	_, c, err := ReadConfiguredHarborValues(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
	if err != nil {
		return err
	}
	image, err := anishared.RegistryImage(a.KubeConf.Cluster.Registry.PrivateRegistry, c.Trivy.InitContainers[0].Image, a.KubeConf.Cluster.Registry.NamespaceRewrite)
	if err != nil {
		return err
	}
	return (&PrepareHarborScanner{KubeAction: a.KubeAction, addon: HarborSettings(c, image)}).Execute(rt)
}

type InstallANIHarbor struct{ common.KubeAction }

func (a *InstallANIHarbor) Execute(rt connector.Runtime) (result error) {
	chart := anishared.MaterialPath(rt, "ani/charts/harbor")
	options, err := anishared.HelmRegistryOptions(a.KubeConf, "global.imageRegistry")
	if err != nil {
		return err
	}
	if address := a.KubeConf.Cluster.ANI.Public.HarborURL; address != "" {
		options += anishared.HelmStringOption("externalURL", address)
	}
	r := anishared.NewLocalRunner(rt)
	if _, err = r.Cmd("helm upgrade --install ani-harbor "+chart+" --namespace ani-harbor"+options+" --wait --timeout 20m", true); err != nil {
		return fmt.Errorf("install Harbor: %w", err)
	}
	return nil
}

type ReadHarborCA struct {
	common.KubeAction
	optional bool
}

func (a *ReadHarborCA) Execute(rt connector.Runtime) error {
	if HarborOptionalSkip(a.KubeAction, a.optional) {
		return nil
	}
	var address string
	if a.optional {
		var ok bool
		address, ok = a.ModuleCache.GetMustString("ani-harbor-url")
		if !ok {
			return fmt.Errorf("Harbor URL is missing from its installation record")
		}
	} else {
		_, c, err := ReadConfiguredHarborValues(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
		if err != nil {
			return err
		}
		address = c.ExternalURL
	}
	client, err := anishared.KubernetesClient(rt)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := client.CoreV1().Secrets("ani-harbor").Get(ctx, "ani-harbor-tls", metav1.GetOptions{})
	if err != nil {
		return err
	}
	ca, err := PublicRegistryCA(s.Data["ca.crt"], s.Data["tls.crt"], address, time.Now())
	if err != nil {
		return err
	}
	if !a.optional {
		if err := SaveHarborURL(ctx, client, address); err != nil {
			return err
		}
	}
	a.ModuleCache.Set("ani-harbor-url", address)
	a.ModuleCache.Set("ani-harbor-ca", ca)
	return nil
}

type InspectHarborTrust struct {
	common.KubeAction
	optional bool
}

func (a *InspectHarborTrust) Execute(rt connector.Runtime) error {
	if HarborOptionalSkip(a.KubeAction, a.optional) {
		return nil
	}
	address, ok := a.ModuleCache.GetMustString("ani-harbor-url")
	if !ok {
		return fmt.Errorf("Harbor URL missing")
	}
	ca, ok := a.ModuleCache.GetMustString("ani-harbor-ca")
	if !ok {
		return fmt.Errorf("Harbor CA missing")
	}
	plan, err := container.InspectRegistryTrust(rt.GetRunner(), address, "ani-harbor/ani-harbor", ca)
	if err != nil {
		return err
	}
	a.ModuleCache.Set("ani-harbor-plan-"+rt.RemoteHost().GetName(), plan)
	return nil
}

type ApplyHarborTrust struct {
	common.KubeAction
	optional bool
}

func (a *ApplyHarborTrust) Execute(rt connector.Runtime) error {
	if HarborOptionalSkip(a.KubeAction, a.optional) {
		return nil
	}
	v, ok := a.ModuleCache.Get("ani-harbor-plan-" + rt.RemoteHost().GetName())
	if !ok {
		return fmt.Errorf("Harbor trust plan missing")
	}
	p, ok := v.(*container.RegistryTrustPlan)
	if !ok {
		return fmt.Errorf("invalid Harbor trust plan")
	}
	return container.ApplyRegistryTrust(rt.GetRunner(), p)
}

type InitializeANIHarbor struct{ common.KubeAction }

func (a *InitializeANIHarbor) Execute(rt connector.Runtime) error {
	_, c, err := ReadConfiguredHarborValues(rt, a.KubeConf.Cluster.ANI.Public.HarborURL)
	if err != nil {
		return err
	}
	client, err := anishared.KubernetesClient(rt)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	addon := HarborSettings(c, "")
	for _, p := range addon.Projects {
		_, err = client.CoreV1().Namespaces().Get(ctx, p.Namespace, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			_, err = client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: p.Namespace}}, metav1.CreateOptions{})
			if apierrors.IsAlreadyExists(err) {
				err = nil
			}
		}
		if err != nil {
			return err
		}
	}
	h, err := NewHarborAPI(ctx, client.CoreV1(), addon)
	if err != nil {
		return err
	}
	defer h.HTTP.CloseIdleConnections()
	for _, p := range addon.Projects {
		stored, b, err := h.EnsureProject(ctx, client.CoreV1(), addon, p)
		if err != nil {
			return err
		}
		for _, target := range []struct {
			name       string
			credential HarborCredential
		}{{p.PushSecret, b.Push}, {p.PullSecret, b.Pull}} {
			s, e := client.CoreV1().Secrets(p.Namespace).Get(ctx, target.name, metav1.GetOptions{})
			if apierrors.IsNotFound(e) {
				continue
			}
			if e != nil {
				return e
			}
			if s.Annotations[HarborBindingAnnotation] != b.Token || target.credential.ID == 0 || string(s.Data["username"]) != target.credential.Name || string(s.Data["password"]) != target.credential.Password {
				return fmt.Errorf("Harbor credential disagrees with its binding")
			}
		}
		for _, push := range []bool{true, false} {
			if err = h.EnsureRobot(ctx, b, p.Name, push); err != nil {
				return err
			}
			stored, err = SaveHarborBinding(ctx, client.CoreV1(), HarborNamespace(addon), stored, b)
			if err != nil {
				return err
			}
		}
		if err = h.PublishHarborCredential(ctx, client.CoreV1(), p, p.PushSecret, b.Push, b.Token); err != nil {
			return err
		}
		if err = h.PublishHarborCredential(ctx, client.CoreV1(), p, p.PullSecret, b.Pull, b.Token); err != nil {
			return err
		}
	}
	return nil
}

type DetectANIHarbor struct{ common.KubeAction }

func (a *DetectANIHarbor) Execute(rt connector.Runtime) error {
	client, err := anishared.KubernetesClient(rt)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = client.CoreV1().Secrets("ani-harbor").Get(ctx, "ani-harbor-tls", metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		a.ModuleCache.Set("ani-harbor-installed", false)
		return nil
	}
	if err != nil {
		return err
	}
	bootstrap, err := client.CoreV1().Secrets("ani-harbor").Get(ctx, "ani-harbor-bootstrap", metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read ANI Harbor installation record: %w", err)
	}
	address := bootstrap.Annotations[HarborURLAnnotation]
	if _, _, err = container.RegistryTrustOrigin(address); err != nil {
		return fmt.Errorf("ANI Harbor installation record lacks a valid URL")
	}
	a.ModuleCache.Set("ani-harbor-url", address)
	a.ModuleCache.Set("ani-harbor-installed", true)
	return nil
}

func HarborOptionalSkip(a common.KubeAction, optional bool) bool {
	if !optional {
		return false
	}
	enabled, ok := a.ModuleCache.GetMustBool("ani-harbor-installed")
	return !ok || !enabled
}

const HarborURLAnnotation = "kubekey.kubesphere.io/harbor-url"

func SaveHarborURL(ctx context.Context, client kubernetes.Interface, address string) error {
	secrets := client.CoreV1().Secrets("ani-harbor")
	secret, err := secrets.Get(ctx, "ani-harbor-bootstrap", metav1.GetOptions{})
	if err != nil {
		return err
	}
	old := secret.Annotations[HarborURLAnnotation]
	if old == address {
		return nil
	}
	if old != "" {
		return fmt.Errorf("Harbor URL changed; existing node trust must be migrated first")
	}
	secret = secret.DeepCopy()
	if secret.Annotations == nil {
		secret.Annotations = map[string]string{}
	}
	secret.Annotations[HarborURLAnnotation] = address
	_, err = secrets.Update(ctx, secret, metav1.UpdateOptions{})
	return err
}
