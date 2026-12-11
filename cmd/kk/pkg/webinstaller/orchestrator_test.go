package webinstaller

import (
	"fmt"
	"testing"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/ending"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/pipeline"
)

type stubModule struct {
	module.BaseModule
	calls    int
	failOnce bool
}

func (m *stubModule) Run(r *ending.ModuleResult) {
	m.calls++
	if m.failOnce && m.calls == 1 {
		r.ErrResult(fmt.Errorf("failed"))
	} else {
		r.NormalResult()
	}
}
func TestStageRetryKeepsCompletedModules(t *testing.T) {
	rt := &common.KubeRuntime{}
	first := &stubModule{}
	second := &stubModule{failOnce: true}
	p := &managedPipeline{pipeline: &pipeline.Pipeline{Name: "test", Runtime: rt, SkipPrintLogo: true}, modules: []module.Module{first, second}, prefix: "D"}
	e := &Executor{options: ExecutorOptions{LogDir: t.TempDir()}, next: 3, completed: map[string]bool{}, stages: map[int][]stageSection{3: {{source: p, start: 0, end: 2}}}}
	if _, err := e.RunStage(4); err == nil {
		t.Fatal("allowed out-of-order stage")
	}
	if _, err := e.RunStage(3); err == nil {
		t.Fatal("expected first failure")
	}
	if _, err := e.RunStage(3); err != nil {
		t.Fatal(err)
	}
	if first.calls != 1 || second.calls != 2 {
		t.Fatalf("retry counts: first=%d second=%d", first.calls, second.calls)
	}
}
