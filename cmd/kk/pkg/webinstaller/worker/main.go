package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/webinstaller"
)

func main() {
	syscall.CloseOnExec(3)
	out := os.NewFile(uintptr(3), "worker-events")
	if out == nil {
		os.Exit(1)
	}
	defer out.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	if err := webinstaller.ServeWorker(ctx, os.Stdin, out, webinstaller.NativeRuntimeFactory); err != nil {
		code := "worker_failed"
		switch {
		case errors.Is(err, webinstaller.ErrWorkDirLocked):
			code = "workdir_locked"
		case errors.Is(err, webinstaller.ErrTopologyChanged):
			code = "topology_changed"
		case errors.Is(err, webinstaller.ErrArtifactUnavailable):
			code = "artifact_unavailable"
		case errors.Is(err, webinstaller.ErrResumeBlocked):
			code = "resume_blocked"
		}
		_ = json.NewEncoder(out).Encode(webinstaller.WorkerMessage{Error: code})
		os.Exit(1)
	}
}
