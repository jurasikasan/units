package phone

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// A phone (CONTRACT §2): an account on the network, a power switch and a
// screen, offered to whoever holds it as one MCP server. Its chats are its
// account's: two clients of the same phone see the same screen, and a phone
// in another hand is the same account. The host knows nothing of hands.

// Version is the host's, told to MCP clients.
var Version = "dev"

// ScreenURI is the phone's screen as a resource.
const ScreenURI = "screen://"

// The power switch.
const (
	On     = "on"
	Off    = "off"
	Silent = "silent"
)

// errOff is every tool's answer but power's while the phone is off.
const errOff = "off: the phone is off"

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// CheckID: a phone's id is 2–32 of lower-case letters, digits, '_' and '-',
// a letter first; its account is @phone_<id>:<server>.
func CheckID(s string) error {
	if !idPattern.MatchString(s) {
		return fmt.Errorf("%q: a phone is 2–32 of lower-case letters, digits, '_' and '-', a letter first", s)
	}
	return nil
}

// Phone is one phone on the host.
type Phone struct {
	ID   string
	Name string
	User id.UserID

	net  *Network
	host *Host // the phones beside it: a group it deletes is gone from theirs too
	srv  *mcp.Server
	mcp  http.Handler

	presence sync.Mutex // one presence call at a time, so a refresh never lands after a newer switch

	mu    sync.Mutex
	power string
	rooms map[id.RoomID]bool      // the chats it is in, as the network told
	quiet bool                    // the screen changed while it was not on
	news  map[id.RoomID]time.Time // the chats screen:// shows: what changed last, or while it was not on, and when
	names map[id.RoomID]string    // the chats' names as last seen, to say which one is gone

	// The alarms (alarm.go), under mu too.
	zone         *time.Location                   // the phone's clock
	alarms       []Alarm                          // set, the next to ring first
	rang         time.Time                        // the last ring
	rings        []ring                           // on the screen: what rang last
	alarmsLoaded bool                             // read from the account
	unsaved      bool                             // changed since they were kept there
	subs         map[*mcp.ServerSession]time.Time // who asked for the screen's updates, and when

	saving sync.Mutex // one reading or keeping of the alarms at a time; taken before mu

	pushed atomic.Int64 // notifications/resources/updated sent
	held   atomic.Int64 // screen changes while silent or off: nothing pushed
}

// View is a phone as the host's API tells it.
type View struct {
	ID     string           `json:"id"`
	Name   string           `json:"name"`
	UserID string           `json:"user_id"`
	Power  string           `json:"power"`
	MCP    string           `json:"mcp"`
	Zone   string           `json:"timezone"`
	Alarms []Alarm          `json:"alarms"`
	Counts map[string]int64 `json:"counts"`
}

func (p *Phone) view() View {
	p.mu.Lock()
	power, zone, alarms := p.power, p.zone, inZone(p.alarms, p.zone)
	p.mu.Unlock()
	return View{ID: p.ID, Name: p.Name, UserID: p.User.String(), Power: power, MCP: "/phones/" + p.ID + "/mcp",
		Zone: zone.String(), Alarms: alarms,
		Counts: map[string]int64{"pushed": p.pushed.Load(), "held": p.held.Load()}}
}

// Power is the switch's position.
func (p *Phone) Power() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.power
}

func newPhone(n *Network, phoneID, name string) *Phone {
	p := &Phone{ID: phoneID, Name: name, User: n.UserID(phoneID), net: n, power: On, rooms: map[id.RoomID]bool{},
		news: map[id.RoomID]time.Time{}, names: map[id.RoomID]string{},
		zone: time.UTC, subs: map[*mcp.ServerSession]time.Time{}}
	p.srv = mcp.NewServer(&mcp.Implementation{Name: "phone", Title: name + "'s phone", Version: Version}, &mcp.ServerOptions{
		Instructions: "A phone with a messenger. glance shows the whole screen; what is new on it is the resource " + ScreenURI +
			", updated while the phone is on. Off, only power answers.",
		SubscribeHandler: func(_ context.Context, r *mcp.SubscribeRequest) error {
			if r.Params.URI == ScreenURI {
				p.subscribed(r.Session, true)
			}
			return nil
		},
		UnsubscribeHandler: func(_ context.Context, r *mcp.UnsubscribeRequest) error {
			if r.Params.URI == ScreenURI {
				p.subscribed(r.Session, false)
			}
			return nil
		},
	})
	p.srv.AddResource(&mcp.Resource{URI: ScreenURI, Name: "screen", MIMEType: "text/plain",
		Description: "What is new on the phone: the chat that changed last, with its last messages both ways, or the alarm that rings; dark while off. glance shows every chat and alarm."},
		func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			text := p.Name + "'s phone: the screen is dark."
			if p.Power() != Off {
				s, err := p.newsScreen(ctx)
				if err != nil {
					return nil, errors.New(matrixErr(err))
				}
				text = s
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: ScreenURI, MIMEType: "text/plain", Text: text}}}, nil
		})
	p.tools()
	p.alarmTools()
	p.mcp = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return p.srv }, nil)
	return p
}

// together is how close two chats' changes are to be shown as one piece of
// news: a subscriber reads the screen after it is told, and a change in
// another chat in between must not hide the first.
const together = 2 * time.Second

// changed: something in a chat is new — a message, an edit, a deletion, a
// name, or the chat itself gone. On, the screen's subscribers are told;
// silent or off, nothing is pushed and the news waits.
func (p *Phone) changed(room id.RoomID) {
	now := time.Now()
	p.mu.Lock()
	on := p.power == On
	p.forgetLocked(now)
	p.news[room] = now
	if !on {
		p.quiet = true
	}
	p.mu.Unlock()
	if !on {
		p.held.Add(1)
		return
	}
	p.push()
}

// forgetLocked drops from the news what is older than together, something
// newer having come; p.mu is held. What a phone not on held back stays news
// until it is on.
func (p *Phone) forgetLocked(now time.Time) {
	if p.power == On || !p.quiet {
		for r, at := range p.news {
			if now.Sub(at) > together {
				delete(p.news, r)
			}
		}
	}
	var kept []ring
	for _, r := range p.rings {
		if now.Sub(r.shown) <= together {
			kept = append(kept, r)
		}
	}
	p.rings = kept
}

// changedIfWritten is changed for what happens to a chat around its
// messages (joined, renamed): with nothing written in it yet it is no news
// (UNIT-267). Not known, it is none either: the first message will tell.
func (p *Phone) changedIfWritten(ctx context.Context, room id.RoomID) {
	msgs, _, err := p.net.messages(ctx, p.User, &Chat{Room: room})
	if err == nil && len(msgs) > 0 {
		p.changed(room)
	}
}

func (p *Phone) push() {
	p.pushed.Add(1)
	go func() {
		_ = p.srv.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: ScreenURI})
	}()
}

func (p *Phone) inRoom(r id.RoomID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rooms[r]
}

func (p *Phone) setRoom(r id.RoomID, in bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if in {
		p.rooms[r] = true
	} else {
		delete(p.rooms, r)
	}
}

func (p *Phone) loadRooms(ctx context.Context) error {
	rooms, err := p.net.Rooms(ctx, p.User)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rooms = map[id.RoomID]bool{}
	for _, r := range rooms {
		p.rooms[r] = true
	}
	return nil
}

// Screen is all the phone shows, as glance gives it: unread first, by chat.
type Screen struct {
	Phone  string     `json:"phone"`
	Power  string     `json:"power"`
	Unread int        `json:"unread"`
	Chats  []ChatView `json:"chats"`
	Alarms []Alarm    `json:"alarms"`
	Text   string     `json:"text"`
}

// ChatView is one chat on the screen: its unread messages, or its last one
// when nothing is unread.
type ChatView struct {
	Chat     string    `json:"chat"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	With     string    `json:"with,omitempty"`
	Unread   int       `json:"unread"`
	Messages []Message `json:"messages"`
}

// shown is how many messages of a chat the screen shows.
const shown = 5

func (p *Phone) screen(ctx context.Context) (*Screen, error) {
	if err := p.loadRooms(ctx); err != nil {
		return nil, err
	}
	direct, err := p.net.direct(ctx, p.User)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	rooms := make([]id.RoomID, 0, len(p.rooms))
	for r := range p.rooms {
		rooms = append(rooms, r)
	}
	power, zone, alarms := p.power, p.zone, inZone(p.alarms, p.zone)
	p.mu.Unlock()
	s := &Screen{Phone: p.Name, Power: power, Chats: []ChatView{}, Alarms: alarms}
	var all []drawn
	for _, r := range rooms {
		d, err := p.draw(ctx, r, direct)
		if err != nil {
			continue // gone between the two asks
		}
		v := &d.v
		if v.Unread > 0 {
			v.Messages = lastOf(unreadOf(d.msgs), shown)
		} else {
			v.Messages = lastOf(d.msgs, 1)
		}
		s.Unread += v.Unread
		all = append(all, d)
	}
	sortChats(all)
	for _, x := range all {
		s.Chats = append(s.Chats, x.v)
	}
	s.Text = render(s)
	var b strings.Builder
	writeAlarms(&b, "Alarms set:", alarms, zone)
	s.Text += b.String()
	return s, nil
}

// newsScreen is what screen:// shows (UNIT-268): the chat that changed last,
// alone, with its last messages both ways, so that what one person wrote is
// not read next to what others did. Chats that changed together, or while the
// phone was not on, are shown together. With no news known (the host just
// started, the phone lit with nothing new) it is what is unread. An alarm is
// news of its own; ringing on a silent phone it does not bring the messages
// the phone is silent about.
func (p *Phone) newsScreen(ctx context.Context) (string, error) {
	if err := p.loadRooms(ctx); err != nil {
		return "", err
	}
	direct, err := p.net.direct(ctx, p.User)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	rings, zone := p.rings, p.zone
	held := len(rings) > 0 && p.power == Silent && p.quiet
	known := len(p.news) > 0 || len(rings) > 0
	alarms := append([]Alarm{}, p.alarms...)
	var rooms []id.RoomID
	var gone []string
	for r := range p.news {
		if held {
			break
		}
		if !p.rooms[r] {
			gone = append(gone, p.names[r])
			continue
		}
		rooms = append(rooms, r)
	}
	if !known {
		for r := range p.rooms {
			rooms = append(rooms, r)
		}
	}
	power := p.power
	p.mu.Unlock()
	var all []drawn
	for _, r := range rooms {
		d, err := p.draw(ctx, r, direct)
		if err != nil || (!known && d.v.Unread == 0) {
			continue
		}
		d.v.Messages = lastOf(d.msgs, shown)
		all = append(all, d)
	}
	sortChats(all)
	sort.Strings(gone)
	var b strings.Builder
	b.WriteString(title(p.Name, power))
	if len(all) == 0 && len(gone) == 0 && len(rings) == 0 {
		b.WriteString(" Nothing new.")
	}
	for _, r := range rings {
		writeRing(&b, r, zone)
	}
	if len(rings) > 0 {
		writeAlarms(&b, "Alarms still set:", alarms, zone)
	}
	for _, d := range all {
		writeChat(&b, p.Name, d.v)
	}
	for _, name := range gone {
		if name == "" {
			name = "A chat"
		}
		b.WriteString("\n\n" + name + ": this chat is gone from the phone.")
	}
	return b.String(), nil
}

// drawn is a chat read from the network, to be shown.
type drawn struct {
	v      ChatView // but for its Messages, which each screen picks
	msgs   []Message
	latest int64
}

func (p *Phone) draw(ctx context.Context, r id.RoomID, direct event.DirectChatsEventContent) (drawn, error) {
	c, err := p.net.chat(ctx, p.User, r, direct)
	if err != nil {
		return drawn{}, err
	}
	msgs, _, err := p.net.messages(ctx, p.User, c)
	if err != nil {
		return drawn{}, err
	}
	p.mu.Lock()
	p.names[r] = c.Name
	p.mu.Unlock()
	d := drawn{v: ChatView{Chat: r.String(), Name: c.Name, Kind: c.Kind, With: c.With.String()}, msgs: msgs}
	d.v.Unread = len(unreadOf(msgs))
	if len(msgs) > 0 {
		d.latest = msgs[len(msgs)-1].At.UnixMilli()
	}
	return d, nil
}

func unreadOf(msgs []Message) []Message {
	var out []Message
	for _, m := range msgs {
		if m.Unread {
			out = append(out, m)
		}
	}
	return out
}

// lastOf is the last n of msgs, never nil: a chat's messages are a list in
// glance's answer, an empty one too.
func lastOf(msgs []Message, n int) []Message {
	if len(msgs) > n {
		msgs = msgs[len(msgs)-n:]
	}
	return append([]Message{}, msgs...)
}

// sortChats: those with something unread first, then the newest.
func sortChats(all []drawn) {
	sort.SliceStable(all, func(i, j int) bool {
		if (all[i].v.Unread > 0) != (all[j].v.Unread > 0) {
			return all[i].v.Unread > 0
		}
		if all[i].latest != all[j].latest {
			return all[i].latest > all[j].latest
		}
		return all[i].v.Name < all[j].v.Name
	})
}

// render draws the screen in words, as a reader of the phone sees it.
func render(s *Screen) string {
	var b strings.Builder
	b.WriteString(title(s.Phone, s.Power))
	switch {
	case len(s.Chats) == 0:
		b.WriteString(" No chats yet.")
		return b.String()
	case s.Unread == 0:
		b.WriteString(" Nothing unread.")
	case s.Unread == 1:
		b.WriteString(" 1 unread message.")
	default:
		fmt.Fprintf(&b, " %d unread messages.", s.Unread)
	}
	for _, c := range s.Chats {
		writeChat(&b, s.Phone, c)
	}
	return b.String()
}

func title(phone, power string) string {
	if power == Silent {
		return phone + "'s phone, silent."
	}
	return phone + "'s phone."
}

func writeChat(b *strings.Builder, phone string, c ChatView) {
	b.WriteString("\n\n" + c.Name)
	if c.Kind == "group" {
		b.WriteString(" (group)")
	}
	if c.Unread > 0 {
		fmt.Fprintf(b, " — %d unread", c.Unread)
		if c.Unread > len(c.Messages) {
			fmt.Fprintf(b, ", the last %d shown", len(c.Messages))
		}
	}
	for _, m := range c.Messages {
		b.WriteString("\n  " + line(phone, m))
	}
}

// line is a message in words. What was sent from this phone is signed with
// the phone's name, never "You": a phone changes hands, and whether its
// holder wrote it the holder's own memory knows (UNIT-268).
func line(phone string, m Message) string {
	from := m.From
	if m.Mine {
		from = phone
	}
	switch {
	case m.Deleted:
		return from + ": (deleted)"
	case m.Edited:
		return from + ": " + m.Text + " (edited)"
	}
	return from + ": " + m.Text
}

// resolve finds one of the phone's chats: by room id, by the other side's
// user id (a DM), or by name — a group's, or a DM's other side's.
func (p *Phone) resolve(ctx context.Context, chat string) (*Chat, event.DirectChatsEventContent, error) {
	chat = strings.TrimSpace(chat)
	if chat == "" {
		return nil, nil, errors.New("bad_argument: no chat named")
	}
	if err := p.loadRooms(ctx); err != nil {
		return nil, nil, err
	}
	direct, err := p.net.direct(ctx, p.User)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case strings.HasPrefix(chat, "!"):
		r := id.RoomID(chat)
		if !p.inRoom(r) {
			return nil, nil, fmt.Errorf("not_found: this phone is not in %s", chat)
		}
		c, err := p.net.chat(ctx, p.User, r, direct)
		return c, direct, err
	case strings.HasPrefix(chat, "@"):
		for _, r := range direct[id.UserID(chat)] {
			if p.inRoom(r) {
				c, err := p.net.chat(ctx, p.User, r, direct)
				return c, direct, err
			}
		}
		return nil, direct, fmt.Errorf("not_found: no chat with %s", chat)
	}
	p.mu.Lock()
	rooms := make([]id.RoomID, 0, len(p.rooms))
	for r := range p.rooms {
		rooms = append(rooms, r)
	}
	p.mu.Unlock()
	var found []*Chat
	for _, r := range rooms {
		c, err := p.net.chat(ctx, p.User, r, direct)
		if err == nil && strings.EqualFold(c.Name, chat) {
			found = append(found, c)
		}
	}
	switch len(found) {
	case 0:
		return nil, direct, fmt.Errorf("not_found: no chat named %q", chat)
	case 1:
		return found[0], direct, nil
	}
	var ids []string
	for _, c := range found {
		ids = append(ids, c.Room.String())
	}
	sort.Strings(ids)
	return nil, direct, fmt.Errorf("bad_argument: %d chats are named %q; name one by id: %s", len(found), chat, strings.Join(ids, ", "))
}
