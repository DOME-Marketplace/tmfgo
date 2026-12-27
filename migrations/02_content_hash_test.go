package migrations

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	_ "github.com/mattn/go-sqlite3"
)

func TestMigration_ContentHash(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old_schema.db")
	db, err := sql.Open("sqlite3", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	defer func() { _ = db.Close() }()

	_, err = db.Exec(`CREATE TABLE tmf_object (
		"id" TEXT NOT NULL,
		"type" TEXT NOT NULL,
		"version" TEXT DEFAULT '',
		"api_version" TEXT DEFAULT '',
		"seller" TEXT DEFAULT '',
		"seller_operator" TEXT DEFAULT '',
		"buyer" TEXT DEFAULT '',
		"buyer_operator" TEXT DEFAULT '',
		"last_update" TEXT DEFAULT '',
		"content" BLOB NOT NULL,
		"random" INTEGER DEFAULT 0,
		"created_at" INTEGER,
		"updated_at" INTEGER,
		PRIMARY KEY ("id", "type")
	);`)
	if err != nil {
		t.Fatalf("create old tmf_object: %v", err)
	}

	_, err = db.Exec(`CREATE TABLE migrations (version TEXT NOT NULL, created_at INTEGER);`)
	if err != nil {
		t.Fatalf("create migrations table: %v", err)
	}
	_, err = db.Exec(`INSERT INTO migrations (version, created_at) VALUES ('20260425T192500', 1);`)
	if err != nil {
		t.Fatalf("seed migrations table: %v", err)
	}

	content1 := []byte(`{"b": 2, "a": 1}`)
	content2 := []byte(`{"id":"org-2","name":"Acme"}`)
	if _, err := db.Exec(
		`INSERT INTO tmf_object (id, type, content, created_at, updated_at) VALUES (?, ?, jsonb(?), 100, 100), (?, ?, jsonb(?), 100, 100)`,
		"obj-1", "productOffering", content1,
		"org-2", "organization", content2,
	); err != nil {
		t.Fatalf("insert rows: %v", err)
	}

	if err := repository.RunMigrationsUp(db); err != nil {
		t.Fatalf("RunMigrationsUp failed: %v", err)
	}

	for id, tc := range map[string]struct {
		objType string
		content []byte
	}{
		"obj-1": {objType: "productOffering", content: content1},
		"org-2": {objType: "organization", content: content2},
	} {
		var gotHash string
		if err := db.QueryRow(`SELECT content_hash FROM tmf_object WHERE id = ? AND type = ?`, id, tc.objType).Scan(&gotHash); err != nil {
			t.Fatalf("query hash for %s: %v", id, err)
		}
		wantHash := repository.ComputeContentHash(tc.content)
		if gotHash != wantHash {
			t.Errorf("content_hash for %s = %q, want %q", id, gotHash, wantHash)
		}
	}

	// Re-running migrations should be a safe no-op.
	if err := repository.RunMigrationsUp(db); err != nil {
		t.Fatalf("second RunMigrationsUp failed: %v", err)
	}
}
