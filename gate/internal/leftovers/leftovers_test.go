package leftovers

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/alicebob/miniredis/v2"
)

// seal is a session as Authelia keeps it: msgpack around JSON, AES-GCM.
func seal(t *testing.T, secret, user string) string {
	t.Helper()
	key := sha256.Sum256([]byte(secret))
	block, _ := aes.NewCipher(key[:])
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	return string(gcm.Seal(nonce, nonce, []byte("\x81\xa2KV\x81\xabUserSession\xc5\x02e"+user), nil))
}

func fixture(t *testing.T) (Stores, *miniredis.Miniredis, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	r := miniredis.RunT(t)
	s := Stores{DB: filepath.Join(dir, "db.sqlite3"), Redis: r.Addr(), SecretFile: filepath.Join(dir, "session")}
	if err := os.WriteFile(s.SecretFile, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", s.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return s, r, db
}

func TestClear(t *testing.T) {
	s, r, db := fixture(t)
	for k, v := range map[string]string{
		"robot":  seal(t, "secret", `{"Username":"robot","PasswordResetUsername":null}`),
		"reset":  seal(t, "secret", `{"Username":"","PasswordResetUsername":"Robot"}`),
		"alice":  seal(t, "secret", `{"Username":"alice","DisplayName":"robot","PasswordResetUsername":null}`),
		"nobody": seal(t, "secret", `{"Username":"","PasswordResetUsername":null}`),
		"other":  seal(t, "another", `{"Username":"robot"}`),
		"short":  "x",
	} {
		_ = r.Set("authelia-session:"+k, v)
	}
	if _, err := db.Exec(`
		CREATE TABLE user_opaque_identifier (username, identifier);
		CREATE TABLE webauthn_credentials (username, kid);
		CREATE TABLE totp_configurations (username, secret);
		CREATE TABLE oauth2_refresh_token_session (subject, signature);
		CREATE TABLE authentication_logs (username);
		CREATE TABLE encryption (name);
		INSERT INTO user_opaque_identifier VALUES ('robot', 'r-1'), ('robot', 'r-2'), ('alice', 'a-1');
		INSERT INTO webauthn_credentials VALUES ('Robot', 'k'), ('alice', 'k');
		INSERT INTO totp_configurations VALUES ('robot', 's'), ('alice', 's');
		INSERT INTO oauth2_refresh_token_session VALUES ('r-1', 's'), ('r-2', 's'), ('a-1', 's'), (NULL, 's');
		INSERT INTO authentication_logs VALUES ('robot');`); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear("ROBOT"); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]bool{"robot": false, "reset": false, "alice": true, "nobody": true, "other": true, "short": true} {
		if got := r.Exists("authelia-session:" + k); got != want {
			t.Errorf("session %s: kept %v, want %v", k, got, want)
		}
	}
	for table, want := range map[string]int{
		"user_opaque_identifier": 1, "webauthn_credentials": 1, "totp_configurations": 1,
		"oauth2_refresh_token_session": 2, "authentication_logs": 1,
	} {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d rows %v, want %d", table, n, err, want)
		}
	}
}

func TestNothingYet(t *testing.T) {
	s, r, _ := fixture(t)
	r.Close()
	if err := s.Clear("robot"); err != nil {
		t.Errorf("Authelia never ran: %v", err)
	}
}

// What cannot be cleared is said, not passed over.
func TestCannot(t *testing.T) {
	s, r, db := fixture(t)
	if _, err := db.Exec(`CREATE TABLE t (x)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear("robot"); err == nil {
		t.Error("a database without users was taken")
	}
	_ = r.Set("authelia-session:x", seal(t, "secret", `{"Who":"robot"}`))
	if err := s.Clear("robot"); err == nil {
		t.Error("a session of another form was passed over")
	}
	r.Close()
	if err := s.Clear("robot"); err == nil {
		t.Error("no Redis, and nothing said")
	}
}
