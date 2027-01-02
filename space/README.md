# space

Knows where bodies are and makes them perceive by it: locations with their
sources and the exits that lead from one to another (made, and taken away when nobody and nothing is in them), occupants put in them, mouths paired within a location (in sound, or in words beside it: `SPACE_SPEECH`, or in words, and in sound where somebody listens: `SPACE_SOUND`), and what is
there sent to each perceiving organ — hearing to the ear, sight to the eye,
the others' appearances (content parts, as sources') to the eyes; a body heard is named as it is seen (each mouth paired `as` its body); where one who left the world was, remembered; things lying about or held, taken, dropped and given when a body asks, and a holder's body
answered what it holds; the bodies' `go` answered. What it promises is
[CONTRACT.md](CONTRACT.md); this file is for working inside it.

- `location.go` — a location, its sources, an occupant, and the rules they
  are held to.
- `senses.go` — the sense table: a sense → its organ, a content part → a SenML
  record (`hearing`: text → `speech`; `sight`: text → `description`, a `data:`
  image → `frame`), and `Observed`: what an organ takes of a body's or a
  thing's appearance by the same rows. All of it is told as a state
  (`is_state`), so an unchanged room is nothing new to a mind, and marked with the visit
  it is seen on (`visit`), so the room one came back into is. A new sense is a
  row here.
- `exits.go` — an exit and its rules, and `World.Go`: a body asks to go through one, and is moved or
  refused; it says how the others see it go and come (`going`).
- `doing.go` — what a body is doing (its state): a change shown once (`stateChanged`), what goes on
  in the location's own record (`place`), which is why no appearance is told anew for it.
- `plan.go` — pure: `Plan` (who hears whom: pairs to make and undo) and `Scene`
  (what is there for one organ of one body, exits and things lying there included).
- `thing.go` — a thing and its rules: `server` is the MCP Registry's
  `server.json` through its own Go types (`pkg/api/v0`), and a thing as its holder's
  body is told it (`ToHolder`: its words, the streamable-http remote's url, its
  headers' values).
- `things.go` — what the world does with things: `PutThing`, `DeleteThing`; `Take`,
  `Drop`, `Give`, asked by a body, done or refused or, its caller gone before its turn
  (`World.turn`), not begun (`Refusal`, in words that are true
  whatever the place's description names; one done is shown to the others there,
  `World.showDone`); what one holds, for its body that asks (`Holding`), and the word that it
  changed (`handsChanged`).
- `world.go` — who is where in memory, and what each happening does: `PutOccupant`,
  `DeleteOccupant`, `BodyEvent`, `Reload` (a start; `ready`: nothing is done before it), `Reconcile`; one at a time, under
  one lock. What an organ with no sense behind it could not take is owed to it.
- `streams.go` — the occupants' bodies' streams, read with one consumer group
  from the moment each is followed.
- `store.go` — locations, sources, occupants, where those who left were (`absent`) and things on its own Postgres,
  the schema made on boot; `Seed`.
- `server.go`, `cmd/space` — the API and the process.

Tests: `plan_test.go` (pairings, arrivals per sense, the table, the rules),
`world_test.go` (the API and every event against a fake body host,
`fake_test.go`), `exits_test.go` (gone through, refused, seen; a step come late, an act given up before its turn), `doing_test.go` (what others do, seen once and on a look around; what one who wakes is told), `things_test.go` (things seen, carried, given, broken;
two who reach for the same; the API's refusals), `hands_test.go` (a body asks what it holds, told when it changes and only then), `absent_test.go` (out of the world and back; asked to be in it, never moved; a changed place stays changed; a store down at the start), `live_test.go` (the SQL on a real Postgres, the streams on a
real Redis; `check.sh` starts both in docker and fails when it cannot).

```bash
bash check.sh
```

The showcase is a real body host with hearing (silero VAD, whisper), sight
(words only: no vision model) and speaking (piper), and space on its own Postgres and
Redis; `demo.sh` plays the application that puts bodies in locations. Space
is restarted between its two phases from outside, so `run.sh` drives it
(builds, phase one, `docker compose restart space`, phase two, down):

```bash
bash showcase/run.sh
```

Things have a lighter showcase of their own — one body host with sight and proprioception,
a phone (body's stand-in, `body/showcase/phone`), space on Postgres and Redis;
no hearing or speaking, no model; one goes on foot through an exit in it too:

```bash
docker compose -f space/showcase/things.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f space/showcase/things.yaml down -v
```

On the same stack one dozes off at a desk in front of another, and another sleeps and wakes to what is there (`dozing.sh`):

```bash
SCENE=dozing docker compose -f space/showcase/things.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f space/showcase/things.yaml down -v
```

And on it space and the bodies' host are killed and started again, one goes out of the world and comes
back, and what each holds and where it is stay one and the same (`truth.sh`, under a minute once built):

```bash
bash space/showcase/truth.sh
```

Words beside the sound (UNIT-291) has one too, `SPACE_SPEECH=words`: real hearing,
speaking and bodies, a stand-in for the engines behind them that counts its calls. Bodies hear
each other with no transcription asked for, are cut and give way, with a tap still
getting the sound:

```bash
docker compose -f space/showcase/words.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f space/showcase/words.yaml down -v
```

The same world with nobody listening (UNIT-292), `SPACE_SOUND=tapped` and the body host's
`BODY_SILENT_VOICE`, `engines/tts/silent` behind speaking beside a slow stand-in: phrases last and
are cut as aloud with the slow voice never asked, until an ear is tapped for its sound:

```bash
docker compose -f space/showcase/silent.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f space/showcase/silent.yaml down -v
```

Phones in the world (UNIT-152) is that scene with real phones: the phone
host built from `devices/phone` on tuwunel v2.1.0, set up from the phone's
own showcase. Two phones registered as things by their `server.json`, held
by bodies in the tavern and the square; a message from one reaches the
other's screen and so its holder's eye (`urn:thing:<id>:`); switched off, it
waits and is seen on glance once on; given away, the chats and the tools go
to the new holder. It pulls tuwunel and builds four images: a heavy run.

```bash
docker compose -f space/showcase/phones.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f space/showcase/phones.yaml down -v
```
