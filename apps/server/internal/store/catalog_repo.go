package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// CatalogName is one locale-specific display name with traceable provenance.
type CatalogName struct {
	Locale string `json:"locale"`
	Name   string `json:"name"`
	Key    string `json:"key"`
	Source string `json:"source"`
}
type CatalogItem struct {
	ID, KeyID, Evidence, Source, ModelPath, IconStatus string
	IconReason                                         string
	Names                                              []CatalogName
	Tags                                               []string
}
type CatalogIcon struct {
	ItemID, Mime, Source string
	Data                 []byte
	Width, Height        int
	// SHA1 is the content address the caller obtained for Data and Location is where
	// those bytes live. The publisher only records them for icons whose bytes it was
	// told are already durable, so an empty pair means "this generation recorded no
	// address" rather than "this key has no icon".
	SHA1, Location string
}
type CatalogBlock struct {
	ID, Evidence, Source, BlockstatePath string
	Names                                []CatalogName
	Tags, ItemIDs                        []string
}
type CatalogDefinition struct {
	Source, Path        string
	Payload, Conditions json.RawMessage
	Replace             bool
}
type CatalogTagEntry struct {
	Definition, Position int
	TargetKind, TargetID string
	Required             bool
	Operation            string
}
type CatalogTag struct {
	Registry, ID, Status string
	MemberCertainty      string
	Diagnostics          []string
	Names                []CatalogName
	Definitions          []CatalogDefinition
	Entries              []CatalogTagEntry
	Members              []string
}
type CatalogRecipeRef struct {
	Role        string `json:"role"`
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Slot        int    `json:"slot"`
	Alternative int    `json:"alternative"`
	Count       int    `json:"count"`
}
type CatalogRecipe struct {
	ID, Type, Source, Path, Status string
	Payload                        json.RawMessage
	Diagnostics                    []string
	Refs                           []CatalogRecipeRef
}
type Catalog struct {
	Revision, BuiltAt int64
	Warnings          []string
	AvailableLocales  []string
	Items             []CatalogItem
	Icons             []CatalogIcon
	Blocks            []CatalogBlock
	Tags              []CatalogTag
	Recipes           []CatalogRecipe
	Unresolved        []CatalogUnresolvedResource
}
type CatalogUnresolvedResource struct {
	Kind, Registry, ResourceKey, Qualifier, Reason string
}
type CatalogSource struct {
	Pack           PackRecord
	Revision       int64
	ConfigRevision int64
	Mods           []PackModRecord
	Runs           []ModContentRunRecord
	Content        []ModContentRecord
}

type CatalogState struct {
	SourceRevision, BuiltRevision, BuiltAt int64
	Status, LastError                      string
	Warnings                               []string
}

// ReadCatalogState reports initialization progress without requiring a complete catalog.
func (r *Repository) ReadCatalogState(ctx context.Context, packID string) (CatalogState, error) {
	var state CatalogState
	var warnings string
	err := r.db.QueryRowContext(ctx, `SELECT source_revision,built_revision,build_status,built_at,last_error,warnings FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&state.SourceRevision, &state.BuiltRevision, &state.Status, &state.BuiltAt, &state.LastError, &warnings)
	if errors.Is(err, sql.ErrNoRows) {
		return state, ErrNotFound
	}
	if err != nil {
		return state, err
	}
	if err = json.Unmarshal([]byte(warnings), &state.Warnings); err != nil {
		return state, err
	}
	return state, nil
}

// SetCatalogBuildState records lifecycle without touching the last complete catalog.
func (r *Repository) SetCatalogBuildState(ctx context.Context, packID, status, message string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE pack_catalog_state SET build_status=?,last_error=? WHERE pack_id=?`, status, message, packID)
	return err
}

// CatalogSourceSnapshot reads all inputs at one revision before archive parsing begins.
func (r *Repository) CatalogSourceSnapshot(ctx context.Context, packID string) (s CatalogSource, err error) {
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		var e error
		s.Pack, e = tx.GetPack(ctx, packID)
		if e != nil {
			return e
		}
		if e = tx.db.QueryRowContext(ctx, `SELECT source_revision FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&s.Revision); e != nil {
			return e
		}
		s.ConfigRevision, e = tx.GetPackConfigRevision(ctx, packID)
		if e != nil {
			return e
		}
		s.Mods, e = tx.ListPackMembers(ctx, packID)
		if e != nil {
			return e
		}
		for _, m := range s.Mods {
			run, runErr := tx.GetModContentRunBySHA(ctx, m.ID, m.SHA1)
			if runErr != nil && !errors.Is(runErr, ErrNotFound) {
				return runErr
			}
			s.Runs = append(s.Runs, run)
		}
		// A catalog needs all supported input rows, not paginated API counts.
		// Read them once at this revision instead of recounting and sorting each
		// mod's content on every page while retaining the sole DB connection.
		rows, e := tx.db.QueryContext(ctx, `SELECT c.id,c.pack_id,c.mod_id,c.modid,c.version,c.kind,c.path,c.key,c.payload,c.is_dynamic,c.parse_error,c.parsed_at FROM mod_content c WHERE c.pack_id=? AND c.kind IN('item_model','texture','lang','tag','recipe') AND EXISTS(SELECT 1 FROM pack_mods m WHERE m.pack_id=c.pack_id AND m.id=c.mod_id AND m.status<>'removed')`, packID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var row ModContentRecord
			if e := rows.Scan(&row.ID, &row.PackID, &row.ModID, &row.Modid, &row.Version, &row.Kind, &row.Path, &row.Key, &row.Payload, &row.IsDynamic, &row.ParseError, &row.ParsedAt); e != nil {
				return e
			}
			s.Content = append(s.Content, row)
		}
		if e := rows.Err(); e != nil {
			return e
		}

		return nil
	})
	return
}

// ReplaceCatalog prepares compatibility rows in private temporary tables using
// bounded transactions, then atomically replaces the published pack catalog.
func (r *Repository) ReplaceCatalog(ctx context.Context, packID string, c Catalog, requestID string) error {
	configRevision, err := r.GetPackConfigRevision(ctx, packID)
	if err != nil {
		return err
	}
	return r.ReplaceCatalogWithAuthority(ctx, packID, configRevision, c, requestID, DirectCatalogPublication(packID, configRevision))
}

// ReplaceCatalogWithAuthority performs the compatibility projection swap only
// while the explicit direct or current task authority remains valid.
func (r *Repository) ReplaceCatalogWithAuthority(ctx context.Context, packID string, configRevision int64, c Catalog, requestID string, authority CatalogPublicationAuthority) error {
	db := r.writerDatabase()
	if db == nil || db.Stats().MaxOpenConnections != 1 {
		return fmt.Errorf("catalog staging requires the single-connection repository: %w", ErrInvalidArgument)
	}
	if err := authority.validate(packID, configRevision); err != nil {
		return err
	}
	if err := r.checkCompatibilityRevision(ctx, packID, c.Revision); err != nil {
		return err
	}
	stage := newCompatibilityCatalogStage(r, ctx)
	defer stage.cleanup()
	if err := stage.create(); err != nil {
		return err
	}
	if err := stage.populate(packID, c); err != nil {
		return err
	}
	return stage.publish(packID, configRevision, c, requestID, authority)
}

func (stage *compatibilityCatalogStage) populate(packID string, c Catalog) error {
	for _, it := range c.Items {
		if err := stage.exec(`INSERT INTO pack_catalog_items(pack_id,item_id,evidence,source,model_path,icon_status,icon_reason) VALUES(?,?,?,?,?,?,?)`, packID, it.ID, it.Evidence, it.Source, it.ModelPath, it.IconStatus, it.IconReason); err != nil {
			return err
		}
		for _, n := range it.Names {
			if err := stage.exec(`INSERT INTO pack_catalog_item_names VALUES(?,?,?,?,?,?)`, packID, it.ID, n.Locale, n.Name, n.Key, n.Source); err != nil {
				return err
			}
		}
	}
	for _, icon := range c.Icons {
		if err := stage.exec(`INSERT INTO pack_catalog_item_icons VALUES(?,?,?,?,?,?,?)`, packID, icon.ItemID, icon.Mime, icon.Data, icon.Width, icon.Height, icon.Source); err != nil {
			return err
		}
	}
	for _, block := range c.Blocks {
		if err := stage.exec(`INSERT INTO pack_catalog_blocks VALUES(?,?,?,?,?)`, packID, block.ID, block.Evidence, block.Source, block.BlockstatePath); err != nil {
			return err
		}
		for _, n := range block.Names {
			if err := stage.exec(`INSERT INTO pack_catalog_block_names VALUES(?,?,?,?,?,?)`, packID, block.ID, n.Locale, n.Name, n.Key, n.Source); err != nil {
				return err
			}
		}
		for _, itemID := range block.ItemIDs {
			if err := stage.exec(`INSERT INTO pack_catalog_item_blocks VALUES(?,?,?)`, packID, itemID, block.ID); err != nil {
				return err
			}
		}
	}
	for _, tag := range c.Tags {
		diagnostics, _ := json.Marshal(tag.Diagnostics)
		if err := stage.exec(`INSERT INTO pack_catalog_tags VALUES(?,?,?,?,?)`, packID, tag.Registry, tag.ID, tag.Status, string(diagnostics)); err != nil {
			return err
		}
		for _, n := range tag.Names {
			if err := stage.exec(`INSERT INTO pack_catalog_tag_names VALUES(?,?,?,?,?,?,?)`, packID, tag.Registry, tag.ID, n.Locale, n.Name, n.Key, n.Source); err != nil {
				return err
			}
		}
		for i, d := range tag.Definitions {
			conditions := d.Conditions
			if len(conditions) == 0 {
				conditions = json.RawMessage(`[]`)
			}
			if err := stage.exec(`INSERT INTO pack_catalog_tag_definitions VALUES(?,?,?,?,?,?,?,?,?)`, packID, tag.Registry, tag.ID, i, d.Source, d.Path, string(d.Payload), boolInt(d.Replace), string(conditions)); err != nil {
				return err
			}
		}
		for _, entry := range tag.Entries {
			if err := stage.exec(`INSERT INTO pack_catalog_tag_entries VALUES(?,?,?,?,?,?,?,?,?)`, packID, tag.Registry, tag.ID, entry.Definition, entry.Position, entry.TargetKind, entry.TargetID, catalogBool(entry.Required), entry.Operation); err != nil {
				return err
			}
		}
		for _, member := range tag.Members {
			if err := stage.exec(`INSERT INTO pack_catalog_tag_members VALUES(?,?,?,?)`, packID, tag.Registry, tag.ID, member); err != nil {
				return err
			}
		}
	}
	for _, recipe := range c.Recipes {
		diagnostics, _ := json.Marshal(recipe.Diagnostics)
		if err := stage.exec(`INSERT INTO pack_catalog_recipes VALUES(?,?,?,?,?,?,?,?)`, packID, recipe.ID, recipe.Type, recipe.Source, recipe.Path, string(recipe.Payload), recipe.Status, string(diagnostics)); err != nil {
			return err
		}
		for _, ref := range recipe.Refs {
			if err := stage.exec(`INSERT INTO pack_catalog_recipe_refs VALUES(?,?,?,?,?,?,?,?)`, packID, recipe.ID, ref.Role, ref.Slot, ref.Alternative, ref.Kind, ref.ID, ref.Count); err != nil {
				return err
			}
		}
	}

	if err := stage.writer.flush(); err != nil {
		return err
	}
	return nil
}

func (stage *compatibilityCatalogStage) publish(packID string, configRevision int64, c Catalog, requestID string, authority CatalogPublicationAuthority) error {
	return stage.repo.WithTx(stage.ctx, func(tx *Repository) error {
		if err := tx.checkCatalogPublicationAuthority(stage.ctx, packID, configRevision, authority); err != nil {
			return err
		}
		if err := tx.checkCompatibilityRevision(stage.ctx, packID, c.Revision); err != nil {
			return err
		}
		// Remove children in bulk before their parents. Retain all FK/unique/check
		// constraints and roll back the entire swap if any staged row is invalid.
		for i := len(compatibilityCatalogTables) - 1; i >= 0; i-- {
			table := compatibilityCatalogTables[i]
			if _, err := tx.db.ExecContext(stage.ctx, "DELETE FROM main."+table+" WHERE pack_id=?", packID); err != nil {
				return err
			}
		}
		for _, table := range compatibilityCatalogTables {
			if _, err := tx.db.ExecContext(stage.ctx, "INSERT INTO main."+table+" SELECT * FROM temp."+stage.prefix+table); err != nil {
				return err
			}
		}
		warnings, _ := json.Marshal(c.Warnings)
		if _, err := tx.db.ExecContext(stage.ctx, `UPDATE pack_catalog_state SET built_revision=?,build_status='succeeded',built_at=?,last_error='',warnings=? WHERE pack_id=?`, c.Revision, c.BuiltAt, string(warnings), packID); err != nil {
			return err
		}
		return addP6Evidence(stage.ctx, tx, packID, requestID, c.BuiltAt, "content", "catalog.rebuild", "pack", packID, "catalog.rebuilt", map[string]any{"revision": c.Revision, "items": len(c.Items), "blocks": len(c.Blocks), "tags": len(c.Tags), "recipes": len(c.Recipes)})
	})
}

func (r *Repository) checkCompatibilityRevision(ctx context.Context, packID string, expected int64) error {
	var actual int64
	if err := r.db.QueryRowContext(ctx, `SELECT source_revision FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&actual); err != nil {
		return err
	}
	if actual != expected {
		return ErrConflict
	}
	return nil
}

// ReadCatalogIcon returns one generated icon only when the containing catalog is current.
func (r *Repository) ReadCatalogIcon(ctx context.Context, packID, itemID string) (CatalogIcon, error) {
	var icon CatalogIcon
	current, err := r.currentCatalogGeneration(ctx, packID)
	if err != nil {
		return icon, err
	}
	if !current {
		return icon, r.catalogGenerationProblem(ctx, packID)
	}
	var source, built int64
	err = r.db.QueryRowContext(ctx, `SELECT s.source_revision,s.built_revision,i.item_id,i.mime,i.data,i.width,i.height,i.source FROM pack_catalog_state s JOIN pack_catalog_item_icons i ON i.pack_id=s.pack_id WHERE s.pack_id=? AND i.item_id=?`, packID, itemID).Scan(&source, &built, &icon.ItemID, &icon.Mime, &icon.Data, &icon.Width, &icon.Height, &icon.Source)
	if errors.Is(err, sql.ErrNoRows) {
		return icon, ErrNotFound
	}
	if err != nil {
		return icon, err
	}
	if source != built {
		return icon, ErrConflict
	}
	return icon, nil
}

func catalogBool(v bool) int {
	if v {
		return 1
	}
	return 0
}

// ReadCatalog returns only a fully built current revision and reconstructs both tag directions.
func (r *Repository) ReadCatalog(ctx context.Context, packID string) (c Catalog, err error) {
	return r.readCatalog(ctx, packID, "")
}

// ReadWorkbenchCatalog reads the item workspace without unused block rows or every translation.
// Recipe payloads and refs remain complete; current-generation checks use the same read transaction.
func (r *Repository) ReadWorkbenchCatalog(ctx context.Context, packID, locale string) (Catalog, error) {
	return r.readCatalog(ctx, packID, locale)
}

func (r *Repository) readCatalog(ctx context.Context, packID, workbenchLocale string) (c Catalog, err error) {
	c.Items, c.Blocks, c.Tags, c.Recipes, c.Warnings = []CatalogItem{}, []CatalogBlock{}, []CatalogTag{}, []CatalogRecipe{}, []string{}
	err = r.WithReadTx(ctx, func(tx *Repository) error {
		current, e := tx.currentCatalogGeneration(ctx, packID)
		if e != nil {
			return e
		}
		if !current {
			return tx.catalogGenerationProblem(ctx, packID)
		}
		var source int64
		var warnings string
		e = tx.db.QueryRowContext(ctx, `SELECT source_revision,built_revision,built_at,warnings FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&source, &c.Revision, &c.BuiltAt, &warnings)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrNotFound
		}
		if e != nil {
			return e
		}
		if source != c.Revision {
			return ErrConflict
		}
		if e = json.Unmarshal([]byte(warnings), &c.Warnings); e != nil {
			return e
		}
		read := func(q string, visit func(*sql.Rows) error, extraArgs ...any) error {
			args := append([]any{packID}, extraArgs...)
			rows, x := tx.db.QueryContext(ctx, q, args...)
			if x != nil {
				return x
			}
			defer rows.Close()
			for rows.Next() {
				if x = visit(rows); x != nil {
					return x
				}
			}
			return rows.Err()
		}
		blockWhere, tagWhere, namesWhere, definitionWhere := "", "", "", ""
		namesOrder := "item_id,locale"
		var namesArgs []any
		if workbenchLocale != "" {
			blockWhere, definitionWhere = " AND 0", " AND 0"
			tagWhere = " AND registry='item'"
			namesWhere, namesArgs = " AND locale IN (?, 'en_us')", []any{workbenchLocale}
			// The locale-first order lets SQLite use the existing language index.
			// Each item's own name list still has the same locale order.
			namesOrder = "locale,item_id"
			// Jump to each next indexed locale instead of scanning every translated
			// name merely to enumerate languages. The table names are static.
			locales := map[string]bool{}
			visitLocale := func(rows *sql.Rows) error {
				var locale string
				if x := rows.Scan(&locale); x != nil {
					return x
				}
				locales[locale] = true
				return nil
			}
			for _, table := range []string{"pack_catalog_item_names", "pack_catalog_block_names"} {
				q := `WITH RECURSIVE locales(locale) AS (
					SELECT MIN(locale) FROM ` + table + ` WHERE pack_id=?
					UNION ALL SELECT (SELECT MIN(n.locale) FROM ` + table + ` n
						WHERE n.pack_id=? AND n.locale>locales.locale)
					FROM locales WHERE locales.locale IS NOT NULL)
					SELECT locale FROM locales WHERE locale IS NOT NULL`
				if e = read(q, visitLocale, packID); e != nil {
					return e
				}
			}
			if e = read(`SELECT DISTINCT locale FROM pack_catalog_tag_names WHERE pack_id=?`, visitLocale); e != nil {
				return e
			}
			for locale := range locales {
				c.AvailableLocales = append(c.AvailableLocales, locale)
			}
			sort.Strings(c.AvailableLocales)
		}
		items, blocks, tags, recipes := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
		if e = read(`SELECT item_id,evidence,source,model_path,icon_status,icon_reason FROM pack_catalog_items WHERE pack_id=? ORDER BY item_id`, func(rows *sql.Rows) error {
			var v CatalogItem
			v.Names = []CatalogName{}
			v.Tags = []string{}
			if x := rows.Scan(&v.ID, &v.Evidence, &v.Source, &v.ModelPath, &v.IconStatus, &v.IconReason); x != nil {
				return x
			}
			items[v.ID] = len(c.Items)
			c.Items = append(c.Items, v)
			return nil
		}); e != nil {
			return e
		}
		if e = read(`SELECT block_id,evidence,source,blockstate_path FROM pack_catalog_blocks WHERE pack_id=?`+blockWhere+` ORDER BY block_id`, func(rows *sql.Rows) error {
			var v CatalogBlock
			v.Names = []CatalogName{}
			v.Tags = []string{}
			v.ItemIDs = []string{}
			if x := rows.Scan(&v.ID, &v.Evidence, &v.Source, &v.BlockstatePath); x != nil {
				return x
			}
			blocks[v.ID] = len(c.Blocks)
			c.Blocks = append(c.Blocks, v)
			return nil
		}); e != nil {
			return e
		}
		if e = read(`SELECT registry,tag_id,status,diagnostics FROM pack_catalog_tags WHERE pack_id=?`+tagWhere+` ORDER BY registry,tag_id`, func(rows *sql.Rows) error {
			var v CatalogTag
			var d string
			v.Names = []CatalogName{}
			v.Definitions = []CatalogDefinition{}
			v.Entries = []CatalogTagEntry{}
			v.Members = []string{}
			if x := rows.Scan(&v.Registry, &v.ID, &v.Status, &d); x != nil {
				return x
			}
			if x := json.Unmarshal([]byte(d), &v.Diagnostics); x != nil {
				return x
			}
			tags[v.Registry+"\x00"+v.ID] = len(c.Tags)
			c.Tags = append(c.Tags, v)
			return nil
		}); e != nil {
			return e
		}
		if e = read(`SELECT recipe_id,type,source,path,payload,parse_status,diagnostics FROM pack_catalog_recipes WHERE pack_id=? ORDER BY recipe_id`, func(rows *sql.Rows) error {
			var v CatalogRecipe
			var p, d string
			v.Refs = []CatalogRecipeRef{}
			if x := rows.Scan(&v.ID, &v.Type, &v.Source, &v.Path, &p, &v.Status, &d); x != nil {
				return x
			}
			v.Payload = json.RawMessage(p)
			if x := json.Unmarshal([]byte(d), &v.Diagnostics); x != nil {
				return x
			}
			recipes[v.ID] = len(c.Recipes)
			c.Recipes = append(c.Recipes, v)
			return nil
		}); e != nil {
			return e
		}
		if e = read(`SELECT item_id,locale,name,translation_key,source FROM pack_catalog_item_names WHERE pack_id=?`+namesWhere+` ORDER BY `+namesOrder, func(rows *sql.Rows) error {
			var id string
			var n CatalogName
			if x := rows.Scan(&id, &n.Locale, &n.Name, &n.Key, &n.Source); x != nil {
				return x
			}
			c.Items[items[id]].Names = append(c.Items[items[id]].Names, n)
			return nil
		}, namesArgs...); e != nil {
			return e
		}
		if e = read(`SELECT block_id,locale,name,translation_key,source FROM pack_catalog_block_names WHERE pack_id=?`+blockWhere+` ORDER BY block_id,locale`, func(rows *sql.Rows) error {
			var id string
			var n CatalogName
			if x := rows.Scan(&id, &n.Locale, &n.Name, &n.Key, &n.Source); x != nil {
				return x
			}
			c.Blocks[blocks[id]].Names = append(c.Blocks[blocks[id]].Names, n)
			return nil
		}); e != nil {
			return e
		}
		if e = read(`SELECT item_id,block_id FROM pack_catalog_item_blocks WHERE pack_id=?`+blockWhere+` ORDER BY item_id,block_id`, func(rows *sql.Rows) error {
			var itemID, blockID string
			if x := rows.Scan(&itemID, &blockID); x != nil {
				return x
			}
			c.Blocks[blocks[blockID]].ItemIDs = append(c.Blocks[blocks[blockID]].ItemIDs, itemID)
			return nil
		}); e != nil {
			return e
		}
		if e = read(`SELECT registry,tag_id,locale,name,translation_key,source FROM pack_catalog_tag_names WHERE pack_id=?`+tagWhere+namesWhere+` ORDER BY registry,tag_id,locale`, func(rows *sql.Rows) error {
			var reg, id string
			var n CatalogName
			if x := rows.Scan(&reg, &id, &n.Locale, &n.Name, &n.Key, &n.Source); x != nil {
				return x
			}
			key := reg + "\x00" + id
			c.Tags[tags[key]].Names = append(c.Tags[tags[key]].Names, n)
			return nil
		}, namesArgs...); e != nil {
			return e
		}
		if e = read(`SELECT registry,tag_id,source,path,payload FROM pack_catalog_tag_definitions WHERE pack_id=?`+definitionWhere+` ORDER BY registry,tag_id,ordinal`, func(rows *sql.Rows) error {
			var reg, id, p string
			var d CatalogDefinition
			if x := rows.Scan(&reg, &id, &d.Source, &d.Path, &p); x != nil {
				return x
			}
			d.Payload = json.RawMessage(p)
			key := reg + "\x00" + id
			c.Tags[tags[key]].Definitions = append(c.Tags[tags[key]].Definitions, d)
			return nil
		}); e != nil {
			return e
		}
		if e = read(`SELECT registry,tag_id,member_id FROM pack_catalog_tag_members WHERE pack_id=?`+tagWhere+` ORDER BY registry,tag_id,member_id`, func(rows *sql.Rows) error {
			var reg, id, member string
			if x := rows.Scan(&reg, &id, &member); x != nil {
				return x
			}
			key := reg + "\x00" + id
			c.Tags[tags[key]].Members = append(c.Tags[tags[key]].Members, member)
			if reg == "item" {
				if i, ok := items[member]; ok {
					c.Items[i].Tags = append(c.Items[i].Tags, id)
				}
			} else if i, ok := blocks[member]; ok {
				c.Blocks[i].Tags = append(c.Blocks[i].Tags, id)
			}
			return nil
		}); e != nil {
			return e
		}
		return read(`SELECT recipe_id,role,slot,alternative,ref_kind,ref_id,count FROM pack_catalog_recipe_refs WHERE pack_id=? ORDER BY recipe_id,role,slot,alternative`, func(rows *sql.Rows) error {
			var id string
			var ref CatalogRecipeRef
			if x := rows.Scan(&id, &ref.Role, &ref.Slot, &ref.Alternative, &ref.Kind, &ref.ID, &ref.Count); x != nil {
				return x
			}
			c.Recipes[recipes[id]].Refs = append(c.Recipes[recipes[id]].Refs, ref)
			return nil
		})
	})
	return
}

// catalogGenerationProblem 区分目录不可读的三种原因：包不存在 / 从未构建 / 构建过但已过期。
//
// 调用方是在 currentCatalogGeneration 返回 false 之后进来的，所以这里只负责回答
// 「为什么不是当前代次」，把三种情况压成一个 ErrConflict 会让界面无法给出正确指引。
func (r *Repository) catalogGenerationProblem(ctx context.Context, packID string) error {
	var exists int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM packs WHERE id=?`, packID).Scan(&exists); err != nil {
		return fmt.Errorf("check pack for catalog: %w", err)
	}
	if exists == 0 {
		return ErrNotFound
	}
	var built int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM catalog_generations WHERE pack_id=? AND status IN('ready','superseded')`, packID).Scan(&built); err != nil {
		return fmt.Errorf("check catalog build state: %w", err)
	}
	if built == 0 {
		return ErrCatalogNotBuilt
	}
	return ErrConflict
}

func (r *Repository) currentCatalogGeneration(ctx context.Context, packID string) (bool, error) {
	var current int
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM packs p JOIN catalog_generations g ON g.pack_id=p.id AND g.id=p.current_generation_id WHERE p.id=? AND g.status='ready' AND g.config_revision=p.config_revision)`, packID).Scan(&current)
	return current != 0, err
}

// CatalogIsCurrent 回答「现在 ReadCatalog 会不会成功」。
//
// 它必须和 ReadCatalog 用同一个判断的两半：代次仍是当前代次（config_revision
// 没被作废），且 source_revision == built_revision。以前 /catalog/status 只看
// 后一半，于是出现过「状态灯报 stale=false、读目录却 409 catalog_stale」——
// 界面据此显示「目录是最新的」，但索引页是空的。状态和读路径不许分叉。
func (r *Repository) CatalogIsCurrent(ctx context.Context, packID string) (bool, error) {
	current, err := r.currentCatalogGeneration(ctx, packID)
	if err != nil || !current {
		return false, err
	}
	var source, built int64
	err = r.db.QueryRowContext(ctx, `SELECT source_revision,built_revision FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&source, &built)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return source == built, nil
}
