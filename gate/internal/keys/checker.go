package keys

import (
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Checker stands where nginx's auth_request asks. A Bearer that starts with
// Prefix is one of ours and answered here: 200 with the account in
// Remote-User, as Authelia gives it, or 401. Anything else (a session, an
// OAuth token, Basic) goes to Next, Authelia, as it came.
type Checker struct {
	Keys  string // the keys file
	Users string // Authelia's users.yml
	Next  http.Handler
	Now   func() time.Time

	mu         sync.Mutex
	keysSeen   stamp
	usersSeen  stamp
	byHash     map[string]Key
	users      map[string]Account
	keysFailed bool
}

// stamp tells whether a file changed since it was read.
type stamp struct {
	ok    bool
	ino   uint64
	size  int64
	mtime int64
}

func stampOf(path string) stamp {
	fi, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	s := stamp{ok: true, size: fi.Size(), mtime: fi.ModTime().UnixNano()}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		s.ino = st.Ino
	}
	return s
}

// bearer is the key in an Authorization header, when it is one of ours.
func bearer(h string) (string, bool) {
	scheme, token, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, strings.HasPrefix(token, Prefix)
}

func (c *Checker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key, ours := bearer(r.Header.Get("Authorization"))
	if !ours {
		c.Next.ServeHTTP(w, r)
		return
	}
	acc, ok := c.Check(key)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		http.Error(w, "401 Unauthorized", http.StatusUnauthorized)
		return
	}
	h := w.Header()
	h.Set("Remote-User", acc.Name)
	h.Set("Remote-Name", acc.DisplayName)
	h.Set("Remote-Email", acc.Email)
	h.Set("Remote-Groups", strings.Join(acc.Groups, ","))
	w.WriteHeader(http.StatusOK)
}

// Check says whose a key is, when it passes: kept, not past its end, its
// account in users.yml and not disabled.
func (c *Checker) Check(key string) (Account, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.reload() {
		return Account{}, false
	}
	k, ok := c.byHash[Hash(key)]
	if !ok {
		return Account{}, false
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	if !now().Before(k.Ends) {
		return Account{}, false
	}
	acc, ok := c.users[k.Account]
	if !ok || acc.Disabled {
		return Account{}, false
	}
	return acc, true
}

// reload reads what changed. A file it cannot read leaves no key passing,
// and is read again at the next request.
func (c *Checker) reload() bool {
	if s := stampOf(c.Keys); s != c.keysSeen || c.keysFailed {
		ks, err := Store{Path: c.Keys}.Load()
		if err != nil {
			log.Printf("gate-keys: %v", err)
			c.keysFailed, c.byHash = true, nil
			return false
		}
		c.keysFailed = false
		c.byHash = make(map[string]Key, len(ks))
		for _, k := range ks {
			c.byHash[k.SHA256] = k
		}
		c.keysSeen = s
	}
	if s := stampOf(c.Users); s != c.usersSeen || c.users == nil {
		us, err := LoadUsers(c.Users)
		if err != nil {
			log.Printf("gate-keys: %v", err)
			c.users, c.usersSeen = nil, stamp{}
			return false
		}
		c.users, c.usersSeen = us, s
	}
	return true
}
