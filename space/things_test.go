package space

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// phone is a thing with an MCP: server.json as the MCP Registry has it, its
// remote's token kept as a header value of the world's.
func phone(where map[string]any) map[string]any {
	t := map[string]any{"description": "a black phone with a cracked screen",
		"server": map[string]any{
			"$schema": "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
			"name":    "io.github.example/phone", "description": "A phone", "version": "1.0.0",
			"remotes": []any{map[string]any{"type": "streamable-http", "url": "http://phone:8080/mcp",
				"headers": []any{map[string]any{"name": "Authorization", "isRequired": true, "isSecret": true}}}}},
		"headers": map[string]string{"Authorization": "Bearer t0ken"}}
	for k, v := range where {
		t[k] = v
	}
	return t
}

func (r *rig) act(body, tool string, args map[string]string) {
	r.event(body, "body.act-complete", map[string]any{"tool": tool, "args": args, "result": args, "is_error": false})
}

func TestThingsLieAreCarriedAndMounted(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.bodies.make("c", "a dog", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	r.put("c", "square")
	r.bodies.taken()

	code, out := r.do(http.MethodPut, "/things/phone", phone(map[string]any{"location": "tavern"}))
	same(t, "a thing made, lying in the tavern: 201", code, http.StatusCreated)
	same(t, "its header's value is never told", strings.Contains(string(out), "t0ken"), false)
	same(t, "the eyes there see it come, from urn:thing:phone:", got(r.bodies.taken()), []string{
		"a eye: urn:thing:phone:description", "b eye: urn:thing:phone:description"})
	code, _ = r.do(http.MethodPut, "/things/rock", map[string]any{"description": "a grey rock", "location": "square"})
	same(t, "a thing without a server (a rock): 201", code, http.StatusCreated)
	r.bodies.taken()

	r.event("a", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"eye"}}})
	same(t, "a looks around: the painting, the phone lying there, b", got(r.bodies.taken()), []string{
		"a eye: urn:space:tavern:painting:description", "a eye: urn:thing:phone:description",
		"a eye: urn:body:b:description"})

	r.act("c", "pick_up", map[string]string{"thing": "phone"})
	same(t, "c in the square cannot pick up the phone in the tavern: refused to its eye", r.bodies.taken(), []packet{
		{"c", "eye", []Record{{BaseName: "urn:space:square:", Name: "description", String: "Nothing called phone can be picked up here."}}}})

	r.act("a", "pick_up", map[string]string{"thing": "phone"})
	same(t, "a picks it up: mounted on a with its url and header", r.bodies.held("a"), map[string]Hold{
		"phone": {MCP: "http://phone:8080/mcp", Headers: map[string]string{"Authorization": "Bearer t0ken"}}})
	code, out = r.do(http.MethodGet, "/things?held_by=a", nil)
	var ts []Thing
	_ = json.Unmarshal(out, &ts)
	same(t, "GET /things?held_by=a", []any{code, len(ts), ts[0].HeldBy, ts[0].Location}, []any{200, 1, "a", ""})
	r.bodies.taken()
	r.event("b", "body.act-complete", map[string]any{"tool": "look_around", "args": map[string]any{"organs": []string{"eye"}}})
	same(t, "held, it lies there no more", got(r.bodies.taken()), []string{
		"b eye: urn:space:tavern:painting:description", "b eye: urn:body:a:description"})

	r.act("a", "give", map[string]string{"thing": "phone", "to": "c"})
	same(t, "giving to one not here is refused", got(r.bodies.taken()), []string{"a eye: urn:space:tavern:description"})
	r.act("a", "give", map[string]string{"thing": "phone", "to": "b"})
	same(t, "given to b: out of a's hands, into b's", []int{len(r.bodies.held("a")), len(r.bodies.held("b"))}, []int{0, 1})
	r.bodies.taken()
	r.act("a", "drop", map[string]string{"thing": "phone"})
	same(t, "a holds it no more: its drop is refused", r.bodies.taken()[0].Pack[0].String, "You hold no phone.")

	r.put("b", "square") // its things go with it
	r.bodies.taken()
	r.act("b", "drop", map[string]string{"thing": "phone"})
	same(t, "b drops it in the square: out of its hands", len(r.bodies.held("b")), 0)
	same(t, "c sees b drop it, and the eyes there see it lie there", got(r.bodies.taken()), []string{
		"c eye: urn:body:b:description", "b eye: urn:thing:phone:description", "c eye: urn:thing:phone:description"})

	r.act("c", "pick_up", map[string]string{"thing": "phone"})
	same(t, "c picks it up", len(r.bodies.held("c")), 1)
	p := phone(map[string]any{"held_by": "c", "state": "broken"})
	delete(p, "headers")
	code, _ = r.do(http.MethodPut, "/things/phone", p)
	same(t, "broken by whoever runs the world: not mounted", []any{code, len(r.bodies.held("c"))}, []any{200, 0})
	p["state"] = "whole"
	r.do(http.MethodPut, "/things/phone", p)
	same(t, "mended, headers absent: mounted again with those kept", r.bodies.held("c")["phone"].Headers["Authorization"], "Bearer t0ken")

	r.do(http.MethodDelete, "/occupants/c", nil)
	same(t, "c leaves the world: out of its hands", len(r.bodies.held("c")), 0)
	_, out = r.do(http.MethodGet, "/things/phone", nil)
	same(t, "but it still holds it", strings.Contains(string(out), `"held_by":"c"`), true)
	r.put("c", "square")
	same(t, "back in the world: mounted again", len(r.bodies.held("c")), 1)

	made := r.bodies.make("c", "a dog", true)
	r.event("c", "body.made", map[string]any{"body": made})
	same(t, "c made anew: its things put back", len(r.bodies.held("c")), 1)

	r.bodies.mu.Lock()
	r.bodies.holds["c"] = map[string]Hold{}
	r.bodies.self["c"].Held = []Held{}
	r.bodies.holds["a"] = map[string]Hold{"stray": {MCP: "http://x/mcp"}}
	r.bodies.self["a"].Held = []Held{{ID: "stray", MCP: "http://x/mcp"}}
	r.bodies.mu.Unlock()
	r.world.Reconcile(context.Background())
	same(t, "a reconcile puts back a mount missed and takes one that should not be", []int{len(r.bodies.held("c")), len(r.bodies.held("a"))}, []int{1, 0})

	code, _ = r.do(http.MethodDelete, "/things/phone", nil)
	same(t, "a thing removed: 204, out of c's hands", []any{code, len(r.bodies.held("c"))}, []any{204, 0})

	same(t, "space_events of things", r.pub.things(), []string{
		"space.thing-made phone tavern", "space.thing-made rock square",
		"space.thing-picked-up phone held:a", "space.thing-given phone held:b a>b",
		"space.thing-dropped phone square", "space.thing-picked-up phone held:c",
		"space.thing-broken phone held:c", "space.thing-mended phone held:c",
		"space.thing-removed phone held:c"})
}

// UNIT-266: those there see who picked a thing up, dropped it, gave it, once,
// from the one who did it, an occurrence; the one who did it does not, and a
// refused act is nobody else's to know.
func TestThoseThereSeeWhoDidIt(t *testing.T) {
	r := newRig(t)
	for name, looks := range map[string]string{"a": "a tall woman", "b": "a short man", "c": "a dog", "d": "a girl", "ghost": ""} {
		r.bodies.make(name, looks, true)
	}
	for _, name := range []string{"a", "b", "c", "ghost"} {
		r.put(name, "tavern")
	}
	r.put("d", "square")
	r.do(http.MethodPut, "/things/book", map[string]any{"description": "a cookbook", "location": "tavern"})
	r.bodies.mu.Lock()
	r.bodies.self["c"].Eyes[0].Open = false
	r.bodies.mu.Unlock()
	r.bodies.taken()
	// seen is who saw what of a body, and only as an occurrence.
	seen := func() []string {
		t.Helper()
		var out []string
		for _, p := range r.bodies.taken() {
			for _, rec := range p.Pack {
				if !strings.HasPrefix(rec.BaseName, "urn:body:") {
					continue
				}
				same(t, "an occurrence, in words", rec, Record{BaseName: rec.BaseName, Name: "description", String: rec.String})
				out = append(out, p.Body+" "+p.Organ+": "+rec.BaseName+" "+rec.String)
			}
		}
		return out
	}
	none := []string(nil)

	r.act("a", "pick_up", map[string]string{"thing": "book"})
	same(t, "picked up: the others with an open eye, not a, not c, not d elsewhere", seen(),
		[]string{"b eye: urn:body:a: picks up book", "ghost eye: urn:body:a: picks up book"})
	r.act("a", "give", map[string]string{"thing": "book", "to": "b"})
	same(t, "given: to whom, and b too sees it", seen(),
		[]string{"b eye: urn:body:a: gives book to b", "ghost eye: urn:body:a: gives book to b"})
	r.act("b", "drop", map[string]string{"thing": "book"})
	same(t, "dropped, by b now", seen(), []string{"a eye: urn:body:b: drops book", "ghost eye: urn:body:b: drops book"})

	r.act("a", "drop", map[string]string{"thing": "book"})
	r.act("a", "give", map[string]string{"thing": "book", "to": "b"})
	r.act("a", "pick_up", map[string]string{"thing": "bard"})
	r.act("d", "pick_up", map[string]string{"thing": "book"})
	same(t, "refused: told to nobody else", seen(), none)

	r.act("ghost", "pick_up", map[string]string{"thing": "book"})
	same(t, "one not seen does it unseen", seen(), none)
	r.do(http.MethodPut, "/things/book", map[string]any{"description": "a cookbook", "held_by": "a"})
	r.do(http.MethodPut, "/things/book", map[string]any{"description": "a cookbook", "location": "tavern"})
	same(t, "put by whoever runs the world: nobody did it", seen(), none)
}

// UNIT-276: what cannot be taken is refused in words that are true, and one
// takes no more than its hands hold.
func TestRefusedTruthfullyAndTwoHands(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "a tall woman", true)
	r.bodies.make("b", "a short man", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	put := func(id string, where map[string]any) {
		where["description"] = "a " + id
		if code, out := r.do(http.MethodPut, "/things/"+id, where); code >= 300 {
			t.Fatalf("PUT %s: %d %s", id, code, out)
		}
	}
	for _, id := range []string{"cup", "key", "lamp", "rope"} {
		put(id, map[string]any{"location": "tavern"})
	}
	r.bodies.taken()
	// told is what a's eye was told of an act, refused by the place itself.
	told := func() string {
		t.Helper()
		ps := r.bodies.taken()
		if len(ps) == 0 {
			return ""
		}
		same(t, "one refusal, to the actor alone, from the place", got(ps), []string{"a eye: urn:space:tavern:description"})
		return ps[0].Pack[0].String
	}
	holds := func(who string) string {
		ts, _ := r.store.Things(context.Background(), ThingFilter{HeldBy: who})
		var ids []string
		for _, th := range ts {
			ids = append(ids, th.ID)
		}
		return strings.Join(ids, " ")
	}

	r.act("a", "pick_up", map[string]string{"thing": "ship"}) // the painting's words name one
	same(t, "what a source's words name", told(), "Nothing called ship can be picked up here.")
	r.act("a", "pick_up", map[string]string{"thing": "painting"})
	same(t, "a source by its name", told(), "The painting is part of the place and cannot be picked up.")

	r.act("a", "pick_up", map[string]string{"thing": "cup"})
	r.act("a", "pick_up", map[string]string{"thing": "cup"})
	r.bodies.mu.Lock()
	last := r.bodies.got[len(r.bodies.got)-1].Pack[0].String
	r.bodies.got = nil
	r.bodies.mu.Unlock()
	same(t, "its own again", last, "You hold the cup already.")
	r.act("a", "pick_up", map[string]string{"thing": "key"})
	r.bodies.taken()
	r.act("a", "pick_up", map[string]string{"thing": "lamp"})
	same(t, "a third: whose hands, and with what", told(), "Your hands are full: you hold cup, key.")
	lamp, _ := r.store.Thing(context.Background(), "lamp")
	same(t, "nothing changed hands", []string{holds("a"), lamp.Location}, []string{"cup key", "tavern"})

	put("rope", map[string]any{"held_by": "b"})
	put("lamp", map[string]any{"held_by": "b"})
	put("rock", map[string]any{"held_by": "b"})
	same(t, "the world's own PUT is bound by nothing, and what is held over the bound stays held", holds("b"), "lamp rock rope")
	r.bodies.taken()
	r.act("a", "give", map[string]string{"thing": "cup", "to": "b"})
	same(t, "given to full hands", told(), "The hands of b are full.")
	same(t, "nothing changed hands", []string{holds("a"), holds("b")}, []string{"cup key", "lamp rock rope"})

	r.world.Hands = 4
	r.act("a", "give", map[string]string{"thing": "cup", "to": "b"})
	same(t, "a wider bound", holds("b"), "cup lamp rock rope")
	r.world.Hands = 0
	r.act("a", "give", map[string]string{"thing": "key", "to": "b"})
	same(t, "none", holds("b"), "cup key lamp rock rope")
}

func TestThingsAPI(t *testing.T) {
	r := newRig(t)
	r.bodies.make("a", "", true)
	r.put("a", "tavern")
	r.bodies.taken()
	for _, c := range []struct {
		what string
		body map[string]any
	}{
		{"no appearance", map[string]any{"location": "tavern"}},
		{"both location and held_by", map[string]any{"description": "x", "location": "tavern", "held_by": "a"}},
		{"neither", map[string]any{"description": "x"}},
		{"a state not known", map[string]any{"description": "x", "location": "tavern", "state": "melted"}},
		{"headers without a server", map[string]any{"description": "x", "location": "tavern", "headers": map[string]string{"A": "b"}}},
		{"a required header with no value", func() map[string]any {
			p := phone(map[string]any{"location": "tavern"})
			delete(p, "headers")
			return p
		}()},
		{"a header the remote does not declare", phone(map[string]any{"location": "tavern", "headers": map[string]string{"X-Other": "1"}})},
		{"a server with no streamable-http remote", map[string]any{"description": "x", "location": "tavern",
			"server": map[string]any{"name": "a/b", "remotes": []any{map[string]any{"type": "sse", "url": "http://x/sse"}}}}},
		{"held by nobody in the world", map[string]any{"description": "x", "held_by": "zed"}},
	} {
		code, _ := r.do(http.MethodPut, "/things/thing", c.body)
		same(t, c.what+": 400", code, http.StatusBadRequest)
	}
	code, _ := r.do(http.MethodPut, "/things/thing", map[string]any{"description": "x", "location": "attic"})
	same(t, "an unknown location: 400", code, http.StatusBadRequest)
	code, _ = r.do(http.MethodPut, "/things/T", map[string]any{"description": "x", "location": "tavern"})
	same(t, "an id against the rule: 400", code, http.StatusBadRequest)
	code, _ = r.do(http.MethodGet, "/things/thing", nil)
	same(t, "nothing made: 404", code, http.StatusNotFound)

	img := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
	looks := []any{map[string]any{"type": "text", "text": "a brass lamp"},
		map[string]any{"type": "image_url", "image_url": map[string]any{"url": img}}}
	for what, body := range map[string]map[string]any{
		"both appearance and description": {"appearance": looks, "description": "a brass lamp", "location": "tavern"},
		"an appearance that is no parts":  {"appearance": "a brass lamp", "location": "tavern"},
		"an empty appearance":             {"appearance": []any{}, "location": "tavern"},
		"a part with no type":             {"appearance": []any{map[string]any{"text": "a lamp"}}, "location": "tavern"},
	} {
		code, out := r.do(http.MethodPut, "/things/lamp", body)
		same(t, what+": 400", []any{code, strings.Contains(string(out), "appearance")}, []any{http.StatusBadRequest, true})
	}
	code, out := r.do(http.MethodPut, "/things/lamp", map[string]any{"appearance": looks, "location": "tavern"})
	var lamp map[string]any
	_ = json.Unmarshal(out, &lamp)
	same(t, "a thing of words and a picture: 201, its appearance told as given, no description",
		[]any{code, lamp["appearance"], lamp["description"]}, []any{http.StatusCreated, looks, nil})
	same(t, "a in the tavern sees the lamp come: its words and its picture", got(r.bodies.taken()), []string{
		"a eye: urn:thing:lamp:description", "a eye: urn:thing:lamp:frame"})
	code, out = r.do(http.MethodPut, "/things/key", map[string]any{"description": "a key", "held_by": "a"})
	same(t, "made in a's hands: 201", code, http.StatusCreated)
	_ = json.Unmarshal(out, &lamp)
	same(t, "a description is read as one text part", lamp["appearance"], []any{map[string]any{"type": "text", "text": "a key"}})
	code, out = r.do(http.MethodPut, "/things/key", map[string]any{"description": "a key", "location": "square"})
	same(t, "moved by the world: 200", code, http.StatusOK)
	var k Thing
	_ = json.Unmarshal(out, &k)
	same(t, "as kept: whole", []string{k.State, k.Location, k.HeldBy}, []string{"whole", "square", ""})
	code, out = r.do(http.MethodGet, "/things?location=square", nil)
	var ts []Thing
	_ = json.Unmarshal(out, &ts)
	same(t, "GET /things?location=square", []any{code, len(ts)}, []any{200, 1})
	same(t, "made, then moved", r.pub.things(), []string{"space.thing-made lamp tavern", "space.thing-made key held:a", "space.thing-moved key square"})
	code, _ = r.do(http.MethodDelete, "/things/key", nil)
	same(t, "removed", code, http.StatusNoContent)
	code, _ = r.do(http.MethodDelete, "/things/key", nil)
	same(t, "and not there to remove again", code, http.StatusNotFound)
}
