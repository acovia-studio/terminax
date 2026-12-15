package core

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	maxLines       = 2000
	maxInputLength = 4096
	stopGrace      = 10 * time.Second
)

// ansi removes terminal colour codes so the web console stays plain text.
var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

type process struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	manager *Manager

	starting  bool
	instance  Instance
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	state     string
	pid       int
	startedAt time.Time
	exitError string

	lines      []Line
	subs       map[chan Event]struct{}
	done       chan struct{}
	generation uint64
}

func newProcess(instance Instance, manager *Manager) *process {
	return &process{
		instance: instance,
		manager:  manager,
		state:    StateStopped,
		subs:     make(map[chan Event]struct{}),
	}
}

func (p *process) status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.statusLocked()
}

func (p *process) statusLocked() Status {
	status := Status{
		Instance:  p.instance,
		State:     p.state,
		PID:       p.pid,
		ExitError: p.exitError,
	}
	if !p.startedAt.IsZero() {
		started := p.startedAt
		status.StartedAt = &started
	}
	return status
}

func (p *process) busy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cmd != nil || p.starting
}

func (p *process) currentInstance() Instance {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.instance
}

func (p *process) setInstance(instance Instance) {
	p.mu.Lock()
	p.instance = instance
	p.mu.Unlock()
}

func (p *process) start() error {
	p.mu.Lock()
	if p.cmd != nil || p.starting {
		name := p.instance.Name
		p.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrRunning, name)
	}
	p.starting = true
	command := p.instance.StartCommand
	workingDir := p.instance.WorkingDir
	p.mu.Unlock()
	failed := true
	defer func() {
		if failed {
			p.mu.Lock()
			p.starting = false
			p.mu.Unlock()
		}
	}()

	cmd, err := prepareCommand(workingDir, command)
	if err != nil {
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open stdin: %w", err)
	}
	output, writer, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("open output: %w", err)
	}
	cmd.Stdout = writer
	cmd.Stderr = writer

	if err := cmd.Start(); err != nil {
		_ = writer.Close()
		_ = output.Close()
		_ = stdin.Close()
		return fmt.Errorf("start process: %w", err)
	}
	_ = writer.Close()

	p.mu.Lock()
	p.cmd = cmd
	p.stdin = stdin
	p.state = StateRunning
	p.pid = cmd.Process.Pid
	p.startedAt = time.Now()
	p.exitError = ""
	p.done = make(chan struct{})
	p.lines = nil
	p.generation++
	generation := p.generation
	p.starting = false
	failed = false
	p.addLineLocked("sys", "started: "+command)
	p.publishLocked(Event{Kind: "status", Status: p.statusLocked()})
	p.mu.Unlock()
	if p.manager != nil {
		p.manager.notifyState()
	}

	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		p.read(output, generation)
	}()
	go p.wait(cmd, output, outputDone)
	return nil
}

func (p *process) read(output *os.File, generation uint64) {
	defer output.Close()
	err := scanLines(output, func(text string) {
		p.addLineIfCurrent(generation, "out", text)
	})
	if err != nil && !errors.Is(err, os.ErrClosed) {
		p.addLineIfCurrent(generation, "sys", "read output: "+err.Error())
	}
}

func (p *process) wait(cmd *exec.Cmd, output *os.File, outputDone <-chan struct{}) {
	err := cmd.Wait()
	select {
	case <-outputDone:
	case <-time.After(500 * time.Millisecond):
		_ = output.Close()
	}

	p.writeMu.Lock()
	p.mu.Lock()
	if p.cmd != cmd {
		p.mu.Unlock()
		p.writeMu.Unlock()
		return
	}
	stdin := p.stdin
	p.stdin = nil
	p.mu.Unlock()
	p.writeMu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}

	p.mu.Lock()
	p.cmd = nil
	p.pid = 0
	stoppedByUser := p.state == StateStopping
	p.state = StateStopped
	p.exitError = ""
	if stoppedByUser {
		p.addLineLocked("sys", "stopped")
	} else if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			p.exitError = fmt.Sprintf("exit code %d", exitErr.ExitCode())
		} else {
			p.exitError = err.Error()
		}
		p.addLineLocked("sys", p.exitError)
	} else {
		p.addLineLocked("sys", "process exited")
	}
	if p.done != nil {
		close(p.done)
	}
	p.publishLocked(Event{Kind: "status", Status: p.statusLocked()})
	p.mu.Unlock()
	if p.manager != nil {
		p.manager.notifyState()
	}
}

func (p *process) stop() error {
	p.mu.Lock()
	cmd := p.cmd
	if cmd == nil {
		p.mu.Unlock()
		return nil
	}
	if p.state == StateStopping {
		p.mu.Unlock()
		return nil
	}
	p.state = StateStopping
	p.addLineLocked("sys", "stopping")
	p.publishLocked(Event{Kind: "status", Status: p.statusLocked()})
	stopCommand := p.instance.StopCommand
	stdin := p.stdin
	done := p.done
	generation := p.generation
	p.mu.Unlock()
	if p.manager != nil {
		p.manager.notifyState()
	}

	if stopCommand != "" && stdin != nil {
		go p.stopWithCommand(cmd, stdin, done, stopCommand, generation)
	} else {
		go p.kill(cmd)
	}
	return nil
}

func (p *process) stopWithCommand(cmd *exec.Cmd, stdin io.WriteCloser, done <-chan struct{}, command string, generation uint64) {
	timer := time.NewTimer(stopGrace)
	defer timer.Stop()
	p.writeMu.Lock()
	err := writeLine(stdin, command)
	p.writeMu.Unlock()
	if err != nil {
		p.addLineIfCurrent(generation, "sys", "stop command: "+err.Error())
	} else {
		p.addLineIfCurrent(generation, "in", command)
	}
	select {
	case <-done:
	case <-timer.C:
		p.kill(cmd)
	}
}

func (p *process) kill(cmd *exec.Cmd) {
	p.mu.Lock()
	if p.cmd != cmd {
		p.mu.Unlock()
		return
	}
	p.addLineLocked("sys", "killing process tree")
	p.mu.Unlock()

	if err := killTree(cmd); err != nil {
		p.addLine("sys", "kill: "+err.Error())
	}
}

func (p *process) clearLines() {
	p.mu.Lock()
	p.lines = nil
	p.publishLocked(Event{Kind: "clear"})
	p.mu.Unlock()
}

func (p *process) send(text string) error {
	text, err := validateInputLine(text)
	if err != nil {
		return err
	}
	p.mu.Lock()
	stdin := p.stdin
	running := p.cmd != nil
	name := p.instance.Name
	p.mu.Unlock()
	if !running || stdin == nil {
		return fmt.Errorf("%w: %s", ErrStopped, name)
	}
	p.writeMu.Lock()
	err = writeLine(stdin, text)
	p.writeMu.Unlock()
	if err != nil {
		return fmt.Errorf("write stdin: %w", err)
	}
	p.addLine("in", text)
	return nil
}

func (p *process) watch() (Snapshot, <-chan Event, func()) {
	events := make(chan Event, 256)
	p.mu.Lock()
	p.subs[events] = struct{}{}
	lines := make([]Line, len(p.lines))
	copy(lines, p.lines)
	snapshot := Snapshot{
		Status: p.statusLocked(),
		Lines:  lines,
	}
	p.mu.Unlock()

	cancel := func() {
		p.mu.Lock()
		if _, ok := p.subs[events]; ok {
			delete(p.subs, events)
			close(events)
		}
		p.mu.Unlock()
	}
	return snapshot, events, cancel
}

func (p *process) addLine(kind, text string) {
	p.mu.Lock()
	p.addLineLocked(kind, text)
	p.mu.Unlock()
}

func (p *process) addLineIfCurrent(generation uint64, kind, text string) {
	p.mu.Lock()
	if p.generation == generation {
		p.addLineLocked(kind, text)
	}
	p.mu.Unlock()
}

func (p *process) addLineLocked(kind, text string) {
	line := Line{Kind: kind, Text: cleanLine(text)}
	p.lines = append(p.lines, line)
	if len(p.lines) > maxLines {
		p.lines = p.lines[len(p.lines)-maxLines:]
	}
	p.publishLocked(Event{Kind: "line", Line: line})
}

func (p *process) publishLocked(event Event) {
	for ch := range p.subs {
		select {
		case ch <- event:
		default:
		}
	}
}

func (p *process) terminate() {
	p.mu.Lock()
	cmd := p.cmd
	done := p.done
	p.mu.Unlock()
	if cmd == nil {
		return
	}
	if !p.isRunning(cmd) {
		return
	}
	if err := killTree(cmd); err != nil {
		p.addLine("sys", "shutdown kill: "+err.Error())
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

func (p *process) isRunning(cmd *exec.Cmd) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cmd == cmd
}

func cleanLine(text string) string {
	text = strings.TrimRight(text, "\r")
	if strings.ContainsRune(text, '\x1b') {
		text = ansi.ReplaceAllString(text, "")
	}
	return text
}
