# brain — contract

Revision 31 (UNIT-274): a mind is told what its body's hands hold now, each thing by the id the
body's acts take, in the last message of every request (§2.3); a realtime turn is asked for anew
when that changes (§2.9). It is read of the body (its revision 26) before each thought and never
remembered. A body that does not tell it — an earlier one, or one no space tells — leaves requests
as they were.
Revision 30 (UNIT-165): a policy may be a **realtime seat** (`realtime: true`,
`BRAIN_REALTIME`; default: no): a person there lives as it goes. A turn is always held for
them, with what there is now; what is perceived is told within a moment and remembered as it
comes, answered or not; they act whenever they like (§2.9). A call is recalled with its answer
though something perceived stands between them (§2.3). The slow seat is as it was.
Revision 29 (UNIT-282): a state told again unchanged is a repeat only while the mind still has
the telling before it: in the recall of its next request, or waiting for it. Out of it, the
same state is told again (§3; count `told_again`). Before, "however long ago" hid from a
character the room it sat in, once the room was out of its recall.
Revision 28 (UNIT-283): a recall that stands still between cuts (`recall_low`,
`BRAIN_RECALL_LOW`; default: none, the window slides as before), so that a request begins as
the last one did and a provider's or an engine's prefix cache holds (§2.3). A thought's log
line gains `recalled`, `prompt_tokens` and `cached_tokens`, its passport's `usage`
`cached_tokens`, when the provider tells them (§2.6, §2.8).
Revision 27 (UNIT-278): acts in a row end where they should (§2.5). What a percept is and who
tells it, not its time alone, says whether an act brought it about: a message on a held phone
just after an act is news. The same act answered the same, nothing perceived between, ends
the row (`rows_repeated`). A policy may carry `acts_in_row`, over the spec's, changed alive as
the policy is (§2.7). At `1`, the default, nothing changes.
Revision 26 (UNIT-273): a brain may do several acts in a row (`acts_in_row`,
`BRAIN_ACTS_IN_ROW`; default `1`, as before): over 1, what an act answered starts the next
thought with nothing perceived, until `skip_turn`, no act, or that many acts with nothing new
perceived in between; one that has spoken acts on without its mouth until somebody is
perceived (§2.5). With it on, a thought's log line and passport carry `row` and `went_on`
(§2.6, §2.8); the counts gain `went_on` and `rows_bounded`.
Revision 25 (UNIT-262): a second sender of the same short name is that name's next, `sign 2`,
not its whole name (§2.3), and memory keeps whom a label names (`source` in the note beside
the line, §2.4), so a brain made anew calls every named sender as it did.
Revision 24 (UNIT-263): a state is a repeat only on the same visit. An event may carry its
sender's mark of the visit, `data.visit`; the same state with another mark is new: the room
one came back into, somebody who left and came back (§3). With no mark on either, as before.
It is compared, never told to the model.
Revision 23 (UNIT-260): how a percept is written to the model belongs to whoever makes the
brain: a spec's `timezone`, an IANA name, changed on a living brain as its policy is (§2.7),
and its `form`, a line's template by channel with a time format, a day possible (§2.3).
With neither, lines are as before. Memory keeps a sender's label beside the line, in a
`data` block (§2.4): **threads must be v0.4.0 or later**, an earlier one refuses the entry.
Revision 22 (UNIT-258): an event is an **occurrence** unless its sender says it tells a
**state** (`data.is_state: true`). Only a state equal to the last its source told on its
channel is a repeat, dropped; an occurrence never is, whoever sent it — a named clock may
say the same line twice. This takes the place of revision 12's "a named sender's equal
percept". **Order of release**: space, hearing, sight and body that mark states go first; a
brain of this revision with ones that do not takes an unchanged room for new at every look
around (§3).
Revision 21 (UNIT-257): an event may carry its urgency (`data.urgency`: `low`, `normal`,
`high`, `critical`), how soon it calls for a reaction as its sender claims it. `low` waits
for the next thought and starts none; `high` starts a thought and starts one in flight
over; `critical` does so without waiting for an open phrase or for settling, and cancels an
act in flight. An event that names none is as before: its channel's `tick` and `attention`
say (§3.2).
Revision 20 (UNIT-243): a policy may stream (`stream: true`; the env's brain
`BRAIN_MODEL_STREAM`). The completion is streamed, and when its first tool call is
`speak_aloud` its `text` goes to the body while the model is still writing it — a phrase
that grows, under one `_meta.phrase` id (body CONTRACT §2.3). The thought becomes an act at
its first word handed on: before it, attention holds and withdraws it as ever; after it, it
is an act in flight, cut by the body's barge-in, cancelled by an interrupt (§2.3, §3.1). A
stream that fails after words went out is not asked again. The passport gains
`first_token_ms` and `first_spoken_ms` (§2.8). A policy that does not stream, and a seat,
are as before.
Revision 19 (UNIT-229): a percept perceived while the brain's last act was in flight is told
as it reached the brain, in arrival order, with what it overlapped in words before its line:
`(while you were saying "…")`, `(while you were saying "…", cut after "…")`,
`(while you were doing <tool>)`; one that overlapped the last thought and not its act,
`(while you were deciding what to do)`. Memory keeps the line as told; `occurred` as ever
(§2.3, §2.4).
Revision 18 (UNIT-228): attention per channel and input type (`BRAIN_ATTENTION`, a spec's
`attention`: `hearing.speech:reframe, door:interrupt`; default `next`). At `reframe` an
input's onset holds the thought in flight — the model call goes on, its answer is kept and
not acted — and when the input ends a judge tells a backchannel (short, few words, every
word in the spec's `backchannel` list, no `?`: the answer is acted) from a turn (the thought
withdrawn and framed anew with their words). At `interrupt` the same for a thought, and an
act in flight is cancelled at once (MCP `notifications/cancelled`). A policy's
`reframe: true` is every channel not named at `reframe`; a policy at a seat (`seat: true`)
takes no `reframe`, and `interrupt` stops its acts only. Counted `held`, `released`,
`backchannels`, `interrupted`; a held thought's passport carries `held_ms` (§2.1, §2.5–§2.8,
§3.1, §4).
Revision 17 (UNIT-220): a brain let go through `DELETE /brains/{name}` destroys its consumer
group on each stream it read, and its own stream expires `BRAIN_STREAM_RETENTION` (default
`24h`, `0` for ever) after; made again under the name, its stream is kept again and its
group starts anew at the streams' end. The env's brain keeps both (§2.1, §2.7, §2.8, §4).
Revision 16 (UNIT-213): a brain publishes its thoughts' passports on a stream of its own,
`brain_<name>_events`: `brain.thought` per answered thought (what started it, the model,
`model_ms`, `usage`, the act's tool and traceparent, the thread entries written) and
`brain.no-thought` per thought that did not happen (`model_error`, `withdrawn`,
`reframed`); no texts (§2.8).
Revision 15 (UNIT-214): a channel may be set not to start thoughts (`BRAIN_TICK`, a spec's
`tick`: `hearing:no`): its percepts are buffered as any and go with the next thought, but
neither settle nor max wait fires for them alone, and its starts hold nothing; a cue is an
ordinary percept on a channel that starts thoughts. Default: every channel starts them (§3,
§4).
Revision 14 (UNIT-219): a recognition with no words — keys, a tone, a silence, a level, a
sound, the line's quality — is told in a line from its `input_type` and its scalar fields
(`dtmf: 1234#`, `tones: busy, 3 cycles`, `level: silence, 4.2s`), not dropped as empty;
arrays and objects never reach the model; a voice's embedding is still empty (§2.1, §2.3).
Revision 13 (UNIT-163): a policy at a seat takes no `reframe`: a seat is a slow model for
now, and what arrives while a person holds a turn waits for the next thought (§2.7).
Revision 12 (UNIT-161): a percept equal to the last one from its named source on its
channel is a repeat — not buffered, no tick, not remembered, counted (`repeats`); a
sender with no name (a live voice) never is; kept in the process only (§3).
Revision 11 (UNIT-162): a sender's label belongs to the source, not to the source on a
channel — a body heard and then seen is one label; the whole name only for a different
source whose short name is already given (§2.3).
Revision 10 (UNIT-160): a thought is remembered without the percepts' line heads a model
copies into it (`[HH:MM:SS.mmm source…]` at the start of a line), so it cannot pass for a
percept; words with no call said aloud are remembered once, as the `speak_aloud` call
with no words beside it (§2.4, §2.5).
Revision 9 (UNIT-159): frames go to the model as pictures only when it takes them — the
policy says (`images`), or the router is asked once per policy (LiteLLM's
`supports_vision`, every deployment of the group); unknown is no pictures, and the percepts
go in words (§2.3, §2.7).
Revision 8 (UNIT-136): a policy may reframe (`reframe: true`): a thought in flight is
withdrawn when new percepts are due and framed anew with the old percepts and the new
(§2.7).
Revision 7 (UNIT-142): a percept's line names its sender within the sense (`data.source`):
a named sender by its own name, a sender with no name as `voice N`, stable within the
thread (§2.3).
Revision 6 (UNIT-134): a policy change ends the thought in flight — its request withdrawn,
its percepts given back to their buffers — and the next thought goes to the new policy
(§2.7).
Revision 5 (UNIT-129): no `tool_choice` is sent; a model's words with no tool call are
its answer into its body, said aloud through `speak_aloud` and remembered as that act
(§2.5).
Revision 4 (UNIT-132): the brain knows its own acts by the traceparent it sends with
each; an act someone else did through its body is perceived on the channel `body` (§2.1).
A person or Claude answers as a policy through `seat/`, with no change here.
Revision 3 (UNIT-122): one process carries many brains, made, changed and let go through
an API (§2.7); who answers a thought is the brain's **policy**, changed on its own while
buffers and memory stay; with no policy the brain perceives and does not think (§3).
Revision 2 (UNIT-120): the brain acts through its body — one act per thought, turn by
turn, never a loop (§2.5). Revision 1 (UNIT-118): the first brain, a minimal multiplexer of
the senses; it perceives and thinks; its thoughts go to its log and to its memory.

```
sense streams → gate → per-channel buffers → tick → model (OpenAI, the body's tools)
              → thought + at most one act on the body (MCP) → log + memory (threads)
              → its passport on the brain's own stream (brain_<name>_events)
```

The point is its walls. The brain knows a sense only by its events, the model only by
OpenAI's chat completions, its memory only by threads' REST API, a frame only by
artifact_store's read by sha256, its body only by the MCP tools the body lists. §2 names
exactly what crosses each wall; nothing else does. Each wall is per brain: what the
env names below (`BRAIN_*`, `MODEL*`) is the one brain made from the env, and the spec of
§2.7 says the same for a brain made through the API. A third sense comes by config
(`BRAIN_SENSES`, or a spec's `senses`), not by code; so does a body's stream (`body_<name>_events`), whose
`/bodies/<name>/hearing` is the channel `hearing` like any other.

## 1. Two times

Every percept carries both, and they are never mixed:

- **perception time** — when it happened in the world: the event's `started_at` /
  `ended_at`, the sense's clock. Buffers age by it, moments bind by it, the model is told
  it, memory keeps it as `occurred`.
- **transport time** — when the sense published it (`ce_time`) and when the brain read it.

The log shows both, and the lag: for a percept, read − `ended_at`; for a thought, the
moment it was answered − the end of the perception span it is about.

## 2. Walls

### 2.1 In: the senses' events

Redis streams named in `BRAIN_SENSES` (a spec's `senses`, or its body's stream), read by
the brain's consumer group — `BRAIN_GROUP` for the env's brain, `brain_<name>` for one made
through the API (one consumer each). A new group starts at the stream's end: on its first start the brain perceives
from then on, not the stream's history. A restart reads first what was delivered and not
acknowledged, then resumes where the group left off. A brain let go through the API takes
its group with it (§2.7): one made again under the name starts a new group at the end. Every entry is acknowledged once
taken, an unreadable one too (counted).

The envelope is [`contracts/events.md`](../contracts/events.md). Read from it: `ce_source`,
`ce_id`, `ce_type`, `ce_time`, `ce_traceparent`, `data`. Nothing else.

- **Channel** = the last segment of `ce_source`: `/senses/sight` is `sight`, and a body's
  republished `/bodies/a/hearing` is `hearing`.
- **A body's acts** (`body.act-complete`, body CONTRACT §2.2): one whose `ce_traceparent`
  is one the brain sent with an act of its own (§2.5) is passed over and counted
  (`own_acts`) — the brain remembers its own acts itself (§2.4). Any other — another
  traceparent, or none: someone drove the body directly over its MCP — is a percept of
  the channel **`body`**, its line `did <tool> <args>` (`(failed: <error>)` after a failed
  one), its perception time the act's `started_at`–`ended_at`; gated, buffered, thought
  about and remembered like any percept, so the brain's memory says what its body did
  that it did not. `data`'s `tool`, `args`, `is_error`, `error`, `started_at`, `ended_at`
  are read; one without `tool` is malformed.
- **Duplicates** — an event seen before by `ce_source` + `ce_id` (among the last 4096) is
  dropped and counted.

Types read, by suffix, whatever the resource before it (MRCP's recognizer shape, which every
sense keeps):

| `ce_type` | Fields of `data` relied on | What it is to the brain |
|---|---|---|
| `*.start-of-input` | `request_id`, `input_type`, `urgency` | something is starting on the channel: holds the tick (§3) until a recognition with the same `request_id` comes, or `BRAIN_MAX_WAIT`; at `reframe` or `interrupt`, an onset (§3.1) |
| `*.recognition-complete` | `request_id`, `started_at` (required), `ended_at` (absent or before `started_at`: = `started_at`), `text`, `read`, `input_type`, `language`, `completion_cause`, `source`, `urgency` (§3.2), `is_state`, `visit` (§3), `frame`, `frame_error`; with no words and no frame, the scalar fields its `input_type` tells (§2.3) | a percept |

`body.hands-changed` (body CONTRACT §2.2) is no percept: it has a realtime turn asked for anew
(§2.9), and nothing in it is read. Every other type is ignored and counted. An entry without `ce_type`, `ce_source` or `ce_id`,
with `data` that is not JSON, or a recognition without `started_at`, is malformed: counted,
logged, dropped. A recognition with no `text`, no `read` and no `frame` is told by its
`input_type` and its scalar fields (§2.3, *Recognitions with no words*); one with nothing
to tell is empty: it closes its start, and is counted, not thought about.

`frame` is the reference senses/sight's CONTRACT (§3, Frames) names for every sense:
`{sha256, space, name, content_type, at}`. Only `sha256` (64 lower-case hex digits; otherwise
the frame is dropped and the percept kept in words) and `content_type` (default `image/jpeg`)
are used. The brain never sees RTP or a sense's tools.

### 2.2 Frames: artifact_store

`GET {ARTIFACT_URL}/v1/_sha256/{sha256}` — the frame's bytes, at most 16 MiB, checked
against the digest. Nothing else. A frame that cannot be fetched (store down, 404, bytes
that are not the ones named) is said in words instead (§2.3), counted and logged.

### 2.3 Out: the model

The brain's **policy** answers: today a model at an OpenAI chat door — `MODEL_URL`,
`MODEL`, `MODEL_KEY` for the env's brain, a spec's `policy` `{model_url, model, key}` for
one made through the API (§2.7). The policy is the RL word for what turns an observation
into an action: the brain makes the observation and remembers; only the policy changes.

`POST {MODEL_URL}/chat/completions` through OpenAI's Go SDK (`openai-go`, no retries), `Authorization: Bearer {MODEL_KEY}` when set.
With a body (§2.5) the request also carries its `tools`; no `tool_choice` is sent (the
default, `auto`) — some models hang on `required`, some ignore it:

```json
{"model": "<MODEL>",
 "messages": [
   {"role": "system", "content": "<the system prompt>"},
   {"role": "user", "content": "[21:00:11.000 hearing] \"hello\""},
   {"role": "assistant", "content": "Someone greets me.", "tool_calls": [
     {"id": "call_1", "type": "function", "function": {"name": "speak_aloud", "arguments": "{\"text\":\"hello\"}"}}]},
   {"role": "tool", "tool_call_id": "call_1", "content": "{\"listeners\":1,\"spoken\":\"hello\",\"completion_cause\":\"normal\"}"},
   {"role": "user", "content": [
     {"type": "text", "text": "[21:00:12.000 hearing] \"stop\""},
     {"type": "text", "text": "[21:00:12.200 sight] a person in the corridor"},
     {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,/9j/4AAQ…"}}]}],
 "tools": [{"type": "function", "function": {"name": "speak_aloud", "description": "Say something aloud. …",
   "parameters": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}}}, …]}
```

- the **system prompt**: the spec's `self` when given (who the mind is, §2.7), a blank line,
  then how a mind works: the spec's `prompt`, or the file `BRAIN_PROMPT_FILE`, or the unit's
  own (`prompt.txt`);
- **recall**: the last `BRAIN_RECALL` entries of the brain's thread (§2.4), oldest first —
  the brain's own entries as `assistant`, every other `create` as `user`, their text blocks
  only (a recalled frame is its line of words, not its picture); `join` and the like skipped.
  An act comes back as OpenAI has it: the thought's `assistant` message with its
  `tool_calls` (the `tool_call` block: id, name, args as the JSON string), then a `tool`
  message (`tool_call_id`, the `tool_result`'s text), and after them what was perceived while
  the act was done, if it was written in between (§2.9). A call whose result is not recalled (the window cut it, or it was
  never written), or a result whose call is not, is said in words in the `assistant`
  message instead — `(did speak_aloud {"text":"hi"}; what came of it is not remembered)`,
  `(what came of an act: …)` — since the API refuses a tool message without its call and a
  call without its answer. Typed messages rather than words were chosen for the pair: a
  router (LiteLLM) carries them to each provider in its own shape.

  **A window that stands still** (`recall_low`, UNIT-283). The last `BRAIN_RECALL` entries
  slide by the entries of every thought, so each request differs from the one before right
  after the system prompt, and a prefix (KV) cache holds nothing past it. With `recall_low`
  under `recall` the window grows from its first entry; when it would hold more than `recall`,
  its start moves on at once by `recall` − `recall_low` entries, and stands again. Between
  cuts a request is the last one's beginning, whole, up to what was new in that one (a new
  moment is told in parts, with its pictures, and recalled as lines), then what came since.
  - *The start is read off the thread*, from its last `seq` and the two marks alone, and kept
    nowhere: a brain made anew or restarted begins its requests where it did. Other marks,
    another start.
  - *No call is parted from its answer by a cut*: a window that would begin with an answer
    whose call was cut begins after it. (A sliding one says it in words, as above.) So a
    cut leaves `recall_low` entries, one fewer then, and up to a thought's more.
  - *Marks are in entries*, not in characters: an entry's length is not known before it is
    read, and a bound in characters would have to remember where it cut. A phone's screen or
    a chat read is one entry and long: `prompt_tokens` in the log says what `recall` costs,
    and `recall` is to be set by it, well under what the model takes.
  - *What else changes near the beginning*. Providers put the tools before the messages: a
    thing taken up or let go changes them, and so does a thought that goes on after the brain
    has spoken, which is not offered `speak_aloud` (§2.5): such a request shares its beginning
    with the last of its own kind. The tools' order is the body's, the same each time. The
    system prompt changes with the brain's `self`, `prompt` and `timezone` only; a recalled
    line is as it was written;
- **the new moments**: one `user` message per moment (§3), oldest first, with a `text` part
  per percept and, after a percept with a frame, an `image_url` part — the bytes as a
  `data:` URL, so the model's side never reaches our stores. A frame not fetched is the
  text part `(the frame of this could not be fetched)` instead.

- **what the hands hold**, when the body tells it (`body://hands`, §2.5): one `user` message,
  the last of the request, after the new moments, or after the act's answer a thought goes on from
  (§2.5):

  | The hands | The message |
  |---|---|
  | one thing | `In your hands now: coffee-1 (a cup of black coffee).` |
  | several | `In your hands now: coffee-1 (a cup of black coffee); phone-1 (a black phone).` |
  | nothing | `Your hands are empty now.` |

  Each by the id `drop` and `give` take, in the brackets what it looks like (left out when it has
  no words). It is a state of now: read as the request is made, told once in it, not a percept —
  no time, no sense, it starts no thought, and is not written to memory, so an older one is never
  recalled beside it. Last, so that all before it still begins as the request before did. A
  body that does not tell it, or cannot be asked, has nothing said of its hands: never that they
  are empty. Somebody who gives a thing is seen to (space CONTRACT §6.2), and that starts a
  thought as any percept.

**Pictures only to a model that takes them.** A model that takes no images answers a
request with an `image_url` part with an error (a 400), and the whole thought is lost.
So whether the policy's model takes pictures is decided once per policy, never per
thought:

- the policy says: `images: true` or `false` (§2.7; the env's brain `BRAIN_MODEL_IMAGES`).
  Given, it wins;
- the policy does not say (the default): the brain asks the policy's door when the policy
  is set (a brain made, its policy changed) and keeps the answer —
  `GET {model_url}/model/info` with the policy's `key` as bearer, LiteLLM's list of the
  deployments the key may use, one item each:
  `{"data": [{"model_name": "vision", "model_info": {"supports_vision": true, …}, …}, …]}`.
  The policy's `model` is the group (`model_name`). The group takes pictures only when
  **every** deployment of it says `supports_vision: true` — the router may pick any. One
  that says `false` is no pictures, decided. LiteLLM's `/model_group/info` is not used: it
  calls a group seeing when *any* deployment does (seen on v1.108.0);
- **unknown is no pictures**: a door that is not LiteLLM (an engine, a seat: `404`), a key
  refused (`401`), no deployment of the group, a deployment whose `supports_vision` is unset
  (`null` — LiteLLM's own map does not know our own models) — thinking from words is better
  than silence. A door that does not answer within 5 s is unknown too.

One log line says how it was decided: `msg: "images: true (router)"` — `true|false`, then
`policy`, `router` or `router: unknown` — with `model`, `images`, `images_by` and, when
the door failed, `err`. `GET /brains/{name}/policy` shows the result (§2.7).

With images off every percept's text part goes as above and no `image_url` part is sent;
a percept with a frame and **no words of its own** (neither `text` nor `read`) has
` (a picture you cannot see)` after its line — `[21:00:12.200 sight] (no words) (a picture
you cannot see)` — so that the model does not invent it. A picture with words adds nothing:
its words are its description. The thought's log line counts `images_withheld`. A 400 is
not retried without pictures: the flag says it, error text is not guessed at. Memory is the
same either way (§2.4): the frame is written as ever, and the marker is not.

For whoever runs the router: a group of our own models needs
`model_info: {supports_vision: true}` on each deployment in LiteLLM's config to be sent
pictures (a cost-map model such as `gpt-4o` knows it already); a text-only one needs
nothing (or `false`). A seat shows a person the pictures, so a policy at a seat says
`images: true`.

A percept's line: `[HH:MM:SS.mmm channel] what`, or `[HH:MM:SS.mmm channel, sender] what`
when the event names its `source` — `started_at` in UTC; `what` is `text`,
quoted when `input_type` is `speech` (words as said), then `read: "…"` when `read` is set;
with neither, what a recognition with no words tells (below); with nothing told either (a
frame with no words), `(no words)`, or `(no words: <completion_cause>)` when that is not
`success`.

The **sender** is the `source` within the sense (hearing CONTRACT §3, §4.2; sight's
`sight_in`), as a model can use it. **A label belongs to the source** — the `source`
string itself — **not to the source on a channel**: given the first time the source is
perceived, on whatever channel, and the same on every channel after, for the brain's life.
A body heard and then seen is one label on both.

- a **named** sender — a base name with colons, `urn:zone:tavern:bard:` — by the name it
  gave itself, its last segment: `bard`. A **different** source whose short name is
  already given — on any channel: `urn:zone:hall:bard:`, or a location's thing
  `urn:space:shop:bolvan:` and a body `urn:body:bolvan:` — is that name's
  next: `bard 2`, then `bard 3`, past any that is somebody's own name; the first keeps the
  short one. A label never reads as a sender with no name, below: a second `voice` is
  `voice #2`. Which one is first is the order the brain perceived them in;
- a sender **with no name** — an RTP SSRC, `85705989` — is not known to be anyone: a
  voice heard is not a name known. It is `voice N` (`input_type` `speech`) or `source N`
  (anything else), numbered from 1 in the order first heard; the same source again is the
  same number. Numbering goes on past the highest `voice N` / `source N` that sent a
  recalled percept (§2.4; the same words in what somebody said are not one), so a
  brain made anew (a restart, another spec) never gives another sender a number its
  memory holds; a source heard before and again after is a new number then — the brain
  does not pretend to know it is the same.

Memory holds whom a label names, for a named sender (§2.4): a brain made anew calls it as the
lines it recalls do, whichever source it perceives first, and calls nobody else so. A sender
that is in none of the entries recalled is given a label anew, and so is one whose entry was
written before revision 25.

**Recognitions with no words.** Keys pressed, a tone, a silence, a level, a sound, how the
line was: a recognition with no `text`, `read` or `frame` is told after the head as
`<input_type>: ` and the scalar fields of its `data` that the sense documents, the most
telling first. What a sense means by them stays the sense's: the brain renders, it does
not interpret. A fixed renderer per `input_type` that hearing documents (hearing CONTRACT
§3):

| `input_type` | Line after the head | From |
|---|---|---|
| `dtmf` | `dtmf: 1234#` | `digits` |
| `tones` | `tones: busy, 3 cycles` | `tone`, `cycles` (`1 cycle`) |
| `level`, `finding: silence` | `level: silence, 4.2s` | how long: `ended_at` − `started_at`, to a tenth of a second |
| `level`, any other finding | `level: -38 dBFS (peak -30)` | `level_dbfs`, `peak_dbfs`, to a tenth of a dB; a finding other than `level` named first |
| `sound` | `sound: music 0.82` | `sound`, `score` to two places |
| `quality` | `quality: lost 3/150, jitter 12 ms` | `lost`/`expected`, `jitter_ms` rounded; then `late`, `reordered`, `duplicated` when not 0; `final` when true |
| `voice` | — empty, counted (`empty`): an embedding and nothing to say | |
| any other | `smell: odour=smoke, ppm=40` | every scalar field (string, number, boolean) of `data` as `key=value`, sorted by key — but `request_id`, `source`, `completion_cause`, `input_type`, `started_at`, `ended_at`, `text`, `read`, `frame`, `frame_error`, `language`, `clock`, `urgency`, `is_state`, `visit` |

Arrays and objects (a tone's `cadence`, a voice's `embedding`) are never rendered. A
renderer with no field to tell (a `dtmf` with no `digits`), a recognition with no
`input_type`, or one whose `input_type` is of words or pictures (`speech`; sight's
`video`, `frame`, `description`, `read`) is empty, as ever. The sender is labelled as any
(an SSRC is `source N`): `[21:00:12.500 hearing, source 1] tones: busy, 3 cycles`. A
`start-of-input` of these holds the tick as speech's does (§3); they are occurrences: none is
a repeat.

**The form of a line.** Whoever makes the brain may say how a percept is written (§2.7):

- **`timezone`**: the zone its time is written in, an IANA name; none, UTC. With no `form`
  the line is as above with that zone's time: `[23:00:12.500 hearing] "stop"`. The unit's own
  prompt then names the zone where it says UTC; a prompt somebody brought is left as it is.
- **`form`**: a template by channel, and how a time is written:

```json
{"time": "%a %d %b %H:%M",
 "channels": {"hearing": {"with_sender": "at {time} you hear {sender}: {what}",
                          "without_sender": "at {time} you hear: {what}"},
              "body": {"without_sender": "at {time} you {what}"},
              "*": {"with_sender": "at {time} by {sense}, {sender}: {what}",
                    "without_sender": "at {time} by {sense}: {what}"}}}
```

`{time}` is `started_at`; `{sense}` the channel; `{sender}` the label below; `{what}` all that
was perceived, as in the line above: quoted speech, `read: "…"`, a recognition with no words,
`(no words)`, a body's `did …`. A channel's template left out is `*`'s, and without that the
line is the one without a form. A template is refused (`400`) unless `{what}` stands in it
once and last and `{time}` before it; two placeholders stand side by side nowhere; there is
no other placeholder and no brace that is not one's, no `{sender}` in `without_sender`, no
line break. So the head can be told from the words, and taken off a thought (§2.4).
Placeholders are filled in one pass: `{time}` in somebody's words is their words.

`time` is strftime's: `%Y %y %m %d %e %j %B %b %A %a %u %V` for a day (names in English),
`%H %I %k %l %M %S %L %p %P` for a time, `%F %T %R`, `%-m %-d %-j %-H %-I %-M %-S` without
the zero, `%z %:z %Z` for the zone, `%%`; any other is refused, and so is a format with none.
The day is in every line or in none, as the format says: nothing is said once "when the day
changes", for that could fall out of the recall.

A form of one's own wants a prompt of one's own: the unit's explains the line without one.

**What it overlapped.** A thought is made of what reached the brain since the last one, in
perception order within it, as ever: no percept is placed back in time. But a percept may
have happened while the brain was busy — their «Алло, кто это?» said while our 9 s question
went out — and its time alone does not say so. So the brain keeps, on its own clock, the
span of its **last act** (from the call to the body's answer, §2.5), its tool and, for
`speak_aloud`, the words and the result's `spoken` and `completion_cause`; and the span of
its **last thought** answered (from its tick to the model's answer). When a thought is
framed, a percept whose perception span overlaps the last act gets, before its line:

- `(while you were saying "<text>")` — the act was `speak_aloud`; `<text>` its words, cut to
  80 characters with `…`;
- `(while you were saying "<text>", cut after "<spoken>")` — the phrase was cut (a
  `completion_cause` other than `normal`, e.g. `barge-in`); `<spoken>` how far it got, its
  last 80 characters with `…` before them when longer;
- `(while you were doing <tool>)` — any other tool.

One that overlaps the last thought and not its act: `(while you were deciding what to
do)`. One that overlaps neither is told as ever. An act not done on the body (bad
arguments) has no span; an act cancelled with no answer (§3.1) is told as said, not cut,
since how far it got is not known. So:
`(while you were saying "Hello, I'm calling from the phone company…") [12:00:07.000 hearing, voice 1] "Алло, кто это?"`.
The act's and the thought's spans are the brain's clock, a percept's the sense's: one host
(or synchronised clocks) is assumed. The line heads stay as they are, whatever the form.

So `[06:21:38.862 hearing, bard] "Once there lived Ragnar the Red"`,
`[06:21:38.862 hearing, fire] "The fire crackles in the hearth."`,
`[06:21:40.100 hearing, voice 1] "hello?"`. The same line goes to memory (§2.4) and to a
seat as the policy, which shows what a model would get.

Read from the answer: `choices[0].message.content`, trimmed — the thought — and
`choices[0].message.tool_calls` (§2.5). A model that fails or times out
(the policy's `timeout`, else `BRAIN_MODEL_TIMEOUT`) makes no thought and no act: logged and counted; the percepts are
still remembered.

**A policy that streams** (`stream: true`, §2.7; UNIT-243). On a phone what the far end
judges is how long after they stop a voice starts; a whole completion first, then its
words, costs the whole answer's writing. So the request carries `stream: true` (and
`stream_options.include_usage`), read through openai-go's streaming, and the answer is the
chunks put together — the same `content` and `tool_calls` as above. What the brain does
while it comes:

- the **first tool call**, by its `index`, decides, as ever; calls after it are ignored and
  counted when the answer is in. When it is `speak_aloud` and the body lists it, its
  `arguments` are read as the model writes them: a small reader of the JSON object (not a
  general parser) gives the top-level `text` string as it grows — escapes, `\uXXXX` and
  surrogate pairs and UTF-8 split across chunks put back together. Keys before `text` are
  the call's as written; keys after it (`late_args` in the log) cannot change what is
  already said. Arguments that are not an object, or a `text` that is not a string, are not
  read early: the call is done whole when the answer is in, as above (`bad_arguments` when
  it is bad);
- that text goes to the body as a **phrase that grows** (body CONTRACT §2.3): the first
  piece, once the text has a letter or a digit, opens it (`_meta.phrase`: `{"id": <the
  call's id>, "more": true}`, with the act's traceparent), pieces follow as they are read,
  and when the stream is over a call without `more` closes it and is answered for the
  whole phrase — the act's result. A piece the body answers as over (not `open`: a barge-in,
  nobody to hear) ends the feeding, and the brain stops reading the completion;
- the thought **becomes an act at its first word handed on** (§3.1): from then on it is
  not withdrawn; an `interrupt` cancels it — a piece with `"stop": true` stops the phrase —
  and the act is what the body answered (`cancelled`, spoken so far);
- **any other first call**, and words with no call, are acted when the answer is in, as
  above: words beside a call are the thought, never said (§2.5), and words with no call are
  said whole;
- **memory** (§2.4) keeps its shape: the call is what the model wrote — its arguments when
  they are a whole object, else `{"text": <what was read of it>}` when the stream was cut —
  and its result what the body said (`spoken`, `completion_cause`);
- **a stream that fails midway**: before a word was handed on, a failed thought as above;
  after, the phrase is closed with what was handed on and the thought and its act stand
  (counted `model_errors`, logged `msg: "the model failed midway; what was handed on
  stands"`). It is never asked again: it would be said twice. For whoever runs the router:
  a mid-stream fallback (LiteLLM's) starts the answer anew in another model, which would
  say it twice too — a policy that streams should not have one;
- a door that answers a streamed request with a whole JSON completion is read as one: no
  words go early, and the act is as above.

### 2.4 Memory: threads (CONTRACT v0.4.0)

One thread per brain:

- `BRAIN_THREAD` when set;
- otherwise `GET /threads?member={BRAIN_SUBJECT}`, the newest; when there is none,
  `POST /threads {"opened_by": <self>}` and a `join` entry by the brain — logged. A restart
  finds the same thread again.

After each thought, in order: one entry per percept the tick took, then the thought with
its act's call, then what the act answered.

| Entry | `sender` | `kind` | `content` | `occurred` |
|---|---|---|---|---|
| a percept | the channel's subject: `BRAIN_SENDERS`, or one derived from the channel's name (§4) | `create` | a `text` block, the percept's line as told (with what it overlapped, §2.3); when its sender has a label, a `data` block, schema `urn:units:brain:percept:1`, `{"sender": "voice 1"}`, for a named one its source too, `{"sender": "sign 2", "source": "urn:space:tokyo:sign:"}`; with a frame, an `image` block `{url: {ARTIFACT_URL}/v1/_sha256/{sha256}, media_type, sha256}` | `{start: started_at, end: ended_at}` |
| the thought, when there are words or an act | `BRAIN_SUBJECT` | `create` | a `text` block, the thought (when there are words, and they are not the act itself); a `tool_call` block `{id, name, args}` (when there is an act) | `{start, end}` of the span the thought is about |
| the act's answer | `BRAIN_SUBJECT` | `create` | a `tool_result` block `{call_id, text, is_error}`: what the body answered, in its words | `{start, end}`: when the act was asked, and answered |

The answer is written by the brain, which made the call (threads §1: whoever made the call
writes what it returned).

**A line stays as it was written**: the one the model was shown, in the zone and the form
the brain had then. A brain that moved to another zone recalls what it perceived before in
the time of the place it was in, so lines may seem to go back in time; a form with `%Z`
says which zone each is in. The entry's `occurred` is the instant, whatever the writing.
The `data` block is the brain's own note of whom a line names, read back to call it so again and to go on numbering;
the model never sees it. What was shown at a realtime seat, the brain's own words and acts too, has an
`id` there (§2.9). An entry without one (written before revision 23) is read by the
head of its line.

**A thought cannot pass for a percept.** A model copies the shape of the lines it is
shown, and writes `[19:58:43.100 sight, eye] Taking in the shop…` in its thought;
recalled, that reads as perception it never had. So before the thought is acted on and
remembered, a percept's line head — `[HH:MM:SS.mmm <anything but ]>]` — is taken off the
start of each of its lines (after any spaces; several in a row, all of them), and the
thought is trimmed. Under a `form` its heads are taken off too, in any case of letters
(`At 20:30 you hear tom: …`). A head inside a line stays. The thought is never refused for it; the
thought's log counts `stamps_stripped` (§2.6). The words said aloud (§2.5) are the
cleaned ones: a head is not spoken either.

**Words said aloud are remembered once.** When the model's words with no call are said
aloud (§2.5), the words **are** the act: the thought's entry holds only the `speak_aloud`
call `{text}`, no `text` block beside it — recalled, the model sees its words once, as
what it said. A model's words *beside* a call it made stay its thought, as ever.

Read back: `GET /threads/{id}/entries?tail=true&limit={BRAIN_RECALL}` (recall, §2.3); with
`BRAIN_RECALL_LOW`, those before the window's start by their `seq` are left out.

A threads outage stops nothing: the thought still goes to the log, the failure is logged
and counted, the loop goes on; a thread not yet had is looked for again at the next tick.
An append that fails leaves the rest of that tick's entries unwritten.

### 2.5 Acts: the body

`BRAIN_BODY`, a body's MCP (streamable HTTP, the official Go SDK; [`body/`](../body/)).
Without it the brain thinks and does nothing: no tools are offered, nothing is called.

- **Its tools.** `tools/list` before each thought, so a body whose list changed is seen as
  it is now. Each tool goes to the model as an OpenAI function tool: `name`,
  `description`, and the body's `inputSchema` as `parameters` (openai-go's types). The
  brain assumes no tool by name but `speak_aloud`, its mouth (below). A body that does not list them (down, refused) leaves that
  thought without tools: logged and counted (`body_errors`). A
  tool call in the answer to a thought offered no tools is no act: ignored and counted
  (`ignored_calls`).
- **Its hands.** After the tools the resource `body://hands` is read (body CONTRACT §2.3), at
  most 2 s, and told as §2.3 says. A body that refuses it, or answers `null`, does not tell; one
  that does not answer is counted (`body_errors`) and the thought goes without it.
- **Its traceparent.** Each act is called with a W3C traceparent of the brain's own in
  `_meta.traceparent`, remembered (the last 256): the body copies it onto its record of the
  act, which the brain then knows as its own (§2.1).
- **One act per thought, no loop.** The model's answer is one turn: its text is the
  thought; its **first** tool call is done on the body (`tools/call`, the arguments parsed
  as a JSON object; when they are not one, the call is not made and its result is
  `bad_arguments: …`, `is_error`); every further call in the answer is ignored and counted
  (`ignored_calls`). **Words and no call** are the model's answer into its body: said
  aloud — the brain calls the body's `speak_aloud` with `{"text": <the words>}`, an act
  like any other (its id `call_<uuid>`, its traceparent, logged with `words_spoken`,
  remembered as that call alone — the words once, in its `text` — then its result, §2.4). It is the one
  tool the brain knows by name, and only when the body lists it. No call and no words
  (whitespace only counts as none), or words while the body lists no `speak_aloud`, is a
  skip (`skips`). The body's answer — the text of
  its content, or the tool's error — is logged and remembered (§2.4) and **not** sent back
  to the model within the thought: there is one completion per thought, and the next turn
  sees what came of the act through the senses and through recall. An act may take
  `BRAIN_ACT_TIMEOUT`; while it runs, percepts accumulate for the next tick.
- **Acts in a row** (`acts_in_row`, a spec's or its policy's, `BRAIN_ACTS_IN_ROW`; UNIT-273). At `1`, the default, the
  act's answer waits in memory until something is perceived, as above. Talkers live on that.
  It leaves whatever takes two steps undone: a chat read and not answered, a promise said and
  not kept. Over 1, the answer is itself news: **it starts the next thought, with no percept
  needed** — still one completion and one act a thought, turn by turn.
  - *How it reaches the model*: by recall, as any act (§2.3): the `assistant` message with
    its `tool_calls`, then the `tool` message, the request's last when nothing was perceived
    since (valid for OpenAI-shaped doors). No user message is made up. So `recall` must be 2
    at least (`bad_spec`), and an answer that did not get into memory is not gone on from.
  - *When*: the answer settles as a percept does (`BRAIN_SETTLE`, an open start-of-input
    holding it), so what the act brought at once (the scene after `look_around`) is in the
    same thought and costs no call of its own. Percepts that came meanwhile are in it too;
    with one that starts thoughts among them it is an ordinary thought.
  - *Which acts*: every act, one that failed too (its error is news), but `skip_turn`, which
    ends the row at once, and an act cancelled or a phrase cut: somebody cut in, and what they
    say starts the next thought. An answer with no act ends the row, and so does a model that
    failed: it is not asked again.
  - *The floor*: a thought that goes on after the brain **has spoken** is offered every tool
    but `speak_aloud`, until a percept starts a thought. So "I'll take it out at 13:08" is
    followed by `set_alarm`, and not by more talk: in a talk the floor is then the other's.
    Words with no call are then a skip, and `speak_aloud` called all the same is not done
    (`ignored_calls`); both end the row. When nothing but `skip_turn` is left to offer, the
    model is not asked. One rule for all rather than a list of tools: the brain need not know
    which answers tell something.
  - *The bound*: at most `acts_in_row` acts with **nothing new perceived** in between, then
    the brain is still until a percept starts a thought (`rows_bounded`). Acts are counted,
    not equal calls: a weak model that does not stop varies its calls.
  - *A repeat* (UNIT-278): the same tool with equal arguments, answered the same as the act it
    went on from, with nothing perceived between (not even by a quiet channel), ends the row
    before the bound (`rows_repeated`): asking again would bring nothing new. So an act
    cannot be waited on by asking it over and over; two acts in turn go on to the bound.
  - *What is new* (UNIT-278) begins the count anew: a percept that starts thoughts (§3) and
    that no act has brought about. An act reaches what began while it was done and within
    `BRAIN_MAX_WAIT` after it, a phrase only what began while it was said; anything else is
    new. Within reach, what it is and who tells it decides:

    | Perceived within an act's reach | after `speak_aloud` | after an act through a held thing, `<thing>__<tool>` | after another act of the body |
    |---|---|---|---|
    | words said: `input_type: speech`, no state | doubtful: its own voice, maybe | new | new |
    | what a held thing shows: a state of `urn:thing:<id>:` with no `visit` (body CONTRACT §2.8) | new | new; of that same thing, doubtful | new |
    | the place's own word, `urn:space:…`, no state: a refusal (space CONTRACT §6.2) | doubtful | doubtful | the outcome |
    | any other state: a scene, a body, a thing lying there | doubtful | doubtful | the outcome |
    | anything else: a sound, somebody leaving | doubtful | doubtful | doubtful |

    **Doubtful** is taken for new once per source, until something is new for certain. The
    doubt goes to news on purpose: an outcome taken for news costs a few calls, news taken for
    an outcome leaves somebody without an answer. Once, so that a loop ends: an act that brings
    its own scene, screen or echo each time comes to the bound. A percept that comes late is
    held against the last 8 acts, not only the last. A voice is told by being words, not by its
    source, which may be an SSRC or a body's name.

    An outcome starts a thought, as ever, and that thought its one act, but the count goes on:
    a brain that looks round and round is, past the bound, where it would be at `1`. What is
    left: somebody who answers through the same phone, each time within `BRAIN_MAX_WAIT` of an
    act through it, is new only once; one reply later than that, or by any other way, is new.
  - *Attention, urgency, `reframe`, `interrupt`, a policy change* hold, withdraw and cancel a
    thought or an act of a row as any (§2.7, §3.1, §3.2): a "stop" stops it. A thought
    withdrawn with nothing perceived since goes on from the same act when it is framed anew.
  - *What it costs*: a call more after each act that is gone on from, so a spoken reply on a
    body with other tools is two calls and not one; at most `acts_in_row` calls for one thing
    perceived.
  - *Whose it is*: a policy's `acts_in_row` goes over the spec's (§2.7), so who answers may
    change it alive, buffers and memory kept: `1` for a person at a seat, who would else get
    after each phrase a turn with no mouth while what is heard waits. Turned to `1` in the
    middle of a row, the row is let go: no thought goes on from its last act.
- **An act cancelled.** An input at `interrupt` (§3.1) cancels the act in flight: its
  `tools/call`'s context is cancelled, and the SDK sends MCP's `notifications/cancelled`
  for it. The act is remembered with the body's answer when it came first, else with the
  result `cancelled` (`is_error`); logged with `interrupted: true`, counted
  `interrupted` (not `act_errors`). The session to the body is kept. That the body's phrase
  actually stops is the body's (body UNIT-232); a cancel of a call already answered is
  nothing (MCP ignores a cancel for a finished request).
- `parallel_tool_calls` is not sent: not every provider takes it, and the brain holds the
  one act itself.

### 2.6 The log

JSON lines on stdout. Each percept taken: `msg: percept`, `channel`, `type`, `request_id`,
`started_at`, `ended_at` (perception), `ce_time`, `received` (transport), `lag_ms`
(received − ended_at), `frame`, `empty`. Each thought: `msg: thought`, `thought`,
`span_start`, `span_end` (perception), `lag_ms` (answered − span_end), `model_ms`,
`percepts`, `moments`, `images`, `channels`, `ce_time_first`, `ce_time_last` (transport),
`recalled` (entries read back, §2.3), `hands` (what was told of them, absent when nothing was), `prompt_tokens` and `cached_tokens` (of them, taken from
a prefix cache) when the provider tells them, `tools` (offered), `calls` (made by the model), `images_withheld` (frames not sent: the
model takes no pictures, §2.3), `stamps_stripped` (percept line heads taken off the
thought, §2.4), `held_ms` (a thought that was held, §3.1); with acts in a row (§2.5), `row`
(which act in the row this thought's is, from 1) and `went_on` (an act's answer started it,
no percept). A row's end that no act or answer tells: `msg: "still: …"` with `acts` (done in
the row): the bound, the same act answered the same, nothing left to do, the act's answer not in memory.
A failed one: `msg: "no thought: the model did not answer"` with the same fields and `err`.
Each act: `msg: act`, `tool`, `call_id`, `args`, `result`, `is_error`, `act_ms`,
`ignored_calls`, `words_spoken` (the act is the model's words said aloud, §2.5),
`interrupted` (cancelled by an input at `interrupt`, §3.1); for a phrase handed on while
the model wrote it (§2.3), `streamed: true` and `late_args` (keys written after `text`). A
thought under a policy that streams also has `first_token_ms` and `first_spoken_ms` (§2.8). Attention (§3.1):
`msg: "thought held: …"` with `level`; `msg: "thought released: …"` and
`msg: "thought judged: they took a turn"`, each with `backchannels`;
`msg: "act interrupted: …"`.

`GET /health` on `PORT`: `{"status": "ok", "version", "buffered", "counts"}` — `counts` by
reason: `read`, `ignored`, `malformed`, `duplicates`, `gated`, `empty` (no words, no frame,
nothing told), `expired`,
`overflow`, `thoughts`, `model_errors`, `frame_errors`, `memory_errors`, `acts`,
`act_errors`, `ignored_calls`, `skips`, `body_errors`, `unthought`, `own_acts`,
`withdrawn` (thoughts ended by a policy change, §2.7), `reframed` (thoughts withdrawn to
be framed anew with new percepts, §2.7), `repeats` (states equal to the last from their
source, dropped, §3), `told_again` (states equal to the last, told again since that telling is
out of the recall, §3), `event_errors` (the brain's own events not published, §2.8),
`held` (thoughts held by an onset, §3.1), `released` (holds released: only backchannels
came), `backchannels` (inputs the judge took for one), `interrupted` (acts cancelled), `went_on` (thoughts asked for that an act's answer started,
§2.5), `rows_bounded` (acts not gone on from, `acts_in_row` reached), `rows_repeated` (acts not gone on from, the same call answered the same), `turns` (framed for a realtime seat, §2.9). A repeat is logged at debug only: `msg: "percept: a repeat, dropped"`; a state told again: `msg: "percept: a state told again, …"`.

### 2.7 The host: `/brains`

One process carries many brains, each with its own walls as above. Declarative: the
application says what a brain is and the host makes it so; the host keeps nothing — after
a restart it carries only what is declared again (memory is in threads, found by subject;
each group resumes where it left off).

**`PUT /brains/{name}`** — a spec, JSON, unknown fields refused. `{name}`: lower-case
letters, digits, `_`, `-`; it names the group `brain_<name>`.

```json
{"subject": "0f6b…", "body": "http://bodies:8080/bodies/alice",
 "policy": {"model_url": "http://litellm:4000/v1", "model": "brain", "key": "…", "timeout": "60s", "reframe": false, "images": true, "seat": false, "realtime": false, "stream": false, "acts_in_row": 1},
 "timezone": "Europe/Kyiv", "form": {"time": "%a %H:%M", "channels": {…}},
 "self": "You are Ann, …", "prompt": "…", "senses": ["body_alice_events"], "thread": "…",
 "gate": "sight:closed", "tick": "hearing:yes", "keep": "4s,sight:1s", "senders": "hearing:<uuid>",
 "attention": "hearing.speech:reframe, door:interrupt",
 "backchannel": {"max": "700ms", "words": 2, "list": {"ru": ["угу", "ага", "да", "так", "ну"], "*": ["mhm"]}},
 "buffer_max": 32, "settle": "500ms", "max_wait": "3s", "bind": "200ms", "recall": 20, "recall_low": 0, "act_timeout": "90s", "acts_in_row": 1}
```

| Field | Meaning | Absent |
|---|---|---|
| `subject` | the character's subject id: memory is found by it (§2.4) | derived: uuid v5 of `urn:units:brain:<name>` |
| `body` | the body's URL; its MCP is `{body}/mcp`; at `…/bodies/<n>` its stream `body_<n>_events` is read | no body: it only thinks |
| `senses` | the streams to read | the body's stream; without a body at `…/bodies/<n>` it is required |
| `policy` | who answers; `timeout` a duration; `reframe` true: every channel not named in `attention` is at `reframe` (below, §3.1); `images` whether its model takes pictures (§2.3) — absent, the router is asked; `seat` true: a person at a seat answers — `reframe` is `next` for it, `interrupt` stops acts only (below); `realtime` true: the person at the seat lives there as it goes (§2.9; it says `seat` too); `stream` true: the completion is streamed and `speak_aloud`'s text handed to the body as it is written (§2.3) — not at a seat; `acts_in_row` over the spec's while this policy answers (§2.5), absent: the spec's | nobody: it perceives and does not think |
| `attention` | each channel's level, `<channel>[.<input_type>]:next\|reframe\|interrupt`, comma-separated (§3.1) | every channel `next` (or `reframe` under a policy that reframes) |
| `backchannel` | what the judge takes for a backchannel (§3.1): `max` a duration, `words` a count, `list` words by language (`*` for any) | `700ms`, `2`, no list: nothing is one |
| `self` | who the mind is (name, looks, language): put first in the system prompt, a blank line, then the prompt | nothing before the prompt |
| `prompt` | how a mind works: the system prompt's text after `self` | the host's (`BRAIN_PROMPT_FILE`, or `prompt.txt`) |
| `timezone` | the zone times are written in, an IANA name (`Europe/Kyiv`); `Local` is not one (§2.3) | UTC |
| `form` | how a percept is written: `time`, a strftime format, and `channels`, templates by channel (§2.3) | `[HH:MM:SS.mmm channel, sender] what` |
| `acts_in_row` | how many acts it may do with nothing new perceived in between (§2.5); over 1, an act's answer starts the next thought; wants `recall` of 2 at least; the policy's goes over it | `1`: an act's answer starts nothing |
| `recall_low` | what a cut leaves of `recall` entries, the window standing still between cuts (§2.3); at most `recall`, 2 at least with `acts_in_row` over 1 | `0`, as `recall` itself: the window slides |
| the rest | as `BRAIN_THREAD`, `BRAIN_GATE`, `BRAIN_TICK`, `BRAIN_KEEP`, `BRAIN_SENDERS`, `BRAIN_BUFFER_MAX`, `BRAIN_SETTLE`, `BRAIN_MAX_WAIT`, `BRAIN_BIND`, `BRAIN_RECALL`, `BRAIN_ACT_TIMEOUT` (§4), in their syntax | their defaults |

`201` with the brain when it is new. A spec that differs from the brain's only in `policy`,
in `timezone` or in both changes those and nothing else (`200`); the same spec, `200`, nothing changes; another
spec lets the brain go and makes it anew (`200`). A spec refused: `400`, `bad_spec: …`.

The answer, and each item of `GET /brains`:

```json
{"name": "alice", "subject": "0f6b…", "spec": {…, no policy}, "policy": {"model_url": "…", "model": "brain", "images": false, "images_by": "router: unknown"}, "buffered": 0}
```

The policy's `key` is never answered. Its `images` is the policy's in place as decided
(§2.3), `images_by` how: `policy`, `router`, `router: unknown`. The router is asked again
only when the policy changes; the same spec put again keeps the answer.

- **`PUT /brains/{name}/policy`** — a policy, or `null`: who answers from now on. Memory
  and the group are not touched. `404` for no such brain.
- **`PUT /brains/{name}/timezone`** — a JSON string, `"Europe/Kyiv"`, or `null` for UTC: the
  zone from now on. Buffers, attention and memory are not touched, and the thought in
  flight goes on: what it was framed with is remembered as it was shown, the next is framed
  in the new zone. `400` for a name that is no zone, `404` for no such brain. The `spec`
  answered has the zone in place, not the one the brain was made in.

**A policy change ends the thought in flight**, whatever the old policy was — through
either `PUT`, to another policy or to `null`: a seat can hold a thought for minutes, and
the new policy should not wait behind it. The thought's request is withdrawn (its context
cancelled, the connection closed: a seat counts the turn `withdrawn`); nothing of it is
logged as a thought or written to memory; it is counted (`withdrawn`) and logged
(`msg: "no thought: the policy changed, the thought withdrawn"`). The percepts it took go
back to their buffers as if just perceived: those still within their channel's lifetime
(`BRAIN_KEEP`, on the channel's own clock, §3) wait for the next tick; the rest are
dropped and counted (`expired`, `overflow`) — logged once as
`msg: "percepts given back"` with `percepts`, `dropped`, `buffered`. The next thought goes
to the new policy (with `null`, its percepts are `unthought`). A policy equal to the one
in place (same `model_url`, `model`, `key`, `timeout`, `realtime`) is no change; one that differs only
in `reframe`, `images`, `seat` or `acts_in_row` changes that from now on and does not end the thought in flight. A thought
whose answer is already in is not withdrawn by it: its act and memory go on (a hold, §3.1,
still decides whether it is acted).

**A policy that reframes** (`reframe: true`; the env's brain: `BRAIN_REFRAME`) does not
let a thought go stale. A thought is framed from the percepts it had; a slow policy — a
large model on a busy door — answers a moment that has moved on. With the knob, every
channel not named in `attention` is at `reframe` (§3.1): an input's onset holds the
thought in flight and, when the input ends, a turn withdraws it (with no `backchannel`
list, every input is a turn). The thought withdrawn — its request cancelled if it is still
out (a seat counts the turn `withdrawn`), its answer dropped if it is in and held; nothing
of it logged as a thought or remembered — is counted (`reframed`) and logged
(`msg: "no thought: new percepts, the thought withdrawn to be framed anew"`). Its percepts
are carried into the next thought whole — they were taken into a thought already, so
their channel's lifetime no longer drops them — logged once as
`msg: "percepts carried into the next thought"` with `percepts`, `buffered`. The next
request is framed at once — once no open start holds the tick — with the old percepts and
the new, in perception order, and memory then holds them once, with that thought. An act
already in flight is not touched by `reframe`: what comes meanwhile is the next thought.
Without the knob and with no `attention` (the default) nothing of this happens: the
thought in flight is answered and acted as framed, and what came meanwhile is the next
thought.

**A seat does not take `reframe`.** A seat (seat CONTRACT §1) is a debug mode, as
close as it can be to what a model gets: a person answering as a model would, only slower.
A reframe would withdraw the turn under the person's fingers — what they read and half
typed — every time something new arrived; a model loses nothing by it, a person loses
their answer. The brain knows a seat only by its policy saying so (`seat: true`; the env's
brain `BRAIN_SEAT`): then `reframe` is `next` for every channel, whatever `attention` and
the policy's `reframe` say, and `interrupt` stops an act in flight but never holds a turn
(§3.1). So a policy at a seat is a slow model: no `reframe`, a long `timeout`
(`10m`), and what arrives while the turn is held waits for the next thought, as for any
model without the knob. A turn left open past the timeout is a model that did not answer
(§2.3): no thought, the percepts remembered. A person who is to
cut in whenever, and see what comes as it comes, sits at a realtime seat (§2.9).
- **`GET /brains/{name}/policy`** — the policy, or `null`.
- **`GET /brains/{name}`** — the brain as above, with its `counts`.
- **`DELETE /brains/{name}`** — lets it go: its reading stops, its thought in flight ends;
  `204`, or `404`. What a let-go brain leaves:
  - **no group**: its consumer group `brain_<name>` is destroyed on each stream it read
    (`XGROUP DESTROY`) — nobody else reads through it. A brain made again under the name
    makes a new group, at the streams' end: what came meanwhile is not perceived;
  - **its own stream for a while** (§2.8): `brain_<name>_events` expires
    `BRAIN_STREAM_RETENTION` after the brain is let go (`PEXPIRE`; default `24h`, `0` keeps
    it for ever) — a judge or a replay reads the brain's thoughts after it is gone. A brain
    made again under the name before then keeps the stream, its expiry taken off
    (`PERSIST`);
  - memory as ever: its thread is threads', found again by its subject.

  Logged once: `msg: "host: a brain let go"` with `groups_destroyed`, `stream`,
  `retention`. A group or an expiry that Redis refuses is logged and left. A brain made
  anew on another spec through `PUT` is not let go: its group resumes, its stream stays.
  **The env's brain** (`BRAIN_SENSES`) keeps its group and its stream even through a
  `DELETE`: it is made again from the env at the next start, and resumes where it left
  off. Nor does stopping the process let any brain go: the host keeps nothing, and what
  is declared again resumes (above).

`GET /health`: `{"status": "ok", "version", "brains": {"<name>": {"buffered", "counts"}}}`,
and for the env's brain `buffered` and `counts` at the top as well.

### 2.8 Out: the brain's own stream

What a brain did, as data for whoever explains or supervises it — a judge, a replay, a
watchdog that stops a brain going in loops: one event per thought, on the stream
**`brain_<name>_events`** (the env's brain: `brain_<BRAIN_NAME>_events`), in the envelope of
[`contracts/events.md`](../contracts/events.md): `ce_source` `/brains/<name>`,
`ce_subject` the brain's subject (§2.4). Capped at about 2000 entries (shared/redis's
`EphemeralStreamMaxLen`): read as it comes or soon after, it is no archive. A brain let go
leaves it for `BRAIN_STREAM_RETENTION` (§2.7), then it is gone.

Only a thought's passport crosses here. Its texts stay in memory (§2.4: the percepts'
lines, the thought, the call and its result); its act stays the body's
(`body.act-complete`, body CONTRACT §2.2), linked by the traceparent.

**`brain.thought`** — one per answered thought, published after memory is written:

| Field of `data` | What |
|---|---|
| `started_by` | the percepts the thought took, in perception order: `{ce_id, ce_source, channel, type, fired}` — `fired` true for a percept of a channel that starts thoughts (what made the tick fire, §3), false for a quiet channel's, which came along |
| `percepts`, `moments` | how many of each (§3) |
| `span_start`, `span_end` | the perception time the thought is about |
| `row`, `went_on` | with acts in a row (§2.5): which act in the row this thought's is, from 1; whether an act's answer started it. `started_by` is then empty, or quiet channels' only, and the span, with no percept, the act's. Absent at `acts_in_row: 1` |
| `realtime` | `true` at a realtime seat (§2.9); absent otherwise |
| `held_ms` | how long the thought was held by onsets (§3.1); absent when it was not held |
| `first_token_ms` | under a policy that streams (§2.3): from the tick to the model's first word or call; absent otherwise |
| `first_spoken_ms` | from the tick to the first words handed to the body while the model wrote them (§2.3); absent when none were |
| `model` | the policy's `model` |
| `model_ms` | from asking the model to its answer |
| `usage` | as the model returned it: `prompt_tokens`, `completion_tokens`, `total_tokens`, and `cached_tokens`, its `prompt_tokens_details.cached_tokens` (a `0` told is told), each only when given; absent when none was |
| `act` | the tool called on the body (`speak_aloud` for words said aloud); absent when there was no act |
| `traceparent` | the one sent with the act (§2.5), also the entry's `ce_traceparent`; absent when no act was called |
| `thread`, `entries` | the memory thread and the `id`s of the entries written for this thought, in order; absent when no thread was had (§2.4: an outage); `entries` stops where an append failed |

**`brain.no-thought`** — a thought that did not happen, though it may have cost a call:
`reason` — `model_error` (the model failed or timed out, §2.3), `withdrawn` (a policy
change, §2.7) or `reframed` (§2.7) — `model`, `model_ms` when the model had been asked, and
`usage` when known, `held_ms` when it was held (§3.1), `row` and `went_on` as above. A tick with no policy (`unthought`, §3) asks nobody and publishes
nothing.

Nothing else is published: no texts, no act results. The log and memory are as ever. A
publish that fails is logged (`msg: "events: not published"`) and counted
(`event_errors`), and stops nothing.

### 2.9 A realtime seat

`{"model_url": "http://seat:8080/v1", "model": "alice", "timeout": "10m", "images": true,
"realtime": true}`: a person lives in the body, in real time. Not the default: Claude over MCP,
and whoever wants to see what a model sees, take the slow seat (§2.7). It is the policy's, so
`PUT /brains/{name}/policy` turns it on and off alive. While it is in place it stands instead
of the loop's thoughts (§3, 4–7); the gate, repeats and labels are as ever.

- **A turn is always held**: a standing turn (seat CONTRACT §1.1), there from the start, with
  nothing perceived, and at once after an answer. It is asked for anew, whole, when something is
  perceived, and when an act begins or ends; the seat puts each request in the place of the last.
  Framed anew rather than added to, and replaced by the seat rather than withdrawn by the brain,
  for the reasons told there: every turn is whole, and no answer falls between two.
- **What is perceived** is in the turn some 150 ms after it reaches the brain, with what came
  beside it: `settle`, `max_wait`, an open start-of-input, a quiet channel (`tick`) and urgency
  hold nothing back. Nothing is let go: no lifetime (`keep`) and no `buffer_max`. Each percept
  is one message, its line (§2.3) written once, in the order it came.
- **Memory** gets each as it comes, whether anybody answers or not, beside the turn and not
  before it: threads down, the turn goes on, and what was not written is written in its order
  when threads is back. An entry whose write was not answered is looked for before it is written
  again. So whoever takes the policy over recalls it all, and what the person had before them is
  not told to the next one as new. What had not been taken yet when the policy changed is.
- **What a turn holds**: the system prompt, then the recall window (`recall`, `recall_low`),
  from the process's own copy of it, and whatever no turn has shown yet, however much. Pictures
  go with a percept when it is first shown, and while nobody has answered since, the last four.
- **What the hands hold** is its last message, as a model's (§2.3). When it changes
  (`body.hands-changed` on a stream the brain reads) the turn is asked for anew some 150 ms later,
  with nothing perceived. A body that does not answer in 2 s: the last telling stands. The tools
  of a thing just taken up come when it answers its body, which may be after that turn: they are
  in the next.
- **Ids**: `realtime.ids` names each message: `""` the system prompt; a percept, a thought and an
  act by an id that memory keeps (the note beside the line, `id`; made of the event's `ce_source`
  and `ce_id` for a percept), a call and its answer by the same; an entry from before by its
  `seq`. The same in every turn, of a brain made anew too. What the hands hold is `hands-<ms>`, of
  the moment it last changed: another id with each change.
- **Acts**: an answer is done as a model's (§2.5), one at a time in the order they were given;
  the turn is held meanwhile, and another may be given at any moment. The call is remembered as
  it begins, its answer when it is over, what was perceived in between between them. A call
  still being done stands in the turn with no answer after it, which no model is ever sent; one
  that waits is in the turn once it begins. `acts_in_row` has nothing to do here. An input at
  `interrupt` (§3.1) stops the act being done; it holds and withdraws no turn.
- **The policy changed** or the brain let go: the turn is withdrawn (counted `withdrawn` for a
  change). What was answered before a change is still done; then the next policy thinks.
- **A quiet room** asks for nothing and writes nothing. A turn is asked for anew only as it
  grows old, at nine tenths of the policy's `timeout`. A door that fails is asked again after 1 s,
  then 2, 4… 10 s at most (`model_errors`), and what is perceived meanwhile is remembered.
- **What it costs**: a request per thing perceived, each with the whole window (and pictures).
  It goes to a seat and not to a model: bytes on the network and in the page, no tokens.
- **Told**: `turns` counts those framed (§2.6); a thought's log line has `realtime: true`; so has
  its `brain.thought`, published when its act is over: `percepts` and `started_by` are what was
  perceived since the last answer (the first 64 named), and there is no `model_ms`, `moments`,
  `thread` or `entries`.

## 3. The loop

1. **Gate.** Per channel, open (default) or closed (`BRAIN_GATE`). A closed channel's
   events — starts too — are dropped before the buffer and counted. What is let in takes
   the attention its channel is set to (§3.1).
2. **Repeats.** What is there and has not changed is not new. An event tells one of two
   things, and its sender says which: an **occurrence**, what happened — the default — or,
   with `data.is_state: true` (the boolean; anything else is as absent), a **state**, what
   is there: a room looked around, a thing lying in it, what a screen shows. The brain
   keeps, per channel and source (`data.source`), the last state told: its `text`, `read`,
   frame `sha256`, and `data.visit`, its sender's mark of the visit it is told on (absent
   equals absent). A state equal to it — times, ids and `request_id` aside — is a
   **repeat**: not buffered, it does not tick, it is not remembered; counted (`repeats`).

   A repeat is one **to who still has it** (UNIT-282): the telling waits in a buffer, is in the
   thought in flight, or its entry is in the recall of the request to be made (§2.3; what the
   thought in flight is about to write is counted in). Out of the recall the same state is
   told again when it comes, thought about and remembered as any (counted `told_again`): one
   who has sat in a kitchen for an hour and looks around sees a kitchen. So it is too for a
   state let go before any thought took it (no policy, `expired`, `overflow`): nobody was
   told. The brain asks for nothing by itself: space sends a room on a look around, and
   without one the mind goes on not knowing. **No loop**: told again, a state is in the recall
   again; and it is not told again twice with nothing else perceived between, so a look
   around each turn ends in a room larger than the recall too. With `recall` 0 nothing is
   before the mind, and a state is told again once anything else was perceived.

   **A visit** is what keeps a repeat from hiding a return: space marks a state anew when the brain's body came into the
   place again, or what is seen did (space CONTRACT §3), so a room one comes back to an hour
   later, or a friend who went out and came back in the same coat, is new though nothing in
   it changed; looking around on the same visit is not. A state that differs becomes the last; an
   occurrence between two changes nothing. An occurrence is **never** a repeat, named
   source or not: a drum beaten twice is two, a clock that says "3 seconds since they
   stopped" after each pause is heard each time. A state with **no source** has nobody to
   be compared with, and is new each time. So a look around an unchanged room sees the
   whole room (space sends it all, each record a state) and makes no tick; only what
   changed, or is no longer recalled, is thought about — a look around each turn has nothing to feed on, and no cap
   on self-caused ticks is needed. Nothing says "nothing new" to the model now. What was
   last is kept in the process only: after a restart (or a brain made anew) the first
   sighting of each source is new again; seeding it from recall is not needed now.
3. **Buffers** (sensory memory). One per channel, ordered by `started_at`. A percept lives
   `BRAIN_KEEP` for its channel, measured on **that channel's own clock**: the latest
   `ended_at` it has reported. When a newer percept of the channel ends more than the
   lifetime after an older one ended, the older is dropped and counted (`expired`). Aged on
   the channel's clock, not the brain's, because a sense's words may come seconds after
   what they tell of (a vision model's latency); a backlog read after a restart keeps only
   each channel's last lifetime. At most `BRAIN_BUFFER_MAX` per channel, the oldest pushed
   out (`overflow`).
4. **Tick.** One thought at a time. A channel **starts** thoughts (`yes`, the default) or
   does not (`no`, `BRAIN_TICK`). A tick fires when nothing is being thought and percepts of
   a channel that starts thoughts wait, and either
   - a recognition of such a channel came since the last tick, no start-of-input of such a
     channel is open, and `BRAIN_SETTLE` has passed since the last event of such a channel; or
   - the oldest waiting percept of such a channel came `BRAIN_MAX_WAIT` ago (an open start
     then holds nothing; a start whose recognition never comes is forgotten after
     `BRAIN_MAX_WAIT`).

   Settle and max wait run on the brain's clock: they are about when it may think, not about
   when things happened. While a thought is made, percepts accumulate. The tick takes
   everything buffered, of every channel, ordered by perception time.

   **A channel that does not start thoughts** (`hearing:no`) is perceived as any — gated,
   repeats dropped, buffered with its lifetime and cap — and its percepts go with the next
   thought, whatever starts it; they never start one: neither settle nor max wait fires for
   them alone, its events do not delay settle, and its open start-of-input holds nothing. A
   **cue** is no special event: an ordinary percept on a channel that does start thoughts —
   a supervisor's stream of its own added to the brain's senses, its line telling the model
   why now. Cues that come while a thought is made accumulate for the next one, as any
   percept. To hold a quiet channel for minutes between thoughts, give it a long lifetime
   and a larger cap (`keep: "4s,hearing:5m"`, `buffer_max: 256`): its percepts stay in
   perception order with their times and reach the model in the thought's new moments. A
   brain let go with no thought leaves them unthought, as ever; nothing is written to
   memory without a thought. A policy change and `reframe` give back and carry them as any
   percept (§2.7).
5. **Moments.** A percept joins the moment before it when it starts within `BRAIN_BIND` of
   that moment's end (overlapping is within) and the moment holds another channel than its
   own: the senses' reports of one moment bind; two utterances alone are two moments.
6. **No policy** — a tick with nobody to answer lets the percepts it took go: no thought,
   nothing remembered, counted (`unthought`). The world does not wait for a player; what
   happened meanwhile is learned later, from carriers or from others.
7. **Thought** — §2.3; with a body, its one act (§2.5); then the log (§2.6), memory
   (§2.4) and its passport (§2.8). With `acts_in_row` over 1 the act's answer may start the
   next one (§2.5). The tick is not free again until the act is answered (or cancelled, §3.1): one thought and one act
   at a time, turn by turn. A policy change withdraws a thought still waiting for its
   answer, its percepts given back (§2.7).

### 3.1 Attention

Nobody is deaf: every channel is perceived and buffered as above. Attention says only
**when** an input gets thought about while a thought or an act is in flight — at once,
or with the next thought. It is a setting of the brain per channel and input type
(`BRAIN_ATTENTION`, a spec's `attention`), set by the application: a sense reports facts
and does not know what matters to this mind.

**Levels.** `<channel>[.<input_type>]:<level>`, e.g. `hearing.speech:reframe,
door:interrupt`. The most specific key wins: `hearing.speech` over `hearing`. Every channel
not named is at `next`, or at `reframe` under a policy that reframes (`reframe: true`,
§2.7). Lines a sense reports on its own beat — `input_type` `level`, `quality`, `tones` —
take a level only from their own key (`hearing.level:reframe`), never from their channel's
or the policy's: a phone call would be held every second.

- `next` (the default): what comes while a thought or an act is in flight waits for the
  next thought, as §3 says.
- `reframe`: an **onset** holds the thought in flight (below). An act in flight is not
  touched.
- `interrupt`: an onset holds a thought in flight as `reframe` does; an **act** in flight
  is cancelled at once, no judge (§2.5), and the tick is free for what came.

**An onset** is a `*.start-of-input` whose channel and `input_type` are at `reframe` or
`interrupt`; for a percept that comes with no start (a one-shot: sight's scene, a body's
act, a `door` event), its recognition, which is at once its end. A start still open when a
thought starts (max wait fired past it, §3) holds that thought from its start.

**Under a policy that streams** (§2.3) the thought is acting from its first word handed to
the body, not from when its answer is in: an onset before that holds it as below (the first
word waits for the judge; withdrawn, the stream is cancelled and nothing of it is said);
after it, the act is in flight, and what was said is not taken back — the body's
`barge_in` cuts the phrase, and the next thought sees `(while you were saying "…", cut
after "…")` (§2.3).

**A hold.** While a thought is in flight — the model asked, or its answer in and not yet
acted — an onset holds it: the model call goes on, and an answer that comes is kept, not
acted (counted `held`; logged `msg: "thought held: …"`). When every input open at
`reframe` or `interrupt` has ended — its `recognition-complete` by `request_id`, or its
start forgotten after `BRAIN_MAX_WAIT` — the **judge** looks at each input that ended while
the thought was held:

- a **backchannel** iff it lasted (`ended_at` − `started_at`) no longer than the spec's
  `backchannel.max`, has no more than `words` words, every word — lower-cased, its
  punctuation stripped — is in the list for its recognition's `language` (`ru-RU` is
  `ru`) or in `"*"`, and its text has no `?`. With no list nothing is one; a recognition
  with no words (keys, a told line) is not one;
- a start forgotten with nothing heard is a turn: what was said is not known, and it is
  not acted over;
- a recognition with nothing to tell (empty, §2.1) or a repeat (§3) ends its input and is
  not judged: nobody said anything.

**All backchannels** (or nothing judged): **released** — the kept answer is acted, or the
thought goes on unheld (counted `released`, each backchannel `backchannels`; logged
`msg: "thought released: …"`). The percepts stay buffered for the next thought, as any.
**Any turn**: the thought is **withdrawn** as a reframe (§2.7): counted `reframed`,
`brain.no-thought` with reason `reframed`, its percepts carried, the next thought framed at
once with the old and the new — once no open start holds the tick. The time held is the
thought's `held_ms` (§2.6, §2.8).

The judge is one function: an input, and what the brain is doing (thinking; holding an
answer, with what it is about to say) → a backchannel or a turn. Two thresholds and a list
today; it is the place where a fast judge by expectation (System 1) goes later.

**A seat** (`seat: true`, §2.7) takes no `reframe`: at a seat `reframe` is `next`, and
`interrupt` cancels acts and never holds a turn under a person's fingers.

**Voice on a body's ear.** The body's `barge_in` (body CONTRACT) owns cutting our phrase
when their voice comes: it sits at the media, with hearing's onset as its threshold, and
needs no round trip through the brain. For a phone the recommended setting is
`hearing.speech:reframe` with the body's `barge_in`; `interrupt` is for what is not a voice
on the ear (`door:interrupt`) and for a body without `barge_in`. Set both on speech and
nothing is cut twice: one phrase gets one speak-complete, and the brain's cancel of a call
the body already answered is nothing.

### 3.2 Urgency

`tick` and `attention` are settings of a channel. An event may say more: **`data.urgency`**,
how soon it calls for a reaction — not how loud or bright it is. The sender claims it,
because the sender knows a siren from a rustle and "a mailbox" from "a wrong number"; one
source may send at any urgency. A word, on a `*.start-of-input` or a
`*.recognition-complete`:

| `urgency` | nothing in flight | a thought in flight | an act in flight |
|---|---|---|---|
| `low` | waits, starts no thought | waits | waits |
| `normal`, or absent | as `tick` and `attention` say | same | same |
| `high` | starts a thought | starts it over | waits |
| `critical` | starts a thought | starts it over | cancels it |

*Waits* is: goes with the next thought, whatever starts it. *Starts it over* is a turn at
`reframe` (§3.1): the thought withdrawn, framed anew with the old percepts and the new.
A word that is none of these, or no string, is as absent.

- **Against the channel's setting.** `low` puts `tick` and `attention` aside: it holds,
  settles and starts nothing. `high` and `critical` start a thought on a channel at
  `tick: no`, and take at least `reframe` and `interrupt`; a channel set higher
  (`door:interrupt`) keeps its own under `high`.
- **While somebody is still speaking** (an open start-of-input): `high` waits for it to
  end, or for `BRAIN_MAX_WAIT`, as any percept that starts thoughts; with a thought in
  flight, that thought is held and withdrawn at the end. `critical` waits for neither the
  phrase nor `BRAIN_SETTLE`: a thought is framed at once from what is there, and one in
  flight is withdrawn at once (logged `msg: "thought overtaken: …"`, counted `reframed`).
  Inputs already open when that thought starts do not hold it, neither while they are open
  nor by their end: they go with the next thought. An onset after its start holds it as
  any, and so does the end of an open input that is itself recognised at `high` or
  `critical`.
- **The judge.** A percept at `high` or `critical` is a turn, whatever its words.
- **A start and its recognition.** A start takes its own urgency, or its channel's
  setting. The recognition may raise it and does not lower it: one that names none keeps
  its start's; `low` after a start that named none is `normal`.
- **At a seat** (§2.7): `high` waits for the next thought when a turn is open; `critical`
  stops an act and never touches the turn.

Urgency is never told to the model; the percept's log line has it (`urgency`). A body's
acts (`body.act-complete`) carry none. What is urgent to this mind and its sender cannot
know (its own name in others' talk, a noise it did not expect) is not here: that is for the
judge (§3.1).

Bounded everywhere: buffers by lifetime and count, one thought in flight, recall by count,
the read from Redis by a channel of 64 events (a brain behind slows its reading; no queue
grows).

## 4. Config

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | where the senses' streams are | — (required) |
| `BRAIN_SENSES` | the streams to read, comma-separated; set, a brain is made from the env at start | — (no brain from the env: only what is PUT) |
| `BRAIN_NAME` | the env's brain's name on `/brains` | `self` |
| `BRAIN_GROUP` | the env's brain's consumer group | `brain` |
| `BRAIN_GATE` | `channel:open\|closed`, comma-separated | every channel open |
| `BRAIN_TICK` | `channel:yes\|no`, comma-separated: whether a channel's percepts start a thought (§3) | every channel `yes` |
| `BRAIN_ATTENTION` | `channel[.input_type]:next\|reframe\|interrupt`, comma-separated (§3.1) | every channel `next` (`reframe` under `BRAIN_REFRAME`) |
| `BRAIN_BACKCHANNEL` | JSON, a spec's `backchannel`: `{"max": "700ms", "words": 2, "list": {"ru": ["угу", "ага"]}}` (§3.1) | no list: nothing is a backchannel |
| `BRAIN_KEEP` | `channel:duration`, and a bare duration for every channel not named | `4s` |
| `BRAIN_BUFFER_MAX` | percepts per channel at most | `32` |
| `BRAIN_SETTLE` | quiet after the last event before a tick | `500ms` |
| `BRAIN_MAX_WAIT` | the longest a percept waits for a tick | `3s` |
| `BRAIN_BIND` | how close in perception time two channels are one moment | `200ms` |
| `BRAIN_RECALL` | entries read back as context, 0–1000 | `20` |
| `BRAIN_RECALL_LOW` | what a cut leaves of them, the window standing still between cuts (§2.3); `0`: it slides | `0` |
| `BRAIN_PROMPT_FILE` | the system prompt | the unit's `prompt.txt` |
| `BRAIN_TIMEZONE` | the zone percepts are written in, an IANA name (§2.3); a `form` comes by a spec only | UTC |
| `BRAIN_THREAD` | the memory thread's id | found or opened (§2.4) |
| `BRAIN_SUBJECT` | the brain's subject id | derived: uuid v5 (URL namespace) of `urn:units:brain:self` |
| `BRAIN_SENDERS` | `channel:subject-id`, comma-separated | derived per channel: uuid v5 of `urn:units:brain:channel:<channel>` |
| `BRAIN_MODEL_TIMEOUT` | how long one thought may take, for a policy that names no timeout | `60s` |
| `BRAIN_STREAM_RETENTION` | how long a brain let go through `DELETE` keeps its own stream (§2.7); `0` for ever | `24h` |
| `BRAIN_BODY` | the body's MCP, e.g. `http://body_a:8080/mcp` | — (no body: it only thinks) |
| `BRAIN_ACT_TIMEOUT` | how long one act may take | `90s` |
| `BRAIN_ACTS_IN_ROW` | how many acts with nothing new perceived in between (§2.5); over 1, an act's answer starts the next thought | `1` |
| `MODEL_URL` | an OpenAI-shaped chat base | `http://litellm:4000/v1` |
| `MODEL` | OpenAI's `model`: the router's group, or the engine's name | `brain` |
| `MODEL_KEY` | its bearer; empty for an engine | — |
| `BRAIN_MODEL_IMAGES` | `true` / `false`: whether the env's model takes pictures (§2.3) | — (asked of the router; unknown is `false`) |
| `BRAIN_REFRAME` | `true`: every channel not named in `BRAIN_ATTENTION` is at `reframe` (§2.7, §3.1) | `false` |
| `BRAIN_SEAT` | `true`: the env's policy is a person at a seat: no `reframe`, `interrupt` stops acts only (§2.7) | `false` |
| `BRAIN_REALTIME` | `true`: that person lives there in real time (§2.9; says `BRAIN_SEAT` too) | `false` |
| `BRAIN_MODEL_STREAM` | `true`: the env's policy streams, `speak_aloud`'s text handed to the body as it is written (§2.3); never at a seat | `false` |
| `THREADS_URL` | threads' base | `http://threads:8085` |
| `ARTIFACT_URL` | artifact_store's base | `http://artifact_store:8094` |
| `PORT` | `/brains`, `GET /health` | `8080` |

`THREADS_URL`, `ARTIFACT_URL`, `BRAIN_PROMPT_FILE`, `BRAIN_MODEL_TIMEOUT` and
`BRAIN_STREAM_RETENTION` are the host's, for every brain; the rest make the env's brain only.

A malformed value stops the start: a brain running on a knob it did not read is worse than
one that did not start.

## 5. Open

- **Several acts in one turn**, or a result read by the model before its turn ends — not
  now, on purpose: one turn, one act. Several steps are several turns, within a bound (§2.5).
- **System 1**: a fast judge by expectation in the judge's place (§3.1) — what is expected
  while the brain speaks, and whether to drop it and go on or call the policy.
- **Recall of pictures** — recalled frames come back as words only.
- **A sense's own subject** from `subjects` rather than config or a derived id.
- **Several consumers** of one group (a brain scaled out) — one consumer now, since one
  thought at a time is the point.
