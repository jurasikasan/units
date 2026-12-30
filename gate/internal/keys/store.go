// Package keys is gate's API keys for programs: a Bearer key tied to an
// account, named, with an end date, revoked one by one. The keys live in a
// JSON file beside Authelia's users.yml, each only as its SHA-256: a key is
// 256 random bits, so the hash cannot be turned back into it, and checking
// one costs a hash, not an argon2 run.
package keys

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"syscall"
	"time"
)

// Prefix starts every key, so that people and secret scanners can tell one.
const Prefix = "gate_"

// Key is one key as kept: never the key itself.
type Key struct {
	Account string    `json:"account"`
	Name    string    `json:"name"`
	SHA256  string    `json:"sha256"`
	Made    time.Time `json:"made"`
	Ends    time.Time `json:"ends"`
}

type file struct {
	Keys []Key `json:"keys"`
}

// Hash is what is kept of a key.
func Hash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// NewKey is 32 random bytes, base64url, after the prefix.
func NewKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return Prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// Store is the keys file. Every change takes a lock beside it and replaces
// the file whole, so a reader sees the old one or the new one.
type Store struct {
	Path string
}

// Load reads the keys; no file is no keys.
func (s Store) Load() ([]Key, error) {
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Path, err)
	}
	return f.Keys, nil
}

func (s Store) change(fn func([]Key) ([]Key, error)) error {
	lock, err := os.OpenFile(s.Path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	ks, err := s.Load()
	if err != nil {
		return err
	}
	ks, err = fn(ks)
	if err != nil {
		return err
	}
	sort.SliceStable(ks, func(i, j int) bool {
		if ks[i].Account != ks[j].Account {
			return ks[i].Account < ks[j].Account
		}
		return ks[i].Made.Before(ks[j].Made)
	})
	b, err := json.MarshalIndent(file{Keys: ks}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Path), ".keys-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path)
}

// Add makes a key for an account and keeps its hash; the key is returned
// once, beside what is kept of it, and kept nowhere.
func (s Store) Add(account, name string, made time.Time, life time.Duration) (string, Key, error) {
	if !nameRE.MatchString(name) {
		return "", Key{}, Errorf(Invalid, "a key's name is lowercase letters, digits, '.', '_', '-', up to 64")
	}
	if life <= 0 {
		return "", Key{}, Errorf(Invalid, "a key lives some time")
	}
	key, err := NewKey()
	if err != nil {
		return "", Key{}, err
	}
	made = made.UTC().Truncate(time.Second)
	kept := Key{Account: account, Name: name, SHA256: Hash(key), Made: made, Ends: made.Add(life)}
	err = s.change(func(ks []Key) ([]Key, error) {
		for _, k := range ks {
			if k.Account == account && k.Name == name {
				return nil, Errorf(Taken, "%s has a key named %s", account, name)
			}
		}
		return append(ks, kept), nil
	})
	if err != nil {
		return "", Key{}, err
	}
	return key, kept, nil
}

// Remove revokes one key of an account.
func (s Store) Remove(account, name string) error {
	return s.change(func(ks []Key) ([]Key, error) {
		for i, k := range ks {
			if k.Account == account && k.Name == name {
				return append(ks[:i:i], ks[i+1:]...), nil
			}
		}
		return nil, Errorf(Missing, "%s has no key named %s", account, name)
	})
}

// Drop revokes every key of an account, for an account removed: one made
// again under the same name does not find them alive.
func (s Store) Drop(account string) (int, error) {
	n := 0
	err := s.change(func(ks []Key) ([]Key, error) {
		kept := ks[:0:0]
		for _, k := range ks {
			if k.Account == account {
				n++
				continue
			}
			kept = append(kept, k)
		}
		return kept, nil
	})
	return n, err
}
