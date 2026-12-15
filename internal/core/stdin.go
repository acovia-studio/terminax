package core

import (
	"fmt"
	"io"
	"strings"
	"time"
)

var stdinWriteTimeout = 5 * time.Second

type writeDeadliner interface {
	SetWriteDeadline(time.Time) error
}

// validateInputLine normalizes one stdin line and rejects empty, oversized or
// multi-line input.
func validateInputLine(text string) (string, error) {
	text = strings.TrimRight(text, "\r\n")
	if text == "" {
		return "", fmt.Errorf("%w: command is empty", ErrInvalid)
	}
	if len(text) > maxInputLength {
		return "", fmt.Errorf("%w: input is too long", ErrInvalid)
	}
	if strings.ContainsAny(text, "\r\n") {
		return "", fmt.Errorf("%w: send one line at a time", ErrInvalid)
	}
	return text, nil
}

// writeLine writes one line to a process stdin and bounds the wait when the
// child stops reading.
func writeLine(stdin io.WriteCloser, text string) error {
	if deadline, ok := stdin.(writeDeadliner); ok {
		if err := deadline.SetWriteDeadline(time.Now().Add(stdinWriteTimeout)); err == nil {
			defer func() {
				_ = deadline.SetWriteDeadline(time.Time{})
			}()
		}
	}
	_, err := io.WriteString(stdin, text+"\n")
	return err
}
