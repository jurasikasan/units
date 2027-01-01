# seat — contract

The policy seat: a person, or Claude, answers what a model would have answered, behind the same
door a model stands behind. They get exactly what the model would get. The caller does not know who
sits there, and the seat knows nothing of its callers: any caller of an OpenAI chat door will do.

```
caller (a brain) ──POST /v1/chat/completions {model: "<seat>"}──▶ turn, held
                                                                   │
        a page: GET /seats/<seat>/events (SSE) ◀───────────────────┤
                POST /seats/<seat>/turns/<id>/answer ─────────────▶│ the first answer
        Claude: await_turn(seat) ◀─────────────────────────────────┤
                answer(seat, turn_id, …) ─────────────────────────▶│
caller ◀── chat.completion: content, at most one tool call ────────┘
```

A brain sits somebody there by its policy, `{"model_url": "http://seat:8080/v1", "model": "alice",
"images": true, "seat": true, "timeout": "10m"}`. `images` has to be said: the seat answers no `/model/info` for
the brain to ask (brain CONTRACT §2.3).

## 1. Turns

A **turn** is one request to the door, unchanged while it is held. It ends once, in one way:

| End | When | The caller gets |
|---|---|---|
| `answered` | the first answer came; a second is refused | `200`, the answer |
| `replaced` | a later request of the same standing turn came (§1.1) | `409` |
| `withdrawn` | the caller's connection ended | — |
| `expired` | `SEAT_HOLD` passed | `504` |

An answer accepted reaches the caller, unless the caller itself has gone.

A seat is the request's `model`: lower-case letters, digits, `_`, `-`, at most 63, a letter or a
digit first. It needs no making. Nothing is kept: after a restart there is no turn.

```json
{"id": "turn-7f1c…", "seat": "alice", "at": "2026-11-28T10:15:02.310Z", "replaces": "turn-03aa…",
 "request": {…as sent…}}
```

`replaces` is there only on a turn that took another's place.

**A seat is a slow model**, unless its caller says otherwise (§1.1): what happens while a turn is
held is the caller's next request, and the seat does not show it. So its caller gives it a long
timeout, as long as `SEAT_HOLD`, and does not withdraw a turn to ask anew: the person would lose what
they typed. A brain withdraws none when its policy says `seat: true` (brain CONTRACT §2.7).

### 1.1 A standing turn

For a person who lives at the seat in real time (a brain's `realtime: true`, brain CONTRACT §2.9).
A turn is always held, and holds what there is **now**: the caller asks again, with the whole of
it, whenever something is new, and each request says whose it is:

```json
{"model": "alice", "messages": […], "tools": […],
 "realtime": {"id": "5a0e…", "n": 7, "ids": ["", "9c1f…", "77b0…", "77b0…"]}}
```

- `id` names the standing turn, and `n`, from 1, grows with each request. Of the requests with one
  `id` in one seat **the one with the highest `n` is held**. The one before it ends `replaced`; a
  request that comes after a later one is told the same at once. Neither is a failure.
- `ids` names each message, in order, for whoever keeps a feed (§2.5); `""` is a message not of the
  feed, the system prompt. The seat does not read it.

A caller that wants a turn anew sends the next request and withdraws nothing: then an answer either
reaches it or is refused with nothing done. Withdrawn, a turn may cross with an answer just taken,
whose words are lost.

## 2. Walls

The seat asks nobody who they are: whoever reaches its address may answer. A gate in front decides.

### 2.1 The door: `POST /v1/chat/completions`

OpenAI's request, at most 32 MiB. The seat reads of it:

| Field | Read as |
|---|---|
| `model` | the seat |
| `realtime` | §1.1; absent: the turn stands alone |
| `tools` | the names an answer may call |
| `tool_choice` | `"required"`: an answer must call one. Any other value binds nothing |
| `stream` | `true` is refused: a seat answers whole |

Answered: `200`.

```json
{"id": "turn-7f1c…", "object": "chat.completion", "created": 1764324902, "model": "alice",
 "choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant",
   "content": "Someone greets me.",
   "tool_calls": [{"id": "call_…", "type": "function",
     "function": {"name": "speak_aloud", "arguments": "{\"text\":\"hello\"}"}}]}}]}
```

`finish_reason` is `stop` when no tool is called. Otherwise OpenAI's error,
`{"error": {"message", "type"}}`:

| Status | `type` | When |
|---|---|---|
| `400` | `invalid_request_error` | not JSON, empty or too big; `model` is no seat's name; `stream: true`; `realtime` with no `id` or an `n` under 1. Nothing was held |
| `409` | `replaced` | a later request took its place |
| `504` | `timeout` | held for `SEAT_HOLD` with no answer |

### 2.2 A page: `/seats/{seat}`

- **`GET /seats/{seat}/turns`** — the turns held now, oldest first.
- **`GET /seats/{seat}/events`** — server-sent events; `400` when `{seat}` is no seat's name.
  - `turn`, a turn (§1): every one held when the watcher came, the oldest 64 at most, then each that
    comes.
  - `gone`, `{"id", "reason"}`, the reason an end of §1. A turn that replaces another comes before
    the other's `gone`, so a watcher is never without one in between.
  - A comment line every 15 s. A watcher 64 events behind is let go: the stream ends, and the one who
    comes again is told what is held.
- **`POST /seats/{seat}/turns/{id}/answer`** — `{"text": "…", "tool_call": {"name": "…",
  "arguments": {…}}}` (§2.4), at most 1 MiB, unknown fields refused.

| Status | Body | When |
|---|---|---|
| `200` | `{"answered": true}` | taken |
| `400` | `bad_answer: …` | not an answer, or not one the turn allows (§2.4). The turn is still held |
| `404` | `unknown_turn: …` | not held in that seat: withdrawn, expired, never was |
| `409` | `answered: …` | it has its answer |
| `410` | `{"error": "replaced: …", "turn": "<id>"}` | replaced, nothing done. `turn` is the one held in its place, `""` when none is at this moment |

Bodies but those of `200` and `410` are plain text. The last 1024 turns answered, the last 1024
replaced and the last 1024 standing turns are remembered, until a restart; an older one is `404`.

### 2.3 Claude: MCP

Streamable HTTP, stateless, JSON responses, on `/mcp`; mcp-hub's name for it is `seat`.

- **`await_turn(seat, wait_seconds?)`** — the oldest turn held, waited for up to `wait_seconds`:
  60 when absent, 600 at most. No turn in that time: `turn_id` is empty, not an error, call again. A
  name that is no seat's is `bad_argument`.
  - Structured: `{turn_id, seat, tools, tool_choice, images}`: the tools' names, how many pictures.
  - Content: the turn in words. Every message in order under its role (`--- user ---`,
    `--- tool (call_1) ---`), a call as `(called speak_aloud {…}, id call_1)`, a picture as
    `(picture n)` with the picture itself beside as image content, or as `(picture at <url>)` when it
    was not sent as `data:`. Then the tools, each with its description and parameters.
- **`answer(seat, turn_id, text?, tool?, arguments?)`** → `{"answered": true}`. A refusal is a tool
  error whose text begins with `unknown_turn`, `answered`, `bad_answer` or `replaced` (it names the
  turn to answer, when there is one), as in §2.2.

### 2.4 What an answer may be

What a model's turn is: text, and at most one tool call. The call names a tool the request offers;
its arguments are a JSON object, `{}` when absent. A request with `tool_choice: "required"` has to
get a call. An answer with neither text nor a call is refused: a turn is let pass by a tool for it,
where one is offered (a body's `skip_turn`).

### 2.5 A page in real time

What a page does when `request.realtime` is there:

| Event | The page |
|---|---|
| `turn` | makes it the turn to answer, and takes the tools from it. A message whose id it does not have goes to the end of the feed; one it has stays as it is. A call and its answer (`role: "tool"`) share an id: an answer that came is put to its call. **The draft is not touched** |
| `gone`, `replaced` | nothing: the turn in its place has come already |
| `gone`, `answered` or `expired` | has no turn to answer for a moment; the next comes at once |
| `gone`, `withdrawn` | nobody asks any more, until a `turn` comes. The feed stays |
| the stream opened anew | gets the turn held first; its ids say what the feed lacks |

The ids are the brain's (brain CONTRACT §2.9), and two things of them matter here:

- **A message keeps its id** in every turn, of a brain restarted too. Keep the first sight of a
  percept: its picture is sent while it is new, and only its words after. What is no longer in a turn
  has not been taken back: a turn holds the last of the feed, not all of it.
- **An id that begins `now-` is of a state**, what is so now, and not of something that happened:
  `now-<channel>-…`, one to a sense, last in the turn, another id at each change. Show those of the
  turn held, in place of the ones before.

**An answer goes to the turn the page holds**, one to a turn; the next words wait for the next `turn`:

| Answered | What happened | The page |
|---|---|---|
| `200` | taken: it will be done, after the act being done | clears the draft |
| `410` | replaced, nothing done | sends the same to `turn`; `turn` empty: to the next that comes |
| `404` | not held, nothing done | sends the same to the next turn that comes |
| `409` | that turn has its answer: this page's, sent twice, or another's | does not send again |
| no reply | not known | sends the same to **the same** turn, and goes by what that says |

So nothing is done twice and nothing is lost, with two exceptions: a seat restarted between an answer
and its reply, whose `404` does not say that nothing was done, and an answer taken in the very moment
the brain's policy changes.

## 3. Health

`GET /health`: `{"status": "ok", "version", "counts"}`. The counts are since the start: turns
`held`, `replaced`, `withdrawn`, `expired`, and answers `answered` and `refused`. The log on stdout,
JSON lines, has the words of every answer.

## 4. Config

| Variable | Meaning | Default |
|---|---|---|
| `SEAT_HOLD` | the longest a turn is held, its caller waiting or not | `10m` |
| `PORT` | everything | `8080` |
