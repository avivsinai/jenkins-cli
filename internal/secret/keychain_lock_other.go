//go:build !darwin

package secret

import "context"

func lockKeychain(context.Context) (unlock func(), err error) {
	return func() {}, nil
}
