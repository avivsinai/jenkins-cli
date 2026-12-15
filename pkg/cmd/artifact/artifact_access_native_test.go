//go:build windows || (darwin && cgo)

package artifact

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSaveArtifactRejectsDifferentNativeACL(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "report.txt")
	require.NoError(t, os.WriteFile(dest, []byte("original"), 0o600))

	var cmd *exec.Cmd
	var message string
	if runtime.GOOS == "darwin" {
		// Change access metadata without removing ordinary file write access.
		cmd = exec.Command("/bin/chmod", "+a", "group:everyone deny execute", dest)
		message = "file has an ACL"
	} else {
		// Turning inherited ACEs into explicit ACEs retains their permissions
		// while ensuring the destination cannot inherit the staging file's ACL.
		cmd = exec.Command("icacls.exe", dest, "/inheritance:d")
		message = "access controls do not match destination"
	}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "setting the test file's ACL failed: %s", output)

	readErr := errors.New("read must not start")
	body := &trackingCloser{Reader: &errorReader{err: readErr}}
	err = saveArtifact(dest, body)
	require.ErrorContains(t, err, message)
	require.NotErrorIs(t, err, readErr)
	require.Equal(t, 1, body.closeCalls)
	contents, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "original", string(contents))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}
