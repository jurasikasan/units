// Package accounts changes who may come through gate: the accounts in
// Authelia's users.yml, and with them their API keys. gate-user and the
// admin's HTTP door both work through it, under one lock, so neither writes
// over the other.
//
// users.yml is Authelia's file and Authelia writes it too: a person who
// changes or resets their password has it rewritten in Authelia's own
// layout. So it is read as YAML, whatever its layout, and everything in it
// that is not being changed is kept. It is written in place, not replaced,
// since Authelia watches it.
//
// Authelia misses a change that comes within half a second or so of the one
// before: it rereads the file for the first and not for the second, and
// keeps the stale accounts until a later change, or writes them back over
// the file when someone next resets a password. So a change waits until the
// file has been still for two seconds.
package accounts

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/jurasikasan/units/gate/internal/keys"
)

const (
	still = 2 * time.Second
	// DefaultDays is how long a key lives unless said.
	DefaultDays = 90
	maxDays     = 36500
)

// Book is the accounts and keys in one data directory.
type Book struct {
	Dir   string
	Still time.Duration                // how long users.yml is to be unchanged before a write; 2 s when 0
	Hash  func(string) (string, error) // a password's argon2 digest; Authelia's own command when nil
	Clear func(string) error           // drops what an earlier account of the name left in Authelia
}

func (b Book) users() string { return filepath.Join(b.Dir, "users.yml") }

// Keys is the API keys beside the accounts.
func (b Book) Keys() keys.Store { return keys.Store{Path: filepath.Join(b.Dir, "keys.json")} }

// List is every account, sorted by name; no file is no accounts.
func (b Book) List() ([]keys.Account, error) {
	m, err := keys.LoadUsers(b.users())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]keys.Account, 0, len(m))
	for _, a := range m {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

var (
	nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]*(@[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*\.[a-z]{2,})?$`)
	mailRE = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

// New is an account to be made, its fields put right: the name in
// lowercase, the email the name when it is an address, the display name the
// name when there is none.
func New(name, email, display string) (keys.Account, error) {
	a := keys.Account{Name: strings.ToLower(name), Email: email, DisplayName: display}
	if !nameRE.MatchString(a.Name) {
		return a, keys.Errorf(keys.Invalid, "a name is lowercase letters, digits, '.', '_', '+', '-', or an address")
	}
	if a.Email == "" {
		if !strings.Contains(a.Name, "@") {
			return a, keys.Errorf(keys.Invalid, "%s is no address, so an email is needed", a.Name)
		}
		a.Email = a.Name
	}
	if a.DisplayName == "" {
		a.DisplayName = a.Name
	}
	// userinfo.conf puts both into JSON as they are.
	if strings.ContainsFunc(a.Email+a.DisplayName, func(r rune) bool {
		return r == '\'' || r == '"' || r == '\\' || r == unicode.ReplacementChar || unicode.IsControl(r)
	}) {
		return a, keys.Errorf(keys.Invalid, "no quotes, backslashes or control characters in an email or display name")
	}
	if !mailRE.MatchString(a.Email) {
		return a, keys.Errorf(keys.Invalid, "%s is no email address", a.Email)
	}
	return a, nil
}

// free says whether an account may be made beside those there are. Authelia,
// searching names case-insensitively, does not start on a users.yml where
// one account's email is another's username; it would say so only at its next
// start, so it is refused here.
func free(a keys.Account, there map[string]keys.Account) error {
	if _, ok := there[a.Name]; ok {
		return keys.Errorf(keys.Taken, "%s exists", a.Name)
	}
	if o, ok := there[strings.ToLower(a.Email)]; ok {
		return keys.Errorf(keys.Taken, "the email %s is the name of another account, %s; Authelia does not start with both", a.Email, o.Name)
	}
	for _, o := range there {
		if strings.EqualFold(o.Email, a.Name) {
			return keys.Errorf(keys.Taken, "the name %s is the email of another account, %s; Authelia does not start with both", a.Name, o.Name)
		}
	}
	return nil
}

func (b Book) there() (map[string]keys.Account, error) {
	m, err := keys.LoadUsers(b.users())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]keys.Account{}, nil
	}
	return m, err
}

// Free says, before a password is asked for, what Add would refuse.
func (b Book) Free(a keys.Account) error {
	m, err := b.there()
	if err != nil {
		return err
	}
	return free(a, m)
}

// Add makes an account from New. With no password it gets a random one that
// nobody sees, and the person sets theirs by "Reset password?".
func (b Book) Add(a keys.Account, password string) error {
	if err := b.Free(a); err != nil {
		return err
	}
	hash := b.Hash
	if hash == nil {
		hash = autheliaHash
	}
	digest, err := hash(password)
	if err != nil {
		return err
	}
	return b.locked(func() error {
		b.settle()
		if err := b.Free(a); err != nil {
			return err
		}
		// Nothing of an earlier account of the name is to come alive. Here
		// and not in Remove: an account can also be taken out by hand, and
		// while it is gone its programs' tokens are still renewed.
		if b.Clear != nil {
			if err := b.Clear(a.Name); err != nil {
				return err
			}
		}
		if _, err := b.Keys().Drop(a.Name); err != nil {
			return err
		}
		return b.edit(func(users *yaml.Node) error {
			users.Content = append(users.Content, str(a.Name), &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
				str("displayname"), str(a.DisplayName),
				str("email"), str(a.Email),
				str("password"), str(digest),
			}})
			return nil
		})
	})
}

// Remove takes an account out, and its keys with it; it says how many keys.
func (b Book) Remove(name string) (int, error) {
	name = strings.ToLower(name)
	n := 0
	err := b.locked(func() error {
		check := func() error {
			m, err := b.there()
			if err != nil {
				return err
			}
			if _, ok := m[name]; !ok {
				return keys.Errorf(keys.Missing, "no account %s", name)
			}
			if len(m) == 1 {
				return keys.Errorf(keys.Taken, "%s is the last account, and Authelia does not start without one", name)
			}
			return nil
		}
		if err := check(); err != nil {
			return err
		}
		b.settle()
		if err := check(); err != nil {
			return err
		}
		err := b.edit(func(users *yaml.Node) error {
			kept := users.Content[:0:0]
			for i := 0; i+1 < len(users.Content); i += 2 {
				if strings.ToLower(users.Content[i].Value) != name {
					kept = append(kept, users.Content[i], users.Content[i+1])
				}
			}
			users.Content = kept
			return nil
		})
		if err != nil {
			return err
		}
		n, err = b.Keys().Drop(name)
		return err
	})
	return n, err
}

// AddKey makes a key for an account that exists and returns it, this once.
func (b Book) AddKey(account, name string, days float64) (string, keys.Key, error) {
	account = strings.ToLower(account)
	// Written so that NaN is refused too.
	if !(days > 0 && days <= maxDays) {
		return "", keys.Key{}, keys.Errorf(keys.Invalid, "days is a number above 0, up to %d", maxDays)
	}
	var key string
	var kept keys.Key
	// Under the accounts' lock: the account cannot go in between.
	err := b.locked(func() error {
		m, err := b.there()
		if err != nil {
			return err
		}
		if _, ok := m[account]; !ok {
			return keys.Errorf(keys.Missing, "no account %s", account)
		}
		key, kept, err = b.Keys().Add(account, name, time.Now(), time.Duration(days*float64(24*time.Hour)))
		return err
	})
	return key, kept, err
}

// locked runs fn alone among everything that changes accounts, in this
// process and others on the same directory.
func (b Book) locked(fn func() error) error {
	lock, err := os.OpenFile(b.users()+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return fn()
}

// settle returns once users.yml has been unchanged for long enough.
func (b Book) settle() {
	want := b.Still
	if want == 0 {
		want = still
	}
	var seen time.Time
	for {
		fi, err := os.Stat(b.users())
		if err != nil {
			return
		}
		// Unchanged over a whole wait counts too: the file's time may be
		// ahead of this clock.
		if fi.ModTime().Equal(seen) || time.Since(fi.ModTime()) >= want {
			return
		}
		seen = fi.ModTime()
		time.Sleep(want)
	}
}

func str(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

// edit hands fn the mapping under `users:` and writes the file back.
func (b Book) edit(fn func(users *yaml.Node) error) error {
	raw, err := os.ReadFile(b.users())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("%s: %w", b.users(), err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("%s: not a mapping", b.users())
	}
	var users *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "users" {
			users = root.Content[i+1]
		}
	}
	if users == nil {
		users = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, str("users"), users)
	}
	if users.Kind != yaml.MappingNode { // `users:` with nothing under it
		if users.Tag != "!!null" {
			return fmt.Errorf("%s: users is not a mapping", b.users())
		}
		*users = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	users.Style = 0 // `{}` grows into lines
	if err := fn(users); err != nil {
		return err
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(4) // as Authelia writes it
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return os.WriteFile(b.users(), out.Bytes(), 0o644)
}

// autheliaHash has Authelia hash a password; an empty one stands for a
// random one, made there and dropped here.
func autheliaHash(password string) (string, error) {
	args := []string{"crypto", "hash", "generate", "argon2"}
	if password == "" {
		args = append(args, "--random", "--random.length", "64")
	} else {
		args = append(args, "--password", password)
	}
	out, err := exec.Command("authelia", args...).Output()
	if err != nil {
		return "", fmt.Errorf("hashing failed: %w", err)
	}
	for line := range strings.Lines(string(out)) {
		if d, ok := strings.CutPrefix(line, "Digest: "); ok {
			return strings.TrimSpace(d), nil
		}
	}
	return "", errors.New("hashing failed: Authelia gave no digest")
}
