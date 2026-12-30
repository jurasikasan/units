# phone — contract

Revision 2 (UNIT-272): alarms.

## 1. What it is

A device: a host of phones. A phone is a thing a body can hold — an MCP
server whose tools the holding body offers its head and whose screen it shows
its eye — with a messenger as its first app, text only for now, and alarms.

- **One host, many phones.** `PUT /phones/{id}` makes one; its MCP is at
  `/phones/{id}/mcp` (what a thing's `server.json` points at), streamable
  HTTP, stateful (the screen is subscribed to).
- **The network is Matrix.** The host is an appservice owning the namespace
  `@phone_<id>:<server>`. A phone's account is made without a password, by the
  appservice. Chats are rooms: DMs marked in `m.direct`, groups by name.
- **A phone's chats are its account's.** Not its client's, not its holder's:
  two clients of one phone see one screen, read through one is read for the
  other, and a phone in another hand is the same account. Nothing here knows
  hands or bodies.
- **Memory is not the phone's business.** A character remembers what it saw on
  the screen; the chat itself stays on the network.

### What it does not do

- no media, voice messages, reactions, replies or threads yet; an image or a
  file arrives as its body text;
- no encryption: rooms are plain;
- it does not keep phones across a restart: the host carries what was PUT, in
  memory. The accounts, chats and alarms are the homeserver's, so a phone PUT again is
  the same phone with the same chats (its power back on);
- it does not decide anything: who writes what, when to look, when to switch
  off is the holder's.

## 2. A phone

### 2.1 Power

| mode | a new message, edit, deletion or chat | tools | `screen://` | Matrix presence |
|---|---|---|---|---|
| `on` | the screen changes and its subscribers get `notifications/resources/updated` | all | what is on the screen | `online` |
| `silent` | the screen changes, **nothing is pushed** | all | what is on the screen (it says "silent") | `unavailable`, `status_msg` "silent" |
| `off` | **nothing is pushed**; messages still arrive on the network and wait unread | **only `power`**; every other tool answers `off: the phone is off` | dark: "…'s phone: the screen is dark." | `offline` |

A new phone is `on`. Switched to `on` from `off`, the subscribers are told once
(the screen lit); from `silent`, once if anything changed meanwhile. Switching
to `silent` or `off` pushes nothing.

An alarm rings on a `silent` phone as on one that is `on`; `off`, it does not,
and is told as missed once the phone is lit (§2.4).

Presence is what people's clients show of the phone. The host sets it as the
phone at `PUT /phones/{id}` (made or renamed, so also when it is PUT again
after the host restarts: the host keeps nothing), on every `power`, `offline`
at `DELETE /phones/{id}`, and again every 60 seconds for every phone not
`off`, since homeservers let `online` lapse after an idle timeout. A
homeserver that refuses presence (disabled) is logged; it is never an error of
the phone, its tools or the API.

A chat with nothing written in it is no news: a phone added to a group or
opened a DM with, and such a chat renamed, pushes nothing and counts neither as
`pushed` nor as `held`. The chat stands on `glance`; the first message pushes.

Only changes others make push: a phone's own send, edit or delete does not
notify its own subscribers (its caller has the answer).

### 2.2 Tools

Errors are tool errors (`isError: true`) whose text starts with a code:
`bad_argument`, `not_found`, `forbidden`, `off`, `limit` (of the alarms, §2.4),
`network` (the homeserver
refused or did not answer; its errcode follows).

A **chat** is named by its room id (`!…`), by the other side's user id (`@…`,
a DM), or by its name as the screen shows it (a group's name, a DM's other
side's display name; case does not matter; two of one name are refused with
their ids). A **message** is named by its event id, as `read` gives it.

| tool | arguments | answer | |
|---|---|---|---|
| `glance` | — | the whole screen: every chat (below) | |
| `read` | `chat` | `chat, name, kind, with?, members[{id,name}], messages[]` — the last 20, oldest first, each with its id | the chat is read from then on (`m.fully_read`, `m.read`) |
| `send` | `to, text` | `chat, message` | `to` a chat, or a user id: the DM with them, opened on the first message (`is_direct`, both sides' `m.direct` when the other is a phone). Sending reads the chat up to it. |
| `create_group` | `name, members[]` | `chat, name, members[]` | members by user id, or by the name of a DM this phone has; phones among them are in it at once, anyone else invited. The maker is its admin. |
| `edit` | `message, text` | `chat, message` | only the phone's own messages (`m.replace`); everyone's screen shows the new text, "edited" |
| `delete` | `message` | `chat, message, deleted` | a redaction: the phone's own messages, or any where its power allows; shown as "deleted" |
| `leave` | `chat` | `chat, name` | gone from this phone; the others keep it |
| `delete_group` | `chat` | `chat, name` | only a group, only by its admin (power level 100, or its creator in room version 12): the room and its history removed from the server for everyone |
| `set_alarm` | `time, text, every_day?` | `time, every_day, text, at, timezone` | `time` is `HH:MM` of a 24-hour clock, the phone's; `at` the moment it will ring, which the words of the answer say with the day (§2.4) |
| `drop_alarm` | `time` | the same, of the one dropped | it will not ring |
| `power` | `mode`: `on`, `off`, `silent` | `power, was` | answers in every mode |

A group deleted by `delete_group` is gone from the screens of the host's
other phones that were in it, and their subscribers are told (on), or it is
held (silent, off): the host tells them itself, since a homeserver's purge may
put the members out without a word to the appservice (tuwunel does). A group
deleted by someone else through the admin API, or by another host, reaches no
phone here as an event: it is simply gone from the screen the next time it is
looked at, and nothing is pushed.

An invite to a phone is accepted by the host as it arrives: a phone is in the
chats it is added to, a DM marked as one. A person's message from any Matrix
client (Element) arrives like any other.

### 2.3 The screen

`screen://` is the news, `glance` is everything.

**`screen://`** is the chat that changed last, alone, with its last 5 messages
both ways, whether read or not. So a message from one person is not read next
to what others said. Chats that changed within 2 seconds of each other are
shown together, since a subscriber reads after it is told; so are all that
changed while the phone was `silent` or `off`, once it is on. It stays the same
until the next change. With no news known (the host just started, or the phone
lit with nothing new) it shows the chats with something unread, or says
"Nothing new.". A chat it was put out of, or that was deleted, is said to be
gone. A change further back than the 5 messages does not show in it.

```
Bob's phone.

Carol — 1 unread
  Carol: he is singing again
  Bob: I hear him
  Carol: so do I
```

What was sent from the phone is signed with the phone's name, here and in
`glance` and `read`, never "You": a phone changes hands, and whether its holder
wrote it the holder's own memory knows. The structured answers mark it `mine`.

**`glance`** is every chat, with the alarms set under them, and answers it
structured too (`alarms[]`, each `time, every_day, text, at`, beside): `phone, power, unread, chats[]`, each chat
`chat, name, kind (dm|group), with?, unread, messages[]`, each message
`id, from, from_id, text, at, edited?, deleted?, mine?, unread?`.

Chats with something unread come first, then by their last message, newest
first. A chat with something unread shows its unread messages (the last 5); one
with nothing unread shows its last message. Unread: from someone else, after
the phone's read marker, and after its own last message. An edited message
shows its newest text and "(edited)"; a deleted one "(deleted)". In words:

```
Bob's phone. 2 unread messages.

work (group) — 1 unread
  Carol: standup at 11 (edited)

Carol — 1 unread
  Carol: call me

Yurii
  Bob: hi yurii
```

### 2.4 Alarms

Whoever holds the phone sets an alarm: a time and a few words (up to 200
characters) of its own. At that time the words come back to the subscribers of
`screen://` in one `notifications/resources/updated`. Nothing makes anybody act
on it.

- **When.** `HH:MM`, the next time the phone's clock shows it: later today, or
  tomorrow when it has passed. Once, or every day. The answer says the day.
- **Whose clock.** The phone's: `timezone` in its `PUT` (an IANA name), else the
  host's `PHONE_TIMEZONE`, else UTC. The host knows no holder and no place, so
  whoever puts the phone gives it the zone its holder reads the time by. A phone
  put with another zone goes by it at once: an alarm of every day keeps its
  hour, one for once its moment.
- **The ring** is the news, alone: "Alarm", the day and time, that it was set on
  this phone and is no message, the words, and the alarms still set. A chat
  that changed within 2 seconds of it is shown under it, as two chats are; on a
  silent phone nothing the phone is silent about is.
- **`silent`** rings. **`off`** does not.
- **Missed.** An alarm is told once, and to somebody: with the phone off, off
  the host, or nobody subscribed to the screen, it waits, and is told as soon as
  that ends, as "Missed alarm" when over a minute late. Of one of every day,
  days missed are one, the last. Told, one for once is set no more. A client
  gone without closing its session still counts as somebody, and what rings then
  is not told again.
- **How many.** 10 set on a phone at most, and no two rings within 5 minutes
  (`PHONE_ALARM_GAP`), the last one rung included, so a chain of alarms is no
  faster. More is refused with `limit: …`, saying what is in the way. An alarm is
  named by its time.
- **Whose they are.** The phone's, as its chats are: whoever holds it next has
  them. They are kept in the account's data on the homeserver
  (`units.phone.alarms`) and are there when the phone is PUT again. When it does
  not take one, the alarm is not set, and the answer is `network: …`.

```
Bob's phone.

Alarm, Wednesday 30 December, 08:40 (set on this phone, not a message)
  leave for work

Alarms still set:
  Thursday 31 December, 07:00, every day: get up
```

## 3. The network

The host speaks three APIs and nothing else, so any homeserver that has them
can stand behind it (tuwunel v2.1.0 is the one it is shown with; Synapse takes
its place unchanged):

- **client-server**, as each phone: the appservice's `as_token` with
  `?user_id=@phone_<id>:<server>`, presence
  (`PUT /_matrix/client/v3/presence/{userId}/status`) and account data
  (`m.direct`, the alarms) among it;
- **appservice**: the homeserver pushes transactions to
  `PUT /_matrix/app/v1/transactions/{txnId}` on the host's port, with the
  `hs_token`;
- **Synapse-compatible admin**: `DELETE /_synapse/admin/v2/rooms/{roomId}`
  (purge) for `delete_group`, called as the appservice's sender, which the
  homeserver's setup makes a server admin.

The homeserver needs the host's registration (namespace `@phone_.*:<server>`,
exclusive; `url` the host; the two tokens; `sender_localpart` as
`PHONE_AS_SENDER`). On tuwunel, `[global.rooms.relations] bundle_edits = true`
puts edits on the originals; without it the host still folds the edits it
finds in a chat's last 50 events.

## 4. The host's API

| call | |
|---|---|
| `PUT /phones/{id}` `{"name": "…", "timezone": "…"}` | `201` made (its account too, if it had none), `200` changed; both are what they are said to be each time: left out, the defaults; a `timezone` that is none is a `400`; `id` is 2–32 of `a-z0-9_-`, a letter first; `name` defaults to the id |
| `GET /phones`, `GET /phones/{id}` | `id, name, user_id, power, mcp, timezone, alarms, counts` — `pushed` (notifications sent), `held` (changes while silent or off) |
| `DELETE /phones/{id}` | `204`: off the host, its presence `offline`; the account and its chats stay |
| `/phones/{id}/mcp` | the phone's MCP |
| `GET /health` | `ok` |

Config in [`unit.yaml`](unit.yaml); the tokens come from the environment,
never from tracked files.
