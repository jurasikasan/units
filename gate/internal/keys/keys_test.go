package keys

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// users.yml as Authelia rewrites it: another indent, quotes or none.
const usersYML = `users:
    robot:
        disabled: false
        displayname: Robot
        password: $argon2id$v=19$m=65536,t=3,p=4$x$y
        email: robot@example.com
        groups: []
    'carol.smith@example.com':
        displayname: "Carol Smith"
        email: carol.smith@example.com
    off:
        displayname: Off
        email: off@example.com
        disabled: true
`

type fixture struct {
	dir     string
	store   Store
	checker *Checker
	asked   *atomic.Int32
	now     time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "users.yml"), []byte(usersYML), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fixture{dir: dir, store: Store{Path: filepath.Join(dir, "keys.json")}, asked: new(atomic.Int32), now: time.Now()}
	f.checker = &Checker{
		Keys:  f.store.Path,
		Users: filepath.Join(dir, "users.yml"),
		Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f.asked.Add(1)
			w.Header().Set("Remote-User", "from-authelia")
			w.WriteHeader(http.StatusOK)
		}),
		Now: func() time.Time { return f.now },
	}
	return f
}

func (f *fixture) ask(t *testing.T, auth string) (int, string) {
	t.Helper()
	r := httptest.NewRequest("GET", "/auth/api/authz/auth-request", nil)
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	f.checker.ServeHTTP(w, r)
	return w.Code, w.Header().Get("Remote-User")
}

func (f *fixture) add(t *testing.T, account, name string, life time.Duration) string {
	t.Helper()
	k, _, err := f.store.Add(account, name, f.now, life)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKeyPassesAsItsAccount(t *testing.T) {
	f := newFixture(t)
	k := f.add(t, "robot", "laptop", time.Hour)
	if !strings.HasPrefix(k, Prefix) || len(k) != len(Prefix)+43 {
		t.Fatalf("key %q: want gate_ and 32 bytes base64url", k)
	}
	code, who := f.ask(t, "Bearer "+k)
	if code != 200 || who != "robot" {
		t.Fatalf("got %d %q, want 200 robot", code, who)
	}
	code, who = f.ask(t, "bearer "+k)
	if code != 200 || who != "robot" {
		t.Fatalf("scheme in lowercase: got %d %q", code, who)
	}
	if f.asked.Load() != 0 {
		t.Fatal("Authelia was asked about our key")
	}
}

func TestOnlyTheHashIsKept(t *testing.T) {
	f := newFixture(t)
	k := f.add(t, "robot", "laptop", time.Hour)
	b, err := os.ReadFile(f.store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), k) || strings.Contains(string(b), strings.TrimPrefix(k, Prefix)) {
		t.Fatal("the key itself is in the file")
	}
	if !strings.Contains(string(b), Hash(k)) {
		t.Fatal("its hash is not")
	}
}

func TestRefused(t *testing.T) {
	f := newFixture(t)
	laptop := f.add(t, "robot", "laptop", time.Hour)
	ci := f.add(t, "robot", "ci", time.Hour)
	brief := f.add(t, "robot", "brief", time.Minute)
	off := f.add(t, "off", "x", time.Hour)
	carol := f.add(t, "carol.smith@example.com", "x", time.Hour)

	if err := f.store.Remove("robot", "ci"); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * time.Minute)
	for name, k := range map[string]string{
		"wrong":         Prefix + strings.Repeat("A", 43),
		"one changed":   laptop + "x",
		"revoked":       ci,
		"past its end":  brief,
		"disabled":      off,
		"bare prefix":   Prefix,
		"another's key": strings.Replace(laptop, Prefix, "gate-", 1),
	} {
		code, _ := f.ask(t, "Bearer "+k)
		want := 401
		if name == "another's key" { // not ours: Authelia's to answer
			want = 200
		}
		if code != want {
			t.Errorf("%s: got %d, want %d", name, code, want)
		}
	}
	if code, who := f.ask(t, "Bearer "+laptop); code != 200 || who != "robot" {
		t.Errorf("the other key after one revoked: got %d %q", code, who)
	}
	if code, who := f.ask(t, "Bearer "+carol); code != 200 || who != "carol.smith@example.com" {
		t.Errorf("an address's key: got %d %q", code, who)
	}

	// The account removed from users.yml, as Authelia or gate-user leaves it.
	if err := os.WriteFile(filepath.Join(f.dir, "users.yml"), []byte(strings.Replace(usersYML, "    robot:", "    robbie:", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.ask(t, "Bearer "+laptop); code != 401 {
		t.Errorf("account removed: got %d, want 401", code)
	}
	if code, _ := f.ask(t, "Bearer "+carol); code != 200 {
		t.Errorf("another account's key after one removed: got %d", code)
	}
	if f.asked.Load() != 1 {
		t.Errorf("Authelia asked %d times, want once (the key not ours)", f.asked.Load())
	}
}

func TestNotOursGoesToAuthelia(t *testing.T) {
	f := newFixture(t)
	for _, auth := range []string{"", "Bearer authelia_at_abc", "Basic cm9ib3Q6eA==", "Bearer"} {
		code, who := f.ask(t, auth)
		if code != 200 || who != "from-authelia" {
			t.Errorf("%q: got %d %q, want Authelia's answer", auth, code, who)
		}
	}
	if f.asked.Load() != 4 {
		t.Errorf("Authelia asked %d times, want 4", f.asked.Load())
	}
}

func TestUnreadableUsersPassesNoKey(t *testing.T) {
	f := newFixture(t)
	k := f.add(t, "robot", "laptop", time.Hour)
	if err := os.WriteFile(filepath.Join(f.dir, "users.yml"), []byte("users: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.ask(t, "Bearer "+k); code != 401 {
		t.Fatalf("got %d, want 401", code)
	}
	if err := os.WriteFile(filepath.Join(f.dir, "users.yml"), []byte(usersYML), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.ask(t, "Bearer "+k); code != 200 {
		t.Fatalf("users.yml readable again: got %d, want 200", code)
	}
}

func TestStore(t *testing.T) {
	f := newFixture(t)
	f.add(t, "robot", "laptop", time.Hour)
	if _, _, err := f.store.Add("robot", "laptop", f.now, time.Hour); err == nil {
		t.Error("a second key of the same name was made")
	}
	if _, _, err := f.store.Add("robot", "Bad Name", f.now, time.Hour); err == nil {
		t.Error("a name with a space was taken")
	}
	if err := f.store.Remove("robot", "nothing"); err == nil {
		t.Error("removing no key said nothing")
	}
	f.add(t, "robot", "ci", time.Hour)
	f.add(t, "carol.smith@example.com", "x", time.Hour)
	if n, err := f.store.Drop("robot"); err != nil || n != 2 {
		t.Fatalf("drop: %d %v", n, err)
	}
	ks, _ := f.store.Load()
	if len(ks) != 1 || ks[0].Account != "carol.smith@example.com" {
		t.Fatalf("left %+v", ks)
	}
}

// A key's check is a hash and a map: no argon2, nothing that a flood of
// forged keys makes dear.
func BenchmarkCheck(b *testing.B) {
	dir := b.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "users.yml"), []byte(usersYML), 0o600)
	s := Store{Path: filepath.Join(dir, "keys.json")}
	k, _, _ := s.Add("robot", "laptop", time.Now(), time.Hour)
	c := &Checker{Keys: s.Path, Users: filepath.Join(dir, "users.yml")}
	for b.Loop() {
		if _, ok := c.Check(k); !ok {
			b.Fatal("refused")
		}
	}
}
