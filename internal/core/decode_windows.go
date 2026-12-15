//go:build windows

package core

import (
	"syscall"
	"unicode/utf8"
	"unsafe"
)

// CP_OEMCP asks MultiByteToWideChar to use the system's OEM code page, which
// is what console tools such as ping write to a pipe (for example CP936/GBK).
const cpOEM = 1

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	multiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
)

// decodeOutput converts child process output to UTF-8. Windows console tools
// write in the OEM code page instead of UTF-8; output that already is valid
// UTF-8 is passed through untouched.
func decodeOutput(text string) string {
	if text == "" || utf8.ValidString(text) {
		return text
	}
	src := []byte(text)
	size, _, _ := multiByteToWideChar.Call(
		cpOEM, 0,
		uintptr(unsafe.Pointer(&src[0])), uintptr(len(src)),
		0, 0,
	)
	if size == 0 {
		return text
	}
	wide := make([]uint16, size)
	written, _, _ := multiByteToWideChar.Call(
		cpOEM, 0,
		uintptr(unsafe.Pointer(&src[0])), uintptr(len(src)),
		uintptr(unsafe.Pointer(&wide[0])), size,
	)
	if written == 0 {
		return text
	}
	return syscall.UTF16ToString(wide[:written])
}
