# devices/phone

A host of phones, each a Matrix account with a messenger on it, offered as an
MCP server a body can hold. What it promises is [`CONTRACT.md`](CONTRACT.md);
this file is for working inside it. (`devices/communications/sip_phone` is a
telephone line, not this.)

- `network.go` — Matrix through mautrix-go: the appservice (its push handler
  mounted on the host's own port), one client per phone masquerading by
  `?user_id=`, kept without mautrix's state store (it shares the pushed events'
  contents, which a join would then change under the reader). What a chat is,
  its last 50 events with edits folded and redactions marked, and the read
  marker, are asked of the homeserver each time: nothing about chats is kept
  here. `DeleteRoom` is mautrix's `synapseadmin`; `SetPresence` the power as
  Matrix presence.
- `phone.go` — a phone: power, the screen (computed, rendered in words), the
  chat resolver, and the push: `changed()` sends
  `notifications/resources/updated` on `screen://` while on, counts it as held
  otherwise.
- `tools.go` — the MCP tools (official go-sdk); `lit` refuses all but `power`
  while off.
- `host.go` — the phones by id, the HTTP API, and the loop over what the
  homeserver pushes: invites to phones accepted (a DM marked in `m.direct`),
  messages, edits, redactions and renames turned into screen changes for the
  phones in the room other than the sender. Presence is set at PUT, on every
  `power`, on DELETE (offline) and every 60s for each phone not off; one
  call at a time per phone, a refusal only logged.
- `alarm.go` — the alarms: a tick a second over the phones, those due put on
  the screen when somebody is subscribed to it, the rest left to wait; kept in
  the account's data. Tests move the clock (`Host.Now`).
- `internal/fakehs` — the far end of the tests: an in-process homeserver with
  the client-server subset (presence too, which it can lapse or refuse),
  appservice push (ordered, retried) and the admin
  room delete; rooms are version 12 (creators above power levels), edits
  bundled whole. `check.sh` needs no docker.

## Run the showcase

It pulls tuwunel and builds the host's image: a heavy run.

```bash
sh devices/phone/showcase/run.sh
```

The demo prints each check as `ok: …` and ends with `PASS`: two phones (and a
third for the group) on a real tuwunel v2.1.0; a send pushed to the other's
client while on; silent pushes nothing and glance shows it; off, only `power`
answers, messages wait and are seen once on; a second client of the same phone
sees the same screen; a group with an edit and a delete on the screen, deleted
by its admin; a person registered with a token, as Element does, writing to a
phone and reading its answer; that person seeing the phone online, unavailable
"silent", offline and online again as its power goes; an alarm that rings on
a silent phone at its minute, and one dropped that does not. Then `run.sh` restarts
the host, and the demo's second phase sees the phone still offline (left off,
the host carrying nothing) and online once PUT again.

## Decisions

- Presence is the power, not activity: `silent` is `unavailable` with the
  status "silent" (there, not answering at once), not `online` with a status,
  so clients that show only the dot show it too. It is set again every 60s
  because homeservers let `online` lapse after their idle timeouts; a
  homeserver with presence disabled costs a log line, nothing more.

- The alarms are in the account's data, not on a volume (UNIT-272): the host
  still keeps nothing, and a phone moved to another host has them.
- A ring says the day: an eye passes over a screen that reads as it did before
  (`is_state`), and a daily alarm in the same words would be seen once.
- An alarm waits for a subscriber rather than ring to nobody: a body takes some
  seconds to take its phone up again after a restart.
- What is pushed is the news, not the whole screen (UNIT-268): with every
  chat's last line in one percept a model answered one person with what was
  said to another. An invite is no news until something is written (UNIT-267):
  it woke the holder for an empty chat, seconds before the message.
- `screen://` stays one resource. MCP lets an update name a sub-resource (a
  chat of its own), but the Go SDK sends it only to those subscribed to that
  exact URI; hence the 2 seconds within which changes are shown together.
- The screen counts a deleted unread message as unread, shown "(deleted)": it
  was there and is not read.
- Sending reads the chat up to the message sent, as on any messenger.
- `edit` is refused for others' messages here (servers accept such an edit,
  clients ignore it); `delete` is left to the server's power levels.
- `delete_group` is refused unless the phone is the room's admin, since the
  host's own admin rights would otherwise let any member delete any group.
