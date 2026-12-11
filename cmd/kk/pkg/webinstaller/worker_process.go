package webinstaller

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

var ErrWorkerActive = errors.New("worker is already active")

type workerProcess struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	done       chan struct{}
	accepted   chan string
	stopping   bool
	onMessage  func(WorkerMessage)
	workDir    string
	executable string
	arguments  []string
	orphan     *workerIdentity
}

type workerIdentity struct {
	ID        string `json:"id"`
	PID       int    `json:"pid"`
	StartTime string `json:"startTime"`
}

func processStartTime(pid int) (string, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", err
	}
	end := strings.LastIndexByte(string(b), ')')
	if end < 0 {
		return "", fmt.Errorf("invalid process stat")
	}
	fields := strings.Fields(string(b[end+1:]))
	if len(fields) <= 19 || fields[0] == "Z" {
		return "", fmt.Errorf("process unavailable")
	}
	return fields[19], nil
}

func (p *workerProcess) matches(identity *workerIdentity) bool {
	if identity == nil || identity.PID <= 0 {
		return false
	}
	start, err := processStartTime(identity.PID)
	if err != nil || start != identity.StartTime {
		return false
	}
	pgid, err := syscall.Getpgid(identity.PID)
	if err != nil || pgid != identity.PID {
		return false
	}
	actual, err := os.Stat(fmt.Sprintf("/proc/%d/exe", identity.PID))
	if err != nil {
		return false
	}
	expected, err := os.Stat(p.executable)
	return err == nil && os.SameFile(actual, expected)
}

func (p *workerProcess) start(req WorkerRequest, lock *WorkLock) (<-chan string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil || p.matches(p.orphan) {
		return nil, ErrWorkerActive
	}
	if filepath.Base(filepath.Clean(p.workDir)) != "kubekey" {
		return nil, fmt.Errorf("workdir_must_be_kubekey")
	}
	req.InheritedWorkLock = true
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("invalid_worker_request")
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("worker_unavailable")
	}
	gateRead, gateWrite, err := os.Pipe()
	if err != nil {
		read.Close()
		write.Close()
		return nil, fmt.Errorf("worker_unavailable")
	}
	defer gateWrite.Close()
	cmd := exec.Command(p.executable, p.arguments...)
	cmd.Args[0] = filepath.Join(filepath.Dir(p.workDir), "kk")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin = bytes.NewReader(body)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.ExtraFiles = []*os.File{write, lock.file, gateRead}
	if err = cmd.Start(); err != nil {
		read.Close()
		write.Close()
		gateRead.Close()
		return nil, fmt.Errorf("worker_unavailable")
	}
	write.Close()
	gateRead.Close()
	startTime, err := processStartTime(cmd.Process.Pid)
	if err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		read.Close()
		return nil, fmt.Errorf("worker_unavailable")
	}
	marker, _ := json.Marshal(workerIdentity{ID: req.RunID, PID: cmd.Process.Pid, StartTime: startTime})
	if err := atomicPrivateFile(filepath.Join(p.workDir, ".kk-web", "run.json"), marker); err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		read.Close()
		return nil, fmt.Errorf("worker_unavailable")
	}
	_ = lock.transfer()
	if _, err := gateWrite.Write([]byte{1}); err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		read.Close()
		return nil, fmt.Errorf("worker_unavailable")
	}
	p.cmd = cmd
	p.orphan = nil
	p.stopping = false
	p.done = make(chan struct{})
	p.accepted = make(chan string, 1)
	done, accepted := p.done, p.accepted
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer read.Close()
		reader := bufio.NewReader(read)
		for {
			line, readErr := reader.ReadBytes('\n')
			var message WorkerMessage
			if len(line) == 0 && readErr != nil {
				return
			}
			if json.Unmarshal(line, &message) != nil {
				if readErr != nil {
					return
				}
				continue
			}
			if message.Accepted {
				select {
				case accepted <- "accepted":
				default:
				}
			}
			if message.Error != "" {
				select {
				case accepted <- message.Error:
				default:
				}
			}
			if p.onMessage != nil {
				p.onMessage(message)
			}
			if readErr != nil {
				return
			}
		}
	}()
	go func() {
		_ = cmd.Wait()
		<-readDone
		if lock, err := AcquireWorkLock(p.workDir); err == nil {
			store, err := OpenStore(p.workDir)
			if err == nil {
				if state, err := store.Snapshot(); err == nil && state != nil && state.Error != nil && state.Error.Code == "interrupted" && p.onMessage != nil {
					p.onMessage(WorkerMessage{Error: "interrupted"})
				}
			}
			lock.Close()
		}
		p.mu.Lock()
		if p.cmd == cmd {
			p.cmd = nil
		}
		p.mu.Unlock()
		close(done)
		select {
		case accepted <- "worker_exited":
		default:
		}
	}()
	return accepted, nil
}
func (p *workerProcess) active() (bool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cmd != nil || p.matches(p.orphan), p.stopping
}
func (p *workerProcess) stop() error {
	p.mu.Lock()
	if p.cmd == nil && !p.matches(p.orphan) {
		p.mu.Unlock()
		return fmt.Errorf("worker_not_running")
	}
	if p.stopping {
		p.mu.Unlock()
		return nil
	}
	p.stopping = true
	var pid int
	if p.cmd != nil {
		pid = p.cmd.Process.Pid
	} else {
		pid = p.orphan.PID
	}
	done := p.done
	orphan := p.orphan
	p.mu.Unlock()
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
		return fmt.Errorf("stop_failed")
	}
	go func() {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
			if orphan == nil && syscall.Kill(-pid, 0) == nil {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
		case <-timer.C:
			if orphan == nil || p.matches(orphan) {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
		}
	}()
	return nil
}

func (p *workerProcess) reconnect(identity workerIdentity) {
	if !p.matches(&identity) {
		return
	}
	p.mu.Lock()
	p.orphan = &identity
	p.done = make(chan struct{})
	done := p.done
	p.mu.Unlock()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if !p.matches(&identity) {
				break
			}
		}
		if lock, err := AcquireWorkLock(p.workDir); err == nil {
			store, err := OpenStore(p.workDir)
			if err == nil {
				if state, err := store.Snapshot(); err == nil && state != nil && state.Error != nil && state.Error.Code == "interrupted" && p.onMessage != nil {
					p.onMessage(WorkerMessage{Error: "interrupted"})
				}
			}
			lock.Close()
		}
		p.mu.Lock()
		if p.orphan != nil && p.orphan.PID == identity.PID && p.orphan.StartTime == identity.StartTime {
			p.orphan = nil
		}
		p.mu.Unlock()
		close(done)
	}()
}
