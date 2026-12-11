package webinstaller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

func testServer(t *testing.T, preflight func(*Config, PreflightOptions) []Finding) (*Server, Draft) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kubekey")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(dir, "artifact.tar.gz")
	if err := os.WriteFile(artifact, []byte("test archive"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(ServerOptions{WorkDir: dir, WorkerPath: exe, WorkerArguments: []string{"-test.run=^TestWorkerHelperProcess$"}, Preflight: preflight})
	if err != nil {
		t.Fatal(err)
	}
	d := Draft{YAML: "apiVersion: kubekey.kubesphere.io/v1alpha2\nkind: Cluster\nmetadata:\n  name: ani\nspec:\n  hosts:\n  - name: node1\n    address: 192.0.2.1\n    user: ubuntu\n    password: ssh-secret-293\n    privateKey: ssh-private-key-293\n  roleGroups:\n    control-plane: [node1]\n    etcd: [node1]\n    registry: [node1]\n  registry:\n    privateRegistry: docker.ani.local\n    auths:\n      docker.ani.local:\n        username: admin\n        password: registry-secret-293\n", Artifact: artifact, StorageMode: "ceph", InitializeRegistry: true}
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
func waitReport(t *testing.T, s *Server, id string) preflightReport {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		w := callAPI(t, s.Handler(), "GET", "/api/v1/preflight/"+id, nil)
		if w.Code != 200 {
			t.Fatalf("preflight: %d", w.Code)
		}
		var report preflightReport
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Status != "Running" {
			return report
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("preflight timeout")
	return preflightReport{}
}
func startReport(t *testing.T, s *Server) string {
	t.Helper()
	w := callAPI(t, s.Handler(), "POST", "/api/v1/preflight", nil)
	if w.Code != 202 {
		t.Fatalf("preflight start: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.ID
}
func TestConfigPreflightAndTopologyAPI(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	s, d := testServer(t, func(*Config, PreflightOptions) []Finding {
		close(entered)
		<-release
		return []Finding{{Check: "clock", Severity: "Warn", Evidence: "ssh-secret-293"}}
	})
	h := s.Handler()
	saveTestDraft(t, s, d)
	got := callAPI(t, h, "GET", "/api/v1/config", nil)
	if got.Code != 200 || strings.Contains(got.Body.String(), "ssh-secret-293") || strings.Contains(got.Body.String(), "ssh-private-key-293") || strings.Contains(got.Body.String(), "registry-secret-293") {
		t.Fatalf("unsafe config response: %d", got.Code)
	}
	var public Draft
	if err := json.Unmarshal(got.Body.Bytes(), &public); err != nil {
		t.Fatal(err)
	}
	if w := callAPI(t, h, "POST", "/api/v1/config/validate", public); w.Code != 200 {
		t.Fatalf("validate %d %s", w.Code, w.Body.String())
	}
	if w := callAPI(t, h, "POST", "/api/v1/config/validate", Draft{YAML: "invalid", StorageMode: "ceph"}); w.Code != 400 {
		t.Fatalf("invalid config: %d", w.Code)
	}
	id := startReport(t, s)
	<-entered
	if w := callAPI(t, h, "POST", "/api/v1/preflight", nil); w.Code != 409 {
		t.Fatalf("preflight conflict: %d", w.Code)
	}
	close(release)
	report := waitReport(t, s, id)
	if !report.Passed || strings.Contains(report.Findings[0].Evidence, "ssh-secret-293") {
		t.Fatal("preflight status or redaction")
	}
	public.YAML = strings.Replace(public.YAML, "192.0.2.1", "192.0.2.2", 1)
	if w := callAPI(t, h, "PUT", "/api/v1/config", public); w.Code != 200 {
		t.Fatalf("update %d %s", w.Code, w.Body.String())
	}
	if w := callAPI(t, h, "POST", "/api/v1/runs", map[string]string{"preflightID": id}); w.Code != 409 {
		t.Fatalf("stale preflight: %d", w.Code)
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
	public.YAML = strings.Replace(public.YAML, "192.0.2.2", "192.0.2.3", 1)
	if w := callAPI(t, h, "PUT", "/api/v1/config", public); w.Code != 409 {
		t.Fatalf("topology change: %d", w.Code)
	}
	if w := callAPI(t, h, "GET", "/api/v1/preflight/missing", nil); w.Code != 404 {
		t.Fatalf("missing preflight: %d", w.Code)
	}
}
func TestWorkerHelperProcess(t *testing.T) {
	if os.Getenv("KK_WEB_WORKER_HELPER") != "1" {
		return
	}
	out := os.NewFile(uintptr(3), "events")
	if out == nil {
		os.Exit(2)
	}
	var req WorkerRequest
	if json.NewDecoder(os.Stdin).Decode(&req) != nil {
		os.Exit(3)
	}
	if req.InheritedWorkLock && awaitWorkLockHandoff() != nil {
		os.Exit(4)
	}
	enc := json.NewEncoder(out)
	if req.Resume && os.Getenv("KK_WEB_RESUME_BLOCKED") == "1" {
		_ = enc.Encode(WorkerMessage{Error: "resume_blocked"})
		os.Exit(0)
	}
	_ = enc.Encode(WorkerMessage{Accepted: true})
	_ = enc.Encode(WorkerMessage{Event: &Event{Stage: 3, Step: "D01", Status: "Running"}})
	_ = enc.Encode(WorkerMessage{Event: &Event{Stage: 3, Step: "D01", Line: "password=ssh-secret-293"}})
	_ = enc.Encode(WorkerMessage{Heartbeat: true})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	<-sig
	os.Exit(0)
}
func TestRunStopLogsAndSSE(t *testing.T) {
	t.Setenv("KK_WEB_WORKER_HELPER", "1")
	s, d := testServer(t, func(*Config, PreflightOptions) []Finding { return nil })
	h := s.Handler()
	saveTestDraft(t, s, d)
	id := startReport(t, s)
	if !waitReport(t, s, id).Passed {
		t.Fatal("preflight failed")
	}
	w := callAPI(t, h, "POST", "/api/v1/runs", map[string]string{"preflightID": id})
	if w.Code != 202 {
		t.Fatalf("run start: %d %s", w.Code, w.Body.String())
	}
	var run struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if active, _ := s.worker.active(); active {
			_ = s.worker.stop()
		}
	})
	if w = callAPI(t, h, "GET", "/api/v1/runs/"+run.ID, nil); w.Code != 200 || strings.Contains(w.Body.String(), "ssh-secret-293") {
		t.Fatalf("run status: %d", w.Code)
	}
	if w = callAPI(t, h, "POST", "/api/v1/runs", map[string]string{"preflightID": id}); w.Code != 409 {
		t.Fatalf("second run: %d", w.Code)
	}
	path, ok := s.stepPath("C01")
	if !ok {
		t.Fatal("step path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("节点 ready\npassword=ssh-secret-293\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w = callAPI(t, h, "GET", "/api/v1/runs/"+run.ID+"/steps/C01/logs?offset=1", nil)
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
	if active, _ := s.worker.active(); !active {
		t.Fatal("worker terminated after SSE client disconnect")
	}
	if w = callAPI(t, h, "POST", "/api/v1/runs/"+run.ID+"/stop", nil); w.Code != 202 || !strings.Contains(w.Body.String(), "cancellationRequested") {
		t.Fatalf("stop: %d %s", w.Code, w.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if active, _ := s.worker.active(); !active {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("worker not reaped")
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

func TestFailedPreflightAndResumeAreBlocked(t *testing.T) {
	t.Setenv("KK_WEB_WORKER_HELPER", "1")
	t.Setenv("KK_WEB_RESUME_BLOCKED", "1")
	s, d := testServer(t, func(*Config, PreflightOptions) []Finding {
		return []Finding{{Check: "disk", Severity: "Error", Evidence: "occupied"}}
	})
	h := s.Handler()
	saveTestDraft(t, s, d)
	id := startReport(t, s)
	if waitReport(t, s, id).Passed {
		t.Fatal("failed preflight was accepted")
	}
	if w := callAPI(t, h, "POST", "/api/v1/runs", map[string]string{"preflightID": id}); w.Code != 409 {
		t.Fatalf("failed preflight: %d", w.Code)
	}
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
	s, _ := testServer(t, func(*Config, PreflightOptions) []Finding { return nil })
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
	s, d := testServer(t, nil)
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

func TestWorkerLockHandoffAndServerRestart(t *testing.T) {
	t.Setenv("KK_WEB_WORKER_HELPER", "1")
	s, draft := testServer(t, nil)
	saveTestDraft(t, s, draft)
	state := NewRunState(ConfigLock{})
	state.Stages[2].Steps[0].Status = Running
	store, err := OpenStore(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Create(state); err != nil {
		t.Fatal(err)
	}
	path, _ := s.stepPath("D01")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("worker log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lock, err := AcquireWorkLock(s.opts.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	accepted, err := s.worker.start(WorkerRequest{RunID: "restart-test", WorkDir: s.opts.WorkDir}, lock)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-accepted:
		if got != "accepted" {
			t.Fatal(got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	defer func() {
		if active, _ := s.worker.active(); active {
			_ = s.worker.stop()
		}
	}()
	if other, err := AcquireWorkLock(s.opts.WorkDir); err == nil {
		other.Close()
		t.Fatal("worker did not retain lock")
	}
	restarted, err := NewServer(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	if active, _ := restarted.worker.active(); !active || restarted.runID != "restart-test" {
		t.Fatal("worker was not recovered")
	}
	deadline := time.Now().Add(3 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		events, _, _ := restarted.events.since(0)
		for _, event := range events {
			if event.Type == "log" && strings.Contains(string(event.Data), "worker log") {
				found = true
			}
		}
		if found {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !found {
		t.Fatal("recovered log was not published")
	}
	if err := restarted.worker.stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.worker.done:
	case <-time.After(7 * time.Second):
		t.Fatal("worker did not stop")
	}
}

func TestValidateReportsFieldPaths(t *testing.T) {
	s, d := testServer(t, nil)
	h := s.Handler()
	saveTestDraft(t, s, d)
	noRegistryRole := strings.Replace(d.YAML, "    registry: [node1]\n", "", 1)
	for _, tc := range []struct {
		name  string
		draft Draft
		path  string
		code  string
	}{
		{"yaml", Draft{YAML: "invalid", StorageMode: "ceph"}, "yaml", "invalid_yaml"},
		{"storage", Draft{YAML: d.YAML, Artifact: d.Artifact, StorageMode: "nfs"}, "storageMode", "invalid_storage"},
		{"etcd", Draft{YAML: strings.Replace(d.YAML, "    etcd: [node1]\n", "", 1), Artifact: d.Artifact, StorageMode: "ceph"}, "spec.roleGroups.etcd", "etcd_required"},
		{"registry", Draft{YAML: noRegistryRole, Artifact: d.Artifact, StorageMode: "ceph", InitializeRegistry: true}, "spec.roleGroups.registry", "registry_node_required"},
		{"role_host", Draft{YAML: strings.Replace(d.YAML, "    etcd: [node1]", "    etcd: [missing]", 1), Artifact: d.Artifact, StorageMode: "ceph"}, "spec.roleGroups.etcd", "invalid_role_host"},
		{"artifact", Draft{YAML: d.YAML, StorageMode: "ceph"}, "artifact", "artifact_required"},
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
func TestPreflightBlocksRunResumeAndRetry(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	s, d := testServer(t, func(*Config, PreflightOptions) []Finding {
		close(entered)
		<-release
		return nil
	})
	h := s.Handler()
	saveTestDraft(t, s, d)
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
	s.runID = "preflight-conflict"
	id := startReport(t, s)
	<-entered
	for _, tc := range []struct{ name, method, path string }{
		{"start", "POST", "/api/v1/runs"},
		{"resume", "POST", "/api/v1/runs/preflight-conflict/resume"},
		{"retry", "POST", "/api/v1/runs/preflight-conflict/steps/D01/retry"},
	} {
		w := callAPI(t, h, tc.method, tc.path, map[string]string{"preflightID": id})
		if w.Code != 409 || !strings.Contains(w.Body.String(), "workdir_locked") {
			t.Fatalf("%s during preflight: %d %s", tc.name, w.Code, w.Body.String())
		}
	}
	close(release)
	waitReport(t, s, id)
	if active, _ := s.worker.active(); active {
		t.Fatal("preflight must not leave a worker running")
	}
	// The lock is released before the report is published, so the next action
	// must not collide with it.
	if lock, err := AcquireWorkLock(s.opts.WorkDir); err != nil {
		t.Fatalf("work directory still locked after preflight: %v", err)
	} else {
		lock.Close()
	}
}
func TestRetryAcceptedAndBootstrap(t *testing.T) {
	t.Setenv("KK_WEB_WORKER_HELPER", "1")
	s, d := testServer(t, nil)
	h := s.Handler()
	if w := callAPI(t, h, "GET", "/api/v1/bootstrap", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "offline") {
		t.Fatalf("bootstrap %d %s", w.Code, w.Body.String())
	}
	saveTestDraft(t, s, d)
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
	if err := s.worker.stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.worker.done:
	case <-time.After(7 * time.Second):
		t.Fatal("worker did not stop")
	}
}
