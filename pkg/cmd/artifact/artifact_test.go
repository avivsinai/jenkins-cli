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

type fakeArtifactResponse struct {
	code   int
	status string
	body   io.ReadCloser
}

func (f *fakeArtifactResponse) StatusCode() int        { return f.code }
func (f *fakeArtifactResponse) Status() string         { return f.status }
func (f *fakeArtifactResponse) RawBody() io.ReadCloser { return f.body }

type trackingCloser struct {
	io.Reader
	closeCalls int
	closeErr   error
}

func (t *trackingCloser) Close() error {
	t.closeCalls++
	return t.closeErr
}

func TestSaveArtifactCopyErrorPreservesExistingFile(t *testing.T) {
	if !artifactCanVerifyReplacementAccess {
		t.Skip("this build refuses existing destinations whose access it cannot verify")
	}
	dest := filepath.Join(t.TempDir(), "report.txt")
	require.NoError(t, os.WriteFile(dest, []byte("valuable original\n"), 0o600))
	copyErr := errors.New("connection reset")
	closeErr := errors.New("response close failed")
	body := &trackingCloser{Reader: io.MultiReader(
		strings.NewReader("partial"),
		&errorReader{err: copyErr},
	), closeErr: closeErr}

	err := saveArtifact(dest, body)
	require.ErrorIs(t, err, copyErr)
	require.ErrorIs(t, err, closeErr)
	require.Equal(t, 1, body.closeCalls)
	contents, readErr := os.ReadFile(dest)
	require.NoError(t, readErr)
	require.Equal(t, "valuable original\n", string(contents), "failed download must preserve the existing destination")
}

func TestSaveArtifactCloseErrorLeavesDestinationUntouched(t *testing.T) {
	closeErr := errors.New("response close failed")
	for _, name := range []string{"existing", "missing"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "report.txt")
			if name == "existing" {
				if !artifactCanVerifyReplacementAccess {
					t.Skip("this build refuses existing destinations before the transfer")
				}
				require.NoError(t, os.WriteFile(dest, []byte("original\n"), 0o600))
			}
			payload := strings.NewReader("complete replacement\n")
			body := &trackingCloser{Reader: payload, closeErr: closeErr}

			require.ErrorIs(t, saveArtifact(dest, body), closeErr)
			require.Zero(t, payload.Len(), "transfer must complete before the failing close")
			require.Equal(t, 1, body.closeCalls)

			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			if name == "existing" {
				require.Len(t, entries, 1, "the temporary file should be removed")
				contents, err := os.ReadFile(dest)
				require.NoError(t, err)
				require.Equal(t, "original\n", string(contents))
			} else {
				require.Empty(t, entries, "neither destination nor temporary file should remain")
			}
		})
	}
}

func TestSaveArtifactRejectsReadOnlyDestination(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "report.txt")
	require.NoError(t, os.WriteFile(dest, []byte("original"), 0o600))
	require.NoError(t, os.Chmod(dest, 0o400))
	t.Cleanup(func() { _ = os.Chmod(dest, 0o600) })
	readErr := errors.New("read must not start")
	body := &trackingCloser{Reader: &errorReader{err: readErr}}

	err := saveArtifact(dest, body)
	require.ErrorIs(t, err, os.ErrPermission)
	require.NotErrorIs(t, err, readErr)
	require.Equal(t, 1, body.closeCalls)
	contents, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "original", string(contents))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestSaveArtifactRejectsHardLinkedDestination(t *testing.T) {
	if !artifactCanVerifyReplacementAccess {
		t.Skip("this build already refuses existing destinations")
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "report.txt")
	require.NoError(t, os.WriteFile(dest, []byte("original"), 0o600))
	if err := os.Link(dest, filepath.Join(dir, "other.txt")); err != nil {
		t.Skipf("test filesystem does not support hard links: %v", err)
	}
	body := &trackingCloser{Reader: strings.NewReader("replacement")}

	require.ErrorContains(t, saveArtifact(dest, body), "link")
	require.Equal(t, 1, body.closeCalls)
	contents, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "original", string(contents))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2)
}

func TestSaveArtifactRejectsDirectoryDestination(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "report.txt")
	require.NoError(t, os.Mkdir(dest, 0o700))
	body := &trackingCloser{Reader: strings.NewReader("replacement\n")}

	require.ErrorContains(t, saveArtifact(dest, body), "is not a regular file")
	require.Equal(t, 1, body.closeCalls)
	require.DirExists(t, dest)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

type errorReader struct{ err error }

func (r *errorReader) Read([]byte) (int, error) { return 0, r.err }

func TestSanitizeArtifactPath_DisallowsTraversal(t *testing.T) {
	outputDir := t.TempDir()

	_, _, _, err := sanitizeArtifactPath(outputDir, outputDir, "../escape/outside.txt")
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsafe artifact path")
}

func TestSanitizeArtifactPath_AllowsNestedPath(t *testing.T) {
	outputDirAbs := t.TempDir()
	outputDir := "downloads"

	dest, display, clean, err := sanitizeArtifactPath(outputDirAbs, outputDir, "nested/file with space.txt")
	require.NoError(t, err)
	require.Equal(t, "nested/file with space.txt", clean)
	require.Equal(t, filepath.Join(outputDirAbs, "nested", "file with space.txt"), dest)
	require.Equal(t, filepath.Join(outputDir, filepath.FromSlash(clean)), display)
}

func TestEnsureArtifactResponse_ErrorsOnNonSuccess(t *testing.T) {
	rc := &trackingCloser{Reader: strings.NewReader("failure")}
	resp := &fakeArtifactResponse{
		code:   404,
		status: "404 Not Found",
		body:   rc,
	}

	body, err := ensureArtifactResponse("bad.txt", resp)
	require.Error(t, err)
	require.Nil(t, body)
	require.Equal(t, 1, rc.closeCalls, "expected response body to be closed once")
}

func TestEnsureArtifactResponse_ReturnsBodyOnSuccess(t *testing.T) {
	rc := &trackingCloser{Reader: strings.NewReader("data")}
	resp := &fakeArtifactResponse{
		code:   200,
		status: "200 OK",
		body:   rc,
	}

	body, err := ensureArtifactResponse("good.txt", resp)
	require.NoError(t, err)
	require.Equal(t, rc, body)
	require.Zero(t, rc.closeCalls, "body should not be closed on success")
}

func TestEnsureArtifactResponse_EmptyBody(t *testing.T) {
	resp := &fakeArtifactResponse{
		code:   200,
		status: "200 OK",
		body:   nil,
	}

	body, err := ensureArtifactResponse("empty.txt", resp)
	require.Error(t, err)
	require.ErrorContains(t, err, "artifact response empty")
	require.Nil(t, body)
}
