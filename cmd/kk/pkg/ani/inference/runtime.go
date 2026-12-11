/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package inference

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func PrepareInferenceRuntimeValues(rt connector.Runtime, values map[string]interface{}) error {
	runtimeValues, _ := values["inferenceRuntime"].(map[string]interface{})
	clusterID, _ := runtimeValues["clusterID"].(string)
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return SetInferenceRuntimeValues(ctx, client, rt.GetHostsByRole(common.Master)[0].GetName(), clusterID, values)
}

func SetInferenceRuntimeValues(ctx context.Context, client kubernetes.Interface, nodeName, clusterID string, values map[string]interface{}) error {
	namespace, err := client.CoreV1().Namespaces().Get(ctx, "ani-system", metav1.GetOptions{})
	if err != nil {
		return err
	}
	service, err := client.CoreV1().Services("ani-system").Get(ctx, "ani-resource-grpc", metav1.GetOptions{})
	if err != nil {
		return err
	}
	deployment, err := client.AppsV1().Deployments("ani-system").Get(ctx, "ani-resource-service", metav1.GetOptions{})
	if err != nil {
		return err
	}
	node, err := client.CoreV1().Nodes().Get(ctx, nodeName, metav1.GetOptions{})
	if err != nil {
		return err
	}
	var port, storagePort int32
	for _, candidate := range service.Spec.Ports {
		switch candidate.Name {
		case "image-runtime":
			port = candidate.Port
		case "storage-runtime":
			storagePort = candidate.Port
		}
	}
	if port == 0 || namespace.UID == "" || clusterID == "" || node.Status.NodeInfo.Architecture == "" || deployment.Spec.Template.Spec.ServiceAccountName == "" {
		return fmt.Errorf("Resource image runtime service, namespace, node or cluster identity is incomplete")
	}
	registry, ok := values["imageRegistry"].(map[string]interface{})
	if !ok {
		registry = map[string]interface{}{}
		values["imageRegistry"] = registry
	}
	registry["grpcAddress"] = fmt.Sprintf("%s.%s.svc.cluster.local:%d", service.Name, service.Namespace, port)
	registry["targetOS"] = "linux"
	registry["targetArchitecture"] = node.Status.NodeInfo.Architecture
	registry["existingSecret"] = "inference-service-client-tls"
	if storagePort != 0 {
		storage, ok := values["storageRuntime"].(map[string]interface{})
		if !ok {
			storage = map[string]interface{}{}
			values["storageRuntime"] = storage
		}
		storage["grpcAddress"] = fmt.Sprintf("%s.%s.svc.cluster.local:%d", service.Name, service.Namespace, storagePort)
	}
	runtimeValues, ok := values["inferenceRuntime"].(map[string]interface{})
	if !ok {
		runtimeValues = map[string]interface{}{}
		values["inferenceRuntime"] = runtimeValues
	}
	runtimeValues["clusterID"] = clusterID
	runtimeValues["namespaceUID"] = string(namespace.UID)
	runtimeValues["resourceServiceAccount"] = deployment.Spec.Template.Spec.ServiceAccountName
	accelerator, ok := values["accelerator"].(map[string]interface{})
	if !ok {
		accelerator = map[string]interface{}{}
		values["accelerator"] = accelerator
	}
	accelerator["clusterID"] = clusterID
	return nil
}
