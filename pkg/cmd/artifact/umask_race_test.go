package artifact

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSaveArtifactNewFileRespectsUmask(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "fresh.txt")
	body := io.NopCloser(strings.NewReader("new content\n"))

	require.NoError(t, saveArtifact(dest, body))
	info, err := os.Stat(dest)
	require.NoError(t, err)
	perm := info.Mode().Perm()
	require.Equal(t, perm&0o022, os.FileMode(0), "group/other write bits must not be set regardless of umask: %v", perm)
}

func TestSaveArtifactExistingFileKeepsPermissions(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "exists.txt")
	require.NoError(t, os.WriteFile(dest, []byte("original\n"), 0o640))
	body := io.NopCloser(strings.NewReader("replacement\n"))

	require.NoError(t, saveArtifact(dest, body))
	contents, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "replacement\n", string(contents))
	info, err := os.Stat(dest)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}

func TestSaveArtifactRefusesSymlinkDestination(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	require.NoError(t, os.WriteFile(target, []byte("do not touch\n"), 0o600))
	link := filepath.Join(dir, "link.txt")
	require.NoError(t, os.Symlink(target, link))
	body := io.NopCloser(strings.NewReader("malicious\n"))

	err := saveArtifact(link, body)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrSymlinkDestination), "want symlink refusal, got: %v", err)
	contents, readErr := os.ReadFile(target)
	require.NoError(t, readErr)
	require.Equal(t, "do not touch\n", string(contents))
}
