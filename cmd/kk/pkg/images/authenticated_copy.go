/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package images

import (
	"context"
	"io"

	"github.com/containers/image/v5/copy"
	"github.com/containers/image/v5/transports/alltransports"
	"github.com/containers/image/v5/types"
)

// CopyAuthenticatedImage reuses the native artifact/registry copying library,
// with caller-controlled cancellation and credentials kept out of arguments/logs.
// The returned manifest identifies the exact platform image transferred.
func CopyAuthenticatedImage(ctx context.Context, source, destination string, src, dst *types.SystemContext) ([]byte, error) {
	policy, err := getPolicyContext()
	if err != nil {
		return nil, err
	}
	defer policy.Destroy()
	from, err := alltransports.ParseImageName(source)
	if err != nil {
		return nil, err
	}
	to, err := alltransports.ParseImageName(destination)
	if err != nil {
		return nil, err
	}
	return copy.Image(ctx, policy, to, from, &copy.Options{
		SourceCtx: src, DestinationCtx: dst, ReportWriter: io.Discard,
		ImageListSelection: copy.CopySystemImage, PreserveDigests: true,
	})
}
