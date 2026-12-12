package webinstaller

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/aniassets"
)

func requiredANIFiles() []string {
	var names []string
	for _, root := range aniassets.MaterialPaths() {
		switch {
		case strings.HasPrefix(root, "charts/"):
			names = append(names, path.Join("ani", root, "Chart.yaml"))
		case root == "modeldev":
			names = append(names, "ani/modeldev/environment/install-materials-configmap.sh")
		case root == "materials/trivy":
			for _, name := range []string{"manifest.json", "db.tar.gz", "java-db.tar.gz"} {
				names = append(names, path.Join("ani", root, name))
			}
		case root == "scripts/vm-iso":
			names = append(names, path.Join("ani", root, "import-media.sh"))
		default:
			names = append(names, path.Join("ani", root))
		}
	}
	return names
}

// CheckArtifact hashes OCI blobs while streaming the gzip tar; no files are extracted.
func CheckArtifact(ctx context.Context, filename string, required ...string) error {
	f, err := os.Open(filepath.Clean(filename))
	if err != nil {
		return err
	}
	defer f.Close()
	stop := context.AfterFunc(ctx, func() { _ = f.Close() })
	defer stop()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	blobs := map[string]bool{}
	metadata := map[string][]string{}
	missing := map[string]bool{}
	for _, name := range append(requiredANIFiles(), required...) {
		missing[name] = true
	}
	var trivyManifest map[string]struct{ File, SHA256 string }
	trivyHashes := map[string]string{}
	var idx []byte
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path.Clean(h.Name), "./")
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if h.Size > 0 {
			delete(missing, name)
		}
		switch name {
		case "ani/materials/trivy/manifest.json":
			if err := json.NewDecoder(tr).Decode(&trivyManifest); err != nil {
				return fmt.Errorf("Trivy manifest.json 无效: %w", err)
			}
			continue
		case "ani/materials/trivy/db.tar.gz", "ani/materials/trivy/java-db.tar.gz":
			hash := sha256.New()
			if _, err := io.Copy(hash, tr); err != nil {
				return err
			}
			trivyHashes[path.Base(name)] = hex.EncodeToString(hash.Sum(nil))
			continue
		case "images/index.json":
			idx, err = io.ReadAll(tr)
			if err != nil {
				return err
			}
			continue
		}
		const marker = "images/blobs/sha256/"
		if expected, ok := strings.CutPrefix(name, marker); ok {
			hash := sha256.New()
			var data bytes.Buffer
			var dst io.Writer = hash
			if h.Size <= 16<<20 {
				dst = io.MultiWriter(hash, &data)
			}
			if _, err = io.Copy(dst, tr); err != nil {
				return err
			}
			actual := hex.EncodeToString(hash.Sum(nil))
			if actual != expected {
				return fmt.Errorf("OCI blob 摘要不匹配: %s", expected)
			}
			blobs["sha256:"+actual] = true
			var manifest struct {
				Manifests []struct {
					Digest string `json:"digest"`
				} `json:"manifests"`
				Layers []struct {
					Digest string `json:"digest"`
				} `json:"layers"`
				Config struct {
					Digest string `json:"digest"`
				} `json:"config"`
			}
			if data.Len() > 0 && json.Unmarshal(data.Bytes(), &manifest) == nil {
				var children []string
				for _, item := range manifest.Manifests {
					children = append(children, item.Digest)
				}
				for _, item := range manifest.Layers {
					children = append(children, item.Digest)
				}
				if manifest.Config.Digest != "" {
					children = append(children, manifest.Config.Digest)
				}
				metadata["sha256:"+actual] = children
			}
		}
	}
	// Drain gzip to check its checksum, including the trailer.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return err
	}
	var index struct {
		SchemaVersion int `json:"schemaVersion"`
		Manifests     []struct {
			Digest      string            `json:"digest"`
			Annotations map[string]string `json:"annotations"`
		} `json:"manifests"`
	}
	if len(idx) == 0 || json.NewDecoder(bytes.NewReader(idx)).Decode(&index) != nil || index.SchemaVersion != 2 || len(index.Manifests) == 0 {
		return fmt.Errorf("离线包缺少有效的 images/index.json")
	}
	var pending []string
	hasModelDevCompiler := false
	for _, m := range index.Manifests {
		pending = append(pending, m.Digest)
		if m.Annotations["org.opencontainers.image.ref.name"] == aniassets.ModelDevCompilerImage+"-amd64" {
			hasModelDevCompiler = true
		}
	}
	if !hasModelDevCompiler {
		return fmt.Errorf("离线包缺少 ModelDev 编译镜像 %s", aniassets.ModelDevCompilerImage)
	}
	seen := map[string]bool{}
	for len(pending) > 0 {
		digest := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[digest] {
			continue
		}
		seen[digest] = true
		if !blobs[digest] {
			return fmt.Errorf("OCI 镜像材料缺失: %s", digest)
		}
		pending = append(pending, metadata[digest]...)
	}
	if len(missing) != 0 {
		var names []string
		for name := range missing {
			names = append(names, name)
		}
		sort.Strings(names)
		return fmt.Errorf("离线材料缺失或为空: %s", strings.Join(names, ", "))
	}
	for key, filename := range map[string]string{"db": "db.tar.gz", "javaDB": "java-db.tar.gz"} {
		pin := trivyManifest[key]
		if pin.File != filename || pin.SHA256 != trivyHashes[filename] {
			return fmt.Errorf("Trivy %s 与 manifest.json 不一致", filename)
		}
	}
	return nil
}
