package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"acovia.net/terminax/internal/auth"
	"acovia.net/terminax/internal/core"
)

func openTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	store := auth.NewStore(dir)
	if err := store.SetPassword("admin", "correct horse"); err != nil {
		t.Fatal(err)
	}
	application, err := Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	return application
}

func TestAuthReload(t *testing.T) {
	application := openTestApp(t)

	external := auth.NewStore(application.DataDir)
	if err := external.SetPassword("admin", "second password"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := application.Auth.Authenticate("admin", "second password"); ok {
		t.Fatal("cached auth saw external change before Reload")
	}
	if err := application.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := application.Auth.Authenticate("admin", "second password"); !ok {
		t.Fatal("Reload did not pick up new password")
	}
}

func execText(snapshot ExecSnapshot) string {
	var lines []string
	for _, line := range snapshot.Lines {
		lines = append(lines, line.Text)
	}
	return strings.Join(lines, "\n")
}

func TestExecSessionKeepsHistoryAcrossCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	application := openTestApp(t)
	work := t.TempDir()

	first, err := application.Exec.Start("demo", work, `sh -c 'echo one'`)
	if err != nil {
		t.Fatalf("first start = %+v, %v", first, err)
	}
	if text := execText(first); !strings.Contains(text, "$ sh -c 'echo one'") {
		t.Fatalf("first start history = %q", text)
	}
	waitExec(t, application, "demo", 0, func(snapshot ExecSnapshot) bool { return !snapshot.Running })

	second, err := application.Exec.Start("demo", work, `sh -c 'echo two'`)
	if err != nil {
		t.Fatalf("second start = %+v, %v", second, err)
	}
	if text := execText(second); !strings.Contains(text, "one") || !strings.Contains(text, "$ sh -c 'echo two'") {
		t.Fatalf("second start history = %q", text)
	}
	waitExec(t, application, "demo", 0, func(snapshot ExecSnapshot) bool { return !snapshot.Running })

	final := application.Exec.Snapshot("demo", 0)
	if final == nil {
		t.Fatal("session missing after commands")
	}
	joined := execText(*final)
	for _, want := range []string{"$ sh -c 'echo one'", "one", "$ sh -c 'echo two'", "two"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("history = %q, missing %q", joined, want)
		}
	}
}

func waitExec(t *testing.T, application *App, name string, after uint64, done func(ExecSnapshot) bool) ExecSnapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var cleared, revision uint64
	for {
		snapshot := application.Exec.Wait(name, after, cleared, revision, ctx)
		if snapshot == nil {
			t.Fatal("session disappeared")
		}
		if done(*snapshot) {
			return *snapshot
		}
		cleared = snapshot.Cleared
		revision = snapshot.Revision
		after = 0
		if len(snapshot.Lines) > 0 {
			after = snapshot.Lines[len(snapshot.Lines)-1].Seq
		}
		if ctx.Err() != nil {
			t.Fatalf("command did not finish: %+v", *snapshot)
		}
	}
}

func TestReloadRemovesDeletedExecSession(t *testing.T) {
	application := openTestApp(t)
	dir := application.DataDir
	if _, err := application.Manager.Create(core.Instance{Name: "one", StartCommand: "sleep 30", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.Exec.Start("one", dir, "sleep 30"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "instances.json"), []byte(`{"instances":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := application.Reload(); err != nil {
		t.Fatal(err)
	}
	if snapshot := application.Exec.Snapshot("one", 0); snapshot != nil {
		t.Fatalf("exec session survived reconcile: %+v", snapshot)
	}
}

func TestExecClearDropsHistory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	application := openTestApp(t)
	work := t.TempDir()
	if _, err := application.Exec.Start("demo", work, `sh -c 'echo first'`); err != nil {
		t.Fatal(err)
	}
	waitExec(t, application, "demo", 0, func(snapshot ExecSnapshot) bool { return !snapshot.Running })
	application.Exec.Clear("demo")
	if snapshot := application.Exec.Snapshot("demo", 0); snapshot == nil || len(snapshot.Lines) != 0 || snapshot.Cleared == 0 {
		t.Fatalf("clear left state: %+v", snapshot)
	}
	if application.Exec.Clears()["demo"] == 0 {
		t.Fatal("clears did not report the session")
	}

	if _, err := application.Exec.Start("demo", work, `sh -c 'echo second'`); err != nil {
		t.Fatal(err)
	}
	waitExec(t, application, "demo", 0, func(snapshot ExecSnapshot) bool { return !snapshot.Running })
	final := application.Exec.Snapshot("demo", 0)
	joined := execText(*final)
	if strings.Contains(joined, "first") || !strings.Contains(joined, "second") {
		t.Fatalf("history after clear = %q", joined)
	}
}

func TestExecWaitWakesOnClear(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	application := openTestApp(t)
	work := t.TempDir()
	snapshot, err := application.Exec.Start("demo", work, "sleep 30")
	if err != nil {
		t.Fatal(err)
	}
	var after uint64
	if len(snapshot.Lines) > 0 {
		after = snapshot.Lines[len(snapshot.Lines)-1].Seq
	}
	application.Exec.Clear("demo")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cleared := application.Exec.Wait("demo", after, 0, snapshot.Revision, ctx)
	if cleared == nil || cleared.Cleared == 0 || !cleared.Running {
		t.Fatalf("wait after clear = %+v", cleared)
	}
	if err := application.Exec.Stop("demo"); err != nil {
		t.Fatal(err)
	}
	waitExec(t, application, "demo", 0, func(snapshot ExecSnapshot) bool { return !snapshot.Running })
}

func TestExecStartConflictAndStoppedInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	application := openTestApp(t)
	work := t.TempDir()
	if _, err := application.Exec.Start("demo", work, "sleep 30"); err != nil {
		t.Fatal(err)
	}
	if _, err := application.Exec.Start("demo", work, "echo again"); !errors.Is(err, core.ErrRunning) {
		t.Fatalf("second start error = %v, want ErrRunning", err)
	}
	if err := application.Exec.Stop("demo"); err != nil {
		t.Fatal(err)
	}
	waitExec(t, application, "demo", 0, func(snapshot ExecSnapshot) bool { return !snapshot.Running })
	if err := application.Exec.Input("demo", "text"); !errors.Is(err, core.ErrStopped) {
		t.Fatalf("input after stop error = %v, want ErrStopped", err)
	}
}

func TestExecFailedStartRecordsError(t *testing.T) {
	application := openTestApp(t)
	work := t.TempDir()
	snapshot, err := application.Exec.Start("demo", work, "/definitely/missing/terminax-command")
	if !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("start missing command error = %v, want ErrInvalid", err)
	}
	if snapshot.Running || len(snapshot.Lines) != 0 || snapshot.Command != "" {
		t.Fatalf("failed start snapshot = %+v", snapshot)
	}
	recorded := application.Exec.Snapshot("demo", 0)
	if recorded == nil {
		t.Fatal("failed start did not keep a session")
	}
	joined := execText(*recorded)
	if !strings.Contains(joined, "$ /definitely/missing/terminax-command") || !strings.Contains(joined, "error:") {
		t.Fatalf("failed start history = %q", joined)
	}
	if recorded.Running {
		t.Fatalf("failed start left session running: %+v", recorded)
	}
}

func TestStartCommandRejectsMissingWorkingDirectory(t *testing.T) {
	application := openTestApp(t)
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := application.Manager.Create(core.Instance{Name: "one", StartCommand: "true", WorkingDir: missing}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.StartCommand("one", "true"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("StartCommand error = %v, want ErrInvalid", err)
	}
	if snapshot := application.Exec.Snapshot("one", 0); snapshot != nil {
		t.Fatalf("missing directory still created an exec session: %+v", snapshot)
	}
}

func TestReloadKeepsUsersWhenAuthMissing(t *testing.T) {
	application := openTestApp(t)
	authPath := filepath.Join(application.DataDir, auth.FileName)
	original, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(authPath); err != nil {
		t.Fatal(err)
	}
	if err := application.Reload(); err == nil {
		t.Fatal("Reload succeeded with auth.json missing")
	}
	if _, ok, _ := application.Auth.Authenticate("admin", "correct horse"); !ok {
		t.Fatal("cached users stopped working after Reload with auth.json missing")
	}

	if err := os.WriteFile(authPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := application.Reload(); err == nil {
		t.Fatal("Reload succeeded with an empty auth.json")
	}
	if _, ok, _ := application.Auth.Authenticate("admin", "correct horse"); !ok {
		t.Fatal("cached users stopped working after Reload with an empty auth.json")
	}

	if err := os.WriteFile(authPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := application.Reload(); err != nil {
		t.Fatalf("Reload after restoring auth.json = %v", err)
	}
	if _, ok, _ := application.Auth.Authenticate("admin", "correct horse"); !ok {
		t.Fatal("users stopped working after restoring auth.json")
	}
}
