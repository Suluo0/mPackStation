package catalogresolver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const (
	ModContentParserVersion      = "mod-content-v3"
	PriorModContentParserVersion = "mod-content-v2"
	ProjectJSONParserPrefix      = "project-json-v2:"
)

// ModContentEnvironment identifies the MC configuration used while extracting
// mod content. The serialized bytes are stable parser input evidence.
func ModContentEnvironment(mcVersion, loader, loaderVersion string) ([]byte, string) {
	return modContentEnvironment(ModContentParserVersion, mcVersion, loader, loaderVersion)
}

// PriorModContentEnvironment describes the last parser environment before
// auxiliary model dependency extraction became complete.
func PriorModContentEnvironment(mcVersion, loader, loaderVersion string) ([]byte, string) {
	return modContentEnvironment(PriorModContentParserVersion, mcVersion, loader, loaderVersion)
}

func modContentEnvironment(parser, mcVersion, loader, loaderVersion string) ([]byte, string) {
	body, _ := json.Marshal(struct {
		Parser        string `json:"parser"`
		MCVersion     string `json:"mcVersion"`
		Loader        string `json:"loader"`
		LoaderVersion string `json:"loaderVersion"`
	}{parser, mcVersion, loader, loaderVersion})
	return body, sha256Hex(body)
}

// ProjectJSONEnvironment identifies the MC configuration used by the
// project-file parser. Its version includes the environment digest for cache
// keys, while the environment bytes remain independently persisted evidence.
func ProjectJSONEnvironment(mcVersion, loader, loaderVersion string) (string, []byte, string) {
	body, _ := json.Marshal([]string{mcVersion, loader, loaderVersion})
	digest := sha256Hex(body)
	return ProjectJSONParserPrefix + digest, body, digest
}

func sha256Hex(body []byte) string {
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}
