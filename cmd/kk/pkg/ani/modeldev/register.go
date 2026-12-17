/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package modeldev

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	aniharbor "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/harbor"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

type ModelDevRegistration struct {
	ID, Image string
	Version   string
}

func ParseModelDevRegistration(log []byte, expected string) (ModelDevRegistration, error) {
	var result ModelDevRegistration
	scanner := bufio.NewScanner(strings.NewReader(string(log)))
	for scanner.Scan() {
		var item struct {
			Action string `json:"action"`
			Result struct {
				ID        string `json:"ID"`
				Version   int64  `json:"Version"`
				Reference string `json:"ResolvedReference"`
			} `json:"result"`
		}
		if json.Unmarshal(scanner.Bytes(), &item) != nil || item.Action != "register-platform" {
			continue
		}
		if result.ID != "" || !regexp.MustCompile(`^img_[a-f0-9]{32}$`).MatchString(item.Result.ID) || item.Result.Version < 1 || item.Result.Reference != expected {
			return result, fmt.Errorf("Resource returned an invalid ModelDev image registration")
		}
		result = ModelDevRegistration{ID: item.Result.ID, Image: item.Result.Reference, Version: strconv.FormatInt(item.Result.Version, 10)}
	}
	if err := scanner.Err(); err != nil || result.ID == "" {
		return result, fmt.Errorf("Resource did not return the ModelDev image registration")
	}
	return result, nil
}

func ModelDevRegistrationObjects(name, cluster, key, image, resourceImage, bootstrap, runtimeSecret string) (*corev1.ConfigMap, *batchv1.Job) {
	suffix := fmt.Sprintf("%x", sha256.Sum256([]byte(image)))[:16]
	accelerator := "none"
	if key == "gpu" {
		accelerator = common.Nvidia
	}
	request, _ := json.Marshal(map[string]interface{}{"idempotency_key": "modeldev-v160-training_" + key + "-" + suffix, "image_reference": image, "display_name": "ModelDev training_" + key, "description": "ModelDev 1.6.0", "purposes": []string{"training", "finetuning"}, "accelerator": accelerator})
	operator, _ := json.Marshal(map[string]string{"subject": "ani-installer", "actor": "operator:ani-installer", "installation_id": cluster, "secret_output_directory": "/run/ani-resource/output"})
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ani-system"}, Data: map[string]string{"request.json": string(request), "operator.json": string(operator)}}
	no, yes := false, true
	user, mode, zero := int64(65532), int32(0440), int32(0)
	security := &corev1.SecurityContext{AllowPrivilegeEscalation: &no, ReadOnlyRootFilesystem: &yes, Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ani-system"}, Spec: batchv1.JobSpec{BackoffLimit: &zero, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
		RestartPolicy: corev1.RestartPolicyNever, ServiceAccountName: "ani-resource-service", AutomountServiceAccountToken: &yes,
		SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: &yes, RunAsUser: &user, RunAsGroup: &user, FSGroup: &user, SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		InitContainers:  []corev1.Container{{Name: "private-config", Image: bootstrap, Command: []string{"/bin/sh", "-ec"}, Args: []string{"umask 077; for key in config.yaml image-database.dsn harbor-password harbor-ca.crt image-cursor-key image-encryption-keys.json; do cp -L /runtime/$key /private/$key; done; cp -L /request/request.json /request/operator.json /private/; mkdir -m 0700 /private/output; chmod 0600 /private/*.* /private/harbor-password /private/image-cursor-key"}, SecurityContext: security, VolumeMounts: []corev1.VolumeMount{{Name: "runtime", MountPath: "/runtime", ReadOnly: true}, {Name: "request", MountPath: "/request", ReadOnly: true}, {Name: "private", MountPath: "/private"}}}},
		Containers:      []corev1.Container{{Name: "register-platform", Image: resourceImage, Args: []string{"-conf", "/run/ani-resource/config.yaml", "-image-operator-config", "/run/ani-resource/operator.json", "-image-admin=register-platform", "-image-admin-input", "/run/ani-resource/request.json"}, SecurityContext: security, VolumeMounts: []corev1.VolumeMount{{Name: "private", MountPath: "/run/ani-resource", ReadOnly: true}}}},
		Volumes:         []corev1.Volume{{Name: "runtime", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: runtimeSecret, DefaultMode: &mode}}}, {Name: "request", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: name}}}}, {Name: "private", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory, SizeLimit: resource.NewQuantity(2*1024*1024, resource.BinarySI)}}}},
	}}}}
	return cm, job
}

type RegisterModelDevImages struct{ common.KubeAction }

func (a *RegisterModelDevImages) Execute(rt connector.Runtime) error {
	value, ok := a.ModuleCache.Get("modeldev-images")
	if !ok {
		return fmt.Errorf("ModelDev images were not prepared")
	}
	plan, ok := value.(*ModelDevImagePlan)
	if !ok {
		return fmt.Errorf("invalid ModelDev image plan")
	}
	raw, err := os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-resource/values.yaml"))
	if err != nil {
		return err
	}
	var resourceValues struct {
		Compute struct {
			ClusterID string `json:"clusterID"`
		} `json:"compute"`
		Bootstrap struct {
			Repository string `json:"repository"`
			Tag        string `json:"tag"`
		} `json:"bootstrapImage"`
		Governance struct {
			RuntimeSecret  string `json:"runtimeSecret"`
			InstallationID string `json:"installationID"`
		} `json:"governance"`
	}
	if err := yaml.Unmarshal(raw, &resourceValues); err != nil {
		return err
	}
	if resourceValues.Governance.RuntimeSecret == "" {
		resourceValues.Governance.RuntimeSecret = "ani-resource-governance-runtime"
	}
	installationID := resourceValues.Governance.InstallationID
	if installationID == "" {
		installationID = resourceValues.Compute.ClusterID
	}
	if identity := anishared.CachedClusterIdentity(a.PipelineCache); identity != nil {
		installationID = identity.InstallationID
	}
	bootstrap, err := anishared.RegistryImage(a.KubeConf.Cluster.Registry.PrivateRegistry, resourceValues.Bootstrap.Repository+":"+resourceValues.Bootstrap.Tag, a.KubeConf.Cluster.Registry.NamespaceRewrite)
	if err != nil {
		return err
	}
	client, err := anishared.KubernetesClient(rt)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	deployment, err := client.AppsV1().Deployments("ani-system").Get(ctx, "ani-resource-service", metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read Resource deployment: %w", err)
	}
	resourceImage := ""
	for _, c := range deployment.Spec.Template.Spec.Containers {
		if c.Name == "resource" {
			resourceImage = c.Image
		}
	}
	if resourceImage == "" {
		return fmt.Errorf("Resource deployment has no resource container")
	}
	for _, key := range []string{"cpu", "gpu"} {
		ref := plan.Images["training-"+key].Target
		result, err := RunModelDevRegistration(ctx, client, installationID, key, ref, resourceImage, bootstrap, resourceValues.Governance.RuntimeSecret)
		if err != nil {
			return err
		}
		a.ModuleCache.Set("modeldev-registration-"+key, result)
	}
	return nil
}

func RunModelDevRegistration(ctx context.Context, client kubernetes.Interface, cluster, key, image, resourceImage, bootstrap, secret string) (result ModelDevRegistration, final error) {
	token, err := aniharbor.HarborRandom()
	if err != nil {
		return result, err
	}
	name := "kk-modeldev-" + key + "-" + token[:12]
	cm, job := ModelDevRegistrationObjects(name, cluster, key, image, resourceImage, bootstrap, secret)
	createdCM, err := client.CoreV1().ConfigMaps("ani-system").Create(ctx, cm, metav1.CreateOptions{})
	if err != nil {
		return result, err
	}
	var jobUID types.UID
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		foreground := metav1.DeletePropagationForeground
		if jobUID != "" {
			if err := client.BatchV1().Jobs("ani-system").Delete(cleanCtx, name, metav1.DeleteOptions{PropagationPolicy: &foreground, Preconditions: &metav1.Preconditions{UID: &jobUID}}); err != nil && !apierrors.IsNotFound(err) {
				final = errors.Join(final, fmt.Errorf("delete ModelDev registration Job: %w", err))
			} else {
				err = anishared.PollMetrics(cleanCtx, time.Second, func() error {
					_, err := client.BatchV1().Jobs("ani-system").Get(cleanCtx, name, metav1.GetOptions{})
					if apierrors.IsNotFound(err) {
						return nil
					}
					return fmt.Errorf("registration Job still exists")
				})
				if err != nil {
					final = errors.Join(final, err)
				}
			}
		}
		uid := createdCM.UID
		if err := client.CoreV1().ConfigMaps("ani-system").Delete(cleanCtx, name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil && !apierrors.IsNotFound(err) {
			final = errors.Join(final, fmt.Errorf("delete ModelDev registration ConfigMap: %w", err))
		}
	}()
	createdJob, err := client.BatchV1().Jobs("ani-system").Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return result, err
	}
	jobUID = createdJob.UID
	if jobUID == "" {
		return result, fmt.Errorf("ModelDev registration Job has no UID")
	}
	err = wait.PollImmediateUntil(2*time.Second, func() (bool, error) {
		current, err := client.BatchV1().Jobs("ani-system").Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if current.UID != jobUID {
			return false, fmt.Errorf("ModelDev registration Job was replaced")
		}
		for _, c := range current.Status.Conditions {
			if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue {
				return false, fmt.Errorf("ModelDev registration Job failed")
			}
			if c.Type == batchv1.JobComplete && c.Status == corev1.ConditionTrue {
				return true, nil
			}
		}
		return false, nil
	}, ctx.Done())
	if err != nil {
		return result, err
	}
	pods, err := client.CoreV1().Pods("ani-system").List(ctx, metav1.ListOptions{LabelSelector: "job-name=" + name})
	if err != nil || len(pods.Items) != 1 {
		return result, fmt.Errorf("find ModelDev registration Pod")
	}
	logs, err := client.CoreV1().Pods("ani-system").GetLogs(pods.Items[0].Name, &corev1.PodLogOptions{Container: "register-platform"}).DoRaw(ctx)
	if err != nil {
		return result, fmt.Errorf("read ModelDev registration result: %w", err)
	}
	return ParseModelDevRegistration(logs, image)
}
