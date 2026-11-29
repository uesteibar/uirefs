package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestUpdateMergesTags(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	r := add(t, s, NewReference{Type: TypeComponent, Title: "Card", Description: "d",
		Tags: []string{"a", "b"}})

	// Only the fields that are present change: a title edit keeps the tags.
	title := "Card 2"
	got, err := s.Update(ctx, r.ID, Update{Title: &title})
	if err != nil || !reflect.DeepEqual(got.Tags, []string{"a", "b"}) {
		t.Fatalf("title only: %v %v", got, err)
	}

	// add_tags merges (case and duplicates folded), remove_tags drops, and
	// removing a tag that is not there is not an error.
	got, err = s.Update(ctx, r.ID, Update{AddTags: []string{"c", "B"}, RemoveTags: []string{"a", " Nope "}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Tags, []string{"b", "c"}) {
		t.Errorf("tags = %v, want [b c]", got.Tags)
	}
	hits, _, _ := s.Search(ctx, SearchQuery{Q: "c"})
	if len(hits) != 1 {
		t.Errorf("merged tag not indexed: %v", hitTitles(hits))
	}
}

func TestUpdateNoteIsStoredAndSearchable(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	r := add(t, s, NewReference{Type: TypeAnimation, Title: "Peel", Description: "d"})
	if r.Note != "" {
		t.Fatalf("note default = %q", r.Note)
	}

	note := "  love the rubbery drag feel  "
	got, err := s.Update(ctx, r.ID, Update{Note: &note})
	if err != nil || got.Note != "love the rubbery drag feel" {
		t.Fatalf("set note: %v %q", err, got.Note)
	}
	hits, _, _ := s.Search(ctx, SearchQuery{Q: "rubbery"})
	if len(hits) != 1 || hits[0].Ref.ID != r.ID {
		t.Errorf("note not searchable: %v", hitTitles(hits))
	}

	empty := ""
	if _, err := s.Update(ctx, r.ID, Update{Note: &empty}); err != nil {
		t.Fatal(err)
	}
	if hits, _, _ := s.Search(ctx, SearchQuery{Q: "rubbery"}); len(hits) != 0 {
		t.Errorf("cleared note still indexed: %v", hitTitles(hits))
	}
}

func TestUpdateTagChangesAreAtomicWithAssets(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	r := add(t, s, NewReference{Type: TypeComponent, Title: "Card", Description: "d", Tags: []string{"a"}})
	note := "n"

	_, err := s.Update(ctx, r.ID, Update{Note: &note, AddTags: []string{"x"}, RemoveTags: []string{"a"},
		RemoveAssets: []int64{999}})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown asset id: %v", err)
	}
	got, _ := s.Get(ctx, r.ID)
	if got.Note != "" || !reflect.DeepEqual(got.Tags, []string{"a"}) {
		t.Errorf("a rejected patch changed the reference: %+v", got)
	}
}

func TestAddRefusesADuplicateSource(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	first := add(t, s, NewReference{Type: TypeAnimation, Title: "Peel", Description: "d",
		SourceURL: "https://twitter.com/ada/status/1?s=20"})
	second := add(t, s, NewReference{Type: TypeComponent, Title: "Toggle", Description: "d",
		SourceURL: "https://example.com/ui", AllowDuplicate: true})
	add(t, s, NewReference{Type: TypeComponent, Title: "Toggle 2", Description: "d",
		SourceURL: "https://www.example.com/ui/?utm_source=x", AllowDuplicate: true})

	var dup *DuplicateError
	_, err := s.Add(ctx, NewReference{Type: TypeAnimation, Title: "Again", Description: "d",
		SourceURL: "https://fxtwitter.com/ada/status/1"})
	if !errors.Is(err, ErrDuplicate) || !errors.As(err, &dup) {
		t.Fatalf("add of the same post: %v", err)
	}
	if len(dup.Refs) != 1 || dup.Refs[0].ID != first.ID || dup.Refs[0].Type != TypeAnimation || dup.Refs[0].Title != "Peel" {
		t.Errorf("duplicate refs = %+v", dup.Refs)
	}

	_, err = s.Add(ctx, NewReference{Type: TypeComponent, Title: "Again", Description: "d",
		SourceURL: "https://example.com/ui/"})
	if !errors.As(err, &dup) || len(dup.Refs) != 2 || dup.Refs[0].ID != second.ID {
		t.Fatalf("both references of the page must be listed: %v %+v", err, dup)
	}

	// Nothing was saved by the refused adds.
	if _, total, _ := s.List(ctx, ListQuery{}); total != 3 {
		t.Errorf("references = %d, want 3", total)
	}
	// A different piece of the same source goes through with allow_duplicate;
	// a reference with no source never collides.
	add(t, s, NewReference{Type: TypeComponent, Title: "Other piece", Description: "d",
		SourceURL: "https://example.com/ui", AllowDuplicate: true})
	add(t, s, NewReference{Type: TypeResource, Title: "No source", Description: "d"})
	add(t, s, NewReference{Type: TypeResource, Title: "No source 2", Description: "d"})

	// The message names what is saved.
	if !strings.Contains((&DuplicateError{Refs: dup.Refs}).Error(), "Toggle") {
		t.Error("error text does not list the references")
	}
}

func TestAddDetectsDuplicatesInAMigratedDatabase(t *testing.T) {
	dir := t.TempDir()
	writeOldDatabase(t, dir) // ref 1 came from https://twitter.com/ada/status/10?s=20
	s, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	_, err = s.Add(context.Background(), NewReference{Type: TypeAnimation, Title: "Again", Description: "d",
		SourceURL: "https://x.com/ada/status/10"})
	var dup *DuplicateError
	if !errors.As(err, &dup) || len(dup.Refs) != 1 || dup.Refs[0].ID != 1 {
		t.Fatalf("duplicate against a migrated source: %v", err)
	}
}
