package webinstaller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/artifact"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/ending"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/pipeline"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/localexec"
	"github.com/sirupsen/logrus"
)

func runtimeWithTestArchive(t *testing.T) *common.KubeRuntime {
	t.Helper()
	dir := t.TempDir()
	rt := &common.KubeRuntime{Cluster: &api.ClusterSpec{}, Arg: common.Argument{Artifact: filepath.Join(dir, "artifact.tar.gz")}}
	// The native runtime locates its work directory next to the kk executable.
	executable := os.Args[0]
	os.Args[0] = filepath.Join(dir, "kk")
	err := rt.GenerateWorkDir()
	os.Args[0] = executable
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	names := []string{"first.yaml", "second.yaml"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := util.Tar(source, rt.Arg.Artifact, source); err != nil {
		t.Fatal(err)
	}
	return rt
}

type stubModule struct {
	module.BaseModule
	calls        int
	failOnce     bool
	lines        []string
	outputChunks []string
	execute      func(*common.KubeRuntime) error
}

func (m *stubModule) Run(r *ending.ModuleResult) {
	m.calls++
	var err error
	if m.execute != nil {
		err = m.execute(m.Runtime.(*common.KubeRuntime))
	}
	for _, line := range m.lines {
		logger.Log.Infof("%s", line)
	}
	for _, chunk := range m.outputChunks {
		_, _ = io.WriteString(m.Runtime.(*common.KubeRuntime).InstallOutput, chunk)
	}
	if err != nil {
		r.ErrResult(err)
	} else if m.failOnce && m.calls == 1 {
		r.ErrResult(errors.New("failed"))
	} else {
		r.NormalResult()
	}
}

func TestModuleLogsPreserveOutput(t *testing.T) {
	old := logger.Log
	l := logrus.New()
	l.SetOutput(io.Discard)
	logger.Log = &logger.KubeKeyLog{FieldLogger: l}
	defer func() { logger.Log = old }()
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState(ConfigLock{})
	state.Stages[0].Status, state.Stages[1].Status = Succeeded, Succeeded
	state.Stages[2].Steps = []StepState{{ID: "C01", Status: Pending, SafeRetry: true}}
	if err := store.Create(state); err != nil {
		t.Fatal(err)
	}
	secrets := []string{"ssh-secret-293", "abcdef.0123456789abcdef", "postgres://admin:db-secret@db/app", "key-body-value"}
	m := &stubModule{lines: []string{secrets[0], secrets[1], secrets[2], "stdout: [LocalHost]\n-----BEGIN PRIVATE KEY-----\n" + secrets[3] + "\n-----END PRIVATE KEY-----\nHelm finished\n"}}
	digest := strings.Repeat("a", 64)
	m.outputChunks = []string{
		"password=ssh-secret-", "293\n",
		"images/blobs/sha256/" + digest + "\n",
		"Copying blob sha256:" + digest + "\n",
		"--certificate-key " + digest + "\n",
		"Last output without newline",
	}
	rt := runtimeWithTestArchive(t)
	var commandErr error
	var output string
	m.execute = func(rt *common.KubeRuntime) error {
		unarchive := new(artifact.UnArchive)
		unarchive.AutoAssert(rt)
		if err := unarchive.Execute(rt); err != nil {
			return err
		}
		output, commandErr = localexec.New(rt).Cmd("echo command-stdout; echo command-stderr password="+secrets[0]+" >&2; exit 7", true)
		if commandErr != nil {
			return fmt.Errorf("%s: %w", secrets[0], commandErr)
		}
		return nil
	}
	p := &managedPipeline{pipeline: &pipeline.Pipeline{Name: "test", Runtime: rt, SkipPrintLogo: true}, modules: []module.Module{m}, prefix: "C"}
	var events []string
	e := &Executor{options: ExecutorOptions{LogDir: dir, Store: store, OnEvent: func(event Event) { events = append(events, event.Line) }}, next: 3, completed: map[string]bool{}, stages: map[int][]stageSection{3: {{source: p, start: 0, end: 1}}}}
	results, runErr := e.RunStage(context.Background(), 3)
	var exitErr *exec.ExitError
	if !errors.As(commandErr, &exitErr) || exitErr.ExitCode() != 7 {
		t.Fatalf("local command returned %v, want exit code 7", commandErr)
	}
	if runErr == nil || len(results) != 1 || results[0].Status != "Failed" {
		t.Fatalf("failed command returned results %v, stage error %v", results, runErr)
	}
	if output != "command-stdout\ncommand-stderr password="+secrets[0]+"\n" {
		t.Fatalf("unexpected combined command output %q", output)
	}
	log, err := os.ReadFile(filepath.Join(dir, "stage-3", "C01.log"))
	if err != nil {
		t.Fatal(err)
	}
	stateBytes, err := os.ReadFile(filepath.Join(dir, ".kk-web", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Helm finished", "images/blobs/sha256/" + digest, "Copying blob sha256:" + digest,
		"--certificate-key " + digest, "Last output without newline",
		"command-stdout", "command-stderr password=" + secrets[0],
	}
	want = append(want, secrets...)
	for _, name := range []string{"first.yaml", "second.yaml"} {
		path := filepath.Join(rt.GetWorkDir(), name)
		if content, err := os.ReadFile(path); err != nil || string(content) != name {
			t.Fatalf("extracted %s contains %q, error %v", name, content, err)
		}
		want = append(want, path)
	}
	for _, line := range want {
		if !strings.Contains(string(log), line) || !strings.Contains(strings.Join(events, "\n"), line) {
			t.Fatalf("output missing from step log or events: %s", line)
		}
	}
	combined := string(stateBytes) + runErr.Error()
	for _, secret := range secrets {
		if strings.Contains(combined, secret) {
			t.Fatal("credential appeared in state or error")
		}
	}
}
func TestStageRetryKeepsCompletedModules(t *testing.T) {
	rt := &common.KubeRuntime{}
	first := &stubModule{}
	second := &stubModule{failOnce: true}
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState(ConfigLock{})
	state.Stages[0].Status, state.Stages[1].Status = Succeeded, Succeeded
	state.Stages[2].Steps = []StepState{{ID: "C01", Status: Pending, SafeRetry: true}, {ID: "C02", Status: Pending, SafeRetry: true}}
	if err := store.Create(state); err != nil {
		t.Fatal(err)
	}
	p := &managedPipeline{pipeline: &pipeline.Pipeline{Name: "test", Runtime: rt, SkipPrintLogo: true}, modules: []module.Module{first, second}, prefix: "C"}
	e := &Executor{options: ExecutorOptions{LogDir: dir, Store: store}, next: 3, completed: map[string]bool{}, stages: map[int][]stageSection{3: {{source: p, start: 0, end: 2}}}}
	if _, err := e.RunStage(context.Background(), 4); err == nil {
		t.Fatal("allowed out-of-order stage")
	}
	if _, err := e.RunStage(context.Background(), 3); err == nil {
		t.Fatal("expected first failure")
	}
	if _, err := e.RunStage(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
	if first.calls != 1 || second.calls != 2 {
		t.Fatalf("retry counts: first=%d second=%d", first.calls, second.calls)
	}
}
