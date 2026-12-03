package igi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	Root   string
	Graph  *Graph
	Ledger []byte
	DB     *sql.DB
	lock   *os.File
}

func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("expected exactly one JSON object")
	}
	return nil
}

func findRoot(cwd string) (string, error) {
	root, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	for {
		if info, err := os.Stat(filepath.Join(root, ".igi")); err == nil && info.IsDir() {
			return root, nil
		}
		parent := filepath.Dir(root)
		if parent == root {
			return "", fmt.Errorf("no .igi directory found; run igi init")
		}
		root = parent
	}
}

func openStore(root string) (*Store, error) {
	return openStoreMode(root, false)
}
func openStoreMode(root string, create bool) (*Store, error) {
	// ponytail: one project lock serializes reads and writes; use shared read
	// locks only if concurrent read throughput becomes a measured constraint.
	f, err := os.OpenFile(filepath.Join(root, ".igi", ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		err = tryLock(f)
		if err == nil {
			break
		}
		if !lockBusy(err) || time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("lock .igi: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	s := &Store{Root: root, lock: f}
	s.Ledger, err = os.ReadFile(filepath.Join(root, ".igi", "ledger.jsonl"))
	if create && errors.Is(err, os.ErrNotExist) {
		err = atomicWrite(filepath.Join(root, ".igi", "ledger.jsonl"), []byte{}, 0644)
		s.Ledger = []byte{}
	}
	if err == nil {
		s.Graph, err = decodeLedger(s.Ledger)
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}
func (s *Store) Close() {
	if s.DB != nil {
		s.DB.Close()
	}
	if s.lock != nil {
		unlock(s.lock)
		s.lock.Close()
	}
}

// The ledger is the commit point. A cache interrupted at any stage is rebuilt
// on the next command; validation never opens or modifies the cache.
func (s *Store) commit() error {
	b, err := s.Graph.encode()
	if err != nil {
		return err
	}
	if err := s.ensureCache(); err != nil {
		return err
	}
	if err := s.rebuild(b); err != nil {
		return err
	}
	if err := atomicWrite(filepath.Join(s.Root, ".igi", "ledger.jsonl"), b, 0644); err != nil {
		// Restore the old derived state when publication fails.
		old := s.Graph
		s.Graph, _ = decodeLedger(s.Ledger)
		restoreErr := s.rebuild(s.Ledger)
		s.Graph = old
		return errors.Join(err, restoreErr)
	}
	s.Ledger = b
	return nil
}

func atomicWrite(name string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".igi-tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), name)
}

const schema = `
CREATE TABLE meta(key TEXT PRIMARY KEY,value TEXT NOT NULL);
CREATE TABLE nodes(id TEXT PRIMARY KEY,kind TEXT NOT NULL CHECK(kind IN ('knowledge','decision','task','file','contract')),title TEXT NOT NULL,body TEXT NOT NULL DEFAULT '',status TEXT NOT NULL DEFAULT 'active',priority INTEGER NOT NULL DEFAULT 2,pinned INTEGER NOT NULL DEFAULT 0,meta_json TEXT NOT NULL DEFAULT '{}',created_at TEXT NOT NULL,updated_at TEXT NOT NULL);
CREATE TABLE edges(src_id TEXT NOT NULL,dst_id TEXT NOT NULL,rel TEXT NOT NULL,created_at TEXT NOT NULL,PRIMARY KEY(src_id,dst_id,rel));
CREATE INDEX idx_edges_dst ON edges(dst_id,rel);
CREATE TABLE tags(node_id TEXT NOT NULL,tag TEXT NOT NULL,PRIMARY KEY(node_id,tag));
CREATE INDEX idx_tags_tag ON tags(tag);
CREATE TABLE attempts(id INTEGER PRIMARY KEY AUTOINCREMENT,task_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,tried TEXT NOT NULL,outcome TEXT NOT NULL,file_path TEXT NOT NULL DEFAULT '',code_hash TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL);
CREATE INDEX idx_attempts_task ON attempts(task_id);
CREATE VIRTUAL TABLE search_fts USING fts5(node_id UNINDEXED,kind UNINDEXED,title,body,extra,tokenize='porter unicode61');
`

func (s *Store) connect() error {
	db, err := sql.Open("sqlite", filepath.Join(s.Root, ".igi", "cache.db"))
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	s.DB = db
	_, err = db.Exec("PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL;")
	return err
}
func (s *Store) ensureCache() error {
	if s.DB != nil {
		return nil
	}
	err := s.connect()
	if err != nil {
		s.DB.Close()
		s.DB = nil
		// Only discard an invalid database, never hide permissions or I/O errors.
		if !strings.Contains(err.Error(), "not a database") && !strings.Contains(err.Error(), "malformed") {
			return err
		}
		if err := os.Remove(filepath.Join(s.Root, ".igi", "cache.db")); err != nil {
			return err
		}
		if err := s.connect(); err != nil {
			return err
		}
	}
	var sum string
	err = s.DB.QueryRow("SELECT value FROM meta WHERE key='ledger_sha256'").Scan(&sum)
	if err == nil && sum == hash(s.Ledger) {
		return nil
	}
	current := s.Graph
	s.Graph, err = decodeLedger(s.Ledger)
	if err != nil {
		s.Graph = current
		return err
	}
	err = s.rebuild(s.Ledger)
	s.Graph = current
	return err
}

func (s *Store) rebuild(ledger []byte) error {
	// ponytail: rebuild the disposable index per batch; incremental updates
	// become worthwhile only when ledger size makes full rebuilds expensive.
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec("DROP TABLE IF EXISTS attempts; DROP TABLE IF EXISTS tags; DROP TABLE IF EXISTS edges; DROP TABLE IF EXISTS nodes; DROP TABLE IF EXISTS search_fts; DROP TABLE IF EXISTS meta;" + schema)
	if err != nil {
		return err
	}
	for _, n := range s.Graph.sortedNodes() {
		meta, err := json.Marshal(n.Meta)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO nodes VALUES(?,?,?,?,?,?,?,?,?,?)", n.ID, n.Kind, n.Title, n.Body, n.Status, n.Priority, n.Pinned, string(meta), n.CreatedAt, n.UpdatedAt); err != nil {
			return err
		}
		for _, tag := range n.Tags {
			if _, err := tx.Exec("INSERT INTO tags VALUES(?,?)", n.ID, tag); err != nil {
				return err
			}
		}
		extra := []string{strings.Join(n.Tags, " ")}
		for _, key := range []string{"exports", "aliases", "is", "not"} {
			switch v := n.Meta[key].(type) {
			case string:
				extra = append(extra, v)
			case []any:
				for _, s := range v {
					extra = append(extra, s.(string))
				}
			}
		}
		if _, err := tx.Exec("INSERT INTO search_fts VALUES(?,?,?,?,?)", n.ID, n.Kind, n.Title, n.Body, strings.Join(extra, " ")); err != nil {
			return err
		}
	}
	for _, e := range s.Graph.sortedEdges() {
		if _, err := tx.Exec("INSERT INTO edges VALUES(?,?,?,?)", e.Src, e.Dst, e.Rel, e.CreatedAt); err != nil {
			return err
		}
	}
	for _, a := range s.Graph.sortedAttempts() {
		if _, err := tx.Exec("INSERT INTO attempts VALUES(?,?,?,?,?,?,?)", a.ID, a.Task, a.Tried, a.Outcome, a.File, a.CodeHash, a.CreatedAt); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT INTO meta VALUES('ledger_sha256',?)", hash(ledger)); err != nil {
		return err
	}
	return tx.Commit()
}
