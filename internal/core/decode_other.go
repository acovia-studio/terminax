//go:build !windows

package core

// decodeOutput leaves child process output unchanged on platforms whose
// programs normally emit UTF-8.
func decodeOutput(text string) string {
	return text
}
