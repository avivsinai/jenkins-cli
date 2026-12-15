package artifact

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSaveArtifactNewFileRespectsUmask(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "fresh.txt")
	reference := filepath.Join(dir, "reference.txt")
	require.NoError(t, os.WriteFile(reference, nil, 0o666))
	want, err := os.Stat(reference)
	require.NoError(t, err)

	body := io.NopCloser(strings.NewReader("new content\n"))
	require.NoError(t, saveArtifact(dest, body))
	info, err := os.Stat(dest)
	require.NoError(t, err)
	require.Equal(t, want.Mode().Perm(), info.Mode().Perm(), "match ordinary file creation on this filesystem")
}

func TestSaveArtifactExistingFileKeepsPermissions(t *testing.T) {
	if !artifactCanVerifyReplacementAccess {
		t.Skip("this build refuses existing destinations whose access it cannot verify")
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "exists.txt")
	require.NoError(t, os.WriteFile(dest, []byte("original\n"), 0o600))
	require.NoError(t, os.Chmod(dest, 0o640))
	want, err := os.Stat(dest)
	require.NoError(t, err)
	body := io.NopCloser(strings.NewReader("replacement\n"))

	require.NoError(t, saveArtifact(dest, body))
	contents, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "replacement\n", string(contents))
	info, err := os.Stat(dest)
	require.NoError(t, err)
	require.Equal(t, want.Mode().Perm(), info.Mode().Perm())
}

func TestSaveArtifactRefusesSymlinkDestination(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	require.NoError(t, os.WriteFile(target, []byte("do not touch\n"), 0o600))
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create symlinks on this Windows runner: %v", err)
		}
		require.NoError(t, err)
	}
	body := io.NopCloser(strings.NewReader("replacement\n"))

	err := saveArtifact(link, body)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrSymlinkDestination), "want symlink refusal, got: %v", err)
	contents, readErr := os.ReadFile(target)
	require.NoError(t, readErr)
	require.Equal(t, "do not touch\n", string(contents))
}
