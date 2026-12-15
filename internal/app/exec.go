package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"acovia.net/terminax/internal/core"
)

const maxExecLines = 2048

var errCommandNotRunning = fmt.Errorf("%w: command is not running", core.ErrStopped)

// ExecLine is one output or marker line in an instance command session.
type ExecLine struct {
	Seq    uint64 `json:"seq"`
	Stream string `json:"stream"`
	Text   string `json:"text"`
}

// ExecSnapshot is the current state and buffered output of one instance session.
type ExecSnapshot struct {
	Running    bool       `json:"running"`
	Command    string     `json:"command,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Cleared    uint64     `json:"cleared,omitempty"`
	Revision   uint64     `json:"revision,omitempty"`
	Lines      []ExecLine `json:"lines,omitempty"`
}

type execSession struct {
	mu         sync.Mutex
	lines      []ExecLine
	seq        uint64
	running    bool
	command    string
	startedAt  time.Time
	finishedAt *time.Time
	cancel     context.CancelFunc
	current    *core.ExecSession
	removed    bool
	cleared    uint64
	revision   uint64
	changed    chan struct{}
}

func newExecSession() *execSession {
	return &execSession{changed: make(chan struct{})}
}

func (s *execSession) notifyLocked() {
	s.revision++
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *execSession) appendLineLocked(stream, text string) {
	s.seq++
	s.lines = append(s.lines, ExecLine{Seq: s.seq, Stream: stream, Text: text})
	if len(s.lines) > maxExecLines {
		s.lines = s.lines[len(s.lines)-maxExecLines:]
	}
	s.notifyLocked()
}

func (s *execSession) addLine(line core.ExecLine) {
	s.mu.Lock()
	s.appendLineLocked(line.Stream, line.Text)
	s.mu.Unlock()
}

func (s *execSession) snapshotLocked(after uint64) ExecSnapshot {
	snapshot := ExecSnapshot{
		Running:  s.running,
		Command:  s.command,
		Cleared:  s.cleared,
		Revision: s.revision,
	}
	if !s.startedAt.IsZero() {
		started := s.startedAt
		snapshot.StartedAt = &started
	}
	if s.finishedAt != nil {
		finished := *s.finishedAt
		snapshot.FinishedAt = &finished
	}
	for _, line := range s.lines {
		if line.Seq > after {
			snapshot.Lines = append(snapshot.Lines, line)
		}
	}
	return snapshot
}

func (s *execSession) snapshot(after uint64) ExecSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked(after)
}

func (s *execSession) completeLocked(message string) {
	s.running = false
	finished := time.Now()
	s.finishedAt = &finished
	s.cancel = nil
	s.current = nil
	if message == "" {
		s.notifyLocked()
		return
	}
	s.appendLineLocked("sys", message)
}

func (s *execSession) wait(exec *core.ExecSession) {
	code, err := exec.Wait()
	s.mu.Lock()
	switch {
	case errors.Is(err, context.Canceled):
		s.completeLocked("cancelled")
	case err != nil:
		s.completeLocked("error: " + err.Error())
	case code != 0:
		s.completeLocked("exit code " + strconv.Itoa(code))
	default:
		s.completeLocked("")
	}
	s.mu.Unlock()
}

func (s *execSession) stop() {
	s.mu.Lock()
	s.removed = true
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ExecManager keeps one persistent command session per instance.
type ExecManager struct {
	mu       sync.Mutex
	closed   bool
	sessions map[string]*execSession
	wait     sync.WaitGroup
}

// NewExecManager returns an empty command-session manager.
func NewExecManager() *ExecManager {
	return &ExecManager{sessions: make(map[string]*execSession)}
}

// Start appends a new command to an instance's persistent session.
func (m *ExecManager) Start(name, directory, command string) (ExecSnapshot, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ExecSnapshot{}, errors.New("command manager is closed")
	}
	session := m.sessions[name]
	if session == nil {
		session = newExecSession()
		m.sessions[name] = session
	}
	m.wait.Add(1)
	m.mu.Unlock()

	session.mu.Lock()
	if session.running {
		session.mu.Unlock()
		m.wait.Done()
		return ExecSnapshot{}, fmt.Errorf("%w: a command is already running", core.ErrRunning)
	}
	session.running = true
	session.command = command
	session.startedAt = time.Now()
	session.finishedAt = nil
	session.appendLineLocked("cmd", "$ "+command)
	ctx, cancel := context.WithCancel(context.Background())
	session.cancel = cancel
	session.mu.Unlock()

	exec, err := core.StartExec(ctx, core.ExecSpec{Directory: directory, Command: command}, session.addLine)
	if err != nil {
		cancel()
		session.mu.Lock()
		session.completeLocked("error: " + err.Error())
		session.mu.Unlock()
		m.wait.Done()
		return ExecSnapshot{}, fmt.Errorf("%w: could not start command: %v", core.ErrInvalid, err)
	}
	session.mu.Lock()
	session.current = exec
	removed := session.removed
	session.mu.Unlock()

	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if removed || closed {
		cancel()
	}

	go func() {
		defer m.wait.Done()
		session.wait(exec)
	}()
	return session.snapshot(0), nil
}

// Input writes one line to the running command's stdin.
func (m *ExecManager) Input(name, text string) error {
	session := m.lookup(name)
	if session == nil {
		return errCommandNotRunning
	}
	session.mu.Lock()
	exec := session.current
	session.mu.Unlock()
	if exec == nil {
		return errCommandNotRunning
	}
	return exec.WriteLine(text)
}

// Stop cancels the currently running command.
func (m *ExecManager) Stop(name string) error {
	session := m.lookup(name)
	if session == nil {
		return errCommandNotRunning
	}
	session.mu.Lock()
	cancel := session.cancel
	session.mu.Unlock()
	if cancel == nil {
		return errCommandNotRunning
	}
	cancel()
	return nil
}

func (m *ExecManager) lookup(name string) *execSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[name]
}

// Snapshot returns the session state and lines after seq.
func (m *ExecManager) Snapshot(name string, after uint64) *ExecSnapshot {
	session := m.lookup(name)
	if session == nil {
		return nil
	}
	snapshot := session.snapshot(after)
	return &snapshot
}

// Wait blocks until the session changes, new lines arrive or ctx ends.
func (m *ExecManager) Wait(name string, after, cleared, revision uint64, ctx context.Context) *ExecSnapshot {
	session := m.lookup(name)
	if session == nil {
		return nil
	}
	for {
		session.mu.Lock()
		snapshot := session.snapshotLocked(after)
		if len(snapshot.Lines) > 0 || snapshot.Cleared != cleared || snapshot.Revision != revision {
			session.mu.Unlock()
			return &snapshot
		}
		changed := session.changed
		session.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return m.Snapshot(name, after)
		}
	}
}

// Clear drops the buffered output without stopping a running command.
func (m *ExecManager) Clear(name string) {
	session := m.lookup(name)
	if session == nil {
		return
	}
	session.mu.Lock()
	session.lines = nil
	session.cleared++
	session.notifyLocked()
	session.mu.Unlock()
}

// Clears returns the clear generations for sessions that have been cleared.
func (m *ExecManager) Clears() map[string]uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	clears := make(map[string]uint64)
	for name, session := range m.sessions {
		session.mu.Lock()
		if session.cleared > 0 {
			clears[name] = session.cleared
		}
		session.mu.Unlock()
	}
	return clears
}

// Rekey moves a session when an instance is renamed.
func (m *ExecManager) Rekey(oldName, newName string) {
	m.mu.Lock()
	if session := m.sessions[oldName]; session != nil {
		delete(m.sessions, oldName)
		m.sessions[newName] = session
	}
	m.mu.Unlock()
}

// Remove stops and forgets an instance session.
func (m *ExecManager) Remove(name string) {
	m.mu.Lock()
	session := m.sessions[name]
	delete(m.sessions, name)
	m.mu.Unlock()
	if session != nil {
		session.stop()
	}
}

// Reconcile removes sessions for instances that no longer exist.
func (m *ExecManager) Reconcile(valid map[string]bool) {
	var removed []*execSession
	m.mu.Lock()
	for name, session := range m.sessions {
		if !valid[name] {
			delete(m.sessions, name)
			removed = append(removed, session)
		}
	}
	m.mu.Unlock()
	for _, session := range removed {
		session.stop()
	}
}

// Close cancels all running commands and waits for them to exit.
func (m *ExecManager) Close() {
	m.mu.Lock()
	m.closed = true
	sessions := make([]*execSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	m.sessions = make(map[string]*execSession)
	m.mu.Unlock()
	for _, session := range sessions {
		session.stop()
	}
	m.wait.Wait()
}
