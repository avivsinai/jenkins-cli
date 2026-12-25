package secret

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/99designs/keyring"
	"github.com/stretchr/testify/require"
)

// holdKeychainLock takes the lock as another jk process does, in a temporary HOME.
func holdKeychainLock(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("JK_KEYRING_TIMEOUT", "50ms")
	lockPath, err := keychainLockPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(lockPath), 0o700))
	file, err := os.Create(lockPath)
	require.NoError(t, err)
	require.NoError(t, syscall.Flock(int(file.Fd()), syscall.LOCK_EX))
	t.Cleanup(func() { _ = file.Close() })
}

func TestStoreStopsWaitingForKeychainLock(t *testing.T) {
	holdKeychainLock(t)
	store := &Store{kr: keyring.NewArrayKeyring(nil)}

	err := returnsSoon(t, "Set waits forever for the lock of another jk process", func() error {
		return store.Set(TokenKey("test"), "token-value")
	})
	require.ErrorContains(t, err, "timed out")
	require.ErrorContains(t, err, "another jk process")
	require.NotContains(t, err.Error(), "token-value")
}

func TestFileStoreIgnoresKeychainLock(t *testing.T) {
	holdKeychainLock(t)
	t.Setenv("KEYRING_BACKEND", "")
	store, err := Open(WithAllowFileFallback(true), WithPassphrase("test-pass"), WithFileDir(filepath.Join(t.TempDir(), "secrets")))
	require.NoError(t, err)

	err = returnsSoon(t, "the file store waits for the Keychain lock", func() error {
		return store.Set(TokenKey("test"), "token-value")
	})
	require.NoError(t, err)
}
