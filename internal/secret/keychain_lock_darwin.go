//go:build darwin

package secret

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const keychainLockPoll = 20 * time.Millisecond

// lockKeychain keeps other jk processes out of the Keychain until unlock is called.
func lockKeychain(ctx context.Context) (unlock func(), err error) {
	lockPath, err := keychainLockPath()
	if err != nil {
		return nil, fmt.Errorf("resolve keychain lock path: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, fmt.Errorf("create keychain lock directory: %w", err)
	}

	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open keychain lock: %w", err)
	}

	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			// Closing the file releases the lock.
			return func() { _ = file.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = file.Close()
			return nil, fmt.Errorf("acquire keychain lock: %w", err)
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, fmt.Errorf("%w: another jk process is using the Keychain and may show a prompt; answer the prompt or stop that process, then retry", ErrTimeout)
		case <-time.After(keychainLockPoll):
		}
	}
}

func keychainLockPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", serviceName, "keychain.lock"), nil
}
