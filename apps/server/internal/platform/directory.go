package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// OpenDirectory asks the desktop file manager to display an existing absolute
// directory. Dispatch success does not prove that a window became visible.
// The path is never interpreted as a shell command or accepted as a URL.
func OpenDirectory(ctx context.Context, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("directory must be absolute")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("path is not a directory")
	}
	return openDirectory(ctx, filepath.Clean(dir))
}
