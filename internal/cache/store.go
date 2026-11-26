// Package cache is demoreel's content-addressed store. Each stage of each chapter writes its outputs into
// <root>/<chapter>/<stage>-<key>/ with a manifest; the key hashes every input, so an unchanged chapter is reused
// and an edited one is rebuilt. Entries are committed atomically (written to a temp dir, then renamed).
package cache

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Manifest describes a cache entry (docs/BS.md §4).
type Manifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	Stage         string            `json:"stage"`
	Key           string            `json:"key"`
	Chapter       string            `json:"chapter"`
	CreatedAt     time.Time         `json:"createdAt"`
	Inputs        json.RawMessage   `json:"inputs"`
	Data          json.RawMessage   `json:"data"`
	DurationMs    int64             `json:"durationMs"`
	Files         map[string]int64  `json:"files"`
	Tools         map[string]string `json:"tools,omitempty"`
}

// Entry is a committed cache entry.
type Entry struct {
	Dir      string
	Manifest Manifest
}

// Path joins a file name onto the entry dir.
func (e *Entry) Path(name string) string { return filepath.Join(e.Dir, name) }

// Decode unmarshals the entry's stage data.
func (e *Entry) Decode(v any) error {
	if err := json.Unmarshal(e.Manifest.Data, v); err != nil {
		return fmt.Errorf("cache entry %s: %w", e.Dir, err)
	}
	return nil
}

// Store is a cache rooted at a directory.
type Store struct {
	Root string
}

// Key is the hex sha256 of v's JSON encoding. encoding/json sorts map keys and keeps struct field order, so the
// encoding is canonical for the types used as inputs.
func Key(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("cache key: %v", err)) // inputs are plain data; this is a programming error
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *Store) dir(chapter, stage, key string) string {
	return filepath.Join(s.Root, chapter, stage+"-"+key[:24])
}

// Get returns a committed entry.
func (s *Store) Get(chapter, stage, key string) (*Entry, bool) {
	d := s.dir(chapter, stage, key)
	b, err := os.ReadFile(filepath.Join(d, "manifest.json")) //nolint:gosec // our cache dir
	if err != nil {
		return nil, false
	}
	var m Manifest
	if json.Unmarshal(b, &m) != nil || m.Key != key {
		return nil, false
	}
	for name, size := range m.Files { // a damaged entry is a miss
		st, err := os.Stat(filepath.Join(d, name))
		if err != nil || st.Size() != size {
			return nil, false
		}
	}
	return &Entry{Dir: d, Manifest: m}, true
}

// Put runs fn in a fresh temp dir and commits its files plus a manifest. fn returns the stage data to store.
func (s *Store) Put(chapter, stage, key string, inputs any, tools map[string]string,
	fn func(dir string) (any, error)) (*Entry, error) {
	if err := os.MkdirAll(filepath.Join(s.Root, chapter), 0o750); err != nil {
		return nil, fmt.Errorf("cache dir: %w", err)
	}
	tmp, err := os.MkdirTemp(filepath.Join(s.Root, chapter), ".tmp-"+stage+"-")
	if err != nil {
		return nil, fmt.Errorf("cache temp dir: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(tmp)
		}
	}()
	start := time.Now()
	data, err := fn(tmp)
	if err != nil {
		return nil, err
	}
	m := Manifest{SchemaVersion: 1, Stage: stage, Key: key, Chapter: chapter, CreatedAt: time.Now().UTC(),
		DurationMs: time.Since(start).Milliseconds(), Files: map[string]int64{}, Tools: tools}
	if m.Inputs, err = json.Marshal(inputs); err != nil {
		return nil, fmt.Errorf("cache inputs: %w", err)
	}
	if m.Data, err = json.Marshal(data); err != nil {
		return nil, fmt.Errorf("cache data: %w", err)
	}
	err = filepath.WalkDir(tmp, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %s: %w", p, err)
		}
		rel, _ := filepath.Rel(tmp, p)
		m.Files[filepath.ToSlash(rel)] = info.Size()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("cache walk: %w", err)
	}
	mb, _ := json.MarshalIndent(m, "", " ")
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), mb, 0o600); err != nil {
		return nil, fmt.Errorf("cache manifest: %w", err)
	}
	final := s.dir(chapter, stage, key)
	if err := os.Rename(tmp, final); err != nil {
		if e, ok := s.Get(chapter, stage, key); ok { // another worker committed the same entry first
			return e, nil
		}
		_ = os.RemoveAll(final)
		if err := os.Rename(tmp, final); err != nil {
			return nil, fmt.Errorf("cache commit: %w", err)
		}
	}
	committed = true
	return &Entry{Dir: final, Manifest: m}, nil
}

// Prune removes entries whose "<chapter>/<stage>-<key>" is not in keep, plus leftover temp dirs and chapters no
// longer in the spec. It returns how many entries were removed.
func (s *Store) Prune(keep map[string]bool) (int, error) {
	chapters, err := os.ReadDir(s.Root)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("prune: %w", err)
	}
	n := 0
	for _, c := range chapters {
		if !c.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(s.Root, c.Name()))
		if err != nil {
			continue
		}
		for _, e := range entries {
			id := c.Name() + "/" + e.Name()
			if keep[id] && !strings.HasPrefix(e.Name(), ".tmp-") {
				continue
			}
			if err := os.RemoveAll(filepath.Join(s.Root, c.Name(), e.Name())); err == nil {
				n++
			}
		}
	}
	return n, nil
}

// ID is the prune id of an entry: "<chapter>/<stage>-<key prefix>".
func ID(chapter, stage, key string) string { return chapter + "/" + stage + "-" + key[:24] }

// RandomID returns a short random hex id.
func RandomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
