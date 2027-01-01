# phone — contract

A host of phones. A phone is a thing a body can hold: an MCP server whose tools the body offers its
head and whose screen it shows its eye. On it are a messenger, text only, and alarms. It decides
nothing: who writes what, when to look and when to switch off is the holder's.

## 1. What it is

- **One host, many phones.** `PUT /phones/{id}` (§4) makes one; its MCP is at `/phones/{id}/mcp`,
  what a thing's `server.json` points at: streamable HTTP, stateful, for the screen is subscribed to.
- **The network is Matrix.** A phone is the account `@phone_<id>:<server>`, made by the host, an
  appservice. Chats are rooms: DMs marked in `m.direct`, groups by name.
- **Chats and alarms are the account's**, not a client's or a holder's. Two clients of a phone see
  one screen, what is read through one is read for the other, and a phone in another hand is the
  same phone.
- **The host keeps nothing across a restart.** A phone has to be PUT again, and then has the same
  chats and alarms, and is `on`.

Not here: media, voice messages, reactions, replies, threads (an image or a file is its body text),
and encryption.

## 2. A phone

### 2.1 Power

| Mode | Something new | Tools | `screen://` | Matrix presence |
|---|---|---|---|---|
| `on` | subscribers of `screen://` get `notifications/resources/updated` | all | the news | `online` |
| `silent` | nothing is pushed | all | the news; it says "silent" | `unavailable`, `status_msg` "silent" |
| `off` | nothing is pushed; messages wait unread on the network | only `power`; the rest answer `off: the phone is off` | "…'s phone: the screen is dark." | `offline` |

A new phone is `on`. Switched `on` from `off`, its subscribers are told once; from `silent`, once if
anything changed meanwhile. Switching to `silent` or `off` pushes nothing, but for an alarm missed
while `off` (§2.4).

**New** is a message, an edit, a deletion, a chat renamed, this phone put into a chat or out of it:
done by others, never by the phone itself. Until something is written in a chat, being put into it
or its new name is no news; `glance` shows it.

Presence is set at `PUT`, at `power`, at `DELETE` (`offline`), and every 60 seconds while not `off`.
A homeserver that refuses it costs a line in the log, never an error.

### 2.2 Tools

Errors are tool errors whose text begins with a code: `bad_argument`, `not_found`, `forbidden`,
`off`, `limit` (§2.4), `network` (the homeserver failed or did not answer; its errcode follows).
What the homeserver forbids or does not find is `forbidden` or `not_found`.

A **chat** is named by its room id (`!…`), by the other side's user id (`@…`, a DM), or by its name
on the screen: a group's, or the other side's of a DM; case does not matter, and two of one name are
refused with their ids. A **message** is named by its id, from `read` or `glance`.

| Tool | Arguments | Answer | |
|---|---|---|---|
| `glance` | | §2.3 | every chat and alarm; reads nothing |
| `read` | `chat` | `chat, name, kind, with?, members[{id, name}], messages[]` | the last 20, oldest first, as in §2.3. The chat is read from then on, for its people too (`m.fully_read`, `m.read`) |
| `send` | `to, text` | `chat, message` | `to` is a chat, or a user id: a DM is opened by the first message. The chat is read up to it |
| `create_group` | `name, members[]` | `chat, name, members[]` | at least one member besides this phone, by user id or by the name of a DM it has. Phones are in it at once, others are invited. The maker is its admin |
| `edit` | `message, text` | `chat, message` | only the phone's own messages |
| `delete` | `message` | `chat, message, deleted` | for everyone: its own, or any where its power level allows |
| `leave` | `chat` | `chat, name` | gone from this phone; the others keep it |
| `delete_group` | `chat` | `chat, name` | only a group, only by its admin (power level 100, or its creator in room version 12): the room and its history are removed from the server |
| `set_alarm` | `time, text, every_day?` | `time, every_day, text, at, timezone` | §2.4 |
| `drop_alarm` | `time` | the same, of the one dropped | it will not ring |
| `power` | `mode`: `on`, `off`, `silent` | `power, was` | answers in every mode |

An invite to a phone is accepted as it comes, also when it is `off` or not on the host.

A group deleted by `delete_group` is news to the other phones of this host that were in it. Deleted
by another host or through the admin API, it is gone from the screen at the next look, and nothing
may be pushed.

### 2.3 The screen

**`screen://`**, `text/plain`, is the news: the chat that changed last, alone, with its last 5
messages both ways, read or not. Shown together are chats that changed within 2 seconds of each
other, and all that changed while the phone was `silent` or `off`. It stays so until the next
change. With no news known (the host just started, or the phone lit with nothing new) it is the
chats with something unread, or "Nothing new.". A chat that is gone is said to be.

```
Bob's phone.

Carol — 1 unread
  Carol: he is singing again
  Bob: I hear him
  Carol: so do I (edited)
```

**`glance`** is everything, in the same words and structured:

| | Fields |
|---|---|
| the screen | `phone, power, unread, chats[], alarms[], text`; `text` is the words |
| a chat | `chat, name, kind` (`dm` or `group`)`, with?, unread, messages[]` |
| a message | `id, from, from_id, text, at, edited?, deleted?, mine?, unread?` |
| an alarm | `time, every_day, text, at` |

Chats with something unread come first, then the newest. Such a chat shows its unread messages, the
last 5; any other its last message. Unread is what came from others after the read marker and after
the phone's own last message; a deleted one still counts.

Only the last 50 events of a chat are looked at, edits among them: unread is counted in those.

What the phone sent is signed with the phone's name, never "You", and marked `mine`: a phone changes
hands, and who wrote it its holder's memory knows. An edited message shows its newest text and
"(edited)", a deleted one "(deleted)".

### 2.4 Alarms

An alarm is a time and a few words, 200 characters at most. At the time `screen://` shows them and
its subscribers are told, once.

- **When.** `HH:MM` of a 24-hour clock, the next time it comes, today or tomorrow: once, or with
  `every_day` every day. `at` is the moment, and the answer's words say the day.
- **Whose clock.** The phone's `timezone` (§4), else `PHONE_TIMEZONE`, else UTC. Whoever puts the
  phone gives it the zone its holder reads the time by. With another zone an alarm of every day
  keeps its hour, one for once its moment.
- **The ring** is the news, alone: the day and time, the words, and the alarms still set. A chat
  that changed within 2 seconds of it is shown under it; on a `silent` phone nothing held back is.
- **`silent`** rings. **`off`** does not.
- **Missed.** With the phone `off`, off the host, or nobody subscribed to its screen, an alarm waits
  and is told when that ends: as "Missed alarm" when over a minute late, several days of one as one.
  A client gone without closing its session still counts as somebody, and what rings then is not told again.
- **How many.** 10 on a phone, with no two rings, the last one rung included, closer than
  `PHONE_ALARM_GAP`. Otherwise `limit: …`, saying what is in the way.
- **Kept** in the account's data, `units.phone.alarms`. When the homeserver does not take one, it is
  not set and the answer is the error.

```
Bob's phone.

Alarm, Wednesday 30 December, 08:40 (set on this phone, not a message)
  leave for work

Alarms still set:
  Thursday 31 December, 07:00, every day: get up
```

## 3. The network

Any homeserver with these three APIs will do; tuwunel v2.1.0 is the one it is shown with.

| API | Used for |
|---|---|
| client-server | everything a phone does, with the `as_token` and `?user_id=` |
| appservice | the homeserver pushes to `PUT /_matrix/app/v1/transactions/{txnId}` on the host's port, with the `hs_token` |
| Synapse's admin | `DELETE /_synapse/admin/v2/rooms/{roomId}`, for `delete_group` |

To set up on the homeserver:

- the host's registration: the namespace `@phone_.*:<server>`, exclusive; `url`, the host; the two
  tokens; `sender_localpart`, the same as `PHONE_AS_SENDER`;
- that sender as a server admin, for `delete_group`;
- on tuwunel, if wanted, `bundle_edits = true` in `[global.rooms.relations]`: edits then come with
  their messages. Without it the host folds in those it finds in the last 50 events.

## 4. The host's API

| Call | Answer |
|---|---|
| `PUT /phones/{id}` `{"name", "timezone"}` | `201` made, its account too if it had none; `200` changed, its power as it was. What is left out goes to its default: `name` the id, `timezone` the host's. `id` is 2–32 of `a-z0-9_-`, a letter first; `timezone` an IANA name |
| `GET /phones/{id}`, `GET /phones` | the phone, as `PUT` answers it, or a list: `id, name, user_id, power, mcp, timezone, alarms, counts`. `counts.pushed`: notifications; `counts.held`: changes while `silent` or `off` |
| `DELETE /phones/{id}` | `204`: off the host; the account, its chats and alarms stay |
| `GET /health` | `ok` |

Errors are `{"error": "<code>: …"}`: `400` `bad_argument`, `404` `not_found`, no such phone, at its
`/mcp` too; `502`, the homeserver failed at a `PUT`.

| Variable | Meaning | Default |
|---|---|---|
| `MATRIX_HOMESERVER_URL` | its client-server API | required |
| `MATRIX_SERVER_NAME` | its `server_name`, after the `:` of a user id | required |
| `PHONE_AS_TOKEN`, `PHONE_HS_TOKEN` | the registration's two tokens | required |
| `PHONE_AS_SENDER` | its `sender_localpart` | `phonehost` |
| `PHONE_TIMEZONE` | the clock of a phone PUT without one | UTC |
| `PHONE_ALARM_GAP` | the least time between two rings of a phone, `1m` or more | `5m` |
| `PORT` | all of the above | `8080` |
