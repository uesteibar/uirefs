package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// oldSchema is the v1 schema: integer primary keys without AUTOINCREMENT.
const oldSchema = `
CREATE TABLE sources (
  id INTEGER PRIMARY KEY,
  url TEXT NOT NULL UNIQUE,
  kind TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  added_at INTEGER NOT NULL
);
CREATE TABLE refs (
  id INTEGER PRIMARY KEY,
  type TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  behavior TEXT NOT NULL DEFAULT '',
  source_id INTEGER REFERENCES sources(id),
  locator TEXT NOT NULL DEFAULT '',
  embedding BLOB,
  created_at INTEGER NOT NULL
);
CREATE TABLE ref_tags (
  ref_id INTEGER NOT NULL REFERENCES refs(id) ON DELETE CASCADE,
  tag TEXT NOT NULL,
  PRIMARY KEY (ref_id, tag)
);
CREATE INDEX ref_tags_tag ON ref_tags(tag);
CREATE TABLE assets (
  id INTEGER PRIMARY KEY,
  ref_id INTEGER NOT NULL REFERENCES refs(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  role TEXT NOT NULL,
  viewport TEXT NOT NULL DEFAULT '',
  caption TEXT NOT NULL DEFAULT '',
  mime TEXT NOT NULL,
  size INTEGER NOT NULL
);
CREATE INDEX assets_ref ON assets(ref_id);
CREATE VIRTUAL TABLE refs_fts USING fts5(title, description, behavior, tags, tokenize='porter unicode61');
`

// writeOldDatabase builds a data dir as v1 left it: ids 1, 2 and 5 (3 and 4
// were deleted), a source shared by two references, tags, assets, a stored
// embedding and FTS rows.
func writeOldDatabase(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, assetsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, dbFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		oldSchema,
		`INSERT INTO sources(id, url, kind, title, added_at) VALUES
		  (1, 'https://twitter.com/ada/status/10?s=20', 'tweet', 'Peel', 100),
		  (2, 'https://example.com/ui/', 'web', 'UI', 200)`,
		`INSERT INTO refs(id, type, title, description, behavior, source_id, locator, embedding, created_at) VALUES
		  (1, 'animation', 'Sticker peel', 'A sticker peels away', 'peels from the corner', 1, '', x'0000803f', 100),
		  (2, 'component', 'Pricing toggle', 'Annual toggle', 'knob slides', 2, '#pricing', NULL, 200),
		  (5, 'component', 'Pricing card', 'Card with badge', 'badge pulses', 2, '', NULL, 300)`,
		`INSERT INTO ref_tags(ref_id, tag) VALUES (1,'click'),(1,'sticker'),(2,'toggle'),(5,'pricing')`,
		`INSERT INTO assets(id, ref_id, kind, role, viewport, caption, mime, size) VALUES
		  (7, 1, 'image', 'primary', '1440x900', 'Peel', 'image/png', 4),
		  (9, 5, 'demo', 'primary', '', '', 'text/html', 5)`,
		`INSERT INTO refs_fts(rowid, title, description, behavior, tags) VALUES
		  (1, 'Sticker peel', 'A sticker peels away', 'peels from the corner', 'click sticker'),
		  (2, 'Pricing toggle', 'Annual toggle', 'knob slides', 'toggle'),
		  (5, 'Pricing card', 'Card with badge', 'badge pulses', 'pricing')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("fixture: %v\n%s", err, s)
		}
	}
}

func scalar[T any](t *testing.T, s *Store, q string, args ...any) T {
	t.Helper()
	var v T
	if err := s.db.QueryRow(q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

func TestIDsAreNeverReused(t *testing.T) {
	s := openStore(t, nil)
	ctx := context.Background()
	in := NewReference{Type: TypeComponent, Title: "T", Description: "D",
		SourceURL: "https://example.com/a", Assets: []AssetInput{img(png1x1...)}}

	first := add(t, s, in)
	newest := add(t, s, NewReference{Type: TypeComponent, Title: "T2", Description: "D",
		SourceURL: "https://example.com/b", Assets: []AssetInput{img(png1x1...)}})
	oldAsset, oldSource := newest.Assets[0].ID, newest.Source.ID
	if err := s.Delete(ctx, newest.ID); err != nil {
		t.Fatal(err)
	}

	again := add(t, s, NewReference{Type: TypeComponent, Title: "T3", Description: "D",
		SourceURL: "https://example.com/c", Assets: []AssetInput{img(png1x1...)}})
	if again.ID <= newest.ID || again.ID <= first.ID {
		t.Errorf("new reference id %d must be greater than the deleted %d", again.ID, newest.ID)
	}
	if again.Assets[0].ID <= oldAsset {
		t.Errorf("new asset id %d must be greater than the deleted %d", again.Assets[0].ID, oldAsset)
	}
	if again.Source.ID <= oldSource {
		t.Errorf("new source id %d must be greater than the deleted %d", again.Source.ID, oldSource)
	}
}

func TestMigrationOfAV1Database(t *testing.T) {
	dir := t.TempDir()
	writeOldDatabase(t, dir)

	s, err := Open(dir, nil)
	if err != nil {
		t.Fatalf("open old database: %v", err)
	}
	defer s.Close()
	ctx := context.Background()

	if v := scalar[int](t, s, `PRAGMA user_version`); v != schemaVersion {
		t.Errorf("user_version = %d, want %d", v, schemaVersion)
	}

	// Ids, tags, assets and the embedding survive.
	for _, id := range []int64{1, 2, 5} {
		if _, err := s.Get(ctx, id); err != nil {
			t.Fatalf("get %d: %v", id, err)
		}
	}
	r1, _ := s.Get(ctx, 1)
	if len(r1.Tags) != 2 || r1.Tags[0] != "click" || r1.Source == nil || r1.Source.ID != 1 {
		t.Errorf("ref 1 = %+v", r1)
	}
	if len(r1.Assets) != 1 || r1.Assets[0].ID != 7 || r1.Assets[0].Viewport != "1440x900" {
		t.Errorf("ref 1 assets = %+v", r1.Assets)
	}
	if got := scalar[[]byte](t, s, `SELECT embedding FROM refs WHERE id = 1`); len(got) != 4 {
		t.Errorf("embedding lost: %v", got)
	}

	// Search answers the same as before the migration.
	hits, total, err := s.Search(ctx, SearchQuery{Q: "pricing"})
	if err != nil || total != 2 || len(hits) != 2 {
		t.Fatalf("search pricing: %v total=%d", err, total)
	}
	if hits, _, _ := s.Search(ctx, SearchQuery{Q: "sticker peel"}); len(hits) != 1 || hits[0].Ref.ID != 1 {
		t.Errorf("search sticker: %v", hitTitles(hits))
	}

	// The sequences hold the old maxima, so a deleted newest id is not reused.
	for table, want := range map[string]int64{"refs": 5, "assets": 9, "sources": 2} {
		if got := scalar[int64](t, s, `SELECT seq FROM sqlite_sequence WHERE name = ?`, table); got != want {
			t.Errorf("sqlite_sequence %s = %d, want %d", table, got, want)
		}
	}
	next := add(t, s, NewReference{Type: TypeComponent, Title: "New", Description: "D"})
	if next.ID != 6 {
		t.Fatalf("next id = %d, want 6", next.ID)
	}
	if err := s.Delete(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if again := add(t, s, NewReference{Type: TypeComponent, Title: "Newer", Description: "D"}); again.ID != 7 {
		t.Errorf("id after delete = %d, want 7", again.ID)
	}

	// Open runs the migration once: reopening changes nothing.
	s.Close()
	s2, err := Open(dir, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	if n := scalar[int](t, s2, `SELECT COUNT(*) FROM refs`); n != 4 {
		t.Errorf("refs after reopen = %d, want 4", n)
	}
}
