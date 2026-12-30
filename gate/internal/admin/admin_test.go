package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jurasikasan/units/gate/internal/accounts"
)

const usersYML = `users:
    alice:
        displayname: Alice
        email: alice@example.com
        password: $argon2id$secret
    bob:
        displayname: Bob
        email: bob@example.com
        password: $argon2id$secret
    gone:
        disabled: true
        displayname: Gone
        email: gone@example.com
        password: $argon2id$secret
`

// door's Authelia knows a session by the cookie `s=<name>`.
func door(t *testing.T, admins string) *Door {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "users.yml"), []byte(usersYML), 0o600); err != nil {
		t.Fatal(err)
	}
	authelia := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Remote-User") != "" {
			t.Error("the door passed on a header it is not to look at")
		}
		if !strings.HasPrefix(r.Header.Get("X-Original-URL"), "https://site.example/gate/api/") {
			t.Errorf("asked about %q", r.Header.Get("X-Original-URL"))
		}
		c, err := r.Cookie("s")
		switch {
		case err != nil:
			w.WriteHeader(http.StatusUnauthorized)
		case c.Value == "broken":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Header().Set("Remote-User", c.Value)
		}
	}))
	t.Cleanup(authelia.Close)
	return New(accounts.Book{Dir: dir, Still: time.Millisecond, Hash: func(p string) (string, error) {
		if p != "" {
			t.Error("the door chose a password")
		}
		return "$argon2id$secret", nil
	}}, authelia.URL, "https://site.example", admins)
}

func ask(d *Door, who, method, path, body string, h ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/gate/api/"+path, strings.NewReader(body))
	if who != "" {
		r.Header.Set("Cookie", "s="+who)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(h); i += 2 {
		r.Header.Set(h[i], h[i+1])
	}
	w := httptest.NewRecorder()
	d.ServeHTTP(w, r)
	return w
}

func want(t *testing.T, what string, w *httptest.ResponseRecorder, code int) {
	t.Helper()
	if w.Code != code {
		t.Errorf("%s: %d %s, want %d", what, w.Code, w.Body, code)
	}
	if strings.Contains(w.Body.String(), "argon2") || strings.Contains(w.Body.String(), "sha256") {
		t.Errorf("%s: a hash in the answer: %s", what, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%s: may be cached", what)
	}
	if code >= 400 {
		var p struct {
			Status int
			Detail string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Status != code || p.Detail == "" ||
			w.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: not a problem: %s", what, w.Body)
		}
	}
}

func TestWhoMay(t *testing.T) {
	d := door(t, " Alice, gone")
	want(t, "an admin", ask(d, "alice", "GET", "accounts", ""), 200)
	want(t, "nobody", ask(d, "", "GET", "accounts", ""), 401)
	want(t, "not an admin", ask(d, "bob", "GET", "accounts", ""), 403)
	want(t, "an admin disabled", ask(d, "gone", "GET", "accounts", ""), 401)
	want(t, "Authelia in trouble", ask(d, "broken", "GET", "accounts", ""), 502)
	want(t, "a header is not a session", ask(d, "", "GET", "accounts", "", "X-Principal-Id", "alice", "Remote-User", "alice"), 401)
	want(t, "nor is a key", ask(d, "", "GET", "accounts", "", "Authorization", "Bearer gate_x"), 401)
	want(t, "a session counts beside a key", ask(d, "bob", "GET", "accounts", "", "Authorization", "Bearer gate_x"), 403)
	want(t, "nobody is told of no path", ask(d, "", "GET", "nothing", ""), 401)
	want(t, "no path", ask(d, "alice", "GET", "nothing", ""), 404)
	for _, who := range []string{"alice", "bob"} {
		want(t, who+", GATE_ADMINS unset", ask(door(t, ""), who, "GET", "accounts", ""), 403)
	}
}

func TestTable(t *testing.T) {
	d := door(t, "alice")
	w := ask(d, "alice", "POST", "accounts", `{"name":"Erin@Example.com","display_name":"Erin"}`)
	want(t, "add", w, 201)
	if got := strings.TrimSpace(w.Body.String()); got != `{"name":"erin@example.com","email":"erin@example.com","display_name":"Erin","keys":[]}` {
		t.Errorf("added: %s", got)
	}
	w = ask(d, "alice", "POST", "accounts/erin%40example.com/keys", `{"name":"ci","days":2}`)
	want(t, "add a key", w, 201)
	var k struct {
		Name, Key  string
		Made, Ends time.Time
	}
	if err := json.Unmarshal(w.Body.Bytes(), &k); err != nil || k.Name != "ci" || !strings.HasPrefix(k.Key, "gate_") || k.Ends.Sub(k.Made) != 48*time.Hour {
		t.Errorf("key: %s", w.Body)
	}
	w = ask(d, "alice", "GET", "accounts", "")
	want(t, "list", w, 200)
	if strings.Contains(w.Body.String(), "gate_") || !strings.Contains(w.Body.String(), `"keys":[{"name":"ci","made":"`) {
		t.Errorf("list: %s", w.Body)
	}
	want(t, "remove the key", ask(d, "alice", "DELETE", "accounts/erin%40example.com/keys/ci", ""), 204)
	want(t, "remove it again", ask(d, "alice", "DELETE", "accounts/erin%40example.com/keys/ci", ""), 404)
	want(t, "remove", ask(d, "alice", "DELETE", "accounts/erin%40example.com", ""), 204)
	want(t, "remove again", ask(d, "alice", "DELETE", "accounts/erin%40example.com", ""), 404)
}

func TestRefusals(t *testing.T) {
	d := door(t, "alice")
	for _, c := range []struct {
		what, method, path, body string
		code                     int
	}{
		{"a bad name", "POST", "accounts", `{"name":"a b","email":"a@example.com"}`, 400},
		{"no email", "POST", "accounts", `{"name":"erin"}`, 400},
		{"a password sent", "POST", "accounts", `{"name":"erin@example.com","password":"x"}`, 400},
		{"not JSON", "POST", "accounts", `name=erin`, 400},
		{"two values", "POST", "accounts", `{"name":"erin@example.com"}{}`, 400},
		{"taken", "POST", "accounts", `{"name":"BOB","email":"b@example.com"}`, 409},
		{"another's email", "POST", "accounts", `{"name":"bob@example.com"}`, 409},
		{"themselves", "DELETE", "accounts/Alice", "", 409},
		{"a key for nobody", "POST", "accounts/nobody/keys", `{"name":"ci"}`, 404},
		{"a key of no days", "POST", "accounts/bob/keys", `{"name":"ci","days":0}`, 400},
		{"a key of a bad name", "POST", "accounts/bob/keys", `{"name":"C I"}`, 400},
	} {
		want(t, c.what, ask(d, "alice", c.method, c.path, c.body), c.code)
	}
	want(t, "a form", ask(d, "alice", "POST", "accounts", `{"name":"erin@example.com"}`, "Content-Type", "text/plain"), 415)
	want(t, "a key of 90 days", ask(d, "alice", "POST", "accounts/bob/keys", `{"name":"ci"}`), 201)
	want(t, "its name taken", ask(d, "alice", "POST", "accounts/bob/keys", `{"name":"ci"}`), 409)
}
