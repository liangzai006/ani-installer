/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package inference

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

type PrepareInferenceTenants struct{ common.KubeAction }

func (a *PrepareInferenceTenants) Execute(rt connector.Runtime) error {
	config, err := clientcmd.BuildConfigFromFlags("", filepath.Join(rt.GetWorkDir(), fmt.Sprintf("config-%s", rt.GetObjName())))
	if err != nil {
		return err
	}
	config.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	return PrepareExistingInferenceTenants(ctx, client)
}

func PrepareExistingInferenceTenants(ctx context.Context, client kubernetes.Interface) error {
	namespaces, err := client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{LabelSelector: "network.ani.io/managed-by=ani-network-service,ani.io/resource-tenant-id", FieldSelector: "status.phase=Active"})
	if err != nil || len(namespaces.Items) == 0 {
		return err
	}
	const system = "ani-system"
	deployment, err := client.AppsV1().Deployments(system).Get(ctx, "ani-inference-service", metav1.GetOptions{})
	if err != nil {
		return err
	}
	resource, err := client.AppsV1().Deployments(system).Get(ctx, "ani-resource-service", metav1.GetOptions{})
	if err != nil {
		return err
	}
	var runtimeAccount, roleName, caName string
	for _, container := range deployment.Spec.Template.Spec.Containers {
		if container.Name != "inference" {
			continue
		}
		for _, variable := range container.Env {
			switch variable.Name {
			case "ANI_KUBERNETES_SERVICE_ACCOUNT":
				runtimeAccount = variable.Value
			case "ANI_TENANT_RUNTIME_ROLE":
				roleName = variable.Value
			case "ANI_MODEL_DOWNLOAD_CA_CONFIGMAP":
				caName = variable.Value
			}
		}
	}
	role, err := client.RbacV1().Roles(system).Get(ctx, roleName, metav1.GetOptions{})
	if err != nil {
		return err
	}
	account, err := client.CoreV1().ServiceAccounts(system).Get(ctx, runtimeAccount, metav1.GetOptions{})
	if err != nil {
		return err
	}
	var ca *corev1.ConfigMap
	if caName != "" {
		ca, err = client.CoreV1().ConfigMaps(system).Get(ctx, caName, metav1.GetOptions{})
		if err != nil {
			return err
		}
	}
	force := true
	options := metav1.PatchOptions{FieldManager: "ani-installer", Force: &force}
	for _, namespace := range namespaces.Items {
		if namespace.DeletionTimestamp != nil {
			continue
		}
		name := namespace.Name
		runtimeRole := &rbacv1.Role{TypeMeta: metav1.TypeMeta{APIVersion: "rbac.authorization.k8s.io/v1", Kind: "Role"}, ObjectMeta: metav1.ObjectMeta{Name: role.Name, Namespace: name}, Rules: role.Rules}
		pullRole := &rbacv1.Role{TypeMeta: metav1.TypeMeta{APIVersion: "rbac.authorization.k8s.io/v1", Kind: "Role"}, ObjectMeta: metav1.ObjectMeta{Name: "ani-resource-image-pull", Namespace: name}, Rules: []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get", "create", "update"}}}}
		for _, item := range []*rbacv1.Role{runtimeRole, pullRole} {
			data, err := json.Marshal(item)
			if err != nil {
				return err
			}
			if _, err := client.RbacV1().Roles(name).Patch(ctx, item.Name, types.ApplyPatchType, data, options); err != nil {
				return err
			}
		}
		for _, item := range []struct{ role, account string }{{role.Name, deployment.Spec.Template.Spec.ServiceAccountName}, {pullRole.Name, resource.Spec.Template.Spec.ServiceAccountName}} {
			binding := &rbacv1.RoleBinding{TypeMeta: metav1.TypeMeta{APIVersion: "rbac.authorization.k8s.io/v1", Kind: "RoleBinding"}, ObjectMeta: metav1.ObjectMeta{Name: item.role, Namespace: name}, RoleRef: rbacv1.RoleRef{APIGroup: "rbac.authorization.k8s.io", Kind: "Role", Name: item.role}, Subjects: []rbacv1.Subject{{Kind: "ServiceAccount", Name: item.account, Namespace: system}}}
			data, err := json.Marshal(binding)
			if err != nil {
				return err
			}
			if _, err := client.RbacV1().RoleBindings(name).Patch(ctx, binding.Name, types.ApplyPatchType, data, options); err != nil {
				return err
			}
		}
		noToken := false
		tenantAccount := &corev1.ServiceAccount{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ServiceAccount"}, ObjectMeta: metav1.ObjectMeta{Name: account.Name, Namespace: name}, AutomountServiceAccountToken: &noToken, ImagePullSecrets: account.ImagePullSecrets}
		data, err := json.Marshal(tenantAccount)
		if err != nil {
			return err
		}
		if _, err := client.CoreV1().ServiceAccounts(name).Patch(ctx, account.Name, types.ApplyPatchType, data, options); err != nil {
			return err
		}
		if ca != nil {
			tenantCA := &corev1.ConfigMap{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"}, ObjectMeta: metav1.ObjectMeta{Name: ca.Name, Namespace: name}, Data: ca.Data, BinaryData: ca.BinaryData}
			data, err := json.Marshal(tenantCA)
			if err != nil {
				return err
			}
			if _, err := client.CoreV1().ConfigMaps(name).Patch(ctx, ca.Name, types.ApplyPatchType, data, options); err != nil {
				return err
			}
		}
	}
	return nil
}
