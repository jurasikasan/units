package space

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

type rig struct {
	t      *testing.T
	store  *memStore
	bodies *bodies
	pub    *pubs
	follow *follows
	world  *World
	h      http.Handler
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, store: newMemStore(tavern(), Location{Name: "square", Title: "Square", Sources: []Source{}}),
		bodies: newBodies(t), pub: &pubs{}, follow: &follows{}}
	r.restart()
	return r
}

// restart is space started anew on the same store and bodies.
func (r *rig) restart() {
	r.world = NewWorld(r.store, r.pub, r.follow, quiet())
	r.h = (&Server{Store: r.store, World: r.world}).Handler()
}

func (r *rig) do(method, path string, body any) (int, []byte) {
	r.t.Helper()
	var b bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&b).Encode(body)
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, httptest.NewRequest(method, path, &b))
	return w.Code, w.Body.Bytes()
}

func (r *rig) put(name, location string) int {
	r.t.Helper()
	code, out := r.do(http.MethodPut, "/occupants/"+name, map[string]string{"location": location, "body": r.bodies.url(name)})
	if code >= 300 {
		r.t.Logf("PUT /occupants/%s: %d %s", name, code, out)
	}
	return code
}

func (r *rig) event(body, typ string, data any) {
	b, _ := json.Marshal(data)
	r.world.BodyEvent(context.Background(), body, typ, b)
}

// got is what each organ took, as "body organ: bn n" lines.
func got(ps []packet) []string {
	var out []string
	for _, p := range ps {
		for _, rec := range p.Pack {
			out = append(out, p.Body+" "+p.Organ+": "+rec.BaseName+rec.Name)
		}
	}
	return out
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got  %v\n want %v", what, got, want)
	}
}

// UNIT-155: an occupant's appearance — words and a picture — is shown to
// the eyes in its location as a source's content is, from
// urn:body:<name>:, on coming in and on look_around.
func TestAppearanceShownAsASourceIs(t *testing.T) {
	r := newRig(t)
	img := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	r.bodies.make("a", "a tall woman in a grey coat", true)
	r.bodies.make("olaf", "", true)
	r.bodies.looks("olaf", json.RawMessage(`[{"type":"text","text":"a broad-shouldered man with a red beard"},
		{"type":"input_audio","input_audio":{"data":"UklG","format":"wav"}},
		{"type":"image_url","image_url":{"url":"`+img+`"}}]`))
	r.put("a", "tavern")
	r.bodies.taken()

	r.put("olaf", "tavern")
	olaf := []Record{
		{BaseName: "urn:body:olaf:", Name: "description", String: "a broad-shouldered man with a red beard", IsState: true},
		{BaseName: "urn:body:olaf:", Name: "frame", Data: base64.RawURLEncoding.EncodeToString(jpeg), IsState: true},
	}
	a, _ := r.store.Occupant(context.Background(), "a")
	o, _ := r.store.Occupant(context.Background(), "olaf")
	olaf = on(visitOf(a.Entered, o.Entered), olaf)
	var toA []Record
	for _, p := range r.bodies.taken() {
		if p.Body == "a" {
			same(t, "olaf's appearance goes to a's eye only", p.Organ, "eye")
			toA = append(toA, p.Pack...)
		}
	}
	same(t, "a sees olaf come in: his words and his picture; a sound no organ there takes is skipped", toA, olaf)

	r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"eye"}}})
	seen := r.bodies.taken()
	same(t, "a looks around: one pack to its eye", []any{len(seen), seen[0].Body, seen[0].Organ}, []any{1, "a", "eye"})
	same(t, "the painting, then olaf as he looks", seen[0].Pack[1:], olaf)
}

// UNIT-263: a state is marked with the visit it is seen on: another when the
// one who looks, or what is seen, came in again; the same for a look around,
// a body made anew where it is, and a restart of space.
func TestVisits(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	r.do(http.MethodPut, "/things/book", map[string]any{"description": "a cookbook", "location": "tavern"})
	r.bodies.taken()

	// marks is what a's eye was told last of each source.
	marks := func() map[string]string {
		out := map[string]string{}
		for _, p := range r.bodies.taken() {
			for _, rec := range p.Pack {
				if p.Body == "a" && p.Organ == "eye" && rec.IsState {
					out[rec.BaseName] = rec.Visit
				}
			}
		}
		return out
	}
	look := func() map[string]string {
		r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"eye"}}})
		return marks()
	}
	const painting, book, bob = "urn:space:tavern:painting:", "urn:thing:book:", "urn:body:b:"
	// changed is which of the three marks are others now.
	changed := func(was, now map[string]string) []bool {
		t.Helper()
		for _, src := range []string{painting, book, bob} {
			if now[src] == "" {
				t.Fatalf("%s: no mark: %v", src, now)
			}
		}
		return []bool{was[painting] != now[painting], was[book] != now[book], was[bob] != now[bob]}
	}
	none := []bool{false, false, false}

	first := look()
	same(t, "looking around again is the same visit", changed(first, look()), none)
	r.event("b", "body.made", map[string]any{"body": r.bodies.make("b", "a short man", true), "anew": true})
	same(t, "b made anew where it is came from nowhere", marks()[bob], first[bob])
	r.put("a", "tavern")
	same(t, "put where it is already", changed(first, look()), none)
	r.restart()
	if err := r.world.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	same(t, "a restart of space", changed(first, marks()), none)

	r.put("b", "square")
	r.put("b", "tavern")
	same(t, "b seen coming back", marks()[bob] != first[bob], true)
	second := look()
	same(t, "b went and came back: b only", changed(first, second), []bool{false, false, true})

	r.event("b", "body.act-complete", map[string]any{"tool": "pick_up", "args": map[string]any{"thing": "book"}})
	r.event("b", "body.act-complete", map[string]any{"tool": "drop", "args": map[string]any{"thing": "book"}})
	same(t, "the book seen put back", marks()[book] != second[book], true)
	third := look()
	same(t, "the book taken and put back: the book only", changed(second, third), []bool{false, true, false})
	r.do(http.MethodPut, "/things/book", map[string]any{"description": "a cookbook", "location": "tavern", "state": "broken"})
	same(t, "the book broken where it lies", changed(third, look()), none)

	r.put("b", "square")
	r.put("a", "square")
	there := marks()[bob]
	same(t, "b met in another place: the same source, on another visit", there != "" && there != third[bob], true)
	r.put("b", "tavern")
	r.put("a", "tavern")
	same(t, "a went and came back: everything", changed(third, marks()), []bool{true, true, true})
}

func TestOccupantsComeInMoveAndLeave(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman in a grey coat", true)
	r.bodies.make("b", "a small man in a yellow raincoat", true)
	r.bodies.make("c", "a dog", true)

	same(t, "a comes into the tavern: 201", r.put("a", "tavern"), http.StatusCreated)
	same(t, "a takes in what is there, each sense on its organ", got(r.bodies.taken()), []string{
		"a ear: urn:space:tavern:bard:speech", "a ear: urn:space:tavern:bard:speech",
		"a eye: urn:space:tavern:painting:description"})
	same(t, "its stream is followed", r.follow.on["a"], true)

	r.put("b", "tavern")
	same(t, "a and b hear each other", []string{r.bodies.targets("a")["b"], r.bodies.targets("b")["a"]},
		[]string{r.bodies.ear("b"), r.bodies.ear("a")})
	same(t, "b sees a there, a sees b come in", got(r.bodies.taken()), []string{
		"b ear: urn:space:tavern:bard:speech", "b ear: urn:space:tavern:bard:speech",
		"b eye: urn:space:tavern:painting:description", "b eye: urn:body:a:description",
		"a eye: urn:body:b:description"})

	r.put("c", "square")
	same(t, "c in the square hears nobody in the tavern", r.bodies.targets("c"), map[string]string{})
	same(t, "and nobody in the tavern hears c", len(r.bodies.targets("a")), 1)
	same(t, "nothing is in the square to take in", got(r.bodies.taken()), []string(nil))

	code, out := r.do(http.MethodGet, "/locations/tavern", nil)
	var v struct {
		Occupants []string `json:"occupants"`
		Sources   []Source `json:"sources"`
	}
	_ = json.Unmarshal(out, &v)
	same(t, "GET /locations/tavern lists who is there", []any{code, v.Occupants, len(v.Sources)}, []any{200, []string{"a", "b"}, 2})
	code, out = r.do(http.MethodGet, "/occupants/c", nil)
	var c Occupant
	_ = json.Unmarshal(out, &c)
	same(t, "GET /occupants/c", []any{code, c.Location, c.Body}, []any{200, "square", r.bodies.url("c")})

	same(t, "the same PUT again: 200, nothing done", r.put("a", "tavern"), http.StatusOK)
	same(t, "nothing sent again", got(r.bodies.taken()), []string(nil))

	r.put("b", "square") // b moves out
	same(t, "moving out unpairs, both ways", []int{len(r.bodies.targets("a")), len(r.bodies.targets("b"))}, []int{0, 1})
	same(t, "b pairs with c in the square", []string{r.bodies.targets("b")["c"], r.bodies.targets("c")["b"]},
		[]string{r.bodies.ear("c"), r.bodies.ear("b")})
	same(t, "a sees b leave; b sees c, c sees b", got(r.bodies.taken()), []string{
		"a eye: urn:body:b:description",
		"b eye: urn:body:c:description",
		"c eye: urn:body:b:description"})

	same(t, "an unknown location is 400", r.put("a", "attic"), http.StatusBadRequest)
	code, _ = r.do(http.MethodPut, "/occupants/a", map[string]string{"location": "tavern", "body": "nowhere"})
	same(t, "a body that is no URL is 400", code, http.StatusBadRequest)

	code, _ = r.do(http.MethodDelete, "/occupants/c", nil)
	same(t, "c leaves the world: 204", code, http.StatusNoContent)
	same(t, "c's mouth unpaired, and b's from c", []int{len(r.bodies.targets("c")), len(r.bodies.targets("b"))}, []int{0, 0})
	same(t, "c is followed no more", r.follow.on["c"], false)
	code, _ = r.do(http.MethodDelete, "/occupants/c", nil)
	same(t, "and is not there to leave again", code, http.StatusNotFound)

	same(t, "space_events", r.pub.said(), []string{
		"space.entered a tavern", "space.entered b tavern", "space.entered c square",
		"space.left b tavern", "space.entered b square", "space.left c square"})
}

// UNIT-265: those who stay see that one left, once, from the one who left, an
// occurrence; nobody else does, and nothing that is no leaving says so.
func TestThoseWhoStaySeeOneLeave(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.bodies.make("c", "a dog", true)
	r.bodies.make("ghost", "", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	r.put("ghost", "tavern")
	r.put("c", "square")
	r.bodies.taken()
	left := func() []string {
		var out []string
		for _, p := range r.bodies.taken() {
			for _, rec := range p.Pack {
				if rec.String == "has left" {
					same(t, "an occurrence, words to the eye from the one who left", rec, Record{BaseName: rec.BaseName, Name: "description", String: "has left"})
					out = append(out, p.Body+" "+p.Organ+": "+rec.BaseName)
				}
			}
		}
		return out
	}
	none := []string(nil)

	r.put("b", "square")
	same(t, "b moved: those in the tavern see it, not b, not c", left(), []string{"a eye: urn:body:b:", "ghost eye: urn:body:b:"})
	r.put("b", "tavern")
	same(t, "and back: c sees it", left(), []string{"c eye: urn:body:b:"})
	r.put("ghost", "square")
	same(t, "one never seen leaves unseen", left(), none)

	r.put("b", "tavern")
	r.event("b", "body.made", map[string]any{"body": r.bodies.make("b", "a short man", true), "anew": true})
	r.world.Reconcile(context.Background())
	r.restart()
	if err := r.world.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	same(t, "put where it is, made anew, a restart: no leaving", left(), none)

	r.bodies.letGo("b")
	r.event("b", "body.let-go", map[string]any{})
	same(t, "let go by its host, it is there still", left(), none)
	r.do(http.MethodDelete, "/occupants/b", nil)
	same(t, "out of the world, its body gone before it: the same words", left(), []string{"a eye: urn:body:b:"})

	r.bodies.attach("a", "eye", false)
	r.event("a", "body.sense-detached", map[string]string{"organ": "eye"})
	r.put("c", "tavern")
	r.put("c", "square")
	r.bodies.attach("a", "eye", true)
	r.event("a", "body.sense-attached", map[string]string{"organ": "eye"})
	same(t, "an eye with no sense behind it is owed no leaving; the ghost in the square saw c go", left(), []string{"ghost eye: urn:body:c:"})
}

func TestBodyEvents(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.put("a", "tavern")
	r.put("b", "tavern") // not made yet: in the tavern all the same
	same(t, "b's body not made: nothing paired with it", r.bodies.targets("a"), map[string]string{})
	r.bodies.taken()

	// b made: its organs new, no sense behind them yet.
	made := r.bodies.make("b", "a short man", false)
	r.event("b", "body.made", map[string]any{"body": made, "anew": false})
	same(t, "a body made is paired without a PUT", []string{r.bodies.targets("a")["b"], r.bodies.targets("b")["a"]},
		[]string{r.bodies.ear("b"), r.bodies.ear("a")})
	same(t, "a sees b made there; b's organs are owed", got(r.bodies.taken()), []string{"a eye: urn:body:b:description"})

	r.bodies.attach("b", "ear", true)
	r.event("b", "body.sense-attached", map[string]string{"organ": "ear", "sense": "hearing"})
	same(t, "the ear's sense attached: what is owed to it sent", got(r.bodies.taken()), []string{
		"b ear: urn:space:tavern:bard:speech", "b ear: urn:space:tavern:bard:speech"})
	r.event("b", "body.sense-attached", map[string]string{"organ": "ear", "sense": "hearing"})
	same(t, "nothing owed, nothing sent", got(r.bodies.taken()), []string(nil))
	r.bodies.attach("b", "eye", true)
	r.event("b", "body.sense-attached", map[string]string{"organ": "eye", "sense": "sight"})
	same(t, "the eye's: the painting and a", got(r.bodies.taken()), []string{
		"b eye: urn:space:tavern:painting:description", "b eye: urn:body:a:description"})

	r.bodies.attach("b", "ear", false)
	r.event("b", "body.sense-detached", map[string]string{"organ": "ear", "sense": "hearing"})
	r.bodies.attach("b", "ear", true)
	r.event("b", "body.sense-attached", map[string]string{"organ": "ear", "sense": "hearing"})
	same(t, "a new session behind the ear takes the place in anew", len(got(r.bodies.taken())), 2)

	r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"eye"}},
		"result": map[string]any{"asked": []string{"eye"}}, "is_error": false})
	same(t, "a looks around with its eye: sent to the eye only", got(r.bodies.taken()), []string{
		"a eye: urn:space:tavern:painting:description", "a eye: urn:body:b:description"})
	r.event("a", "body.act-complete", map[string]any{"tool": "speak_aloud", "args": map[string]any{"text": "hi"}})
	r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"ear"}}, "is_error": true})
	same(t, "another act, or a failed one, is nothing to space", got(r.bodies.taken()), []string(nil))

	r.bodies.letGo("b")
	r.event("b", "body.let-go", map[string]any{})
	same(t, "b let go: a's mouth unpaired from its ear", r.bodies.targets("a"), map[string]string{})
	r.event("zed", "body.made", map[string]any{"body": made})
	same(t, "an event of a body that is no occupant is nothing", got(r.bodies.taken()), []string(nil))
}

func TestRestartIsAHardReload(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	r.bodies.taken()

	// The host restarted under space's back: bodies made anew, paired with nobody.
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.follow.on = nil
	r.restart()
	if err := r.world.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	same(t, "everything paired anew", []string{r.bodies.targets("a")["b"], r.bodies.targets("b")["a"]},
		[]string{r.bodies.ear("b"), r.bodies.ear("a")})
	same(t, "what is there sent to every occupant's every perceiving organ", got(r.bodies.taken()), []string{
		"a ear: urn:space:tavern:bard:speech", "a ear: urn:space:tavern:bard:speech",
		"a eye: urn:space:tavern:painting:description", "a eye: urn:body:b:description",
		"b ear: urn:space:tavern:bard:speech", "b ear: urn:space:tavern:bard:speech",
		"b eye: urn:space:tavern:painting:description", "b eye: urn:body:a:description"})
	same(t, "each mouth paired as its body, the name it is seen by", r.bodies.as,
		map[string]string{"a>b": "urn:body:a:", "b>a": "urn:body:b:"})
	r.bodies.as, r.bodies.puts = map[string]string{}, 0
	r.restart()
	if err := r.world.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	same(t, "restarted over pairings that stand: asked for again, so whoever paired them they are named",
		r.bodies.as, map[string]string{"a>b": "urn:body:a:", "b>a": "urn:body:b:"})
	r.world.Reconcile(context.Background())
	same(t, "and by a reconcile no more", r.bodies.puts, 2)
	same(t, "every occupant's stream followed", r.follow.on, map[string]bool{"a": true, "b": true})
	same(t, "a restart publishes no moves", len(r.pub.said()), 2)
}

func TestReconcileFixesPairings(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "", true)
	r.bodies.make("b", "", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	r.bodies.taken()

	r.bodies.make("b", "", true) // made anew, its body.made missed
	r.world.Reconcile(context.Background())
	same(t, "a's mouth to b's new ear, b's to a's", []string{r.bodies.targets("a")["b"], r.bodies.targets("b")["a"]},
		[]string{r.bodies.ear("b"), r.bodies.ear("a")})
	same(t, "a reconcile sends nothing to a body it knew", got(r.bodies.taken()), []string(nil))

	r.bodies.letGo("b")
	r.world.Reconcile(context.Background())
	same(t, "a body gone: unpaired from its ear", r.bodies.targets("a"), map[string]string{})
	r.bodies.make("b", "", true)
	r.world.Reconcile(context.Background())
	same(t, "a body found made again is paired and takes the place in", len(got(r.bodies.taken())), 3)
	same(t, "paired", r.bodies.targets("a")["b"], r.bodies.ear("b"))
}

func TestOrgansClosedOrWithoutSense(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "", false)
	r.put("a", "tavern")
	same(t, "no sense behind the organs: nothing sent, owed", got(r.bodies.taken()), []string(nil))
	r.bodies.attach("a", "ear", true)
	r.world.Reconcile(context.Background())
	same(t, "a missed sense-attached: the reconcile sends what is owed", len(got(r.bodies.taken())), 2)

	r.bodies.mu.Lock()
	r.bodies.self["a"].Ears[0].Open = false
	r.bodies.mu.Unlock()
	r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"ear"}}})
	same(t, "a closed organ drops it", r.world.Counts.Dropped.Load(), int64(1))
	r.world.Reconcile(context.Background())
	same(t, "and nothing is owed to it", r.world.Counts.Dropped.Load(), int64(1))
}

func TestLocationsAPI(t *testing.T) {
	r := newRig(t)
	img := `data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==`
	attic := map[string]any{"title": "Attic", "sources": []any{
		map[string]any{"name": "window", "sense": "sight", "description": "a round window",
			"content": []any{map[string]any{"type": "image_url", "image_url": map[string]string{"url": img}}}}}}
	code, out := r.do(http.MethodPut, "/locations/attic", attic)
	same(t, "PUT a new location: 201", code, http.StatusCreated)
	var l Location
	_ = json.Unmarshal(out, &l)
	same(t, "its source's description kept", l.Sources[0].Description, "a round window")
	code, _ = r.do(http.MethodPut, "/locations/attic", attic)
	same(t, "again: 200", code, http.StatusOK)

	req := httptest.NewRequest(http.MethodPut, "/locations/attic", bytes.NewReader(mustJSON(attic)))
	req.Header.Set("If-None-Match", "*")
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	same(t, "If-None-Match: * only makes: 412", w.Code, http.StatusPreconditionFailed)

	code, _ = r.do(http.MethodPut, "/locations/cellar", map[string]any{"title": "Cellar", "sources": []any{
		map[string]any{"name": "rose", "sense": "smell", "content": []any{map[string]any{"type": "text", "text": "damp"}}}}})
	same(t, "a sense the table does not know: 400", code, http.StatusBadRequest)
	code, _ = r.do(http.MethodGet, "/locations/cellar", nil)
	same(t, "and not made: 404", code, http.StatusNotFound)

	_, out = r.do(http.MethodGet, "/locations/attic", nil)
	same(t, "no timezone said: absent", bytes.Contains(out, []byte("timezone")), false)
	attic["timezone"] = "Europe/Kyiv"
	code, _ = r.do(http.MethodPut, "/locations/attic", attic)
	same(t, "a timezone taken", code, http.StatusOK)
	_, out = r.do(http.MethodGet, "/locations/attic", nil)
	_ = json.Unmarshal(out, &l)
	same(t, "and given back", l.Timezone, "Europe/Kyiv")
	for _, bad := range []string{"Europe/Atlantis", "Local", "UTC+2"} {
		attic["timezone"] = bad
		code, _ = r.do(http.MethodPut, "/locations/attic", attic)
		same(t, "no IANA name: "+bad, code, http.StatusBadRequest)
	}
	delete(attic, "timezone")
	_, _ = r.do(http.MethodPut, "/locations/attic", attic)
	_, out = r.do(http.MethodGet, "/locations/attic", nil)
	same(t, "written whole: a PUT without it clears it", bytes.Contains(out, []byte("timezone")), false)

	code, out = r.do(http.MethodGet, "/locations", nil)
	var ls []view
	_ = json.Unmarshal(out, &ls)
	same(t, "GET /locations", []any{code, len(ls), ls[0].Name, ls[0].Occupants}, []any{200, 3, "attic", []string{}})
}

// UNIT-275: a location is taken away when nobody is in it and nothing lies
// in it, and not before.
func TestLocationTakenAway(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.do(http.MethodPut, "/locations/attic", map[string]any{"title": "Attic"})
	r.put("a", "attic")
	r.put("b", "attic")
	r.do(http.MethodPut, "/things/rock", map[string]any{"description": "a rock", "location": "attic"})
	r.do(http.MethodPut, "/things/key", map[string]any{"description": "a key", "held_by": "a"})
	del := func(name string) []any {
		code, out := r.do(http.MethodDelete, "/locations/"+name, nil)
		var e struct{ Error string }
		_ = json.Unmarshal(out, &e)
		return []any{code, e.Error}
	}

	same(t, "somebody in it, something lying in it: 409, both named", del("attic"),
		[]any{http.StatusConflict, "in_use: in it: a, b; lying in it: rock"})
	r.put("b", "tavern")
	r.do(http.MethodDelete, "/occupants/a", nil) // holding the key still
	same(t, "a thing lying in it: 409", del("attic"), []any{http.StatusConflict, "in_use: lying in it: rock"})
	r.do(http.MethodDelete, "/things/rock", nil)
	same(t, "what one who left the world in it holds is not there: 204", del("attic"), []any{http.StatusNoContent, ""})
	code, _ := r.do(http.MethodGet, "/locations/attic", nil)
	same(t, "gone", []any{code, del("attic")[0]}, []any{http.StatusNotFound, http.StatusNotFound})
	same(t, "nobody can come into it", r.put("b", "attic"), http.StatusBadRequest)
	code, _ = r.do(http.MethodPut, "/things/rock", map[string]any{"description": "a rock", "location": "attic"})
	same(t, "nor anything be put there", code, http.StatusBadRequest)
	r.put("a", "tavern")
	_, out := r.do(http.MethodGet, "/things/key", nil)
	same(t, "back in the world elsewhere, it holds the key", bytes.Contains(out, []byte(`"held_by":"a"`)), true)
}

func TestSeed(t *testing.T) {
	st := newMemStore()
	ctx := context.Background()
	made, err := Seed(ctx, st, []Location{tavern(), {Name: "square", Title: "Square"}})
	same(t, "made what is not there", []any{made, err}, []any{[]string{"tavern", "square"}, error(nil)})
	changed := tavern()
	changed.Title = "The Tavern, renamed"
	_, _ = st.PutLocation(ctx, changed, false)
	made, err = Seed(ctx, st, []Location{tavern(), {Name: "attic", Title: "Attic"}})
	same(t, "one there is left alone", []any{made, err}, []any{[]string{"attic"}, error(nil)})
	l, _ := st.Location(ctx, "tavern")
	same(t, "whatever was changed in it", l.Title, "The Tavern, renamed")
	if _, err := Seed(ctx, st, []Location{{Name: "bad", Title: "x", Sources: []Source{{Name: "rose", Sense: "smell"}}}}); err == nil {
		t.Fatal("a seed a location refuses fails")
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
