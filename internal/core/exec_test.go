//go:build unix

package core

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestExecStreamsOutputAndExitCode(t *testing.T) {
	var lines []ExecLine
	session, err := StartExec(context.Background(), ExecSpec{Directory: t.TempDir(), Command: "sh -c 'echo hello; echo oops >&2; exit 3'"}, func(line ExecLine) {
		lines = append(lines, line)
	})
	if err != nil {
		t.Fatal(err)
	}
	code, err := session.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if code != 3 {
		t.Fatalf("code = %d", code)
	}
	if len(lines) != 2 {
		t.Fatalf("lines = %+v", lines)
	}
	seen := map[string]string{}
	for _, line := range lines {
		seen[line.Text] = line.Stream
	}
	if seen["hello"] != "stdout" || seen["oops"] != "stderr" {
		t.Fatalf("streams = %+v", seen)
	}
}

func TestExecCancelKillsCommand(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	var once sync.Once
	done := make(chan error, 1)
	go func() {
		session, err := StartExec(ctx, ExecSpec{Directory: t.TempDir(), Command: "sh -c 'echo started; sleep 30'"}, func(line ExecLine) {
			if line.Text == "started" {
				once.Do(func() { close(started) })
			}
		})
		if err != nil {
			done <- err
			return
		}
		_, err = session.Wait()
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("command did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled command did not exit")
	}
}

func TestExecWritesStdin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var lines []ExecLine
	var mu sync.Mutex
	session, err := StartExec(ctx, ExecSpec{Directory: t.TempDir(), Command: `sh -c 'IFS= read -r line; echo "got:$line"'`}, func(line ExecLine) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, line)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.WriteLine("hello"); err != nil {
		t.Fatal(err)
	}
	code, err := session.Wait()
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 1 || lines[0].Text != "got:hello" {
		t.Fatalf("lines = %+v", lines)
	}
	if err := session.WriteLine("late"); err == nil {
		t.Fatal("WriteLine after exit succeeded")
	}
}

func TestWriteLineRejectsMultiLineAndOversizedInput(t *testing.T) {
	session := &ExecSession{}
	if err := session.WriteLine("two\nlines"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("multi-line error = %v", err)
	}
	if err := session.WriteLine(strings.Repeat("x", maxInputLength+1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized error = %v", err)
	}
}

func TestWriteLineTimeoutWhenPipeIsFull(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	old := stdinWriteTimeout
	stdinWriteTimeout = 50 * time.Millisecond
	defer func() { stdinWriteTimeout = old }()
	done := make(chan error, 1)
	go func() {
		done <- writeLine(writer, strings.Repeat("x", 1<<20))
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("blocked pipe write succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked pipe write did not time out")
	}
}
