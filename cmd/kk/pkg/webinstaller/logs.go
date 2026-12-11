package webinstaller

import (
	"bufio"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) {
	if !s.hasRun(r.PathValue("id")) {
		writeError(w, 404, "run_not_found")
		return
	}
	path, ok := s.stepPath(r.PathValue("step"))
	if !ok {
		writeError(w, 400, "invalid_step")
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
	active, _ := s.worker.active()
	finished := !active
	if state, err := ReadState(s.opts.WorkDir); err == nil && state != nil {
		for _, stage := range state.Stages {
			for _, step := range stage.Steps {
				if step.ID == r.PathValue("step") {
					finished = step.Status == Succeeded || step.Status == Failed
				}
			}
		}
	}
	text, next, done, err := readLog(path, offset, finished, newRedactor(cfg))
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
