package core

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	manager, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func waitLine(t *testing.T, events <-chan Event, text string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Kind == "line" && event.Line.Text == text {
				return
			}
		case <-deadline:
			t.Fatalf("line %q did not arrive", text)
		}
	}
}

func waitState(t *testing.T, events <-chan Event, state string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Kind == "status" && event.Status.State == state {
				return
			}
		case <-deadline:
			t.Fatalf("state %q did not arrive", state)
		}
	}
}

func TestProcessStartAndInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	manager := newTestManager(t)
	if _, err := manager.Create(Instance{
		Name:         "echo",
		StartCommand: `sh -c 'echo ready; read line; echo "got:$line"'`,
	}); err != nil {
		t.Fatal(err)
	}

	_, events, cancel, err := manager.Watch("echo")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	if _, err := manager.Start("echo"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, events, "ready")
	if err := manager.Send("echo", "hello"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, events, "got:hello")
	waitState(t, events, StateStopped)
}

func TestProcessWorkingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	manager := newTestManager(t)
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "marker"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(Instance{
		Name:         "cwd",
		StartCommand: "sh -c 'test -f marker && echo indir'",
		WorkingDir:   directory,
	}); err != nil {
		t.Fatal(err)
	}

	_, events, cancel, err := manager.Watch("cwd")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	if _, err := manager.Start("cwd"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, events, "indir")
	waitState(t, events, StateStopped)
}

func TestProcessStopCommandThenKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	manager := newTestManager(t)
	if _, err := manager.Create(Instance{
		Name:         "server",
		StartCommand: `sh -c 'echo ready; while read line; do echo "cmd:$line"; [ "$line" = stop ] && break; done'`,
		StopCommand:  "stop",
	}); err != nil {
		t.Fatal(err)
	}

	_, events, cancel, err := manager.Watch("server")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	if _, err := manager.Start("server"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, events, "ready")
	if _, err := manager.Stop("server"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, events, "cmd:stop")
	waitState(t, events, StateStopped)
}

func TestProcessKillWithoutStopCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	manager := newTestManager(t)
	if _, err := manager.Create(Instance{
		Name:         "sleeper",
		StartCommand: "sh -c 'echo ready; sleep 30'",
	}); err != nil {
		t.Fatal(err)
	}

	_, events, cancel, err := manager.Watch("sleeper")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	if _, err := manager.Start("sleeper"); err != nil {
		t.Fatal(err)
	}
	waitLine(t, events, "ready")
	if _, err := manager.Stop("sleeper"); err != nil {
		t.Fatal(err)
	}
	waitState(t, events, StateStopped)
}

func TestConcurrentStartOnlyRunsOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	manager := newTestManager(t)
	if _, err := manager.Create(Instance{Name: "race", StartCommand: "sleep 30"}); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := manager.Start("race")
			results <- err
		}()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatalf("start results: %v, %v", first, second)
	}
	manager.Shutdown()
}

func TestSendRejectsOversizedInput(t *testing.T) {
	manager := newTestManager(t)
	if _, err := manager.Create(Instance{Name: "input", StartCommand: "true"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Send("input", strings.Repeat("x", maxInputLength+1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized send error = %v", err)
	}
}
