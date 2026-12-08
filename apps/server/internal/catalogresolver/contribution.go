package catalogresolver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// ArtifactIdentity identifies immutable parser output. It deliberately has no
// pack/source/run identifier: identical bytes parsed with the same parser
// contract can reuse this artifact across pack selections.
type ArtifactIdentity struct {
	ContentSHA256           string `json:"contentSha256"`
	ParserVersion           string `json:"parserVersion"`
	ParserEnvironmentSHA256 string `json:"parserEnvironmentSha256,omitempty"`
	ExtractorVersion        string `json:"extractorVersion"`
	Kind                    string `json:"kind"`
	Registry                string `json:"registry"`
	ResourceID              string `json:"resourceId"`
	Qualifier               string `json:"qualifier,omitempty"`
	SemanticKey             string `json:"semanticKey"`
}

// CacheKey is stable across packs and parse executions. Empty declared
// environment is distinct from a verified environment hash.
func (i ArtifactIdentity) CacheKey() (string, error) {
	if len(i.ContentSHA256) != 64 || i.ParserVersion == "" || i.ExtractorVersion == "" || i.Kind == "" || i.SemanticKey == "" {
		return "", errors.New("incomplete artifact identity")
	}
	if _, err := hex.DecodeString(i.ContentSHA256); err != nil || hex.EncodeToString(mustDecode(i.ContentSHA256)) != i.ContentSHA256 {
		return "", errors.New("invalid artifact content digest")
	}
	if i.ParserEnvironmentSHA256 != "" {
		if len(i.ParserEnvironmentSHA256) != 64 {
			return "", errors.New("invalid artifact environment digest")
		}
		if _, err := hex.DecodeString(i.ParserEnvironmentSHA256); err != nil || hex.EncodeToString(mustDecode(i.ParserEnvironmentSHA256)) != i.ParserEnvironmentSHA256 {
			return "", errors.New("invalid artifact environment digest")
		}
	}
	body, err := json.Marshal(i)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:]), nil
}

func mustDecode(value string) []byte {
	decoded, _ := hex.DecodeString(value)
	return decoded
}

// ConditionParseFact records whether an expression could be parsed. It does
// not claim the expression evaluates true for any pack/runtime context.
type ConditionParseFact struct {
	Expression  json.RawMessage `json:"expression"`
	ParseState  string          `json:"parseState"` // parsed, unsupported, invalid
	RuleVersion string          `json:"ruleVersion"`
}

// ArtifactContribution is immutable parser output only.
type ArtifactContribution struct {
	Identity  ArtifactIdentity
	Condition ConditionParseFact
	Payload   json.RawMessage
}

// BoundContribution binds a reusable artifact to immutable pack parse
// provenance plus generation-specific source facts. None of these fields are
// part of ArtifactIdentity.CacheKey.
type BoundContribution struct {
	Artifact       ArtifactIdentity
	PackID         string
	PackSourceID   string
	ParseRunID     string
	InputNo        int
	LogicalPath    string
	FileRevision   string
	Activation     Truth
	Condition      Truth
	Order          SourceOrder
	SourceRules    string
	ConditionRules string
}
