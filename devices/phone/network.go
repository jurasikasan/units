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
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/appservice"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
	"maunium.net/go/mautrix/synapseadmin"
)

// The network (CONTRACT §3): Matrix, the host an appservice owning the
// namespace @phone_<id>:<server>. Only the client-server API (as each phone,
// by the appservice's token and ?user_id=), the appservice API (what the
// homeserver pushes) and the Synapse-compatible admin API (deleting a group)
// are spoken, so any homeserver that has the three can stand behind it.

// UserPrefix is the localpart prefix of every phone's account.
const UserPrefix = "phone_"

// timeline is how many events of a chat are looked at, newest first: the
// window the screen and read() are drawn from.
const timeline = 50

// NetConfig is how the host reaches its homeserver and who it is there.
type NetConfig struct {
	HomeserverURL string // where the client-server API is
	ServerName    string // the homeserver's server_name, the part after ':' in a user id
	ASToken       string // the appservice's token, as the registration's as_token
	HSToken       string // what the homeserver presents when it pushes, the registration's hs_token
	Sender        string // the registration's sender_localpart: the appservice's own user, admin for delete_group
}

// Network is the host's side of Matrix: one appservice, a client per phone.
type Network struct {
	cfg NetConfig
	as  *appservice.AppService

	mu      sync.Mutex
	where   map[id.EventID]id.RoomID // a message seen → its chat: edit and delete are given only the message
	clients map[id.UserID]*mautrix.Client
}

// NewNetwork makes the appservice from cfg. Its HTTP side (what the
// homeserver pushes to) is Handler; the events come out on Events().
func NewNetwork(cfg NetConfig) (*Network, error) {
	if cfg.HomeserverURL == "" || cfg.ServerName == "" || cfg.ASToken == "" || cfg.HSToken == "" {
		return nil, errors.New("the homeserver's URL and server name and the appservice's two tokens are all needed")
	}
	if cfg.Sender == "" {
		cfg.Sender = DefaultSender
	}
	reg := &appservice.Registration{
		ID:              cfg.Sender,
		AppToken:        cfg.ASToken,
		ServerToken:     cfg.HSToken,
		SenderLocalpart: cfg.Sender,
	}
	reg.Namespaces.UserIDs.Register(regexp.MustCompile("^@"+UserPrefix+".*:"+regexp.QuoteMeta(cfg.ServerName)+"$"), true)
	as, err := appservice.CreateFull(appservice.CreateOpts{
		Registration:     reg,
		HomeserverDomain: cfg.ServerName,
		HomeserverURL:    cfg.HomeserverURL,
	})
	if err != nil {
		return nil, err
	}
	as.HTTPClient.Timeout = 30 * time.Second
	as.DefaultHTTPRetries = 1
	return &Network{cfg: cfg, as: as, where: map[id.EventID]id.RoomID{}, clients: map[id.UserID]*mautrix.Client{}}, nil
}

// DefaultSender is the appservice's own localpart when none is named.
const DefaultSender = "phonehost"

// Events is what the homeserver pushed, in order.
func (n *Network) Events() <-chan *event.Event { return n.as.Events }

// Router is the appservice API the homeserver pushes to
// (/_matrix/app/v1/...), checked against the hs_token.
func (n *Network) Router() http.Handler { return n.as.Router }

// UserID is a phone's account.
func (n *Network) UserID(phone string) id.UserID {
	return id.NewUserID(UserPrefix+phone, n.cfg.ServerName)
}

// IsPhone: the user is one of the appservice's phones.
func (n *Network) IsPhone(u id.UserID) bool {
	local, server, err := u.Parse()
	return err == nil && server == n.cfg.ServerName && strings.HasPrefix(local, UserPrefix)
}

// client is the user's client: the appservice's token, ?user_id=. It keeps
// no state store: what a chat is, is asked of the homeserver each time, and
// mautrix's store shares the pushed events' contents, which a join would
// then change under the reader.
func (n *Network) client(u id.UserID) *mautrix.Client {
	n.mu.Lock()
	defer n.mu.Unlock()
	c, ok := n.clients[u]
	if !ok {
		c = n.as.NewMautrixClient(u)
		c.StateStore = nil
		n.clients[u] = c
	}
	return c
}

// Ensure makes the phone's account if it has none, and names it.
func (n *Network) Ensure(ctx context.Context, phone, name string) error {
	in := n.as.Intent(n.UserID(phone))
	if in == nil {
		return fmt.Errorf("no account can be made for %q", phone)
	}
	if err := in.EnsureRegistered(ctx); err != nil {
		return err
	}
	if name != "" {
		return in.Client.SetDisplayName(ctx, name)
	}
	return nil
}

// Rooms is every room the user is joined to.
func (n *Network) Rooms(ctx context.Context, u id.UserID) ([]id.RoomID, error) {
	resp, err := n.client(u).JoinedRooms(ctx)
	if err != nil {
		return nil, err
	}
	return resp.JoinedRooms, nil
}

// Join accepts an invite as the user.
func (n *Network) Join(ctx context.Context, u id.UserID, room id.RoomID) error {
	_, err := n.client(u).JoinRoomByID(ctx, room)
	return err
}

// direct is the user's m.direct: who → their DM rooms.
func (n *Network) direct(ctx context.Context, u id.UserID) (event.DirectChatsEventContent, error) {
	d := event.DirectChatsEventContent{}
	err := n.client(u).GetAccountData(ctx, event.AccountDataDirectChats.Type, &d)
	if errors.Is(err, mautrix.MNotFound) {
		return event.DirectChatsEventContent{}, nil
	}
	return d, err
}

// MarkDirect adds the room to the user's m.direct as a DM with other.
func (n *Network) MarkDirect(ctx context.Context, u, other id.UserID, room id.RoomID) error {
	d, err := n.direct(ctx, u)
	if err != nil {
		return err
	}
	for _, r := range d[other] {
		if r == room {
			return nil
		}
	}
	d[other] = append(d[other], room)
	return n.client(u).SetAccountData(ctx, event.AccountDataDirectChats.Type, d)
}

// Chat is a room as a phone shows it.
type Chat struct {
	Room    id.RoomID
	Kind    string // "dm" or "group"
	Name    string // a group's name; a DM's other side's display name
	With    id.UserID
	Members []Member
	Level   int // the phone's power level in it
}

// Member is one joined to a chat.
type Member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// chat reads what a room is for the user: its name, who is in it, whether
// it is a DM (in the user's m.direct) or a group.
func (n *Network) chat(ctx context.Context, u id.UserID, room id.RoomID, direct event.DirectChatsEventContent) (*Chat, error) {
	cli := n.client(u)
	jm, err := cli.JoinedMembers(ctx, room)
	if err != nil {
		return nil, err
	}
	c := &Chat{Room: room, Kind: "group"}
	for uid, m := range jm.Joined {
		name := m.DisplayName
		if name == "" {
			name = uid.Localpart()
		}
		c.Members = append(c.Members, Member{ID: uid.String(), Name: name})
	}
	sort.Slice(c.Members, func(i, j int) bool { return c.Members[i].ID < c.Members[j].ID })
	for other, rooms := range direct {
		for _, r := range rooms {
			if r == room {
				c.Kind, c.With = "dm", other
			}
		}
	}
	var nm event.RoomNameEventContent
	if err := cli.StateEvent(ctx, room, event.StateRoomName, "", &nm); err == nil {
		c.Name = nm.Name
	}
	if c.Kind == "dm" {
		c.Name = c.With.Localpart()
		for _, m := range c.Members {
			if m.ID == c.With.String() {
				c.Name = m.Name
			}
		}
		if c.Name == c.With.Localpart() {
			if p, err := cli.GetDisplayName(ctx, c.With); err == nil && p.DisplayName != "" {
				c.Name = p.DisplayName
			}
		}
	} else if c.Name == "" {
		var others []string
		for _, m := range c.Members {
			if m.ID != u.String() {
				others = append(others, m.Name)
			}
		}
		c.Name = strings.Join(others, ", ")
	}
	// From room version 12 the creators are above every power level and
	// not in the power levels' users: the create event says who they are.
	var pl event.PowerLevelsEventContent
	if err := cli.StateEvent(ctx, room, event.StatePowerLevels, "", &pl); err == nil {
		if ce, err := cli.FullStateEvent(ctx, room, event.StateCreate, ""); err == nil {
			pl.CreateEvent = ce
		}
		c.Level = pl.GetUserLevel(u)
	}
	return c, nil
}

// Message is one message of a chat as the screen shows it: edits folded in,
// a deletion shown as such.
type Message struct {
	ID      string    `json:"id"`
	From    string    `json:"from"`
	FromID  string    `json:"from_id"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Edited  bool      `json:"edited,omitempty"`
	Deleted bool      `json:"deleted,omitempty"`
	Mine    bool      `json:"mine,omitempty"`
	Unread  bool      `json:"unread,omitempty"`
}

// messages reads the chat's last messages, oldest first, edits folded and
// deletions marked, and which of them came after the user's read marker.
func (n *Network) messages(ctx context.Context, u id.UserID, c *Chat) ([]Message, id.EventID, error) {
	cli := n.client(u)
	resp, err := cli.Messages(ctx, c.Room, "", "", mautrix.DirectionBackward, nil, timeline)
	if err != nil {
		return nil, "", err
	}
	var marker event.FullyReadEventContent
	if err := cli.GetRoomAccountData(ctx, c.Room, event.AccountDataFullyRead.Type, &marker); err != nil && !errors.Is(err, mautrix.MNotFound) {
		return nil, "", err
	}
	names := map[string]string{}
	for _, m := range c.Members {
		names[m.ID] = m.Name
	}
	// Newest first: the latest edit of each message is met before it, and
	// everything until the marker is met came after it. A message of one's
	// own reads the chat up to it, as on any messenger.
	edits := map[id.EventID]string{}
	editor := map[id.EventID]id.UserID{}
	var msgs []Message
	var last id.EventID
	afterMarker, mineNewer := true, false
	for _, evt := range resp.Chunk {
		if last == "" {
			last = evt.ID
		}
		if marker.EventID != "" && evt.ID == marker.EventID {
			afterMarker = false
		}
		if evt.Type != event.EventMessage {
			continue
		}
		_ = evt.Content.ParseRaw(evt.Type)
		mc := evt.Content.AsMessage()
		redacted := evt.Unsigned.RedactedBecause != nil
		if !redacted && mc.RelatesTo != nil && mc.RelatesTo.Type == event.RelReplace {
			target := mc.RelatesTo.EventID
			if _, ok := edits[target]; !ok && mc.NewContent != nil {
				edits[target], editor[target] = mc.NewContent.Body, evt.Sender
			}
			continue
		}
		m := Message{ID: evt.ID.String(), FromID: evt.Sender.String(), From: names[evt.Sender.String()],
			Text: mc.Body, At: time.UnixMilli(evt.Timestamp).UTC(), Mine: evt.Sender == u}
		if m.From == "" {
			m.From = evt.Sender.Localpart()
		}
		switch {
		case redacted || (mc.Body == "" && mc.MsgType == ""):
			m.Deleted, m.Text = true, ""
		case editor[evt.ID] == evt.Sender:
			m.Text, m.Edited = edits[evt.ID], true
		case evt.Unsigned.Relations.GetLatestEdit() != nil:
			if t, ok := n.editText(ctx, cli, c.Room, evt.Unsigned.Relations.GetLatestEdit(), evt.Sender); ok {
				m.Text, m.Edited = t, true
			}
		}
		m.Unread = afterMarker && !m.Mine && !mineNewer
		if m.Mine {
			mineNewer = true
		}
		msgs = append(msgs, m)
		n.remember(evt.ID, c.Room)
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, last, nil
}

// editText is a bundled edit's new text: carried whole (as Synapse does),
// or fetched by its id (servers that bundle only the id, MSC3925).
func (n *Network) editText(ctx context.Context, cli *mautrix.Client, room id.RoomID, le *event.Event, sender id.UserID) (string, bool) {
	ev := le
	if len(ev.Content.VeryRaw) == 0 || ev.Sender == "" {
		got, err := cli.GetEvent(ctx, room, le.ID)
		if err != nil {
			return "", false
		}
		ev = got
	}
	if ev.Sender != sender {
		return "", false
	}
	_ = ev.Content.ParseRaw(event.EventMessage)
	mc := ev.Content.AsMessage()
	if mc.NewContent == nil {
		return "", false
	}
	return mc.NewContent.Body, true
}

func (n *Network) remember(e id.EventID, room id.RoomID) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.where) > 10000 {
		n.where = map[id.EventID]id.RoomID{}
	}
	n.where[e] = room
}

// findMessage is the chat a message is in, among the user's: the one it was
// seen in, else each joined room is asked for it.
func (n *Network) findMessage(ctx context.Context, u id.UserID, e id.EventID) (id.RoomID, *event.Event, error) {
	cli := n.client(u)
	n.mu.Lock()
	room, ok := n.where[e]
	n.mu.Unlock()
	if ok {
		if ev, err := cli.GetEvent(ctx, room, e); err == nil {
			return room, ev, nil
		}
	}
	rooms, err := n.Rooms(ctx, u)
	if err != nil {
		return "", nil, err
	}
	for _, r := range rooms {
		if ev, err := cli.GetEvent(ctx, r, e); err == nil {
			n.remember(e, r)
			return r, ev, nil
		}
	}
	return "", nil, fmt.Errorf("not_found: no message %s in this phone's chats", e)
}

// Send writes text into the room as the user.
func (n *Network) Send(ctx context.Context, u id.UserID, room id.RoomID, text string) (id.EventID, error) {
	resp, err := n.client(u).SendMessageEvent(ctx, room, event.EventMessage, &event.MessageEventContent{MsgType: event.MsgText, Body: text})
	if err != nil {
		return "", err
	}
	n.remember(resp.EventID, room)
	_ = n.MarkRead(ctx, u, room, resp.EventID)
	return resp.EventID, nil
}

// MarkRead moves the user's read marker and receipt to the event.
func (n *Network) MarkRead(ctx context.Context, u id.UserID, room id.RoomID, e id.EventID) error {
	if e == "" {
		return nil
	}
	return n.client(u).SetReadMarkers(ctx, room, &mautrix.ReqSetReadMarkers{Read: e, FullyRead: e})
}

// CreateDM opens a DM from u to other, marked in both sides' m.direct when
// the other is a phone too (a person's client marks its own).
func (n *Network) CreateDM(ctx context.Context, u, other id.UserID) (id.RoomID, error) {
	resp, err := n.client(u).CreateRoom(ctx, &mautrix.ReqCreateRoom{Preset: "trusted_private_chat", IsDirect: true, Invite: []id.UserID{other}})
	if err != nil {
		return "", err
	}
	if err := n.MarkDirect(ctx, u, other, resp.RoomID); err != nil {
		return "", err
	}
	if n.IsPhone(other) {
		if err := n.Join(ctx, other, resp.RoomID); err != nil {
			return "", err
		}
		if err := n.MarkDirect(ctx, other, u, resp.RoomID); err != nil {
			return "", err
		}
	}
	return resp.RoomID, nil
}

// CreateGroup makes a named room with the members invited; phones among
// them join at once, as a phone added to a group is in it.
func (n *Network) CreateGroup(ctx context.Context, u id.UserID, name string, members []id.UserID) (id.RoomID, error) {
	resp, err := n.client(u).CreateRoom(ctx, &mautrix.ReqCreateRoom{Name: name, Preset: "private_chat", Invite: members})
	if err != nil {
		return "", err
	}
	for _, m := range members {
		if n.IsPhone(m) {
			if err := n.Join(ctx, m, resp.RoomID); err != nil {
				return "", err
			}
		}
	}
	return resp.RoomID, nil
}

// Edit replaces a message's text (m.replace).
func (n *Network) Edit(ctx context.Context, u id.UserID, room id.RoomID, e id.EventID, text string) (id.EventID, error) {
	content := &event.MessageEventContent{MsgType: event.MsgText, Body: text}
	content.SetEdit(e) // the new text in m.new_content, "* text" for clients without edits
	resp, err := n.client(u).SendMessageEvent(ctx, room, event.EventMessage, content)
	if err != nil {
		return "", err
	}
	return resp.EventID, nil
}

// Redact deletes a message: the server empties it for everyone.
func (n *Network) Redact(ctx context.Context, u id.UserID, room id.RoomID, e id.EventID) error {
	_, err := n.client(u).RedactEvent(ctx, room, e)
	return err
}

// Leave leaves the room as the user.
func (n *Network) Leave(ctx context.Context, u id.UserID, room id.RoomID) error {
	_, err := n.client(u).LeaveRoom(ctx, room)
	return err
}

// DeleteRoom removes a room from the server with its history: the
// Synapse-compatible admin API, called as the appservice's own user (made a
// server admin when the homeserver was set up).
func (n *Network) DeleteRoom(ctx context.Context, room id.RoomID) error {
	admin := &synapseadmin.Client{Client: n.client(n.as.BotMXID())}
	_, err := admin.DeleteRoom(ctx, room, synapseadmin.ReqDeleteRoom{Purge: true})
	return err
}

// matrixErr says what the homeserver refused, as a tool's error text.
func matrixErr(err error) string {
	if err == nil {
		return ""
	}
	var he mautrix.HTTPError
	if errors.As(err, &he) && he.RespError != nil {
		switch he.RespError.ErrCode {
		case "M_FORBIDDEN":
			return "forbidden: " + he.RespError.Err
		case "M_NOT_FOUND":
			return "not_found: " + he.RespError.Err
		}
		return "network: " + he.RespError.ErrCode + " " + he.RespError.Err
	}
	msg := err.Error()
	for _, code := range []string{"bad_argument: ", "not_found: ", "forbidden: ", "off: ", "limit: "} {
		if strings.HasPrefix(msg, code) {
			return msg
		}
	}
	return "network: " + msg
}

// presenceOf is the Matrix presence a power position shows: on is online;
// silent is there but not answering at once, unavailable with the status
// "silent"; off is offline.
func presenceOf(power string) mautrix.ReqPresence {
	switch power {
	case On:
		return mautrix.ReqPresence{Presence: event.PresenceOnline}
	case Silent:
		return mautrix.ReqPresence{Presence: event.PresenceUnavailable, StatusMsg: Silent}
	}
	return mautrix.ReqPresence{Presence: event.PresenceOffline}
}

// SetPresence sets the user's presence from the phone's power.
func (n *Network) SetPresence(ctx context.Context, u id.UserID, power string) error {
	return n.client(u).SetPresence(ctx, presenceOf(power))
}
