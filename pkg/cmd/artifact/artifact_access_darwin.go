//go:build cgo

package artifact

/*
#include <errno.h>
#include <fcntl.h>
#include <stddef.h>
#include <sys/stat.h>

static int artifact_acl_status(int fd) {
	filesec_t sec = filesec_init();
	if (sec == NULL) {
		return -(errno ? errno : EIO);
	}
	struct stat st;
	int present = 0;
	int rc = fstatx_np(fd, &st, sec);
	if (rc == 0) {
		rc = filesec_query_property(sec, FILESEC_ACL, &present);
	}
	int result = rc == 0 ? present : -(errno ? errno : EIO);
	filesec_free(sec);
	return result;
}
*/
import "C"

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func verifyArtifactFileSystem(file *os.File) error {
	var stat unix.Statfs_t
	if err := unix.Fstatfs(int(file.Fd()), &stat); err != nil {
		return err
	}
	if stat.Flags&unix.MNT_LOCAL == 0 {
		return errors.New("cannot verify access controls on this filesystem")
	}
	// Darwin ACLs are separate from extended attributes.
	status := int(C.artifact_acl_status(C.int(file.Fd())))
	switch {
	case status < 0:
		return syscall.Errno(-status)
	case status > 0:
		return errors.New("file has an ACL")
	default:
		return nil
	}
}
