package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"mpackstation/internal/catalogresolver"
	"mpackstation/internal/catalogtext"
	"mpackstation/internal/workgate"
)

// PublishCatalogGeneration builds an unpublished immutable generation in bounded
// transactions, then validates its inputs and advances the pointer atomically.
func (r *Repository) PublishCatalogGeneration(ctx context.Context, packID string, configRevision int64, catalog Catalog, resolverVersion, requestID string) (resultErr error) {
	return r.PublishCatalogGenerationWithAuthority(ctx, packID, configRevision, catalog, resolverVersion, requestID, DirectCatalogPublication(packID, configRevision))
}

// PublishCatalogGenerationWithAuthority publishes a generation only for the
// explicit direct-rebuild or live task execution capability supplied by the
// caller. Task authority is rechecked in the final pointer-switch transaction.
func (r *Repository) PublishCatalogGenerationWithAuthority(ctx context.Context, packID string, configRevision int64, catalog Catalog, resolverVersion, requestID string, authority CatalogPublicationAuthority) (resultErr error) {
	return r.publishCatalogGeneration(ctx, packID, configRevision, catalog, resolverVersion, requestID, authority, nil)
}

// PublishCatalogGenerationWithInputSet publishes using parser/source-host
// expectations bound to a complete store-provided source manifest.
func (r *Repository) PublishCatalogGenerationWithInputSet(ctx context.Context, catalog Catalog, resolverVersion, requestID string, inputSet CatalogInputSet, authority CatalogPublicationAuthority) error {
	return r.publishCatalogGeneration(ctx, inputSet.PackID, inputSet.ConfigRevision, catalog, resolverVersion, requestID, authority, &inputSet)
}

func (r *Repository) publishCatalogGeneration(ctx context.Context, packID string, configRevision int64, catalog Catalog, resolverVersion, requestID string, authority CatalogPublicationAuthority, inputSet *CatalogInputSet) (resultErr error) {
	// A caller-owned transaction would keep the connection locked across all batches.
	if _, nested := r.db.(*sql.Tx); nested {
		return fmt.Errorf("catalog generation requires a repository outside a transaction: %w", ErrInvalidArgument)
	}
	if err := authority.validate(packID, configRevision); err != nil {
		return err
	}
	writer := catalogBatchWriter{repo: r, ctx: ctx}
	stage, finishTrace := catalogPublicationTrace(ctx, &writer)
	defer finishTrace()
	advance := func(next string) error {
		if err := writer.flush(); err != nil {
			return err
		}
		stage(next)
		return nil
	}
	publicationSHA, err := catalogPublicationSignature(ctx, catalog)
	if err != nil {
		return err
	}
	generationID := NewScopedID("generation", packID, fmt.Sprintf("%d\x00%d\x00%d\x00%s", configRevision, catalog.Revision, catalog.BuiltAt, requestID))
	reused := false
	var sources []catalogSourceRun
	var inputSHA, completeness string
	var winners map[string]string
	var winnerDecisions map[string]catalogresolver.Decision
	var existingKeys map[string]string
	stage("inputs_and_winners")
	if err := workgate.Checkpoint(ctx); err != nil {
		return err
	}
	if err := r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.checkCatalogPublicationAuthority(ctx, packID, configRevision, authority); err != nil {
			return err
		}
		if err := tx.checkCatalogGenerationRevision(ctx, packID, configRevision, catalog.Revision); err != nil {
			return err
		}
		var err error
		if inputSet == nil {
			sources, inputSHA, completeness, err = tx.catalogGenerationInputs(ctx, packID)
		} else {
			sources, inputSHA, completeness, err = tx.catalogGenerationInputs(ctx, packID, *inputSet)
		}
		if err != nil {
			return err
		}
		// Retrying identical publication must not copy every projection again.
		// Old generations without an output fingerprint remain rebuildable;
		// matching inputs alone cannot prove unchanged icons or builder output.
		var matches int
		if err = tx.db.QueryRowContext(ctx, `SELECT count(*) FROM packs p JOIN catalog_generations g ON g.pack_id=p.id AND g.id=p.current_generation_id WHERE p.id=? AND g.status='ready' AND g.config_revision=? AND g.input_sha256=? AND g.resolver_version=? AND g.query_version=? AND g.recipe_presentation_version='recipe-display-v1' AND json_extract(g.diagnostics,'$.publication_sha256')=?`, packID, configRevision, inputSHA, resolverVersion, catalogQueryVersion, publicationSHA).Scan(&matches); err != nil {
			return err
		}
		if matches == 1 {
			reused = true
			return nil
		}
		diagnostics, _ := json.Marshal(map[string]any{"warnings": catalog.Warnings, "publication_sha256": publicationSHA})
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO catalog_generations(pack_id,id,config_revision,input_sha256,resolver_version,status,completeness,started_at,finished_at,diagnostics,recipe_presentation_version) VALUES(?,?,?,?,?,'building',?,?,NULL,?,'recipe-display-v1')`, packID, generationID, configRevision, inputSHA, resolverVersion, completeness, catalog.BuiltAt, string(diagnostics)); err != nil {
			return err
		}
		writer.terms.base, err = tx.pinTermBase(ctx, packID, generationID)
		if err != nil {
			return err
		}
		if err := tx.bindGenerationSources(ctx, packID, generationID, sources); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return err
	}
	if reused {
		return r.WithTx(ctx, func(tx *Repository) error {
			if err := tx.checkCatalogPublicationAuthority(ctx, packID, configRevision, authority); err != nil {
				return err
			}
			if err := tx.checkCatalogGenerationRevision(ctx, packID, configRevision, catalog.Revision); err != nil {
				return err
			}
			if err := tx.finishCatalogPublicationState(ctx, packID, requestID, catalog); err != nil {
				return err
			}
			return nil
		})
	}
	stage("project_recipes")
	defer func() {
		if resultErr == nil {
			return
		}
		// Cancellation must not publish partial rows. Retain diagnostics for the
		// incomplete generation; cleanup is separate from this latency-sensitive path.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		diagnostics, _ := json.Marshal(map[string]any{"warnings": catalog.Warnings, "error": resultErr.Error()})
		_, _ = r.db.ExecContext(cleanupCtx, `UPDATE catalog_generations SET status='failed',finished_at=?,diagnostics=? WHERE pack_id=? AND id=? AND status='building'`, time.Now().UnixMilli(), string(diagnostics), packID, generationID)
	}()
	if err := workgate.Checkpoint(ctx); err != nil {
		return err
	}
	// Source runs are immutable. Resolve winners from the recorded inputs
	// outside the exclusive writer; the final switch still verifies the inputs.
	if err := r.WithReadTx(ctx, func(read *Repository) error {
		winners, winnerDecisions, err = read.catalogDefinitionWinners(ctx, packID, sources)
		if err != nil {
			return err
		}
		existingKeys, err = read.catalogContentKeyIDs(ctx, packID)
		return err
	}); err != nil {
		return err
	}
	// Project-defined recipes may introduce keys absent from the legacy builder.
	// Their presentation and edges must also come from the selected body, not
	// from a compatibility recipe that happens to share its resource ID.
	catalog.Recipes, err = r.projectRecipeProjection(ctx, packID, winners, catalog.Recipes)
	if err != nil {
		return err
	}
	if err = writer.prepareTerms(ctx, packID, catalog, winners); err != nil {
		return err
	}
	entryKeys := map[string]string{}
	unresolvedKeys := map[string]bool{}
	generationCompleteness := completeness
	for _, resource := range catalog.Unresolved {
		unresolvedKeys[catalogEntryIdentity(resource.Kind, resource.Registry, resource.ResourceKey, resource.Qualifier)] = true
	}
	ensureEntryQualified := func(kind, registry, resourceKey, qualifier, availability, resourceType, source, path string) (string, error) {
		mapKey := catalogEntryIdentity(kind, registry, resourceKey, qualifier)
		if id := entryKeys[mapKey]; id != "" {
			return id, nil
		}
		keyID := existingKeys[mapKey]
		if keyID == "" {
			keyID = NewScopedID("key", packID, mapKey)
			if err := writer.exec(catalogWriteQualifiedContentKey, packID, keyID, kind, registry, resourceKey, qualifier); err != nil {
				return "", err
			}
		}
		winner := winners[keyID]
		decision := winnerDecisions[keyID]
		entryCompleteness := "complete"
		if unresolvedKeys[mapKey] {
			winner = ""
			availability = "pending"
			entryCompleteness = "partial"
			generationCompleteness = "partial"
		} else if decision.State == "unknown" {
			availability = "pending"
			entryCompleteness = "partial"
			generationCompleteness = "partial"
		}
		var winnerValue any
		if winner != "" {
			winnerValue = winner
		}
		if err := writer.exec(`INSERT INTO catalog_entries(pack_id,generation_id,key_id,winner_definition_id,availability,completeness) VALUES(?,?,?,?,?,?)`, packID, generationID, keyID, winnerValue, availability, entryCompleteness); err != nil {
			return "", err
		}
		if winner != "" {
			if err := writer.exec(catalogWriteSelectedDefinitionDecision, packID, generationID, winner, keyID, decision.Reason); err != nil {
				return "", err
			}
		}
		if err := writer.queryEntry(packID, generationID, keyID, kind, registry, resourceKey, resourceType, source, path, mapKey); err != nil {
			return "", err
		}
		entryKeys[mapKey] = keyID
		return keyID, nil
	}
	ensureEntry := func(kind, registry, resourceKey, availability, resourceType, source, path string) (string, error) {
		return ensureEntryQualified(kind, registry, resourceKey, "", availability, resourceType, source, path)
	}
	for _, unresolved := range catalog.Unresolved {
		if _, err := ensureEntryQualified(unresolved.Kind, unresolved.Registry, unresolved.ResourceKey, unresolved.Qualifier, "pending", "", "", ""); err != nil {
			return err
		}
	}
	if err := advance("items"); err != nil {
		return err
	}
	for _, item := range catalog.Items {
		keyID, err := ensureEntry("item_model", "item", item.ID, "available", "", item.Source, item.ModelPath)
		if err != nil {
			return err
		}
		if writer.terms.borrowed[keyID] {
			continue
		}
		for _, name := range item.Names {
			if err := writer.exec(`INSERT INTO catalog_text_resolutions(pack_id,generation_id,key_id,role,requested_locale,text,resolved_locale,fallback_kind) VALUES(?,?,?,'display_name',?,?,?,'translation')`, packID, generationID, keyID, name.Locale, name.Name, name.Locale); err != nil {
				return err
			}
		}
		if err := writer.queryTranslatedNames(packID, generationID, keyID, item.Names); err != nil {
			return err
		}
	}
	if err := advance("blocks"); err != nil {
		return err
	}
	for _, block := range catalog.Blocks {
		keyID, err := ensureEntry("item_model", "block", block.ID, "available", "", block.Source, block.BlockstatePath)
		if err != nil {
			return err
		}
		if err = writer.queryTranslatedNames(packID, generationID, keyID, block.Names); err != nil {
			return err
		}
	}
	if err := advance("recipes"); err != nil {
		return err
	}
	for _, recipe := range catalog.Recipes {
		keyID, err := ensureEntry("recipe", "recipe", recipe.ID, mapRecipeAvailability(recipe.Status), recipe.Type, recipe.Source, recipe.Path)
		if err != nil {
			return err
		}
		if winners[keyID] == "" && len(recipe.Payload) > 0 {
			digest := sha256.Sum256(recipe.Payload)
			hash := hex.EncodeToString(digest[:])
			if err = writer.exec(`INSERT OR IGNORE INTO catalog_recipe_bodies(sha256,raw_text,size_bytes) VALUES(?,?,?)`, hash, string(recipe.Payload), len(recipe.Payload)); err != nil {
				return err
			}
			id := NewScopedID("recipe-definition", packID, generationID+"\x00"+keyID)
			if err = writer.exec(`INSERT INTO catalog_recipe_body_bindings(pack_id,generation_id,key_id,id,sha256) VALUES(?,?,?,?,?)`, packID, generationID, keyID, id, hash); err != nil {
				return err
			}
		}
		if writer.terms.borrowed[keyID] {
			continue
		}
		presentation, err := recipePresentation(recipe)
		if err != nil {
			return err
		}
		presentationJSON, err := json.Marshal(presentation)
		if err != nil {
			return err
		}
		if err = writer.exec(`INSERT INTO catalog_recipe_presentations(pack_id,generation_id,key_id,presentation) VALUES(?,?,?,?)`, packID, generationID, keyID, string(presentationJSON)); err != nil {
			return err
		}
		refs := append(append([]CatalogRecipeRef(nil), recipe.Refs...), recipeMentions(recipe)...)
		for i, ref := range refs {
			if ref.Role != "input" && ref.Role != "output" && ref.Role != "mention" {
				return ErrInvalidArgument
			}
			certainty := "confirmed"
			if ref.Role == "mention" || ref.Kind == "unknown" {
				certainty = "mentioned"
			} else if recipe.Status == "partial" {
				certainty = "conditional"
			}
			if err = writer.exec(`INSERT INTO catalog_query_recipe_refs(pack_id,generation_id,recipe_key_id,ref_no,role,slot,alternative,ref_kind,target_id,count,certainty) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, packID, generationID, keyID, i, ref.Role, ref.Slot, ref.Alternative, ref.Kind, ref.ID, ref.Count, certainty); err != nil {
				return err
			}
		}
	}
	if err := advance("tags"); err != nil {
		return err
	}
	for _, tag := range catalog.Tags {
		tagKey, err := ensureEntry("tag", tag.Registry, tag.ID, mapTagAvailability(tag.Status), "", "", "")
		if err != nil {
			return err
		}
		if tag.MemberCertainty == "possible" || tag.Status == "partial" {
			generationCompleteness = "partial"
			if err := writer.exec(catalogWriteTagPartial, packID, generationID, tagKey); err != nil {
				return err
			}
		}
		if err := writer.queryTranslatedNames(packID, generationID, tagKey, tag.Names); err != nil {
			return err
		}
		tagDefinition := winners[tagKey]
		members := append([]string(nil), tag.Members...)
		sort.Strings(members)
		memberCertainty := tag.MemberCertainty
		if memberCertainty != "possible" {
			memberCertainty = "confirmed"
		}
		for _, member := range members {
			kind := "item_model"
			memberKey, err := ensureEntry(kind, tag.Registry, member, "available", "", "", "")
			if err != nil {
				return err
			}
			// Each member needs a current entry even if its edge and the
			// selected-definition evidence are inherited from the base.
			if writer.terms.borrowed[tagKey] {
				continue
			}
			if err := writer.exec(`INSERT OR IGNORE INTO catalog_tag_members(pack_id,generation_id,tag_key_id,member_key_id,certainty) VALUES(?,?,?,?,?)`, packID, generationID, tagKey, memberKey, memberCertainty); err != nil {
				return err
			}
			if tagDefinition != "" {
				evidenceID := NewScopedID("tag-evidence", packID, generationID+"\x00"+tag.Registry+"\x00"+tag.ID+"\x00"+member)
				if err := writer.exec(catalogWriteTagMemberEvidence, packID, generationID, evidenceID, tagKey, memberKey, tagDefinition); err != nil {
					return err
				}
			}
		}
		for index, diagnostic := range tag.Diagnostics {
			issueID := NewScopedID("tag-issue", packID, generationID+"\x00"+tag.Registry+"\x00"+tag.ID+"\x00"+fmt.Sprint(index))
			detail, _ := json.Marshal(map[string]string{"message": diagnostic})
			if err := writer.exec(`INSERT INTO catalog_tag_issues(pack_id,generation_id,id,tag_key_id,definition_id,code,detail) VALUES(?,?,?,?,?,'resolution_warning',?)`, packID, generationID, issueID, tagKey, nullableText(tagDefinition), string(detail)); err != nil {
				return err
			}
		}
	}
	if err := advance("icons"); err != nil {
		return err
	}
	for _, icon := range catalog.Icons {
		keyID := entryKeys["item_model\x00item\x00"+icon.ItemID]
		if keyID == "" {
			continue
		}
		sha := sha256.Sum256(icon.Data)
		shaHex := hex.EncodeToString(sha[:])
		fileID := NewGlobalID("file", shaHex)
		if err := writer.exec(catalogWriteVerifiedFileObject, fileID, shaHex, nullString(icon.SHA1), int64(len(icon.Data)), icon.Mime, catalog.BuiltAt); err != nil {
			return err
		}
		if icon.Location != "" {
			if err := writer.exec(catalogWriteAvailableFileLocation, fileID, icon.Location, catalog.BuiltAt); err != nil {
				return err
			}
		}
		if err := writer.exec(`INSERT INTO catalog_icons(pack_id,generation_id,key_id,view_kind,status,file_id,width,height,mime,source_kind,renderer_version,input_sha256) VALUES(?,?,?,'inventory','ready',?,?,?,?,?,?,?)`, packID, generationID, keyID, fileID, icon.Width, icon.Height, icon.Mime, icon.Source, catalogIconRendererVersion, shaHex); err != nil {
			return err
		}
		definitionID := winners[keyID]
		if definitionID != "" {
			if err := writer.exec(`INSERT OR IGNORE INTO catalog_icon_inputs(pack_id,generation_id,key_id,view_kind,definition_id,role) VALUES(?,?,?,'inventory',?,'model')`, packID, generationID, keyID, definitionID); err != nil {
				return err
			}
		}
	}
	/* 图标渲染失败也是这一代的事实：写入器带原因落一行非 ready，字节、尺寸与文件一律为空。
	   从未尝试的 key（没有 item 模型）仍然没有行，读取端口才能把「无行」继续说成 none，
	   而不是替它编一个失败。原因只跟随 status='missing' 落行——空原因的 missing 来自手工
	   夹具而非渲染器，写出去只会把「未记录」伪装成「记录了一个没有原因的失败」。 */
	for _, item := range catalog.Items {
		if item.IconStatus != "missing" || item.IconReason == "" {
			continue
		}
		if err := writer.exec(`INSERT INTO catalog_icons(pack_id,generation_id,key_id,view_kind,status,file_id,width,height,mime,source_kind,renderer_version,input_sha256,reason)
			VALUES(?,?,?,'inventory','missing',NULL,NULL,NULL,NULL,'model',?,NULL,?)`, packID, generationID, entryKeys["item_model\x00item\x00"+item.ID], catalogIconRendererVersion, item.IconReason); err != nil {
			return err
		}
	}
	if err := writer.flush(); err != nil {
		return err
	}
	stage("name_orders")
	if err := writer.queryNameOrders(packID, generationID); err != nil {
		return err
	}
	stage("final_input_fence")
	if err := workgate.Checkpoint(ctx); err != nil {
		return err
	}
	return r.WithTx(ctx, func(tx *Repository) error {
		if err := tx.checkCatalogPublicationAuthority(ctx, packID, configRevision, authority); err != nil {
			return err
		}
		if err := tx.checkCatalogGenerationRevision(ctx, packID, configRevision, catalog.Revision); err != nil {
			return err
		}
		var finalSHA string
		var err error
		if inputSet == nil {
			_, finalSHA, _, err = tx.catalogGenerationInputs(ctx, packID)
		} else {
			_, finalSHA, _, err = tx.catalogGenerationInputs(ctx, packID, *inputSet)
		}
		if err != nil {
			return err
		}
		if finalSHA != inputSHA {
			return ErrConflict
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE catalog_generations SET completeness=? WHERE pack_id=? AND id=? AND status='building'`, generationCompleteness, packID, generationID); err != nil {
			return err
		}
		if writer.terms.base != "" && len(writer.terms.borrowed) == 0 {
			if _, err := tx.db.ExecContext(ctx, "DELETE FROM catalog_term_bases WHERE pack_id=? AND generation_id=?", packID, generationID); err != nil {
				return err
			}
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE catalog_generations SET status='superseded',superseded_at=? WHERE pack_id=? AND status='ready' AND id<>?`, time.Now().UnixMilli(), packID, generationID); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE catalog_generations SET status='ready',query_version=?,finished_at=? WHERE pack_id=? AND id=? AND status='building'`, catalogQueryVersion, time.Now().UnixMilli(), packID, generationID); err != nil {
			return err
		}
		changed, err := tx.db.ExecContext(ctx, `UPDATE packs SET current_generation_id=? WHERE id=? AND config_revision=?`, generationID, packID, configRevision)
		if err != nil {
			return err
		}
		count, err := changed.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrConflict
		}
		return tx.finishCatalogPublicationState(ctx, packID, requestID, catalog)
	})
}

// finishCatalogPublicationState keeps the legacy status contract and outbox
// event in the same transaction as the immutable generation pointer switch.
func (r *Repository) finishCatalogPublicationState(ctx context.Context, packID, requestID string, catalog Catalog) error {
	warnings, _ := json.Marshal(catalog.Warnings)
	if _, err := r.db.ExecContext(ctx, `UPDATE pack_catalog_state SET built_revision=?,build_status='succeeded',built_at=?,last_error='',warnings=? WHERE pack_id=?`, catalog.Revision, catalog.BuiltAt, string(warnings), packID); err != nil {
		return err
	}
	return addP6Evidence(ctx, r, packID, requestID, catalog.BuiltAt, "content", "catalog.rebuild", "pack", packID, "catalog.rebuilt", map[string]any{"revision": catalog.Revision, "items": len(catalog.Items), "blocks": len(catalog.Blocks), "tags": len(catalog.Tags), "recipes": len(catalog.Recipes)})
}

// catalogIconRendererVersion is the one literal both a ready row and a failure row
// cite, so the version that attempted an icon is never spelled twice and drifts.
const catalogIconRendererVersion = "item-icon-v3"

const (
	catalogBatchStatements         = 1500
	catalogBatchPayloadBytes int64 = 8 << 20
	catalogBatchWriteTime          = 150 * time.Millisecond
)

func catalogEntryIdentity(kind, registry, resourceKey, qualifier string) string {
	if qualifier != "" {
		return kind + "\x00" + registry + "\x00" + resourceKey + "\x00" + qualifier
	}
	return kind + "\x00" + registry + "\x00" + resourceKey
}

type catalogBatchWriter struct {
	terms                               catalogTermPlan
	gramPack, gramGeneration, gramScope string
	sorter                              *catalogtext.Sorter
	repo                                *Repository
	ctx                                 context.Context
	pending                             []catalogWriteOperation
	pendingBytes                        int64
	// Tests can advance this clock to prove that a long batch yields its writer.
	now     func() time.Time
	metrics CatalogPublicationProgress
}

type catalogWriteOperation struct {
	query string
	args  []any
	apply func(*Repository) error
	bytes int64
	// A merged INSERT SELECT still represents all original queued writes.
	logicalOperations int
}

func (w *catalogBatchWriter) exec(query string, args ...any) error {
	return w.enqueue(catalogWriteOperation{query: query, args: args})
}

func (w *catalogBatchWriter) add(operation func(*Repository) error) error {
	return w.addSized(0, operation)
}

func (w *catalogBatchWriter) addSized(bytes int64, operation func(*Repository) error) error {
	return w.enqueue(catalogWriteOperation{apply: operation, bytes: bytes})
}

func (w *catalogBatchWriter) enqueue(operation catalogWriteOperation) error {
	if err := workgate.Checkpoint(w.ctx); err != nil {
		return err
	}
	bytes := operation.bytes + int64(len(operation.query)) + 64
	for _, arg := range operation.args {
		bytes += 16
		switch v := arg.(type) {
		case string:
			bytes += int64(len(v))
		case []byte:
			bytes += int64(len(v))
		case json.RawMessage:
			bytes += int64(len(v))
		}
	}
	if len(w.pending) > 0 && w.pendingBytes+bytes > catalogBatchPayloadBytes {
		if err := w.flush(); err != nil {
			return err
		}
	}
	w.pending = append(w.pending, operation)
	w.pendingBytes += bytes
	// A permitted large single definition is executed alone, not rejected by
	// the queue budget. Its parser/reader retains the existing single-file cap.
	// Make the first partial batch visible promptly. After that, amortize
	// statement preparation and WAL finalization without increasing either
	// the payload budget or the time slice held by the single writer.
	limit := catalogBatchStatements
	if w.metrics.Transactions > 0 {
		limit *= 4
	}
	if len(w.pending) >= limit || w.pendingBytes >= catalogBatchPayloadBytes {
		return w.flush()
	}
	return nil
}

func (w *catalogBatchWriter) flush() error {
	if len(w.pending) == 0 {
		return w.ctx.Err()
	}
	operations := catalogWriteOrderGroups(w.pending)
	w.pending = nil
	w.pendingBytes = 0
	now := w.now
	if now == nil {
		now = time.Now
	}
	for len(operations) > 0 {
		if err := workgate.Checkpoint(w.ctx); err != nil {
			return err
		}
		count := 0
		transactionAt := time.Now()
		var writeDuration time.Duration
		err := w.repo.WithTx(w.ctx, func(tx *Repository) error {
			writeAt := time.Now()
			defer func() { writeDuration = time.Since(writeAt) }()
			start := now()
			writes := newCatalogPreparedWrites(tx)
			defer writes.close()
			for count < len(operations) {
				if err := w.ctx.Err(); err != nil {
					return err
				}
				op, grouped := catalogWriteGroup(operations[count:])
				w.metrics.Statements++
				if op.apply != nil {
					if err := op.apply(tx); err != nil {
						return err
					}
				} else {
					result, err := writes.exec(w.ctx, op.query, op.args...)
					if err != nil {
						return err
					}
					if operations[count].query == catalogWriteVerifiedFileObject {
						rows, err := result.RowsAffected()
						if err != nil {
							return err
						}
						if rows != int64(grouped) {
							return fmt.Errorf("register file object identity mismatch: %w", ErrConflict)
						}
					}
				}
				for _, original := range operations[count : count+grouped] {
					w.metrics.Operations += int64(max(1, original.logicalOperations))
				}
				count += grouped
				// Yield between operations without discarding durability or holding
				// one write transaction across the entire generation. A single SQL
				// operation and commit may exceed this cooperative time target.
				if now().Sub(start) >= catalogBatchWriteTime {
					break
				}
			}
			return nil
		})
		w.metrics.WriteTime += writeDuration
		// Includes acquiring the writer and transaction finalization, not just
		// SQLite COMMIT; phase timings must not pretend this is fsync timing.
		w.metrics.CommitTime += time.Since(transactionAt) - writeDuration
		w.metrics.Transactions++
		if err != nil {
			return err
		}
		clear(operations[:count])
		operations = operations[count:]
	}
	return w.ctx.Err()
}

// Reuse each insert's statement within a batch rather than compiling the same
// SQL for every item, translation or tag member. Statements never outlive a tx.
type catalogPreparedWrites struct {
	tx         *sql.Tx
	statements map[string]*sql.Stmt
}

func newCatalogPreparedWrites(repo *Repository) *catalogPreparedWrites {
	return &catalogPreparedWrites{tx: repo.db.(*sql.Tx), statements: map[string]*sql.Stmt{}}
}

func (w *catalogPreparedWrites) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	statement := w.statements[query]
	if statement == nil {
		var err error
		statement, err = w.tx.PrepareContext(ctx, query)
		if err != nil {
			return nil, err
		}
		w.statements[query] = statement
	}
	return statement.ExecContext(ctx, args...)
}

func (w *catalogPreparedWrites) close() {
	for _, statement := range w.statements {
		_ = statement.Close()
	}
}

func (r *Repository) checkCatalogGenerationRevision(ctx context.Context, packID string, configRevision, sourceRevision int64) error {
	var current int64
	if err := r.db.QueryRowContext(ctx, `SELECT config_revision FROM packs WHERE id=?`, packID).Scan(&current); err != nil {
		return err
	}
	if current != configRevision {
		return ErrConflict
	}
	// Compatibility state is optional for callers using only the scoped model.
	var source int64
	err := r.db.QueryRowContext(ctx, `SELECT source_revision FROM pack_catalog_state WHERE pack_id=?`, packID).Scan(&source)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && source != sourceRevision {
		return ErrConflict
	}
	return nil
}

type catalogSourceRun struct {
	sourceID, kind, runID, observedRunID, enabled, condition string
	parserVersion, environmentSHA256                         string
	sourceRulesVersion, conditionRulesVersion                string
	orderEvidence                                            json.RawMessage
}

func (r *Repository) catalogGenerationInputs(ctx context.Context, packID string, inputSets ...CatalogInputSet) ([]catalogSourceRun, string, string, error) {
	var sources []catalogSourceRun
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.kind,
 CASE WHEN s.selection_id IS NOT NULL AND json_extract(s.descriptor,'$.resource_enabled') IS NULL THEN 'true'
 WHEN json_extract(s.descriptor,'$.resource_enabled')=1 THEN 'true'
 WHEN json_extract(s.descriptor,'$.resource_enabled')=0 THEN 'false' ELSE 'unknown' END,
 CASE WHEN json_extract(s.descriptor,'$.resource_condition_result') IN('true','false','unknown') THEN json_extract(s.descriptor,'$.resource_condition_result') ELSE 'true' END,
 COALESCE(json_extract(s.descriptor,'$.resource_parser_version'),''),
 COALESCE(json_extract(s.descriptor,'$.resource_environment_sha256'),''),
 COALESCE(json_extract(s.descriptor,'$.resource_source_rules_version'),''),
 COALESCE(json_extract(s.descriptor,'$.resource_condition_rules_version'),''),
 COALESCE((SELECT r.id FROM parse_runs r WHERE r.pack_id=s.pack_id AND r.source_id=s.id AND r.execution_status='succeeded'
 AND r.parser_version=COALESCE(json_extract(s.descriptor,'$.resource_parser_version'),'')
 AND r.environment_sha256=COALESCE(json_extract(s.descriptor,'$.resource_environment_sha256'),'')
 AND COALESCE(json_extract(s.descriptor,'$.resource_parser_version'),'')<>''
 AND NOT EXISTS(SELECT 1 FROM source_inputs si JOIN file_objects f ON f.id=si.file_id
 LEFT JOIN parse_run_inputs ri ON ri.pack_id=r.pack_id AND ri.run_id=r.id AND ri.source_input_no=si.input_no
 WHERE si.pack_id=s.pack_id AND si.source_id=s.id AND (ri.file_id IS NULL OR ri.file_id<>si.file_id OR ri.logical_path<>si.logical_path OR ri.actual_sha256<>f.sha256))
 AND NOT EXISTS(SELECT 1 FROM parse_run_inputs ri LEFT JOIN source_inputs si ON si.pack_id=r.pack_id AND si.source_id=r.source_id AND si.input_no=ri.source_input_no
 WHERE ri.pack_id=r.pack_id AND ri.run_id=r.id AND (ri.source_input_no IS NULL OR si.file_id IS NULL OR si.file_id<>ri.file_id))
	AND NOT EXISTS(SELECT 1 FROM parse_run_inputs ri WHERE ri.pack_id=r.pack_id AND ri.run_id=r.id GROUP BY ri.source_input_no HAVING count(*)<>1)
	ORDER BY r.created_at DESC,r.id DESC LIMIT 1),''),
 COALESCE((SELECT r.id FROM parse_runs r WHERE r.pack_id=s.pack_id AND r.source_id=s.id AND r.execution_status='succeeded' ORDER BY r.created_at DESC,r.id DESC LIMIT 1),'')
 FROM pack_content_sources s WHERE s.pack_id=? AND (
 (s.selection_id IS NOT NULL AND EXISTS(SELECT 1 FROM pack_mod_selections x JOIN pack_mods pm ON pm.pack_id=x.pack_id AND pm.id=x.pack_mod_id AND pm.current_selection_id=x.id WHERE x.pack_id=s.pack_id AND x.id=s.selection_id AND pm.status='installed'))
 OR (s.selection_id IS NULL AND json_extract(s.descriptor,'$.resource_indexed')=1 AND EXISTS(SELECT 1 FROM project_file_entries e JOIN project_roots pr ON pr.pack_id=e.pack_id AND pr.id=e.root_id JOIN packs p ON p.id=e.pack_id WHERE e.pack_id=s.pack_id AND e.source_id=s.id AND pr.directory=p.instance_dir))) ORDER BY s.id`, packID)
	if err != nil {
		return nil, "", "", err
	}
	for rows.Next() {
		var source catalogSourceRun
		if err := rows.Scan(&source.sourceID, &source.kind, &source.enabled, &source.condition, &source.parserVersion, &source.environmentSHA256, &source.sourceRulesVersion, &source.conditionRulesVersion, &source.runID, &source.observedRunID); err != nil {
			rows.Close()
			return nil, "", "", err
		}
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, "", "", err
	}
	if err := rows.Close(); err != nil {
		return nil, "", "", err
	}
	digest := sha256.New()
	completeness := "complete"
	if len(inputSets) > 0 {
		_, _ = digest.Write([]byte(inputSets[0].ManifestFingerprint))
	}
	ids := make([]string, len(sources))
	for i := range sources {
		ids[i] = sources[i].sourceID
	}
	parts, err := r.catalogInputTuples(ctx, packID, ids)
	if err != nil {
		return nil, "", "", err
	}
	for i := range sources {
		source := &sources[i]
		if len(inputSets) > 0 {
			expectation, ok := expectationFor(inputSets[0], source.sourceID)
			if !ok {
				return nil, "", "", ErrConflict
			}
			// The SELECT above already checked both directions of the input
			// binding and unique input ordinals under the descriptor's rules.
			// A host override must still be checked under its own expectation.
			if source.parserVersion != expectation.ParserVersion || source.environmentSHA256 != expectation.EnvironmentSHA256 || expectation.EnvironmentSHA256 == "" {
				source.runID, err = r.currentCatalogParseRun(ctx, packID, source.sourceID, expectation.ParserVersion, expectation.EnvironmentSHA256)
				if err != nil {
					return nil, "", "", err
				}
			}
			source.parserVersion, source.environmentSHA256 = expectation.ParserVersion, expectation.EnvironmentSHA256
			source.sourceRulesVersion, source.conditionRulesVersion = expectation.SourceRulesVersion, expectation.ConditionRulesVersion
			source.enabled, source.condition = expectation.EnabledResult, expectation.ConditionResult
			source.orderEvidence = append(json.RawMessage(nil), expectation.OrderEvidence...)
			_, _ = digest.Write([]byte(expectation.ParserVersion + "\x00" + expectation.EnvironmentSHA256 + "\x00" +
				expectation.CompatibleParserVersion + "\x00" + expectation.CompatibleEnvironmentSHA256 + "\x00"))
			if source.runID == "" && expectation.CompatibleParserVersion != "" {
				run, err := r.currentCatalogParseRun(ctx, packID, source.sourceID, expectation.CompatibleParserVersion, expectation.CompatibleEnvironmentSHA256)
				if err != nil {
					return nil, "", "", err
				}
				if run != "" {
					source.runID = run
					source.parserVersion = expectation.CompatibleParserVersion
					source.environmentSHA256 = expectation.CompatibleEnvironmentSHA256
					completeness = "partial"
				}
			}
		}
		_, _ = digest.Write([]byte(source.sourceID + "\x00" + source.kind + "\x00" + source.runID + "\x00" + source.observedRunID + "\x00" + source.enabled + "\x00" + source.condition + "\x00" + source.parserVersion + "\x00" + source.environmentSHA256 + "\x00" + source.sourceRulesVersion + "\x00" + source.conditionRulesVersion + "\x00"))
		_, _ = digest.Write(source.orderEvidence)
		// Include declared bytes even when no current run exists. Otherwise two
		// different unresolved inputs could have the same publication signature.
		_, _ = digest.Write(parts[source.sourceID])
		if source.enabled == "unknown" || source.condition == "unknown" || source.parserVersion == "" || source.environmentSHA256 == "" || source.sourceRulesVersion == "" || source.conditionRulesVersion == "" || (source.enabled == "true" && source.condition == "true" && source.runID == "") {
			completeness = "partial"
		}
		if source.runID != "" && source.enabled == "true" && source.condition == "true" {
			var coverage string
			if err := r.db.QueryRowContext(ctx, `SELECT completeness FROM parse_runs WHERE pack_id=? AND id=?`, packID, source.runID).Scan(&coverage); err != nil {
				return nil, "", "", err
			}
			if coverage != "complete" {
				completeness = "partial"
			}
		}
	}
	if len(inputSets) > 0 {
		if err := r.validateCatalogInputSet(ctx, packID, inputSets[0], sources); err != nil {
			return nil, "", "", err
		}
	}
	inputSHA := hex.EncodeToString(digest.Sum(nil))
	return sources, inputSHA, completeness, nil
}

func (r *Repository) currentCatalogParseRun(ctx context.Context, packID, sourceID, parserVersion, environmentSHA256 string) (string, error) {
	if parserVersion == "" || environmentSHA256 == "" {
		return "", nil
	}
	var runID string
	err := r.db.QueryRowContext(ctx, `SELECT r.id FROM parse_runs r WHERE r.pack_id=? AND r.source_id=? AND r.execution_status='succeeded' AND r.parser_version=? AND r.environment_sha256=?
AND NOT EXISTS(SELECT 1 FROM source_inputs si JOIN file_objects f ON f.id=si.file_id LEFT JOIN parse_run_inputs ri ON ri.pack_id=r.pack_id AND ri.run_id=r.id AND ri.source_input_no=si.input_no WHERE si.pack_id=r.pack_id AND si.source_id=r.source_id AND (ri.file_id IS NULL OR ri.file_id<>si.file_id OR ri.logical_path<>si.logical_path OR ri.actual_sha256<>f.sha256))
AND NOT EXISTS(SELECT 1 FROM parse_run_inputs ri LEFT JOIN source_inputs si ON si.pack_id=r.pack_id AND si.source_id=r.source_id AND si.input_no=ri.source_input_no WHERE ri.pack_id=r.pack_id AND ri.run_id=r.id AND (ri.source_input_no IS NULL OR si.file_id IS NULL OR si.file_id<>ri.file_id))
AND NOT EXISTS(SELECT 1 FROM parse_run_inputs ri WHERE ri.pack_id=r.pack_id AND ri.run_id=r.id GROUP BY ri.source_input_no HAVING count(*)<>1)
ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, packID, sourceID, parserVersion, environmentSHA256).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return runID, err
}

const catalogSelectedDefinitionsSQL = `SELECT d.key_id,d.id,d.run_id,r.source_id,d.conditions,COALESCE(d.raw_text,'')
FROM json_each(?) selected
CROSS JOIN parse_runs r
CROSS JOIN content_definitions d
WHERE r.pack_id=? AND r.id=selected.value AND d.pack_id=r.pack_id AND d.run_id=r.id
  AND d.parse_status IN('parsed','partial')`

// catalogDefinitionWinners resolves only definitions from this generation's
// selected source snapshots. Parse time and row IDs are never precedence.
func (r *Repository) catalogDefinitionWinners(ctx context.Context, packID string, sources []catalogSourceRun) (map[string]string, map[string]catalogresolver.Decision, error) {
	type sourceInput struct {
		enabled, condition string
		order              catalogresolver.SourceOrder
	}
	byRun := make(map[string]sourceInput, len(sources))
	for _, source := range sources {
		if source.runID != "" {
			byRun[source.runID] = sourceInput{enabled: source.enabled, condition: source.condition, order: catalogOrderFromEvidence(source.orderEvidence)}
		}
	}
	runIDs := make([]string, 0, len(byRun))
	for runID := range byRun {
		runIDs = append(runIDs, runID)
	}
	sort.Strings(runIDs)
	selected, err := json.Marshal(runIDs)
	if err != nil {
		return nil, nil, err
	}
	var candidates []catalogresolver.Contribution
	rows, err := r.db.QueryContext(ctx, catalogSelectedDefinitionsSQL, string(selected), packID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var keyID, id, runID, sourceID, conditionExpression string
		var raw []byte
		if err := rows.Scan(&keyID, &id, &runID, &sourceID, &conditionExpression, &raw); err != nil {
			return nil, nil, err
		}
		input := byRun[runID]
		candidates = append(candidates, catalogresolver.Contribution{Key: keyID, Definition: id, SourceID: sourceID, Enabled: catalogTruth(input.enabled), Condition: catalogresolver.DefinitionCondition(catalogTruth(input.condition), []byte(conditionExpression), raw), Order: input.order})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	result := make(map[string]string)
	decisions := make(map[string]catalogresolver.Decision)
	for _, decision := range catalogresolver.ResolveOverlay(candidates) {
		decisions[decision.Key] = decision
		if decision.State == "selected" {
			result[decision.Key] = decision.Definition
		}
	}
	return result, decisions, nil
}

func catalogOrderFromEvidence(raw json.RawMessage) catalogresolver.SourceOrder {
	var evidence struct {
		Order struct {
			Known  bool   `json:"known"`
			Scheme string `json:"scheme"`
			Rank   *int64 `json:"rank"`
		} `json:"order"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &evidence) != nil || !evidence.Order.Known || evidence.Order.Scheme == "" || evidence.Order.Rank == nil {
		return catalogresolver.SourceOrder{}
	}
	return catalogresolver.SourceOrder{Scheme: evidence.Order.Scheme, Rank: *evidence.Order.Rank, Known: true}
}

func catalogTruth(value string) catalogresolver.Truth {
	switch value {
	case "true":
		return catalogresolver.True
	case "false":
		return catalogresolver.False
	default:
		return catalogresolver.Unknown
	}
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func mapRecipeAvailability(status string) string {
	switch status {
	case "unsupported":
		return "unsupported"
	case "invalid":
		return "invalid"
	case "partial":
		return "dynamic"
	}
	return "available"
}

func mapTagAvailability(status string) string {
	switch status {
	case "missing":
		return "missing"
	case "invalid":
		return "invalid"
	case "partial":
		return "dynamic"
	}
	return "available"
}

func (tx *Repository) bindGenerationSources(ctx context.Context, packID, generationID string, sources []catalogSourceRun) error {
	for _, source := range sources {
		condition := source.condition
		status := "included"
		var run any = source.runID
		if source.enabled == "false" || condition == "false" {
			status = "excluded"
		} else if source.enabled == "unknown" || condition == "unknown" {
			status = "pending"
		}
		if source.runID == "" {
			run = nil
			if source.enabled != "false" && condition != "false" {
				status = "pending"
			}
		}
		evidence := source.orderEvidence
		if len(evidence) == 0 {
			evidence, _ = json.Marshal(map[string]any{"enabled_result": source.enabled, "order": map[string]any{"known": false}})
		}
		if _, err := tx.db.ExecContext(ctx, `INSERT INTO catalog_generation_sources(pack_id,generation_id,source_id,run_id,inclusion_status,priority,order_evidence,condition_result,expected_parser_version,expected_environment_sha256,source_rules_version,condition_rules_version) VALUES(?,?,?,?,?,NULL,?,?,?,?,?,?)`, packID, generationID, source.sourceID, run, status, string(evidence), condition, source.parserVersion, source.environmentSHA256, source.sourceRulesVersion, source.conditionRulesVersion); err != nil {
			return err
		}
	}
	return nil
}
