package cache

import (
	"container/list"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Meta is what is kept beside each entry's audio.
type Meta struct {
	Key         string          `json:"key"`
	ContentType string          `json:"content_type"`
	Size        int64           `json:"size"`
	Made        time.Time       `json:"made"`
	Revision    string          `json:"revision"`
	Request     json.RawMessage `json:"request"`
}

type entry struct {
	meta Meta
	body []byte // in memory only; on disk the bytes are in the file
	elem *list.Element
}

// Store keeps audio by key, least recently used first out once the bytes
// pass the limit. With a directory the entries live there (and outlive the
// process); without one, in memory.
type Store struct {
	dir      string
	maxBytes int64

	mu    sync.Mutex
	items map[string]*entry
	lru   *list.List // front: most recently used; values are keys
	bytes int64
}

// OpenStore loads what dir holds. Entries made under another revision than
// the current one are removed: no request can reach them again.
func OpenStore(dir string, maxBytes int64, revision string) (*Store, error) {
	s := &Store{dir: dir, maxBytes: maxBytes, items: map[string]*entry{}, lru: list.New()}
	if dir == "" {
		return s, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	tmps, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")) // writes a stop cut short
	for _, p := range tmps {
		_ = os.Remove(p)
	}
	audios, _ := filepath.Glob(filepath.Join(dir, "*.audio")) // audio whose meta never came
	for _, p := range audios {
		if _, err := os.Stat(strings.TrimSuffix(p, ".audio") + ".json"); errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(p)
		}
	}
	metas, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	type loaded struct {
		meta Meta
		used time.Time
	}
	var found []loaded
	stale := 0
	for _, p := range metas {
		key := strings.TrimSuffix(filepath.Base(p), ".json")
		var m Meta
		raw, err := os.ReadFile(p)
		if err == nil {
			err = json.Unmarshal(raw, &m)
		}
		fi, ferr := os.Stat(s.audioPath(key))
		if err != nil || ferr != nil || m.Key != key || fi.Size() != m.Size {
			s.removeFiles(key) // half written, or not ours to trust
			continue
		}
		if m.Revision != revision {
			s.removeFiles(key)
			stale++
			continue
		}
		found = append(found, loaded{m, fi.ModTime()})
	}
	// Oldest use first, each pushed to the front: the newest ends up there.
	for i := 1; i < len(found); i++ {
		for j := i; j > 0 && found[j].used.Before(found[j-1].used); j-- {
			found[j], found[j-1] = found[j-1], found[j]
		}
	}
	for _, f := range found {
		e := &entry{meta: f.meta}
		e.elem = s.lru.PushFront(f.meta.Key)
		s.items[f.meta.Key] = e
		s.bytes += f.meta.Size
	}
	s.evict()
	log.Printf("cache: %d entries (%d bytes) loaded from %s, %d of another revision removed", len(s.items), s.bytes, dir, stale)
	return s, nil
}

func (s *Store) audioPath(key string) string { return filepath.Join(s.dir, key+".audio") }
func (s *Store) metaPath(key string) string  { return filepath.Join(s.dir, key+".json") }

func (s *Store) removeFiles(key string) {
	_ = os.Remove(s.audioPath(key))
	_ = os.Remove(s.metaPath(key))
}

// Get returns the audio kept under key, and marks it used.
func (s *Store) Get(key string) ([]byte, Meta, bool) {
	s.mu.Lock()
	e, ok := s.items[key]
	if !ok {
		s.mu.Unlock()
		return nil, Meta{}, false
	}
	s.lru.MoveToFront(e.elem)
	meta, body := e.meta, e.body
	s.mu.Unlock()
	if s.dir == "" {
		return body, meta, true
	}
	body, err := os.ReadFile(s.audioPath(key))
	if err != nil || int64(len(body)) != meta.Size {
		log.Printf("cache: entry %s unreadable, dropped: %v", key, err)
		s.drop(key)
		return nil, Meta{}, false
	}
	now := time.Now()
	_ = os.Chtimes(s.audioPath(key), now, now) // the order of use survives a restart
	return body, meta, true
}

// Has says whether key is kept, without marking it used.
func (s *Store) Has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.items[key]
	return ok
}

// Put keeps body under meta.Key. Audio larger than the whole limit is not
// kept.
func (s *Store) Put(meta Meta, body []byte) error {
	meta.Size = int64(len(body))
	if meta.Size > s.maxBytes {
		return fmt.Errorf("%d bytes, more than the limit of %d", meta.Size, s.maxBytes)
	}
	if s.dir != "" {
		raw, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		// Audio first, its meta last: a meta file names a complete entry.
		if err := writeFileAtomic(s.audioPath(meta.Key), body); err != nil {
			return err
		}
		if err := writeFileAtomic(s.metaPath(meta.Key), raw); err != nil {
			_ = os.Remove(s.audioPath(meta.Key))
			return err
		}
		body = nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.items[meta.Key]; ok {
		s.bytes -= old.meta.Size
		s.lru.Remove(old.elem)
	}
	e := &entry{meta: meta, body: body}
	e.elem = s.lru.PushFront(meta.Key)
	s.items[meta.Key] = e
	s.bytes += meta.Size
	s.evict()
	return nil
}

func (s *Store) drop(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.items[key]; ok {
		s.lru.Remove(e.elem)
		delete(s.items, key)
		s.bytes -= e.meta.Size
		if s.dir != "" {
			s.removeFiles(key)
		}
	}
}

// evict drops the least recently used entries until the bytes fit; s.mu held.
func (s *Store) evict() {
	for s.bytes > s.maxBytes {
		back := s.lru.Back()
		if back == nil {
			return
		}
		key := back.Value.(string)
		e := s.items[key]
		s.lru.Remove(back)
		delete(s.items, key)
		s.bytes -= e.meta.Size
		if s.dir != "" {
			s.removeFiles(key)
		}
	}
}

// Stats is how full the store is.
func (s *Store) Stats() (entries int, bytes, maxBytes int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items), s.bytes, s.maxBytes
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
