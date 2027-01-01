# proprioception

The sense a body has of itself: its body tells it how it is, and it says in words what is so
now ("Others see you now: asleep, her head on the desk. In your hands now: coffee-1 (a cup of black coffee).") and what somebody else did to the
body ("tikhon put coffee-1 … in your hand."). What it promises is [CONTRACT.md](CONTRACT.md).

- `words.go` — the records a pack is made of, and the words for them. A new side of a body is a
  record here and its sentence in `Body`, which keeps what the pack does not tell.
- `internal/senml` — SenML read (RFC 8428), as the other senses each have it.
- `sessions.go` — sessions, `proprioception_in`, the events.
- `mcp.go`, `cmd/proprioception` — `open` and `close`, and the process.

```bash
bash check.sh
```

The showcase is the unit and a Redis; `demo.sh` plays the body:

```bash
docker compose -f showcase/compose.yaml up --build --abort-on-container-exit --exit-code-from demo
docker compose -f showcase/compose.yaml down -v
```
