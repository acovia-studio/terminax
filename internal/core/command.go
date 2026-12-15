package core

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

// splitCommand splits a command string into argv without invoking a shell.
// Whitespace separates arguments; single and double quotes group them. A
// backslash escapes whitespace, quotes and another backslash, so Windows paths
// such as C:\data remain intact.
func splitCommand(command string) ([]string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, errors.New("command is empty")
	}
	var (
		args    []string
		current strings.Builder
		quote   rune
		started bool
	)
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		char := runes[i]
		switch quote {
		case '\'':
			if char == '\'' {
				quote = 0
			} else {
				current.WriteRune(char)
			}
			started = true
		case '"':
			if char == '"' {
				quote = 0
			} else if char == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				current.WriteRune(runes[i])
			} else {
				current.WriteRune(char)
			}
			started = true
		default:
			switch {
			case char == '\'' || char == '"':
				quote = char
				started = true
			case unicode.IsSpace(char):
				if started {
					args = append(args, current.String())
					current.Reset()
					started = false
				}
			case char == '\\' && i+1 < len(runes):
				next := runes[i+1]
				if unicode.IsSpace(next) || next == '\'' || next == '"' || next == '\\' {
					i++
					current.WriteRune(next)
				} else {
					current.WriteRune(char)
				}
				started = true
			default:
				current.WriteRune(char)
				started = true
			}
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if started {
		args = append(args, current.String())
	}
	if len(args) == 0 {
		return nil, errors.New("command is empty")
	}
	return args, nil
}

// ExpandDir expands a leading ~ using the terminax process user's home.
func ExpandDir(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func prepareCommand(directory, command string) (*exec.Cmd, error) {
	argv, err := splitCommand(command)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = ExpandDir(directory)
	cmd.Env = os.Environ()
	configureCommand(cmd)
	return cmd, nil
}
