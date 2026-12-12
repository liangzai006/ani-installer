package webinstaller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func testServer(t *testing.T) (*Server, Draft) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kubekey")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(dir, "artifact.tar.gz")
	if err := os.WriteFile(artifact, []byte("test archive"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(ServerOptions{WorkDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	s.install = testInstallation
	t.Cleanup(s.Close)
	d := Draft{configForm: configForm{YAML: "apiVersion: kubekey.kubesphere.io/v1alpha2\nkind: Cluster\nmetadata:\n  name: ani\nspec:\n  hosts:\n  - name: node1\n    address: 192.0.2.1\n    user: ubuntu\n    password: ssh-secret-293\n    privateKey: ssh-private-key-293\n  roleGroups:\n    control-plane: [node1]\n    etcd: [node1]\n    registry: [node1]\n  registry:\n    privateRegistry: docker.ani.local\n    auths:\n      docker.ani.local:\n        username: admin\n        password: registry-secret-293\n", Artifact: artifact}, StorageMode: "ceph", InitializeRegistry: true}
	return s, d
}
func callAPI(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}
func saveTestDraft(t *testing.T, s *Server, d Draft) {
	t.Helper()
	w := callAPI(t, s.Handler(), "PUT", "/api/v1/config", d)
	if w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
}
func TestConfigAndTopologyAPI(t *testing.T) {
	s, d := testServer(t)
	h := s.Handler()
	legacy := d
	legacy.StorageMode, legacy.InitializeRegistry = "local", false
	if err := saveDraft(s.opts.WorkDir, legacy); err != nil {
		t.Fatal(err)
	}
	saveTestDraft(t, s, legacy)
	got := callAPI(t, h, "GET", "/api/v1/config", nil)
	if got.Code != 200 || strings.Contains(got.Body.String(), "ssh-secret-293") || strings.Contains(got.Body.String(), "ssh-private-key-293") || strings.Contains(got.Body.String(), "registry-secret-293") {
		t.Fatalf("unsafe config response: %d", got.Code)
	}
	var public configForm
	if err := json.Unmarshal(got.Body.Bytes(), &public); err != nil {
		t.Fatal(err)
	}
	if w := callAPI(t, h, "POST", "/api/v1/config/validate", public); w.Code != 200 {
		t.Fatalf("validate %d %s", w.Code, w.Body.String())
	}
	if w := callAPI(t, h, "POST", "/api/v1/config/validate", configForm{YAML: "invalid"}); w.Code != 400 {
		t.Fatalf("invalid config: %d", w.Code)
	}
	cfg, err := ParseConfig([]byte(d.YAML))
	if err != nil {
		t.Fatal(err)
	}
	locked, err := MakeConfigLock(cfg, d.Artifact, d.StorageMode)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(NewRunState(locked)); err != nil {
		t.Fatal(err)
	}
	public.YAML = strings.Replace(public.YAML, "192.0.2.1", "192.0.2.3", 1)
	if w := callAPI(t, h, "PUT", "/api/v1/config", public); w.Code != 409 {
		t.Fatalf("topology change: %d", w.Code)
	}
	if w := callAPI(t, h, "GET", "/api/v1/preflight/missing", nil); w.Code != 404 {
		t.Fatalf("missing preflight: %d", w.Code)
	}
}
func testInstallation(ctx context.Context, req installRequest, send func(installUpdate)) error {
	send(installUpdate{Accepted: true})
	send(installUpdate{Event: &Event{Stage: 3, Step: "D01", Status: "Running"}})
	send(installUpdate{Event: &Event{Stage: 3, Step: "D01", Line: "password=ssh-secret-293"}})
	<-ctx.Done()
	return ctx.Err()
}
func TestRunStopLogsAndSSE(t *testing.T) {
	s, d := testServer(t)
	terminal, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	s.opts.Output = terminal
	h := s.Handler()
	saveTestDraft(t, s, d)
	w := callAPI(t, h, "POST", "/api/v1/runs", nil)
	if w.Code != 202 {
		t.Fatalf("run start: %d %s", w.Code, w.Body.String())
	}
	var run struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if w = callAPI(t, h, "GET", "/api/v1/runs/"+run.ID, nil); w.Code != 200 || strings.Contains(w.Body.String(), "ssh-secret-293") {
		t.Fatalf("run status: %d", w.Code)
	}
	if w = callAPI(t, h, "POST", "/api/v1/runs", nil); w.Code != 409 {
		t.Fatalf("second run: %d", w.Code)
	}
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState(ConfigLock{})
	state.Stages[1].Steps[1].Status = Running
	if err = store.Create(state); err != nil {
		t.Fatal(err)
	}
	if w = callAPI(t, h, "GET", "/api/v1/runs/"+run.ID+"/steps/C01/logs", nil); w.Code != 409 {
		t.Fatal("pending log available", w.Code)
	}
	path := s.stepPath(2, "C02")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("节点 ready\npassword=ssh-secret-293\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w = callAPI(t, h, "GET", "/api/v1/runs/"+run.ID+"/steps/C02/logs?offset=1", nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "ssh-secret-293") {
		t.Fatalf("logs: %d %s", w.Code, w.Body.String())
	}
	var logs struct {
		Content string `json:"content"`
		Next    int64  `json:"nextOffset"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &logs); err != nil || !utf8.ValidString(logs.Content) || logs.Next <= 1 {
		t.Fatal("invalid log offset")
	}
	if w = callAPI(t, h, "GET", "/api/v1/runs/"+run.ID+"/steps/C../logs?offset=0", nil); w.Code != 400 {
		t.Fatalf("invalid step: %d", w.Code)
	}
	s.events.publish("module.started", map[string]string{"step": "C01"})
	s.events.publish("log", map[string]string{"line": "safe"})
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/v1/runs/"+run.ID+"/events", nil)
	req.Header.Set("Last-Event-ID", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	var got strings.Builder
	for !strings.Contains(got.String(), "event: log") {
		line, e := reader.ReadString('\n')
		if e != nil {
			t.Fatal(e)
		}
		got.WriteString(line)
	}
	cancel()
	if strings.Contains(got.String(), "ssh-secret-293") {
		t.Fatal("credential in SSE")
	}
	time.Sleep(50 * time.Millisecond)
	if active, _ := s.installationStatus(); !active {
		t.Fatal("worker terminated after SSE client disconnect")
	}
	if w = callAPI(t, h, "POST", "/api/v1/runs/"+run.ID+"/stop", nil); w.Code != 202 || !strings.Contains(w.Body.String(), "cancellationRequested") {
		t.Fatalf("stop: %d %s", w.Code, w.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if active, _ := s.installationStatus(); !active {
			output, err := os.ReadFile(terminal.Name())
			if err != nil || !strings.Contains(string(output), "D01 Running") || strings.Contains(string(output), "ssh-secret-293") {
				t.Fatal("missing or unredacted terminal output")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("installation did not stop")
}
func TestStartFailureBeforeState(t *testing.T) {
	s, draft := testServer(t)
	saveTestDraft(t, s, draft)
	marker := filepath.Join(s.opts.WorkDir, ".kk-web", "run.json")
	s.install = func(context.Context, installRequest, func(installUpdate)) error { return errors.New("startup failed") }
	w := callAPI(t, s.Handler(), "POST", "/api/v1/runs", nil)
	if w.Code != 500 || s.currentRunID() != "" {
		t.Fatalf("failed launch: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker survived failed launch: %v", err)
	}
	if err := os.WriteFile(marker, []byte(`{"id":"abandoned"}`), 0600); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewServer(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.currentRunID() != "" || callAPI(t, restarted.Handler(), "GET", "/api/v1/runs/abandoned", nil).Code != 404 {
		t.Fatal("restart recovered a run that never created state")
	}
}

func TestSSEReplayWindow(t *testing.T) {
	b := newEventBuffer(2)
	b.publish("log", map[string]string{"line": "one"})
	b.publish("log", map[string]string{"line": "two"})
	events, _, stale := b.since(1)
	if stale || len(events) != 1 || events[0].ID != 2 {
		t.Fatal("replay failed")
	}
	b.publish("log", map[string]string{"line": "three"})
	b.publish("log", map[string]string{"line": "four"})
	_, _, stale = b.since(1)
	if !stale {
		t.Fatal("expected stale event id")
	}
}

func TestUnsafeResumeIsBlocked(t *testing.T) {
	s, d := testServer(t)
	h := s.Handler()
	saveTestDraft(t, s, d)
	cfg, err := ParseConfig([]byte(d.YAML))
	if err != nil {
		t.Fatal(err)
	}
	configLock, err := MakeConfigLock(cfg, d.Artifact, d.StorageMode)
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState(configLock)
	state.Status = Failed
	state.Stages[0].Status = Succeeded
	state.Stages[1].Status = Succeeded
	state.Stages[2].Status = Failed
	state.Stages[2].Steps[5].Status = Failed
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(state); err != nil {
		t.Fatal(err)
	}
	s.runID = "existing-run"
	s.install = func(context.Context, installRequest, func(installUpdate)) error { return ErrResumeBlocked }
	if w := callAPI(t, h, "POST", "/api/v1/runs/existing-run/steps/D06/retry", nil); w.Code != 409 {
		t.Fatalf("unsafe retry: %d", w.Code)
	}
	if w := callAPI(t, h, "POST", "/api/v1/runs/existing-run/steps/C99/retry", nil); w.Code != 400 {
		t.Fatalf("invalid retry: %d", w.Code)
	}
	if w := callAPI(t, h, "POST", "/api/v1/runs/missing/resume", nil); w.Code != 404 {
		t.Fatalf("missing run: %d", w.Code)
	}
	if w := callAPI(t, h, "POST", "/api/v1/runs/existing-run/resume", nil); w.Code != 409 {
		t.Fatalf("blocked resume: %d %s", w.Code, w.Body.String())
	}
}

func TestSSEExpiredCursorSendsSnapshot(t *testing.T) {
	s, _ := testServer(t)
	s.runID = "run"
	s.events = newEventBuffer(2)
	for i := 0; i < 4; i++ {
		s.events.publish("log", map[string]string{"line": "safe"})
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/v1/runs/run/events", nil)
	req.Header.Set("Last-Event-ID", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	var data strings.Builder
	for !strings.Contains(data.String(), "event: snapshot") || !strings.Contains(data.String(), "logOffsets") {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		data.WriteString(line)
	}
	cancel()
}

func TestEventBufferUnicastDoesNotHideEvents(t *testing.T) {
	b := newEventBuffer(2)
	b.publish("log", "one")
	if _, ok := b.idleID(0); ok {
		t.Fatal("heartbeat passed an unread event")
	}
	id, ok := b.idleID(1)
	if !ok {
		t.Fatal("heartbeat not available")
	}
	b.publish("log", "two")
	events, _, stale := b.since(id)
	if stale || len(events) != 1 || events[0].Type != "log" {
		t.Fatalf("lost event: %#v stale=%v", events, stale)
	}
	_, _, stale = b.since(1)
	if stale {
		t.Fatal("unicast ID was treated as eviction")
	}
}

func TestLogPagingLongLineAndSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	original := strings.Repeat("字", 40000) + "\n" + `{"password":"unknown-password"}` + "\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	var offset int64
	var all strings.Builder
	for {
		content, next, done, err := readLog(path, offset, true, newRedactor(nil))
		if err != nil || next <= offset || len(content) > 64<<10 || !utf8.ValidString(content) {
			t.Fatalf("offset=%d next=%d length=%d err=%v", offset, next, len(content), err)
		}
		all.WriteString(content)
		offset = next
		if done {
			break
		}
	}
	if strings.Contains(all.String(), "unknown-password") || !strings.HasPrefix(all.String(), strings.Repeat("字", 40000)) {
		t.Fatal("invalid paging or leaked credential")
	}
}

func TestValidateRoleHostReferences(t *testing.T) {
	s, d := testServer(t)
	_ = s
	if _, err := validDraft(d, true); err != nil {
		t.Fatal(err)
	}
	d.YAML = strings.Replace(d.YAML, "control-plane: [node1]", "control-plane: [missing]", 1)
	if _, err := validDraft(d, true); err == nil {
		t.Fatal("unknown node accepted")
	}
	d.YAML = strings.Replace(d.YAML, "control-plane: [missing]", "control-plane: ['node[1:1]']", 1)
	if _, err := validDraft(d, true); err != nil {
		t.Fatal(err)
	}
}

func TestForegroundInstallShutdownAndRestart(t *testing.T) {
	s, _ := testServer(t)
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState(ConfigLock{})
	state.Stages[2].Steps[0].Status = Running
	if err := store.Create(state); err != nil {
		t.Fatal(err)
	}
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	accepted, err := s.startInstallation(installRequest{RunID: "restart-test"}, lock)
	s.mu.Unlock()
	if err != nil {
		lock.Close()
		t.Fatal(err)
	}
	if got := <-accepted; got != "accepted" {
		t.Fatal(got)
	}
	if other, err := AcquireWorkLock(s.opts.WorkDir); err == nil {
		other.Close()
		t.Fatal("installation lost work lock")
	}
	s.Close()
	restarted, err := NewServer(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	active, _ := restarted.installationStatus()
	recovered, err := ReadState(s.opts.WorkDir)
	if err != nil || active || restarted.currentRunID() != "restart-test" || recovered == nil || !recovered.Resume.RequiresReconcile {
		t.Fatal("interrupted installation was not preserved")
	}
}

func TestValidateReportsFieldPaths(t *testing.T) {
	s, d := testServer(t)
	h := s.Handler()
	saveTestDraft(t, s, d)
	noRegistryRole := strings.Replace(d.YAML, "    registry: [node1]\n", "", 1)
	for _, tc := range []struct {
		name  string
		draft configForm
		path  string
		code  string
	}{
		{"yaml", configForm{YAML: "invalid"}, "yaml", "invalid_yaml"},
		{"etcd", configForm{YAML: strings.Replace(d.YAML, "    etcd: [node1]\n", "", 1), Artifact: d.Artifact}, "spec.roleGroups.etcd", "etcd_required"},
		{"registry", configForm{YAML: noRegistryRole, Artifact: d.Artifact}, "spec.roleGroups.registry", "registry_node_required"},
		{"role_host", configForm{YAML: strings.Replace(d.YAML, "    etcd: [node1]", "    etcd: [missing]", 1), Artifact: d.Artifact}, "spec.roleGroups.etcd", "invalid_role_host"},
		{"artifact", configForm{YAML: d.YAML}, "artifact", "artifact_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := callAPI(t, h, "POST", "/api/v1/config/validate", tc.draft)
			if w.Code != 400 {
				t.Fatalf("code %d: %s", w.Code, w.Body.String())
			}
			var body struct {
				Error  string       `json:"error"`
				Fields []FieldError `json:"fields"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error != "invalid_config" {
				t.Fatalf("error %q", body.Error)
			}
			if len(body.Fields) != 1 || body.Fields[0].Path != tc.path || body.Fields[0].Code != tc.code {
				t.Fatalf("fields %+v, want %s/%s", body.Fields, tc.path, tc.code)
			}
			for _, secret := range []string{"ssh-secret-293", "ssh-private-key-293", "registry-secret-293"} {
				if strings.Contains(w.Body.String(), secret) {
					t.Fatal("validation response leaked a credential")
				}
			}
		})
	}
}
func TestActiveInstallBlocksRunResumeAndRetry(t *testing.T) {
	s, d := testServer(t)
	saveTestDraft(t, s, d)
	h := s.Handler()
	w := callAPI(t, h, "POST", "/api/v1/runs", nil)
	if w.Code != 202 {
		t.Fatal(w.Code)
	}
	id := s.currentRunID()
	for _, path := range []string{"/runs", "/runs/" + id + "/resume", "/runs/" + id + "/steps/D01/retry"} {
		w := callAPI(t, h, "POST", "/api/v1"+path, nil)
		if w.Code != 409 || !strings.Contains(w.Body.String(), "workdir_locked") {
			t.Fatalf("%s during installation: %d", path, w.Code)
		}
	}
	s.Close()
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	lock.Close()
}
func TestRetryAcceptedAndBootstrap(t *testing.T) {
	s, d := testServer(t)
	h := s.Handler()
	if w := callAPI(t, h, "GET", "/api/v1/bootstrap", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "offline") {
		t.Fatalf("bootstrap %d %s", w.Code, w.Body.String())
	}
	// This installation started before the Web form stopped selecting a storage mode.
	d.StorageMode, d.InitializeRegistry = "local", false
	if err := saveDraft(s.opts.WorkDir, d); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfig([]byte(d.YAML))
	if err != nil {
		t.Fatal(err)
	}
	locked, err := MakeConfigLock(cfg, d.Artifact, d.StorageMode)
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState(locked)
	state.Status = Failed
	state.Stages[0].Status = Succeeded
	state.Stages[1].Status = Succeeded
	state.Stages[2].Status = Failed
	state.Stages[2].Steps[0].Status = Failed
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(state); err != nil {
		t.Fatal(err)
	}
	s.runID = "retry-test"
	w := callAPI(t, h, "POST", "/api/v1/runs/retry-test/steps/D01/retry", nil)
	if w.Code != 202 {
		t.Fatalf("retry: %d %s", w.Code, w.Body.String())
	}
	s.Close()
	if active, _ := s.installationStatus(); active {
		t.Fatal("installation still active")
	}
}
