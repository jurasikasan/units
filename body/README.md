# body

A body (`CONTRACT.md`): one subject, a socket between the world and a head. It has organs
— an ear, an eye, a mouth — each a UDP place of its own that everything passes through:
the ear and the eye relay sound, light and ready signals (SenML) to its own hearing and
sight sessions, can be closed, and give a copy of what they take to whoever taps them
(`PUT /bodies/{name}/ear/taps/{id}`, `/eye/taps/{id}`); the mouth sends what `abilities/speaking` says to every
target it is paired with, under the body's own SSRC, and under the name whoever paired it
gave (`as`, a CNAME header extension), and tells a target with an `in` the same in words: that it
began, and what was spoken. Who hears whom is not the body's:
whoever plays space pairs the mouth (`PUT /bodies/{name}/mouth/targets/{id}`) and points
sources at the organs, whose addresses `GET /body` gives with its appearance — what an observer perceives of it,
OpenAI content parts (words, pictures), carried for whoever plays space and read by nothing
here (`description`, a string, is read for one release as one text part). It
republishes its own perception — only its own — onto its stream; it offers its acts as MCP
tools to whoever drives it: `speak_aloud`, `look_around`, `pick_up`, `drop`, `give`, `go`,
`set_state`, `fall_asleep`, `wake_up` and `skip_turn`, and the tools of the things it holds — of all these, the ones its application leaves it
(the spec's `tools`, `PUT /bodies/{name}/tools`); each act is recorded on the same stream, beside the
body's own life (`body.made`, `body.let-go`, a sense attached to an organ or detached), which a head outside and
whoever plays space read over
HTTP (`GET /bodies/<name>/events`, server-sent events). It knows nothing of a head. One
process — the host — carries many bodies, made, changed and let go through
`PUT /bodies/{name}`, each under `/bodies/{name}/`; one named in the env is made at start.
What it is doing now it has in words beside its appearance, set by its head or through
`/bodies/{name}/state` (`state.go`). It sleeps (`sleep.go`): its percepts stay off its stream until
one of them, a hand, its head or its application (`/bodies/{name}/wake`) wakes it.
It picks up, drops and gives by asking space (`SPACE_URL`), and asks it what it holds: when made, at its
word (`POST /bodies/{name}/held`), after its own acts and now and then. How much fits is the host's
(`BODY_HANDS`). On a host with no space whoever runs it tells the body (`PUT /bodies/{name}/held`, `…/held/{thing}`). A held thing that is an MCP server has its tools
on the body's `/mcp` as `<thing>__<tool>`, every call its act, and what it shows (its resources,
updated) on its eye as `urn:thing:<id>:`. How it is the body tells its own sense, `senses/proprioception`,
and what its senses say is so now a head reads at `body://now`.

What it promises, and exactly what crosses its walls, is `CONTRACT.md`; this file is for
working inside it.

- `config.go` — the config, the defaults, the stream/source/group names by a body's name;
  `cmd/body` reads the environment, makes the env's body through the host, fails on a
  malformed value.
- `host.go` — the host: a spec read into a body's config, `Put` (the same spec changes
  nothing, another makes the body anew; the stream's expiry removed), `Delete` (its
  stream set to expire after `BODY_STREAM_RETENTION`), one reader for every body's sessions,
  the `/bodies` API, `/mcp` and `GET /body` for the env's body, `GET /health`.
- `body.go` — `Body`, `Self` (what `GET /bodies/{name}` answers), the counts, `live`.
- `organs.go` — the organs: the host's port pool, the ear's and the eye's relay to their
  sense's session, the mouth's fan-out under its own SSRC (`voiceState`), open/closed,
  pairing, the ready buses, the organs' events.
- `words.go` — the mouth's ready bus (UNIT-291): a phrase told in words to the targets with an
  `in`, begun by speaking's first marker, ended by its speak-complete; who was not there at the
  beginning is not told; with `BODY_SILENT_VOICE`, a phrase nobody takes the sound of is asked of
  speaking in that voice (`acts.go`, UNIT-292);
- `taps.go` — taps on the ear and the eye (UNIT-288): each with its own queues, connected
  sockets and senders, fed by the relay and the ready bus without waiting.
- `senses.go` — one session per sense, kept open: opened (never to idle out; hearing with
  the spec's `hearing` arguments, its first open made by the `PUT`, so a refusal is
  `bad_spec`), its organ
  pointed at it (`body.sense-attached`, with the session's id, which the organ's view
  carries too), reopened when it closes by itself
  (`body.sense-detached` meanwhile), or when its sense, asked every `BODY_SENSE_CHECK` at the
  session's ready input (`watch`, `check`) or answering a pack there, no longer has it (UNIT-285);
  closed on the way out.
- `acts.go` — the acts: `speak_aloud` through the mouth, `look_around`'s organs, `act`
  (and `actOn`, through a held thing) that records each on the stream — `body.act-start`
  when its turn comes, `body.act-complete` when it ends, paired by a body-made `act_id`; one given up
  before its turn is neither done nor recorded; the barge-in
  reflex (`startOfInput`): another's start-of-input while a phrase plays calls speaking's
  `barge_in_occurred`; it stays open (`talking`) until its recognition-complete
  (`endOfInput`), and `speak_aloud` begins no phrase while one is (`othersTalking`).
  With a `pause_wait` it waits for a pause instead (`pause.go`).
  A `speak_aloud` its caller cancels calls speaking's `stop` on the phrase's session
  (`stopPhrase`) and answers its `speak-complete` (`cancelled`, spoken so far); the MCP
  handler propagates the request's cancel to the call (`server.go`). A phrase whose text
  may still be coming is one path (`sayPhrase`: `begin`, when it may; `utter`, to its end):
  one call's text is a phrase already closed.
- `pause.go` — waiting for a pause (UNIT-295): a phrase called while another is speaking waits for
  their end and a pause with a random part, at most `pause_wait` (`BODY_PAUSE_WAIT`, off by default);
  one cut before a word of it went out waits again, so two who began together part; no pause in
  time is said in words (`completion_reason`).
- `voice.go` — speaking asked, while it says a phrase, whether it still has the session (UNIT-293):
  gone, the phrase is given up, with what its markers say was spoken.
- `phrase.go` — a phrase that grows (UNIT-242): `speak_aloud` calls under one
  `_meta.phrase` id are one act, opened at speaking with `more` and fed by `append`;
  pieces answered at once, the closing call once it is spoken, a stop or a cancel stops
  it, `BODY_PHRASE_IDLE` closes one left open.
- `hands.go` — what it holds and how much fits: `Put`, `Take`, `PutAll`, `Untell`, as space tells
  it; and one MCP client per thing that has one (official Go SDK), kept connected and
  asked for its tools every `BODY_THING_CHECK`; their tools mounted on the body's server
  as `<thing>__<tool>` and taken off when it falls silent or is let go; its resources
  subscribed, an updated one read and posted to the eye's ready bus as SenML. A call cancelled, or
  its thing taken away, is cancelled at the thing; its client is closed after that, waited for by nobody.
- `reach.go` — what it does with its hands itself, and its feet: `PickUp`, `Drop`, `Give`, `Go`, each
  asked of space and answered as it answers. What space tells meanwhile of the same thing is newer than its answer, and holds.
- `state.go` — what it is doing now: `SetState`, each change one `body.state-changed`; a `go` that went clears it (`reach.go`).
- `sleep.go` — sleep: `FallAsleep`, `Wake`; `reaches`, asked by the relay of every event, is what goes
  by a sleeper and what wakes it (a wake word, a held thing's picture); a hand wakes it in `Put` and
  `Take` (`hands.go`), in one telling with the thing. That it can only wake up is kept at the MCP door
  (`tools.go`) and at an act's turn (`actCore`).
- `within.go` — the body told to its own sense, whole, as SenML, with what changed by no act of its own;
  and `body://now`, what the senses say is so now, never older than the body's last change.
- `relay.go` — what the host's reader hands a body: its own sessions' events
  republished, every type (one its manifest does not name counted `unlisted`); speaking's `speak-complete` to the act waiting.
  `xadd` is every write to the body's stream (percepts, acts, its life), each trimming it to
  about `BODY_STREAM_MAXLEN` entries (`MAXLEN ~`; `0` no cap).
- `server.go` — the MCP tools (`pick_up`, `drop`, `give`, `go` among them) and `body://self`
  (official Go SDK, streamable HTTP, stateless), `GET /body`.
- `tools.go` — the filter of the acts (UNIT-255): allow and deny, kept as a middleware of the
  MCP server at `tools/list` and `tools/call`, so whatever is put on the server later is under it.
- `events.go` — `GET /bodies/<name>/events`: the body's stream as server-sent events, each
  entry a CloudEvent in JSON, from now, from an id, or after `Last-Event-ID`.
- `door.go` — an MCP client to a unit, one session kept, dropped on a failure below the tool.

Tests: hearing, sight and speaking are fakes built with the MCP SDK (`httptest`),
answering only the tools the contract names, the senses' inputs real UDP sockets and a
ready input that records what is posted; speaking's fake reports `speak-complete` on
`speech_events` as speaking does. The streams are a real Redis (`BODY_TEST_REDIS_ADDR`),
which `check.sh` starts in docker. The host is tested through its HTTP API
(`host_test.go`): bodies made, kept, made anew and let go, specs refused, two bodies on one
host, A's mouth paired with B's ear, speaking's packets coming out in B's hearing session.
Taps (`taps_test.go`): two mouths' packets at the ear's tap byte for byte and in order while
hearing gets them too; the eye's RTP, RTCP and packs; a closed organ; taps that are dead, full
or never answer, the sense losing nothing and waiting for nothing; kept over a sense opened
again, gone with a body made anew.
A sense restarted (`sense_lost_test.go`): its session found gone by asking or by a pack, opened
again, the ear's address and tap kept; `answers: false` while it is down; who was speaking on it
holds no mouth back. Speaking killed in a phrase (`voice_lost_test.go`): the act ends with what is
known to have been spoken, those told in words are told the same, the next act is said; a long
phrase, one question unanswered, or a `speak-complete` still on its way is no such end.
Hearing's arguments (`hearing_args_test.go`): passed as given on open and reopen, refused
ones a `bad_spec` that leaves nothing open, every type of the session republished.
A let-go body's stream (`retention_test.go`): readable, then expired; kept when the body
is made again; kept for ever with no retention. A capped one: written far past a small
cap, it is found bounded; with no cap it keeps every entry.
An act's start (`act_start_test.go`): a call's start before its completion, one
`act_id` and `started_at` in both, a held thing's call too; a refused call neither.
Barge-in (`barge_in_test.go`): a phrase cut by another source's start-of-input, not by the
mouth's own SSRC, once; a body without `barge_in` talks on. Not over another
(`talking_over_test.go`): a phrase asked while another's input is open is not said
(`barge-in`, `spoken` empty, nothing reaches speaking), one asked after its
recognition-complete plays, the mouth's own onset holds nothing back, a body without
`barge_in` talks on.
Waiting for a pause (`pause_test.go`): through one speaker and the next, then said whole; no pause in
time, told with who was speaking; off, as before; cancelled, its body let go, the speaker gone with
no end, everybody gone; cut before a word, said again, after a word, not; a phrase that grows; three
that begin at one moment, heard 50 ms late, all said whole.
Cancelled (`cancel_test.go`): a head cancels its `speak_aloud` mid-phrase; speaking's fake
gets `stop` on the phrase's session, the act says `cancelled` and the part spoken; a phrase
nobody cancels plays out.
A phrase that grows (`phrase_test.go`): three calls are one `speak` with `more` and
`append`s, one answer for the whole and one act; another act waits for it; a barge-in
answers the next piece at once and takes no more; one opened over another's speech says
nothing; a cancelled closing call or a `stop` stops it; one left open is closed by the body.
The filter (`tools_test.go`): what is left out is neither listed nor done nor recorded, a
thing held later included; changed on a living body, its ear's session and its hold stay; a
phrase begun is finished.
Sleep (`sleep_test.go`): talk, looks and sounds go by, its name wakes it; a gift, a theft, an alarm,
its head, its application; an act that waited its turn is not done; what its sense is told.
Acts that last (`lasting_test.go`): a call cancelled stops at the thing, with sessions and without,
and its tools stay; taken in the middle of its act, a thing ends it, and whoever takes it does not wait.
Hands (`hands_test.go`): a fake third-party MCP server (tools, subscribable text, image
and audio resources, a header it checks) held by `PUT`, its tools called through the
body's MCP, its updates arriving at sight's fake ready input as `urn:thing:phone:`, audio
and a closed eye dropped, the thing taken down and back up. What it holds (`within_test.go`):
against a fake space and a fake proprioception, its acts done and refused, a gift with no
room, a word from space while it is asking, and what its sense is told.

```bash
bash check.sh
```

`showcase/` — "nowhere": bodies A and B, each mouth paired with the other's ear by the
demo, which plays space; real hearing (silero
VAD, whisper) and speaking (piper), one of each shared by both, and Redis. `demo.sh`
plays A's head: it calls A's `speak_aloud("hello, who is there?")` over MCP and checks
that B's stream carries a `recognition-complete` with those words, A's stream the
`body.act-complete` and no recognition of its own, that `GET /body` of each shows its
appearance and its ear, and that a head outside sees the same over HTTP: B's percept and
A's act on `GET /bodies/<name>/events`. The demo also taps B's ear and gets A's voice there,
packet for packet what hearing got, and nothing while the ear is closed. Each stream starts with the body's life
(`body.made`, its ear's sense attached), and B's `look_around` is answered by the demo
playing space: what it sends to B's ear comes back as B's percept:

```bash
docker compose -f showcase/compose.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml down -v
```

The second step, `showcase/conversation.yaml` on top: a brain behind each body
(`brain/` with `BRAIN_BODY`), threads for their memories, and a scripted model
(`conversation_model.py`) that answers every thought with one tool call — its next line
through `speak_aloud`, counted from the calls it recalls, or `skip_turn`. The demo speaks
once as A; then the brains take turns — B answers, A answers, B answers, A skips — and
`conversation.sh` checks each line was heard on the other's stream, each act recorded,
what the model was offered (the body's tools, no `tool_choice`), that every request
ended with the new moment and each thought made one act, and that the acts are in the
brains' threads and came back on recall as a call and its tool message:

```bash
docker compose -f showcase/compose.yaml -f showcase/conversation.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml -f showcase/conversation.yaml down -v
```

The third step, `showcase/hosts.yaml` on top of both: the same conversation, its bodies and
brains made through the hosts' APIs — one body host, one brain host, the env's containers
left out. `hosts.sh` is the application: it `PUT`s both bodies, pairs each mouth with the
other's ear, and both brains (by the body's URL, the scripted model as
policy), speaks once as A, hands B to another model after B's first line
(`PUT /brains/b/policy`) and leaves B only its voice and `skip_turn` (`PUT /bodies/b/tools`; A was
made with its hands and `look_around` denied), checks each model was offered just those, and checks that B's next line came from B's memory under the new
policy, then lets everything go and checks the hosts carry nothing:

```bash
docker compose -f showcase/compose.yaml -f showcase/conversation.yaml -f showcase/hosts.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml -f showcase/conversation.yaml -f showcase/hosts.yaml down -v
```

The fourth step, `showcase/seat.yaml` on top of all three: B played by [`seat/`](../seat/).
After B's first line (the model's), `seat.sh` hands B's policy to the seat; it answers B's
next turn as a page would (SSE of turns, `POST` the answer — B's second line, which A
hears); then it moves B's body directly over its MCP, and B's brain, perceiving its body's
act as not its own, thinks a turn held in the seat `b`; handed to the seat `b2` meanwhile,
B withdraws that turn at once and thinks the same percept again in `b2`, a turn that an
MCP client answers (`await_turn`, `answer`).
B's memory holds the model's line, the page's, its body's act and the MCP answer:

```bash
docker compose -f showcase/compose.yaml -f showcase/conversation.yaml -f showcase/hosts.yaml -f showcase/seat.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml -f showcase/conversation.yaml -f showcase/hosts.yaml -f showcase/seat.yaml down -v
```

A thought said while the model writes it (UNIT-240), `showcase/streaming.yaml` on top of
`compose.yaml`: a body `c` with `barge_in` on A's host, a brain behind it whose policy
streams, and a scripted model (`streaming_model.py`) that writes `speak_aloud`'s text in
small fragments, slowly. `streaming.sh` speaks to it as B and checks that the answer's
first sentence sounds before the model's last chunk, that its sentences follow with no
gap beyond the voice's (the RTP clock between two speech-markers against piper's length
of the sentence before), that it is one act and one speak-complete, and that the
passport carries `first_token_ms` and `first_spoken_ms`; then B cuts in during the next
answer's second sentence: the phrase is cut, the model's stream let go before its end,
and the next thought is told `cut after`:

```bash
docker compose -f showcase/compose.yaml -f showcase/streaming.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml -f showcase/streaming.yaml down -v
```

Hands on their own, `showcase/hands.yaml` (no hearing, speaking or models): one body with
an eye and real sight, and `showcase/phone/` — a small MCP server standing in for a third
party's thing (tools `dial`, `hang_up`; a subscribable `screen://main`; it takes only
requests with its token). `hands.sh` is A's head and space: A's `pick_up("phone")` asks space,
which answers the phone's URL and token, `phone__dial` appears on A's MCP and is called
through it (an act with `thing: phone`), the screen it changed comes back as A's
`sightrecog.recognition-complete` with `source` `urn:thing:phone:`; a cup is given and a third
thing refused; A's `drop` asks space too, and the tools are gone:

```bash
docker compose -f showcase/hands.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/hands.yaml down -v
```

A sense that crashes (UNIT-285), `showcase/restart.yaml`: real hearing, sight and speaking, the
engines behind them a stand-in (space's `engines.py`). `restart.sh` kills a unit's container and
starts it when `restart.py` asks. One ear is told in words and tapped, one hears by the sound.
Hearing, then sight goes; nothing else is restarted, nobody says a word meanwhile, and within the
bound everybody perceives again. Then speaking, between phrases, and in the middle of one, back at
once or staying away (UNIT-293): the act ends within the bound, the next is said; a phrase
longer in synthesis (35 s) than speaking may stay unanswering is waited for:

```bash
bash showcase/restart.sh
```

Three at a table (UNIT-295), `showcase/pause.yaml`: real hearing and speaking, words between the
bodies and the silent voice. Pasha talks at length and two speak up in the middle: with no
`pause_wait` the phrase is lost at once; with one both are said whole, one after the other. Then all
three begin at the same moment, twice; a wait of 2 s runs out and says who was speaking; a phrase
is taken back while it waits; a phrase already sounding is cut as ever:

```bash
docker compose -f showcase/pause.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/pause.yaml down -v
```

Sleep, `showcase/sleep.yaml`: one body with its real senses, told everything in words, a brain with a
scripted model and its memory. Told good night she falls asleep by her own act; two talk beside her,
and her model is not asked and her memory has none of it; her name wakes her, and she is told that
she slept and what woke her. Then the application puts her to sleep and wakes her, and a cup put in
her hand does:

```bash
docker compose -f showcase/sleep.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/sleep.yaml down -v
```

Acts that last, `showcase/lasting.yaml`: two characters with real hearing, speaking in the silent
voice, brains with a scripted model and memory, each with a book (`showcase/book`) whose page and
whose search take 12 seconds. Pasha begins to speak: Alice's reading, which gives way, is broken off,
and she answers, though her mind chose the book again first; Boris's search, which does not, goes on,
and he answers after it. Her memory says
what broke it off; she goes back to the page by herself, from where she was; an "mhm" breaks nothing off:

```bash
docker compose -f showcase/lasting.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/lasting.yaml down -v
```
