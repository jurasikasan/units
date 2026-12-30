package phone

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// The host (CONTRACT §1): many phones in one process, one appservice on
// the network. Phones are made through PUT /phones/{id} and kept in memory;
// their accounts and chats are the homeserver's, so a phone PUT again after
// a restart is the same phone with the same chats (its power back on).

// PresenceEvery is how often the host sets again the presence of every
// phone not off: homeservers let online lapse to unavailable or offline
// when nothing is heard from a user for a while (tuwunel, Synapse: minutes).
const PresenceEvery = 60 * time.Second

// DefaultPort is the host's HTTP port: its API, each phone's MCP and the
// appservice API the homeserver pushes to.
const DefaultPort = 8080

// Host carries the phones.
type Host struct {
	Net *Network
	Log *slog.Logger

	// PresenceEvery is how often presence is set again; PresenceEvery the
	// constant unless changed before Run.
	PresenceEvery time.Duration

	// Zone is the clock of a phone PUT without a timezone; AlarmGap the least
	// time between two rings of one phone; AlarmTick how often the alarms are
	// looked at; Now the clock they go by. All set before Run.
	Zone      *time.Location
	AlarmGap  time.Duration
	AlarmTick time.Duration
	Now       func() time.Time

	mu     sync.Mutex
	phones map[string]*Phone
}

// NewHost makes a host on the network.
func NewHost(n *Network, log *slog.Logger) *Host {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Host{Net: n, Log: log, PresenceEvery: PresenceEvery,
		Zone: time.UTC, AlarmGap: AlarmGap, AlarmTick: time.Second, Now: time.Now, phones: map[string]*Phone{}}
}

// Spec is what PUT /phones/{id} says.
type Spec struct {
	Name string `json:"name"`
	// Timezone is the phone's clock, an IANA name: what its alarms go by.
	// Empty: the host's.
	Timezone string `json:"timezone"`
}

// Put makes a phone, or renames one already there. Its account is made on
// the network if it has none. created: the host did not carry it.
func (h *Host) Put(ctx context.Context, phoneID string, spec Spec) (*Phone, bool, error) {
	if err := CheckID(phoneID); err != nil {
		return nil, false, err
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = phoneID
	}
	zone := h.Zone
	if spec.Timezone != "" {
		var err error
		if zone, err = LoadZone(spec.Timezone); err != nil {
			return nil, false, err
		}
	}
	if err := h.Net.Ensure(ctx, phoneID, name); err != nil {
		return nil, false, err
	}
	h.mu.Lock()
	p := h.phones[phoneID]
	created := p == nil
	if created {
		p = newPhone(h.Net, phoneID, name)
		p.host, p.zone = h, zone
		h.phones[phoneID] = p
	} else {
		p.mu.Lock()
		p.Name = name
		p.mu.Unlock()
		p.setZone(zone)
	}
	h.mu.Unlock()
	if err := p.loadRooms(ctx); err != nil {
		h.Log.Warn("phone: its chats not listed yet", "phone", phoneID, "err", err.Error())
	}
	if err := p.loadAlarms(ctx); err != nil {
		h.Log.Warn("phone: its alarms not read yet", "phone", phoneID, "err", err.Error())
	}
	h.presence(ctx, p)
	h.Log.Info("phone: put", "phone", phoneID, "user", p.User.String(), "created", created)
	return p, created, nil
}

// presence sets the phone's Matrix presence from its power (CONTRACT §2.1).
// A homeserver that refuses it (presence disabled) is logged and nothing
// more: presence is what people's clients show, never a phone's error.
func (h *Host) presence(ctx context.Context, p *Phone) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	p.presence.Lock()
	defer p.presence.Unlock()
	power := p.Power()
	if err := h.Net.SetPresence(ctx, p.User, power); err != nil {
		h.Log.Warn("phone: presence not set", "phone", p.ID, "power", power, "err", err.Error())
	}
}

// keepPresence sets again, every PresenceEvery, the presence of each phone
// not off, until ctx ends.
func (h *Host) keepPresence(ctx context.Context) {
	every := h.PresenceEvery
	if every <= 0 {
		every = PresenceEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, p := range h.all() {
				if p.Power() != Off {
					h.presence(ctx, p)
				}
			}
		}
	}
}

// Get is the phone of that id, or nil.
func (h *Host) Get(phoneID string) *Phone {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.phones[phoneID]
}

// Delete takes the phone off the host; its account and chats stay on the
// network, shown offline. false: there was none.
func (h *Host) Delete(ctx context.Context, phoneID string) bool {
	h.mu.Lock()
	p, ok := h.phones[phoneID]
	delete(h.phones, phoneID)
	h.mu.Unlock()
	if ok { // nobody answers for it now: off, to people's clients too
		p.mu.Lock()
		p.power = Off
		p.mu.Unlock()
		h.presence(ctx, p)
	}
	return ok
}

// List is every phone, by id.
func (h *Host) List() []View {
	h.mu.Lock()
	ps := make([]*Phone, 0, len(h.phones))
	for _, p := range h.phones {
		ps = append(ps, p)
	}
	h.mu.Unlock()
	out := make([]View, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.view())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (h *Host) byUser(u id.UserID) *Phone {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.phones {
		if p.User == u {
			return p
		}
	}
	return nil
}

func (h *Host) all() []*Phone {
	h.mu.Lock()
	defer h.mu.Unlock()
	ps := make([]*Phone, 0, len(h.phones))
	for _, p := range h.phones {
		ps = append(ps, p)
	}
	return ps
}

// groupDeleted: a phone of this host deleted a group; the host's other
// phones that were in it lose it from their screens. The homeserver's purge
// puts the members out without an event to the appservice (tuwunel), so the
// host tells them itself, from the members it read before the purge. A leave
// pushed later (a server that sends one) finds the room already gone.
func (h *Host) groupDeleted(by *Phone, room id.RoomID, members []Member) {
	for _, m := range members {
		p := h.byUser(id.UserID(m.ID))
		if p == nil || p == by {
			continue
		}
		if p.inRoom(room) {
			p.setRoom(room, false)
			p.changed(room)
		}
	}
}

// Run takes what the homeserver pushes, and keeps the phones' presence,
// until ctx ends.
func (h *Host) Run(ctx context.Context) {
	go h.keepPresence(ctx)
	go h.keepAlarms(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case evt := <-h.Net.Events():
			h.handle(ctx, evt)
		}
	}
}

// handle is one pushed event: an invite to a phone is accepted (a phone is
// in the chats it is added to, a DM marked as one); a message, an edit, a
// deletion or a renamed chat changes the screens of the phones in it — not
// the sender's own. A chat with nothing written in it is no news: joined or
// renamed, it only stands on the screen.
func (h *Host) handle(ctx context.Context, evt *event.Event) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch evt.Type {
	case event.StateMember:
		if evt.StateKey == nil {
			return
		}
		who := id.UserID(*evt.StateKey)
		if !h.Net.IsPhone(who) {
			return
		}
		mc := evt.Content.AsMember()
		p := h.byUser(who)
		switch mc.Membership {
		case event.MembershipInvite:
			if err := h.Net.Join(ctx, who, evt.RoomID); err != nil {
				h.Log.Warn("phone: an invite not taken", "user", who.String(), "room", evt.RoomID.String(), "err", err.Error())
				return
			}
			if mc.IsDirect {
				if err := h.Net.MarkDirect(ctx, who, evt.Sender, evt.RoomID); err != nil {
					h.Log.Warn("phone: a DM not marked", "user", who.String(), "room", evt.RoomID.String(), "err", err.Error())
				}
			}
			if p != nil {
				p.setRoom(evt.RoomID, true)
				p.changedIfWritten(ctx, evt.RoomID)
			}
		case event.MembershipJoin:
			if p != nil {
				p.setRoom(evt.RoomID, true)
			}
		case event.MembershipLeave, event.MembershipBan:
			if p != nil {
				was := p.inRoom(evt.RoomID)
				p.setRoom(evt.RoomID, false)
				if was && evt.Sender != who {
					p.changed(evt.RoomID) // put out of it, or the group deleted
				}
			}
		}
	case event.EventMessage, event.EventRedaction, event.StateRoomName:
		ps := h.all()
		known := false
		for _, p := range ps {
			known = known || p.inRoom(evt.RoomID)
		}
		if !known { // joined by a way the host did not see: ask again
			for _, p := range ps {
				_ = p.loadRooms(ctx)
			}
		}
		for _, p := range ps {
			if p.inRoom(evt.RoomID) && p.User != evt.Sender {
				if evt.Type == event.StateRoomName {
					p.changedIfWritten(ctx, evt.RoomID)
				} else {
					p.changed(evt.RoomID)
				}
			}
		}
	}
}

// Handler is the host's HTTP side.
func (h *Host) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /phones/{id}", func(w http.ResponseWriter, r *http.Request) {
		var spec Spec
		if r.ContentLength != 0 {
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&spec); err != nil && !errors.Is(err, io.EOF) {
				writeErr(w, http.StatusBadRequest, "bad_argument: "+err.Error())
				return
			}
		}
		if err := CheckID(r.PathValue("id")); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_argument: "+err.Error())
			return
		}
		p, created, err := h.Put(r.Context(), r.PathValue("id"), spec)
		if err != nil {
			code := http.StatusBadGateway
			if strings.HasPrefix(err.Error(), "bad_argument") {
				code = http.StatusBadRequest
			}
			writeErr(w, code, matrixErr(err))
			return
		}
		code := http.StatusOK
		if created {
			code = http.StatusCreated
		}
		writeJSON(w, code, p.view())
	})
	mux.HandleFunc("GET /phones", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, h.List()) })
	mux.HandleFunc("GET /phones/{id}", func(w http.ResponseWriter, r *http.Request) {
		if p := h.Get(r.PathValue("id")); p != nil {
			writeJSON(w, http.StatusOK, p.view())
			return
		}
		writeErr(w, http.StatusNotFound, "not_found: no phone "+r.PathValue("id"))
	})
	mux.HandleFunc("DELETE /phones/{id}", func(w http.ResponseWriter, r *http.Request) {
		if h.Delete(r.Context(), r.PathValue("id")) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeErr(w, http.StatusNotFound, "not_found: no phone "+r.PathValue("id"))
	})
	mux.HandleFunc("/phones/{id}/mcp", func(w http.ResponseWriter, r *http.Request) {
		if p := h.Get(r.PathValue("id")); p != nil {
			p.mcp.ServeHTTP(w, r)
			return
		}
		writeErr(w, http.StatusNotFound, "not_found: no phone "+r.PathValue("id"))
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.Handle("/_matrix/", h.Net.Router())
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
