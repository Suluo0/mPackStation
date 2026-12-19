//go:build !windows

package mountedindex

import (
	"os"

	"golang.org/x/sys/unix"
)

func openIndexFile(name string, exclusive bool) (*os.File, error) {
	flags := os.O_RDWR | os.O_CREATE | unix.O_NOFOLLOW
	if exclusive {
		flags |= os.O_EXCL
	}
	return os.OpenFile(name, flags, 0600)
}

func lockContainer(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
