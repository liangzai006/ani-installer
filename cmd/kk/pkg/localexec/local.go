package localexec

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/files"
)

type Runner interface {
	Cmd(string, bool) (string, error)
}

type runner struct{ runtime connector.Runtime }

type outputHook struct{ fn func(string) }

var currentOutputHook atomic.Pointer[outputHook]

// SetOutputHook enables streaming for commands that opt in to printed output.
// Passing nil restores the original CombinedOutput behavior.
func SetOutputHook(fn func(string)) {
	if fn == nil {
		currentOutputHook.Store(nil)
		return
	}
	currentOutputHook.Store(&outputHook{fn: fn})
}

type lineWriter struct {
	output bytes.Buffer
	line   bytes.Buffer
	hook   func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	_, _ = w.output.Write(p)
	for _, b := range p {
		if b == '\n' {
			w.hook(strings.TrimSuffix(w.line.String(), "\r"))
			w.line.Reset()
		} else {
			_ = w.line.WriteByte(b)
		}
	}
	return len(p), nil
}

func combinedOutput(cmd *exec.Cmd, printOutput bool) ([]byte, error) {
	hook := currentOutputHook.Load()
	if hook == nil || !printOutput {
		return cmd.CombinedOutput()
	}
	w := &lineWriter{hook: hook.fn}
	cmd.Stdout, cmd.Stderr = io.Writer(w), io.Writer(w)
	err := cmd.Run()
	if w.line.Len() > 0 {
		w.hook(strings.TrimSuffix(w.line.String(), "\r"))
	}
	return w.output.Bytes(), err
}

func New(rt connector.Runtime) Runner { return &runner{runtime: rt} }

// Use the binaries and target kubeconfig already prepared by native KubeKey.
func (r *runner) Cmd(command string, printOutput bool) (string, error) {
	rt := r.runtime
	helm := files.NewKubeBinary("helm", runtime.GOARCH, api.DefaultHelmVersion, rt.GetWorkDir(), nil).Path()
	kubectl := files.NewKubeBinary("kubectl", runtime.GOARCH, rt.(*common.KubeRuntime).Cluster.Kubernetes.Version, rt.GetWorkDir(), nil).Path()
	cmd := exec.Command("/bin/bash", "-c", command)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+filepath.Join(rt.GetWorkDir(), "config-"+rt.GetObjName()),
		"PATH="+filepath.Dir(helm)+":"+filepath.Dir(kubectl)+":"+os.Getenv("PATH"))
	output, err := combinedOutput(cmd, printOutput)
	if printOutput && len(output) > 0 {
		logger.Log.Infof("stdout: [LocalHost]\n%s", output)
	}
	return string(output), err
}
