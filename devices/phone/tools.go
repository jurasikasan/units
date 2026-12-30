package phone

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"maunium.net/go/mautrix/id"
)

// The phone's tools (CONTRACT §2.2). Every one but power answers "the phone
// is off" while it is off. Errors are tool errors whose text starts with a
// code: bad_argument, not_found, forbidden, off, limit, network.

type glanceIn struct{}

type readIn struct {
	Chat string `json:"chat" jsonschema:"the chat: its id (!...), the other side's user id (@...) for a DM, or its name as the screen shows it"`
}

type readOut struct {
	Chat     string    `json:"chat"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	With     string    `json:"with,omitempty"`
	Members  []Member  `json:"members"`
	Messages []Message `json:"messages"`
}

type sendIn struct {
	To   string `json:"to" jsonschema:"a chat (its id, or its name as the screen shows it) or a user id (@...): a DM is opened on the first message"`
	Text string `json:"text" jsonschema:"what to write"`
}

type sendOut struct {
	Chat    string `json:"chat"`
	Message string `json:"message"`
}

type groupIn struct {
	Name    string   `json:"name" jsonschema:"the group's name"`
	Members []string `json:"members" jsonschema:"who is in it besides this phone: user ids (@...), or names of people this phone has a DM with"`
}

type groupOut struct {
	Chat    string   `json:"chat"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

type editIn struct {
	Message string `json:"message" jsonschema:"the message's id, as read() gives it; only this phone's own messages"`
	Text    string `json:"text" jsonschema:"the new text"`
}

type editOut struct {
	Chat    string `json:"chat"`
	Message string `json:"message"`
}

type deleteIn struct {
	Message string `json:"message" jsonschema:"the message's id, as read() gives it: this phone's own, or any in a group it is admin of"`
}

type deleteOut struct {
	Chat    string `json:"chat"`
	Message string `json:"message"`
	Deleted bool   `json:"deleted"`
}

type chatIn struct {
	Chat string `json:"chat" jsonschema:"the chat: its id (!...), the other side's user id (@...) for a DM, or its name as the screen shows it"`
}

type leftOut struct {
	Chat string `json:"chat"`
	Name string `json:"name"`
}

type powerIn struct {
	Mode string `json:"mode" jsonschema:"on: the screen is updated and its subscribers told; silent: updated, nobody told, but alarms ring; off: dark, only power answers, messages wait, alarms do not ring and are told as missed when it is on"`
}

type powerOut struct {
	Power string `json:"power"`
	Was   string `json:"was"`
}

func toolErr(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}

func says(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// lit wraps a tool that needs the phone on (or silent): off, it is refused.
func lit[In, Out any](p *Phone, fn func(context.Context, In) (*mcp.CallToolResult, Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		if p.Power() == Off {
			return toolErr(errOff), zero, nil
		}
		res, out, err := fn(ctx, in)
		if err != nil {
			return toolErr(matrixErr(err)), zero, nil
		}
		return res, out, nil
	}
}

func (p *Phone) tools() {
	mcp.AddTool(p.srv, &mcp.Tool{Name: "glance", Description: "Look at the phone's whole screen, every chat: unread first; for a chat with nothing unread, its last message. The alarms set are under them."},
		lit(p, func(ctx context.Context, _ glanceIn) (*mcp.CallToolResult, *Screen, error) {
			s, err := p.screen(ctx)
			if err != nil {
				return nil, nil, err
			}
			return says(s.Text), s, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "read", Description: "Open a chat: its members and last messages, each with its id; the chat is read from then on."},
		lit(p, func(ctx context.Context, in readIn) (*mcp.CallToolResult, *readOut, error) {
			c, _, err := p.resolve(ctx, in.Chat)
			if err != nil {
				return nil, nil, err
			}
			msgs, last, err := p.net.messages(ctx, p.User, c)
			if err != nil {
				return nil, nil, err
			}
			if err := p.net.MarkRead(ctx, p.User, c.Room, last); err != nil {
				return nil, nil, err
			}
			const shown = 20
			if len(msgs) > shown {
				msgs = msgs[len(msgs)-shown:]
			}
			out := &readOut{Chat: c.Room.String(), Name: c.Name, Kind: c.Kind, With: c.With.String(), Members: c.Members, Messages: msgs}
			if out.Messages == nil {
				out.Messages = []Message{}
			}
			var b strings.Builder
			b.WriteString(c.Name)
			if c.Kind == "group" {
				var names []string
				for _, m := range c.Members {
					names = append(names, m.Name)
				}
				b.WriteString(" (group: " + strings.Join(names, ", ") + ")")
			} else {
				b.WriteString(" (" + c.With.String() + ")")
			}
			if len(msgs) == 0 {
				b.WriteString("\n  no messages")
			}
			for _, m := range msgs {
				b.WriteString("\n  [" + m.ID + "] " + line(p.Name, m))
			}
			return says(b.String()), out, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "send", Description: "Write a message: to a chat, or to a user id (a DM is opened on the first message)."},
		lit(p, func(ctx context.Context, in sendIn) (*mcp.CallToolResult, *sendOut, error) {
			if strings.TrimSpace(in.Text) == "" {
				return nil, nil, errors.New("bad_argument: nothing to send")
			}
			room, err := p.sendTo(ctx, strings.TrimSpace(in.To))
			if err != nil {
				return nil, nil, err
			}
			e, err := p.net.Send(ctx, p.User, room, in.Text)
			if err != nil {
				return nil, nil, err
			}
			p.setRoom(room, true)
			return says("sent"), &sendOut{Chat: room.String(), Message: e.String()}, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "create_group", Description: "Make a group chat with a name and members; phones among them are in it at once, a person is invited."},
		lit(p, func(ctx context.Context, in groupIn) (*mcp.CallToolResult, *groupOut, error) {
			name := strings.TrimSpace(in.Name)
			if name == "" {
				return nil, nil, errors.New("bad_argument: a group needs a name")
			}
			members, err := p.members(ctx, in.Members)
			if err != nil {
				return nil, nil, err
			}
			room, err := p.net.CreateGroup(ctx, p.User, name, members)
			if err != nil {
				return nil, nil, err
			}
			p.setRoom(room, true)
			out := &groupOut{Chat: room.String(), Name: name}
			for _, m := range members {
				out.Members = append(out.Members, m.String())
			}
			return says("group " + name + " made"), out, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "edit", Description: "Change the text of one of this phone's own messages; everyone sees it edited."},
		lit(p, func(ctx context.Context, in editIn) (*mcp.CallToolResult, *editOut, error) {
			if strings.TrimSpace(in.Text) == "" {
				return nil, nil, errors.New("bad_argument: no new text")
			}
			room, ev, err := p.net.findMessage(ctx, p.User, id.EventID(strings.TrimSpace(in.Message)))
			if err != nil {
				return nil, nil, err
			}
			if ev.Sender != p.User {
				return nil, nil, errors.New("forbidden: only this phone's own messages can be edited")
			}
			if _, err := p.net.Edit(ctx, p.User, room, ev.ID, in.Text); err != nil {
				return nil, nil, err
			}
			return says("edited"), &editOut{Chat: room.String(), Message: ev.ID.String()}, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "delete", Description: "Delete a message for everyone: this phone's own, or any in a group it is admin of."},
		lit(p, func(ctx context.Context, in deleteIn) (*mcp.CallToolResult, *deleteOut, error) {
			room, ev, err := p.net.findMessage(ctx, p.User, id.EventID(strings.TrimSpace(in.Message)))
			if err != nil {
				return nil, nil, err
			}
			if err := p.net.Redact(ctx, p.User, room, ev.ID); err != nil {
				return nil, nil, err
			}
			return says("deleted"), &deleteOut{Chat: room.String(), Message: ev.ID.String(), Deleted: true}, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "leave", Description: "Leave a chat: it is gone from this phone; the others keep it."},
		lit(p, func(ctx context.Context, in chatIn) (*mcp.CallToolResult, *leftOut, error) {
			c, _, err := p.resolve(ctx, in.Chat)
			if err != nil {
				return nil, nil, err
			}
			if err := p.net.Leave(ctx, p.User, c.Room); err != nil {
				return nil, nil, err
			}
			p.setRoom(c.Room, false)
			return says("left " + c.Name), &leftOut{Chat: c.Room.String(), Name: c.Name}, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "delete_group", Description: "Delete a group for everyone, its history with it; only its admin (whoever made it) can."},
		lit(p, func(ctx context.Context, in chatIn) (*mcp.CallToolResult, *leftOut, error) {
			c, _, err := p.resolve(ctx, in.Chat)
			if err != nil {
				return nil, nil, err
			}
			if c.Kind != "group" {
				return nil, nil, errors.New("bad_argument: " + c.Name + " is a DM, not a group; leave it instead")
			}
			if c.Level < 100 {
				return nil, nil, errors.New("forbidden: only the group's admin can delete " + c.Name)
			}
			if err := p.net.DeleteRoom(ctx, c.Room); err != nil {
				return nil, nil, err
			}
			p.setRoom(c.Room, false)
			if p.host != nil {
				p.host.groupDeleted(p, c.Room, c.Members)
			}
			return says("deleted group " + c.Name), &leftOut{Chat: c.Room.String(), Name: c.Name}, nil
		}))

	mcp.AddTool(p.srv, &mcp.Tool{Name: "power", Description: "Switch the phone on, off or silent. Off, it answers nothing else and messages wait; on again, the screen shows them."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in powerIn) (*mcp.CallToolResult, *powerOut, error) {
			mode := strings.ToLower(strings.TrimSpace(in.Mode))
			if mode != On && mode != Off && mode != Silent {
				return toolErr(fmt.Sprintf("bad_argument: mode %q: on, off or silent", in.Mode)), nil, nil
			}
			out := p.setPower(mode)
			if p.host != nil {
				p.host.presence(ctx, p)
			}
			return says("the phone is " + mode), out, nil
		})
}

// setPower switches the phone. Turned on with something new since it was
// last on — or from off, the screen lit — the subscribers are told.
func (p *Phone) setPower(mode string) *powerOut {
	p.mu.Lock()
	was := p.power
	p.power = mode
	tell := mode == On && was != On && (was == Off || p.quiet)
	if tell && was == Off {
		p.rings = nil // what rang before it went dark
	}
	if tell { // the news now is what was held back; lit with none, what is unread
		if !p.quiet {
			clear(p.news)
		}
		for r := range p.news {
			p.news[r] = time.Now()
		}
	}
	if tell {
		p.forgetLocked(time.Now())
	}
	if mode == On {
		p.quiet = false
	}
	if was == Off && mode != Off && p.dueLocked() { // missed while off: told with the screen lit
		tell = true
	}
	p.mu.Unlock()
	if tell {
		p.push()
	}
	return &powerOut{Power: mode, Was: was}
}

// sendTo is where send writes: a chat of the phone's, or a DM with a user,
// opened if there is none.
func (p *Phone) sendTo(ctx context.Context, to string) (id.RoomID, error) {
	if to == "" {
		return "", errors.New("bad_argument: send to whom?")
	}
	if strings.HasPrefix(to, "@") {
		u := id.UserID(to)
		if _, _, err := u.Parse(); err != nil {
			return "", fmt.Errorf("bad_argument: %q is no user id", to)
		}
		if u == p.User {
			return "", errors.New("bad_argument: that is this phone")
		}
		c, _, err := p.resolve(ctx, to)
		if err == nil {
			return c.Room, nil
		}
		if !strings.HasPrefix(err.Error(), "not_found") {
			return "", err
		}
		return p.net.CreateDM(ctx, p.User, u)
	}
	c, _, err := p.resolve(ctx, to)
	if err != nil {
		if strings.HasPrefix(err.Error(), "not_found") && !strings.HasPrefix(to, "!") {
			return "", fmt.Errorf("not_found: no chat named %q; to write to someone new, give their user id (@...)", to)
		}
		return "", err
	}
	return c.Room, nil
}

// members turns create_group's members into user ids: ids as given, names
// by this phone's DMs.
func (p *Phone) members(ctx context.Context, given []string) ([]id.UserID, error) {
	var out []id.UserID
	seen := map[id.UserID]bool{p.User: true}
	for _, g := range given {
		g = strings.TrimSpace(g)
		var u id.UserID
		if strings.HasPrefix(g, "@") {
			u = id.UserID(g)
			if _, _, err := u.Parse(); err != nil {
				return nil, fmt.Errorf("bad_argument: %q is no user id", g)
			}
		} else {
			c, _, err := p.resolve(ctx, g)
			if err != nil || c.Kind != "dm" {
				return nil, fmt.Errorf("bad_argument: %q: name a member by user id (@...), or by the name of a DM this phone has", g)
			}
			u = c.With
		}
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("bad_argument: a group needs members besides this phone")
	}
	return out, nil
}
