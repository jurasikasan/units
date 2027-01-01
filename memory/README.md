# memory

What a subject knows by experience: cards of people, things and places, each
memory its owner's alone. What it promises is `CONTRACT.md`; this file is for
working inside it.

- `internal/card`: handler → service → repository; `service.go` holds what comes
  in to the contract, `repository.go` is the one place that knows Postgres.
- `internal/db`: the migration runner and `migrations/`, applied on boot.
- `internal/card/card_test.go`: the routes over a real Postgres
  (`MEMORY_TEST_DATABASE_URL`); `check.sh` starts one in docker.
- `cmd/app/routes_documented_test.go`: every registered route is in
  `docs/swagger.json` and back; after a handler change run `bash doc.sh`.
- `showcase/`: two who know the same man differently, driven by curl:
  `docker compose -f showcase/compose.yaml up --build --attach demo --exit-code-from demo demo`.

```bash
bash check.sh
```
