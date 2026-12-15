package logcmd

import (
	"strings"
	"testing"
)

func FuzzConsoleTail(f *testing.F) {
	// Retain LF, CRLF and unterminated lines from TestSelectLogLines.
	f.Add("a\nb\nc", uint8(2))
	f.Add("first\r\n错误: 甲\r\nother\r\n错误: 乙\r\n", uint8(1))
	f.Fuzz(func(t *testing.T, text string, count uint8) {
		if len(text) > 4096 || count == 0 {
			t.Skip()
		}
		text = strings.ToValidUTF8(text, "\uFFFD")
		lines := strings.SplitAfter(text, "\n")
		if lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		want := strings.Join(lines[max(0, len(lines)-int(count)):], "")
		opts := &logOptions{tailLines: int(count), maxBytes: len(text) + 1}
		got, truncated, _, err := selectLogLines(t.Context(), strings.NewReader(text), opts)
		if err != nil || truncated || string(got) != want {
			t.Fatalf("tail %d: got %q, truncated=%t, err=%v, want %q", count, got, truncated, err, want)
		}
	})
}
