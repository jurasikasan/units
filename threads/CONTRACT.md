# threads — contract

Status: v0.6.0 — a thread carries `last_at`, when it was last written to;
`GET /threads?idle_before=` lists the threads idle since a time, and the
listing comes in pages (`limit`, `after`, a `Link` header to the next); a
caller that passes none of them gets what it got before, up to 1000 threads.
v0.5.0 added `GET /threads?name=`, threads found by their current name.
v0.4.0 added a `data` block, a JSON
object for machines beside the words for people, under a schema its writer
names. v0.3.0 added an entry's optional
`occurred`, when what it tells of happened (perception time beside `at`'s
transport time). v0.2.0 added a `file` block, and a `tool_result` that
carries what the tool returned beside its words (`media`).

The traces subjects leave in the world: a thread is a journal of what happened
in one place — what was said, who came and went. Shared by whoever takes part,
re-readable, never rewritten. Not a subject's situation: that is the subject's
own projection, built elsewhere from threads and other inputs. threads knows no
roles (user, assistant, system, tool); whoever builds a prompt computes them.

## 1. What it keeps

### thread

| Field | Meaning |
|---|---|
| `id` | uuid, minted on create |
| `parent` | optional: the thread this one belongs to (a subject's own work under the conversation it serves) |
| `opened_by` | optional: the subject that opened it |
| `created_at` | RFC 3339, UTC |
| `last_at` | RFC 3339, UTC: when it was last written to — its last entry's `at`, `created_at` while it has none |

Name and members are not stored on the thread; they are read off its entries
(section 2).

### entry

| Field | Meaning |
|---|---|
| `id` | uuid, minted on append |
| `thread` | the thread's id |
| `seq` | position in the thread: 1, 2, 3…, assigned on append, no gaps, the only order |
| `sender` | a subject id, not checked here |
| `kind` | what happened, below |
| `at` | when threads accepted it, RFC 3339, UTC |
| `content` | a list of blocks, below; empty for kinds that carry none |
| `name` | `update` only: the thread's new name |
| `occurred` | optional, any kind: when what the entry tells of happened, below |

An entry is never changed or deleted on its own. A correction is a new entry.

### occurred

Two times, kept apart as the senses keep them (envelope vs data): `at` is
when threads accepted the entry, transport time; `occurred` is when what it
tells of happened in the world, as its writer knows it — a sense's
`started_at` / `ended_at`, the span a thought is about.

| Field | Meaning |
|---|---|
| `start` | RFC 3339; required when `occurred` is given |
| `end` | RFC 3339, optional (a moment, or a span still open); never before `start` |

threads stores it and returns it in UTC (an offset written is converted, the
instant kept), never fills it in, and never orders by it: `seq` stays the
only order, so an entry about an earlier moment appended later reads later.

### kind

Activity types of ActivityStreams 2.0, in lower case — only the ones something
uses today. A new kind is added when a writer needs it.

| kind | Means | Carries |
|---|---|---|
| `create` | the sender said or did something in the thread | `content`, at least one block |
| `join` | the sender is a member from now on | nothing |
| `leave` | the sender is not a member from now on | nothing |
| `update` | the sender renamed the thread | `name` |

### block

| type | Fields |
|---|---|
| `text` | `text` |
| `audio` | `url`, `media_type`, `sha256`, `transcript` (optional) |
| `image` | `url`, `media_type`, `sha256` |
| `file` | `url`, `media_type`, `sha256`, `name` (optional) — a document such as a PDF |
| `tool_call` | `id`, `name`, `args` (a JSON object) |
| `tool_result` | `call_id`, `text`, `is_error` (optional), `media` (optional) — a list of `image` and `audio` blocks |
| `data` | `schema` (an absolute URI), `data` (a JSON object) |

A `tool_result` is what a tool returned: its words in `text`, and in
`media` a picture or a sound it made, each a block of its own type with
that type's fields. What a tool returns is the tool's: whoever made the
call wrote it into the journal, but a picture in `media` is not the
caller's own words or picture. A media block has no `media` of its own.

A `data` block is what an entry says for machines: a JSON object in
`data`, beside the `text` blocks that say it for people. Its writer names
in `schema` the schema `data` follows — a URI, a URL or a URN, versioned
as the writer sees fit. threads never fetches the schema nor checks `data`
against it: it holds that `data` is an object and `schema` an absolute URI,
and returns both as written. Whether `data` keeps its schema is between its
writer and its readers.

`url` is opaque here: threads never fetches it. `sha256` is the bytes'
digest, so a reader can tell when what the url serves is no longer what was
referenced; keeping those bytes is the writer's business.

`tool_call`, `tool_result` and `data` are not ActivityStreams; `audio`, `image` and
`file` follow its `Audio` / `Image` / `Document` objects (`url`, `mediaType`,
`name`).

## 2. Routes

- `POST /threads` — `{parent?, opened_by?}`; 201 with the thread; 404 when
  the parent does not exist.
- `GET /threads` — newest first, each with its `name` and `last_at`.
  `?member={subject}`: threads where the subject's last `join`/`leave` is a
  `join`; `?parent={id}`: a thread's children; `?name={name}`: threads whose
  current name (from their last `update`) is exactly it — a rename moves a
  thread to its new name, and every match comes back, since whether a name is
  unique is its writer's business; `?idle_before={RFC 3339}`: threads whose
  `last_at` is before it, children and top-level alike (a parent's
  `last_at` is its own entries', not its children's). All narrow together.
  Paged: `limit` 1…1000 (1000 by default) threads a page; when more follow,
  the response has a `Link` header (RFC 8288) with `rel="next"` naming the
  next page — the same query with `after={cursor}`. The cursor is opaque, a
  thread's place in the listing rather than the thread itself, so deleting
  threads already read (a retention sweep) does not break the walk; a cursor
  threads did not hand out is 400. No `Link`: this page is the last.
- `GET /threads/{id}` — the thread with `name` (from its last `update`, empty
  if none) and `members` (subjects whose last `join`/`leave` is a `join`, in
  the order they joined).
- `DELETE /threads/{id}` — the thread, its entries and its children's, for
  good. The one way anything leaves the journal.
- `POST /threads/{id}/entries` — `{sender, kind, content?, name?, occurred?}`;
  201 with the entry, `id`, `seq` and `at` filled in. 400 on an unknown kind
  or block type, a field the entry or its block type does not have, content
  that does not fit the kind, or an `occurred` without `start` or ending
  before it starts; 404 when the thread does not exist.
- `GET /threads/{id}/entries` — always oldest first, `limit` 1…1000 (100 by
  default), and at most one of: `after={seq}` (the entries after it, 0 by
  default), `before={seq}` (the `limit` entries before it), `tail=true` (the
  last `limit` entries — what a prompt is built from).

The full shapes are the swagger spec in `docs/`.

A `traceparent` header on an append is carried on to its event.

## 3. Events

Each append is announced by one event on the Redis stream `threads_events`, in
the envelope of [`contracts/events.md`](../contracts/events.md), source
`/threads`.

| `type` | `subject` | `data` |
|---|---|---|
| `threads.entry.appended` | the thread id | `thread`, `seq`, `sender`, `kind` |

An event only wakes a reader; it never carries the content. The reader reads
the truth back with `GET /threads/{id}/entries?after={seq}` from the last seq
it has seen, so a missed or duplicated event costs nothing.

- The event follows the append, never precedes it: it names an entry already
  stored.
- A publish that fails does not fail the append: the journal is the truth. The
  failure is logged, and the next event (or a reader's own catch-up by seq)
  covers the gap.
- Redis is optional: `REDIS_ADDR` names it, and threads never waits for it.
  Without `REDIS_ADDR` threads works the same and publishes nothing.

## 4. Boundaries

- Its database is its own, on a network only it joins; nobody else opens a
  socket to it. The schema is migrated on boot.
- It holds no rows of its own making; each compose that needs threads runs its
  own instance.
- No authorisation: whoever reaches it may write as any sender. The door in
  front of it decides who reaches it.
- It does not check that a sender is a member, or that a `tool_result` answers
  a `tool_call`; both are the writer's.
- It has no MCP. It consumes no events; what it publishes is section 3.
- It keeps every thread until someone deletes it. Retention is the
  consumer's: `GET /threads?idle_before=` finds what has gone quiet, and
  `DELETE /threads/{id}` removes it.
