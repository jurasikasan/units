# brain

The first brain (`CONTRACT.md`): it reads what the senses recognised off their Redis
streams, gates and buffers it per channel by perception time, thinks one thought at a time
through an OpenAI chat door — the frames sent as pictures to a model that takes them,
words only to one that does not (the policy says, or the router is asked) — and writes the thought to its
log and, with what it perceived, to its thread in `threads`; each thought's passport (what
started it, the model, its latency and tokens, its act's traceparent) goes on the brain's
own stream. With a body (`BRAIN_BODY`,
[`body/`](../body/)) it acts: the body's tools are offered to the model, and the first call
of each answer is done on the body — words with no call are said aloud through its
`speak_aloud` — one act per thought, its result remembered, never fed back within the
thought. A policy that streams (`stream: true`) hands `speak_aloud`'s text to the body
while the model is still writing it, as a phrase that grows: the first sentence plays
before the answer is in. Turn-based on purpose: one act a thought; with `acts_in_row` over 1
(off by default) an act's answer starts the next thought, within that bound. One process carries
many brains, made, changed and let go through `PUT /brains/{name}`; who answers a thought —
the brain's policy — is changed on its own, buffers and memory kept; a person or Claude
plays it through [`seat/`](../seat/). Its own acts carry its traceparent; an act someone
else did through its body is perceived on the channel `body` and remembered as the body's.

**Several steps at one go**: `"acts_in_row": 4` in a brain's spec (`BRAIN_ACTS_IN_ROW=4` for
the env's) lets it read a chat and then answer it, or promise aloud and then set the alarm.
`acts_in_row` in the policy goes over the spec's and changes alive: `1` for a person at a
seat, who then keeps their mouth after each phrase. A small number is right for a weak model, which seldom stops by itself: it is the most acts,
and calls, for one thing perceived; the same act answered the same ends the row sooner. Who spoke is not left without an answer: until
it has spoken or skipped its turn, the last act of the row can be nothing else, so 3 or 4 leaves a
weak model room to look first. Each act gone on from is one call more, a spoken reply
too when the body has other tools; a row takes two entries of `recall` an act. Whoever writes the prompt may say
that after an act its answer comes, and `skip_turn` is for being done.

**A body that sleeps** (body CONTRACT §2.10) is left asleep: on `body.fell-asleep` the row ends and
what waited for a thought is dropped, or the next one, offered `wake_up` alone, would wake at once.
What wakes it starts a thought as any percept. A realtime seat keeps its turn, with `wake_up` in it.

**Nobody plays it** (the policy is `null`): the last 32 percepts of each channel, of 10 minutes,
wait for whoever takes over and start their first thought; the older are counted (`overflow`,
`expired` in `/health`). `"tell_missed": true` tells the mind in a line how many it was not conscious
of. It is off until it is known to do a mind good.

**A long recall, cheaply**: `"recall": 200, "recall_low": 100` keeps each request beginning as
the last one did for a hundred entries, then cuts once; `cached_tokens` beside `prompt_tokens`
in the thought's log line says whether the provider's cache holds. An act is two entries.
A cut may leave a few fewer: a recall begins with a percept, as Gemini refuses a history that
begins with a call.

What it promises, and exactly what crosses its walls, is `CONTRACT.md`; this file is for
working inside it.

- `percept.go` — a stream entry read as an event: the envelope's `ce_*`, the
  `*.start-of-input` / `*.recognition-complete` suffixes, the `frame` reference. The only
  place that reads a sense's data, with `told.go`: a recognition with no words (keys, a
  tone, a silence, a level, a sound, quality) told in a line from its `input_type` and
  scalar fields.
- `buffer.go` — the buffers (a cap a channel, and a term on the channel's own clock), `Bind` into
  moments, the counts. They guard a mind against a flood when it comes back to what went on without
  it: a long thought, or nobody playing it (`tail_test.go`).
- `mind.go` — the loop: gate, repeats (`repeats.go`: a state equal to the last its source told is
  dropped while the mind still has that telling before it, told again once it is out of the recall; an occurrence never is), buffers, tick (settle, max wait, one thought in flight; a quiet channel,
  `BRAIN_TICK` `no`, never starts one), the
  request, the one act, the log, memory and recall (an act as a tool call and its tool
  message); `overlap`, what a percept overlapped of the last act or thought, told before
  its line (`overlap_test.go`); a sender's label (`Sources`: a named sender by its
  name, a second of that name as `sign 2`, an SSRC as `voice N`, one label per source across channels, in `percept.go`),
  noted in memory beside the line (`noteOf`, `sendersOf`); `SetZone`; `SetPolicy`, which
  withdraws the thought in flight and gives its percepts back to the buffers; a reframe,
  which withdraws it and carries its percepts into the next (`policy_test.go`); `onset`
  and `judge`, attention's part of the loop.
- `form.go` — a percept in words: `Line`, in the brain's zone and its form (a spec's
  `timezone` and `form`; none: `[21:00:12.500 hearing, bard] …` in UTC), a form's rules
  (`BuildForm`), and `StripStamps`, which takes a line's head off a thought that copied it.
  strftime is `ncruces/go-strftime`'s; `directives` is what is taken of it, each with the
  pattern of what it writes (`form_test.go` holds the two together).
- `attention.go` — attention per channel and input type (`BRAIN_ATTENTION`: next,
  reframe, interrupt; a policy's `reframe` and `seat`), the judge that tells a backchannel
  from a turn (`BRAIN_BACKCHANNEL`; the seam where System 1 goes), and the hold between the
  loop and the thought in flight: an answer kept until judged, an act cancelled at
  interrupt (`attention_test.go`, with a fake body that sees MCP's cancel).
- `urgency.go` — an event's own urgency (`data.urgency`) over its channel's tick and
  attention: what a start and its recognition make together, what starts a thought, and
  `critical`, which overtakes the thought in flight and passes the phrases open before it
  (`urgency_test.go`: each row of CONTRACT §3.2's table, one channel, one source).
- `row.go` — acts in a row (`BRAIN_ACTS_IN_ROW`, CONTRACT §2.5): whether an act's answer
  starts the next thought, the bound, the same act done again, what begins the count anew (`begins`,
  and `brings`: what an act may have brought about, by what a percept is and who tells it), the
  mouth withheld once it has spoken (`row_test.go`).
- `sleep.go` — the body fell asleep: what ends with it (CONTRACT §2.5, `sleep_test.go`).
- `giveway.go` — acts that last and give way (CONTRACT §3.3, `giveway_test.go`): what breaks one
  off, when speech that may be a backchannel does, and the words memory keeps of it. The tool says it
  in its `_meta`; `body.go` reads it from the listing. That none begins while who spoke waits for an
  answer is `row.go`'s `answersFirst`.
- `realtime.go` — a realtime seat (UNIT-165, CONTRACT §2.9), which stands instead of the loop's
  thoughts while the policy is one: the loop hands it percepts through a `passage`, `seated`
  holds the standing turn and does the acts, its `scribe` writes to memory beside it
  (`realtime_test.go`, with a door that holds the latest request as seat does).
- `body.go` — the body (MCP through the official Go SDK): its tools as openai-go function
  tools, one call, its answer in words; `ActWith` adds to a call's `_meta` (a phrase's id).
- `now.go` — what the body's senses say is so now: read of the body before each thought, told
  as the request's last messages, remembered nowhere (`now_test.go`).
- `streamed.go` — a thought under a policy that streams (UNIT-243): the chunks watched as
  they come, the first call's `speak_aloud` text handed to the body as a phrase that grows
  (pieces with `more`, the close, a `stop` on interrupt), the thought acting from its first
  word handed on; `argscan.go`, the small reader that gives a call's top-level `text` from
  its arguments as they are written (`argscan_test.go`: every cut of every input reads as
  a JSON decoder does). `streamed_test.go`: a fake door that streams a script, a fake body
  that takes a phrase in pieces — the eight cases of CONTRACT §2.3.
- `doors.go` — the model (`POST /chat/completions`, through openai-go, whole or streamed —
  `ThinkStream`, which also reads a door that answers a stream request whole; `Vision`, LiteLLM's
  `GET /model/info`: does every deployment of the group take pictures) and artifact_store (`GET
  /v1/_sha256/{hex}`); `memory.go` — threads (find or open the thread, recall, append), and
  `Window`, which entries are recalled (`window_test.go`) and where they begin (`begins_test.go`:
  a cut at every entry).
- `streams.go` — the consumer group: the unacknowledged first, then new entries. `ledger.go` — what
  is done with, acknowledged: a percept that waits, or whose thought is in flight, stays pending on
  its stream, so the buffers outlive the process with nothing kept beside them. It is acknowledged
  before the act, as an act done twice is worse than one cut short; its entries in memory are
  written beside the act (`journal`, in `memory.go`). Who spoke stays pending until answered
  (`row.owes`), and is known when read again by the `id` in memory's note (`inMemory`).
  `restart_test.go` kills a brain that is a process of its own, at each of these points, and lets one
  go in the middle of an act: `perform` (`mind.go`) outlives the brain by `lastDeed`, so memory has
  the act's outcome.
- `events.go` — the brain's own stream, `brain_<name>_events`: `brain.thought` and
  `brain.no-thought`, a thought's passport and never its texts (`events_test.go`).
- `host.go` — the host: a spec read into a brain (`Build`), `ResolveImages` (once per
  policy that does not say), `Put` (a policy changed alone,
  a brain made anew on another spec), `Delete` (its groups destroyed, its own stream given
  `BRAIN_STREAM_RETENTION`; the env's brain keeps both), the `/brains` API and `GET /health`.
- `config.go` — `BRAIN_GATE`, `BRAIN_TICK`, `BRAIN_KEEP`, `BRAIN_SENDERS` and the defaults;
  `cmd/brain` reads the environment, makes the env's brain through the host when
  `BRAIN_SENSES` is set, fails on a malformed value.
- `prompt.txt` — the default system prompt, embedded.

Tests: the model, threads and artifact_store are fakes (`httptest`) answering only the
routes the contract names (`mind_test.go`); the body is a fake MCP server built with the
SDK and the model answers with tool calls (`body_test.go`); the streams run against a real Redis
(`streams_test.go`, `BRAIN_TEST_REDIS_ADDR`), which `check.sh` starts in docker. The host
is tested through its HTTP API (`host_test.go`): a brain made, its policy changed and taken
away, made anew, let go; specs refused. `images_test.go` has a door shaped as LiteLLM
v1.108.0 answers `/model/info` (probed with a virtual key): a group that sees gets the
frames, a text-only one the words and no 400, unknown is no pictures, the policy's
`images` wins, the router asked once per policy. `spoken_to_test.go` plays one scene, a character
asked about what it cannot find, and with `BRAIN_TEST_MODEL_URL` and `BRAIN_TEST_MODEL` set plays it
on a real model, ten times whole and ten times from the last act of the row, and counts the answers.

```bash
bash check.sh
```

`showcase/` — the brain with Redis, threads (own Postgres), artifact_store (own Postgres
and S3) and a model door that echoes what it was given; no senses: `demo.sh` publishes
their events straight onto `hearing_events` and `sight_events`, a frame put into
artifact_store first, and checks the request the model got (an image part with the frame's
bytes — the fake model answers `/v1/model/info` as LiteLLM, its group `brain` seeing), the thread's entries with `occurred`, recall in the second request, three senders
told apart (two named, one RTP voice), the same scene seen twice dropped as a repeat (no
new thought, remembered once), the thought in the brain's log, a `brain.thought` per thought on
`brain_self_events`, and a brain made
through `PUT /brains` whose policy reframes at a slow door (`/slow` of the fake model,
holding each request as a slow model would): its thought withdrawn when new words come, the next
request carrying the old words and the new; a brain with `hearing.speech:reframe` at the
slow door: their speech beginning holds its thought, a short «угу» releases it, «Кто это?»
withdraws it and the next request carries their words, the «угу» told as said while the
first thought was made; and a brain whose hearing does not start thoughts
(`tick: "hearing:no"`): five utterances buffered and no thought, then a cue on a stream of
its own starting the thought that carries them, in perception order; let go, it leaves no
group on the streams it read and its own stream expiring in 24 hours; and a brain with a
`form` and a `timezone` of its own, its lines written so, moved to another zone alive, made
anew with a new voice numbered past those its memory names, and two bards of two towns told
as `bard` and `bard 2`, before and after it is made anew:

```bash
docker compose -f showcase/compose.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml down -v
```

Somebody living at the seat is shown on top of it, with a real seat and a scripted page: things
happening while a turn is held, acts made with nothing new, a model taking over:

```bash
docker compose -f showcase/compose.yaml -f showcase/realtime.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml -f showcase/realtime.yaml down -v
```

Acting is shown in the body's "nowhere" showcase, its second step: two bodies, a brain
behind each, a conversation of a few turns (`../body/showcase/conversation.yaml`, see
[body's README](../body/README.md)); its third step makes both bodies and both brains
through the hosts' APIs and changes a policy mid-conversation (`hosts.yaml`).
