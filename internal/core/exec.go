package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// ExecLine is one line printed by a command.
type ExecLine struct {
	Stream string
	Text   string
}

// ExecSpec describes one command run in an instance workspace.
type ExecSpec struct {
	Directory string
	Command   string
}

// ExecSession is one running command with a writable stdin.
type ExecSession struct {
	cmd     *exec.Cmd
	ctx     context.Context
	stdin   io.WriteCloser
	stdout  *os.File
	stderr  *os.File
	readers sync.WaitGroup
	killed  chan struct{}
	once    sync.Once

	writeMu     sync.Mutex
	mu          sync.Mutex
	stdinClosed bool
	code        int
	err         error
}

// StartExec splits spec.Command into argv, starts it in spec.Directory and
// streams stdout and stderr lines. Call Wait to collect the exit status.
func StartExec(ctx context.Context, spec ExecSpec, onLine func(ExecLine)) (*ExecSession, error) {
	cmd, err := prepareCommand(spec.Directory, spec.Command)
	if err != nil {
		return nil, err
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open stdin: %w", err)
	}
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdoutReader.Close()
		_ = stdoutWriter.Close()
		return nil, err
	}
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdoutReader.Close()
		_ = stdoutWriter.Close()
		_ = stderrReader.Close()
		_ = stderrWriter.Close()
		return nil, err
	}
	_ = stdoutWriter.Close()
	_ = stderrWriter.Close()

	session := &ExecSession{
		cmd:    cmd,
		ctx:    ctx,
		stdin:  stdin,
		stdout: stdoutReader,
		stderr: stderrReader,
		killed: make(chan struct{}),
	}

	var emitMu sync.Mutex
	emit := func(stream, text string) {
		if onLine == nil {
			return
		}
		line := ExecLine{Stream: stream, Text: cleanLine(text)}
		emitMu.Lock()
		onLine(line)
		emitMu.Unlock()
	}

	scan := func(stream string, file *os.File) {
		defer session.readers.Done()
		defer file.Close()
		err := scanLines(file, func(text string) {
			emit(stream, text)
		})
		if err != nil && !errors.Is(err, os.ErrClosed) {
			emit("stderr", "read "+stream+": "+err.Error())
		}
	}
	session.readers.Add(2)
	go scan("stdout", stdoutReader)
	go scan("stderr", stderrReader)
	go func() {
		select {
		case <-ctx.Done():
			_ = killTree(cmd)
		case <-session.killed:
		}
	}()
	return session, nil
}

// WriteLine sends one line to the command standard input.
func (s *ExecSession) WriteLine(text string) error {
	text, err := validateInputLine(text)
	if err != nil {
		return err
	}
	s.mu.Lock()
	stdin := s.stdin
	closed := s.stdinClosed
	s.mu.Unlock()
	if closed || stdin == nil {
		return fmt.Errorf("%w: command is not running", ErrStopped)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := writeLine(stdin, text); err != nil {
		return fmt.Errorf("write stdin: %w", err)
	}
	return nil
}

// Wait blocks until the command exits and drains its output. A non-zero exit
// status is returned in code; err is only set when the context was cancelled or
// waiting failed.
func (s *ExecSession) Wait() (int, error) {
	s.once.Do(func() {
		waitErr := s.cmd.Wait()
		close(s.killed)

		s.mu.Lock()
		stdin := s.stdin
		s.stdin = nil
		s.stdinClosed = true
		s.mu.Unlock()
		if stdin != nil {
			_ = stdin.Close()
		}

		if s.ctx.Err() != nil {
			_ = s.stdout.Close()
			_ = s.stderr.Close()
			s.readers.Wait()
			s.code, s.err = 0, s.ctx.Err()
			return
		}

		readersDone := make(chan struct{})
		go func() {
			s.readers.Wait()
			close(readersDone)
		}()
		select {
		case <-readersDone:
		case <-time.After(200 * time.Millisecond):
			// A detached grandchild can keep the pipes open; stop draining.
			_ = s.stdout.Close()
			_ = s.stderr.Close()
			<-readersDone
		}

		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				s.code, s.err = exitErr.ExitCode(), nil
				return
			}
			s.code, s.err = 0, waitErr
		}
	})
	return s.code, s.err
}
