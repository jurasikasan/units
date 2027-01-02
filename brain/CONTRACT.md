# brain — contract

Perceives through the senses' events, thinks one thought at a time through a policy (a model, or
a person at a seat), does at most one act a thought. One process carries many brains (§2.7).

```
 senses, body ──streams──▶ gate ▶ buffers ▶ tick ▶ policy ──act──▶ body (MCP)
                                                     └──▶ memory (threads), log, brain_<name>_events
```

## 1. Two times

A percept has its **perception time**, the event's `started_at`–`ended_at` by the sense's clock:
buffers age by it, the model is told it, memory keeps it as `occurred`. **Transport time**
(`ce_time`) is only logged.

## 2. Walls

### 2.1 In: the senses' events

Redis streams (a spec's `senses`, or its body's stream), in the envelope of
[`contracts/events.md`](../contracts/events.md), read by the group `brain_<name>`, one process at a
time. A new group begins at the stream's end. An event is acknowledged when dropped, or once its
thought is answered, before the act: after a restart or a kill what was not yet thought about comes
again, unless trimmed off its stream, and nothing is answered twice. Who spoke (§2.5) is
acknowledged when answered.
The **channel** is the last segment of `ce_source`.

| `ce_type` | Read of `data` | What it is |
|---|---|---|
| `*.start-of-input` | `request_id`, `input_type`, `source`, `urgency` | something begins: holds the tick (§3) until its recognition |
| `*.recognition-complete` | `started_at` (required), `ended_at`, `request_id`, `text`, `read`, `input_type`, `language`, `completion_cause`, `source`, `urgency` (§3.2), `is_state`, `visit` (§3), `frame`; with neither words nor frame, its scalar fields (§2.3) | a percept |
| `*.current-state` | nothing | what is so now has changed: a realtime turn is made anew (§2.9); else ignored |
| `body.act-complete` | `tool`, `args`, `is_error`, `error`, `started_at`, `ended_at` | somebody else drove the body: a percept of the channel `body`, `did <tool> <args>`, `(failed: <error>)` after a failed one. The brain's own acts, known by `ce_traceparent`, are passed over |
| `body.fell-asleep` | nothing | §2.5 |

Others are ignored. Dropped: one without `ce_type`, `ce_source`, `ce_id` or a required field
(`malformed`); one of the last 4096 again, by `ce_source` and `ce_id` (`duplicates`). A recognition
with nothing to tell only ends its start (`empty`).

`frame` is sight's reference (sight CONTRACT §3): `sha256` and `content_type` are used.

### 2.2 Frames: artifact_store

`GET {ARTIFACT_URL}/v1/_sha256/{sha256}`, at most 16 MiB; else `(the frame of this could not be
fetched)`.

### 2.3 Out: the model

`POST {model_url}/chat/completions`, OpenAI's, `Authorization: Bearer {key}` when there is one. No
retries, no `tool_choice`, no `parallel_tool_calls`. The messages, in order:

1. `system`: the spec's `self`, a blank line, then its `prompt` (the host's when it has none).
2. **Recall**: the last `recall` entries of memory (§2.4), in words, recalled frames too: the
   brain's own as `assistant`, others' as `user`. An act is an `assistant` message with its
   `tool_calls` and a `tool` message with the answer; a call never answered is said in words, an
   answer whose call was cut off left out. It begins with the nearest percept after the cut, at most
   half of what is left dropped; else with `user`'s `(you do not remember what was before this)`. A
   realtime turn may begin with an act.
3. **The new moments** (§3): a `user` message each, a `text` part per percept and an `image_url`
   part, a `data:` URL, per frame. With `tell_missed`, when percepts were let go unthought since the
   last answer, first `(12 things happened before this that you were not conscious of)`, not
   remembered.
4. **What is so now**: a `user` message for each sense of the body that says something (body
   CONTRACT §2.3, `body://now`), its words as given, never remembered; but a closed channel's, or
   when the body does not answer in 2 s.

And `tools`: the body's, as it lists them at this moment.

**`recall_low`**, for a provider's prefix cache: the recall's start stands still until it would
hold more than `recall` entries, then leaves `recall_low`, or fewer (above).

**Pictures** go only to a model that takes them: as the policy's `images` says, else the router's
`GET {model_url}/model/info` (LiteLLM's), where every deployment of `model` must have
`supports_vision: true`. Unknown is no. Else a percept with no words ends with `(a picture you
cannot see)`.

**A percept's line** is `[HH:MM:SS.mmm channel, sender] what`, without `, sender` when the event
names no `source`. `what` is `text`, quoted when `input_type` is `speech`; then `read: "…"`; with
neither, what is told below, else `(no words)` or `(no words: <completion_cause>)`.

**The sender** is a label of the event's `source`, the same on every channel for the brain's life
and while it is recalled:

- a name with colons goes by its last segment, `urn:zone:tavern:bard:` is `bard`, another such
  `bard 2`;
- a source with no colon (an SSRC) is `voice 1`, `voice 2`… for speech, `source 1`… for anything
  else, numbered on from the highest recalled.

**With no words**, `what` is `<input_type>: ` and the fields of `data`:

| `input_type` | Line | From |
|---|---|---|
| `dtmf` | `dtmf: 1234#` | `digits` |
| `tones` | `tones: busy, 3 cycles` | `tone`, `cycles` |
| `level` | `level: silence, 4.2s`; `level: -38 dBFS (peak -30)` | `finding`, the length; `level_dbfs`, `peak_dbfs` |
| `sound` | `sound: music 0.82` | `sound`, `score` |
| `quality` | `quality: lost 3/150, jitter 12 ms` | `lost`, `expected`, `jitter_ms`; `late`, `reordered`, `duplicated` when not 0; `final` |
| `voice` | nothing: it is empty | |
| any other | `smell: odour=smoke, ppm=40` | every scalar field, by key, but those §2.1 names and `frame_error`, `clock` |

**What it overlapped** goes before the line: `(while you were saying "<text>")`, with
`, cut after "<spoken>"` when it was, `(while you were doing <tool>)`, `(while you were
deciding what to do)`. The brain's clock and the sense's must agree.

**`timezone` and `form`** change how a line is written:

```json
{"time": "%a %d %b %H:%M",
 "channels": {"hearing": {"with_sender": "at {time} you hear {sender}: {what}",
                          "without_sender": "at {time} you hear: {what}"},
              "*": {"without_sender": "at {time} by {sense}: {what}"}}}
```

A channel's missing template is `*`'s, then the line above. In a template `{what}` stands once and
last, `{time}` before it; there may be `{sense}`, and `{sender}` in `with_sender`; no two
placeholders touch, no other braces or line breaks. `time` is strftime, `%L` the milliseconds, `%-d`
and its like without the zero. Anything else is refused. A `form` wants a `prompt` that explains it.

**The answer**: `content` is the thought, the first of `tool_calls` the act (§2.5). A policy that fails or
is over its `timeout` makes no act; the percepts are remembered.

**`stream: true`**: the completion is streamed, and the `text` of a first call of `speak_aloud` goes
to the body while it is written, as a phrase that grows (body CONTRACT §2.3). From its first word on
it is an act: an `interrupt` stops it, nothing withdraws it. Any other answer is acted when it is
whole. What was said before a stream failed stands, not asked again: give the router no mid-stream
fallback.

### 2.4 Memory: threads

One thread a brain: the spec's `thread`, else the newest `subject` is a member of, else one opened
with a `join`. Once an answer is in, beside its act, in order ([threads](../threads/CONTRACT.md)'s entries, `kind` `create`):

| Entry | `sender` | `content` | `occurred` |
|---|---|---|---|
| each percept | its channel's subject: `senders`, or uuid v5 (URL) of `urn:units:brain:channel:<channel>` | a `text` block, the line as it was shown; a `data` block, schema `urn:units:brain:percept:1`, `{"id", "sender", "source"}`, the brain's own note; an `image` block `{url, media_type, sha256}` for a frame | the percept's |
| the thought | the brain | `text`, the words; `tool_call` `{id, name, args}`, the act. Words that were said aloud are in the call only | of what it is about |
| the act's answer | the brain | `tool_result` `{call_id, text, is_error}` | asked to answered |

With threads down the brain thinks on; what was not written is lost (but §2.9). A brain let go in
mid-act writes all but an answer it did not get.

### 2.5 Acts: the body

The body's MCP. Without one, or its tools not listed, a thought does nothing.

- **One act a thought**: the first tool call. Arguments that are no JSON
  object are not sent: the result is `bad_arguments: …`.
- **Words with no call are said aloud** through `speak_aloud`; with no such tool, or no words,
  nothing is done. Words beside a call are not heard.
- **The answer** reaches the next thought by recall.
- Each call carries a W3C `_meta.traceparent` of its own and may take `act_timeout`. One cancelled
  (§3.1) is cancelled over MCP; its result is `cancelled`, or words (§3.3), unless the body answered
  first.

**`acts_in_row`** over 1: an act's answer starts the next thought. The row ends

- at `skip_turn`, an answer with no act, a policy that failed, an act cancelled (but §3.3) or a
  phrase cut short;
- after `acts_in_row` acts with nothing new perceived (`rows_bounded`);
- when the same call is answered the same with nothing perceived between (`rows_repeated`).

**Who spoke is answered.** When somebody's speech (no state) started a thought, and the brain has
neither spoken nor called `skip_turn` since, the last act of the row is offered these two only, and
until then an act that gives way (§3.3) is not begun, save by a person at a seat.
Such a call is refused, not remembered, and the model asked once more; a second ends the row,
`skip_turn` in place of what gives way does not. The same call answered the same brings the last act
on. A body without `speak_aloud` is exempt.

Once the brain has spoken, `speak_aloud` is not offered until a percept starts a thought. What an
act brings about (the room after `look_around`) starts a thought and does not begin the count anew.

**Asleep.** When the body falls asleep the row ends, a thought unanswered is withdrawn, what waits
is dropped (`unthought`).

### 2.6 The log

JSON lines on stdout. A program reads §2.8 and `GET /health`, its `counts`:

| Counts | Of |
|---|---|
| `read`, `ignored`, `malformed`, `duplicates`, `own_acts`, `gated`, `empty`, `repeats`, `told_again` | events, by what became of them |
| `expired`, `overflow`, `unthought` | percepts let go unthought: past `keep`, over `buffer_max`, asleep; logged too, once a minute at most |
| `thoughts`, `went_on`, `turns`, `withdrawn`, `reframed`, `held`, `released`, `backchannels` | thoughts: made, started by an act's answer, framed for a realtime seat, withdrawn by a policy change or sleep, by new percepts; holds, and inputs judged a backchannel (§3.1) |
| `acts`, `act_errors`, `interrupted`, `ignored_calls`, `skips`, `rows_bounded`, `rows_repeated` | acts |
| `model_errors`, `frame_errors`, `memory_errors`, `body_errors`, `event_errors` | what a neighbour did not do |

### 2.7 The host: `/brains`

The host keeps nothing: after a restart, what is declared again.

| Call | Answer |
|---|---|
| `PUT /brains/{name}` a spec (§4) | `201` made; `200` changed or the same |
| `PUT /brains/{name}/policy` a policy or `null` | `200` |
| `PUT /brains/{name}/timezone` a JSON string or `null` (UTC) | `200` |
| `GET /brains`, `GET /brains/{name}` (with `counts`), `GET /brains/{name}/policy` | `200` |
| `DELETE /brains/{name}` | `204` |
| `GET /health` | `{"status": "ok", "version", "brains": {"<name>": {"buffered", "counts"}}}`; the env's brain's `buffered` and `counts` at the top too |

Refusals are text: `400` `bad_spec: …` (an unknown field too), `404` `not_found: …`, `503` when Redis
does not answer. A name is 1–63 of `a-z 0-9 _ -`, a letter or digit first. A brain is answered as

```json
{"name": "alice", "subject": "0f6b…", "spec": {"…": "without policy"}, "buffered": 0,
 "policy": {"model_url": "…", "model": "brain", "images": false, "images_by": "policy | router | router: unknown"}}
```

`key` is never answered.

- A spec that differs only in `policy` or `timezone` changes those alive; any other makes the brain
  anew, as a restart does.
- **A changed policy** (its `model_url`, `model`, `key`, `timeout` or `realtime`) withdraws the
  thought in flight, its percepts back to the buffers; one whose answer is in goes on.
- With no policy what is perceived waits as during a long thought (§3), written nowhere. A policy
  set is asked about it at once, if any of it starts thoughts: whoever takes over is not blind until
  something more happens, and who spoke last is answered.
- **`DELETE`** destroys the group: a brain made again under the name does not perceive what came
  between. Its stream stays `BRAIN_STREAM_RETENTION`, its memory for good. The env's brain
  keeps its group.

**At a seat** (`seat: true`, a person answering as a model would): `reframe` is `next` and
`interrupt` stops acts only. It wants a long `timeout`, `images: true`.

### 2.8 Out: the brain's own stream

`brain_<name>_events`, some 2000 last, `ce_source` `/brains/<name>`, `ce_subject` the brain's. No
texts.

**`brain.thought`**, after memory is written:

| Field | What |
|---|---|
| `started_by` | its percepts: `{ce_id, ce_source, channel, type, fired}`; `fired` false: it came along |
| `percepts`, `moments` | how many |
| `span_start`, `span_end` | the perception time it is about |
| `model`, `model_ms` | who answered, how long |
| `usage` | `prompt_tokens`, `completion_tokens`, `total_tokens`, `cached_tokens`, as given |
| `act`, `traceparent` | the tool called, the traceparent sent, also `ce_traceparent` |
| `thread`, `entries` | where it is remembered, ids |
| `held_ms` | held for (§3.1) |
| `first_token_ms`, `first_spoken_ms` | from the tick, when it streams |
| `row`, `went_on` | with `acts_in_row` over 1: which act, and whether an answer started it |
| `realtime` | `true` at a realtime seat; `started_by` names 64 at most, `model_ms`, `moments`, `thread`, `entries` are absent |

Empty fields: absent.

**`brain.no-thought`**: `reason` (`model_error`, `withdrawn`, `reframed`), `model`, and when known
`model_ms`, `usage`, `held_ms`, `row`, `went_on`.

### 2.9 A realtime seat

`realtime: true`: a person lives in the body as it goes (seat CONTRACT §1.1), in place of §3:

- **A turn is always held**, and asked for anew, whole, 150 ms after something is perceived, what is
  so now changes, an act begins or ends, or the body, asked every second, lists other tools. The seat
  puts each in the place of the last. Settling, `tick`, `keep`, `buffer_max`, urgency, sleep and
  `acts_in_row` hold and drop nothing here; the gate and repeats do.
- **Memory** gets each percept as it comes, answered or not, late with threads down.
- **Acts** are done one at a time, in order, the turn held meanwhile; a call being done stands in it
  unanswered. An input at `interrupt` stops the act (§3.3 too).
- **`realtime.ids`** names each message, the same in every turn, for a brain made anew too: `""` the
  system prompt; one id a percept, a thought, a call with its answer; `now-<channel>-<ms>` what is so
  now, another with each change.
- Pictures are in the turn that first shows them, the last four while nobody has answered since.
- A policy changed withdraws the turn; what was answered is done. A seat that fails is asked again.

## 3. The loop

1. **Gate.** A channel `closed` in `gate` is dropped before anything else.
2. **Repeats.** An event is an *occurrence*, or with `is_state: true` a *state*: what is there. A
   state equal to the last one of its `source` on its channel (words, frame and `visit`) is dropped
   while the brain still has the telling: buffered, in the thought in flight or recalled. Out of the
   recall it is told again, though not twice with nothing else perceived between. An occurrence, and
   a state with no `source`, is always new. A sender marks a return with another `visit`.
3. **Buffers**, one a channel: a percept is dropped when `buffer_max` newer ones of its channel
   wait, or one ends more than `keep` after it. No thought, framed anew or not, has more than
   `buffer_max` of a channel.
4. **Tick.** When nothing is being thought and a percept that starts thoughts waits: once `settle` has
   passed since the last event with no start open, or `max_wait` after it came. It takes all
   buffered, by perception time. A channel at `no` in `tick` starts no thought and holds none; its
   percepts go with the next.
5. **Moments.** Percepts of different channels within `bind` of each other are one moment.
6. **Thought**, its act, memory, its event. One at a time: the next waits until the act is answered.

### 3.1 Attention

What an input does to a thought or an act in flight, by `attention`:
`<channel>[.<input_type>]:<level>`, the more specific key first.

| Level | A thought in flight | An act in flight |
|---|---|---|
| `next`, the default | goes on; the input waits for the next | goes on |
| `reframe` | is **held** | goes on |
| `interrupt` | is held | is cancelled at once |

`input_type` `level`, `quality` and `tones` take a level from a key of their own only.

**Held**: an answer that comes is not acted until every such input has ended (or its start is
`max_wait` old). If all were **backchannels** the thought goes on; otherwise it is withdrawn and
framed anew at once with the old percepts and the new. A backchannel is no longer than
`backchannel.max`, of no more than `words` words, each in the `list` of its language or `*`, with no
`?`. With no list nothing is one.

To stop our own phrase when somebody speaks use the body's `barge_in` with
`hearing.speech:reframe`; `interrupt` is for what is no voice, or a body without `barge_in`.

### 3.2 Urgency

An event may claim how soon it wants a reaction, `data.urgency`, over its channel's settings:

| `urgency` | Nothing in flight | A thought in flight | An act in flight |
|---|---|---|---|
| `low` | starts no thought, goes with the next | waits | waits |
| `normal`, absent, any other | as `tick` and `attention` say | same | same |
| `high` | starts a thought | as `reframe`, never a backchannel | as its channel's; §3.3 |
| `critical` | starts one at once, waiting for no phrase to end and no `settle` | withdraws it at once | cancels it |

A recognition may raise its start's urgency, not lower it. At a seat `high` waits for the next
thought, `critical` stops an act only.

### 3.3 Acts that give way

A tool listed with `_meta` `{"io.github.jurasikasan.units/gives-way": true}` lasts and gives way.
Whatever `attention` says, its act is cancelled by

- somebody else's speech, no state, as it begins; with a `backchannel.list`, once its words show a
  turn, or `max_wait` after it began;
- an input at `high`, what cancels any act, and its body falling asleep.

Not by what starts no thought, nor the body's own voice, `urn:body:<name>:` by its URL.

The result: `Broken off before its end: pasha began to speak.`, or `pasha spoke`, `something
urgent came from phone`, `you fell asleep`, `it took too long` (past `act_timeout`). If somebody spoke since the thought began, it is not called: `Not begun: pasha
spoke.` A row goes on from it if no words come.

## 4. Config

A spec's fields, and the variables that say the same of the one brain made at start when
`BRAIN_SENSES` is set, and of no other.

| Field | Variable | Meaning | Default |
|---|---|---|---|
| `{name}` | `BRAIN_NAME` | its name | `self` in the env |
| — | `BRAIN_GROUP` | the env's brain's group | `brain` |
| `subject` | `BRAIN_SUBJECT` | its subject id, by which memory is found | uuid v5 (URL) of `urn:units:brain:<name>` |
| `body` | `BRAIN_BODY` | the body's URL; in the env, its MCP's | none: it only thinks |
| `senses` | `BRAIN_SENSES` | streams to read; comma-separated in the env | `body_<n>_events` of a body at `…/bodies/<n>`; else required |
| `thread` | `BRAIN_THREAD` | the memory thread | found or opened |
| `self` | — | who the mind is | nothing |
| `prompt` | `BRAIN_PROMPT_FILE` | how a mind works; the file is every brain's default | `prompt.txt` |
| `timezone` | `BRAIN_TIMEZONE` | an IANA name | UTC |
| `form` | — | how a percept is written (§2.3) | the plain line |
| `gate` | `BRAIN_GATE` | `channel:open\|closed`, comma-separated | open |
| `tick` | `BRAIN_TICK` | `channel:yes\|no` | `yes` |
| `attention` | `BRAIN_ATTENTION` | §3.1 | `next` |
| `backchannel` | `BRAIN_BACKCHANNEL` | `{"max": "700ms", "words": 2, "list": {"ru": ["угу"], "*": ["mhm"]}}` | no list |
| `keep` | `BRAIN_KEEP` | §3; `channel:duration`, a bare one for the rest | `10m` |
| `senders` | `BRAIN_SENDERS` | `channel:subject-id` (§2.4) | derived |
| `buffer_max` | `BRAIN_BUFFER_MAX` | percepts a channel | `32` |
| `tell_missed` | `BRAIN_TELL_MISSED` | the mind is told how many were let go (§2.3) | `false` |
| `settle`, `max_wait`, `bind` | `BRAIN_SETTLE`, `BRAIN_MAX_WAIT`, `BRAIN_BIND` | §3 | `500ms`, `3s`, `200ms` |
| `recall` | `BRAIN_RECALL` | entries recalled, 0–1000 | `20` |
| `recall_low` | `BRAIN_RECALL_LOW` | §2.3; up to `recall` | `0`: the window slides |
| `act_timeout` | `BRAIN_ACT_TIMEOUT` | one act at most | `90s` |
| `acts_in_row` | `BRAIN_ACTS_IN_ROW` | §2.5; over 1 wants `recall` (and `recall_low`, when set) of 2 | `1` |
| `policy.model_url`, `.model`, `.key` | `MODEL_URL`, `MODEL`, `MODEL_KEY` | the door | in the env `http://litellm:4000/v1`, `brain`, none; in a spec the first two are required |
| `policy.timeout` | — | one thought at most | `BRAIN_MODEL_TIMEOUT` |
| `policy.images` | `BRAIN_MODEL_IMAGES` | the model takes pictures (§2.3) | the router is asked |
| `policy.reframe` | `BRAIN_REFRAME` | a channel `attention` does not name is at `reframe` | `false` |
| `policy.stream` | `BRAIN_MODEL_STREAM` | §2.3; not at a seat | `false` |
| `policy.seat`, `.realtime` | `BRAIN_SEAT`, `BRAIN_REALTIME` | §2.7, §2.9; the second says the first too | `false` |
| `policy.acts_in_row` | — | over the spec's | the spec's |

The host's, for every brain:

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | the streams | required |
| `THREADS_URL`, `ARTIFACT_URL` | memory, frames | `http://threads:8085`, `http://artifact_store:8094` |
| `BRAIN_MODEL_TIMEOUT` | for a policy that names none | `60s` |
| `BRAIN_STREAM_RETENTION` | §2.7; `0`: for ever | `24h` |
| `PORT` | | `8080` |

A malformed value stops the start.
