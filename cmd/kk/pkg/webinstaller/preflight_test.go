package webinstaller

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/aniassets"
	kkfiles "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/files"
)

func testArtifact(t *testing.T, corrupt bool, omit ...string) string {
	t.Helper()
	blob := []byte(`{"schemaVersion":2}`)
	sum := sha256.Sum256(blob)
	digest := hex.EncodeToString(sum[:])
	filename := filepath.Join(t.TempDir(), "artifact.tar.gz")
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	files := map[string][]byte{"images/index.json": []byte(fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"digest":"sha256:%s","annotations":{"org.opencontainers.image.ref.name":%q}}]}`, digest, aniassets.ModelDevCompilerImage+"-amd64")), "images/blobs/sha256/" + digest: blob}
	for _, name := range requiredANIFiles() {
		files[name] = blob
	}
	files["ani/materials/trivy/manifest.json"] = []byte(fmt.Sprintf(`{"db":{"file":"db.tar.gz","sha256":"%[1]s"},"javaDB":{"file":"java-db.tar.gz","sha256":"%[1]s"}}`, digest))
	spec := api.ClusterSpec{}
	api.SetDefaultClusterCfg(&spec)
	for _, binary := range clusterBinaryVersions(&spec, false) {
		path := kkfiles.NewKubeBinary(binary.name, "amd64", binary.version, "", nil).Path()
		files[path] = blob
	}
	files["repository/amd64/ubuntu/22.04/ubuntu-22.04-amd64.iso"] = blob
	for _, name := range omit {
		delete(files, name)
	}
	if corrupt {
		files["images/blobs/sha256/"+digest] = []byte("wrong")
	}
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return filename
}
func TestArtifactStreamingChecks(t *testing.T) {
	if err := CheckArtifact(context.Background(), testArtifact(t, false)); err != nil {
		t.Fatal(err)
	}
	if err := CheckArtifact(context.Background(), testArtifact(t, true)); err == nil {
		t.Fatal("corrupt blob was accepted")
	}
	for _, name := range []string{"ani/charts/ani-resource/Chart.yaml", "ani/modeldev/environment/install-materials-configmap.sh", "ani/materials/trivy/java-db.tar.gz"} {
		if err := CheckArtifact(context.Background(), testArtifact(t, false, name)); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
}
func TestWebChecksLeaveCephToNativePreflight(t *testing.T) {
	var cmds []string
	cluster := &api.Cluster{}
	cluster.Spec.Hosts = []api.HostCfg{{Name: "node1"}}
	cluster.Spec.Storage.Ceph.Nodes = []api.CephStorageNode{{Name: "node1", Devices: []string{"/dev/vdb"}}}
	probe := func(_ context.Context, _ api.HostCfg, _ bool, cmd string) (string, error) {
		cmds = append(cmds, cmd)
		switch {
		case cmd == "date +%s":
			return fmt.Sprint(time.Now().Unix()), nil
		case strings.HasPrefix(cmd, "uname"):
			return "Linux\nx86_64\n6.8\nID=ubuntu\nVERSION_ID=\"22.04\"", nil
		}
		return "", nil
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(NewRunState(ConfigLock{})); err != nil {
		t.Fatal(err)
	}
	req := installRequest{StorageMode: "ceph", LogDir: t.TempDir()}
	if err := runInitialChecks(context.Background(), store, &Config{Cluster: *cluster}, req, probe, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	if len(cmds) < 2 || cmds[0] != "true" || cmds[1] != "true" || strings.Contains(strings.Join(cmds, "\n"), "wipefs") || strings.Contains(strings.Join(cmds, "\n"), "lsblk") {
		t.Fatal(cmds)
	}
	state, err := store.Snapshot()
	if err != nil || state.Stages[0].Status != Succeeded || state.Stages[1].Status != Running || state.Stages[1].Steps[0].Status != Succeeded {
		t.Fatal("environment stage did not reach the native preflight steps", err)
	}

	// Continuing a failed native check must not repeat successful Web probes.
	if err := store.Update(func(s *RunState) error { return s.EndStage(2, true) }); err != nil {
		t.Fatal(err)
	}
	cmds = nil
	if err := runInitialChecks(context.Background(), store, &Config{Cluster: *cluster}, req, probe, func(Event) {}); err != nil || len(cmds) != 0 {
		t.Fatalf("unexpected preflight rerun: %v, %v", cmds, err)
	}
}
func TestConfigNormalization(t *testing.T) {
	raw := []byte("apiVersion: kubekey.kubesphere.io/v1alpha2\nkind: Cluster\nmetadata:\n  name: ani\nspec:\n  hosts: []\n")
	a, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseConfig(a.YAML)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.YAML, b.YAML) || a.SHA256 != b.SHA256 {
		t.Fatal("normalization changed on repeat")
	}
}

func TestConfigRegistryAuths(t *testing.T) {
	raw := []byte("apiVersion: kubekey.kubesphere.io/v1alpha2\nkind: Cluster\nmetadata:\n  name: ani\nspec:\n  registry:\n    auths:\n      docker.ani.local:\n        username: admin\n        password: example\n")
	c, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Cluster.Spec.Registry.Auths.Raw) == 0 {
		t.Fatal("registry auths were lost")
	}
}
