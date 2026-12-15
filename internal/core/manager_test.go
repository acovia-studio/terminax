package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestManagerPersistsInstances(t *testing.T) {
	dir := t.TempDir()
	manager, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	created, err := manager.Create(Instance{Name: "alpha", StartCommand: "echo hello", WorkingDir: "/srv/example"})
	if err != nil {
		t.Fatal(err)
	}
	if created.State != StateStopped {
		t.Fatalf("state = %q", created.State)
	}

	data, err := os.ReadFile(filepath.Join(dir, instancesFile))
	if err != nil {
		t.Fatal(err)
	}
	var disk diskFile
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	if len(disk.Instances) != 1 || disk.Instances[0].Name != "alpha" {
		t.Fatalf("instances = %+v", disk.Instances)
	}
	if disk.Instances[0].WorkingDir != "/srv/example" {
		t.Fatalf("working dir = %q", disk.Instances[0].WorkingDir)
	}

	updated, err := manager.Update("alpha", Instance{
		Name:         "beta",
		StartCommand: "sleep 1",
		StopCommand:  "stop",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "beta" || updated.StopCommand != "stop" {
		t.Fatalf("updated = %+v", updated)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	statuses := reopened.Statuses()
	if len(statuses) != 1 || statuses[0].Name != "beta" {
		t.Fatalf("statuses = %+v", statuses)
	}
	if statuses[0].CreatedAt.IsZero() {
		t.Fatal("created_at was not preserved")
	}

	if err := reopened.Delete("beta"); err != nil {
		t.Fatal(err)
	}
	if got := reopened.Statuses(); len(got) != 0 {
		t.Fatalf("statuses after delete = %+v", got)
	}
}

func TestManagerUpdatesRunningInstance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell commands are unix-only")
	}
	manager, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(Instance{Name: "live", StartCommand: "sleep 30"}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Start("live"); err != nil {
		t.Fatal(err)
	}
	defer manager.Shutdown()
	updated, err := manager.Update("live", Instance{
		Name:         "live",
		StartCommand: "echo changed",
		StopCommand:  "stop",
		WorkingDir:   "~",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.State != StateRunning || updated.StartCommand != "echo changed" || updated.StopCommand != "stop" {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestManagerRejectsInvalidInstances(t *testing.T) {
	manager, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	for _, instance := range []Instance{
		{StartCommand: "echo hi"},
		{Name: "a/b", StartCommand: "echo hi"},
		{Name: "alpha"},
	} {
		if _, err := manager.Create(instance); !errors.Is(err, ErrInvalid) {
			t.Fatalf("Create(%+v) error = %v", instance, err)
		}
	}

	if _, err := manager.Create(Instance{Name: "alpha", StartCommand: "echo hi"}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(Instance{Name: "alpha", StartCommand: "echo bye"}); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate error = %v", err)
	}
	if _, err := manager.Update("missing", Instance{Name: "x", StartCommand: "echo hi"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing update error = %v", err)
	}
	if err := manager.Delete("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing delete error = %v", err)
	}
}

func TestDefaultWorkingDirIsHome(t *testing.T) {
	manager, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	status, err := manager.Create(Instance{Name: "home", StartCommand: "echo hi"})
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if status.WorkingDir != home {
		t.Fatalf("working dir = %q, want %q", status.WorkingDir, home)
	}
	resolved := ExpandDir(status.WorkingDir)
	if resolved != home {
		t.Fatalf("resolved working dir = %q, want %q", resolved, home)
	}
	nested := ExpandDir("~/sub")
	if nested != filepath.Join(home, "sub") {
		t.Fatalf("nested working dir = %q", nested)
	}
}

func TestManagerReload(t *testing.T) {
	dir := t.TempDir()
	manager, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(Instance{Name: "alpha", StartCommand: "echo one", WorkingDir: "/tmp/one"}); err != nil {
		t.Fatal(err)
	}
	disk := diskFile{Instances: []Instance{
		{Name: "alpha", StartCommand: "echo two", WorkingDir: "/tmp/two"},
		{Name: "beta", StartCommand: "echo beta"},
	}}
	data, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, instancesFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(); err != nil {
		t.Fatal(err)
	}
	statuses := manager.Statuses()
	if len(statuses) != 2 {
		t.Fatalf("statuses = %+v", statuses)
	}
	alpha, err := manager.Status("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if alpha.StartCommand != "echo two" || alpha.WorkingDir != "/tmp/two" {
		t.Fatalf("alpha = %+v", alpha)
	}
	beta, err := manager.Status("beta")
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if beta.WorkingDir != home {
		t.Fatalf("beta working dir = %q, want %q", beta.WorkingDir, home)
	}

	if err := os.WriteFile(filepath.Join(dir, instancesFile), []byte(`{"instances":[{"name":"beta","start_command":"echo beta"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Status("alpha"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("alpha after reload error = %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, instancesFile), []byte(`not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(); err == nil {
		t.Fatal("invalid reload succeeded")
	}
	if _, err := manager.Status("beta"); err != nil {
		t.Fatalf("failed reload changed instances: %v", err)
	}
}

func TestManagerRejectsStartAfterShutdown(t *testing.T) {
	manager := newTestManager(t)
	if _, err := manager.Create(Instance{Name: "closed", StartCommand: "true"}); err != nil {
		t.Fatal(err)
	}
	manager.Shutdown()
	if _, err := manager.Start("closed"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("start after shutdown error = %v", err)
	}
}

func TestLoadInstancesRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	manager, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(Instance{Name: "alpha", StartCommand: "echo hi"}); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, instancesFile), []byte(`{"instances":[],"extra":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(); err == nil {
		t.Fatal("Reload accepted instances.json with an unknown field")
	}
	statuses := manager.Statuses()
	if len(statuses) != 1 || statuses[0].Name != "alpha" {
		t.Fatalf("failed reload changed instances: %+v", statuses)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("Open accepted instances.json with an unknown field")
	}
}

func TestLoadInstancesRequiresInstancesKey(t *testing.T) {
	dir := t.TempDir()
	manager, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(Instance{Name: "alpha", StartCommand: "echo hi"}); err != nil {
		t.Fatal(err)
	}

	for _, content := range []string{`{"instance":[]}`, `{}`} {
		if err := os.WriteFile(filepath.Join(dir, instancesFile), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := manager.Reload(); err == nil {
			t.Fatalf("Reload accepted %s without instances key", content)
		}
		statuses := manager.Statuses()
		if len(statuses) != 1 || statuses[0].Name != "alpha" {
			t.Fatalf("failed reload for %s changed instances: %+v", content, statuses)
		}
		if _, err := Open(dir); err == nil {
			t.Fatalf("Open accepted %s without instances key", content)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, instancesFile), []byte(`{"instances":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(); err != nil {
		t.Fatalf("Reload of empty instances = %v", err)
	}
	if statuses := manager.Statuses(); len(statuses) != 0 {
		t.Fatalf("statuses after empty reload = %+v", statuses)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("Open of empty instances = %v", err)
	}
	if statuses := reopened.Statuses(); len(statuses) != 0 {
		t.Fatalf("reopened statuses = %+v", statuses)
	}

	missing, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open with missing instances.json = %v", err)
	}
	if statuses := missing.Statuses(); len(statuses) != 0 {
		t.Fatalf("missing file statuses = %+v", statuses)
	}
}

func TestLoadInstancesRejectsTrailingData(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, instancesFile), []byte(`{"instances":[]}{"instances":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("Open accepted trailing data in instances.json")
	}
}
