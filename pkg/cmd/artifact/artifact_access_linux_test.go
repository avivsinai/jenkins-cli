package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestSaveArtifactRejectsDestinationWithExtendedAttributes(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "report.txt")
	require.NoError(t, os.WriteFile(dest, []byte("original"), 0o600))
	const attr = "user.jk_test"
	err := unix.Setxattr(dest, attr, []byte("fixture"), 0)
	if errors.Is(err, unix.ENOTSUP) {
		t.Skip("test filesystem does not support extended attributes")
	}
	require.NoError(t, err)
	readErr := errors.New("read must not start")
	body := &trackingCloser{Reader: &errorReader{err: readErr}}

	err = saveArtifact(dest, body)
	require.ErrorContains(t, err, "extended attributes")
	require.NotErrorIs(t, err, readErr)
	require.Equal(t, 1, body.closeCalls)
	contents, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "original", string(contents))
	value := make([]byte, 20)
	n, err := unix.Getxattr(dest, attr, value)
	require.NoError(t, err)
	require.Equal(t, "fixture", string(value[:n]))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}
