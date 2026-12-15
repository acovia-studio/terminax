//go:build unix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func terminationSignals() []os.Signal {
	return []os.Signal{os.Interrupt, unix.SIGTERM}
}
