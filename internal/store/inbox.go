package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type InboxStatus string

const (
	InboxPending    InboxStatus = "pending"
	InboxProcessing InboxStatus = "processing"
	InboxNeedsInput InboxStatus = "needs_input"
	InboxDone       InboxStatus = "done"
	InboxFailed     InboxStatus = "failed"
	InboxDismissed  InboxStatus = "dismissed"
)

var inboxStatuses = []InboxStatus{InboxPending, InboxProcessing, InboxNeedsInput, InboxDone, InboxFailed, InboxDismissed}

// ClaimTimeout is how long a claim holds: a processing item claimed longer
// ago is claimable again (the agent that took it is gone).
const ClaimTimeout = 30 * time.Minute

// ErrInboxEmpty means there is no item to claim.
var ErrInboxEmpty = errors.New("inbox empty")

// InboxItem is a link the owner wants saved, waiting for an agent.
type InboxItem struct {
	ID           int64
	URL          string
	Note         string
	Status       InboxStatus
	Question     string
	Answer       string
	Message      string
	RefIDs       []int64
	ExistingRefs []RefSummary
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ClaimedAt    *time.Time
}

// MarshalJSON is the shape of docs/api.md: "i_N" and "r_N" ids, null for the
// texts and the claim time that are not set.
func (it InboxItem) MarshalJSON() ([]byte, error) {
	text := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	refIDs := make([]string, len(it.RefIDs))
	for i, id := range it.RefIDs {
		refIDs[i] = fmt.Sprintf("r_%d", id)
	}
	type existing struct {
		ID    string `json:"id"`
		Type  Type   `json:"type"`
		Title string `json:"title"`
	}
	refs := make([]existing, len(it.ExistingRefs))
	for i, r := range it.ExistingRefs {
		refs[i] = existing{fmt.Sprintf("r_%d", r.ID), r.Type, r.Title}
	}
	var claimed *string
	if it.ClaimedAt != nil {
		c := stamp(*it.ClaimedAt)
		claimed = &c
	}
	return json.Marshal(struct {
		ID           string      `json:"id"`
		URL          string      `json:"url"`
		Note         string      `json:"note"`
		Status       InboxStatus `json:"status"`
		Question     *string     `json:"question"`
		Answer       *string     `json:"answer"`
		Message      *string     `json:"message"`
		RefIDs       []string    `json:"ref_ids"`
		ExistingRefs []existing  `json:"existing_refs"`
		CreatedAt    string      `json:"created_at"`
		UpdatedAt    string      `json:"updated_at"`
		ClaimedAt    *string     `json:"claimed_at"`
	}{
		fmt.Sprintf("i_%d", it.ID), it.URL, it.Note, it.Status,
		text(it.Question), text(it.Answer), text(it.Message), refIDs, refs,
		stamp(it.CreatedAt), stamp(it.UpdatedAt), claimed,
	})
}

const inboxColumns = `id, url, note, status, question, answer, message, created_at, updated_at, claimed_at, norm_url`

// loadInbox runs a query over inbox columns and fills ref_ids and existing_refs.
func (s *Store) loadInbox(ctx context.Context, q queryer, where string, args ...any) ([]InboxItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+inboxColumns+` FROM inbox `+where, args...)
	if err != nil {
		return nil, err
	}
	var items []InboxItem
	var norms []string
	for rows.Next() {
		var (
			it               InboxItem
			created, updated int64
			claimed          sql.NullInt64
			norm             string
		)
		if err := rows.Scan(&it.ID, &it.URL, &it.Note, &it.Status, &it.Question, &it.Answer, &it.Message,
			&created, &updated, &claimed, &norm); err != nil {
			rows.Close()
			return nil, err
		}
		it.CreatedAt, it.UpdatedAt = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
		if claimed.Valid {
			t := time.Unix(claimed.Int64, 0).UTC()
			it.ClaimedAt = &t
		}
		items = append(items, it)
		norms = append(norms, norm)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	for i := range items {
		items[i].RefIDs = []int64{}
		refRows, err := q.QueryContext(ctx, `
SELECT ref_id FROM inbox_refs WHERE inbox_id = ? AND ref_id IN (SELECT id FROM refs) ORDER BY ref_id`, items[i].ID)
		if err != nil {
			return nil, err
		}
		for refRows.Next() {
			var id int64
			if err := refRows.Scan(&id); err != nil {
				refRows.Close()
				return nil, err
			}
			items[i].RefIDs = append(items[i].RefIDs, id)
		}
		if err := closeRows(refRows); err != nil {
			return nil, err
		}
		if items[i].ExistingRefs, err = refsWithSource(ctx, q, norms[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *Store) inboxItem(ctx context.Context, q queryer, id int64) (*InboxItem, error) {
	items, err := s.loadInbox(ctx, q, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return &items[0], nil
}

func (s *Store) GetInbox(ctx context.Context, id int64) (*InboxItem, error) {
	return s.inboxItem(ctx, s.db, id)
}

// AddInbox queues a link. A url that is already saved is still queued;
// ExistingRefs tells the agent that processes it.
func (s *Store) AddInbox(ctx context.Context, rawURL, note string) (*InboxItem, error) {
	rawURL = strings.TrimSpace(rawURL)
	norm, err := normalizeSourceURL(rawURL)
	if err != nil {
		return nil, invalid("url must be an http(s) URL")
	}
	now := s.now().Unix()
	res, err := s.db.ExecContext(ctx, `
INSERT INTO inbox(url, norm_url, note, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		rawURL, norm, strings.TrimSpace(note), InboxPending, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetInbox(ctx, id)
}

// InboxQuery selects items. Without Statuses every status except dismissed is
// listed. Items come oldest first, newest first when Newest is set.
type InboxQuery struct {
	Statuses []InboxStatus
	Limit    int
	Newest   bool
}

func (s *Store) ListInbox(ctx context.Context, q InboxQuery) ([]InboxItem, error) {
	where, args := `WHERE status != ?`, []any{InboxDismissed}
	if len(q.Statuses) > 0 {
		marks := make([]string, len(q.Statuses))
		args = args[:0]
		for i, st := range q.Statuses {
			if !validInboxStatus(st) {
				return nil, invalid("unknown inbox status %q", st)
			}
			marks[i] = "?"
			args = append(args, st)
		}
		where = `WHERE status IN (` + strings.Join(marks, ",") + `)`
	}
	order := ` ORDER BY id`
	if q.Newest {
		order += ` DESC`
	}
	if q.Limit > 0 {
		order += fmt.Sprintf(` LIMIT %d`, q.Limit)
	}
	items, err := s.loadInbox(ctx, s.db, where+order, args...)
	if items == nil {
		items = []InboxItem{}
	}
	return items, err
}

func validInboxStatus(st InboxStatus) bool {
	for _, v := range inboxStatuses {
		if v == st {
			return true
		}
	}
	return false
}

// InboxCounts returns the number of items per status, every status present.
func (s *Store) InboxCounts(ctx context.Context) (map[InboxStatus]int, error) {
	counts := map[InboxStatus]int{}
	for _, st := range inboxStatuses {
		counts[st] = 0
	}
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM inbox GROUP BY status`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st InboxStatus
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return nil, err
		}
		counts[st] = n
	}
	return counts, closeRows(rows)
}

// ClaimInbox sets an item to processing and returns it: the item with the
// given id (not 0), or the oldest claimable one. An item is claimable when it
// is pending, or processing with a claim older than ClaimTimeout.
func (s *Store) ClaimInbox(ctx context.Context, id int64) (*InboxItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	now := s.now()
	stale := now.Add(-ClaimTimeout).Unix()
	claimable := `(status = 'pending' OR (status = 'processing' AND claimed_at <= ?))`
	if id == 0 {
		err = tx.QueryRowContext(ctx, `SELECT id FROM inbox WHERE `+claimable+` ORDER BY id LIMIT 1`, stale).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInboxEmpty
		}
		if err != nil {
			return nil, err
		}
	}
	res, err := tx.ExecContext(ctx, `
UPDATE inbox SET status = 'processing', claimed_at = ?, updated_at = ? WHERE id = ? AND `+claimable,
		now.Unix(), now.Unix(), id, stale)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		item, err := s.inboxItem(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: i_%d is %s", ErrConflict, id, item.Status)
	}
	item, err := s.inboxItem(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return item, tx.Commit()
}

// InboxResolution is how an agent ends its work on a claimed item.
type InboxResolution struct {
	Status   InboxStatus // done, needs_input or failed
	RefIDs   []int64
	Question string
	Message  string
}

// ResolveInbox ends the claim: done needs existing RefIDs or a Message,
// needs_input needs a Question, failed needs a Message.
func (s *Store) ResolveInbox(ctx context.Context, id int64, r InboxResolution) (*InboxItem, error) {
	r.Question, r.Message = strings.TrimSpace(r.Question), strings.TrimSpace(r.Message)
	switch r.Status {
	case InboxDone:
		if len(r.RefIDs) == 0 && r.Message == "" {
			return nil, invalid("done needs ref_ids, or a message such as \"already saved as r_12\"")
		}
	case InboxNeedsInput:
		if r.Question == "" {
			return nil, invalid("needs_input needs a question for the owner")
		}
	case InboxFailed:
		if r.Message == "" {
			return nil, invalid("failed needs a message saying why")
		}
	default:
		return nil, invalid("status must be done, needs_input or failed")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	item, err := s.inboxItem(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if item.Status != InboxProcessing {
		return nil, fmt.Errorf("%w: i_%d is %s, claim it first", ErrConflict, id, item.Status)
	}
	for _, refID := range r.RefIDs {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM refs WHERE id = ?`, refID).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, invalid("no reference r_%d", refID)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO inbox_refs(inbox_id, ref_id) VALUES (?, ?)`, id, refID); err != nil {
			return nil, err
		}
	}
	question, answer := item.Question, item.Answer
	if r.Status == InboxNeedsInput {
		question, answer = r.Question, ""
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE inbox SET status = ?, question = ?, answer = ?, message = ?, updated_at = ? WHERE id = ?`,
		r.Status, question, answer, r.Message, s.now().Unix(), id); err != nil {
		return nil, err
	}
	out, err := s.inboxItem(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// InboxPatch is what the owner can change: the note at any time, an answer to
// a needs_input item (it becomes pending), a retry of a failed item, or
// dismissing an item.
type InboxPatch struct {
	Note   *string
	Answer *string
	Status *InboxStatus // pending (retry) or dismissed
}

func (s *Store) PatchInbox(ctx context.Context, id int64, p InboxPatch) (*InboxItem, error) {
	if p.Note == nil && p.Answer == nil && p.Status == nil {
		return nil, invalid("nothing to change")
	}
	if p.Status != nil && *p.Status != InboxPending && *p.Status != InboxDismissed {
		return nil, invalid("status can be set to pending or dismissed")
	}
	if p.Answer != nil && strings.TrimSpace(*p.Answer) == "" {
		return nil, invalid("answer is empty")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	item, err := s.inboxItem(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	status, note, answer := item.Status, item.Note, item.Answer
	if p.Note != nil {
		note = strings.TrimSpace(*p.Note)
	}
	if p.Answer != nil {
		if item.Status != InboxNeedsInput {
			return nil, fmt.Errorf("%w: i_%d is %s, it has no question to answer", ErrConflict, id, item.Status)
		}
		answer, status = strings.TrimSpace(*p.Answer), InboxPending
	}
	if p.Status != nil {
		switch {
		case *p.Status == InboxPending && item.Status == InboxFailed && p.Answer == nil:
			status = InboxPending
		case *p.Status == InboxPending && p.Answer != nil && status == InboxPending:
			// answering already sets pending
		case *p.Status == InboxDismissed && item.Status != InboxDismissed:
			status = InboxDismissed
		default:
			return nil, fmt.Errorf("%w: i_%d is %s, it cannot become %s", ErrConflict, id, item.Status, *p.Status)
		}
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE inbox SET note = ?, answer = ?, status = ?, updated_at = ? WHERE id = ?`,
		note, answer, status, s.now().Unix(), id); err != nil {
		return nil, err
	}
	out, err := s.inboxItem(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s *Store) DeleteInbox(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM inbox WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
