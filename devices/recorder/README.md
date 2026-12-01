# devices/recorder

A call recorder. What it promises is [`CONTRACT.md`](CONTRACT.md); this file is for working
inside it.

Nothing else in this repository keeps sound: hearing says outright that it records nothing,
sip_phone carries audio and reports events, speaking reports what it *sent*. The recorder
takes that empty place. It also closes a seam: sip_phone's `listen` has one destination,
usually a body's ear, so the recorder can stand in that line — the leg takes the packets and
relays them on, byte for byte — instead of sip_phone growing a second destination.

- `recorder.go` — the service: `Open` (legs bound, relays resolved), `Relay`, `Close`; a
  session's readers (one goroutine per leg), `take` (relay first, then decode and place),
  `watch` (idle timeout, longest), `finish` (once: legs closed, files stored, the record,
  `record-complete`, ports given back), `store`.
- `timeline.go` — the sound: `decode` (G.711 interpolated up to 16 kHz, L16 48 kHz averaged
  down by 3 — as hearing does), `source.place` (anchor at the first arrival, then the RTP
  clock, sequence and timestamp extended past their wraps, duplicates dropped, a new anchor
  when the clocks part by more than 200 ms), `track` (saturating add, cut at the longest),
  `mix`, `wav`.
- `store.go` — artifact_store's `PUT /v1/{space}/{name}`; the file's url by name.
- `events.go` — `recorder_events`, MRCP recorder types and completion causes; Redis and
  in-memory sinks.
- `mcp.go` — `open`, `relay`, `close` (official Go SDK); `traceparent` from `_meta`.
- `internal/g711` — the decode tables, a copy of hearing's (no cross-unit imports).

Tests: `timeline_test.go` places packets by hand (loss, a late packet, a duplicate, a pause
without the timestamp moving, sequence and timestamp wraps); `recorder_test.go` runs whole
recordings over real UDP into a fake artifact_store shaped as its swagger answers: two legs
at once, a 440 Hz PCMU tone on one and a 1000 Hz L16 tone on the other half a second later,
each found by Goertzel in its own track where it was sent and both in the mix, the far leg's
packets relayed byte for byte; nothing heard; the idle timeout and the longest; the store
refusing; the refusals; the MCP tools in memory.

```bash
bash check.sh
```

## Showcase

The recorder with artifact_store (own Postgres, SeaweedFS) and Redis; the demo plays the
far end (PCMU, 440 Hz, a second), the near end (L16 48 kHz, 1000 Hz, a second, half a second
later) and the listener the far leg is relayed to. It closes the recording, reads the three
WAVs back from artifact_store (and the mix by its sha256), checks each tone where it was
sent, the relay byte for byte, and `recorder_events` — a `start-of-input` per leg, then
`record-complete` with the same files, each with the open call's traceparent:

```bash
docker compose -f showcase/compose.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml down -v
```

## Wiring a call (not done here: whoever assembles the office does it)

```
trunk ⇄ sip_phone ──listen──▶ recorder leg "far" ──relay──▶ body's ear ─▶ hearing
                 ▲                                                      
                 └── audio_in ◀── body's mouth ◀── speaking             
                                     └──target──▶ recorder leg "near"
```

On `phone.call.answered`: `open` with `relay: {far: <the body's ear>}`, `listen(call_id,
<far leg>)`, pair the body's mouth with the near leg (`PUT /bodies/{name}/mouth/targets/rec`).
On `phone.call.ended`: `close`; the record's files go into the call's thread as `audio`
blocks.

Not here yet: clock drift between two long legs is not corrected (each leg is held to the
arrival clock only within 200 ms); Opus; a stereo file.
