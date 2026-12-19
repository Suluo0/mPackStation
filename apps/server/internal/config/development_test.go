package config_test

import (
	"path/filepath"
	"testing"

	"mpackstation/internal/config"
	"mpackstation/internal/platform"
)

func TestWorktreeDevelopmentPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "本机 worktree")
	t.Setenv("MPACK_DEV_ROOT", root)
	for rel, got := range map[string]string{
		"data":                    config.Default().DataDir,
		"projects":                config.DefaultProjectRoot(),
		"config/config.toml":      config.DefaultPath(),
		"config/appsettings.json": config.AppSettingsPath(),
		"config/secrets.json":     config.SecretsPath(),
		"config/secretbox.key":    platform.DefaultSecretKeyPath(),
	} {
		if got != filepath.Join(root, rel) {
			t.Errorf("%s resolved outside the worktree", rel)
		}
	}
}
