package store

import (
	"context"
	"database/sql"
	"fmt"
)

// prepare brings the database to the current layout: a version-0 database
// that already has tables is a v1 database and is migrated; the schema is then
// created for whatever is missing.
func prepare(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var version int
	if err := conn.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version < schemaVersion {
		var legacy int
		err := conn.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'refs'`).Scan(&legacy)
		if err != nil {
			return err
		}
		if legacy > 0 {
			if err := migrateV1(ctx, conn); err != nil {
				return fmt.Errorf("migrate database: %w", err)
			}
		}
	}
	if _, err := conn.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if version < schemaVersion {
		if _, err := conn.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
			return err
		}
	}
	return nil
}

// migrateV1 rebuilds sources, refs, assets and the FTS table of a v1 database
// in one transaction: every id is kept, AUTOINCREMENT sequences start at the
// largest id, the stored text, tags and embeddings are copied as they are, and
// asset files are not touched.
//
// The tables are renamed aside and rebuilt from `schema`. Foreign keys are off
// for the swap (dropping a parent table would cascade into its children) and
// legacy_alter_table keeps the rename from rewriting the REFERENCES clauses of
// the tables that stay.
func migrateV1(ctx context.Context, conn *sql.Conn) error {
	for _, p := range []string{"foreign_keys = OFF", "legacy_alter_table = ON"} {
		if _, err := conn.ExecContext(ctx, "PRAGMA "+p); err != nil {
			return err
		}
	}
	defer func() {
		for _, p := range []string{"legacy_alter_table = OFF", "foreign_keys = ON"} {
			conn.ExecContext(ctx, "PRAGMA "+p)
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	step := func(stmt string) error {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("%.60s: %w", stmt, err)
		}
		return nil
	}
	for _, stmt := range []string{
		`DROP INDEX IF EXISTS assets_ref`,
		`ALTER TABLE sources RENAME TO sources_v1`,
		`ALTER TABLE refs RENAME TO refs_v1`,
		`ALTER TABLE assets RENAME TO assets_v1`,
		`ALTER TABLE refs_fts RENAME TO refs_fts_v1`,
		schema,
	} {
		if err := step(stmt); err != nil {
			return err
		}
	}
	if err := copySourcesV1(ctx, tx); err != nil {
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO refs(id, type, title, description, behavior, source_id, locator, embedding, created_at)
		   SELECT id, type, title, description, behavior, source_id, locator, embedding, created_at FROM refs_v1`,
		`INSERT INTO assets(id, ref_id, kind, role, viewport, caption, mime, size)
		   SELECT id, ref_id, kind, role, viewport, caption, mime, size FROM assets_v1`,
		`INSERT INTO refs_fts(rowid, title, description, behavior, tags)
		   SELECT rowid, title, description, behavior, tags FROM refs_fts_v1`,
		`DROP TABLE sources_v1`,
		`DROP TABLE refs_v1`,
		`DROP TABLE assets_v1`,
		`DROP TABLE refs_fts_v1`,
	} {
		if err := step(stmt); err != nil {
			return err
		}
	}

	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	broken := rows.Next()
	rows.Close()
	if broken {
		return fmt.Errorf("foreign key check failed after the migration")
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// copySourcesV1 copies the sources and fills the normalized URL column, which
// needs Go code and so cannot be an INSERT ... SELECT.
func copySourcesV1(ctx context.Context, tx *sql.Tx) error {
	type row struct {
		id, added        int64
		url, kind, title string
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, url, kind, title, added_at FROM sources_v1`)
	if err != nil {
		return err
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.url, &r.kind, &r.title, &r.added); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	if err := closeRows(rows); err != nil {
		return err
	}
	for _, r := range all {
		norm, err := normalizeSourceURL(r.url)
		if err != nil {
			norm = r.url
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sources(id, url, norm_url, kind, title, added_at) VALUES (?,?,?,?,?,?)`,
			r.id, r.url, norm, r.kind, r.title, r.added); err != nil {
			return err
		}
	}
	return nil
}
