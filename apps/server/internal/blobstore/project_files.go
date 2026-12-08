package blobstore

import (
	"context"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// OpenProjectRoot wraps the shared implementation for the host's file boundary.
// Callers must supply an explicitly bound directory and own the returned root.
func OpenProjectRoot(directory string, options resourcefs.Options) (*resourcefs.Root, error) {
	return resourcefs.OpenRoot(directory, options)
}

// ReadProjectFile reads one bounded file from an explicitly bound project root.
// The shared module owns rooted access and version checks; the blobstore facade
// keeps service and HTTP callers away from raw filesystem capabilities.
func ReadProjectFile(ctx context.Context, directory, name string, maxBytes int64) ([]byte, error) {
	root, err := OpenProjectRoot(directory, resourcefs.Options{MaxFileBytes: maxBytes})
	if err != nil {
		return nil, err
	}
	defer root.Close()
	_, data, err := root.Read(ctx, name, "")
	return data, err
}
