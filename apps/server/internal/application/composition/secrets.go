package composition

// Credential sealing ownership (B-13).
//
// Provider credentials live in the local database, but never in the clear: the
// store seals them with one machine-local key held outside the database. This
// file is the single owner of that key. Repositories never mint one of their
// own, so the writer view, the read-only reader view, transactions and nested
// transactions all seal and open with the same box — which is exactly what a
// per-constructor key would silently break.

import (
	"log/slog"

	"mpackstation/internal/platform"
	"mpackstation/internal/store"
)

// SecretKeyPath resolves the location of the process sealing key. Composition
// decides it once; fixtures replace it with a temporary path so they never
// touch the user's key file.
var SecretKeyPath = platform.DefaultSecretKeyPath

// installSecretBox loads or creates the sealing key and installs it as the
// process default used by every repository. A load failure is retained rather
// than swallowed: credential writes then fail closed instead of silently
// degrading to plain text.
func installSecretBox() (*platform.SecretBox, error) {
	box, err := platform.NewSecretBox(SecretKeyPath())
	store.SetDefaultSecretBox(box, err)
	if err != nil {
		slog.Error("provider credential sealing unavailable; credentials fail closed",
			"key_path", SecretKeyPath(), "error", err)
	}
	return box, err
}
