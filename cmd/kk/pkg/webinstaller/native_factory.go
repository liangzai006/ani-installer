package webinstaller

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/sirupsen/logrus"
)

// NativeRuntimeFactory constructs the four original KK runtimes after read-only preflight.
func NativeRuntimeFactory(_ context.Context, cfg *Config, req WorkerRequest) (Runtimes, error) {
	work, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return Runtimes{}, fmt.Errorf("invalid work directory")
	}
	base, err := filepath.Abs(filepath.Dir(os.Args[0]))
	if err != nil || filepath.Join(base, common.KubeKey) != work {
		return Runtimes{}, fmt.Errorf("work directory must be the native kubekey directory")
	}
	f, err := os.CreateTemp(filepath.Join(work, ".kk-web"), ".worker-config-*.yaml")
	if err != nil {
		return Runtimes{}, fmt.Errorf("worker configuration unavailable")
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return Runtimes{}, fmt.Errorf("worker configuration unavailable")
	}
	if _, err = f.Write(cfg.YAML); err != nil {
		f.Close()
		return Runtimes{}, fmt.Errorf("worker configuration unavailable")
	}
	if err = f.Close(); err != nil {
		return Runtimes{}, fmt.Errorf("worker configuration unavailable")
	}
	args := common.Argument{FilePath: name, Artifact: req.Artifact, StorageMode: req.StorageMode, SkipConfirmCheck: true, DownloadCommand: func(string, string) string { return "false" }}
	if req.StorageMode == "local" {
		enabled := true
		args.DeployLocalStorage = &enabled
	}
	makeRuntime := func() (*common.KubeRuntime, error) {
		rt, e := common.NewKubeRuntime(common.File, args)
		if e != nil {
			return nil, fmt.Errorf("runtime initialization failed")
		}
		// The worker emits module logs through the redacted protocol hook.
		if logger.Log != nil {
			if l, ok := logger.Log.FieldLogger.(*logrus.Logger); ok {
				l.ReplaceHooks(make(logrus.LevelHooks))
				l.SetOutput(io.Discard)
			}
		}
		return rt, nil
	}
	var r Runtimes
	if r.Dependencies, err = makeRuntime(); err != nil {
		return Runtimes{}, err
	}
	if r.Registry, err = makeRuntime(); err != nil {
		return Runtimes{}, err
	}
	if r.Images, err = makeRuntime(); err != nil {
		return Runtimes{}, err
	}
	if r.Cluster, err = makeRuntime(); err != nil {
		return Runtimes{}, err
	}
	return r, nil
}
