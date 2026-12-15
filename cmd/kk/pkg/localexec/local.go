package localexec

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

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

func New(rt connector.Runtime) Runner { return &runner{runtime: rt} }

// Use the binaries and target kubeconfig already prepared by native KubeKey.
func (r *runner) Cmd(command string, printOutput bool) (string, error) {
	rt := r.runtime.(*common.KubeRuntime)
	helm := files.NewKubeBinary("helm", runtime.GOARCH, api.DefaultHelmVersion, rt.GetWorkDir(), nil).Path()
	kubectl := files.NewKubeBinary("kubectl", runtime.GOARCH, rt.Cluster.Kubernetes.Version, rt.GetWorkDir(), nil).Path()
	cmd := exec.Command("/bin/bash", "-c", command)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+filepath.Join(rt.GetWorkDir(), "config-"+rt.GetObjName()),
		"PATH="+filepath.Dir(helm)+":"+filepath.Dir(kubectl)+":"+os.Getenv("PATH"))
	if printOutput && rt.InstallOutput != nil {
		var output bytes.Buffer
		cmd.Stdout = io.MultiWriter(&output, rt.InstallOutput)
		cmd.Stderr = cmd.Stdout
		err := cmd.Run()
		return output.String(), err
	}
	output, err := cmd.CombinedOutput()
	if printOutput && len(output) > 0 {
		logger.Log.Infof("stdout: [LocalHost]\n%s", output)
	}
	return string(output), err
}
