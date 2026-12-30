# seat

The policy seat (`CONTRACT.md`): an OpenAI chat completions door whose answers come from a
person or Claude instead of a model. A request is a turn of the seat its `model` names,
held until whoever sits there answers it — a page over HTTP (`GET /seats/{seat}/events`,
SSE; `POST …/turns/{id}/answer`) or Claude over MCP (`await_turn`, `answer`) — or until its
caller gives up. The answer goes back as a model's chat completion: text, at most one tool
call. A brain whose policy is `{model_url: http://seat:8080/v1, model: "alice", images: true}`
is played by whoever sits in alice's seat, seeing exactly what a model would — pictures
too: the seat has no `/model/info` for the brain to ask, and a door the brain cannot ask
gets words only (brain CONTRACT §2.3), so the policy says it. A seat is a slow model: the
policy takes no `reframe` and a long `timeout` (`10m`), and what arrives while a turn is held
waits for the next one. With `realtime: true` in the policy a person lives there as it goes:
one standing turn, each request taking the place of the last; what a page does then is
`CONTRACT.md` §2.5.

What it promises, and exactly what crosses its walls, is `CONTRACT.md`; this file is for
working inside it.

- `seat.go` — turns: held (`Ask`), replaced by the next of a standing turn (`hold`), answered once (`Answer`, `Check` holds an answer to its
  request), withdrawn, expired; watchers (`Watch`, `Next`); `Completion` is an answer as
  OpenAI's chat completion.
- `server.go` — the door, the seats' HTTP and SSE, the MCP tools; `Render` is a turn in
  words with its pictures beside, for a reader who is not a model.
- `cmd/seat` reads the environment and serves.

Tests (`seat_test.go`): a caller posting chat requests as the brain does, a page over HTTP
and SSE, Claude over MCP with the official SDK's client — a turn answered, refused answers,
a second answer, a withdrawn and an expired turn, pictures given as images; and
`realtime_test.go`: standing turns replaced, answers crossing replacements and the clock.

```bash
bash check.sh
```

It is shown with a brain in the body's "nowhere" showcase, its fourth step
(`../body/showcase/seat.yaml`): B's policy handed from a model to the seat, answered first
by a scripted page, then by a scripted MCP client, one memory throughout. In real time it is
shown in the brain's (`../brain/showcase/realtime.yaml`).
