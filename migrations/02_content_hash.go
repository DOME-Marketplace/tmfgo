package migrations

import (
	"database/sql"
	"log/slog"

	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
)

func init() {
	repository.RegisterMigration("20261224T114500", migration_up_20261224T114500, nil)
}

func migration_up_20261224T114500(db *sql.DB) error {
	slog.Info("Adding and backfilling content_hash column on tmf_object")

	hasColumn, err := tableHasColumn(db, "tmf_object", "content_hash")
	if err != nil {
		return errl.Errorf("checking content_hash column: %w", err)
	}
	if !hasColumn {
		if _, err := db.Exec(`ALTER TABLE tmf_object ADD COLUMN "content_hash" TEXT DEFAULT ''`); err != nil {
			return errl.Errorf("adding content_hash column: %w", err)
		}
	}

	rows, err := db.Query(`SELECT id, type, json(content) FROM tmf_object WHERE content_hash IS NULL OR content_hash = ''`)
	if err != nil {
		return errl.Errorf("querying rows for content_hash backfill: %w", err)
	}

	type pendingHash struct {
		id      string
		objType string
		hash    string
	}
	var updates []pendingHash
	for rows.Next() {
		var id, objType string
		var content []byte
		if err := rows.Scan(&id, &objType, &content); err != nil {
			_ = rows.Close()
			return errl.Errorf("scanning row for content_hash backfill: %w", err)
		}
		updates = append(updates, pendingHash{
			id:      id,
			objType: objType,
			hash:    repository.ComputeContentHash(content),
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return errl.Errorf("iterating rows for content_hash backfill: %w", err)
	}
	if err := rows.Close(); err != nil {
		return errl.Errorf("closing rows for content_hash backfill: %w", err)
	}

	for _, u := range updates {
		if _, err := db.Exec(`UPDATE tmf_object SET content_hash = ? WHERE id = ? AND type = ?`, u.hash, u.id, u.objType); err != nil {
			return errl.Errorf("backfilling content_hash for id=%s type=%s: %w", u.id, u.objType, err)
		}
	}

	return nil
}

func tableHasColumn(db *sql.DB, tableName, columnName string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + tableName + `)`)
	if err != nil {
		return false, err
	}
	defer func() {
		_ = rows.Close()
	}()

	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var defaultVal sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultVal, &pk); err != nil {
			return false, err
		}
		if name == columnName {
			return true, nil
		}
	}
	return false, rows.Err()
}
