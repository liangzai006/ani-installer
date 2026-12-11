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
)

func testArtifact(t *testing.T, corrupt bool) string {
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
	files := map[string][]byte{"images/index.json": []byte(fmt.Sprintf(`{"schemaVersion":2,"manifests":[{"digest":"sha256:%s"}]}`, digest)), "images/blobs/sha256/" + digest: blob}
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
	if err := CheckArtifact(testArtifact(t, false)); err != nil {
		t.Fatal(err)
	}
	if err := CheckArtifact(testArtifact(t, true)); err == nil {
		t.Fatal("corrupt blob was accepted")
	}
}
func TestPreflightCephIsReadOnly(t *testing.T) {
	var cmds []string
	cluster := &api.Cluster{}
	cluster.Spec.Hosts = []api.HostCfg{{Name: "node1"}}
	cluster.Spec.Storage.Ceph.Nodes = []api.CephStorageNode{{Name: "node1", Devices: []string{"/dev/vdb"}}}
	probe := func(_ context.Context, _ api.HostCfg, cmd string) (string, error) {
		cmds = append(cmds, cmd)
		switch {
		case cmd == "date +%s":
			return fmt.Sprint(time.Now().Unix()), nil
		case strings.HasPrefix(cmd, "uname"):
			return "Linux\nx86_64\n6.8\nID=ubuntu", nil
		case strings.HasPrefix(cmd, "lsblk"):
			return `{"blockdevices":[{"type":"disk","fstype":null,"mountpoints":[null]}]}`, nil
		case strings.Contains(cmd, "wipefs"):
			return `{"signatures":[]}`, nil
		}
		return "", nil
	}
	findings := Preflight(context.Background(), cluster, PreflightOptions{Artifact: testArtifact(t, false), StorageMode: "ceph", Ports: map[string][]int{"node1": {6443}}}, probe)
	for _, f := range findings {
		if f.Severity == "Error" {
			t.Fatal(f)
		}
	}
	if !strings.Contains(strings.Join(cmds, "\n"), "wipefs --no-act") {
		t.Fatal("missing no-act disk check")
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
