#!/bin/sh
set -u
A=http://memory:8101/owners/00000000-0000-0000-0000-0000000a11ce/cards
C=http://memory:8101/owners/00000000-0000-0000-0000-0000000000ca/cards
step() { printf '\n== %s\n' "$1"; }
post() { curl -s -w ' %{http_code}\n' -X POST "$1" -H 'Content-Type: application/json' -d "$2"; }
idof() { sed -n 's/^{"id":"\([^"]*\)".*/\1/p'; }

step "alice meets a man, and hears a voice behind a door"
MAN=$(post $A '{"marks":[{"sense":"sight","value":"urn:body:pasha:"}]}' | idof)
VOICE=$(post $A '{"marks":[{"sense":"hearing","value":"voice 2"}]}' | idof)
echo "$MAN $VOICE"

step "what she saw, what he told her, what she guesses"
post $A/$MAN/versions '{"after":0,"name":"Pasha","feeling":0.5,"lines":[{"says":"what","text":"makes coffee in the cafe","by":"seen"},{"says":"lived","text":"says another Alice works in the kitchen","by":"told","teller":"urn:body:pasha:"},{"says":"toward_me","text":"warm, mixes me up with somebody","by":"guessed"}]}'

step "the voice was his"
post $A/$MAN/marks '{"marks":[{"sense":"hearing","value":"voice 2"}]}'

step "a voice is heard: what comes to mind"
curl -s -G -w '\n' $A --data-urlencode 'mark=hearing:voice 2'

step "the cat knows him too, its own way, without a word"
CAT=$(post $C '{"marks":[{"sense":"smell","value":"coffee and milk"}]}' | idof)
post $C/$CAT/versions '{"after":0,"feeling":0.9}'

step "refused: a line that does not say how it was learned; a version made from an old one"
post $A/$MAN/versions '{"after":1,"lines":[{"says":"what","text":"a baker"}]}'
post $A/$MAN/versions '{"after":0,"feeling":0}'
