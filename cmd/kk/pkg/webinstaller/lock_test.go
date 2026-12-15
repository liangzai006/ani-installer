package webinstaller

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
)

func TestWorkDirLock(t *testing.T) {
	dir := t.TempDir()
	first, err := AcquireWorkLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = AcquireWorkLock(dir); !errors.Is(err, ErrWorkDirLocked) {
		t.Fatalf("conflict: %v", err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkDirLockHelper$")
	cmd.Env = append(os.Environ(), "KK_LOCK_TEST_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cross-process flock: %s: %v", out, err)
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := AcquireWorkLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	second.Close()
}

func TestWorkDirLockHelper(t *testing.T) {
	dir := os.Getenv("KK_LOCK_TEST_DIR")
	if dir == "" {
		return
	}
	if _, err := AcquireWorkLock(dir); !errors.Is(err, ErrWorkDirLocked) {
		t.Fatalf("expected flock conflict, got %v", err)
	}
}
func TestTopologyLock(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "artifact")
	if err := os.WriteFile(file, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	raw := []byte("apiVersion: kubekey.kubesphere.io/v1alpha2\nkind: Cluster\nmetadata:\n  name: ani\nspec:\n  hosts:\n  - name: node1\n    address: 192.0.2.1\n")
	cfg, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := MakeConfigLock(cfg, file, "ceph")
	if err != nil {
		t.Fatal(err)
	}
	if err = CheckConfigLock(lock, cfg, file, "ceph"); err != nil {
		t.Fatal(err)
	}
	changes := []struct {
		name   string
		change func(*api.ClusterSpec)
	}{
		{"address", func(s *api.ClusterSpec) { s.Hosts[0].Address = "192.0.2.2" }},
		{"roles", func(s *api.ClusterSpec) { s.RoleGroups = map[string][]string{"control-plane": {"node1"}} }},
		{"vip", func(s *api.ClusterSpec) { s.ControlPlaneEndpoint.Address = "192.0.2.10" }},
		{"network", func(s *api.ClusterSpec) { s.Network.KubePodsCIDR = "10.0.0.0/16" }},
		{"interface", func(s *api.ClusterSpec) { s.Network.KCN.ManagementInterface = "ens4" }},
		{"registry", func(s *api.ClusterSpec) { s.Registry.PrivateRegistry = "registry.example" }},
		{"ceph", func(s *api.ClusterSpec) {
			s.Storage.Ceph.Nodes = []api.CephStorageNode{{Name: "node1", Devices: []string{"/dev/vdb"}}}
		}},
		{"kubernetes", func(s *api.ClusterSpec) { s.Kubernetes.Version = "v1.35.1" }},
		{"runtime", func(s *api.ClusterSpec) { s.Kubernetes.ContainerManager = "containerd" }},
	}
	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			changed, err := ParseConfig(raw)
			if err != nil {
				t.Fatal(err)
			}
			tc.change(&changed.Cluster.Spec)
			if !errors.Is(CheckConfigLock(lock, changed, file, "ceph"), ErrTopologyChanged) {
				t.Fatalf("changed %s accepted", tc.name)
			}
		})
	}
	if !errors.Is(CheckConfigLock(lock, cfg, file, "local"), ErrTopologyChanged) {
		t.Fatal("changed storage mode accepted")
	}
	if err = os.WriteFile(file, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(CheckConfigLock(lock, cfg, file, "ceph"), ErrTopologyChanged) {
		t.Fatal("changed artifact accepted")
	}
}
