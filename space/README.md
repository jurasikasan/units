# space

Knows where bodies are and makes them perceive by it: locations with their
sources, occupants put in them, mouths paired within a location, and what is
there sent to each perceiving organ — hearing to the ear, sight to the eye,
the others' descriptions to the eyes. What it promises is
[CONTRACT.md](CONTRACT.md); this file is for working inside it.

- `location.go` — a location, its sources, an occupant, and the rules they
  are held to.
- `senses.go` — the sense table: a sense → its organ, a content part → a SenML
  record (`hearing`: text → `speech`; `sight`: text → `description`, a `data:`
  image → `frame`). A new sense is a row here.
- `plan.go` — pure: `Plan` (who hears whom: pairs to make and undo) and `Scene`
  (what is there for one organ of one body).
- `world.go` — who is where in memory, and what each happening does: `Enter`,
  `Leave`, `BodyEvent`, `Reload` (a start), `Reconcile`; one at a time, under
  one lock. What an organ with no sense behind it could not take is owed to it.
- `streams.go` — the occupants' bodies' streams, read with one consumer group
  from the moment each is followed.
- `store.go` — locations, sources and occupants on its own Postgres, the
  schema made on boot; `Seed`.
- `server.go`, `cmd/space` — the API and the process.

Tests: `plan_test.go` (pairings, arrivals per sense, the table, the rules),
`world_test.go` (the API and every event against a fake body host,
`fake_test.go`), `live_test.go` (the SQL on a real Postgres, the streams on a
real Redis; `check.sh` starts both in docker, without docker they skip).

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
