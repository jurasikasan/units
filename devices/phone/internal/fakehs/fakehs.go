// Package fakehs is the far end of the tests: an in-process homeserver that
// speaks the part of Matrix the phone host speaks — the client-server API
// (masquerading by the appservice's token and ?user_id=, or a person's own
// token), the appservice push (transactions, in order, retried), and the
// Synapse-compatible admin room delete. Real servers are for the showcase;
// check.sh needs no docker.
package fakehs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HS is one fake homeserver.
type HS struct {
	Server  string // server_name
	ASToken string
	HSToken string
	Sender  string // the appservice's sender_localpart
	Prefix  string // the appservice's exclusive namespace: localparts starting with it

	srv *httptest.Server

	mu       sync.Mutex
	asURL    string
	seq      int
	users    map[string]string // registered user → display name
	people   map[string]string // a person's token → user
	admins   map[string]bool
	rooms    map[string]*room
	acct     map[string]map[string]json.RawMessage            // user → type → content
	roomAcct map[string]map[string]map[string]json.RawMessage // user → room → type → content
	presence map[string][2]string                             // user → presence, status_msg
	noPres   bool                                             // presence disabled: every presence call refused
	queue    []map[string]any
	wake     chan struct{}
	pushed   int
	closed   chan struct{}
}

type room struct {
	id      string
	events  []map[string]any
	members map[string]string // user → membership
	name    string
	power   map[string]int // the power levels' users; the creator is above them (room version 12)
	creator string
}

// New starts a fake homeserver. Its URL is URL(); the appservice is told
// where to push with SetAppService.
func New(server, asToken, hsToken, sender, prefix string) *HS {
	h := &HS{Server: server, ASToken: asToken, HSToken: hsToken, Sender: sender, Prefix: prefix,
		users: map[string]string{}, people: map[string]string{}, admins: map[string]bool{}, rooms: map[string]*room{},
		acct: map[string]map[string]json.RawMessage{}, roomAcct: map[string]map[string]map[string]json.RawMessage{}, presence: map[string][2]string{},
		wake: make(chan struct{}, 1), closed: make(chan struct{})}
	h.users["@"+sender+":"+server] = sender
	h.srv = httptest.NewServer(http.HandlerFunc(h.serve))
	go h.pusher()
	return h
}

// URL is where its client-server API is.
func (h *HS) URL() string { return h.srv.URL }

// Close stops it.
func (h *HS) Close() {
	close(h.closed)
	h.srv.Close()
}

// SetAppService is where transactions are pushed (the registration's url).
func (h *HS) SetAppService(url string) {
	h.mu.Lock()
	h.asURL = url
	h.mu.Unlock()
	h.poke()
}

// MakeAdmin makes a user a server admin, as the showcase's setup makes the
// appservice's sender one.
func (h *HS) MakeAdmin(user string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.admins[user] = true
}

// Person registers someone outside the namespace, as Element would, and
// gives their access token.
func (h *HS) Person(local, name string) (user, token string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	user = "@" + local + ":" + h.Server
	token = "person-" + local
	h.users[user] = name
	h.people[token] = user
	return user, token
}

// Presence is the user's presence and status message as last set; ""
// when never set.
func (h *HS) Presence(user string) (presence, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.presence[user]
	return p[0], p[1]
}

// Lapse forgets every presence, as a homeserver's idle timeout would.
func (h *HS) Lapse() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.presence = map[string][2]string{}
}

// DisablePresence makes every presence call refused, as a homeserver with
// presence turned off answers.
func (h *HS) DisablePresence() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.noPres = true
}

// Pushed is how many events reached the appservice.
func (h *HS) Pushed() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pushed
}

// Exists: the room is on the server (not deleted).
func (h *HS) Exists(roomID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rooms[roomID] != nil
}

func (h *HS) poke() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// pusher sends what happened to the appservice, one transaction at a time,
// in order; a refused or failed one is sent again.
func (h *HS) pusher() {
	txn := 0
	for {
		select {
		case <-h.closed:
			return
		case <-h.wake:
		case <-time.After(200 * time.Millisecond):
		}
		for {
			h.mu.Lock()
			if h.asURL == "" || len(h.queue) == 0 {
				h.mu.Unlock()
				break
			}
			batch := h.queue
			to := h.asURL
			h.mu.Unlock()
			txn++
			body, _ := json.Marshal(map[string]any{"events": batch})
			req, _ := http.NewRequest(http.MethodPut, strings.TrimRight(to, "/")+"/_matrix/app/v1/transactions/"+strconv.Itoa(txn), bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+h.HSToken)
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil || resp.StatusCode != http.StatusOK {
				if resp != nil {
					_ = resp.Body.Close()
				}
				txn-- // the same transaction again
				select {
				case <-h.closed:
					return
				case <-time.After(100 * time.Millisecond):
				}
				continue
			}
			_ = resp.Body.Close()
			h.mu.Lock()
			h.queue = h.queue[len(batch):]
			h.pushed += len(batch)
			h.mu.Unlock()
		}
	}
}

// append records an event in a room and queues it for the appservice;
// under mu.
func (h *HS) append(r *room, sender, typ string, stateKey *string, content map[string]any) map[string]any {
	h.seq++
	e := map[string]any{"event_id": fmt.Sprintf("$e%d", h.seq), "room_id": r.id, "sender": sender, "type": typ,
		"content": content, "origin_server_ts": time.Now().UnixMilli() + int64(h.seq), "unsigned": map[string]any{}}
	if stateKey != nil {
		e["state_key"] = *stateKey
	}
	r.events = append(r.events, e)
	h.queue = append(h.queue, clone(e))
	h.poke()
	return e
}

func clone(e map[string]any) map[string]any {
	raw, _ := json.Marshal(e)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func strp(s string) *string { return &s }

type fail struct {
	code    int
	errcode string
	msg     string
}

func (f *fail) Error() string { return f.errcode + " " + f.msg }

func failf(code int, errcode, format string, a ...any) *fail {
	return &fail{code, errcode, fmt.Sprintf(format, a...)}
}

func (h *HS) serve(w http.ResponseWriter, r *http.Request) {
	var segs []string
	for _, s := range strings.Split(strings.Trim(r.URL.EscapedPath(), "/"), "/") {
		u, err := url.PathUnescape(s)
		if err != nil {
			u = s
		}
		segs = append(segs, u)
	}
	var body map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body == nil {
		body = map[string]any{}
	}
	out, err := h.route(r, segs, body)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		f, ok := err.(*fail)
		if !ok {
			f = failf(500, "M_UNKNOWN", "%v", err)
		}
		w.WriteHeader(f.code)
		_ = json.NewEncoder(w).Encode(map[string]string{"errcode": f.errcode, "error": f.msg})
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

// who is the caller: the appservice as ?user_id= (or its sender), or a
// person by their token.
func (h *HS) who(r *http.Request) (string, bool, error) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if tok == h.ASToken {
		u := r.URL.Query().Get("user_id")
		if u == "" {
			u = "@" + h.Sender + ":" + h.Server
		}
		if u != "@"+h.Sender+":"+h.Server && !h.inNamespace(u) {
			return "", false, failf(403, "M_EXCLUSIVE", "%s is not the appservice's", u)
		}
		return u, true, nil
	}
	if u, ok := h.people[tok]; ok {
		return u, false, nil
	}
	return "", false, failf(401, "M_UNKNOWN_TOKEN", "unknown token")
}

func (h *HS) inNamespace(u string) bool {
	return strings.HasPrefix(u, "@"+h.Prefix) && strings.HasSuffix(u, ":"+h.Server)
}

func (h *HS) route(r *http.Request, segs []string, body map[string]any) (any, error) {
	path := strings.Join(segs, "/")
	if path == "_matrix/client/versions" {
		return map[string]any{"versions": []string{"v1.11"}}, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	me, isAS, err := h.who(r)
	if err != nil {
		return nil, err
	}
	switch {
	case len(segs) >= 4 && segs[0] == "_synapse" && segs[1] == "admin" && segs[2] == "v2" && segs[3] == "rooms" && r.Method == http.MethodDelete && len(segs) == 5:
		return h.adminDelete(me, segs[4])
	case len(segs) < 4 || segs[0] != "_matrix" || segs[1] != "client" || segs[2] != "v3":
		return nil, failf(404, "M_UNRECOGNIZED", "%s %s", r.Method, path)
	}
	s := segs[3:]
	m := r.Method
	switch {
	case s[0] == "register" && m == http.MethodPost:
		if !isAS || body["type"] != "m.login.application_service" {
			return nil, failf(403, "M_FORBIDDEN", "only the appservice registers here")
		}
		u := "@" + fmt.Sprint(body["username"]) + ":" + h.Server
		if !h.inNamespace(u) {
			return nil, failf(400, "M_EXCLUSIVE", "%s is outside the namespace", u)
		}
		if _, ok := h.users[u]; ok {
			return nil, failf(400, "M_USER_IN_USE", "taken")
		}
		h.users[u] = ""
		return map[string]any{"user_id": u}, nil
	case s[0] == "profile" && len(s) >= 2:
		u := s[1]
		if _, ok := h.users[u]; !ok {
			return nil, failf(404, "M_NOT_FOUND", "no such user")
		}
		if m == http.MethodPut && len(s) == 3 && s[2] == "displayname" {
			if u != me {
				return nil, failf(403, "M_FORBIDDEN", "not yours")
			}
			h.users[u] = fmt.Sprint(body["displayname"])
			return map[string]any{}, nil
		}
		return map[string]any{"displayname": h.users[u]}, nil
	case s[0] == "presence" && len(s) == 3 && s[2] == "status":
		if h.noPres {
			return nil, failf(403, "M_FORBIDDEN", "Presence is disabled on this server")
		}
		u := s[1]
		if m == http.MethodPut {
			if u != me {
				return nil, failf(403, "M_FORBIDDEN", "not yours")
			}
			st, _ := body["status_msg"].(string)
			h.presence[u] = [2]string{fmt.Sprint(body["presence"]), st}
			return map[string]any{}, nil
		}
		p, ok := h.presence[u]
		if !ok {
			return nil, failf(404, "M_NOT_FOUND", "no presence")
		}
		return map[string]any{"presence": p[0], "status_msg": p[1]}, nil
	case s[0] == "createRoom" && m == http.MethodPost:
		return h.createRoom(me, body)
	case s[0] == "joined_rooms":
		var out []string
		for id, rm := range h.rooms {
			if rm.members[me] == "join" {
				out = append(out, id)
			}
		}
		sort.Strings(out)
		if out == nil {
			out = []string{}
		}
		return map[string]any{"joined_rooms": out}, nil
	case s[0] == "join" && len(s) == 2 && m == http.MethodPost:
		return h.join(me, s[1])
	case s[0] == "user" && len(s) >= 4:
		if s[1] != me {
			return nil, failf(403, "M_FORBIDDEN", "not yours")
		}
		if s[2] == "account_data" && len(s) == 4 {
			return h.accountData(m, me, "", s[3], body)
		}
		if s[2] == "rooms" && len(s) == 6 && s[4] == "account_data" {
			return h.accountData(m, me, s[3], s[5], body)
		}
	case s[0] == "rooms" && len(s) >= 3:
		return h.roomCall(m, me, s[1], s[2:], body)
	}
	return nil, failf(404, "M_UNRECOGNIZED", "%s %s", m, path)
}

func (h *HS) accountData(m, me, roomID, typ string, body map[string]any) (any, error) {
	if roomID != "" {
		if h.roomAcct[me] == nil {
			h.roomAcct[me] = map[string]map[string]json.RawMessage{}
		}
		if h.roomAcct[me][roomID] == nil {
			h.roomAcct[me][roomID] = map[string]json.RawMessage{}
		}
	}
	store := h.acct[me]
	if roomID != "" {
		store = h.roomAcct[me][roomID]
	} else if store == nil {
		store = map[string]json.RawMessage{}
		h.acct[me] = store
	}
	if m == http.MethodPut {
		raw, _ := json.Marshal(body)
		store[typ] = raw
		return map[string]any{}, nil
	}
	raw, ok := store[typ]
	if !ok {
		return nil, failf(404, "M_NOT_FOUND", "no account data %s", typ)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

func (h *HS) createRoom(me string, body map[string]any) (any, error) {
	h.seq++
	r := &room{id: fmt.Sprintf("!r%d:%s", h.seq, h.Server), members: map[string]string{}, power: map[string]int{}, creator: me}
	h.rooms[r.id] = r
	h.append(r, me, "m.room.create", strp(""), map[string]any{"room_version": "12"})
	r.members[me] = "join"
	h.append(r, me, "m.room.member", strp(me), map[string]any{"membership": "join", "displayname": h.users[me]})
	h.append(r, me, "m.room.power_levels", strp(""), map[string]any{"users": map[string]any{}, "redact": 50, "users_default": 0})
	if n, ok := body["name"].(string); ok && n != "" {
		r.name = n
		h.append(r, me, "m.room.name", strp(""), map[string]any{"name": n})
	}
	direct, _ := body["is_direct"].(bool)
	invites, _ := body["invite"].([]any)
	for _, i := range invites {
		u := fmt.Sprint(i)
		if _, ok := h.users[u]; !ok {
			return nil, failf(400, "M_INVALID_PARAM", "no such user %s", u)
		}
		r.members[u] = "invite"
		c := map[string]any{"membership": "invite", "displayname": h.users[u]}
		if direct {
			c["is_direct"] = true
		}
		h.append(r, me, "m.room.member", strp(u), c)
	}
	return map[string]any{"room_id": r.id}, nil
}

func (h *HS) join(me, roomID string) (any, error) {
	r := h.rooms[roomID]
	if r == nil {
		return nil, failf(404, "M_NOT_FOUND", "no room %s", roomID)
	}
	switch r.members[me] {
	case "join":
		return map[string]any{"room_id": roomID}, nil
	case "invite":
	default:
		return nil, failf(403, "M_FORBIDDEN", "%s is not invited to %s", me, roomID)
	}
	r.members[me] = "join"
	h.append(r, me, "m.room.member", strp(me), map[string]any{"membership": "join", "displayname": h.users[me]})
	return map[string]any{"room_id": roomID}, nil
}

func (h *HS) roomCall(m, me, roomID string, s []string, body map[string]any) (any, error) {
	r := h.rooms[roomID]
	if r == nil {
		return nil, failf(404, "M_NOT_FOUND", "no room %s", roomID)
	}
	if s[0] == "join" && m == http.MethodPost {
		return h.join(me, roomID)
	}
	if r.members[me] != "join" {
		return nil, failf(403, "M_FORBIDDEN", "%s is not in %s", me, roomID)
	}
	switch {
	case s[0] == "leave" && m == http.MethodPost:
		r.members[me] = "leave"
		h.append(r, me, "m.room.member", strp(me), map[string]any{"membership": "leave"})
		return map[string]any{}, nil
	case s[0] == "invite" && m == http.MethodPost:
		u := fmt.Sprint(body["user_id"])
		r.members[u] = "invite"
		h.append(r, me, "m.room.member", strp(u), map[string]any{"membership": "invite", "displayname": h.users[u]})
		return map[string]any{}, nil
	case s[0] == "send" && len(s) == 3 && m == http.MethodPut:
		e := h.append(r, me, s[1], nil, body)
		return map[string]any{"event_id": e["event_id"]}, nil
	case s[0] == "redact" && len(s) == 3 && m == http.MethodPut:
		var orig map[string]any
		for _, e := range r.events {
			if e["event_id"] == s[1] {
				orig = e
			}
		}
		if orig == nil {
			return nil, failf(404, "M_NOT_FOUND", "no event %s", s[1])
		}
		if orig["sender"] != me && me != r.creator && r.power[me] < 50 {
			return nil, failf(403, "M_FORBIDDEN", "%s may not redact %s", me, s[1])
		}
		red := h.append(r, me, "m.room.redaction", nil, map[string]any{"redacts": s[1]})
		red["redacts"] = s[1]
		orig["content"] = map[string]any{}
		orig["unsigned"] = map[string]any{"redacted_because": clone(red)}
		return map[string]any{"event_id": red["event_id"]}, nil
	case s[0] == "messages" && m == http.MethodGet:
		const limit = 50 // the most a page carries here, whatever was asked
		chunk := []map[string]any{}
		for i := len(r.events) - 1; i >= 0 && len(chunk) < limit; i-- {
			chunk = append(chunk, h.bundled(r, r.events[i]))
		}
		return map[string]any{"chunk": chunk, "start": "s"}, nil
	case s[0] == "event" && len(s) == 2:
		for _, e := range r.events {
			if e["event_id"] == s[1] {
				return h.bundled(r, e), nil
			}
		}
		return nil, failf(404, "M_NOT_FOUND", "no event %s", s[1])
	case s[0] == "joined_members":
		joined := map[string]any{}
		for u, ms := range r.members {
			if ms == "join" {
				joined[u] = map[string]any{"display_name": h.users[u]}
			}
		}
		return map[string]any{"joined": joined}, nil
	case s[0] == "state" && len(s) >= 2 && s[1] == "m.room.name" && m == http.MethodPut:
		r.name, _ = body["name"].(string)
		return map[string]any{"event_id": h.append(r, me, "m.room.name", strp(""), body)["event_id"]}, nil
	case s[0] == "state" && len(s) >= 2:
		switch s[1] {
		case "m.room.name":
			if r.name == "" {
				return nil, failf(404, "M_NOT_FOUND", "no name")
			}
			return map[string]any{"name": r.name}, nil
		case "m.room.create": // asked with ?format=event: the whole event
			return clone(r.events[0]), nil
		case "m.room.power_levels":
			users := map[string]any{}
			for u, l := range r.power {
				users[u] = l
			}
			return map[string]any{"users": users, "redact": 50, "users_default": 0}, nil
		}
		return nil, failf(404, "M_NOT_FOUND", "no state %s", s[1])
	case s[0] == "read_markers" && m == http.MethodPost:
		if fr, ok := body["m.fully_read"].(string); ok && fr != "" {
			return h.accountData(http.MethodPut, me, roomID, "m.fully_read", map[string]any{"event_id": fr})
		}
		return map[string]any{}, nil
	}
	return nil, failf(404, "M_UNRECOGNIZED", "%s rooms/%s/%s", m, roomID, strings.Join(s, "/"))
}

// bundled is an event as a reader gets it: the latest edit of a message by
// its own sender carried whole in unsigned.m.relations.m.replace, as Synapse
// and tuwunel (bundle_edits) do.
func (h *HS) bundled(r *room, e map[string]any) map[string]any {
	out := clone(e)
	if e["type"] != "m.room.message" {
		return out
	}
	var latest map[string]any
	for _, x := range r.events {
		c, _ := x["content"].(map[string]any)
		rel, _ := c["m.relates_to"].(map[string]any)
		if rel != nil && rel["rel_type"] == "m.replace" && rel["event_id"] == e["event_id"] && x["sender"] == e["sender"] {
			latest = x
		}
	}
	if latest != nil {
		u, _ := out["unsigned"].(map[string]any)
		if u == nil {
			u = map[string]any{}
		}
		if _, red := u["redacted_because"]; !red {
			u["m.relations"] = map[string]any{"m.replace": clone(latest)}
			out["unsigned"] = u
		}
	}
	return out
}

func (h *HS) adminDelete(me, roomID string) (any, error) {
	if !h.admins[me] {
		return nil, failf(403, "M_FORBIDDEN", "%s is not a server admin", me)
	}
	r := h.rooms[roomID]
	if r == nil {
		return nil, failf(404, "M_NOT_FOUND", "no room %s", roomID)
	}
	// The members are put out locally and nothing is pushed: tuwunel
	// (v2.1.0) purges a room this way, its leaves failing "remotely" and
	// reaching no appservice. Whoever deletes must tell the members itself.
	for u := range r.members {
		r.members[u] = "leave"
	}
	delete(h.rooms, roomID)
	return map[string]any{"delete_id": "d-" + strings.TrimPrefix(roomID, "!")}, nil
}
