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
	rooms map[id.RoomID]bool // the chats it is in, as the network told
	quiet bool               // the screen changed while it was not on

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
	Counts map[string]int64 `json:"counts"`
}

func (p *Phone) view() View {
	return View{ID: p.ID, Name: p.Name, UserID: p.User.String(), Power: p.Power(), MCP: "/phones/" + p.ID + "/mcp",
		Counts: map[string]int64{"pushed": p.pushed.Load(), "held": p.held.Load()}}
}

// Power is the switch's position.
func (p *Phone) Power() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.power
}

func newPhone(n *Network, phoneID, name string) *Phone {
	p := &Phone{ID: phoneID, Name: name, User: n.UserID(phoneID), net: n, power: On, rooms: map[id.RoomID]bool{}}
	p.srv = mcp.NewServer(&mcp.Implementation{Name: "phone", Title: name + "'s phone", Version: Version}, &mcp.ServerOptions{
		Instructions: "A phone with a messenger. glance shows the screen; the screen is also the resource " + ScreenURI +
			", updated while the phone is on. Off, only power answers.",
		SubscribeHandler:   func(context.Context, *mcp.SubscribeRequest) error { return nil },
		UnsubscribeHandler: func(context.Context, *mcp.UnsubscribeRequest) error { return nil },
	})
	p.srv.AddResource(&mcp.Resource{URI: ScreenURI, Name: "screen", MIMEType: "text/plain",
		Description: "What the phone's screen shows now: dark while off; unread first, by chat."},
		func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			text := p.Name + "'s phone: the screen is dark."
			if p.Power() != Off {
				s, err := p.screen(ctx)
				if err != nil {
					return nil, errors.New(matrixErr(err))
				}
				text = s.Text
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: ScreenURI, MIMEType: "text/plain", Text: text}}}, nil
		})
	p.tools()
	p.mcp = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return p.srv }, nil)
	return p
}

// changed: something on the screen is new — a message, an edit, a
// deletion, a chat. On, the screen's subscribers are told; silent or off,
// nothing is pushed and the screen waits to be looked at.
func (p *Phone) changed() {
	p.mu.Lock()
	on := p.power == On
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

// Screen is what the phone shows: unread first, by chat.
type Screen struct {
	Phone  string     `json:"phone"`
	Power  string     `json:"power"`
	Unread int        `json:"unread"`
	Chats  []ChatView `json:"chats"`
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

// shownUnread is how many unread messages of a chat the screen shows.
const shownUnread = 5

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
	power := p.power
	p.mu.Unlock()
	s := &Screen{Phone: p.Name, Power: power, Chats: []ChatView{}}
	type sortable struct {
		v      ChatView
		latest int64
	}
	var all []sortable
	for _, r := range rooms {
		c, err := p.net.chat(ctx, p.User, r, direct)
		if err != nil {
			continue // gone between the two asks
		}
		msgs, _, err := p.net.messages(ctx, p.User, c)
		if err != nil {
			continue
		}
		v := ChatView{Chat: r.String(), Name: c.Name, Kind: c.Kind, With: c.With.String(), Messages: []Message{}}
		var latest int64
		for _, m := range msgs {
			if m.Unread {
				v.Unread++
			}
			latest = m.At.UnixMilli()
		}
		if v.Unread > 0 {
			for _, m := range msgs {
				if m.Unread {
					v.Messages = append(v.Messages, m)
				}
			}
			if len(v.Messages) > shownUnread {
				v.Messages = v.Messages[len(v.Messages)-shownUnread:]
			}
		} else if len(msgs) > 0 {
			v.Messages = append(v.Messages, msgs[len(msgs)-1])
		}
		s.Unread += v.Unread
		all = append(all, sortable{v, latest})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if (all[i].v.Unread > 0) != (all[j].v.Unread > 0) {
			return all[i].v.Unread > 0
		}
		if all[i].latest != all[j].latest {
			return all[i].latest > all[j].latest
		}
		return all[i].v.Name < all[j].v.Name
	})
	for _, x := range all {
		s.Chats = append(s.Chats, x.v)
	}
	s.Text = render(s)
	return s, nil
}

// render draws the screen in words, as a reader of the phone sees it.
func render(s *Screen) string {
	var b strings.Builder
	b.WriteString(s.Phone + "'s phone")
	if s.Power == Silent {
		b.WriteString(", silent")
	}
	switch {
	case len(s.Chats) == 0:
		b.WriteString(". No chats yet.")
		return b.String()
	case s.Unread == 0:
		b.WriteString(". Nothing unread.")
	case s.Unread == 1:
		b.WriteString(". 1 unread message.")
	default:
		fmt.Fprintf(&b, ". %d unread messages.", s.Unread)
	}
	for _, c := range s.Chats {
		b.WriteString("\n\n" + c.Name)
		if c.Kind == "group" {
			b.WriteString(" (group)")
		}
		if c.Unread > 0 {
			fmt.Fprintf(&b, " — %d unread", c.Unread)
			if c.Unread > len(c.Messages) {
				fmt.Fprintf(&b, ", the last %d shown", len(c.Messages))
			}
		}
		for _, m := range c.Messages {
			b.WriteString("\n  " + line(m))
		}
	}
	return b.String()
}

func line(m Message) string {
	from := m.From
	if m.Mine {
		from = "You"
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
