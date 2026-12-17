package webinstaller

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type Store struct {
	dir   string
	mu    sync.Mutex
	state *RunState
}

// ReadState is read-only and can be used while the installation holds the lock.
func ReadState(workDir string) (*RunState, error) {
	b, err := os.ReadFile(filepath.Join(workDir, ".ani-web", "state.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var state RunState
	if err := json.Unmarshal(b, &state); err != nil {
		return nil, err
	}
	normalizeState(&state)
	return &state, nil
}

// normalizeState fills defaults that older state files omit. A missing
// schemaVersion means the file predates the field and is the version 1 layout.
// It reports whether the in-memory state now differs from what was read.
func normalizeState(state *RunState) bool {
	changed := false
	if state.SchemaVersion == 0 {
		state.SchemaVersion = StateSchemaVersion
		changed = true
	}
	// Retry support depends on the running Web version, not the worker that
	// originally wrote the installation record.
	for _, stage := range state.Stages {
		for i := range stage.Steps {
			step := &stage.Steps[i]
			if retry := safeRetryStep(stage.Number, step.ID); step.SafeRetry != retry {
				step.SafeRetry = retry
				changed = true
			}
		}
	}
	return changed
}

// OpenStore must be called while the caller holds the work-directory lock.
func OpenStore(workDir string) (*Store, error) {
	dir := filepath.Join(workDir, ".ani-web")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var state RunState
	if err = json.Unmarshal(b, &state); err != nil {
		return nil, err
	}
	upgraded := normalizeState(&state)
	s.state = &state
	changed := state.Interrupt() || upgraded
	if state.Status == Failed && !state.Resume.RequiresReconcile {
		state.Resume.RequiresReconcile = true
		changed = true
	}
	if changed {
		if err = s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *Store) Snapshot() (*RunState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return nil, nil
	}
	b, err := json.Marshal(s.state)
	if err != nil {
		return nil, err
	}
	var out RunState
	err = json.Unmarshal(b, &out)
	return &out, err
}
func (s *Store) Create(state *RunState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != nil {
		return fmt.Errorf("run already exists")
	}
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	var copy RunState
	if err := json.Unmarshal(b, &copy); err != nil {
		return err
	}
	s.state = &copy
	if err := s.saveLocked(); err != nil {
		s.state = nil
		return err
	}
	return nil
}
func (s *Store) Update(fn func(*RunState) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return fmt.Errorf("run does not exist")
	}
	b, err := json.Marshal(s.state)
	if err != nil {
		return err
	}
	var next RunState
	if err = json.Unmarshal(b, &next); err != nil {
		return err
	}
	if err = fn(&next); err != nil {
		return err
	}
	old := s.state
	s.state = &next
	if err = s.saveLocked(); err != nil {
		s.state = old
		return err
	}
	return nil
}
func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".state-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(name, filepath.Join(s.dir, "state.json")); err != nil {
		return err
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
