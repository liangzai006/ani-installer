package webui

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"unicode/utf8"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/version/kubernetes"
)

//go:embed static
var assets embed.FS

type Options struct{ WorkDir, Binary, Version, Kubeconfig string }

type Server struct {
	opts     Options
	stateDir string
	manager  *taskManager
	lock     *os.File
	draftMu  sync.Mutex
}

func New(opts Options) (*Server, error) {
	workDir, err := filepath.Abs(opts.WorkDir)
	if err != nil {
		return nil, err
	}
	stat, err := os.Stat(workDir)
	if err != nil {
		return nil, err
	}
	if !stat.IsDir() {
		return nil, fmt.Errorf("安装工作目录不存在")
	}
	opts.WorkDir = workDir
	s := &Server{opts: opts, stateDir: filepath.Join(workDir, ".kk-web")}
	if err := os.MkdirAll(s.stateDir, 0700); err != nil {
		return nil, err
	}
	s.lock, err = os.OpenFile(filepath.Join(s.stateDir, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(s.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		s.lock.Close()
		return nil, fmt.Errorf("此目录已有 Web 安装器在运行")
	}
	s.manager, err = newTaskManager(workDir, s.stateDir, opts.Binary)
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Server) Close() {
	if s.manager != nil {
		s.manager.close()
	}
	if s.lock != nil {
		_ = syscall.Flock(int(s.lock.Fd()), syscall.LOCK_UN)
		_ = s.lock.Close()
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/bootstrap", s.bootstrap)
	mux.HandleFunc("GET /api/artifact/files", s.artifactFiles)
	mux.HandleFunc("GET /api/cluster", s.cluster)
	mux.HandleFunc("POST /api/nodes/parse", s.parseNodeAddresses)
	mux.HandleFunc("POST /api/network/interfaces", s.probeNetworkInterfaces)
	mux.HandleFunc("POST /api/storage/disks", s.probeStorageDisks)
	mux.HandleFunc("PUT /api/config", s.saveConfig)
	mux.HandleFunc("POST /api/plan", s.plan)
	mux.HandleFunc("GET /api/tasks", func(w http.ResponseWriter, r *http.Request) { sendJSON(w, http.StatusOK, s.manager.list()) })
	mux.HandleFunc("POST /api/tasks", s.start)
	mux.HandleFunc("GET /api/tasks/{id}", s.task)
	mux.HandleFunc("GET /api/tasks/{id}/log", s.log)
	mux.HandleFunc("GET /api/tasks/{id}/download", s.downloadLog)
	mux.HandleFunc("POST /api/tasks/{id}/retry", s.retry)
	mux.HandleFunc("POST /api/tasks/{id}/stop", s.stop)
	static, _ := fs.Sub(assets, "static")
	mux.Handle("GET /", http.FileServer(http.FS(static)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		if len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" {
			w.Header().Set("Cache-Control", "no-store")
			if origin := r.Header.Get("Origin"); origin != "" {
				parsed, err := url.Parse(origin)
				if err != nil || parsed.Host != r.Host || (parsed.Scheme != "http" && parsed.Scheme != "https") {
					fail(w, http.StatusForbidden, fmt.Errorf("不接受跨站请求"))
					return
				}
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	defaultYAML, err := defaultConfig()
	if err != nil {
		fail(w, 500, err)
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.stateDir, "cluster.yaml"))
	if os.IsNotExist(err) {
		raw, err = []byte(defaultYAML), nil
	}
	if err != nil {
		fail(w, 500, err)
		return
	}
	options := InstallOptions{Offline: true, Storage: "ceph", InitializeRegistry: true}
	if content, err := os.ReadFile(filepath.Join(s.stateDir, "options.json")); err == nil {
		_ = json.Unmarshal(content, &options)
	}
	sendJSON(w, 200, map[string]any{
		"yaml": string(raw), "defaultYaml": defaultYAML, "options": options, "workDir": s.opts.WorkDir,
		"version": s.opts.Version, "versions": kubernetes.SupportedK8sVersionList(), "stages": installStages(options),
		// Display hints only; omitted YAML fields still use native KK defaulting.
		"defaults": map[string]any{
			"spec.controlPlaneEndpoint.domain":       api.DefaultLBDomain,
			"spec.controlPlaneEndpoint.port":         api.DefaultLBPort,
			"spec.controlPlaneEndpoint.kubevip.mode": api.DefaultKubeVipMode,
			"spec.kubernetes.version":                api.DefaultKubeVersion,
			"spec.kubernetes.clusterName":            api.DefaultClusterName,
			"spec.kubernetes.dnsDomain":              api.DefaultDNSDomain,
			"spec.kubernetes.proxyMode":              api.DefaultProxyMode,
			"spec.kubernetes.maxPods":                api.DefaultMaxPods,
			"spec.kubernetes.podPidsLimit":           api.DefaultPodPidsLimit,
			"spec.kubernetes.nodeCidrMaskSize":       api.DefaultNodeCidrMaskSize,
			"spec.kubernetes.nodeCidrMaskSizeIPv6":   api.DefaultNodeCidrMaskSizeIPv6,
			"spec.etcd.type":                         api.KubeKey,
			"spec.etcd.backupDir":                    api.DefaultEtcdBackupDir,
			"spec.etcd.backupScript":                 api.DefaultEtcdBackupScriptDir,
			"spec.etcd.backupPeriod":                 api.DefaultEtcdBackupPeriod,
			"spec.etcd.keepBackupNumber":             api.DefaultKeepBackNumber,
			"spec.storage.openebs.basePath":          api.DefaultOpenEBSBasePath,
			"spec.system.timezone":                   api.DefaultTimezone,
		},
	})
}

func (s *Server) artifactFiles(w http.ResponseWriter, r *http.Request) {
	directory := r.URL.Query().Get("directory")
	if directory == "" {
		directory = s.opts.WorkDir
	} else if !filepath.IsAbs(directory) {
		directory = filepath.Join(s.opts.WorkDir, directory)
	}
	directory = filepath.Clean(directory)
	entries, err := os.ReadDir(directory)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	type entry struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		Directory bool   `json:"directory"`
	}
	files := make([]entry, 0, len(entries))
	for _, item := range entries {
		path := filepath.Join(directory, item.Name())
		info, err := os.Stat(path)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue
		}
		files = append(files, entry{Name: item.Name(), Path: path, Directory: info.IsDir()})
	}
	sendJSON(w, http.StatusOK, map[string]any{
		"directory": directory, "parent": filepath.Dir(directory), "entries": files,
	})
}

func (s *Server) saveConfig(w http.ResponseWriter, r *http.Request) {
	var req TaskRequest
	if !decode(w, r, &req) {
		return
	}
	if err := checkConfig(req.YAML); err != nil {
		fail(w, 400, err)
		return
	}
	yamlFile, optionsFile := "cluster.yaml", "options.json"
	switch req.Scope {
	case "", "create":
	case "manage":
		yamlFile, optionsFile = "manage-cluster.yaml", "manage-options.json"
	default:
		fail(w, 400, fmt.Errorf("不支持的配置作用域"))
		return
	}
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	if err := writePrivate(filepath.Join(s.stateDir, yamlFile), []byte(req.YAML)); err != nil {
		fail(w, 500, err)
		return
	}
	raw, _ := json.Marshal(req.Options)
	if err := writePrivate(filepath.Join(s.stateDir, optionsFile), raw); err != nil {
		fail(w, 500, err)
		return
	}
	sendJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) plan(w http.ResponseWriter, r *http.Request) {
	var req TaskRequest
	if !decode(w, r, &req) {
		return
	}
	steps, err := s.manager.plan(req)
	if err != nil {
		fail(w, 400, err)
		return
	}
	result := map[string]any{"steps": steps, "workDir": s.opts.WorkDir}
	if req.Operation == "install" {
		result["stages"] = installStages(req.Options)
	}
	sendJSON(w, 200, result)
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	var req TaskRequest
	if !decode(w, r, &req) {
		return
	}
	t, err := s.manager.start(req, "")
	if err != nil {
		taskError(w, err)
		return
	}
	sendJSON(w, 202, t)
}

func (s *Server) task(w http.ResponseWriter, r *http.Request) {
	t, ok := s.manager.get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	sendJSON(w, 200, t)
}

func (s *Server) retry(w http.ResponseWriter, r *http.Request) {
	t, err := s.manager.retry(r.PathValue("id"))
	if err != nil {
		taskError(w, err)
		return
	}
	sendJSON(w, 202, t)
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	if err := s.manager.stop(r.PathValue("id")); err != nil {
		taskError(w, err)
		return
	}
	sendJSON(w, 202, map[string]bool{"ok": true})
}

func (s *Server) log(w http.ResponseWriter, r *http.Request) {
	t, ok := s.manager.get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if offset < 0 {
		offset = 0
	}
	file, err := os.Open(filepath.Join(s.manager.dir(t.ID), "output.log"))
	if os.IsNotExist(err) {
		sendJSON(w, 200, map[string]any{"content": "", "offset": 0, "done": t.State != "running"})
		return
	}
	if err != nil {
		fail(w, 500, err)
		return
	}
	defer file.Close()
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		fail(w, 400, err)
		return
	}
	buffer := make([]byte, 64*1024)
	n, err := file.Read(buffer)
	if err != nil && err != io.EOF {
		fail(w, 500, err)
		return
	}
	stat, err := file.Stat()
	if err != nil {
		fail(w, 500, err)
		return
	}
	// Keep a split UTF-8 character for the next chunk; a completed log may
	// end with a partial character if its process was stopped while writing.
	if n > 0 && (t.State == "running" || offset+int64(n) < stat.Size()) {
		start := n - 1
		for start > 0 && n-start < utf8.UTFMax && !utf8.RuneStart(buffer[start]) {
			start--
		}
		if !utf8.FullRune(buffer[start:n]) {
			n = start
		}
	}
	sendJSON(w, 200, map[string]any{"content": string(buffer[:n]), "offset": offset + int64(n), "done": t.State != "running" && offset+int64(n) >= stat.Size()})
}

func (s *Server) downloadLog(w http.ResponseWriter, r *http.Request) {
	t, ok := s.manager.get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ani-install-`+t.ID+`.log"`)
	http.ServeFile(w, r, filepath.Join(s.manager.dir(t.ID), "output.log"))
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(out); err != nil {
		fail(w, 400, fmt.Errorf("请求无效：%w", err))
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		fail(w, 400, fmt.Errorf("请求只能包含一个 JSON 对象"))
		return false
	}
	return true
}

func sendJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, err error) {
	sendJSON(w, status, map[string]string{"error": err.Error()})
}
func taskError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, errBusy) {
		status = http.StatusConflict
	}
	if errors.Is(err, os.ErrNotExist) {
		status = http.StatusNotFound
	}
	fail(w, status, err)
}
