# consolidation

What sleep does to memory: the journal of a day becomes cards. Named as the textbooks name it. What it
promises is `CONTRACT.md`; this file is for working inside it.

- `journal.go`: a thread's entries as lines, and what each is evidence of.
- `word.go`: what in an act is the owner's word: told from names by its shape, and known again when it is read back.
- `subject.go`: who was met, and the lines where they occur.
- `mind.go`: the question, the model's door within the budget, and reading the answer.
- `derive.go`: how a statement was learned, and what stays on a card. No model here.
- `run.go`: the order of it all, and where it stands. `service.go`: the runs and the HTTP.
- `card.go`: the doors of threads and memory.
- `sample/`: four made-up days of a made-up Nora in Russian and English, with the key: what the journal
  bears, what it does not, how each thing was learned. `answers.json` is what the stand-in model says.
- `internal/neighbours`: threads and memory as far as their contracts go, for tests.

```bash
bash check.sh
```

## Measuring a model

```bash
go run ./cmd/measure -url http://router:4000/v1 -model chat -key-file ~/.router-key -runs 3
```

Goes through the sample's four nights with the model, nothing else running, and prints every line written
beside the key's verdict, then: the share of lines the journal does not bear, and how often `by` and
`teller` are right, how many lines on the cards at the end are no longer so, how much of who or what somebody is was lost on
the way, and how many cards there are of a door or a hum (there is to be none). The key knows a line by
its words, so a `?` is one it does not know: judge it by eye, and teach the key (`TestTheKey`). A night
that stops is begun again (`-again 10 -pause 1m`), and what was written is scored in any case. `-voice
"a woman"` says who Nora is, where without it the model has to see it. About 30 requests a run.

With no `-url` the stand-in answers: 2 of 42 lines not borne, `by` right 39 of 40, `teller` 18 of 18,
1 moment taken for oneself.
These are the stand-in's planted mistakes, found: they say that the meter works, and nothing of a model.

## Showcase

Real threads and memory, a stand-in for the model that answers rubbish every fourth time. A day is slept
over in two goes, slept over again with no change, then another day, a third with places, doors and namesakes,
and a fourth with a mention, a cold moment and a plan given up:

```bash
docker compose -f showcase/compose.yaml up --build --abort-on-container-exit --exit-code-from demo
```

then `docker compose -f showcase/compose.yaml down -v`. In a worktree with this unit alone, `UNITS=` says
where the neighbours' code is.
