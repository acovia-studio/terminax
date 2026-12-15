//go:build windows

package core

import "testing"

func TestDecodeOutputOEMCodePage(t *testing.T) {
	// GBK (CP936) bytes for "来自 127.0.0.1 的回复: 字节=32 时间<1ms TTL=128".
	raw := []byte{
		0xc0, 0xb4, 0xd7, 0xd4, ' ', '1', '2', '7', '.', '0', '.', '0', '.', '1', ' ',
		0xb5, 0xc4, 0xbb, 0xd8, 0xb8, 0xb4, ':', ' ',
		0xd7, 0xd6, 0xbd, 0xda, '=', '3', '2', ' ',
		0xca, 0xb1, 0xbc, 0xe4, '<', '1', 'm', 's', ' ', 'T', 'T', 'L', '=', '1', '2', '8',
	}
	want := "来自 127.0.0.1 的回复: 字节=32 时间<1ms TTL=128"
	if got := decodeOutput(string(raw)); got != want {
		t.Fatalf("decodeOutput(GBK) = %q, want %q", got, want)
	}
}

func TestDecodeOutputKeepsUTF8(t *testing.T) {
	text := "你好 terminax"
	if got := decodeOutput(text); got != text {
		t.Fatalf("decodeOutput(UTF-8) = %q, want %q", got, text)
	}
}
