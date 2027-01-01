# recollection

The sense that perceives inwardly: what a character's other senses tell brings
up what its memory holds of it, told as one more percept. A textbook knows no such
sense (there, recall is the brain's own): it is our choice. What it promises is
`CONTRACT.md`; this file is for working inside it.

- `recollection.go`: when a card comes to mind. One `mind` per session, touched
  by its own goroutine only; time, memory and the telling are given to it.
- `card.go`: memory's door, and a card in words.
- `events.go`: the streams, in and out; one reader follows them for every session.
- `service.go`, `mcp.go`: the sessions, and the tools that open and close them.
- `recollection_test.go`: all of it with a made-up memory, and the whole way over
  a real Redis (`RECOLLECTION_TEST_REDIS_ADDR`; `check.sh` starts one in docker).
- `showcase/`: with real memory and a real brain, a known man comes in, talks, is
  thought over, goes and comes back:
  `docker compose -f showcase/compose.yaml up --build --abort-on-container-exit --exit-code-from demo`,
  then `docker compose -f showcase/compose.yaml down -v`.

```bash
bash check.sh
```
