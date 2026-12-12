package webinstaller

import (
	"embed"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
)

//go:embed all:static
var staticFiles embed.FS

// uiHandler serves the built wizard, including direct navigation to a run.
func uiHandler() (http.Handler, error) {
	root, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	index, err := fs.ReadFile(root, "index.html")
	if err != nil {
		return nil, err
	}
	files := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		if info, err := fs.Stat(root, name); err == nil && !info.IsDir() {
			if name == "index.html" {
				w.Header().Set("Cache-Control", "no-store")
			}
			files.ServeHTTP(w, r)
			return
		}
		if !strings.HasPrefix(name, "runs/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(index)
	}), nil
}

type fileEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
}

// listFiles backs the artifact picker: the user selects the offline package
// from the installer machine's own filesystem.
func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) {
	directory := r.URL.Query().Get("directory")
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(filepath.Dir(s.opts.WorkDir), directory)
	}
	directory = filepath.Clean(directory)
	items, err := os.ReadDir(directory)
	if err != nil {
		writeError(w, 400, "directory_unavailable")
		return
	}
	entries := make([]fileEntry, 0, len(items))
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".") {
			continue
		}
		path := filepath.Join(directory, item.Name())
		info, err := os.Stat(path)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue
		}
		entries = append(entries, fileEntry{Name: item.Name(), Path: path, Directory: info.IsDir()})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Directory != entries[j].Directory {
			return entries[i].Directory
		}
		return entries[i].Name < entries[j].Name
	})
	writeJSON(w, 200, map[string]any{"directory": directory, "parent": filepath.Dir(directory), "entries": entries})
}

func parseNodeAddresses(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Addresses string `json:"addresses"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_addresses")
		return
	}
	addresses, err := expandNodeAddresses(body.Addresses)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_addresses", "reason": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"addresses": addresses})
}

func expandNodeAddresses(input string) ([]string, error) {
	addresses := make([]string, 0)
	for _, item := range strings.FieldsFunc(input, func(c rune) bool {
		return unicode.IsSpace(c) || c == ',' || c == '，'
	}) {
		start, end, hasRange := strings.Cut(item, "-")
		if ip := net.ParseIP(start); hasRange && ip != nil && ip.To4() != nil {
			if !strings.Contains(end, ".") {
				end = start[:strings.LastIndex(start, ".")+1] + end
			}
			expanded := util.GetAvailableIPRange(start, end)
			if len(expanded) == 0 {
				return nil, fmt.Errorf("IP 范围无效：%s，请使用 192.168.102.100-120 或完整起止地址", item)
			}
			addresses = append(addresses, expanded...)
		} else {
			addresses = append(addresses, item)
		}
	}
	return addresses, nil
}
