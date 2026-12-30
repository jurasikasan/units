package accounts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jurasikasan/units/gate/internal/keys"
)

// As Authelia rewrites it, with a comment and a field of someone's own.
const usersYML = `# kept
users:
    alice:
        disabled: false
        displayname: Alice
        password: $argon2id$v=19$m=65536,t=3,p=4$x$y
        email: Alice@Example.com
        groups: [a, b]
    'carol.smith@example.com':
        displayname: "Carol Smith"
        email: carol.smith@example.com
        password: '$argon2id$carol'
`

func book(t *testing.T, users string) Book {
	t.Helper()
	b := Book{Dir: t.TempDir(), Still: time.Millisecond, Hash: func(string) (string, error) { return "$argon2id$new", nil }}
	if users != "" {
		if err := os.WriteFile(b.users(), []byte(users), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func add(b Book, name, email, display string) error {
	a, err := New(name, email, display)
	if err != nil {
		return err
	}
	return b.Add(a, "pw")
}

func kind(err error) keys.Kind {
	var e *keys.Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return 0
}

func names(t *testing.T, b Book) string {
	t.Helper()
	as, err := b.List()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range as {
		out = append(out, a.Name)
	}
	return strings.Join(out, " ")
}

func TestAddAndRemoveKeepTheRest(t *testing.T) {
	b := book(t, usersYML)
	if err := add(b, "Dave@Example.com", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := names(t, b); got != "alice carol.smith@example.com dave@example.com" {
		t.Fatalf("accounts: %s", got)
	}
	if _, err := b.Remove("carol.smith@example.com"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(b.users())
	for _, want := range []string{"# kept", "password: $argon2id$v=19$m=65536,t=3,p=4$x$y", "groups: [a, b]", "email: dave@example.com", "password: $argon2id$new"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%q is gone from\n%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "carol") {
		t.Errorf("carol is still in\n%s", raw)
	}
}

func TestFirstAccount(t *testing.T) {
	for _, users := range []string{"", "users:\n", "users: {}\n"} {
		b := book(t, users)
		if err := add(b, "123", "n@example.com", "Имя: #1"); err != nil {
			t.Fatalf("%q: %v", users, err)
		}
		as, err := b.List()
		if err != nil || len(as) != 1 || as[0].Name != "123" || as[0].DisplayName != "Имя: #1" {
			t.Fatalf("%q: %+v %v", users, as, err)
		}
		if _, err := b.Remove("123"); kind(err) != keys.Taken {
			t.Errorf("the last account removed: %v", err)
		}
	}
}

// Authelia does not start with one account's email another's username.
func TestEmailAndNameOfTwoAccounts(t *testing.T) {
	b := book(t, usersYML)
	for _, c := range []struct{ name, email, other string }{
		{"adapter", "Carol.Smith@Example.com", "carol.smith@example.com"}, // an email that is a name
		{"alice@example.com", "other@example.com", "alice"},               // a name that is an email
		{"alice@example.com", "", "alice"},
	} {
		err := add(b, c.name, c.email, "")
		if kind(err) != keys.Taken || !strings.Contains(err.Error(), "another account, "+c.other+";") {
			t.Errorf("%s %s: %v, want a refusal naming %s", c.name, c.email, err, c.other)
		}
	}
	// Two accounts may share an email that is nobody's name.
	if err := add(b, "alice2", "alice@example.com", ""); err != nil {
		t.Errorf("a shared email: %v", err)
	}
}

func TestRefusedFields(t *testing.T) {
	for _, c := range [][3]string{
		{"", "a@example.com", ""}, {"a b", "a@example.com", ""}, {"a@localhost", "", ""}, {"bob", "", ""},
		{"bob", "bob", ""}, {"bob", "b ob@example.com", ""}, {"bob", "bob@example.com", `B"ob`},
		{"bob", "bob@example.com", "B\nob"}, {"bob\n", "bob@example.com", ""},
	} {
		if _, err := New(c[0], c[1], c[2]); kind(err) != keys.Invalid {
			t.Errorf("%q: %v", c, err)
		}
	}
	if err := add(book(t, usersYML), "ALICE", "x@example.com", ""); kind(err) != keys.Taken {
		t.Errorf("alice again: %v", err)
	}
}

func TestKeysGoWithTheirAccount(t *testing.T) {
	b := book(t, usersYML)
	if _, _, err := b.AddKey("nobody", "x", 1); kind(err) != keys.Missing {
		t.Errorf("a key for nobody: %v", err)
	}
	for _, d := range []float64{0, -1, 1e300} {
		if _, _, err := b.AddKey("alice", "x", d); kind(err) != keys.Invalid {
			t.Errorf("%v days: %v", d, err)
		}
	}
	for _, n := range []string{"x", "y"} {
		if _, _, err := b.AddKey("Alice", n, 1); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := b.Remove("alice"); err != nil || n != 2 {
		t.Fatalf("removed with %d keys, %v", n, err)
	}
	// Taken out by hand, its key left behind: made again, it finds none.
	if _, _, err := b.Keys().Add("alice", "old", time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := add(b, "alice", "a@example.com", ""); err != nil {
		t.Fatal(err)
	}
	if ks, err := b.Keys().Load(); err != nil || len(ks) != 0 {
		t.Errorf("keys left: %+v %v", ks, err)
	}
}

func TestNotAddedUnlessCleared(t *testing.T) {
	b := book(t, usersYML)
	var cleared string
	b.Clear = func(name string) error { cleared = name; return errors.New("no Redis") }
	if err := add(b, "Dave", "d@example.com", ""); err == nil || cleared != "dave" {
		t.Errorf("cleared %q, %v", cleared, err)
	}
	if got := names(t, b); strings.Contains(got, "dave") {
		t.Errorf("added all the same: %s", got)
	}
}

// gate-user and the door at once: each its own Book on one directory.
func TestTogether(t *testing.T) {
	b := book(t, usersYML)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			own := Book{Dir: b.Dir, Still: b.Still, Hash: b.Hash}
			if err := add(own, fmt.Sprintf("p%02d", i), "p@example.com", ""); err != nil {
				t.Error(err)
			}
			if i%2 == 0 {
				if _, err := own.Remove(fmt.Sprintf("p%02d", i)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if got := len(strings.Fields(names(t, b))); got != 12 {
		t.Errorf("%d accounts, want 12: %s", got, names(t, b))
	}
}

func TestSettle(t *testing.T) {
	b := book(t, usersYML)
	b.Still = 200 * time.Millisecond
	at := time.Now()
	b.settle()
	if d := time.Since(at); d < 150*time.Millisecond {
		t.Errorf("wrote %v after the last change", d)
	}
	// A file from the future does not hold a change forever.
	_ = os.Chtimes(filepath.Join(b.Dir, "users.yml"), time.Time{}, time.Now().Add(time.Hour))
	at = time.Now()
	b.settle()
	if d := time.Since(at); d > time.Second {
		t.Errorf("waited %v", d)
	}
}
