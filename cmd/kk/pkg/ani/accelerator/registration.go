/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package accelerator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/clusteridentity"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
	"sigs.k8s.io/yaml"
)

type RegisterAcceleratorCluster struct{ common.KubeAction }

type LoadAcceleratorClusterIdentity struct{ common.KubeAction }

func (a *LoadAcceleratorClusterIdentity) Execute(rt connector.Runtime) error {
	identity, err := clusteridentity.ReadRuntime(rt)
	if err != nil {
		return err
	}
	if identity != nil {
		a.PipelineCache.Set("ani-cluster-identity", identity)
	}
	return nil
}

func (a *RegisterAcceleratorCluster) Execute(rt connector.Runtime) error {
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	var accelerator struct {
		Provider struct {
			Connections []struct {
				Ref string `json:"ref"`
			} `json:"connections"`
		} `json:"provider"`
	}
	raw, err := os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-accelerator/values.yaml"))
	if err != nil {
		return err
	}
	if err = yaml.Unmarshal(raw, &accelerator); err != nil {
		return err
	}
	if len(accelerator.Provider.Connections) == 0 || accelerator.Provider.Connections[0].Ref == "" {
		return fmt.Errorf("Accelerator connection reference is missing")
	}
	ref := accelerator.Provider.Connections[0].Ref
	var resource struct {
		Compute struct {
			ClusterID string `json:"clusterID"`
		} `json:"compute"`
		Governance struct {
			InstallationID string `json:"installationID"`
		} `json:"governance"`
	}
	raw, err = os.ReadFile(anishared.MaterialPath(rt, "ani/charts/ani-resource/values.yaml"))
	if err != nil {
		return err
	}
	if err = yaml.Unmarshal(raw, &resource); err != nil {
		return err
	}
	installation := resource.Governance.InstallationID
	if identity := anishared.CachedClusterIdentity(a.PipelineCache); identity != nil && identity.InstallationID != "" {
		installation = identity.InstallationID
	}
	if installation == "" {
		installation = resource.Compute.ClusterID
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	identity, err := RegisterCluster(ctx, client, config, ref, a.KubeConf.Cluster.Kubernetes.ClusterName, installation)
	if err != nil {
		return err
	}
	a.PipelineCache.Set("ani-cluster-identity", identity)
	return nil
}

func RegisterCluster(ctx context.Context, client kubernetes.Interface, config *rest.Config, ref, name, installation string) (*clusteridentity.Identity, error) {
	const namespace = clusteridentity.Namespace
	secret, err := client.CoreV1().Secrets(namespace).Get(ctx, "ani-governance-auth", metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	port, closeForward, err := GovernancePortForward(ctx, client, config)
	if err != nil {
		return nil, err
	}
	defer closeForward()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	httpClient := &http.Client{Timeout: 45 * time.Second}
	request := func(method, path, token string, body interface{}, result interface{}) error {
		var data []byte
		if body != nil {
			var err error
			data, err = json.Marshal(body)
			if err != nil {
				return err
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := httpClient.Do(req)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return fmt.Errorf("Governance %s returned HTTP %d", path, response.StatusCode)
		}
		return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(result)
	}
	var login struct {
		Token string `json:"access_token"`
	}
	if err := request(http.MethodPost, "/api/v1/auth/platform/password/login", "", map[string]string{"username": "admin", "password": string(secret.Data["admin-password"])}, &login); err != nil {
		return nil, err
	}
	if login.Token == "" {
		return nil, fmt.Errorf("Governance login did not return an access token")
	}
	var identity clusteridentity.Identity
	page := ""
	for {
		var response struct {
			Items []clusteridentity.Identity `json:"items"`
			Next  string                     `json:"next_page_token"`
		}
		query := url.Values{"page_size": {"100"}, "page_token": {page}}
		if err := request(http.MethodGet, "/api/v1/admin/accelerator/clusters?"+query.Encode(), login.Token, nil, &response); err != nil {
			return nil, err
		}
		for _, item := range response.Items {
			if item.ConnectionRef == ref {
				identity = item
				break
			}
		}
		if identity.ClusterID != "" || response.Next == "" {
			break
		}
		page = response.Next
	}
	maps := client.CoreV1().ConfigMaps(namespace)
	cm, err := maps.Get(ctx, clusteridentity.ConfigMap, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		cm, err = maps.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: clusteridentity.ConfigMap, Namespace: namespace}, Data: map[string]string{"register-idempotency-key": uuid.NewString()}}, metav1.CreateOptions{})
	}
	if err != nil {
		return nil, err
	}
	if cm.Data == nil {
		cm.Data = map[string]string{}
	}
	if saved := cm.Data["cluster.json"]; saved != "" {
		var previous clusteridentity.Identity
		if err := json.Unmarshal([]byte(saved), &previous); err != nil {
			return nil, err
		}
		if previous.InstallationID != "" {
			installation = previous.InstallationID
		}
	}
	if identity.ClusterID == "" {
		key := cm.Data["register-idempotency-key"]
		if key == "" {
			key = uuid.NewString()
			cm.Data["register-idempotency-key"] = key
			cm, err = maps.Update(ctx, cm, metav1.UpdateOptions{})
			if err != nil {
				return nil, err
			}
		}
		deployment, err := client.AppsV1().Deployments(namespace).Get(ctx, "ani-governance", metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		var expectedClusterID string
		for _, container := range deployment.Spec.Template.Spec.Containers {
			if container.Name == "governance" {
				for _, env := range container.Env {
					if env.Name == "ANI_INSTANCE_CLUSTER_ID" {
						expectedClusterID = env.Value
					}
				}
			}
		}
		body := map[string]interface{}{"data": map[string]string{"connection_ref": ref, "display_name": name, "expected_cluster_id": expectedClusterID, "idempotency_key": key}}
		if err := request(http.MethodPost, "/api/v1/admin/accelerator/clusters", login.Token, body, &identity); err != nil {
			return nil, err
		}
	}
	if identity.ClusterID == "" {
		return nil, fmt.Errorf("Accelerator registration did not return a cluster ID")
	}
	identity.InstallationID = installation
	data, err := json.Marshal(identity)
	if err != nil {
		return nil, err
	}
	cm.Data["cluster.json"] = string(data)
	if _, err := maps.Update(ctx, cm, metav1.UpdateOptions{}); err != nil {
		return nil, err
	}
	return &identity, nil
}

func GovernancePortForward(ctx context.Context, client kubernetes.Interface, config *rest.Config) (uint16, func(), error) {
	const namespace = clusteridentity.Namespace
	service, err := client.CoreV1().Services(namespace).Get(ctx, "ani-governance", metav1.GetOptions{})
	if err != nil {
		return 0, nil, err
	}
	pods, err := client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: labels.Set(service.Spec.Selector).String()})
	if err != nil {
		return 0, nil, err
	}
	var pod *corev1.Pod
	for i := range pods.Items {
		if pods.Items[i].Status.Phase == corev1.PodRunning {
			pod = &pods.Items[i]
			break
		}
	}
	if pod == nil {
		return 0, nil, fmt.Errorf("Governance has no running Pod")
	}
	var target int32
	for _, p := range service.Spec.Ports {
		if p.Name != "http" {
			continue
		}
		if p.TargetPort.Type == intstr.Int {
			target = p.TargetPort.IntVal
		} else {
			for _, container := range pod.Spec.Containers {
				for _, cp := range container.Ports {
					if cp.Name == p.TargetPort.StrVal {
						target = cp.ContainerPort
					}
				}
			}
		}
	}
	if target == 0 {
		return 0, nil, fmt.Errorf("Governance HTTP port is missing")
	}
	transport, upgrader, err := spdy.RoundTripperFor(config)
	if err != nil {
		return 0, nil, err
	}
	req := client.CoreV1().RESTClient().Post().Resource("pods").Namespace(namespace).Name(pod.Name).SubResource("portforward")
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL())
	stop, ready, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	forward, err := portforward.NewOnAddresses(dialer, []string{"127.0.0.1"}, []string{"0:" + strconv.Itoa(int(target))}, stop, ready, io.Discard, io.Discard)
	if err != nil {
		return 0, nil, err
	}
	go func() { done <- forward.ForwardPorts() }()
	closeForward := func() { close(stop); <-done }
	select {
	case <-ctx.Done():
		closeForward()
		return 0, nil, ctx.Err()
	case err := <-done:
		close(stop)
		return 0, nil, fmt.Errorf("Governance port-forward: %w", err)
	case <-ready:
	}
	ports, err := forward.GetPorts()
	if err != nil {
		closeForward()
		return 0, nil, err
	}
	return ports[0].Local, closeForward, nil
}
