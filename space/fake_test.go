package space

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jurasikasan/units/shared/events"
)

// memStore is the Store in memory, as PGStore behaves.
type memStore struct {
	mu   sync.Mutex
	locs map[string]Location
	occ  map[string]Occupant
	th   map[string]Thing
	now  time.Time
}

func newMemStore(ls ...Location) *memStore {
	m := &memStore{locs: map[string]Location{}, occ: map[string]Occupant{}, th: map[string]Thing{}, now: time.Unix(1795813200, 0).UTC()}
	for _, l := range ls {
		m.locs[l.Name] = l
	}
	return m
}

func (m *memStore) Locations(context.Context) ([]Location, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Location{}
	for _, l := range m.locs {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *memStore) Location(_ context.Context, name string) (Location, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.locs[name]
	if !ok {
		return Location{}, ErrNotFound
	}
	return l, nil
}

func (m *memStore) PutLocation(_ context.Context, l Location, fresh bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, there := m.locs[l.Name]
	if there && fresh {
		return false, ErrExists
	}
	m.locs[l.Name] = l
	return !there, nil
}

func (m *memStore) DeleteLocation(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.locs[name]; !ok {
		return ErrNotFound
	}
	var in InUse
	for _, n := range sortedKeys(m.occ) {
		if m.occ[n].Location == name {
			in.Occupants = append(in.Occupants, n)
		}
	}
	for _, id := range sortedKeys(m.th) {
		if m.th[id].Location == name {
			in.Things = append(in.Things, id)
		}
	}
	if len(in.Occupants)+len(in.Things) > 0 {
		return in
	}
	delete(m.locs, name)
	return nil
}

func (m *memStore) Occupants(context.Context) ([]Occupant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Occupant{}
	for _, o := range m.occ {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *memStore) Occupant(_ context.Context, name string) (Occupant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.occ[name]
	if !ok {
		return Occupant{}, ErrNotFound
	}
	return o, nil
}

func (m *memStore) PutOccupant(_ context.Context, o Occupant) (Occupant, *Occupant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.locs[o.Location]; !ok {
		return Occupant{}, nil, ErrUnknownLocation
	}
	var prev *Occupant
	if was, ok := m.occ[o.Name]; ok {
		prev = &was
	}
	m.now = m.now.Add(time.Second)
	o.Entered = m.now
	if prev != nil && prev.Location == o.Location {
		o.Entered = prev.Entered
	}
	m.occ[o.Name] = o
	return o, prev, nil
}

func (m *memStore) DeleteOccupant(_ context.Context, name string) (Occupant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.occ[name]
	if !ok {
		return Occupant{}, ErrNotFound
	}
	delete(m.occ, name)
	return o, nil
}

func (m *memStore) Things(_ context.Context, f ThingFilter) ([]Thing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Thing{}
	for _, id := range sortedKeys(m.th) {
		t := m.th[id]
		if (f.Location == "" || t.Location == f.Location) && (f.HeldBy == "" || t.HeldBy == f.HeldBy) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *memStore) Thing(_ context.Context, id string) (Thing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.th[id]
	if !ok {
		return Thing{}, ErrNotFound
	}
	return t, nil
}

func (m *memStore) PutThing(_ context.Context, t Thing) (Thing, *Thing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.locs[t.Location]; t.Location != "" && !ok {
		return Thing{}, nil, ErrUnknownLocation
	}
	var prev *Thing
	m.now = m.now.Add(time.Second)
	t.Made, t.Lies = m.now, m.now
	if was, ok := m.th[t.ID]; ok {
		prev = &was
		t.Made = was.Made
		if was.Location == t.Location {
			t.Lies = was.Lies
		}
		if t.Headers == nil {
			t.Headers = was.Headers
		}
	}
	if t.Headers == nil {
		t.Headers = map[string]string{}
	}
	m.th[t.ID] = t
	return t, prev, nil
}

func (m *memStore) DeleteThing(_ context.Context, id string) (Thing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.th[id]
	if !ok {
		return Thing{}, ErrNotFound
	}
	delete(m.th, id)
	return t, nil
}

// pubs records what space published.
type pubs struct {
	mu  sync.Mutex
	got []events.Event
}

func (p *pubs) Publish(_ context.Context, e events.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, e)
	return nil
}

func (p *pubs) said() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, e := range p.got {
		if _, ok := e.Data["body"]; ok {
			out = append(out, e.Type+" "+e.Data["body"].(string)+" "+e.Data["location"].(string))
		}
	}
	return out
}

// things is what space told of things: "type thing where", where a
// location or "held:<body>", with given's from>to.
func (p *pubs) things() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, e := range p.got {
		id, ok := e.Data["thing"].(string)
		if !ok {
			continue
		}
		where, _ := e.Data["location"].(string)
		if h, ok := e.Data["held_by"].(string); ok {
			where = "held:" + h
		}
		line := e.Type + " " + id + " " + where
		if from, ok := e.Data["from"].(string); ok {
			line += " " + from + ">" + e.Data["to"].(string)
		}
		out = append(out, line)
	}
	return out
}

// follows records which streams space follows.
type follows struct {
	mu sync.Mutex
	on map[string]bool
}

func (f *follows) Follow(_ context.Context, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.on == nil {
		f.on = map[string]bool{}
	}
	f.on[body] = true
	return nil
}

func (f *follows) Unfollow(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.on, body)
}

// packet is one pack a fake body's organ took on its ready bus.
type packet struct {
	Body, Organ string
	Pack        []Record
}

// bodies is a fake body host: GET /bodies/{name}, the ready buses, the
// mouth's targets, answering as body CONTRACT §2.4 and §2.7 say.
type bodies struct {
	t    *testing.T
	srv  *httptest.Server
	mu   sync.Mutex
	self map[string]*Self
	// holds is what each body holds, as space told it; full: it takes no gift.
	holds map[string]map[string]ToHolder
	full  map[string]bool
	// as is whom each mouth was paired as, by "mouth>target"; puts counts
	// the pairings asked for.
	as   map[string]string
	puts int
	got  []packet
	port int
	// told is what each body was told of what it holds, in order.
	told []string
}

// inShort is a thing as told: "cup (a white cup)", "phone (a phone) @url".
func inShort(g ToHolder) string {
	out := g.ID + " (" + g.Description + ")"
	if g.MCP != "" {
		out += " @" + g.MCP
	}
	return out
}

// heldTold is what was told since the last call.
func (b *bodies) heldTold() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.told
	b.told = nil
	return out
}

// now makes the body's self say what it holds; under b.mu.
func (b *bodies) now(name string) {
	s := b.self[name]
	s.Held = []Held{}
	for _, k := range sortedKeys(b.holds[name]) {
		g := b.holds[name][k]
		s.Held = append(s.Held, Held{ID: k, Description: g.Description, MCP: g.MCP})
	}
}

// acted is what a body does with its own hands when space moved a thing for it.
func (b *bodies) acted(name, tool string, g ToHolder) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if tool == "pick_up" {
		if b.holds[name] == nil {
			b.holds[name] = map[string]ToHolder{}
		}
		b.holds[name][g.ID] = g
	} else {
		delete(b.holds[name], g.ID)
	}
	b.now(name)
}

func newBodies(t *testing.T) *bodies {
	b := &bodies{t: t, self: map[string]*Self{}, holds: map[string]map[string]ToHolder{}, full: map[string]bool{}, as: map[string]string{}, port: 46000}
	m := http.NewServeMux()
	m.HandleFunc("GET /bodies/{name}", func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		s := b.self[r.PathValue("name")]
		if s == nil {
			http.Error(w, "no such body", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, s)
	})
	m.HandleFunc("POST /bodies/{name}/{organ}/in", func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		s := b.self[r.PathValue("name")]
		if s == nil {
			http.Error(w, "no such body", http.StatusNotFound)
			return
		}
		o := s.organ(r.PathValue("organ"))
		if o == nil {
			http.Error(w, "no such organ", http.StatusNotFound)
			return
		}
		if r.Header.Get("Content-Type") != "application/senml+json" {
			t.Errorf("a pack is application/senml+json, not %q", r.Header.Get("Content-Type"))
		}
		if !o.Open {
			http.Error(w, "closed", http.StatusConflict)
			return
		}
		if !o.Sense {
			http.Error(w, "no_sense", http.StatusServiceUnavailable)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var pack []Record
		if err := json.Unmarshal(raw, &pack); err != nil {
			t.Errorf("not SenML: %s", raw)
		}
		b.got = append(b.got, packet{r.PathValue("name"), r.PathValue("organ"), pack})
		writeJSON(w, http.StatusAccepted, map[string]int{"accepted": len(pack)})
	})
	m.HandleFunc("PUT /bodies/{name}/mouth/targets/{id}", func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		s := b.self[r.PathValue("name")]
		if s == nil || s.Mouth == nil {
			http.Error(w, "no mouth", http.StatusNotFound)
			return
		}
		var in struct{ To, In, As string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		s.Mouth.Targets[r.PathValue("id")] = in.To
		delete(s.Mouth.Words, r.PathValue("id"))
		if in.In != "" {
			s.Mouth.Words[r.PathValue("id")] = in.In
		}
		b.as[r.PathValue("name")+">"+r.PathValue("id")] = in.As
		b.puts++
		writeJSON(w, http.StatusCreated, s.Mouth)
	})
	m.HandleFunc("DELETE /bodies/{name}/mouth/targets/{id}", func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		s := b.self[r.PathValue("name")]
		if s == nil || s.Mouth == nil {
			http.Error(w, "no mouth", http.StatusNotFound)
			return
		}
		if _, there := s.Mouth.Targets[r.PathValue("id")]; !there {
			http.Error(w, "no such target", http.StatusNotFound)
			return
		}
		delete(s.Mouth.Targets, r.PathValue("id"))
		delete(s.Mouth.Words, r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	// held answers as body CONTRACT §2.8 does.
	held := func(pattern string, do func(w http.ResponseWriter, r *http.Request, name string)) {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			b.mu.Lock()
			defer b.mu.Unlock()
			name := r.PathValue("name")
			if b.self[name] == nil {
				http.Error(w, "no such body", http.StatusNotFound)
				return
			}
			if b.holds[name] == nil {
				b.holds[name] = map[string]ToHolder{}
			}
			do(w, r, name)
		})
	}
	held("PUT /bodies/{name}/held/{thing}", func(w http.ResponseWriter, r *http.Request, name string) {
		var g ToHolder
		_ = json.NewDecoder(r.Body).Decode(&g)
		if g.By != "" && b.full[name] {
			http.Error(w, "The hands of "+name+" are full.", http.StatusConflict)
			return
		}
		g.ID = r.PathValue("thing")
		said := name + " +" + inShort(g)
		if g.By != "" {
			said += " by " + g.By
		}
		b.told = append(b.told, said)
		g.By = ""
		b.holds[name][g.ID] = g
		b.now(name)
		w.WriteHeader(http.StatusNoContent)
	})
	held("DELETE /bodies/{name}/held/{thing}", func(w http.ResponseWriter, r *http.Request, name string) {
		id := r.PathValue("thing")
		if _, ok := b.holds[name][id]; !ok {
			http.Error(w, "not held", http.StatusNotFound)
			return
		}
		b.told = append(b.told, name+" -"+id)
		delete(b.holds[name], id)
		b.now(name)
		w.WriteHeader(http.StatusNoContent)
	})
	held("PUT /bodies/{name}/held", func(w http.ResponseWriter, r *http.Request, name string) {
		var in struct{ Things []ToHolder }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Things == nil {
			t.Errorf("PUT held: %v %v", in, err)
		}
		all := []string{}
		b.holds[name] = map[string]ToHolder{}
		for _, g := range in.Things {
			b.holds[name][g.ID] = g
			all = append(all, inShort(g))
		}
		b.told = append(b.told, name+" ="+strings.Join(all, ", "))
		b.now(name)
		w.WriteHeader(http.StatusNoContent)
	})
	held("DELETE /bodies/{name}/held", func(w http.ResponseWriter, r *http.Request, name string) {
		b.told = append(b.told, name+" untold")
		delete(b.holds, name)
		b.self[name].Held = nil
		w.WriteHeader(http.StatusNoContent)
	})
	b.srv = httptest.NewServer(m)
	t.Cleanup(b.srv.Close)
	return b
}

// make makes a body anew: its appearance the description's words, an ear
// and an eye, both with a sense behind them unless attached is false, and a
// mouth paired with nobody.
func (b *bodies) make(name, description string, attached bool) *Self {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.port += 4
	s := &Self{Name: name,
		Ears:  []Organ{{AudioIn: "bodies:" + itoa(b.port), HearingIn: b.srv.URL + "/bodies/" + name + "/ear/in", Open: true, Sense: attached}},
		Eyes:  []Organ{{VideoIn: "bodies:" + itoa(b.port+2), Open: true, Sense: attached}},
		Mouth: &Mouth{Open: true, Targets: map[string]string{}, Words: map[string]string{}}}
	if description != "" {
		s.Appearance = Words(description)
	}
	b.self[name] = s
	delete(b.holds, name) // made anew, it knows of nothing held
	cp := *s
	return &cp
}

// looks gives a body made an appearance of its own (content parts).
func (b *bodies) looks(name string, appearance json.RawMessage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.self[name].Appearance = appearance
}

func (b *bodies) letGo(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.self, name)
	delete(b.holds, name)
}

func (b *bodies) attach(name, organ string, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.self[name].organ(organ).Sense = on
}

// tap is who listens to its ear from now on, with no event of it.
func (b *bodies) tap(name string, taps map[string]Tap) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.self[name].Ears[0].Taps = taps
}

func (b *bodies) url(name string) string { return b.srv.URL + "/bodies/" + name }

func (b *bodies) targets(name string) map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]string{}
	for k, v := range b.self[name].Mouth.Targets {
		out[k] = v
	}
	return out
}

func (b *bodies) words(name string) map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]string{}
	for k, v := range b.self[name].Mouth.Words {
		out[k] = v
	}
	return out
}

func (b *bodies) ear(name string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.self[name].Ears[0].AudioIn
}

// held is what name holds, as it was told.
func (b *bodies) held(name string) map[string]ToHolder {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]ToHolder{}
	for k, v := range b.holds[name] {
		out[k] = v
	}
	return out
}

// taken are the packs taken since the last call.
func (b *bodies) taken() []packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.got
	b.got = nil
	return out
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
