// Package admin is the admin's HTTP door: accounts and API keys made and
// removed from an application's own page, over what gate-user does.
//
// Who asks is found here, not taken from a header: the port is open to every
// container on gate's network, and a header is anyone's to write. The door
// hands the request's cookie to Authelia itself and believes its answer. No
// Authorization is looked at, so neither an API key nor a token passes.
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jurasikasan/units/gate/internal/accounts"
	"github.com/jurasikasan/units/gate/internal/keys"
)

// Path is where a site includes nginx/admin.conf.
const Path = "/gate/api/"

const maxBody = 64 << 10

// Door answers under Path.
type Door struct {
	book     accounts.Book
	authelia string          // http://host:port
	site     string          // the site's public base, GATE_URL
	admins   map[string]bool // lowercase account names
	client   *http.Client
	mux      *http.ServeMux
}

// New is a door for the accounts named in admins, comma separated; with
// none, it is closed to everyone.
func New(book accounts.Book, authelia, site, admins string) *Door {
	d := &Door{book: book, authelia: authelia, site: strings.TrimSuffix(site, "/"), admins: map[string]bool{}, mux: http.NewServeMux(),
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	for a := range strings.SplitSeq(admins, ",") {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			d.admins[a] = true
		}
	}
	d.mux.HandleFunc("GET "+Path+"accounts", d.list)
	d.mux.HandleFunc("POST "+Path+"accounts", d.add)
	d.mux.HandleFunc("DELETE "+Path+"accounts/{account}", d.remove)
	d.mux.HandleFunc("POST "+Path+"accounts/{account}/keys", d.addKey)
	d.mux.HandleFunc("DELETE "+Path+"accounts/{account}/keys/{key}", d.removeKey)
	d.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		problem(w, http.StatusNotFound, "no such request here: "+r.Method+" "+r.URL.Path)
	})
	return d
}

type whoKey struct{}

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	who, err := d.session(r)
	if err != nil {
		log.Printf("gate-keys: asking Authelia: %v", err)
		problem(w, http.StatusBadGateway, "gate could not check who is asking")
		return
	}
	if who == "" {
		problem(w, http.StatusUnauthorized, "log in first")
		return
	}
	if !d.admins[who] {
		problem(w, http.StatusForbidden, who+" does not manage accounts here")
		return
	}
	// An admin removed a moment ago is refused before Authelia has noticed.
	there, err := d.book.List()
	if err != nil {
		fail(w, err)
		return
	}
	for _, a := range there {
		if a.Name == who && !a.Disabled {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			d.mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), whoKey{}, who)))
			return
		}
	}
	problem(w, http.StatusUnauthorized, "log in first")
}

// session is whose session the request carries, "" when nobody's.
func (d *Door) session(r *http.Request) (string, error) {
	cookie := r.Header.Values("Cookie")
	if len(cookie) == 0 {
		return "", nil
	}
	ask, err := http.NewRequestWithContext(r.Context(), http.MethodGet, d.authelia+"/auth/api/authz/auth-request", nil)
	if err != nil {
		return "", err
	}
	ask.Header["Cookie"] = cookie
	ask.Header.Set("X-Original-Method", r.Method)
	ask.Header.Set("X-Original-URL", d.site+r.URL.EscapedPath())
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		ask.Header.Set("X-Forwarded-For", v)
	}
	res, err := d.client.Do(ask)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxBody))
	switch res.StatusCode {
	case http.StatusOK:
		return strings.ToLower(res.Header.Get("Remote-User")), nil
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusFound:
		return "", nil
	}
	return "", errors.New("it answered " + res.Status)
}

type keyView struct {
	Name string    `json:"name"`
	Made time.Time `json:"made"`
	Ends time.Time `json:"ends"`
	Key  string    `json:"key,omitempty"` // only in the answer that made it
}

type accountView struct {
	Name        string    `json:"name"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Keys        []keyView `json:"keys"`
}

func view(a keys.Account) accountView {
	return accountView{Name: a.Name, Email: a.Email, DisplayName: a.DisplayName, Keys: []keyView{}}
}

func viewKey(k keys.Key) keyView {
	return keyView{Name: k.Name, Made: k.Made.UTC(), Ends: k.Ends.UTC()}
}

func (d *Door) list(w http.ResponseWriter, _ *http.Request) {
	as, err := d.book.List()
	if err != nil {
		fail(w, err)
		return
	}
	ks, err := d.book.Keys().Load()
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]accountView, 0, len(as))
	for _, a := range as {
		v := view(a)
		for _, k := range ks {
			if k.Account == a.Name {
				v.Keys = append(v.Keys, viewKey(k))
			}
		}
		out = append(out, v)
	}
	answer(w, http.StatusOK, map[string]any{"accounts": out})
}

func (d *Door) add(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
	}
	if !read(w, r, &in) {
		return
	}
	a, err := accounts.New(in.Name, in.Email, in.DisplayName)
	if err == nil {
		err = d.book.Add(a, "") // a random password nobody sees
	}
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusCreated, view(a))
}

func (d *Door) remove(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(r.PathValue("account"))
	if name == r.Context().Value(whoKey{}) {
		problem(w, http.StatusConflict, "this is your own account; another admin can remove it")
		return
	}
	if _, err := d.book.Remove(name); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (d *Door) addKey(w http.ResponseWriter, r *http.Request) {
	in := struct {
		Name string  `json:"name"`
		Days float64 `json:"days"`
	}{Days: accounts.DefaultDays}
	if !read(w, r, &in) {
		return
	}
	key, kept, err := d.book.AddKey(r.PathValue("account"), in.Name, in.Days)
	if err != nil {
		fail(w, err)
		return
	}
	v := viewKey(kept)
	v.Key = key
	answer(w, http.StatusCreated, v)
}

func (d *Door) removeKey(w http.ResponseWriter, r *http.Request) {
	if err := d.book.Keys().Remove(strings.ToLower(r.PathValue("account")), r.PathValue("key")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// read takes a JSON body. Only application/json: a form on another site can
// post the types a browser sends without asking, and this is not one.
func read(w http.ResponseWriter, r *http.Request, into any) bool {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		problem(w, http.StatusUnsupportedMediaType, "the body is to be application/json")
		return false
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(into)
	if err == nil {
		if _, more := dec.Token(); !errors.Is(more, io.EOF) {
			err = errors.New("more than one value")
		}
	}
	if err != nil {
		problem(w, http.StatusBadRequest, "the body is not what is asked for: "+strings.TrimPrefix(err.Error(), "json: "))
		return false
	}
	return true
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fail words a refusal; anything else is gate's own trouble, for its log.
func fail(w http.ResponseWriter, err error) {
	var e *keys.Error
	if !errors.As(err, &e) {
		log.Printf("gate-keys: %v", err)
		problem(w, http.StatusInternalServerError, "gate could not do it; its log says why")
		return
	}
	status := map[keys.Kind]int{
		keys.Invalid: http.StatusBadRequest, keys.Missing: http.StatusNotFound, keys.Taken: http.StatusConflict,
	}[e.Kind]
	problem(w, status, e.Error())
}

// problem is RFC 9457's.
func problem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"title": http.StatusText(status), "status": status, "detail": detail})
}
