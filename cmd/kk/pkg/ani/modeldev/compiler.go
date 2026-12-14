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
	"path/filepath"
	"sort"
	"strings"
	"time"

	reference "github.com/docker/distribution/reference"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/aniassets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
)

const compilerResultPrefix = "KK_MODELDEV_COMPILER_RESULT="

func compileModelDevMaterials(rt connector.Runtime, conf *common.KubeConf, variables map[string]string) (final error) {
	client, err := anishared.KubernetesClient(rt)
	if err != nil {
		return err
	}
	image, err := modelDevCompilerImage(conf)
	if err != nil {
		return err
	}
	files := []string{
		"reference-manifest.json", "image-references.json", "mirrored-images.json",
		"image-registrations/training_cpu.json", "image-registrations/training_gpu.json",
		"runtime-capabilities/cpu.json", "runtime-capabilities/gpu.json",
		"tools/register-pipelines.py", "tools/kfpclient.py",
	}
	input := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{GenerateName: "kk-modeldev-compile-"}, Data: make(map[string]string, len(files))}
	items := make([]corev1.KeyToPath, 0, len(files))
	for _, file := range files {
		raw, err := os.ReadFile(filepath.Join(ModelDevWorkDir, file))
		if err != nil {
			return fmt.Errorf("read ModelDev compiler input %s: %w", file, err)
		}
		key := strings.ReplaceAll(file, "/", "__")
		input.Data[key] = string(raw)
		items = append(items, corev1.KeyToPath{Key: key, Path: file})
	}
	const namespace = "ani-system"
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Minute)
	defer cancel()
	ca, err := client.CoreV1().ConfigMaps("kubeflow").Get(ctx, "ani-kfp-ca", metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("read KFP CA: %w", err)
	}
	input.Data["ca.crt"] = ca.Data["ca.crt"]
	items = append(items, corev1.KeyToPath{Key: "ca.crt", Path: "ca.crt"})
	inputs := client.CoreV1().ConfigMaps(namespace)
	jobs := client.BatchV1().Jobs(namespace)
	created, err := inputs.Create(ctx, input, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("create ModelDev compiler inputs: %w", err)
	}
	var job *batchv1.Job
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if job != nil {
			background := metav1.DeletePropagationBackground
			if err := jobs.Delete(cleanup, job.Name, metav1.DeleteOptions{PropagationPolicy: &background, Preconditions: &metav1.Preconditions{UID: &job.UID}}); err != nil && !apierrors.IsNotFound(err) {
				final = errors.Join(final, fmt.Errorf("delete ModelDev compiler Job: %w", err))
			}
		}
		if err := inputs.Delete(cleanup, created.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &created.UID}}); err != nil && !apierrors.IsNotFound(err) {
			final = errors.Join(final, fmt.Errorf("delete ModelDev compiler inputs: %w", err))
		}
	}()
	if err := createModelDevPublisherAccess(ctx, client, created); err != nil {
		return fmt.Errorf("prepare ModelDev KFP publisher: %w", err)
	}
	job, err = jobs.Create(ctx, modelDevCompilerJob(created.Name, image, items, variables), metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("create ModelDev compiler Job: %w", err)
	}
	var failed string
	if err = wait.PollImmediateUntil(2*time.Second, func() (bool, error) {
		current, err := jobs.Get(ctx, job.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		for _, condition := range current.Status.Conditions {
			if condition.Status != corev1.ConditionTrue {
				continue
			}
			if condition.Type == batchv1.JobFailed {
				failed = condition.Message
				if failed == "" {
					failed = condition.Reason
				}
				if failed == "" {
					failed = "execution failed"
				}
				return true, nil
			}
			if condition.Type == batchv1.JobComplete {
				return true, nil
			}
		}
		return false, nil
	}, ctx.Done()); err != nil {
		return fmt.Errorf("wait for ModelDev compiler Job: %w", err)
	}
	pods := client.CoreV1().Pods(namespace)
	list, err := pods.List(ctx, metav1.ListOptions{LabelSelector: "batch.kubernetes.io/controller-uid=" + string(job.UID)})
	if err != nil {
		return err
	}
	if len(list.Items) != 1 {
		return fmt.Errorf("find ModelDev compiler Pod for %s (%s)", job.Name, failed)
	}
	pod := list.Items[0]
	container := "publisher"
	if failed != "" {
		for _, status := range pod.Status.InitContainerStatuses {
			if status.Name == "compiler" && (status.State.Terminated == nil || status.State.Terminated.ExitCode != 0) {
				container = "compiler"
				break
			}
		}
	}
	log, err := pods.GetLogs(pod.Name, &corev1.PodLogOptions{Container: container}).DoRaw(ctx)
	if err != nil {
		return fmt.Errorf("read ModelDev %s log: %w", container, err)
	}
	if failed != "" {
		return fmt.Errorf("ModelDev %s failed (%s): %s", container, failed, strings.TrimSpace(string(log)))
	}
	logger.Log.Info(strings.TrimSpace(string(log)))
	log, err = pods.GetLogs(pod.Name, &corev1.PodLogOptions{Container: "compiler"}).DoRaw(ctx)
	if err != nil {
		return fmt.Errorf("read ModelDev compiler result: %w", err)
	}
	return writeModelDevCompilerResult(log)
}

// The input ConfigMap owns the short-lived publishing identity and its grants.
func createModelDevPublisherAccess(ctx context.Context, client kubernetes.Interface, input *corev1.ConfigMap) error {
	name, ns := input.Name, input.Namespace
	meta := metav1.ObjectMeta{Name: name, Namespace: ns, OwnerReferences: []metav1.OwnerReference{
		*metav1.NewControllerRef(input, corev1.SchemeGroupVersion.WithKind("ConfigMap")),
	}}
	no := false
	if _, err := client.CoreV1().ServiceAccounts(ns).Create(ctx, &corev1.ServiceAccount{ObjectMeta: meta, AutomountServiceAccountToken: &no}, metav1.CreateOptions{}); err != nil {
		return err
	}
	role := &rbacv1.Role{ObjectMeta: meta, Rules: []rbacv1.PolicyRule{
		{APIGroups: []string{"pipelines.kubeflow.org"}, Resources: []string{"pipelines"}, Verbs: []string{"list", "create"}},
		{APIGroups: []string{"pipelines.kubeflow.org"}, Resources: []string{"pipelines"}, Verbs: []string{"get"},
			ResourceNames: []string{"modeldev-mlp-cpu", "modeldev-mlp-gpu", "modeldev-sft-lora-cpu", "modeldev-sft-lora-gpu"}},
	}}
	if _, err := client.RbacV1().Roles(ns).Create(ctx, role, metav1.CreateOptions{}); err != nil {
		return err
	}
	_, err := client.RbacV1().RoleBindings(ns).Create(ctx, &rbacv1.RoleBinding{
		ObjectMeta: meta, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: name},
		Subjects: []rbacv1.Subject{{Kind: "ServiceAccount", Namespace: ns, Name: name}},
	}, metav1.CreateOptions{})
	return err
}

func modelDevCompilerImage(conf *common.KubeConf) (string, error) {
	source, err := reference.ParseNormalizedNamed(aniassets.ModelDevCompilerImage)
	if err != nil {
		return "", err
	}
	registry := conf.Cluster.Registry
	if registry.PrivateRegistry == "" {
		return aniassets.ModelDevCompilerImage, nil
	}
	namespace, repo, _ := strings.Cut(reference.Path(source), "/")
	return (images.Image{
		RepoAddr: registry.PrivateRegistry, Namespace: namespace, Repo: repo, Tag: source.(reference.Tagged).Tag(),
		NamespaceOverride: registry.NamespaceOverride, NamespaceRewrite: registry.NamespaceRewrite,
	}).ImageName(), nil
}

func modelDevCompilerJob(name, image string, items []corev1.KeyToPath, variables map[string]string) *batchv1.Job {
	var env []corev1.EnvVar
	for key, value := range variables {
		env = append(env, corev1.EnvVar{Name: key, Value: value})
	}
	sort.Slice(env, func(i, j int) bool { return env[i].Name < env[j].Name })
	uid, deadline := int64(10001), int64(15*60)
	backoff := int32(0)
	yes, no := true, false
	security := &corev1.SecurityContext{AllowPrivilegeEscalation: &no, ReadOnlyRootFilesystem: &yes,
		Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}}
	resources := corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("128Mi")}}
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: batchv1.JobSpec{BackoffLimit: &backoff, ActiveDeadlineSeconds: &deadline, Template: corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever, ServiceAccountName: name, AutomountServiceAccountToken: &no,
				NodeSelector: map[string]string{"kubernetes.io/arch": "amd64"},
				SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: &yes, RunAsUser: &uid, RunAsGroup: &uid, FSGroup: &uid,
					SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
				InitContainers: []corev1.Container{{
					Name: "compiler", Image: image, Env: env, ImagePullPolicy: corev1.PullIfNotPresent,
					SecurityContext: security,
					Resources:       resources,
					VolumeMounts:    []corev1.VolumeMount{{Name: "input", MountPath: "/input", ReadOnly: true}, {Name: "work", MountPath: "/work"}},
				}},
				Containers: []corev1.Container{{
					Name: "publisher", Image: image, ImagePullPolicy: corev1.PullIfNotPresent, SecurityContext: security, Resources: resources,
					Command: []string{"python3", "/input/tools/register-pipelines.py"},
					Args: []string{"--ir-dir", "/work/sealed/ir", "--endpoint", variables["ANI_KFP_ENDPOINT"],
						"--ca-file", "/input/ca.crt", "--token-file", "/kfp/token"},
					VolumeMounts: []corev1.VolumeMount{
						{Name: "input", MountPath: "/input", ReadOnly: true}, {Name: "work", MountPath: "/work", ReadOnly: true},
						{Name: "kfp-token", MountPath: "/kfp", ReadOnly: true},
					},
				}},
				Volumes: []corev1.Volume{
					{Name: "input", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: name}, Items: items}}},
					{Name: "work", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
					{Name: "kfp-token", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
						Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Audience: "pipelines.kubeflow.org", Path: "token"}}},
					}}},
				},
			},
		}},
	}
}

func writeModelDevCompilerResult(log []byte) error {
	var data map[string]string
	for _, line := range strings.Split(string(log), "\n") {
		if result, ok := strings.CutPrefix(line, compilerResultPrefix); ok {
			if err := json.Unmarshal([]byte(result), &data); err != nil {
				return fmt.Errorf("decode ModelDev compiler result: %w", err)
			}
			break
		}
	}
	files := []string{
		"build.json", "compile/modeldev-mlp-cpu.json", "sealed/manifest.json",
		"sealed/builtin.mlp.cpu.json", "sealed/builtin.mlp.gpu.json", "sealed/builtin.sft_lora.cpu.json", "sealed/builtin.sft_lora.gpu.json",
		"sealed/ir/modeldev-mlp-cpu.yaml", "sealed/ir/modeldev-mlp-gpu.yaml", "sealed/ir/modeldev-sft-lora-cpu.yaml", "sealed/ir/modeldev-sft-lora-gpu.yaml",
	}
	for _, file := range files {
		if data[file] == "" {
			return fmt.Errorf("ModelDev compiler result missing %s", file)
		}
		path := filepath.Join(ModelDevWorkDir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(data[file]), 0600); err != nil {
			return err
		}
	}
	return nil
}
