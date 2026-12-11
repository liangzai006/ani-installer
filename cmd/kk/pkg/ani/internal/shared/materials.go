/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package shared

import (
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/aniassets"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
)

func MaterialPath(rt connector.Runtime, path string) string { return aniassets.Path(rt, path) }

func OptionalMaterialPath(path string, rts ...connector.Runtime) string {
	if len(rts) == 0 {
		return path
	}
	return MaterialPath(rts[0], path)
}
