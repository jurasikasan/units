# How a contract is written

A unit's `CONTRACT.md` says how the unit works **now**, to somebody who uses it: what goes in,
what comes out, what it promises, its config. Whoever changes a neighbour reads it whole, so it
has to stay small enough to be read whole.

- **For who uses the unit.** A field, an event, a code, a default, a limit, what happens when
  something fails: in. How it is done inside, and why this way rather than another: out; the
  code and its tests say the one, the commit and the board the other. One clause of reason may
  stay where a reader would otherwise use the thing wrongly.
- **No history.** No revisions, task numbers, "before", "since". Git has them.
- **A change replaces.** The sentence that was true before goes in the same commit.
- **Said once.** A table or an example, not both and a paragraph. What is a neighbour's is a
  link to the neighbour's contract.
- **A section's number is an address.** Code and neighbours cite `CONTRACT §2.3`: a section
  taken out leaves its number unused, and a new one takes a new number.
- **2000 words**, a table's bars not counted. What does not fit says that the unit does too much: take work out
  of the unit, do not raise the bound.

`scripts/check_contract.py` holds to the words, the history and the citations; each service's
`check.sh` runs it through `check_unit.py`. A contract that was over the bound when the bound
came has its size in `scripts/contract_ceilings.txt`. It only goes down: cut the contract and
the check asks for the new number.
