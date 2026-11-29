# body

A body (`CONTRACT.md`): one subject, a socket between the world and a head. It has organs
— an ear, an eye, a mouth — each a UDP place of its own that everything passes through:
the ear and the eye relay sound, light and ready signals (SenML) to its own hearing and
sight sessions and can be closed; the mouth sends what `abilities/speaking` says to every
target it is paired with, under the body's own SSRC. Who hears whom is not the body's:
whoever plays space pairs the mouth (`PUT /bodies/{name}/mouth/targets/{id}`) and points
sources at the organs, whose addresses `GET /body` gives with its description. It
republishes its own perception — only its own — onto its stream; it offers its acts as MCP
tools to whoever drives it: `speak_aloud`, `look_around` and `skip_turn`; each act is recorded on the same stream, beside the
body's own life (`body.made`, `body.let-go`, a sense attached to an organ or detached), which a head outside and
whoever plays space read over
HTTP (`GET /bodies/<name>/events`, server-sent events). It knows nothing of a head. One
process — the host — carries many bodies, made, changed and let go through
`PUT /bodies/{name}`, each under `/bodies/{name}/`; one named in the env is made at start.

What it promises, and exactly what crosses its walls, is `CONTRACT.md`; this file is for
working inside it.

- `config.go` — the config, the defaults, the stream/source/group names by a body's name;
  `cmd/body` reads the environment, makes the env's body through the host, fails on a
  malformed value.
- `host.go` — the host: a spec read into a body's config, `Put` (the same spec changes
  nothing, another makes the body anew), `Delete`, one reader for every body's sessions,
  the `/bodies` API, `/mcp` and `GET /body` for the env's body, `GET /health`.
- `body.go` — `Body`, `Self` (what `GET /bodies/{name}` answers), the counts, `live`.
- `organs.go` — the organs: the host's port pool, the ear's and the eye's relay to their
  sense's session, the mouth's fan-out under its own SSRC (`voiceState`), open/closed,
  pairing, the ready buses, the organs' events.
- `senses.go` — one session per sense, kept open: opened (never to idle out), its organ
  pointed at it (`body.sense-attached`), reopened when it closes by itself
  (`body.sense-detached` meanwhile), closed on the way out.
- `acts.go` — the acts: `speak_aloud` through the mouth, `look_around`'s organs, `act`
  that records each on the stream.
- `relay.go` — what the host's reader hands a body: its own sessions' events
  republished; speaking's `speak-complete` to the act waiting.
- `acts.go` — `speak_aloud` (one speaking session aimed at the mouth) and the act's
  record on the stream.
- `server.go` — the MCP tools and `body://self` (official Go SDK, streamable HTTP,
  stateless), `GET /body`.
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

```bash
bash check.sh
```

`showcase/` — "nowhere": bodies A and B, each mouth paired with the other's ear by the
demo, which plays space; real hearing (silero
VAD, whisper) and speaking (piper), one of each shared by both, and Redis. `demo.sh`
plays A's head: it calls A's `speak_aloud("hello, who is there?")` over MCP and checks
that B's stream carries a `recognition-complete` with those words, A's stream the
`body.act-complete` and no recognition of its own, that `GET /body` of each shows its
description and its ear, and that a head outside sees the same over HTTP: B's percept and
A's act on `GET /bodies/<name>/events`. Each stream starts with the body's life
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
(`PUT /brains/b/policy`) and checks that B's next line came from B's memory under the new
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
