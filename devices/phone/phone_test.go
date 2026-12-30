package phone_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"github.com/jurasikasan/units/devices/phone"
	"github.com/jurasikasan/units/devices/phone/internal/fakehs"
)

const server = "units.test"

type world struct {
	t    *testing.T
	hs   *fakehs.HS
	host *phone.Host
	url  string
}

func newWorld(t *testing.T, before ...func(*world)) *world {
	t.Helper()
	t.Parallel() // each world is its own homeserver and host
	hs := fakehs.New(server, "as-test-token", "hs-test-token", "phonehost", phone.UserPrefix)
	t.Cleanup(hs.Close)
	hs.MakeAdmin("@phonehost:" + server)
	n, err := phone.NewNetwork(phone.NetConfig{HomeserverURL: hs.URL(), ServerName: server,
		ASToken: "as-test-token", HSToken: "hs-test-token"})
	if err != nil {
		t.Fatal(err)
	}
	h := phone.NewHost(n, nil)
	srv := httptest.NewServer(h.Handler())
	t.Cleanup(srv.Close)
	hs.SetAppService(srv.URL)
	w := &world{t: t, hs: hs, host: h, url: srv.URL}
	for _, f := range before {
		f(w)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	return w
}

func (w *world) put(id, name string) int {
	w.t.Helper()
	req, _ := http.NewRequest(http.MethodPut, w.url+"/phones/"+id, strings.NewReader(`{"name":"`+name+`"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func (w *world) view(id string) phone.View {
	w.t.Helper()
	resp, err := http.Get(w.url + "/phones/" + id)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var v phone.View
	_ = json.NewDecoder(resp.Body).Decode(&v)
	return v
}

// client is a plain MCP client of one phone, subscribed to its screen.
type client struct {
	t       *testing.T
	cs      *mcp.ClientSession
	updates chan string
}

func (w *world) client(id string) *client {
	w.t.Helper()
	c := &client{t: w.t, updates: make(chan string, 64)}
	mc := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, &mcp.ClientOptions{
		ResourceUpdatedHandler: func(_ context.Context, r *mcp.ResourceUpdatedNotificationRequest) {
			c.updates <- r.Params.URI
		},
	})
	cs, err := mc.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: w.url + "/phones/" + id + "/mcp"}, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = cs.Close() })
	if err := cs.Subscribe(context.Background(), &mcp.SubscribeParams{URI: phone.ScreenURI}); err != nil {
		w.t.Fatal(err)
	}
	c.cs = cs
	return c
}

// call is one tool call: its structured answer, its text, and whether it
// was refused.
func (c *client) call(name string, args map[string]any) (map[string]any, string, bool) {
	c.t.Helper()
	res, err := c.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		c.t.Fatalf("%s: %v", name, err)
	}
	text := ""
	if len(res.Content) > 0 {
		if tc, ok := res.Content[0].(*mcp.TextContent); ok {
			text = tc.Text
		}
	}
	var out map[string]any
	if res.StructuredContent != nil {
		raw, _ := json.Marshal(res.StructuredContent)
		_ = json.Unmarshal(raw, &out)
	}
	return out, text, res.IsError
}

func (c *client) must(name string, args map[string]any) map[string]any {
	c.t.Helper()
	out, text, isErr := c.call(name, args)
	if isErr {
		c.t.Fatalf("%s(%v) refused: %s", name, args, text)
	}
	return out
}

func (c *client) glance() string {
	c.t.Helper()
	return c.must("glance", nil)["text"].(string)
}

func (c *client) screen() string {
	c.t.Helper()
	res, err := c.cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: phone.ScreenURI})
	if err != nil {
		c.t.Fatal(err)
	}
	return res.Contents[0].Text
}

// pushed waits for notifications/resources/updated on screen://.
func (c *client) pushed() {
	c.t.Helper()
	select {
	case uri := <-c.updates:
		if uri != phone.ScreenURI {
			c.t.Fatalf("updated %q, not the screen", uri)
		}
	case <-time.After(5 * time.Second):
		c.t.Fatal("no notifications/resources/updated on the screen")
	}
}

// quiet: nothing pushed for a while.
func (c *client) quiet(d time.Duration) {
	c.t.Helper()
	select {
	case uri := <-c.updates:
		c.t.Fatalf("pushed %q while it should not have been", uri)
	case <-time.After(d):
	}
}

func (c *client) drain() {
	for {
		select {
		case <-c.updates:
		case <-time.After(300 * time.Millisecond):
			return
		}
	}
}

// eventually waits until the screen, glanced at, has want in it.
func (c *client) eventually(want string) string {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := c.glance()
		if strings.Contains(s, want) {
			return s
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("the screen never showed %q:\n%s", want, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func uid(phoneID string) string { return "@" + phone.UserPrefix + phoneID + ":" + server }

func TestPhonesArePutListedAndDeleted(t *testing.T) {
	w := newWorld(t)
	if code := w.put("carol", "Carol"); code != http.StatusCreated {
		t.Fatalf("PUT /phones/carol: %d", code)
	}
	if code := w.put("carol", "Carol"); code != http.StatusOK {
		t.Fatalf("PUT /phones/carol again: %d", code)
	}
	if code := w.put("Bad Id", "x"); code != http.StatusBadRequest {
		t.Fatalf("PUT a bad id: %d", code)
	}
	v := w.view("carol")
	if v.UserID != uid("carol") || v.Power != phone.On || v.MCP != "/phones/carol/mcp" || v.Name != "Carol" {
		t.Fatalf("GET /phones/carol: %+v", v)
	}
	resp, _ := http.Get(w.url + "/phones")
	var all []phone.View
	_ = json.NewDecoder(resp.Body).Decode(&all)
	_ = resp.Body.Close()
	if len(all) != 1 || all[0].ID != "carol" {
		t.Fatalf("GET /phones: %+v", all)
	}
	req, _ := http.NewRequest(http.MethodDelete, w.url+"/phones/carol", nil)
	resp, _ = http.DefaultClient.Do(req)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE: %d", resp.StatusCode)
	}
	if resp, _ := http.Get(w.url + "/phones/carol/mcp"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a deleted phone's MCP: %d", resp.StatusCode)
	}
}

func TestSendShowsOnTheOthersScreenAndPushesWhileOn(t *testing.T) {
	w := newWorld(t)
	w.put("carol", "Carol")
	w.put("bob", "Bob")
	carol, bob := w.client("carol"), w.client("bob")
	if s := bob.glance(); !strings.Contains(s, "No chats yet") {
		t.Fatalf("a new phone's screen: %s", s)
	}

	out := carol.must("send", map[string]any{"to": uid("bob"), "text": "hi bob"})
	if !strings.HasPrefix(out["chat"].(string), "!") || out["message"] == "" {
		t.Fatalf("send: %v", out)
	}
	bob.pushed()
	s := bob.screen()
	if !strings.Contains(s, "Carol — 1 unread") || !strings.Contains(s, "Carol: hi bob") {
		t.Fatalf("bob's screen after carol's message:\n%s", s)
	}
	if g := bob.glance(); !strings.Contains(g, "Carol: hi bob") {
		t.Fatalf("glance after carol's message:\n%s", g)
	}
	carol.quiet(500 * time.Millisecond) // the sender's own message pushes nothing to it
	if s := carol.glance(); !strings.Contains(s, "Nothing unread") || !strings.Contains(s, "Carol: hi bob") {
		t.Fatalf("carol's own screen:\n%s", s)
	}

	r := bob.must("read", map[string]any{"chat": "Carol"})
	msgs := r["messages"].([]any)
	if r["kind"] != "dm" || r["with"] != uid("carol") || len(msgs) != 1 || msgs[0].(map[string]any)["text"] != "hi bob" {
		t.Fatalf("read: %v", r)
	}
	if s := bob.glance(); !strings.Contains(s, "Nothing unread") {
		t.Fatalf("after read:\n%s", s)
	}

	// The answer, by the chat's name, comes back the same way.
	bob.must("send", map[string]any{"to": "Carol", "text": "hi carol"})
	carol.pushed()
	carol.eventually("Bob: hi carol")
	if v := w.view("bob"); v.Counts["pushed"] < 1 {
		t.Fatalf("bob's counts: %v", v.Counts)
	}
}

func TestSilentPushesNothingAndGlanceShowsIt(t *testing.T) {
	w := newWorld(t)
	w.put("carol", "Carol")
	w.put("bob", "Bob")
	carol, bob := w.client("carol"), w.client("bob")
	if out := bob.must("power", map[string]any{"mode": "silent"}); out["power"] != "silent" || out["was"] != "on" {
		t.Fatalf("power silent: %v", out)
	}
	carol.must("send", map[string]any{"to": uid("bob"), "text": "psst"})
	bob.quiet(time.Second)
	s := bob.eventually("Carol: psst")
	if !strings.Contains(s, "silent") || !strings.Contains(s, "1 unread") {
		t.Fatalf("a silent phone's screen:\n%s", s)
	}
	if v := w.view("bob"); v.Counts["held"] < 1 || v.Counts["pushed"] != 0 {
		t.Fatalf("silent counts: %v", v.Counts)
	}
	bob.must("power", map[string]any{"mode": "on"})
	bob.pushed() // on again, with something new since: told once
}

func TestOffOnlyPowerAnswersAndMessagesWait(t *testing.T) {
	w := newWorld(t)
	w.put("carol", "Carol")
	w.put("bob", "Bob")
	carol, bob := w.client("carol"), w.client("bob")
	bob.must("power", map[string]any{"mode": "off"})

	for tool, args := range map[string]map[string]any{
		"glance": {}, "read": {"chat": "Carol"}, "send": {"to": "Carol", "text": "x"},
		"create_group": {"name": "x", "members": []string{uid("carol")}}, "edit": {"message": "$x", "text": "x"},
		"delete": {"message": "$x"}, "leave": {"chat": "Carol"}, "delete_group": {"chat": "Carol"},
	} {
		_, text, isErr := bob.call(tool, args)
		if !isErr || text != "off: the phone is off" {
			t.Fatalf("%s while off: %q (error %v)", tool, text, isErr)
		}
	}
	if s := bob.screen(); !strings.Contains(s, "dark") {
		t.Fatalf("an off phone's screen: %s", s)
	}

	carol.must("send", map[string]any{"to": uid("bob"), "text": "are you there?"})
	carol.must("send", map[string]any{"to": uid("bob"), "text": "call me"})
	bob.quiet(time.Second)
	if s := bob.screen(); !strings.Contains(s, "dark") {
		t.Fatalf("still off, the screen: %s", s)
	}

	bob.must("power", map[string]any{"mode": "on"})
	bob.pushed() // the screen lit
	s := bob.glance()
	if !strings.Contains(s, "2 unread") || !strings.Contains(s, "Carol: are you there?") || !strings.Contains(s, "Carol: call me") {
		t.Fatalf("on again, what waited:\n%s", s)
	}
	if _, text, isErr := bob.call("power", map[string]any{"mode": "loud"}); !isErr || !strings.HasPrefix(text, "bad_argument") {
		t.Fatalf("power loud: %q", text)
	}
}

func TestChatsAreThePhonesNotTheClients(t *testing.T) {
	w := newWorld(t)
	w.put("carol", "Carol")
	w.put("bob", "Bob")
	carol, bob := w.client("carol"), w.client("bob")
	carol.must("send", map[string]any{"to": uid("bob"), "text": "one"})
	bob.pushed()
	first := bob.glance()

	other := w.client("bob") // another hand, the same phone
	if s := other.glance(); s != first {
		t.Fatalf("a second client sees another screen:\n%s\n---\n%s", s, first)
	}
	other.must("read", map[string]any{"chat": "Carol"})
	if s := bob.glance(); !strings.Contains(s, "Nothing unread") {
		t.Fatalf("read by one client, unread for the other:\n%s", s)
	}

	// Off the host and on again: the same account, the same chats.
	req, _ := http.NewRequest(http.MethodDelete, w.url+"/phones/bob", nil)
	resp, _ := http.DefaultClient.Do(req)
	_ = resp.Body.Close()
	w.put("bob", "Bob")
	again := w.client("bob")
	if s := again.glance(); !strings.Contains(s, "Carol") || !strings.Contains(s, "Carol: one") {
		t.Fatalf("put again, the phone's chats:\n%s", s)
	}
}

func TestGroupEditDeleteAndDeleteGroup(t *testing.T) {
	w := newWorld(t)
	w.put("carol", "Carol")
	w.put("bob", "Bob")
	w.put("dan", "Dan")
	carol, bob, dan := w.client("carol"), w.client("bob"), w.client("dan")

	g := carol.must("create_group", map[string]any{"name": "work", "members": []string{uid("bob"), uid("dan")}})
	room := g["chat"].(string)
	bob.quiet(500 * time.Millisecond) // nothing written in it yet: no news
	bob.eventually("work (group)")
	dan.drain()

	m := carol.must("send", map[string]any{"to": "work", "text": "standup at 10"})
	bob.pushed()
	bob.eventually("work (group) — 1 unread")
	dan.must("send", map[string]any{"to": room, "text": "I'll be late"})
	bob.pushed()
	bob.eventually("Dan: I'll be late")

	carol.must("edit", map[string]any{"message": m["message"], "text": "standup at 11"})
	bob.pushed()
	s := bob.eventually("Carol: standup at 11 (edited)")
	if strings.Contains(s, "standup at 10") {
		t.Fatalf("the old text still shown:\n%s", s)
	}
	if _, text, isErr := bob.call("edit", map[string]any{"message": m["message"], "text": "hacked"}); !isErr || !strings.HasPrefix(text, "forbidden") {
		t.Fatalf("bob edits carol's message: %q", text)
	}

	carol.must("delete", map[string]any{"message": m["message"]})
	bob.pushed()
	bob.eventually("Carol: (deleted)")
	r := bob.must("read", map[string]any{"chat": "work"})
	if r["kind"] != "group" || len(r["members"].([]any)) != 3 {
		t.Fatalf("read the group: %v", r)
	}

	if _, text, isErr := bob.call("delete_group", map[string]any{"chat": "work"}); !isErr || !strings.HasPrefix(text, "forbidden") {
		t.Fatalf("bob deletes carol's group: %q", text)
	}
	bob.drain()
	dan.must("power", map[string]any{"mode": "silent"})
	held := w.view("dan").Counts["held"]
	// The purge pushes nothing to the appservice (as on tuwunel): the host
	// tells the members' screens itself.
	carol.must("delete_group", map[string]any{"chat": "work"})
	if w.hs.Exists(room) {
		t.Fatal("the group is still on the server")
	}
	bob.pushed() // the chat gone from the screen
	if s := bob.screen(); !strings.Contains(s, "work: this chat is gone") {
		t.Fatalf("the news of a deleted group:\n%s", s)
	}
	if s := bob.glance(); strings.Contains(s, "work") {
		t.Fatalf("the deleted group still on bob's screen:\n%s", s)
	}
	if v := w.view("dan"); v.Counts["held"] != held+1 {
		t.Fatalf("silent dan's screen change not held: %v (was %d)", v.Counts, held)
	}
	if s := dan.glance(); strings.Contains(s, "work") {
		t.Fatalf("the deleted group still on dan's screen:\n%s", s)
	}
	dan.must("power", map[string]any{"mode": "on"})

	// leave: gone from one phone, kept by the others.
	carol.must("send", map[string]any{"to": uid("dan"), "text": "just us"})
	dan.must("leave", map[string]any{"chat": "Carol"})
	if s := dan.glance(); strings.Contains(s, "just us") {
		t.Fatalf("a left chat still on the screen:\n%s", s)
	}
	carol.eventually("Carol: just us")
}

func TestAPersonsMessageArrivesLikeAnyOther(t *testing.T) {
	w := newWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	user, token := w.hs.Person("yurii", "Yurii")
	person, err := mautrix.NewClient(w.hs.URL(), id.UserID(user), token)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	dm, err := person.CreateRoom(ctx, &mautrix.ReqCreateRoom{Preset: "trusted_private_chat", IsDirect: true, Invite: []id.UserID{id.UserID(uid("bob"))}})
	if err != nil {
		t.Fatal(err)
	}
	bob.eventually("\n\nYurii") // invited: the phone takes it, the chat stands on the screen
	bob.quiet(500 * time.Millisecond)
	if v := w.view("bob"); v.Counts["pushed"] != 0 || v.Counts["held"] != 0 {
		t.Fatalf("an empty chat counted as news: %v", v.Counts)
	}
	if _, err := person.SendText(ctx, dm.RoomID, "hello bob, it's yurii"); err != nil {
		t.Fatal(err)
	}
	bob.pushed()
	s := bob.eventually("Yurii — 1 unread")
	if n := bob.screen(); !strings.Contains(n, "Yurii — 1 unread") || !strings.Contains(n, "Yurii: hello bob") {
		t.Fatalf("the first message, on screen://:\n%s", n)
	}
	if !strings.Contains(s, "Yurii: hello bob, it's yurii") {
		t.Fatalf("the person's message:\n%s", s)
	}
	if r := bob.must("read", map[string]any{"chat": user}); r["kind"] != "dm" || r["name"] != "Yurii" {
		t.Fatalf("the person's DM, as the phone has it: %v", r)
	}
	bob.must("send", map[string]any{"to": "Yurii", "text": "hi yurii"})
	resp, err := person.Messages(ctx, dm.RoomID, "", "", mautrix.DirectionBackward, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := false
	for _, e := range resp.Chunk {
		if e.Type == event.EventMessage && e.Sender == id.UserID(uid("bob")) {
			_ = e.Content.ParseRaw(e.Type)
			got = got || e.Content.AsMessage().Body == "hi yurii"
		}
	}
	if !got {
		t.Fatal("the person does not see the phone's answer")
	}
}

func (w *world) presence(phoneID, want, status string) {
	w.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got, st := w.hs.Presence(uid(phoneID))
		if got == want && st == status {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("%s's presence: %q %q, want %q %q", phoneID, got, st, want, status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPresenceFollowsPower(t *testing.T) {
	w := newWorld(t)
	w.put("carol", "Carol")
	w.presence("carol", "online", "")
	carol := w.client("carol")
	carol.must("power", map[string]any{"mode": "silent"})
	w.presence("carol", "unavailable", "silent")
	carol.must("power", map[string]any{"mode": "off"})
	w.presence("carol", "offline", "")
	carol.must("power", map[string]any{"mode": "on"})
	w.presence("carol", "online", "")
	req, _ := http.NewRequest(http.MethodDelete, w.url+"/phones/carol", nil)
	resp, _ := http.DefaultClient.Do(req)
	_ = resp.Body.Close()
	w.presence("carol", "offline", "")
}

func TestPresenceIsSetAgainWhileNotOff(t *testing.T) {
	w := newWorld(t, func(w *world) { w.host.PresenceEvery = 50 * time.Millisecond })
	w.put("carol", "Carol")
	w.put("bob", "Bob")
	w.client("bob").must("power", map[string]any{"mode": "off"})
	w.presence("bob", "offline", "")
	w.hs.Lapse() // the homeserver's idle timeout
	w.presence("carol", "online", "")
	time.Sleep(200 * time.Millisecond)
	if got, _ := w.hs.Presence(uid("bob")); got != "" {
		t.Fatalf("an off phone's presence set again: %q", got)
	}
}

func TestPresenceRefusedIsNotThePhonesError(t *testing.T) {
	w := newWorld(t)
	w.hs.DisablePresence()
	if code := w.put("carol", "Carol"); code != http.StatusCreated {
		t.Fatalf("PUT with presence disabled: %d", code)
	}
	carol := w.client("carol")
	if out := carol.must("power", map[string]any{"mode": "off"}); out["power"] != "off" {
		t.Fatalf("power off with presence disabled: %v", out)
	}
	carol.must("power", map[string]any{"mode": "on"})
	carol.must("glance", nil)
}

// A group a person makes and renames before anyone writes is no news, nor is
// the invite held back as such by a silent phone (UNIT-267).
func TestAnEmptyGroupIsNoNews(t *testing.T) {
	w := newWorld(t)
	w.put("bob", "Bob")
	bob := w.client("bob")
	user, token := w.hs.Person("yurii", "Yurii")
	person, err := mautrix.NewClient(w.hs.URL(), id.UserID(user), token)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	g, err := person.CreateRoom(ctx, &mautrix.ReqCreateRoom{Name: "plans", Preset: "private_chat", Invite: []id.UserID{id.UserID(uid("bob"))}})
	if err != nil {
		t.Fatal(err)
	}
	bob.eventually("plans (group)")
	if _, err := person.SendStateEvent(ctx, g.RoomID, event.StateRoomName, "", &event.RoomNameEventContent{Name: "big plans"}); err != nil {
		t.Fatal(err)
	}
	bob.eventually("big plans (group)")
	bob.quiet(500 * time.Millisecond)

	bob.must("power", map[string]any{"mode": "silent"})
	if _, err := person.CreateRoom(ctx, &mautrix.ReqCreateRoom{Preset: "trusted_private_chat", IsDirect: true, Invite: []id.UserID{id.UserID(uid("bob"))}}); err != nil {
		t.Fatal(err)
	}
	bob.eventually("\n\nYurii")
	bob.must("power", map[string]any{"mode": "on"})
	bob.quiet(500 * time.Millisecond)

	if _, err := person.SendText(ctx, g.RoomID, "who is in?"); err != nil {
		t.Fatal(err)
	}
	bob.pushed()
	if s := bob.screen(); !strings.Contains(s, "big plans (group) — 1 unread") || !strings.Contains(s, "Yurii: who is in?") {
		t.Fatalf("the first message:\n%s", s)
	}
}

// screen:// is the chat that changed, alone and both ways; glance is all of
// them (UNIT-268).
func TestTheScreenIsTheNewsAndGlanceIsAll(t *testing.T) {
	w := newWorld(t)
	w.put("carol", "Carol")
	w.put("dan", "Dan")
	w.put("bob", "Bob")
	carol, dan, bob := w.client("carol"), w.client("dan"), w.client("bob")
	if s := bob.screen(); s != "Bob's phone. Nothing new." {
		t.Fatalf("a new phone's news: %q", s)
	}

	carol.must("send", map[string]any{"to": uid("bob"), "text": "he is singing again"})
	bob.pushed()
	bob.must("send", map[string]any{"to": "Carol", "text": "I hear him"})
	time.Sleep(2100 * time.Millisecond) // past what counts as together
	bob.drain()
	dan.must("send", map[string]any{"to": uid("bob"), "text": "lunch?"})
	bob.pushed()
	if s := bob.screen(); s != "Bob's phone.\n\nDan — 1 unread\n  Dan: lunch?" {
		t.Fatalf("dan's message brings more than dan's chat:\n%s", s)
	}
	g := bob.glance()
	if !strings.Contains(g, "Dan: lunch?") || !strings.Contains(g, "\n\nCarol\n  Bob: I hear him") {
		t.Fatalf("glance shows every chat:\n%s", g)
	}

	// One's own last words are there, signed by the phone, on both screens.
	time.Sleep(2100 * time.Millisecond)
	bob.drain()
	carol.must("send", map[string]any{"to": "Bob", "text": "so do I"})
	bob.pushed()
	want := "Bob's phone.\n\nCarol — 1 unread\n  Carol: he is singing again\n  Bob: I hear him\n  Carol: so do I"
	if s := bob.screen(); s != want {
		t.Fatalf("carol's chat, both ways:\n%s\nwant:\n%s", s, want)
	}

	// Two chats at once: the second does not hide the first.
	dan.must("send", map[string]any{"to": "Bob", "text": "hello?"})
	bob.pushed()
	bob.eventually("Dan: hello?")
	if s := bob.screen(); !strings.Contains(s, "Dan: hello?") || !strings.Contains(s, "Carol: so do I") {
		t.Fatalf("two chats changed together:\n%s", s)
	}

	// What came in while silent is all news once on, however far apart.
	bob.must("read", map[string]any{"chat": "Carol"})
	bob.must("read", map[string]any{"chat": "Dan"})
	bob.must("power", map[string]any{"mode": "silent"})
	carol.must("send", map[string]any{"to": "Bob", "text": "first"})
	time.Sleep(2100 * time.Millisecond)
	dan.must("send", map[string]any{"to": "Bob", "text": "second"})
	bob.eventually("Dan: second")
	bob.drain()
	bob.must("power", map[string]any{"mode": "on"})
	bob.pushed()
	if s := bob.screen(); !strings.Contains(s, "Carol: first") || !strings.Contains(s, "Dan: second") {
		t.Fatalf("on again, what was held back:\n%s", s)
	}
	for _, s := range []string{bob.screen(), bob.glance()} {
		if strings.Contains(s, "You:") {
			t.Fatalf("a phone says You:\n%s", s)
		}
	}
}
