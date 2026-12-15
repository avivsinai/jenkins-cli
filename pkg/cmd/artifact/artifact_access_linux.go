package artifact

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func verifyArtifactFileSystem(file *os.File) error {
	var stat unix.Statfs_t
	if err := unix.Fstatfs(int(file.Fd()), &stat); err != nil {
		return err
	}
	// These filesystems represent POSIX ACLs as extended attributes. Do not
	// assume that an empty xattr list proves the absence of ACLs on network
	// and other filesystems with different access-control implementations.
	switch stat.Type {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.TMPFS_MAGIC, unix.OVERLAYFS_SUPER_MAGIC:
		return nil
	default:
		return errors.New("cannot verify access controls on this filesystem")
	}
}
