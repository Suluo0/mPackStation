//go:build !linux && !darwin && !windows

package resourcefs

import (
	"errors"
	"os"
)

func renameDirectoryNoReplace(parent *os.File, source, target string) error {
	return errors.ErrUnsupported
}
