/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package milvus

import (
	"fmt"

	anishared "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/internal/shared"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

const RgwServiceHost = "rook-ceph-rgw-ani-store.rook-ceph.svc.cluster.local"

func PrepareMilvusRGW(rt connector.Runtime, conf *common.KubeConf, cfg MilvusValues) error {
	if conf.Arg.StorageMode != "ceph" {
		return fmt.Errorf("Milvus RGW requires --with-local-storage ceph")
	}
	if cfg.ExternalS3.Bucket != "ani-milvus-objects" {
		return fmt.Errorf("Milvus RGW requires bucket ani-milvus-objects")
	}
	replicas := conf.Cluster.Storage.Ceph.ReplicaSize
	if replicas == 0 {
		replicas = len(conf.Cluster.Storage.Ceph.Nodes)
		if replicas > 3 {
			replicas = 3
		}
	}
	if replicas < 1 || replicas > len(conf.Cluster.Storage.Ceph.Nodes) {
		return fmt.Errorf("invalid Ceph RGW replica count")
	}
	runner := anishared.NewLocalRunner(rt)
	chart := anishared.MaterialPath(rt, "ani/charts/ani-ceph-rgw")
	cmds := []string{
		"helm upgrade --install ani-ceph-rgw " + chart + " --namespace rook-ceph" + fmt.Sprintf(" --set objectStore.replicaSize=%d", replicas) + " --wait --timeout 20m",
		"kubectl wait --for=condition=Ready --timeout=600s -n rook-ceph certificate/ani-rgw-server",
		"kubectl -n rook-ceph wait cephobjectstore/ani-store --for=jsonpath=.status.phase=Ready --timeout=1200s",
	}
	for _, cmd := range cmds {
		if _, err := runner.Cmd(cmd, true); err != nil {
			return fmt.Errorf("prepare Milvus RGW: %w", err)
		}
	}
	return nil
}
