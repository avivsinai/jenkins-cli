package artifact

import (
	"bytes"
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

const artifactCanVerifyReplacementAccess = true

func openArtifactForWrite(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY, 0)
}

func verifyArtifactAccess(original, staged *os.File) error {
	first, err := artifactWindowsAccess(original)
	if err != nil {
		return err
	}
	second, err := artifactWindowsAccess(staged)
	if err != nil {
		return err
	}
	// Compare the self-relative bytes including any projected SACL access
	// policy records; text conversion does not represent every record.
	raw := func(sd *windows.SECURITY_DESCRIPTOR) []byte {
		return unsafe.Slice((*byte)(unsafe.Pointer(sd)), int(sd.Length()))
	}
	if !bytes.Equal(raw(first), raw(second)) {
		return errors.New("replacement access controls do not match destination")
	}
	return nil
}

func artifactWindowsAccess(file *os.File) (*windows.SECURITY_DESCRIPTOR, error) {
	handle := windows.Handle(file.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return nil, err
	}
	if info.NumberOfLinks != 1 || info.FileAttributes&(windows.FILE_ATTRIBUTE_ENCRYPTED|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return nil, errors.New("cannot verify a linked, encrypted, or reparse-point file")
	}
	const access = windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION |
		windows.DACL_SECURITY_INFORMATION | windows.LABEL_SECURITY_INFORMATION |
		windows.ATTRIBUTE_SECURITY_INFORMATION | windows.SCOPE_SECURITY_INFORMATION
	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, access)
	if err != nil {
		return nil, err
	}
	if sd == nil || !sd.IsValid() {
		return nil, errors.New("cannot verify file access controls")
	}
	return sd, nil
}
