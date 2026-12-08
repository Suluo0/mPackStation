package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/store"
)

const projectJSONBudget = 16 * 1024 * 1024

var errProjectJSON = errors.New("project resource requires a JSON object")
var errProjectRecipe = errors.New("project recipe requires a resource type")

// projectResourceParser supplies MC semantics; the independent core contains
// neither resource paths nor registries. Physical inclusion is resolved later.
type projectResourceParser struct {
	version     string
	environment []byte
}

func newProjectResourceParser(pack store.PackRecord) *projectResourceParser {
	version, env, _ := catalogresolver.ProjectJSONEnvironment(pack.MCVersion, pack.Loader, pack.LoaderVersion)
	return &projectResourceParser{version: version, environment: env}
}
func (p *projectResourceParser) Version() string     { return p.version }
func (p *projectResourceParser) Environment() []byte { return append([]byte(nil), p.environment...) }
func (*projectResourceParser) MaxInputBytes() int64  { return projectJSONBudget }
func (*projectResourceParser) Supports(name string) bool {
	_, _, _, ok := projectResourceIdentity(name)
	return ok
}

func projectResourceIdentity(name string) (kind, registry, id string, ok bool) {
	if resourcefs.ValidatePath(name) != nil {
		return
	}
	canonical := name
	if strings.HasPrefix(canonical, "kubejs/") {
		canonical = strings.TrimPrefix(canonical, "kubejs/")
	}
	if strings.HasPrefix(canonical, "datapacks/") {
		parts := strings.SplitN(canonical, "/", 3)
		if len(parts) != 3 {
			return
		}
		canonical = parts[2]
	}
	// Case is significant in MC resource locations; do not invent a lower-case ID.
	classified, ext, supported := kindFromPathClassify(canonical)
	if !supported || ext != ".json" || classified == "metadata" || (classified == "item_model" && !isItemOrBlockModel(canonical)) {
		return
	}
	kind, registry = classified, classified
	parts := strings.Split(canonical, "/")
	if len(parts) < 4 {
		return "", "", "", false
	}
	id = deriveKey(canonical)
	switch kind {
	case "tag":
		registry, id, ok = catalogTagPath(canonical)
		return kind, registry, id, ok
	case "item_model":
		registry = "item"
		if strings.Contains(canonical, "/models/block/") || strings.Contains(canonical, "/blockstates/") {
			registry = "block"
		}
	case "worldgen":
		if len(parts) < 5 {
			return "", "", "", false
		}
		registry = "worldgen/" + parts[3]
	}
	return kind, registry, id, catalogIDPattern.MatchString(id)
}

func (p *projectResourceParser) Parse(ctx context.Context, f resourcefs.File, body []byte) ([]resourcefs.ParsedResource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	kind, registry, id, ok := projectResourceIdentity(f.Path)
	if !ok {
		return nil, resourcefs.ErrUnsupported
	}
	if len(body) > projectJSONBudget {
		return nil, resourcefs.ErrTooLarge
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil || object == nil {
		return nil, errProjectJSON
	}
	state, runtime := "parsed", "static"
	if kind == "recipe" {
		var recipeType string
		if err := json.Unmarshal(object["type"], &recipeType); err != nil || !catalogIDPattern.MatchString(recipeType) {
			return nil, errProjectRecipe
		}
		if strings.Contains(recipeType, "conditional") {
			state, runtime = "partial", "dynamic"
		}
	}
	if _, ok := object["conditions"]; ok {
		state, runtime = "partial", "dynamic"
	}
	if _, ok := object["forge:conditions"]; ok {
		state, runtime = "partial", "dynamic"
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []resourcefs.ParsedResource{{Resource: resourcefs.Resource{ID: id, Kind: kind, Registry: registry, File: f}, Definition: body, ParseState: state, RuntimeState: runtime}}, nil
}
