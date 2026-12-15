// Package app owns terminax's shared runtime state.
package app

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"acovia.net/terminax/internal/auth"
	"acovia.net/terminax/internal/core"
)

// App ties together the instance manager, credentials, sessions and commands.
type App struct {
	Version  string
	DataDir  string
	Manager  *core.Manager
	Auth     *auth.Store
	Sessions *Sessions
	Exec     *ExecManager

	ops sync.Mutex
}

// Open loads credentials and instances from dataDir.
func Open(dataDir, version string) (*App, error) {
	store := auth.NewStore(dataDir)
	if _, err := store.Load(); err != nil {
		if errors.Is(err, auth.ErrNotConfigured) {
			return nil, fmt.Errorf("no login configured in %s: run `terminax passwd <username> --data-dir %s` first", dataDir, dataDir)
		}
		return nil, err
	}
	manager, err := core.Open(dataDir)
	if err != nil {
		return nil, err
	}
	return &App{
		Version:  version,
		DataDir:  dataDir,
		Manager:  manager,
		Auth:     store,
		Sessions: NewSessions(store),
		Exec:     NewExecManager(),
	}, nil
}

// Reload re-reads auth.json and instances.json and reconciles command sessions.
// A missing or empty auth.json is an error and leaves the cached users intact.
func (a *App) Reload() error {
	a.ops.Lock()
	defer a.ops.Unlock()
	users, err := a.Auth.PrepareReload()
	if err != nil {
		return err
	}
	if err := a.Manager.Reload(); err != nil {
		return err
	}
	a.Auth.ApplyReload(users)
	active := make(map[string]bool)
	for _, status := range a.Manager.Statuses() {
		active[status.Name] = true
	}
	a.Exec.Reconcile(active)
	return nil
}

// Close stops command sessions and managed instance processes.
func (a *App) Close() {
	a.ops.Lock()
	defer a.ops.Unlock()
	a.Exec.Close()
	a.Manager.Shutdown()
}

// UpdateInstance renames or edits an instance and moves its command session.
func (a *App) UpdateInstance(name string, instance core.Instance) (core.Status, error) {
	a.ops.Lock()
	defer a.ops.Unlock()
	status, err := a.Manager.Update(name, instance)
	if err == nil && name != status.Name {
		a.Exec.Rekey(name, status.Name)
	}
	return status, err
}

// DeleteInstance removes an instance and its command session.
func (a *App) DeleteInstance(name string) error {
	a.ops.Lock()
	defer a.ops.Unlock()
	if err := a.Manager.Delete(name); err != nil {
		return err
	}
	a.Exec.Remove(name)
	return nil
}

// StartCommand starts a command in an instance workspace.
func (a *App) StartCommand(name, command string) (ExecSnapshot, error) {
	a.ops.Lock()
	defer a.ops.Unlock()
	directory, _, err := a.InstanceDirectory(name)
	if err != nil {
		return ExecSnapshot{}, err
	}
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		return ExecSnapshot{}, fmt.Errorf("%w: working directory not found: %s", core.ErrInvalid, directory)
	}
	return a.Exec.Start(name, directory, command)
}

// StopCommand cancels the current command of one instance.
func (a *App) StopCommand(name string) error {
	a.ops.Lock()
	defer a.ops.Unlock()
	return a.Exec.Stop(name)
}

// InputCommand writes one line to the current command of one instance.
func (a *App) InputCommand(name, text string) error {
	a.ops.Lock()
	defer a.ops.Unlock()
	return a.Exec.Input(name, text)
}

// ClearCommands drops the buffered command output of one instance.
func (a *App) ClearCommands(name string) error {
	a.ops.Lock()
	defer a.ops.Unlock()
	if _, err := a.Manager.Status(name); err != nil {
		return err
	}
	a.Exec.Clear(name)
	a.Manager.NotifyState()
	return nil
}

// InstanceDirectory resolves an instance's working directory.
func (a *App) InstanceDirectory(name string) (string, core.Status, error) {
	status, err := a.Manager.Status(name)
	if err != nil {
		return "", core.Status{}, err
	}
	return core.ExpandDir(status.WorkingDir), status, nil
}
