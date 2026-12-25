package secret

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"golang.org/x/term"
)

const (
	keyringTimeoutHeadless    = 3 * time.Second
	keyringTimeoutInteractive = 60 * time.Second
)

// ErrTimeout reports that the OS keyring, or the lock that serializes access to
// the macOS Keychain, did not become available in time.
var ErrTimeout = errors.New("timed out waiting for the keyring")

func keyringTimeout() (time.Duration, error) {
	if value := strings.TrimSpace(os.Getenv(envTimeout)); value != "" {
		limit, err := time.ParseDuration(value)
		if err != nil || limit <= 0 {
			return 0, fmt.Errorf("%s must be a positive duration (for example, 90s or 2m)", envTimeout)
		}
		return limit, nil
	}
	if headless() {
		return keyringTimeoutHeadless, nil
	}
	return keyringTimeoutInteractive, nil
}

// headless reports whether nobody can answer an unlock prompt: there is no
// terminal, and no desktop session that belongs to this process. A pipe on
// stdin leaves stderr on the terminal, but a CI job can have such a stderr too.
func headless() bool {
	switch {
	case term.IsTerminal(int(os.Stdin.Fd())):
		return false
	case envEnabled(os.Getenv("CI")):
		return true
	case term.IsTerminal(int(os.Stderr.Fd())):
		return false
	case runtime.GOOS == "darwin" || runtime.GOOS == "windows":
		return os.Getenv("SSH_CONNECTION") != ""
	default:
		return os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
	}
}

// withKeyring runs fn within the keyring time limit. After the first timeout
// it returns that error at once, so that a cleanup does not wait again.
func (s *Store) withKeyring(fn func() error) error {
	if s.fileStore {
		return fn()
	}
	if s.timeoutErr != nil {
		return s.timeoutErr
	}
	err := waitForKeyring(fn)
	if errors.Is(err, ErrTimeout) {
		s.timeoutErr = err
	}
	return err
}

// waitForKeyring runs fn, which can wait for an unlock prompt or for another jk
// process, and gives up at the keyring time limit. An fn that never returns is
// left behind with the lock; the process exits soon after the error.
func waitForKeyring(fn func() error) error {
	limit, err := keyringTimeout()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()

	unlock, err := lockKeychain(ctx)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		err := fn()
		unlock()
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("%w: unlock it or answer its prompt and retry, or allow more time with %s (for example 2m); to work without the OS keyring, set JK_TOKEN or log in with --allow-insecure-store", ErrTimeout, envTimeout)
	}
}
