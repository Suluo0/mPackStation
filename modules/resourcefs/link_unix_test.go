//go:build !windows

package resourcefs_test

import "os"

func makeDirectoryLink(target, link string) error { return os.Symlink(target, link) }
