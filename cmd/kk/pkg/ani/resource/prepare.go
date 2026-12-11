/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package resource

import (
	"encoding/json"
	"fmt"
	"time"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/businessinit"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

func DefaultStorageClass(rt connector.Runtime) (string, error) {
	out, err := anishared.NewLocalRunner(rt).Cmd("kubectl get storageclass -o json", false)
	if err != nil {
		return "", fmt.Errorf("read default storage class: %w", err)
	}
	var classes struct {
		Items []struct {
			Metadata struct {
				Name              string            `json:"name"`
				Annotations       map[string]string `json:"annotations"`
				CreationTimestamp time.Time         `json:"creationTimestamp"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &classes); err != nil {
		return "", fmt.Errorf("parse storage classes: %w", err)
	}
	var selected string
	var newest time.Time
	for _, class := range classes.Items {
		annotations := class.Metadata.Annotations
		if annotations["storageclass.kubernetes.io/is-default-class"] != "true" && annotations["storageclass.beta.kubernetes.io/is-default-class"] != "true" {
			continue
		}
		if selected == "" || class.Metadata.CreationTimestamp.After(newest) || (class.Metadata.CreationTimestamp.Equal(newest) && class.Metadata.Name < selected) {
			selected, newest = class.Metadata.Name, class.Metadata.CreationTimestamp
		}
	}
	if selected == "" {
		return "", fmt.Errorf("default storage class is required")
	}
	return selected, nil
}

type PrepareResourceService struct{ common.KubeAction }

func (a *PrepareResourceService) Execute(rt connector.Runtime) error {
	return businessinit.PrepareResource(rt, a.KubeConf.Cluster.ANI.Public.HarborURL, a.KubeConf.Cluster.ANI.Resource.VPCCIDRs, a.KubeConf.Cluster.ANI)
}
