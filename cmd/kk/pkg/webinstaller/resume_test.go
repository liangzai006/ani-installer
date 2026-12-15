package webinstaller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/clusteridentity"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/files"
	kkube "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/kubernetes"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

func resumeFixture(t *testing.T, stage int, id string) (*RunState, *Config, string) {
	t.Helper()
	dir := t.TempDir()
	artifact := filepath.Join(dir, "artifact")
	if err := os.WriteFile(artifact, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfig([]byte("apiVersion: kubekey.kubesphere.io/v1alpha2\nkind: Cluster\nmetadata:\n  name: ani\nspec: {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	lock, err := MakeConfigLock(cfg, artifact, "ceph")
	if err != nil {
		t.Fatal(err)
	}
	s := NewRunState(lock)
	s.Status = Running
	for i := 0; i < stage-1; i++ {
		s.Stages[i].Status = Succeeded
		for j := range s.Stages[i].Steps {
			s.Stages[i].Steps[j].Status = Succeeded
		}
	}
	s.Stages[stage-1].Status = Running
	for i := range s.Stages[stage-1].Steps {
		step := &s.Stages[stage-1].Steps[i]
		if step.ID == id {
			step.Status = Running
			break
		}
		step.Status = Succeeded
	}
	if s.completedSteps()["C24"] {
		s.Config.ClusterUID = "uid-1"
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(s); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err = reopened.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return s, cfg, artifact
}
func TestResumePlansAndDrift(t *testing.T) {
	for _, tc := range []struct {
		stage  int
		failed string
	}{
		{3, "D03"}, {4, "P02"}, {5, "C20"}, {5, "C27"}, {6, "C30"},
		{7, "C61"}, {8, "C70"}, {8, "C74"}, {8, "C79"},
	} {
		t.Run(tc.failed, func(t *testing.T) {
			s, cfg, artifact := resumeFixture(t, tc.stage, tc.failed)
			obs := ClusterObservation{Known: true, Exists: s.Config.ClusterUID != "", UID: s.Config.ClusterUID}
			plan, err := PlanResume(s, cfg, artifact, "ceph", obs)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Stage != tc.stage || plan.StepID != tc.failed || !plan.RequiresReconcile {
				t.Fatalf("unexpected plan: %+v", plan)
			}
			if obs.Exists {
				drift := obs
				drift.UID = "other-cluster"
				if _, err := PlanResume(s, cfg, artifact, "ceph", drift); !errors.Is(err, ErrResumeBlocked) {
					t.Fatal("changed cluster UID accepted")
				}
			}
			if _, err = PlanResume(s, cfg, artifact, "ceph", ClusterObservation{}); !errors.Is(err, ErrResumeBlocked) {
				t.Fatal("unknown cluster accepted")
			}
			cfg.SHA256 = "changed"
			if _, err = PlanResume(s, cfg, artifact, "ceph", obs); !errors.Is(err, ErrTopologyChanged) {
				t.Fatal("changed config accepted")
			}
			cfg.SHA256 = s.Config.SHA256
			if err = os.WriteFile(artifact, []byte("different size"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = PlanResume(s, cfg, artifact, "ceph", obs); !errors.Is(err, ErrTopologyChanged) {
				t.Fatal("changed artifact accepted")
			}
		})
	}
}

func TestResumeBetweenStagesAndAtReadiness(t *testing.T) {
	s, cfg, artifact := resumeFixture(t, 6, "")
	obs := ClusterObservation{Known: true, Exists: true, UID: "uid-1"}
	plan, err := PlanResume(s, cfg, artifact, "ceph", obs)
	if err != nil || plan.Stage != 6 || plan.StepID != "" {
		t.Fatalf("expected only the readiness gate, got %+v: %v", plan, err)
	}
	s.Stages[5].Status = Succeeded
	plan, err = PlanResume(s, cfg, artifact, "ceph", obs)
	if err != nil || plan.Stage != 7 || plan.StepID != "C36" {
		t.Fatalf("expected the first infrastructure module, got %+v: %v", plan, err)
	}
}

func TestCanRetryStep(t *testing.T) {
	s, _, _ := resumeFixture(t, 3, "D01")
	if err := CanRetryStep(s, 3, "D01"); err == nil {
		t.Fatal("retry accepted before reconciliation")
	}
	s.Resume.RequiresReconcile = false
	if err := CanRetryStep(s, 3, "D01"); err != nil {
		t.Fatal(err)
	}
	s.Status = Running
	if err := CanRetryStep(s, 3, "D01"); err == nil {
		t.Fatal("running retry accepted")
	}
	s.Status = Failed
	s.Stages[2].Steps[0].SafeRetry = false
	if err := CanRetryStep(s, 3, "D01"); err == nil {
		t.Fatal("unsafe retry accepted")
	}
}

func TestModelDevResumeFromLegacyState(t *testing.T) {
	s, cfg, artifact := resumeFixture(t, 8, "C74")
	_, step, err := s.findStep(8, "C74")
	if err != nil {
		t.Fatal(err)
	}
	step.SafeRetry = false
	normalizeState(s)
	plan, err := PlanResume(s, cfg, artifact, "ceph", ClusterObservation{Known: true, Exists: true, UID: "uid-1"})
	if err != nil || plan.StepID != "C74" {
		t.Fatalf("expected resume at ModelDev, got %+v: %v", plan, err)
	}
}

func TestRestoreExecutorAtVerifiedModuleBoundary(t *testing.T) {
	s, cfg, artifact := resumeFixture(t, 3, "D03")
	store, err := OpenStore(filepath.Dir(artifact))
	if err != nil {
		t.Fatal(err)
	}
	runtime := func() *common.KubeRuntime { return &common.KubeRuntime{Cluster: &api.ClusterSpec{}} }
	r := Runtimes{runtime(), runtime(), runtime(), runtime()}
	e, err := NewExecutor(r, ExecutorOptions{Artifact: artifact, WorkDir: filepath.Dir(artifact), LogDir: t.TempDir(), StorageMode: "ceph", Store: store})
	if err != nil {
		t.Fatal(err)
	}
	obs := ClusterObservation{Known: true}
	plan, err := PlanResume(s, cfg, artifact, "ceph", obs)
	if err != nil {
		t.Fatal(err)
	}
	if err := RestoreExecutor(context.Background(), e, s, plan, obs); err != nil {
		t.Fatal(err)
	}
	state, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if state.Resume.RequiresReconcile || state.Stages[2].Steps[2].Status != Pending || e.next != 3 {
		t.Fatal("verified module boundary was not restored")
	}
	// A fresh executor must not reconnect or unpack again after D03 fails.
	for i := range e.stages[3][0].source.modules {
		e.stages[3][0].source.modules[i] = &stubModule{}
	}
	results, err := e.RunStage(context.Background(), 3)
	if err != nil || len(results) != 3 || results[0].ID != "D03" || results[2].ID != "D05" {
		t.Fatalf("unexpected resumed steps: %+v, %v", results, err)
	}
}
func TestObserveClusterIsReadOnlyAndNoIdentityFallback(t *testing.T) {
	client := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: types.UID("uid-1")}})
	obs, err := ObserveCluster(context.Background(), client, "private-kubeconfig")
	if err != nil {
		t.Fatal(err)
	}
	if obs.UID != "uid-1" || obs.RegisteredIdentity != nil {
		t.Fatal("missing registration was treated as registered")
	}
	for _, action := range client.Actions() {
		if action.GetVerb() != "get" && action.GetVerb() != "list" {
			t.Fatalf("write action %s", action.GetVerb())
		}
	}
	_, err = client.CoreV1().ConfigMaps(clusteridentity.Namespace).Create(context.Background(), &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: clusteridentity.ConfigMap, Namespace: clusteridentity.Namespace}, Data: map[string]string{"cluster.json": `{"cluster_id":"business-id"}`}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	obs, err = ObserveCluster(context.Background(), client, "")
	if err != nil || obs.RegisteredIdentity == nil || obs.RegisteredIdentity.ClusterID != "business-id" {
		t.Fatal("registered identity not read")
	}
}

func TestHydrateUsesOnlyObservedValues(t *testing.T) {
	c := cache.NewCache()
	rt := &common.KubeRuntime{Cluster: &api.ClusterSpec{}}
	obs := ClusterObservation{Known: true, Exists: true, UID: "uid-1", Version: "v1.35.0", NodesInfo: map[string]string{"node1": "v1.35.0"}}
	opts := HydrateOptions{Runtime: rt, PipelineCache: c, ClusterStatus: true, Registration: true, Observation: obs}
	if err := Hydrate(context.Background(), opts); err == nil {
		t.Fatal("missing registered identity was accepted")
	}
	if _, ok := c.Get(common.ClusterStatus); ok {
		t.Fatal("cache was modified before identity was verified")
	}
	opts.Observation.RegisteredIdentity = &clusteridentity.Identity{ClusterID: "business-id"}
	if err := Hydrate(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	v, ok := c.Get(common.ClusterStatus)
	if !ok {
		t.Fatal("cluster status missing")
	}
	status := v.(*kkube.KubernetesStatus)
	if status.BootstrapToken != "" || status.CertificateKey != "" || status.NodesInfo["node1"] != "v1.35.0" {
		t.Fatal("hydrate created join credentials or lost node information")
	}
	id, ok := c.Get("ani-cluster-identity")
	if !ok || id.(*clusteridentity.Identity).ClusterID != "business-id" {
		t.Fatal("registered identity missing")
	}
}

func TestHydrateMissingBinaryDoesNotWrite(t *testing.T) {
	rt := &common.KubeRuntime{Cluster: &api.ClusterSpec{Hosts: []api.HostCfg{{Name: "node1", Arch: "amd64"}}}}
	path := files.NewKubeBinary("kubeadm", "amd64", api.DefaultKubeVersion, rt.GetWorkDir(), nil).Path()
	_, before := os.Stat(path)
	if err := Hydrate(context.Background(), HydrateOptions{Runtime: rt, PipelineCache: cache.NewCache(), Binaries: true}); err == nil {
		t.Fatal("missing binary was accepted")
	}
	_, after := os.Stat(path)
	if !os.IsNotExist(before) || !os.IsNotExist(after) {
		t.Fatal("binary path was changed")
	}
}
func TestRedactor(t *testing.T) {
	r := newRedactor(nil)
	r.add("ssh-password")
	for _, line := range []string{"ssh-password", "abcdef.0123456789abcdef", "postgres://admin:db-password@db/platform", "-----BEGIN PRIVATE KEY-----", "private-key-body", "-----END PRIVATE KEY-----"} {
		out := r.line(line)
		if out == line {
			t.Fatalf("sensitive line was not redacted")
		}
	}
}
