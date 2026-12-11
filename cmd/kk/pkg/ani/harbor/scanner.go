/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package harbor

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/transport/spdy"
)

type PrepareHarborScanner struct {
	common.KubeAction
	addon *HarborConfig
}

type ScannerExec func(context.Context, string, string, []string, io.Reader) error

func (a *PrepareHarborScanner) Execute(rt connector.Runtime) (result error) {
	dir, err := os.MkdirTemp("", "kk-harbor-scanner-")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, os.RemoveAll(dir)) }()
	// Both complete databases must validate before any Kubernetes API mutation.
	localAddon, localScanner := *a.addon, *a.addon.Scanner
	localAddon.Scanner = &localScanner
	localScanner.DB, localScanner.JavaDB, err = ScannerMaterials(anishared.MaterialPath(rt, "ani/materials/trivy"))
	if err != nil {
		return err
	}
	if err := PrepareScannerFiles(&localAddon, dir); err != nil {
		return err
	}
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	config.Timeout = 30 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	exec := func(ctx context.Context, namespace, pod string, command []string, input io.Reader) error {
		req := client.CoreV1().RESTClient().Post().Resource("pods").Namespace(namespace).Name(pod).SubResource("exec").VersionedParams(&corev1.PodExecOptions{Container: "seed", Command: command, Stdin: input != nil, Stdout: true, Stderr: true}, scheme.ParameterCodec)
		streamConfig := *config
		streamConfig.Timeout = 0 // streaming is bounded by ctx, not HTTP headers timeout
		transport, upgrader, err := spdy.RoundTripperFor(&streamConfig)
		if err != nil {
			return fmt.Errorf("prepare Trivy seed transport")
		}
		executor, err := remotecommand.NewSPDYExecutorForTransports(ScannerContextTransport{ctx, transport}, ScannerContextUpgrader{ctx, upgrader}, "POST", req.URL())
		if err != nil {
			return fmt.Errorf("prepare Trivy seed stream")
		}
		if err := executor.Stream(remotecommand.StreamOptions{Stdin: input, Stdout: io.Discard, Stderr: io.Discard}); err != nil {
			return fmt.Errorf("Trivy seed copy/check command failed")
		}
		return nil
	}
	timeout := a.addon.TimeoutSeconds
	if timeout == 0 {
		timeout = 900
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	return SeedHarborScanner(ctx, client, &localAddon, dir, exec)
}

// client-go 0.25 has Stream but not StreamWithContext. Bind both negotiation
// and the upgraded connection to the task context without upgrading 3.1's SDK.
type ScannerContextTransport struct {
	ctx  context.Context
	base http.RoundTripper
}

func (t ScannerContextTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.base.RoundTrip(req.WithContext(t.ctx))
}

type ScannerContextUpgrader struct {
	ctx  context.Context
	base spdy.Upgrader
}

func (u ScannerContextUpgrader) NewConnection(response *http.Response) (httpstream.Connection, error) {
	connection, err := u.base.NewConnection(response)
	if err != nil {
		return nil, err
	}
	go func() {
		select {
		case <-u.ctx.Done():
			_ = connection.Close()
		case <-connection.CloseChan():
		}
	}()
	return connection, nil
}

func SeedHarborScanner(ctx context.Context, client kubernetes.Interface, addon *HarborConfig, dir string, exec ScannerExec) (result error) {
	c, namespace := addon.Scanner, HarborNamespace(addon)
	binding := ScannerBinding(addon)
	pvcs, maps := client.CoreV1().PersistentVolumeClaims(namespace), client.CoreV1().ConfigMaps(namespace)
	markerName := addon.Name + "-scanner"
	marker, markerErr := maps.Get(ctx, markerName, metav1.GetOptions{})
	if markerErr != nil && !apierrors.IsNotFound(markerErr) {
		return markerErr
	}
	pvc, err := pvcs.Get(ctx, c.CachePVC, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		if markerErr == nil {
			return fmt.Errorf("Trivy cache PVC is missing but its seed record exists; refusing replacement")
		}
		var storageClass *string
		if c.StorageClass != "" {
			storageClass = &c.StorageClass
		}
		pvc, err = pvcs.Create(ctx, &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: c.CachePVC, Namespace: namespace, Annotations: map[string]string{HarborScannerAnnotation: binding, "helm.sh/resource-policy": "keep"}}, Spec: corev1.PersistentVolumeClaimSpec{StorageClassName: storageClass, AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}, Resources: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(c.Size)}}}}, metav1.CreateOptions{})
		if err != nil {
			// The server may have committed a create whose response was lost.
			pvc, err = pvcs.Get(ctx, c.CachePVC, metav1.GetOptions{})
		}
	}
	if err != nil {
		return fmt.Errorf("prepare Trivy cache PVC: %w", err)
	}
	if pvc.UID == "" || pvc.Annotations[HarborScannerAnnotation] != binding || (c.StorageClass != "" && (pvc.Spec.StorageClassName == nil || *pvc.Spec.StorageClassName != c.StorageClass)) || len(pvc.Spec.AccessModes) != 1 || pvc.Spec.AccessModes[0] != corev1.ReadWriteOnce || pvc.Spec.Resources.Requests.Storage().Cmp(resource.MustParse(c.Size)) < 0 {
		return fmt.Errorf("Trivy cache PVC ownership, database snapshot or storage settings disagree")
	}
	if markerErr == nil {
		if marker.Annotations[HarborScannerAnnotation] != binding || marker.Data["pvcUID"] != string(pvc.UID) || marker.Data["checksums"] != ScannerDigests(c) {
			return fmt.Errorf("Trivy seed record differs from the retained PVC or snapshot")
		}
		// Trivy may have updated the databases since seeding. Never mount/rewrite
		// a live scanner's RWO PVC on reruns.
		return nil
	}
	sts, err := client.AppsV1().StatefulSets(namespace).Get(ctx, addon.Name+"-trivy", metav1.GetOptions{})
	if err == nil && sts != nil {
		return fmt.Errorf("Trivy StatefulSet already exists without a completed seed record; refusing cache overwrite")
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	pods, err := client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	for _, pod := range pods.Items {
		for _, volume := range pod.Spec.Volumes {
			if volume.PersistentVolumeClaim != nil && volume.PersistentVolumeClaim.ClaimName == c.CachePVC {
				return fmt.Errorf("Trivy cache is already mounted; finish or clean its existing owner before retrying")
			}
		}
	}
	token, err := HarborRandom()
	if err != nil {
		return err
	}
	pod := ScannerSeedPod(addon, token[:24])
	created, err := client.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("Trivy seed Pod already exists; refusing concurrent seed")
	}
	// Cleanup also covers a lost create response, using this run's random label.
	var seedUID types.UID
	if created != nil {
		seedUID = created.UID
	}
	defer func() {
		result = errors.Join(result, CleanupHarborPod(client, namespace, pod.Name, token[:24], seedUID))
	}()
	if err != nil {
		return fmt.Errorf("create Trivy seed Pod: %w", err)
	}
	if created.UID == "" {
		return fmt.Errorf("Trivy seed Pod has no UID")
	}
	if err := anishared.PollMetrics(ctx, time.Second, func() error {
		current, err := client.CoreV1().Pods(namespace).Get(ctx, pod.Name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if current.UID != created.UID {
			return fmt.Errorf("Trivy seed Pod was replaced")
		}
		for _, condition := range current.Status.Conditions {
			if condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue {
				return nil
			}
		}
		return fmt.Errorf("waiting for Trivy seed Pod and PVC binding")
	}); err != nil {
		return err
	}
	if err := StreamScannerFiles(ctx, dir, func(input io.Reader) error {
		return exec(ctx, namespace, pod.Name, []string{"tar", "-xmf", "-", "-C", "/home/scanner/.cache"}, input)
	}); err != nil {
		return err
	}
	if err := exec(ctx, namespace, pod.Name, []string{"/bin/sh", "-ec", HarborScannerChecks}, nil); err != nil {
		return err
	}
	// Bind completion to the actual PVC instance, not just its reusable name.
	current, err := pvcs.Get(ctx, c.CachePVC, metav1.GetOptions{})
	if err != nil || current.UID != pvc.UID {
		return fmt.Errorf("Trivy cache PVC changed during seeding")
	}
	yes := true
	_, err = maps.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: markerName, Namespace: namespace, Annotations: map[string]string{HarborScannerAnnotation: binding}}, Immutable: &yes, Data: map[string]string{"pvcUID": string(pvc.UID), "checksums": ScannerDigests(c)}}, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("record completed Trivy seed; retry to inspect durable state: %w", err)
	}
	return nil
}

func ScannerSeedPod(addon *HarborConfig, token string) *corev1.Pod {
	c := addon.Scanner
	no, yes, uid, zero, deadline := false, true, int64(10000), int64(0), int64(900)
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: addon.Name + "-trivy-seed", Namespace: HarborNamespace(addon), Labels: map[string]string{HarborProbeLabel: token}}, Spec: corev1.PodSpec{
		RestartPolicy: corev1.RestartPolicyNever, AutomountServiceAccountToken: &no, ActiveDeadlineSeconds: &deadline, TerminationGracePeriodSeconds: &zero,
		SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: &yes, RunAsUser: &uid, RunAsGroup: &uid, FSGroup: &uid, SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		Containers: []corev1.Container{{Name: "seed", Image: c.SeedImage, ImagePullPolicy: corev1.PullIfNotPresent, Command: []string{"/bin/sh", "-ec", "sleep 900"},
			SecurityContext: &corev1.SecurityContext{AllowPrivilegeEscalation: &no, ReadOnlyRootFilesystem: &yes, Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}},
			Resources:       corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m"), corev1.ResourceMemory: resource.MustParse("16Mi")}, Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m"), corev1.ResourceMemory: resource.MustParse("128Mi")}},
			VolumeMounts:    []corev1.VolumeMount{{Name: "data", MountPath: "/home/scanner/.cache"}},
		}},
		Volumes: []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: c.CachePVC}}}},
	}}
}

// Stream only the four verified files and their checksum list. The consumer
// closes the pipe even on exec failure, so neither goroutine nor files leak.
func StreamScannerFiles(ctx context.Context, dir string, consume func(io.Reader) error) error {
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		archive := tar.NewWriter(writer)
		err := filepath.Walk(dir, func(filename string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if filename == dir {
				return nil
			}
			relative, err := filepath.Rel(dir, filename)
			if err != nil {
				return err
			}
			header, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			header.Name, header.Uid, header.Gid = filepath.ToSlash(relative), 10000, 10000
			header.Mode = 0640
			if info.IsDir() {
				header.Mode = 0750
			}
			if err := archive.WriteHeader(header); err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			f, err := os.Open(filename)
			if err != nil {
				return err
			}
			_, err = io.Copy(archive, f)
			return errors.Join(err, f.Close())
		})
		err = errors.Join(err, archive.Close())
		_ = writer.CloseWithError(err)
		done <- err
	}()
	err := consume(reader)
	_ = reader.CloseWithError(errors.New("Trivy seed stream closed"))
	return errors.Join(err, <-done)
}
