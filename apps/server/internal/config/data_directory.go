package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// VerifyDataDirectory checks the database entry before startup can create logs,
// locks or a replacement SQLite file in an existing data directory.
func VerifyDataDirectory(directory string) error {
	database := filepath.Join(directory, "mpackstation.db")
	info, err := os.Stat(database)
	if err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("mpackstation.db is not a regular file")
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect mpackstation.db: %w", err)
	}
	entries, err := os.Open(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect data_dir: %w", err)
	}
	defer entries.Close()
	if _, err := entries.Readdirnames(1); errors.Is(err, io.EOF) {
		return nil
	} else if err != nil {
		return fmt.Errorf("inspect data_dir: %w", err)
	}
	return errors.New("mpackstation.db is missing from a nonempty data_dir")
}
