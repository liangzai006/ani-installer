package localexec

import (
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCombinedOutputHook(t *testing.T) {
	t.Cleanup(func() { SetOutputHook(nil) })
	command := func() *exec.Cmd {
		return exec.Command("/bin/sh", "-c", "printf 'one\\ntwo\\n'; printf 'error\\n' >&2; exit 3")
	}
	SetOutputHook(nil)
	want, wantErr := command().CombinedOutput()
	got, gotErr := combinedOutput(command(), true)
	if string(got) != string(want) || gotErr.Error() != wantErr.Error() {
		t.Fatalf("nil hook changed output or error: %q / %v, want %q / %v", got, gotErr, want, wantErr)
	}
	var lines []string
	SetOutputHook(func(line string) { lines = append(lines, line) })
	got, gotErr = combinedOutput(command(), true)
	if string(got) != string(want) || gotErr.Error() != wantErr.Error() || strings.Join(lines, "|") != "one|two|error" {
		t.Fatalf("streaming: output %q, error %v, lines %q", got, gotErr, lines)
	}
	lines = nil
	got, gotErr = combinedOutput(command(), false)
	if string(got) != string(want) || gotErr.Error() != wantErr.Error() || len(lines) != 0 {
		t.Fatalf("silent command: output %q, error %v, lines %q", got, gotErr, lines)
	}
}

func TestCombinedOutputStreamsBeforeExit(t *testing.T) {
	t.Cleanup(func() { SetOutputHook(nil) })
	lines := make(chan string, 2)
	SetOutputHook(func(line string) { lines <- line })
	done := make(chan struct{})
	stdin, release := io.Pipe()
	defer stdin.Close()
	defer release.Close()
	cmd := exec.Command("/bin/sh", "-c", "printf 'first\\n'; IFS= read -r line; printf second")
	cmd.Stdin = stdin
	go func() {
		defer close(done)
		_, _ = combinedOutput(cmd, true)
	}()
	select {
	case line := <-lines:
		if line != "first" {
			t.Fatalf("first line: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("line was not delivered before the command finished")
	}
	if _, err := release.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	if err := release.Close(); err != nil {
		t.Fatal(err)
	}
	<-done
	if line := <-lines; line != "second" {
		t.Fatalf("last line: %q", line)
	}
}

func TestOutputHookConcurrentRegistration(t *testing.T) {
	t.Cleanup(func() { SetOutputHook(nil) })
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				SetOutputHook(func(string) {})
				_, _ = combinedOutput(exec.Command("/bin/echo", "line"), true)
				SetOutputHook(nil)
			}
		}()
	}
	wg.Wait()
}
