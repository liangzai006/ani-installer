package webinstaller

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/ending"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/pipeline"
	"github.com/sirupsen/logrus"
)

type stubModule struct {
	module.BaseModule
	calls        int
	failOnce     bool
	lines        []string
	outputChunks []string
	errorMessage string
}

func (m *stubModule) Run(r *ending.ModuleResult) {
	m.calls++
	for _, line := range m.lines {
		logger.Log.Infof("%s", line)
	}
	for _, chunk := range m.outputChunks {
		_, _ = io.WriteString(m.Runtime.(*common.KubeRuntime).InstallOutput, chunk)
	}
	if m.failOnce && m.calls == 1 {
		message := m.errorMessage
		if message == "" {
			message = "failed"
		}
		r.ErrResult(fmt.Errorf("%s", message))
	} else {
		r.NormalResult()
	}
}

func TestModuleEventsAndErrorsHideCredentials(t *testing.T) {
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
	m := &stubModule{failOnce: true, errorMessage: secrets[0], lines: []string{secrets[0], secrets[1], secrets[2], "stdout: [LocalHost]\n-----BEGIN PRIVATE KEY-----\n" + secrets[3] + "\n-----END PRIVATE KEY-----\nHelm finished\n"}}
	m.outputChunks = []string{"password=ssh-secret-", "293\nCopying blob sha256:123\n", "Last output without newline"}
	p := &managedPipeline{pipeline: &pipeline.Pipeline{Name: "test", Runtime: &common.KubeRuntime{}, SkipPrintLogo: true}, modules: []module.Module{m}, prefix: "C"}
	var events []string
	cfg := &Config{Cluster: api.Cluster{Spec: api.ClusterSpec{Hosts: []api.HostCfg{{Password: secrets[0]}}}}}
	e := &Executor{options: ExecutorOptions{LogDir: dir, Store: store, OnEvent: func(event Event) { events = append(events, event.Line) }}, redactor: newRedactor(cfg), next: 3, completed: map[string]bool{}, stages: map[int][]stageSection{3: {{source: p, start: 0, end: 1}}}}
	_, runErr := e.RunStage(context.Background(), 3)
	if runErr == nil {
		t.Fatal("expected failure")
	}
	log, err := os.ReadFile(filepath.Join(dir, "stage-3", "C01.log"))
	if err != nil {
		t.Fatal(err)
	}
	stateBytes, err := os.ReadFile(filepath.Join(dir, ".kk-web", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Helm finished", "Copying blob sha256:123", "Last output without newline"} {
		if !strings.Contains(string(log), line) || !strings.Contains(strings.Join(events, "\n"), line) {
			t.Fatalf("output missing from step log or events: %s", line)
		}
	}
	combined := string(log) + string(stateBytes) + strings.Join(events, "\n") + runErr.Error()
	for _, secret := range secrets {
		if strings.Contains(combined, secret) {
			t.Fatal("credential appeared in log, event, state, or error")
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
