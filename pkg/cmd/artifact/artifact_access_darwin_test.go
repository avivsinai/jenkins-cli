//go:build cgo

package artifact

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestSaveArtifactReplacesItsOwnDownload(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "report.txt")
	require.NoError(t, saveArtifact(dest, io.NopCloser(strings.NewReader("first"))))
	// macOS adds this attribute itself, but not in every launch context.
	const provenance = "com.apple.provenance"
	if _, err := unix.Getxattr(dest, provenance, nil); err != nil {
		_ = unix.Setxattr(dest, provenance, []byte("fixture"), 0)
		if _, err := unix.Getxattr(dest, provenance, nil); err != nil {
			t.Skipf("this process cannot get a file with %s: %v", provenance, err)
		}
	}

	require.NoError(t, saveArtifact(dest, io.NopCloser(strings.NewReader("second"))))
	contents, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "second", string(contents))

	const userAttr = "user.jk_test"
	require.NoError(t, unix.Setxattr(dest, userAttr, []byte("fixture"), 0))
	require.ErrorContains(t, saveArtifact(dest, io.NopCloser(strings.NewReader("third"))), "extended attributes")
}
