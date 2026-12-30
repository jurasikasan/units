// Package leftovers clears what an account of some name left in Authelia, so
// that an account made again under the name starts with nothing of it: its
// open sessions, its programs' OAuth tokens, its passkeys and second
// factors, a password reset it began.
//
// Authelia keeps all of these by username and has no command for most, so
// this reaches into its two stores as Authelia 4.39 (the image's version)
// lays them out; check.sh holds that they are still so.
package leftovers

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	_ "modernc.org/sqlite" // the sqlite driver, without cgo
)

// Stores is where Authelia keeps things.
type Stores struct {
	DB         string // db.sqlite3
	Redis      string // host:port, the sessions
	SecretFile string // the session secret, which encrypts them
}

// Clear drops what is kept under a name, in any case of letters. An Authelia
// that has never run has no database, and then nothing is left of anyone.
func (s Stores) Clear(name string) error {
	if _, err := os.Stat(s.DB); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name = strings.ToLower(name)
	if err := s.sessions(ctx, name); err != nil {
		return fmt.Errorf("clearing the old sessions of %s: %w", name, err)
	}
	if err := s.rows(ctx, name); err != nil {
		return fmt.Errorf("clearing what Authelia keeps of %s: %w", name, err)
	}
	return nil
}

const sessionKeys = "authelia-session:*"

func (s Stores) sessions(ctx context.Context, name string) error {
	secret, err := os.ReadFile(s.SecretFile)
	if err != nil {
		return err
	}
	key := sha256.Sum256(bytes.TrimSpace(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	rdb := redis.NewClient(&redis.Options{Addr: s.Redis})
	defer func() { _ = rdb.Close() }()
	it := rdb.Scan(ctx, 0, sessionKeys, 1000).Iterator()
	for it.Next(ctx) {
		v, err := rdb.Get(ctx, it.Val()).Bytes()
		if errors.Is(err, redis.Nil) { // ended meanwhile
			continue
		}
		if err != nil {
			return err
		}
		if len(v) < gcm.NonceSize() {
			continue
		}
		plain, err := gcm.Open(nil, v[:gcm.NonceSize()], v[gcm.NonceSize():], nil)
		if err != nil { // made with another secret: Authelia cannot open it either
			continue
		}
		of, err := names(plain)
		if err != nil {
			return err
		}
		for _, n := range of {
			if strings.ToLower(n) == name {
				if err := rdb.Del(ctx, it.Val()).Err(); err != nil {
					return err
				}
				break
			}
		}
	}
	return it.Err()
}

// names is whom a session speaks for, or is setting a password for: a
// msgpack map whose UserSession is JSON.
func names(plain []byte) ([]string, error) {
	_, rest, ok := bytes.Cut(plain, []byte("UserSession"))
	if !ok {
		return nil, nil
	}
	i := bytes.IndexByte(rest, '{')
	if i < 0 {
		return nil, errors.New("a session in a form not known here")
	}
	var u struct {
		Username              *string
		PasswordResetUsername *string
	}
	if err := json.NewDecoder(bytes.NewReader(rest[i:])).Decode(&u); err != nil || u.Username == nil {
		return nil, errors.New("a session in a form not known here")
	}
	out := []string{*u.Username}
	if u.PasswordResetUsername != nil {
		out = append(out, *u.PasswordResetUsername)
	}
	return out, nil
}

// What stays: the log of logins, and a ban, which is a protection.
var kept = map[string]bool{"authentication_logs": true, "banned_user": true}

// rows deletes the name's rows from every table that has a username, or a
// subject, OAuth's identifier of a user. The tables are asked for, not
// listed, so that one a later Authelia adds is not missed.
func (s Stores) rows(ctx context.Context, name string) error {
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: s.DB}).EscapedPath()+"?mode=rw&_txlock=immediate&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	const subjects = "SELECT identifier FROM user_opaque_identifier WHERE lower(username) = ?"
	// The identifiers go last: the tables by subject are found through them.
	for _, by := range []struct{ column, where string }{
		{"subject", "subject IN (" + subjects + ")"},
		{"username", "lower(username) = ?"},
	} {
		tables, err := withColumn(ctx, tx, by.column)
		if err != nil {
			return err
		}
		if len(tables) == 0 {
			return fmt.Errorf("no table has a %s: not the database known here", by.column)
		}
		for _, t := range tables {
			if kept[t] {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM "`+t+`" WHERE `+by.where, name); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func withColumn(ctx context.Context, tx *sql.Tx, column string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.name FROM sqlite_master m JOIN pragma_table_info(m.name) c
		WHERE m.type = 'table' AND c.name = ? ORDER BY m.name`, column)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
