package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"mpackstation/internal/store"
)

func TestApplyContentRechecksHeadInItsWriteTransaction(t *testing.T) {
	ctx := context.Background()
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	first := json.RawMessage(`{"schema_version":1,"type":"shaped","input":[],"output":{"item":"minecraft:stone"}}`)
	newer := json.RawMessage(`{"schema_version":1,"type":"shaped","input":[],"output":{"item":"minecraft:gravel"}}`)
	doc, rev, err := app.CreateContent(ctx, packID, CreateContentInput{Kind: "recipe", Slug: "concurrent", Title: "Concurrent", Payload: first}, "create")
	if err != nil {
		t.Fatal(err)
	}
	writer := *app
	app.commitFn = func(ctx context.Context, effect func(context.Context, *store.Repository) error) error {
		if _, err := writer.SaveContentDraft(ctx, packID, doc.ID, SaveContentDraftInput{IfMatch: rev.Revision, Payload: newer}, "raced-write"); err != nil {
			t.Fatal(err)
		}
		return writer.commitRepo(ctx, effect)
	}
	if _, err := app.ApplyContent(ctx, packID, doc.ID, rev.ID, "apply"); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("apply after a concurrent edit = %v", err)
	}
	info, latest, err := app.repo.GetContentDocument(ctx, packID, doc.ID)
	if err != nil || info.ActiveRevisionID != "" || latest.ID == rev.ID {
		t.Fatalf("old revision was applied = %+v, %+v, %v", info, latest, err)
	}
}

func TestApplyQuestRechecksHeadInItsWriteTransaction(t *testing.T) {
	ctx := context.Background()
	db, app, packID, _ := newP7Fixture(t)
	defer db.Close()
	before := QuestDraft{Chapters: []QuestChapter{{ID: "chapter", Title: "Before"}}}
	draft, _, err := app.SaveQuestDraft(ctx, packID, before, 0, "create")
	if err != nil {
		t.Fatal(err)
	}
	writer := *app
	app.commitFn = func(ctx context.Context, effect func(context.Context, *store.Repository) error) error {
		after := QuestDraft{Chapters: []QuestChapter{{ID: "chapter", Title: "After"}}}
		if _, _, err := writer.SaveQuestDraft(ctx, packID, after, draft.Revision, "raced-quest-write"); err != nil {
			t.Fatal(err)
		}
		return writer.commitRepo(ctx, effect)
	}
	_, err = app.ApplyQuest(ctx, packID, "apply")
	var domain *DomainError
	if !errors.As(err, &domain) || domain.Code != "quest_apply_conflict" {
		t.Fatalf("quest applied after an intervening draft: %v", err)
	}
	book, err := app.GetQuest(ctx, packID)
	if err != nil || book.ActiveRevisionID != nil || book.Revision.ID == draft.ID {
		t.Fatalf("old quest revision was applied = %+v, %v", book, err)
	}
}
