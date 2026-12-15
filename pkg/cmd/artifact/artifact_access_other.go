//go:build !linux && !windows && (!darwin || !cgo)

package artifact

import (
	"errors"
	"os"
)

const artifactCanVerifyReplacementAccess = false

var errArtifactAccessUnsupported = errors.New("cannot verify file access controls on this build")

func openArtifactForWrite(string) (*os.File, error) {
	return nil, errArtifactAccessUnsupported
}

func verifyArtifactAccess(*os.File, *os.File) error {
	return errArtifactAccessUnsupported
}
