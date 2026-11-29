package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// fakeClock moves the store's clock by hand.
func fakeClock(s *Store) *time.Time {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return &now
}

func addInbox(t *testing.T, s *Store, url, note string) *InboxItem {
	t.Helper()
	it, err := s.AddInbox(context.Background(), url, note)
	if err != nil {
		t.Fatalf("add inbox %s: %v", url, err)
	}
	return it
}

func claim(t *testing.T, s *Store, id int64) *InboxItem {
	t.Helper()
	it, err := s.ClaimInbox(context.Background(), id)
	if err != nil {
		t.Fatalf("claim %d: %v", id, err)
	}
	return it
}

func TestInboxFullCycleWithAQuestion(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	fakeClock(s)

	it := addInbox(t, s, "https://x.com/ada/status/1", "the drag feel")
	if it.Status != InboxPending || it.Note != "the drag feel" || it.ClaimedAt != nil {
		t.Fatalf("new item = %+v", it)
	}

	got := claim(t, s, 0) // oldest claimable
	if got.ID != it.ID || got.Status != InboxProcessing || got.ClaimedAt == nil {
		t.Fatalf("claimed = %+v", got)
	}

	got, err := s.ResolveInbox(ctx, it.ID, InboxResolution{Status: InboxNeedsInput, Question: "The page or its components?"})
	if err != nil || got.Status != InboxNeedsInput || got.Question != "The page or its components?" {
		t.Fatalf("needs_input: %v %+v", err, got)
	}

	// The owner answers: back to pending, question and answer stay.
	answer := "components"
	got, err = s.PatchInbox(ctx, it.ID, InboxPatch{Answer: &answer})
	if err != nil || got.Status != InboxPending || got.Answer != "components" || got.Question == "" {
		t.Fatalf("answer: %v %+v", err, got)
	}

	claim(t, s, 0)
	ref := add(t, s, NewReference{Type: TypeComponent, Title: "Drag", Description: "d", SourceURL: "https://x.com/ada/status/1"})
	got, err = s.ResolveInbox(ctx, it.ID, InboxResolution{Status: InboxDone, RefIDs: []int64{ref.ID}})
	if err != nil || got.Status != InboxDone || len(got.RefIDs) != 1 || got.RefIDs[0] != ref.ID {
		t.Fatalf("done: %v %+v", err, got)
	}
	// existing_refs is computed on read from the normalized source.
	got, _ = s.GetInbox(ctx, it.ID)
	if len(got.ExistingRefs) != 1 || got.ExistingRefs[0].ID != ref.ID {
		t.Errorf("existing refs = %+v", got.ExistingRefs)
	}
}

func TestInboxAddReportsExistingReferences(t *testing.T) {
	s := openStore(t, nil)
	ref := add(t, s, NewReference{Type: TypeAnimation, Title: "Peel", Description: "d",
		SourceURL: "https://twitter.com/ada/status/1?s=20"})

	it := addInbox(t, s, "https://x.com/ada/status/1", "")
	if len(it.ExistingRefs) != 1 || it.ExistingRefs[0].ID != ref.ID {
		t.Errorf("existing refs = %+v", it.ExistingRefs)
	}
	if _, err := s.AddInbox(context.Background(), "javascript:alert(1)", ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("non-http url: %v", err)
	}
}

func TestInboxClaimOrderAndStaleClaims(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	clock := fakeClock(s)

	first := addInbox(t, s, "https://example.com/1", "")
	*clock = clock.Add(time.Minute)
	second := addInbox(t, s, "https://example.com/2", "")

	if got := claim(t, s, 0); got.ID != first.ID {
		t.Fatalf("oldest first: claimed %d", got.ID)
	}
	*clock = clock.Add(time.Minute)
	if got := claim(t, s, 0); got.ID != second.ID {
		t.Fatalf("next claim: %d", got.ID)
	}
	if _, err := s.ClaimInbox(ctx, 0); !errors.Is(err, ErrInboxEmpty) {
		t.Fatalf("empty inbox: %v", err)
	}
	// Claiming a fresh claim by id is a conflict.
	if _, err := s.ClaimInbox(ctx, first.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("claim of a fresh claim: %v", err)
	}

	// The first claim is 30 minutes and a second old: stale. The second was
	// claimed a minute later and is still fresh.
	*clock = clock.Add(ClaimTimeout - time.Minute + time.Second)
	got := claim(t, s, 0)
	if got.ID != first.ID {
		t.Fatalf("stale claim: claimed %d, want %d", got.ID, first.ID)
	}
	if _, err := s.ClaimInbox(ctx, 0); !errors.Is(err, ErrInboxEmpty) {
		t.Fatalf("second item is still fresh: %v", err)
	}
	// A claim by id also takes over a stale one.
	*clock = clock.Add(ClaimTimeout + time.Second)
	if got := claim(t, s, second.ID); got.ID != second.ID {
		t.Errorf("claim by id of a stale item: %+v", got)
	}
}

func TestInboxResolveRules(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	fakeClock(s)
	ref := add(t, s, NewReference{Type: TypeComponent, Title: "R", Description: "d"})
	it := addInbox(t, s, "https://example.com/a", "")

	// Only a claimed item can be resolved.
	if _, err := s.ResolveInbox(ctx, it.ID, InboxResolution{Status: InboxFailed, Message: "x"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("resolve of a pending item: %v", err)
	}
	claim(t, s, it.ID)

	bad := []InboxResolution{
		{Status: InboxDone}, // nothing saved and nothing said
		{Status: InboxDone, RefIDs: []int64{ref.ID + 100}}, // unknown ref
		{Status: InboxNeedsInput},                          // no question
		{Status: InboxFailed},                              // no message
		{Status: InboxPending, Message: "x"},               // not a resolution
		{Status: InboxDismissed, Message: "x"},             // the owner dismisses
	}
	for _, r := range bad {
		if _, err := s.ResolveInbox(ctx, it.ID, r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err = %v, want invalid", r, err)
		}
	}
	if got, _ := s.GetInbox(ctx, it.ID); got.Status != InboxProcessing {
		t.Errorf("a refused resolve changed the item: %+v", got)
	}

	got, err := s.ResolveInbox(ctx, it.ID, InboxResolution{Status: InboxDone, Message: "already saved as r_1"})
	if err != nil || got.Status != InboxDone || got.Message != "already saved as r_1" {
		t.Fatalf("done with a message: %v %+v", err, got)
	}
	if _, err := s.ResolveInbox(ctx, it.ID, InboxResolution{Status: InboxFailed, Message: "x"}); !errors.Is(err, ErrConflict) {
		t.Errorf("resolve of a done item: %v", err)
	}
	if _, err := s.ResolveInbox(ctx, 999, InboxResolution{Status: InboxFailed, Message: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown item: %v", err)
	}
}

func TestInboxOwnerTransitions(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	fakeClock(s)
	retry, dismissed, answer := InboxPending, InboxDismissed, "yes"

	// retry only applies to a failed item; an answer only to needs_input.
	it := addInbox(t, s, "https://example.com/a", "")
	if _, err := s.PatchInbox(ctx, it.ID, InboxPatch{Status: &retry}); !errors.Is(err, ErrConflict) {
		t.Errorf("retry of a pending item: %v", err)
	}
	if _, err := s.PatchInbox(ctx, it.ID, InboxPatch{Answer: &answer}); !errors.Is(err, ErrConflict) {
		t.Errorf("answer on a pending item: %v", err)
	}

	claim(t, s, it.ID)
	if _, err := s.ResolveInbox(ctx, it.ID, InboxResolution{Status: InboxFailed, Message: "paywalled"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.PatchInbox(ctx, it.ID, InboxPatch{Status: &retry})
	if err != nil || got.Status != InboxPending || got.Message != "paywalled" {
		t.Fatalf("retry: %v %+v", err, got)
	}

	// The note can be edited in any state, and dismissing hides the item from
	// the default listing.
	note := "later"
	got, err = s.PatchInbox(ctx, it.ID, InboxPatch{Note: &note, Status: &dismissed})
	if err != nil || got.Status != InboxDismissed || got.Note != "later" {
		t.Fatalf("dismiss: %v %+v", err, got)
	}
	if items, _ := s.ListInbox(ctx, InboxQuery{}); len(items) != 0 {
		t.Errorf("dismissed item listed by default: %d", len(items))
	}
	if items, _ := s.ListInbox(ctx, InboxQuery{Statuses: []InboxStatus{InboxDismissed}}); len(items) != 1 {
		t.Errorf("dismissed filter: %d", len(items))
	}
	if _, err := s.PatchInbox(ctx, it.ID, InboxPatch{Status: &retry}); !errors.Is(err, ErrConflict) {
		t.Errorf("retry of a dismissed item: %v", err)
	}
	if _, err := s.PatchInbox(ctx, it.ID, InboxPatch{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty patch: %v", err)
	}
}

func TestInboxListCountsAndDelete(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	fakeClock(s)
	a := addInbox(t, s, "https://example.com/a", "")
	addInbox(t, s, "https://example.com/b", "")
	claim(t, s, a.ID)

	counts, err := s.InboxCounts(ctx)
	if err != nil || counts[InboxPending] != 1 || counts[InboxProcessing] != 1 || counts[InboxDone] != 0 {
		t.Fatalf("counts: %v %v", err, counts)
	}
	items, _ := s.ListInbox(ctx, InboxQuery{Statuses: []InboxStatus{InboxPending}})
	if len(items) != 1 || items[0].URL != "https://example.com/b" {
		t.Errorf("pending = %+v", items)
	}
	if items, _ := s.ListInbox(ctx, InboxQuery{Limit: 1}); len(items) != 1 {
		t.Errorf("limit: %d", len(items))
	}

	if err := s.DeleteInbox(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInbox(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	// Deleted ids are not reused.
	if again := addInbox(t, s, "https://example.com/c", ""); again.ID <= a.ID+1 {
		t.Errorf("id %d reused", again.ID)
	}
}

func TestInboxItemJSON(t *testing.T) {
	s := openStore(t, nil)
	it := addInbox(t, s, "https://example.com/a", "")
	raw, err := json.Marshal(it)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	if got["id"] != "i_1" || got["status"] != "pending" || got["question"] != nil || got["claimed_at"] != nil {
		t.Errorf("json = %s", raw)
	}
	if refs, ok := got["ref_ids"].([]any); !ok || len(refs) != 0 {
		t.Errorf("ref_ids must be an empty array: %s", raw)
	}
	if refs, ok := got["existing_refs"].([]any); !ok || len(refs) != 0 {
		t.Errorf("existing_refs must be an empty array: %s", raw)
	}
}
