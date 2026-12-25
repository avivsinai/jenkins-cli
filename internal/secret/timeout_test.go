package secret

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/99designs/keyring"
	"github.com/stretchr/testify/require"
)

// returnsSoon fails the test if fn blocks. The keyring limit in these tests is
// 50ms, so a call that is bounded returns long before the deadline.
func returnsSoon(t *testing.T, failure string, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal(failure)
		return nil
	}
}

// silentKeyring never answers, like a keyring with an unlock prompt that nobody sees.
type silentKeyring struct {
	keyring.Keyring
	release chan struct{}
}

func (k silentKeyring) Get(string) (keyring.Item, error) {
	<-k.release
	return keyring.Item{}, keyring.ErrKeyNotFound
}

func TestStoreStopsWaitingForSilentKeyring(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("JK_KEYRING_TIMEOUT", "50ms")
	silent := silentKeyring{release: make(chan struct{})}
	defer close(silent.release)
	store := &Store{kr: silent}

	err := returnsSoon(t, "Get waits forever for a keyring that does not answer", func() error {
		_, err := store.Get(TokenKey("test"))
		return err
	})
	require.ErrorContains(t, err, "timed out")
	require.ErrorContains(t, err, "JK_KEYRING_TIMEOUT")
	require.ErrorContains(t, err, "JK_TOKEN")
}

func TestFileStoreWithoutTerminalNamesPassphraseVariable(t *testing.T) {
	t.Setenv("KEYRING_FILE_PASSWORD", "")
	t.Setenv("KEYRING_PASSWORD", "")
	stdin, err := os.Open(os.DevNull)
	require.NoError(t, err)
	defer func() { _ = stdin.Close() }()
	realStdin := os.Stdin
	os.Stdin = stdin
	defer func() { os.Stdin = realStdin }()

	cfg := keyring.Config{AllowedBackends: []keyring.BackendType{keyring.FileBackend}}
	require.NoError(t, configureFileBackend(&cfg, openOptions{fileDir: filepath.Join(t.TempDir(), "secrets")}))
	_, err = cfg.FilePasswordFunc("Enter passphrase")
	require.ErrorContains(t, err, "JK_KEYRING_PASSPHRASE")
}
