package webinstaller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateTransitionsAndRecovery(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := NewRunState(ConfigLock{SHA256: "config", TopologySHA256: "topology"})
	if err = store.Create(s); err != nil {
		t.Fatal(err)
	}
	if err = store.Update(func(s *RunState) error { return s.BeginStage(2) }); err == nil {
		t.Fatal("allowed stage 2 before stage 1")
	}
	for _, stage := range []int{1, 2} {
		if err = store.Update(func(s *RunState) error {
			if err := s.BeginStage(stage); err != nil {
				return err
			}
			return s.EndStage(stage, false)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err = store.Update(func(s *RunState) error { return s.BeginStage(3) }); err != nil {
		t.Fatal(err)
	}
	if err = store.Update(func(s *RunState) error { return s.BeginStep(3, "D02") }); err == nil {
		t.Fatal("allowed out-of-order step")
	}
	if err = store.Update(func(s *RunState) error { return s.BeginStep(3, "D01") }); err != nil {
		t.Fatal(err)
	}
	if err = store.Update(func(s *RunState) error { return s.EndStep(3, "D01", true, "native_skip_condition", nil, false) }); err != nil {
		t.Fatal(err)
	}
	if err = store.Update(func(s *RunState) error { return s.BeginStep(3, "D02") }); err != nil {
		t.Fatal(err)
	}
	view, err := ReadState(dir)
	if err != nil || view.Status != Running || view.Stages[2].Steps[1].Status != Running {
		t.Fatal("read-only view changed the active run")
	}
	st, err := os.Stat(filepath.Join(dir, ".kk-web", "state.json"))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("state mode %v: %v", st, err)
	}
	d, err := os.Stat(filepath.Join(dir, ".kk-web"))
	if err != nil || d.Mode().Perm() != 0700 {
		t.Fatalf("directory mode %v: %v", d, err)
	}
	reopened, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := reopened.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != Failed || snap.Stages[2].Status != Failed || snap.Stages[2].Steps[1].Error.Code != "interrupted" || !snap.Resume.RequiresReconcile {
		t.Fatalf("recovery: %+v", snap)
	}
	if !snap.Stages[2].Steps[0].Skipped || snap.Stages[2].Steps[0].Status != Succeeded {
		t.Fatal("skip not recorded as success")
	}
	if snap.Stages[2].Steps[0].NodeObservation != "unavailable" {
		t.Fatal("missing node observations were not marked unavailable")
	}
}
func TestStateDoesNotContainCredentials(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "artifact.tar.gz")
	if err := os.WriteFile(artifact, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	secrets := []string{"ssh-secret-293", "ssh-private-key-293", "registry-secret-293", "abcdef.0123456789abcdef", strings.Repeat("a", 64), "postgres://admin:db-secret-293@db/platform", "-----BEGIN PRIVATE KEY----- cert-private-body -----END PRIVATE KEY-----"}
	raw := "apiVersion: kubekey.kubesphere.io/v1alpha2\nkind: Cluster\nmetadata:\n  name: ani\nspec:\n  hosts:\n  - name: node1\n    password: " + secrets[0] + "\n    privateKey: " + secrets[1] + "\n  registry:\n    auths:\n      docker.ani.local:\n        username: admin\n        password: " + secrets[2] + "\n  system:\n    preInstall:\n    - name: example\n      bash: '" + secrets[3] + " " + secrets[4] + " " + secrets[5] + " " + secrets[6] + "'\n"
	cfg, err := ParseConfig([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	lock, err := MakeConfigLock(cfg, artifact, "ceph")
	if err != nil {
		t.Fatal(err)
	}
	s := NewRunState(lock)
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(s); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".kk-web", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if strings.Contains(string(data), secret) {
			t.Fatalf("state contains credential")
		}
	}
}
