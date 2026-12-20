package igotit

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
	Root         string
	resolvedRoot string
	Graph        *Graph
	Ledger       []byte
	DB           *sql.DB
	lock         *os.File
	exclusive    bool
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
		if info, err := os.Stat(filepath.Join(root, ".igotit")); err == nil && info.IsDir() {
			return root, nil
		}
		parent := filepath.Dir(root)
		if parent == root {
			return "", fmt.Errorf("no .igotit directory found; run igotit init")
		}
		root = parent
	}
}

func acquireLock(f *os.File, exclusive bool) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		var err error
		if exclusive {
			err = tryLock(f)
		} else {
			err = tryLockShared(f)
		}
		if err == nil {
			return nil
		}
		if !lockBusy(err) || time.Now().After(deadline) {
			return fmt.Errorf("lock .igotit: %w", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func openStore(root string) (*Store, error) {
	return openStoreMode(root, false, true)
}
func openStoreRead(root string) (*Store, error) {
	return openStoreMode(root, false, false)
}
func openStoreMode(root string, create, exclusive bool) (*Store, error) {
	f, err := os.OpenFile(filepath.Join(root, ".igotit", ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := acquireLock(f, exclusive); err != nil {
		f.Close()
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolved = root
	}
	s := &Store{Root: root, resolvedRoot: resolved, lock: f, exclusive: exclusive}
	s.Ledger, err = os.ReadFile(filepath.Join(root, ".igotit", "ledger.jsonl"))
	if create && errors.Is(err, os.ErrNotExist) {
		err = atomicWrite(filepath.Join(root, ".igotit", "ledger.jsonl"), []byte{}, 0644)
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
func (s *Store) upgradeExclusive() error {
	if s.exclusive {
		return nil
	}
	if s.DB != nil {
		s.DB.Close()
		s.DB = nil
	}
	unlock(s.lock)
	if err := acquireLock(s.lock, true); err != nil {
		return err
	}
	s.exclusive = true
	b, err := os.ReadFile(filepath.Join(s.Root, ".igotit", "ledger.jsonl"))
	if err != nil {
		return err
	}
	g, err := decodeLedger(b)
	if err != nil {
		return err
	}
	s.Ledger = b
	s.Graph = g
	return nil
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
	if err := s.openDB(); err != nil {
		return err
	}
	if err := s.rebuild(b); err != nil {
		return err
	}
	if err := atomicWrite(filepath.Join(s.Root, ".igotit", "ledger.jsonl"), b, 0644); err != nil {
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
	f, err := os.CreateTemp(filepath.Dir(name), ".igotit-tmp-*")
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
	var renameErr error
	for range 5 {
		renameErr = os.Rename(f.Name(), name)
		if renameErr == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return renameErr
}

const schema = `
CREATE TABLE meta(key TEXT PRIMARY KEY,value TEXT NOT NULL);
CREATE TABLE nodes(id TEXT PRIMARY KEY,kind TEXT NOT NULL CHECK(kind IN ('knowledge','decision','task','file','contract')),title TEXT NOT NULL,body TEXT NOT NULL DEFAULT '',status TEXT NOT NULL DEFAULT 'active',priority INTEGER NOT NULL DEFAULT 2,pinned INTEGER NOT NULL DEFAULT 0,meta_json TEXT NOT NULL DEFAULT '{}',created_at TEXT NOT NULL,updated_at TEXT NOT NULL);
CREATE TABLE edges(src_id TEXT NOT NULL,dst_id TEXT NOT NULL,rel TEXT NOT NULL,created_at TEXT NOT NULL,PRIMARY KEY(src_id,dst_id,rel));
CREATE INDEX idx_edges_dst ON edges(dst_id,rel);
CREATE TABLE tags(node_id TEXT NOT NULL,tag TEXT NOT NULL,PRIMARY KEY(node_id,tag));
CREATE INDEX idx_tags_tag ON tags(tag);
CREATE TABLE attempts(id INTEGER PRIMARY KEY AUTOINCREMENT,task_id TEXT NOT NULL,tried TEXT NOT NULL,outcome TEXT NOT NULL,file_path TEXT NOT NULL DEFAULT '',code_hash TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL);
CREATE INDEX idx_attempts_task ON attempts(task_id);
CREATE VIRTUAL TABLE search_fts USING fts5(node_id UNINDEXED,kind UNINDEXED,title,body,extra,tokenize='porter unicode61');
`

func (s *Store) connect() error {
	dsn := filepath.Join(s.Root, ".igotit", "cache.db") + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	s.DB = db
	if s.exclusive {
		_, err = db.Exec("PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA synchronous = NORMAL;")
	} else {
		_, err = db.Exec("PRAGMA busy_timeout = 5000; PRAGMA query_only = ON;")
	}
	return err
}
func (s *Store) openDB() error {
	if s.DB != nil {
		return nil
	}
	if !s.exclusive {
		if _, statErr := os.Stat(filepath.Join(s.Root, ".igotit", "cache.db")); errors.Is(statErr, os.ErrNotExist) {
			if upErr := s.upgradeExclusive(); upErr != nil {
				return upErr
			}
		}
	}
	err := s.connect()
	if err != nil {
		s.DB.Close()
		s.DB = nil
		// Only discard an invalid database, never hide permissions or I/O errors.
		if !strings.Contains(err.Error(), "not a database") && !strings.Contains(err.Error(), "malformed") {
			return err
		}
		if !s.exclusive {
			if upErr := s.upgradeExclusive(); upErr != nil {
				return upErr
			}
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			p := filepath.Join(s.Root, ".igotit", "cache.db"+suffix)
			if rmErr := os.Remove(p); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return rmErr
			}
		}
		if err := s.connect(); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) ensureCache() error {
	if err := s.openDB(); err != nil {
		return err
	}
	var sum string
	err := s.DB.QueryRow("SELECT value FROM meta WHERE key='ledger_sha256'").Scan(&sum)
	if err == nil && sum == hash(s.Ledger) {
		return nil
	}
	// Cache is missing or stale: upgrade to exclusive lock before rebuilding so
	// concurrent readers never race on cache.db.
	if !s.exclusive {
		if err := s.upgradeExclusive(); err != nil {
			return err
		}
		if err := s.openDB(); err != nil {
			return err
		}
		err = s.DB.QueryRow("SELECT value FROM meta WHERE key='ledger_sha256'").Scan(&sum)
		if err == nil && sum == hash(s.Ledger) {
			return nil
		}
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
	// Rebuild the disposable index per batch; incremental updates become
	// worthwhile only when ledger size makes full rebuilds expensive.
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec("DROP TABLE IF EXISTS attempts; DROP TABLE IF EXISTS tags; DROP TABLE IF EXISTS edges; DROP TABLE IF EXISTS nodes; DROP TABLE IF EXISTS search_fts; DROP TABLE IF EXISTS meta;" + schema)
	if err != nil {
		return err
	}
	stmtNode, err := tx.Prepare("INSERT INTO nodes VALUES(?,?,?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmtNode.Close()
	stmtTag, err := tx.Prepare("INSERT INTO tags VALUES(?,?)")
	if err != nil {
		return err
	}
	defer stmtTag.Close()
	stmtFTS, err := tx.Prepare("INSERT INTO search_fts VALUES(?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmtFTS.Close()
	stmtEdge, err := tx.Prepare("INSERT INTO edges VALUES(?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmtEdge.Close()
	stmtAttempt, err := tx.Prepare("INSERT INTO attempts VALUES(?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmtAttempt.Close()

	attemptsByTask := map[string][]*Attempt{}
	sortedAttempts := s.Graph.sortedAttempts()
	for _, a := range sortedAttempts {
		attemptsByTask[a.Task] = append(attemptsByTask[a.Task], a)
	}
	for _, n := range s.Graph.sortedNodes() {
		meta, err := json.Marshal(n.Meta)
		if err != nil {
			return err
		}
		if _, err = stmtNode.Exec(n.ID, n.Kind, n.Title, n.Body, n.Status, n.Priority, n.Pinned, string(meta), n.CreatedAt, n.UpdatedAt); err != nil {
			return err
		}
		for _, tag := range n.Tags {
			if _, err := stmtTag.Exec(n.ID, tag); err != nil {
				return err
			}
		}
		extra := []string{n.ID, strings.Join(n.Tags, " ")}
		for _, key := range []string{"exports", "aliases", "scopes", "is", "not", "reason"} {
			switch v := n.Meta[key].(type) {
			case string:
				extra = append(extra, v)
			case []any:
				for _, s := range v {
					extra = append(extra, s.(string))
				}
			}
		}
		for _, a := range attemptsByTask[n.ID] {
			extra = append(extra, a.Tried, a.Outcome)
		}
		if _, err := stmtFTS.Exec(n.ID, n.Kind, n.Title, n.Body, strings.Join(extra, " ")); err != nil {
			return err
		}
	}
	for _, e := range s.Graph.sortedEdges() {
		if _, err := stmtEdge.Exec(e.Src, e.Dst, e.Rel, e.CreatedAt); err != nil {
			return err
		}
	}
	for _, a := range sortedAttempts {
		if _, err := stmtAttempt.Exec(a.ID, a.Task, a.Tried, a.Outcome, a.File, a.CodeHash, a.CreatedAt); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT INTO meta VALUES('ledger_sha256',?)", hash(ledger)); err != nil {
		return err
	}
	return tx.Commit()
}
