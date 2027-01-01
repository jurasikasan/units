# seat — contract

Revision 3 (UNIT-165): **standing turns**, for a person who lives at the seat as it goes: a
request may say it is one of a standing turn's (`realtime`), and takes the place of the one
held before it, at once (§1.1); an answer to a turn replaced is refused with `410` and where to
send it (§2.2); what a page does on each event (§2.5). A request that says nothing of it is
held as before. An answer taken as its turn's time ran out is no longer lost, and a watcher
that does not keep up is let go rather than left with a gap.
Revision 2 (UNIT-163): a seat is a slow model, for now: what arrives while a person holds
a turn waits for the next turn, as it would for a model; a policy at a seat takes no
`reframe` and a long timeout (§1).
Revision 1 (UNIT-132): the policy seat. A person, or Claude, answers what a model would
have answered, behind the same door a model stands behind.

```
caller (a brain) ──POST /v1/chat/completions {model: "<seat>"}──▶ turn, held
                                                                   │
        a page: GET /seats/<seat>/events (SSE) ◀───────────────────┤
                POST /seats/<seat>/turns/<id>/answer ─────────────▶│ the first answer
        Claude: await_turn(seat) ◀─────────────────────────────────┤
                answer(seat, turn_id, …) ─────────────────────────▶│
caller ◀── chat.completion: content, at most one tool call ────────┘
```

A brain's **policy** is who answers its thoughts (brain CONTRACT §2.3). The seat is a
policy that is not a model: the brain's policy `{model_url: http://seat:8080/v1, model:
"alice", images: true}` is "whoever sits in alice's seat answers" — `images: true` because a
person sees pictures, and the seat answers no `/model/info` for the brain to ask (brain
CONTRACT §2.3). The caller does not know who sits
there, and the seat knows nothing of brains: any caller of an OpenAI chat door may be
answered by a person. What the person sees is exactly what a model would get — the honest
"if I were the model" (UNIT-95's brain's seat).

## 1. Turns

A **turn** is one request to the door, held until

- it is **answered** — the first answer wins, a second is refused (`409`);
- its caller gives up (the connection ends, e.g. the brain's policy timeout) — **withdrawn**;
- `SEAT_HOLD` passes — **expired**: the caller gets `504`;
- a later request of the same standing turn comes — **replaced** (§1.1): the caller gets `409`.

How a turn ended is decided once: an answer accepted (`200`) goes to the caller, whatever
came at the same moment, unless the caller itself has gone.

A seat is named by the request's `model`: lower-case letters, digits, `_`, `-`. It needs
no making: a turn names it, and whoever watches it sits in it. Nothing is kept: a turn
lives as long as its caller waits; after a restart there is none.

A turn is a snapshot: what the caller sent, unchanged while it is held. What happens
meanwhile is the caller's next request.

**A seat is a slow model**, unless its caller says otherwise (§1.1). So it is a debug mode, as close as it can be to
what a model gets: the person is worked with as a model is, only slower. So what arrives
while a turn is held under a person's fingers waits for the next turn — as it would for a
model thinking — and the seat neither adds it to the turn nor shows it beside it. A
brain's policy at a seat therefore:

- takes **no `reframe`** (brain CONTRACT §2.7): a reframe withdraws the turn the person is
  reading or typing in and opens another, losing what they typed; a model loses nothing
  by it, a person does;
- takes a **long `timeout`**, `10m` (`SEAT_HOLD`'s default): a person reads and types for
  minutes. A turn left open past it is withdrawn by its caller, and the brain remembers
  its percepts with no answer.

`skip_turn` (a body's) is how a person lets a stale turn go.

```json
{"id": "turn-7f1c…", "seat": "alice", "at": "2026-11-28T10:15:02.310Z", "replaces": "turn-03aa…", "request": {…the request as sent…}}
```

`replaces` is there only on a turn that took another's place.

### 1.1 A standing turn

For a person who lives at the seat in real time (a brain's policy `realtime: true`, brain
CONTRACT §2.9) a turn is always held, and holds what there is **now**. Its caller asks again
whenever something is new, with the whole of it, and each request says whose it is:

```json
{"model": "alice", "messages": […], "tools": […],
 "realtime": {"id": "5a0e…", "n": 7, "ids": ["", "9c1f…", "77b0…", "77b0…"]}}
```

- `id` names the standing turn, `n` grows by each request. Of the requests with one `id` in one
  seat **the one with the highest `n` is held**: it takes the place of the one before it under
  one lock. The one before ends `replaced`, its caller told `409`, `type: "replaced"`; so is a
  request that comes after a later one. Neither is a failure.
- `ids` names each message, in order, for whoever keeps a feed (§2.5). The seat does not read
  it. `""` is a message that is not of the feed: the system prompt.

*Why framed anew and not added to the turn that is held.* A request once sent cannot be added
to: it would take a second door between caller and seat, a turn would no longer be what its
caller sent, and a page that came late, or Claude over MCP, would have to be told its history.
Framed anew, every turn is whole, and one who has just come needs only the last.

*Why the seat replaces and the caller does not withdraw.* A request withdrawn by its caller can
cross with an answer the seat has just taken, and the words are lost with nobody told. Here a
turn is answered or replaced, never both: an answer either reaches the caller or is refused
with nothing done.

## 2. Walls

### 2.1 The door: `POST /v1/chat/completions`

OpenAI's chat completions request, read only for `model` (the seat), `realtime` (§1.1; without
an `id` or an `n` from 1, refused), `stream` (refused: a seat answers whole), `tools` (the names an answer may call) and `tool_choice` (`required`:
an answer must call one). The rest is held as it came. Refused before it is held, in
OpenAI's error shape `{"error": {"message", "type"}}`, `400`: not JSON, a model that is no
seat's name, `stream: true`.

Answered: `200`, OpenAI's `chat.completion`:

```json
{"id": "turn-7f1c…", "object": "chat.completion", "created": 1764324902, "model": "alice",
 "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant",
   "content": "Someone greets me.",
   "tool_calls": [{"id": "call_…", "type": "function", "function": {"name": "speak_aloud", "arguments": "{\"text\":\"hello\"}"}}]}}]}
```

`finish_reason` is `stop` when the answer calls no tool. Expired: `504`, `type: timeout`. Replaced: `409`, `type: replaced`.

### 2.2 A page: `/seats/{seat}`

- **`GET /seats/{seat}/turns`** — the turns held now, oldest first.
- **`GET /seats/{seat}/events`** — server-sent events: `event: turn` with the turn (§1) for
  every turn held when the watcher came and every one that comes; `event: gone` with
  `{"id", "reason"}`, `reason` one of `answered`, `replaced`, `withdrawn`, `expired`. A turn that
  replaces another comes before the other's `gone`, so there is never none in between. A
  comment line when nothing happened for 15 s. A watcher 64 events behind is let go: the stream
  ends, an `EventSource` comes again by itself, and is told what is held.
- **`POST /seats/{seat}/turns/{id}/answer`** — `{"text": "…", "tool_call": {"name": "…",
  "arguments": {…}}}`, unknown fields refused. `200 {"answered": true}`; `404` no such turn
  held in that seat (withdrawn, expired, never); `409` answered already; `400` an answer
  the turn does not allow (§2.4); `410 {"error", "turn"}` replaced (§1.1), nothing done with
  the answer: `turn` is the one held in its place, `""` when none is at this moment. The last
  1024 turns answered and replaced are remembered; a seat restarted knows none (`404`).

### 2.3 Claude: MCP

Streamable HTTP, stateless, JSON responses, on `/mcp` (the official Go SDK).

- **`await_turn(seat, wait_seconds?)`** — waits up to `wait_seconds` (1–600, default 60)
  for the oldest turn held in the seat. Content: the turn in words — every message in
  order under its role (`--- system ---`, `--- user ---`, `--- assistant ---`, `--- tool
  (call_1) ---`), a call recalled as `(called speak_aloud {…}, id call_1)`, each picture
  as `(picture n)` with the picture itself as an image content beside, then the tools with
  their descriptions and parameter schemas and the `tool_choice`. Structured: `{turn_id,
  seat, tools, tool_choice, images}`. No turn in the wait: `turn_id` empty, not an error.
- **`answer(seat, turn_id, text?, tool?, arguments?)`** — the answer of §2.2; a refusal is
  a tool error whose text starts with its code: `unknown_turn`, `answered`, `bad_answer`,
  `replaced` (with the turn to answer).

### 2.4 What an answer may be

Text, and at most one tool call — what a model's turn is (brain CONTRACT §2.5). A tool call
names a tool the request offers, its arguments a JSON object (absent: `{}`). A request
whose `tool_choice` is `required` gets a tool call. An answer with neither text nor a call
says nothing: refused.

### 2.5 A page in real time

What a page does whose character's brain has a realtime policy (`request.realtime` is there):

| Event | The page |
|---|---|
| `turn` | makes it the turn to answer. For each message with a non-empty id in `realtime.ids`: an id it does not have is added at the end of the feed; one it has is left as it is, but for a call that has now its answer (`role: "tool"`, the id of its call): that is put to the call. Tools (exits, things held) are taken from this turn. **The draft is not touched** |
| `gone`, `replaced` | nothing: the turn that replaced it has come already |
| `gone`, `answered` | no turn to answer for a moment; the next comes at once, while the act is still done |
| `gone`, `expired` | the same: the next comes at once |
| `gone`, `withdrawn` | nobody asks any more (the policy changed, the brain was let go), until a `turn` comes. The feed stays |
| the stream opened anew | the turn held comes first; its ids say what the feed lacks |

**A message has one id**, the same in every turn it is in: a percept's, a thought's, an act's
(its call and its answer share one). A brain made anew or restarted names them the same. The
first sight of a percept is the one to keep: its picture is sent while it is new, and only its
words after. **Ids that begin `now-` are of a state, not of something that happened**:
`now-<channel>-…` is what one of the character's senses says is so now (what its hands hold),
one message to a sense, always the last of the turn (brain CONTRACT §2.9). It has another id each
time it changes: a page shows those in the turn it holds, in the place of the ones before; one that
does not know them keeps a line in the feed for each change, true when it was put there. A turn holds the last of the feed, not all of it (brain CONTRACT §2.9): what is
not in a turn has not been taken back.

**An answer goes to the turn the page holds**, one answer to a turn, and the next words wait
for the next `turn`:

| Answered | What happened | The page |
|---|---|---|
| `200` | taken: it will be done, after the act that is being done | clears the draft |
| `410` | replaced, nothing done | sends the same to `turn`; `turn` empty: to the next one that comes |
| `404` | not held (expired, withdrawn, a seat restarted), nothing done | sends the same to the next turn that comes |
| `409` | that turn has its answer | does not send again: it was this page's own, sent twice, or another's |
| no reply | not known | sends the same to **the same** turn: `200` or `409` is taken, `410` or `404` is not |

So nothing is done twice and nothing is lost, but for a seat restarted between an answer and
its reply (`404` then does not say it was not done), and for an answer taken in the very moment
the brain's policy is changed.

## 3. The log

JSON lines on stdout: `turn: held` (seat, turn), `turn: answered` (text, tool_call), `turn: replaced`,
`turn: withdrawn by its caller`, `turn: held too long, let go`.

`GET /health`: `{"status": "ok", "version", "counts"}` — `held`, `answered`, `replaced`, `withdrawn`,
`expired`, `refused`.

## 4. Config

| Variable | Meaning | Default |
|---|---|---|
| `SEAT_HOLD` | the longest a turn is held, its caller waiting or not | `10m` |
| `PORT` | everything | `8080` |

## 5. Open

- **Live news beside the snapshot** — a page can show the body's stream
  (`/bodies/{name}/events`) and `skip_turn` to wait for a fresher turn; the seat itself
  shows only what its caller sent.
- **Streaming** answers (`stream: true`), a person's text appearing as typed.
- **Who may sit** — anyone who reaches the seat's address may answer; the gate in front
  decides.
