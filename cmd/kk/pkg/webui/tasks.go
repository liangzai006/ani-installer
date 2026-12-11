package webui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

type InstallOptions struct {
	Offline            bool   `json:"offline"`
	Artifact           string `json:"artifact"`
	Storage            string `json:"storage"`
	InitializeRegistry bool   `json:"initializeRegistry"`
}

type TaskRequest struct {
	Operation string         `json:"operation"`
	Scope     string         `json:"scope,omitempty"`
	YAML      string         `json:"yaml"`
	Options   InstallOptions `json:"options"`
}

type Step struct {
	Title    string   `json:"title"`
	Pipeline string   `json:"pipeline"`
	Args     []string `json:"args,omitempty"`
	State    string   `json:"state"`
}

type Task struct {
	ID            string         `json:"id"`
	ParentID      string         `json:"parentId,omitempty"`
	Operation     string         `json:"operation"`
	Options       InstallOptions `json:"options"`
	State         string         `json:"state"`
	CreatedAt     time.Time      `json:"createdAt"`
	FinishedAt    *time.Time     `json:"finishedAt,omitempty"`
	Steps         []Step         `json:"steps"`
	Stages        []Stage        `json:"stages,omitempty"`
	Error         string         `json:"error,omitempty"`
	StopRequested bool           `json:"stopRequested,omitempty"`
}

var stopGrace = 10 * time.Second

type taskManager struct {
	mu                sync.Mutex
	workDir, stateDir string
	binary            string
	tasks             map[string]*Task
	active            string
	cancel            context.CancelFunc
	execute           func(context.Context, Step, io.Writer, func(string)) error
	stopping          bool
	closed            bool
	wg                sync.WaitGroup
}

func newTaskManager(workDir, stateDir, binary string) (*taskManager, error) {
	m := &taskManager{workDir: workDir, stateDir: stateDir, binary: binary, tasks: map[string]*Task{}}
	m.execute = func(ctx context.Context, step Step, output io.Writer, onLine func(string)) error {
		return executeCommand(ctx, m.binary, m.workDir, step, output, onLine)
	}
	if err := os.MkdirAll(filepath.Join(stateDir, "tasks"), 0700); err != nil {
		return nil, err
	}
	paths, err := filepath.Glob(filepath.Join(stateDir, "tasks", "*", "task.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var t Task
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, fmt.Errorf("读取安装任务 %s: %w", path, err)
		}
		if t.ID != filepath.Base(filepath.Dir(path)) {
			return nil, fmt.Errorf("安装任务目录与 ID 不一致")
		}
		if t.State == "running" {
			t.State, t.Error = "interrupted", "安装器进程已结束；可查看日志后从中断步骤继续"
			for i := range t.Steps {
				if t.Steps[i].State == "running" {
					t.Steps[i].State = "interrupted"
				}
			}
			for i := range t.Stages {
				if t.Stages[i].State == "running" {
					t.Stages[i].State = "interrupted"
				}
			}
			if err := m.persist(&t); err != nil {
				return nil, err
			}
		}
		m.tasks[t.ID] = &t
	}
	return m, nil
}

func (m *taskManager) dir(id string) string { return filepath.Join(m.stateDir, "tasks", id) }
func (m *taskManager) persist(t *Task) error {
	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(filepath.Join(m.dir(t.ID), "task.json"), raw)
}

func (m *taskManager) resolveArtifact(artifact string) string {
	if artifact == "" || filepath.IsAbs(artifact) {
		return artifact
	}
	return filepath.Join(m.workDir, artifact)
}

// commandArgs maps each step to the exact native KK CLI subcommand arguments.
func (m *taskManager) commandArgs(options InstallOptions, operation, pipeline, configPath string) []string {
	artifact := m.resolveArtifact(options.Artifact)
	switch pipeline {
	case "InitDependenciesPipeline":
		args := []string{"init", "os", "-f", configPath}
		if options.Offline && artifact != "" {
			args = append(args, "-a", artifact)
		}
		return args
	case "InitRegistryPipeline":
		return []string{"init", "registry", "-f", configPath}
	case "ArtifactImagesPushPipeline":
		if operation == "install" {
			return []string{"artifact", "images", "push", "-f", configPath, "--images-dir", filepath.Join(filepath.Dir(m.binary), "kubekey", "images")}
		}
		return []string{"artifact", "images", "push", "-f", configPath, "-a", artifact}
	case "AddNodesPipeline":
		args := []string{"add", "nodes", "-f", configPath}
		if options.Offline && artifact != "" {
			args = append(args, "-a", artifact, "--with-packages")
		}
		return append(args, "-y")
	case "CreateClusterPipeline":
		args := []string{"create", "cluster", "-f", configPath}
		args = append(args, "--with-local-storage="+options.Storage, "-y")
		return args
	default:
		return nil
	}
}

// plan validates the request and builds the ordered list of native KK CLI commands.
func (m *taskManager) plan(req TaskRequest) ([]Step, error) {
	if err := checkConfig(req.YAML); err != nil {
		return nil, err
	}
	if req.Options.Storage != "ceph" && req.Options.Storage != "local" {
		return nil, fmt.Errorf("存储请选择 ceph 或 local")
	}
	if req.Operation == "install" && !req.Options.Offline {
		return nil, fmt.Errorf("ANI 集群安装需要离线包")
	}
	artifact := m.resolveArtifact(req.Options.Artifact)
	if req.Options.Offline {
		if artifact == "" {
			return nil, fmt.Errorf("请选择安装机上的离线包")
		}
		stat, err := os.Stat(artifact)
		if err != nil {
			return nil, fmt.Errorf("离线包不可用：%w", err)
		}
		if !stat.Mode().IsRegular() {
			return nil, fmt.Errorf("离线包必须是文件")
		}
	}
	makeStep := func(title, pipeline string) Step {
		return Step{
			Title:    title,
			Pipeline: pipeline,
			Args:     m.commandArgs(req.Options, req.Operation, pipeline, "cluster.yaml"),
			State:    "pending",
		}
	}
	switch req.Operation {
	case "registry":
		return []Step{
			makeStep("安装节点依赖", "InitDependenciesPipeline"),
			makeStep("初始化 Registry", "InitRegistryPipeline"),
		}, nil
	case "images":
		if !req.Options.Offline {
			return nil, fmt.Errorf("导入镜像需要离线包")
		}
		return []Step{makeStep("导入离线镜像", "ArtifactImagesPushPipeline")}, nil
	case "add-nodes":
		return []Step{makeStep("扩容集群节点", "AddNodesPipeline")}, nil
	case "install":
		steps := []Step{makeStep("安装节点依赖", "InitDependenciesPipeline")}
		if req.Options.InitializeRegistry {
			steps = append(steps, makeStep("初始化 Registry", "InitRegistryPipeline"))
		}
		steps = append(steps, makeStep("推送镜像", "ArtifactImagesPushPipeline"))
		return append(steps, makeStep("安装集群", "CreateClusterPipeline")), nil
	default:
		return nil, fmt.Errorf("不支持的安装操作")
	}
}

type lineObserverWriter struct {
	mu     sync.Mutex
	dst    io.Writer
	buf    []byte
	onLine func(string)
}

func (w *lineObserverWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.dst.Write(p)
	if n > 0 && w.onLine != nil {
		w.buf = append(w.buf, p[:n]...)
		for {
			idx := bytes.IndexByte(w.buf, '\n')
			if idx < 0 {
				break
			}
			line := strings.TrimRight(string(w.buf[:idx]), "\r")
			w.buf = w.buf[idx+1:]
			w.onLine(line)
		}
		if len(w.buf) > 64*1024 {
			w.buf = w.buf[:0]
		}
	}
	return n, err
}

func (w *lineObserverWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 && w.onLine != nil {
		w.onLine(strings.TrimRight(string(w.buf), "\r"))
		w.buf = w.buf[:0]
	}
}

func executeCommand(ctx context.Context, binary, workDir string, step Step, output io.Writer, onLine func(string)) error {
	if binary == "" {
		return fmt.Errorf("未配置 KK 可执行文件路径")
	}
	if len(step.Args) == 0 {
		return fmt.Errorf("不支持的安装流程 %q", step.Pipeline)
	}
	cmd := exec.Command(binary, step.Args...)
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	observer := &lineObserverWriter{dst: output, onLine: onLine}
	cmd.Stdout = observer
	cmd.Stderr = observer
	if err := cmd.Start(); err != nil {
		return err
	}
	waitDone := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-waitDone:
		case <-ctx.Done():
			pid := cmd.Process.Pid
			_ = syscall.Kill(-pid, syscall.SIGTERM)
			timer := time.NewTimer(stopGrace)
			defer timer.Stop()
			select {
			case <-waitDone:
			case <-timer.C:
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
		}
	}()
	err := cmd.Wait()
	close(waitDone)
	<-watchDone
	observer.Flush()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

var errBusy = errors.New("已有安装任务正在执行，请等待完成或先停止该任务")

func (m *taskManager) start(req TaskRequest, parent string) (*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, fmt.Errorf("安装器正在关闭")
	}
	if m.active != "" {
		return nil, errBusy
	}
	var idBytes [8]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return nil, err
	}
	id := hex.EncodeToString(idBytes[:])
	steps, err := m.plan(req)
	if err != nil {
		return nil, err
	}
	if previous := m.tasks[parent]; previous != nil {
		for i := range steps {
			if i >= len(previous.Steps) || previous.Steps[i].Pipeline != steps[i].Pipeline || previous.Steps[i].State != "succeeded" {
				break
			}
			steps[i].State = "succeeded"
		}
	}
	if err := os.Mkdir(m.dir(id), 0700); err != nil {
		return nil, err
	}
	configPath := filepath.Join(m.dir(id), "cluster.yaml")
	if err := writePrivate(configPath, []byte(req.YAML)); err != nil {
		os.RemoveAll(m.dir(id))
		return nil, err
	}
	for i := range steps {
		steps[i].Args = m.commandArgs(req.Options, req.Operation, steps[i].Pipeline, configPath)
	}
	t := &Task{ID: id, ParentID: parent, Operation: req.Operation, Options: req.Options, State: "running", CreatedAt: time.Now(), Steps: steps}
	if req.Operation == "install" {
		t.Stages = installStages(req.Options)
		t.Stages[0].State = "succeeded"
	}
	if err := m.persist(t); err != nil {
		os.RemoveAll(m.dir(id))
		return nil, err
	}
	m.tasks[id], m.active, m.stopping = t, id, false
	snapshot := cloneTask(t)
	m.wg.Add(1)
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	go m.run(ctx, t)
	return snapshot, nil
}

func cloneTask(t *Task) *Task {
	copy := *t
	copy.Steps = make([]Step, len(t.Steps))
	for i, s := range t.Steps {
		s.Args = append([]string(nil), s.Args...)
		copy.Steps[i] = s
	}
	copy.Stages = append([]Stage(nil), t.Stages...)
	return &copy
}

func (m *taskManager) list() []*Task {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]*Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		result = append(result, cloneTask(t))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result
}

func (m *taskManager) get(id string) (*Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok {
		return nil, false
	}
	return cloneTask(t), true
}

func (m *taskManager) retry(id string) (*Task, error) {
	t, ok := m.get(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	if t.State == "running" || t.State == "succeeded" {
		return nil, fmt.Errorf("请选择失败、停止或中断的任务重试")
	}
	raw, err := os.ReadFile(filepath.Join(m.dir(id), "cluster.yaml"))
	if err != nil {
		return nil, err
	}
	return m.start(TaskRequest{Operation: t.Operation, YAML: string(raw), Options: t.Options}, id)
}

func (m *taskManager) run(ctx context.Context, t *Task) {
	defer m.wg.Done()
	log, err := os.OpenFile(filepath.Join(m.dir(t.ID), "output.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		m.finish(t, err)
		return
	}
	defer log.Close()
	for i := range t.Steps {
		m.mu.Lock()
		if m.stopping {
			m.mu.Unlock()
			m.finish(t, fmt.Errorf("任务已停止"))
			return
		}
		if t.Steps[i].State == "succeeded" {
			fmt.Fprintf(log, "\n=== %s：已完成，跳过 ===\n", t.Steps[i].Title)
			m.mu.Unlock()
			continue
		}
		t.Steps[i].State = "running"
		err = m.persist(t)
		if err != nil {
			m.mu.Unlock()
			m.finish(t, err)
			return
		}
		step := t.Steps[i]
		step.Args = append([]string(nil), step.Args...)
		m.mu.Unlock()
		if t.Operation == "install" {
			switch step.Pipeline {
			case "InitDependenciesPipeline":
				m.advanceStage(t, "environment", log)
			case "InitRegistryPipeline":
				m.advanceStage(t, "registry", log)
			case "ArtifactImagesPushPipeline":
				m.advanceStage(t, "images", log)
			case "CreateClusterPipeline":
				m.advanceStage(t, "cluster", log)
			}
		}
		fmt.Fprintf(log, "\n=== %s (kk %s) ===\n", step.Title, strings.Join(step.Args, " "))
		err = m.execute(ctx, step, log, func(line string) {
			if name := parseModuleFromLog(line); name != "" {
				m.reportModule(t, step.Pipeline, name, log)
			}
		})
		m.mu.Lock()
		if err != nil {
			if m.stopping {
				t.Steps[i].State = "stopped"
			} else {
				t.Steps[i].State = "failed"
			}
		} else {
			t.Steps[i].State = "succeeded"
		}
		m.mu.Unlock()
		if err != nil {
			fmt.Fprintln(log, err)
			m.finish(t, err)
			return
		}
	}
	m.finish(t, nil)
}

func (m *taskManager) finish(t *Task, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	t.FinishedAt = &now
	switch {
	case m.stopping:
		t.State, t.Error = "stopped", "任务已停止；已完成的节点或 Helm 操作保留"
	case err != nil:
		t.State, t.Error = "failed", err.Error()
	default:
		t.State = "succeeded"
	}
	for i := range t.Stages {
		if err == nil && !m.stopping {
			t.Stages[i].State = "succeeded"
		} else if t.Stages[i].State == "running" {
			t.Stages[i].State = t.State
		}
	}
	if persistErr := m.persist(t); persistErr != nil {
		t.State, t.Error = "failed", "保存任务结果失败："+persistErr.Error()
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.active, m.cancel, m.stopping = "", nil, false
}

func (m *taskManager) stop(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != id || id == "" {
		return fmt.Errorf("该任务未在执行")
	}
	m.stopping = true
	m.tasks[id].StopRequested = true
	m.cancel()
	return m.persist(m.tasks[id])
}

func (m *taskManager) close() {
	m.mu.Lock()
	m.closed = true
	id := m.active
	m.mu.Unlock()
	if id != "" {
		_ = m.stop(id)
	}
	m.wg.Wait()
}
