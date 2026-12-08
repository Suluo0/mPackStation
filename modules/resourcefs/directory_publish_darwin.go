package resourcefs

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameDirectoryNoReplace(parent *os.File, source, target string) error {
	fd := int(parent.Fd())
	return unix.RenameatxNp(fd, source, fd, target, unix.RENAME_EXCL)
}
