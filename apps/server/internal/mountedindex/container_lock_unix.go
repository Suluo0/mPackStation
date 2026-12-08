//go:build !windows

package mountedindex

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockContainer(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
