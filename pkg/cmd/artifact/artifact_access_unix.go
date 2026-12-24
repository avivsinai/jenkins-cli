//go:build linux || (darwin && cgo)

package artifact

import (
	"errors"
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const artifactCanVerifyReplacementAccess = true

// macOS records which app wrote a file in this attribute, also on files that
// jk itself downloaded. It is not an access control.
const macOSProvenanceAttr = "com.apple.provenance"

func openArtifactForWrite(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

func verifyArtifactAccess(original, staged *os.File) error {
	var owners [2][2]uint32
	for i, file := range []*os.File{original, staged} {
		info, err := file.Stat()
		if err != nil {
			return err
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Nlink != 1 {
			return errors.New("cannot verify a file with exactly one link")
		}
		owners[i] = [2]uint32{stat.Uid, stat.Gid}
		if err := verifyArtifactFileSystem(file); err != nil {
			return err
		}
		size, err := unix.Flistxattr(int(file.Fd()), nil)
		if err != nil {
			return err
		}
		if size == 0 {
			continue
		}
		names := make([]byte, size)
		size, err = unix.Flistxattr(int(file.Fd()), names)
		if err != nil {
			return err
		}
		for name := range strings.SplitSeq(strings.TrimSuffix(string(names[:size]), "\x00"), "\x00") {
			if name != macOSProvenanceAttr {
				return errors.New("file has extended attributes or ACLs")
			}
		}
	}
	if owners[0] != owners[1] {
		return errors.New("replacement ownership does not match destination")
	}
	return nil
}
