package core

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	StateStopped  = "stopped"
	StateRunning  = "running"
	StateStopping = "stopping"

	maxNameLength = 64
)

var (
	ErrNotFound = errors.New("instance not found")
	ErrExists   = errors.New("instance already exists")
	ErrRunning  = errors.New("instance is running")
	ErrStopped  = errors.New("instance is not running")
	ErrInvalid  = errors.New("invalid instance")
)

// Instance is one managed process: a start command and an optional stop
// command that is written to its standard input.
type Instance struct {
	Name         string    `json:"name"`
	StartCommand string    `json:"start_command"`
	StopCommand  string    `json:"stop_command,omitempty"`
	WorkingDir   string    `json:"working_dir,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Status is an instance together with its live process state.
type Status struct {
	Instance
	State     string     `json:"state"`
	PID       int        `json:"pid,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	ExitError string     `json:"exit_error,omitempty"`
}

// Line is one console line. Kind is "out", "in" or "sys".
type Line struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Event is published to console subscribers.
type Event struct {
	Kind   string
	Line   Line
	Status Status
}

// Snapshot is sent once when a console stream is opened.
type Snapshot struct {
	Status Status `json:"status"`
	Lines  []Line `json:"lines"`
}

func (in *Instance) normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.StartCommand = strings.TrimSpace(in.StartCommand)
	in.StopCommand = strings.TrimSpace(in.StopCommand)
	in.WorkingDir = strings.TrimSpace(in.WorkingDir)
	if in.WorkingDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			in.WorkingDir = home
		}
	}
	if in.CreatedAt.IsZero() {
		in.CreatedAt = time.Now()
	}
}

func (in Instance) validate() error {
	if in.Name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if utf8.RuneCountInString(in.Name) > maxNameLength {
		return fmt.Errorf("%w: name is longer than %d characters", ErrInvalid, maxNameLength)
	}
	if in.Name == "." || in.Name == ".." || strings.ContainsAny(in.Name, `/\`) {
		return fmt.Errorf("%w: name contains a path separator", ErrInvalid)
	}
	for _, r := range in.Name {
		if unicode.IsControl(r) {
			return fmt.Errorf("%w: name contains a control character", ErrInvalid)
		}
	}
	if in.StartCommand == "" {
		return fmt.Errorf("%w: start command is required", ErrInvalid)
	}
	if _, err := splitCommand(in.StartCommand); err != nil {
		return fmt.Errorf("%w: start command: %v", ErrInvalid, err)
	}
	return nil
}
