"""A day is lived, slept over in two goes, slept over again with nothing to do; then another."""

import json
import sys
import time
import urllib.error
import urllib.request

KEY = json.load(open("/sample/key.json", encoding="utf-8"))
ENTRIES = [json.loads(line) for line in open("/sample/journal.jsonl", encoding="utf-8")]
OWNER, NIGHTS = KEY["owner"], KEY["nights"]
CARDS = f"http://memory:8101/owners/{OWNER}/cards"
RUN = f"http://consolidation:8080/owners/{OWNER}/run"


def call(method, url, body=None):
    req = urllib.request.Request(url, json.dumps(body).encode() if body is not None else None,
                                 {"Content-Type": "application/json"}, method=method)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        sys.exit(f"FAIL {method} {url}: {e.code} {e.read().decode()[:300]}")


def asked():
    return call("GET", "http://model:4000/")["asked"]


def live(entries):
    for e in entries:
        call("POST", f"http://threads:8085/threads/{thread}/entries",
             {k: e[k] for k in ("sender", "kind", "content", "occurred")})


def sleep(**more):
    call("POST", RUN, {"thread": thread, "name": KEY["name"], "is": KEY["is"], "language": "Russian", **more})
    while (s := call("GET", RUN))["state"] == "going":
        time.sleep(0.2)
    print(f"  {s['state']} {s.get('reason', '')}: entries {s['from']}-{s['to']}, through {s['through']}; "
          f"{s['spent']['calls']} calls; cards {s['cards_made']} made, {s['cards_changed']} changed, "
          f"{s['cards_unchanged']} as they were; {s['lines']['written']} lines")
    return s


def tell():
    for c in sorted(call("GET", CARDS), key=lambda c: c["marks"][0]["value"]):
        print(f"    {c['now']['name']}, version {c['now']['number']}")
        for l in c["now"]["lines"]:
            who = " " + l["teller"].strip(":").split(":")[-1] if l.get("teller") else ""
            on = ",".join(f"{s['from']}-{s['to']}" for s in l.get("rests_on", []))
            print(f"      {l['says']}, {l['by']}{who}: {l['text']}  [{on}]")


def lines(mark):
    found = [c for c in call("GET", CARDS) if any(m["value"] == mark for m in c["marks"])]
    return {l["text"]: l for l in found[0]["now"]["lines"]} if found else {}


def check(ok, what):
    print(("  ok: " if ok else "  FAIL: ") + what)
    if not ok:
        sys.exit(1)


thread = call("POST", "http://threads:8085/threads", {"opened_by": OWNER})["id"]
print("The first day is lived.")
live(ENTRIES[:NIGHTS[0]])

print("Sleep, and no more than three questions of it:")
s = sleep(budget={"calls": 3})
check(s["state"] == "stopped" and s["reason"] == "budget", "it stopped where the budget did")
had = len(call("GET", CARDS))
check(0 < had < 7, f"what was thought over by then is written: {had} cards")
print("Sleep again:")
s = sleep()
check(s["state"] == "done" and s["cards_made"] == 7 - had, "it went on with the rest")
tell()

before, n = call("GET", CARDS), asked()
print("Sleep once more, with nothing lived since:")
s = sleep()
check(s["state"] == "done" and call("GET", CARDS) == before and asked() == n, "no card changed, the model was not asked")

print("The second day is lived. Sleep:")
live(ENTRIES[NIGHTS[0]:NIGHTS[1]])
s = sleep()
check(s["state"] == "done", "done")
tell()
bruno, nora, gleb = lines("urn:body:bruno:"), lines(OWNER), lines("urn:body:gleb:")
check(bruno["Раньше был пекарем."]["teller"] == "urn:body:lida:", "what Lida told of Bruno on the first day is known yet, as told by her")
check("Высокий, с седой бородой." not in bruno, "his beard is gone from his card, as from his face")
lamp = lines("urn:thing:lamp:")
check("Латунная лампа, сломана, не трогать." not in lamp and lamp["Раньше она не горела."]["by"] == "seen", "the lamp is broken no more, and was seen unlit once")
check(not any("певица, " in t for t in nora), "Nora is no singer")
check("Принял меня за другую Нору, певицу." in gleb or "Извинился: понял, что ошибся." in gleb, "that Gleb took her for one is on his card")

print("The third day: a library and a kitchen with a room and a door each, a hum, two who are called Anna. Sleep:")
live(ENTRIES[NIGHTS[1]:NIGHTS[2]])
s = sleep()
check(s["state"] == "done", "done")
tell()
marks = {m["value"] for c in call("GET", CARDS) for m in c["marks"]}
check(not any(m.startswith("urn:space:") and m.count(":") > 3 for m in marks), "a door, a room, a hum have no cards: they are the place's")
library = lines("urn:space:library:")
check(library["Под полом гудит насос."]["by"] == "seen" and len(library) == 2, "the hum was heard, not told; and the kitchen's room is not here")
check(list(lines("urn:body:anna:")) == ["Хранит библиотеку."] and list(lines("urn:guest:anna:")) == ["Повариха, в синем фартуке."], "each Anna is herself")
nora = lines(OWNER)
check("Я не певица." in nora, "who Nora is has not ended with the day, though the model said so")
check("Вернуть лампу в пятницу." not in nora, "what she meant to do and did is a plan no more")

print("The fourth day: a lesson, Gleb named in a list, Bruno asleep on his feet. Sleep:")
live(ENTRIES[NIGHTS[2]:])
s = sleep()
check(s["state"] == "done", "done")
tell()
gleb, bruno = lines("urn:body:gleb:"), lines("urn:body:bruno:")
check("Извинился: понял, что ошибся." in gleb and s["lines"]["passing"] == 2, "a mention of Gleb took nothing off his card, and no guesses came of it")
check("Тепло меня принял, угостил чаем." in bruno and "Не ответил на моё приветствие." in bruno, "one cold moment stands beside Bruno's warmth, not in its place")
check("Пойти в библиотеку за книгой." not in lines(OWNER), "a plan given up is gone")
print("PASS")
