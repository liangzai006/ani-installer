package connector

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type outputTestConnection struct {
	Connection
	run func(stdout, stderr io.Writer) (int, error)
}

func (c outputTestConnection) PExec(_ string, _ io.Reader, stdout, stderr io.Writer, _ Host) (int, error) {
	return c.run(stdout, stderr)
}

func TestRunnerStreamsPrintableOutput(t *testing.T) {
	var published strings.Builder
	exitErr := errors.New("remote process exited")
	host := &BaseHost{Name: "worker-2", Password: "test-secret"}
	conn := outputTestConnection{run: func(stdout, stderr io.Writer) (int, error) {
		io.WriteString(stdout, "down")
		io.WriteString(stderr, "warning test-")
		io.WriteString(stdout, "loaded\r\n")
		io.WriteString(stderr, "secret\n")
		if got := published.String(); got != "[worker-2] downloaded\n[worker-2] warning [REDACTED]\n" {
			t.Fatalf("published before exit = %q", got)
		}
		io.WriteString(stdout, "final output")
		io.WriteString(stderr, "final warning")
		return 7, exitErr
	}}
	runner := Runner{Conn: conn, Host: host, InstallOutput: &published}
	out, code, err := runner.Exec("install", true)
	if out != "downloaded\r\nfinal output" || code != 7 || !errors.Is(err, exitErr) {
		t.Fatalf("Exec returned %q, %d, %v", out, code, err)
	}
	for _, line := range []string{"[worker-2] final output\n", "[worker-2] final warning\n"} {
		if strings.Count(published.String(), line) != 1 {
			t.Errorf("missing or repeated trailing line %q in %q", line, published.String())
		}
	}
}

func TestCommandLinesRepliesToSplitSudoPrompt(t *testing.T) {
	var published strings.Builder
	replies := 0
	lines := commandLines{
		emit: func(line []byte) error {
			_, err := published.Write(line)
			return err
		},
		reply: func() error { replies++; return nil },
	}
	for _, part := range []string{"starting\n[sudo] pass", "word for admin:", " "} {
		if _, err := io.WriteString(&lines, part); err != nil {
			t.Fatal(err)
		}
	}
	if replies != 1 || published.String() != "starting\n" {
		t.Fatalf("prompt produced %d replies and output %q", replies, published.String())
	}
	io.WriteString(&lines, "ready\nfinished")
	if err := lines.flush(); err != nil {
		t.Fatal(err)
	}
	if got := published.String(); got != "starting\nready\nfinished" {
		t.Fatalf("published = %q", got)
	}
}
