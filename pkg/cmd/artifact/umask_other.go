//go:build !unix

package artifact

import "os"

func currentUmask() os.FileMode { return 0 }
