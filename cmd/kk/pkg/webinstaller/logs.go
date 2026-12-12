package webinstaller

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type stepLogWriter struct {
	mu      sync.Mutex
	pending []byte
	publish func(string)
}

func (w *stepLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	for len(p) != 0 && w.publish != nil {
		line, rest, found := bytes.Cut(p, []byte("\n"))
		w.pending = append(w.pending, line...)
		if !found {
			break
		}
		w.publish(strings.TrimSuffix(string(w.pending), "\r"))
		w.pending = w.pending[:0]
		p = rest
	}
	return n, nil
}

func (w *stepLogWriter) finish() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) > 0 {
		w.publish(strings.TrimSuffix(string(w.pending), "\r"))
		w.pending = nil
	}
	w.publish = nil
}

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) {
	if !s.hasRun(r.PathValue("id")) {
		writeError(w, 404, "run_not_found")
		return
	}
	var offset int64
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			writeError(w, 400, "invalid_offset")
			return
		}
		offset = n
	}
	state, err := ReadState(s.opts.WorkDir)
	if err != nil {
		writeError(w, 500, "state_unavailable")
		return
	}
	if state == nil {
		writeError(w, 409, "step_not_started")
		return
	}
	id := r.PathValue("step")
	stage := state.stepStage(id)
	_, step, err := state.findStep(stage, id)
	if err != nil {
		writeError(w, 400, "invalid_step")
		return
	}
	if step.Status == Pending || step.Skipped {
		writeError(w, 409, "step_not_started")
		return
	}
	finished := step.Status == Succeeded || step.Status == Failed
	s.mu.Lock()
	draft, err := s.draft()
	s.mu.Unlock()
	if err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	cfg, err := ParseConfig([]byte(draft.YAML))
	if err != nil {
		writeError(w, 500, "config_unavailable")
		return
	}
	text, next, done, err := readLog(s.stepPath(stage, id), offset, finished, newRedactor(cfg))
	if err != nil {
		writeError(w, 400, "invalid_offset")
		return
	}
	writeJSON(w, 200, map[string]any{"content": text, "nextOffset": next, "done": done})
}
func readLog(path string, offset int64, finished bool, redact *redactor) (string, int64, bool, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		if offset > 0 {
			return "", offset, false, io.EOF
		}
		return "", 0, finished, nil
	}
	if err != nil {
		return "", offset, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", offset, false, err
	}
	if offset > info.Size() {
		return "", offset, false, io.EOF
	}
	reader := bufio.NewReader(f)
	var pos int64
	next := offset
	var result strings.Builder
	for {
		line, readErr := reader.ReadString('\n')
		start := pos
		pos += int64(len(line))
		if len(line) > 0 {
			safe := redact.line(strings.TrimSuffix(line, "\n"))
			if strings.HasSuffix(line, "\n") {
				safe += "\n"
			}
			if pos > offset {
				if readErr == io.EOF && !finished {
					break
				}
				if safe != line {
					if result.Len()+len("[REDACTED]\n") > 64<<10 {
						break
					}
					result.WriteString("[REDACTED]\n")
					next = pos
				} else {
					idx := 0
					if start < offset {
						idx = int(offset - start)
					}
					for idx < len(line) && !utf8.RuneStart(line[idx]) {
						idx++
					}
					available := (64 << 10) - result.Len()
					end := idx + available
					if end > len(line) {
						end = len(line)
					}
					for end < len(line) && end > idx && !utf8.RuneStart(line[end]) {
						end--
					}
					result.WriteString(strings.ToValidUTF8(line[idx:end], "�"))
					next = start + int64(end)
					if end < len(line) {
						break
					}
				}
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				return "", offset, false, readErr
			}
			break
		}
	}
	return result.String(), next, finished && next >= info.Size(), nil
}
