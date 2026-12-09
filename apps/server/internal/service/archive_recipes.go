package service

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/catalogrecipe"
	"mpackstation/internal/mountedindex"
)

const (
	scopedRecipeMaxBody   = 16 << 20
	scopedRecipePageBytes = 64 << 20
	scopedRecipePageFiles = 4000
)

var archiveRecipePath = regexp.MustCompile(`^data/([a-z0-9_.-]+)/recipes?/([a-z0-9_./-]+)\.json$`)
var archiveRecipeMention = regexp.MustCompile(`"#?[a-z0-9_.-]+:[a-z0-9_./-]+"`)

// ArchiveRecipeHit describes a static recipe contributed by the selected JAR.
type ArchiveRecipeHit struct {
	ArchiveHit
	Type        string `json:"type"`
	ParseStatus string `json:"parseStatus"`
}

// ArchiveRecipes is one bounded page of static recipe locators from one source.
type ArchiveRecipes struct {
	Source     string             `json:"source"`
	Revision   string             `json:"revision"`
	Items      []ArchiveRecipeHit `json:"items"`
	NextCursor *string            `json:"next_cursor"`
}

// SearchArchiveRecipes reads only recipe JSON from the currently selected JAR.
// It leaves both the mounted search index and semantic catalog untouched.
func (a *API) SearchArchiveRecipes(ctx context.Context, packID, source, query, cursor, revision string, limit int) (ArchiveRecipes, error) {
	out := ArchiveRecipes{Source: source, Items: []ArchiveRecipeHit{}}
	if packID == "" || source == "" || limit < 1 || limit > 100 || len(query) > 512 ||
		(cursor != "" && (!validHash(revision, 64) || resourcefs.ValidatePath(cursor) != nil || !archiveRecipePath.MatchString(cursor))) ||
		(revision != "" && !validHash(revision, 64)) {
		return out, ErrInvalidArgument
	}
	if err := a.ready(); err != nil {
		return out, err
	}
	defer a.beginIndexForeground()()
	if a.archiveIndexes == nil {
		return out, ErrUnavailable
	}
	active := a.archiveIndexes.recipeScans.Add(1)
	defer a.archiveIndexes.recipeScans.Add(-1)
	if active > 2 {
		return out, &DomainError{Status: 503, Code: "archive_busy", Message: "文件正在使用，请稍后重试"}
	}
	selected, err := a.repo.GetPackModInPack(ctx, packID, source)
	if err != nil {
		return out, archiveError(err)
	}
	if !activeArchiveSelection(selected) {
		return out, archiveError(os.ErrNotExist)
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return out, archiveError(err)
	}
	w, release, err := a.archiveWorkspace(ctx, packID)
	if err != nil {
		return out, archiveError(err)
	}
	defer release()

	query = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(query)), "@")
	if query == strings.ToLower(source) || query == strings.ToLower(selected.ModID) ||
		query == strings.ToLower(selected.DisplayName) || query == strings.ToLower(selected.ProjectID) {
		query = ""
	}
	needle := []byte(query)
	qualified := strings.Contains(query, ":")
	rank := func(path string) int {
		id := archiveRecipeID(path)
		_, localName, _ := strings.Cut(id, ":")
		if query != "" && (path == query || id == query || (!qualified && localName == query)) {
			return 0
		}
		if query == "" || strings.Contains(path, query) || strings.Contains(id, query) {
			return 1
		}
		return 2
	}
	remainingBytes, remainingFiles := uint64(scopedRecipePageBytes), scopedRecipePageFiles
	lastScanned := cursor
	out.Revision, err = w.ScanOriginal(ctx, source, cursor, revision, archiveRecipePath.MatchString, rank,
		func(path string, size uint64, read func() ([]byte, error)) (bool, error) {
			pathRank := rank(path)
			// Let direct path and ID matches return before opening bodies for reference matches.
			if (len(out.Items) > 0 && rank(lastScanned) < pathRank) || remainingFiles == 0 || size > remainingBytes {
				out.NextCursor = &lastScanned
				return false, nil
			}
			matches := pathRank < 2
			if matches && len(out.Items) == limit {
				out.NextCursor = &lastScanned
				return false, nil
			}
			if size > scopedRecipeMaxBody {
				return false, catalogrecipe.ErrBudget
			}
			remainingBytes -= size
			remainingFiles--
			body, err := read()
			if err != nil {
				return false, err
			}
			parsed, err := catalogrecipe.Parse(body)
			if err != nil {
				return false, err
			}
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if !matches {
				matches = matchesArchiveRecipe(parsed, body, query, needle)
			}
			if matches {
				if len(out.Items) == limit {
					out.NextCursor = &lastScanned
					return false, nil
				}
				out.Items = append(out.Items, ArchiveRecipeHit{
					ArchiveHit: ArchiveHit{Source: source, ID: archiveRecipeID(path), Kind: "recipe", Path: path},
					Type:       parsed.Type, ParseStatus: parsed.Status,
				})
			}
			lastScanned = path
			return true, nil
		})
	if err != nil {
		return out, archiveError(err)
	}
	current, err := a.repo.GetPackModInPack(ctx, packID, source)
	if err != nil {
		return out, archiveError(err)
	}
	currentPack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return out, archiveError(err)
	}
	if current.FileName != selected.FileName || current.SHA1 != selected.SHA1 || current.ModID != selected.ModID ||
		current.CurrentSelectionID != selected.CurrentSelectionID || current.Status != selected.Status ||
		currentPack.InstanceDir != pack.InstanceDir || currentPack.MCVersion != pack.MCVersion {
		return out, archiveError(mountedindex.ErrArchiveChanged)
	}
	for i := range out.Items {
		out.Items[i].Revision = out.Revision
	}
	return out, nil
}

func archiveRecipeID(path string) string {
	ns, rest, ok := strings.Cut(strings.TrimPrefix(path, "data/"), "/")
	if !ok {
		return ""
	}
	_, name, _ := strings.Cut(rest, "/")
	return ns + ":" + strings.TrimSuffix(name, ".json")
}

func matchesArchiveRecipe(parsed catalogrecipe.Recipe, body []byte, query string, needle []byte) bool {
	if strings.Contains(parsed.Type, query) {
		return true
	}
	for _, ref := range parsed.References {
		if strings.Contains(ref.ID, query) || (ref.Kind == "item_tag" && strings.Contains("#"+ref.ID, query)) {
			return true
		}
	}
	if (parsed.Status == "unsupported" || parsed.Status == "partial") && bytes.Contains(body, needle) {
		for {
			loc := archiveRecipeMention.FindIndex(body)
			if loc == nil {
				break
			}
			token := body[loc[0]:loc[1]]
			if bytes.Contains(token[1:len(token)-1], needle) {
				return true
			}
			body = body[loc[1]:]
		}
	}
	return false
}
