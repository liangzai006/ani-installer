package webinstaller

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/sirupsen/logrus"
)

// nativeRuntimes constructs the four original KK runtimes after read-only preflight.
func nativeRuntimes(cfg *Config, req installRequest) (Runtimes, error) {
	work, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return Runtimes{}, fmt.Errorf("invalid work directory")
	}
	base, err := filepath.Abs(filepath.Dir(os.Args[0]))
	if err != nil || filepath.Join(base, common.KubeKey) != work {
		return Runtimes{}, fmt.Errorf("work directory must match the ANI Installer working directory")
	}
	f, err := os.CreateTemp(filepath.Join(work, ".ani-web"), ".install-config-*.yaml")
	if err != nil {
		return Runtimes{}, fmt.Errorf("installation configuration unavailable")
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return Runtimes{}, fmt.Errorf("installation configuration unavailable")
	}
	if _, err = f.Write(cfg.YAML); err != nil {
		f.Close()
		return Runtimes{}, fmt.Errorf("installation configuration unavailable")
	}
	if err = f.Close(); err != nil {
		return Runtimes{}, fmt.Errorf("installation configuration unavailable")
	}
	args := common.Argument{FilePath: name, Artifact: req.Artifact, StorageMode: req.StorageMode, SkipConfirmCheck: true, DownloadCommand: func(string, string) string { return "false" }}
	makeRuntime := func() (*common.KubeRuntime, error) {
		rt, e := common.NewKubeRuntime(common.File, args)
		if e != nil {
			return nil, fmt.Errorf("runtime initialization failed")
		}
		// The Web log hook forwards module output to the terminal and UI.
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
