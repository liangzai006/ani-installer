/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package shared

import (
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/clusteridentity"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
)

func CachedClusterIdentity(c *cache.Cache) *clusteridentity.Identity {
	if c == nil {
		return nil
	}
	value, _ := c.Get("ani-cluster-identity")
	identity, _ := value.(*clusteridentity.Identity)
	return identity
}

func SetClusterValue(values map[string]interface{}, value interface{}, path ...string) {
	current := values
	for _, key := range path[:len(path)-1] {
		next, ok := current[key].(map[string]interface{})
		if !ok {
			next = map[string]interface{}{}
			current[key] = next
		}
		current = next
	}
	current[path[len(path)-1]] = value
}
