/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package clusteridentity

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const Namespace = "ani-system"
const ConfigMap = "ani-accelerator-cluster"

// Identity is the registration record shared by the ANI services.
type Identity struct {
	ClusterID      string      `json:"cluster_id"`
	InstallationID string      `json:"installation_id"`
	ConnectionRef  string      `json:"connection_ref"`
	DisplayName    string      `json:"display_name"`
	Version        interface{} `json:"version"`
}

func ReadRuntime(rt connector.Runtime) (*Identity, error) {
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return nil, err
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return Read(ctx, client)
}

func Read(ctx context.Context, client kubernetes.Interface) (*Identity, error) {
	cm, err := client.CoreV1().ConfigMaps(Namespace).Get(ctx, ConfigMap, metav1.GetOptions{})
	if apierrors.IsNotFound(err) || (err == nil && cm.Data["cluster.json"] == "") {
		namespace, err := client.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		id := string(namespace.UID)
		return &Identity{ClusterID: id, InstallationID: id}, nil
	}
	if err != nil {
		return nil, err
	}
	var identity Identity
	if err := json.Unmarshal([]byte(cm.Data["cluster.json"]), &identity); err != nil {
		return nil, err
	}
	return &identity, nil
}
