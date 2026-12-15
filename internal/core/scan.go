package core

import (
	"bufio"
	"os"
)

// scanLines feeds each line from file to emit until EOF.
func scanLines(file *os.File, emit func(string)) error {
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		emit(decodeOutput(scanner.Text()))
	}
	return scanner.Err()
}
