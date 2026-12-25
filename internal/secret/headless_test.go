//go:build !windows

package secret

import (
	"os"
	"testing"

	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
)

func TestKeyringTimeoutWithPipedStdinAtTerminal(t *testing.T) {
	ptmx, tty, err := pty.Open()
	require.NoError(t, err)
	defer func() { _ = ptmx.Close() }()
	defer func() { _ = tty.Close() }()
	stdin, err := os.Open(os.DevNull)
	require.NoError(t, err)
	defer func() { _ = stdin.Close() }()
	realStdin, realStderr := os.Stdin, os.Stderr
	defer func() { os.Stdin, os.Stderr = realStdin, realStderr }()
	os.Stdin, os.Stderr = stdin, tty

	// An SSH session without a display.
	t.Setenv("JK_KEYRING_TIMEOUT", "")
	t.Setenv("CI", "")
	t.Setenv("SSH_CONNECTION", "client 1 server 22")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")

	limit, err := keyringTimeout()
	require.NoError(t, err)
	require.Equal(t, keyringTimeoutInteractive, limit, "the user at the terminal can answer a prompt")
}
