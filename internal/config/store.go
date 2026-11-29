package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Document retains unknown keys and settings for modules not yet ported.
type Document map[string]json.RawMessage

type Store struct {
	mu   sync.RWMutex
	path string
	doc  Document
}

func Open(path, fallback string) (*Store, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) && fallback != "" {
		data, err = os.ReadFile(fallback)
	}
	if err != nil {
		return nil, err
	}
	if _, err = Decode(data); err != nil {
		return nil, err
	}
	var doc Document
	if err = json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return &Store{path: path, doc: doc}, nil
}

func (s *Store) Snapshot() Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return copyDocument(s.doc)
}

func (d Document) Config() Config { data, _ := json.Marshal(d); c, _ := Decode(data); return c }
func (d Document) Set(key string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	d[key] = data
}

// Update validates and atomically replaces the file before publishing new state.
// A failed write leaves both the previous file and in-memory snapshot intact.
func (s *Store) Update(change func(Document) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := copyDocument(s.doc)
	if err := change(next); err != nil {
		return err
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if _, err = Decode(data); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".pitwall-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), s.path); err != nil {
		return err
	}
	s.doc = next
	return nil
}

func copyDocument(src Document) Document {
	dst := make(Document, len(src))
	for k, v := range src {
		dst[k] = append(json.RawMessage(nil), v...)
	}
	return dst
}
