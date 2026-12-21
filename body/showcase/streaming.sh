#!/bin/sh
# A thought said while the model writes it (UNIT-240): brain, body and
# speaking together, on a scripted model that streams. The demo makes a body
# c with barge_in and a brain behind it whose policy streams, and speaks to it
# as B. It checks:
#   - c's answer, three sentences written slowly as speak_aloud's text, starts
#     to sound before the model wrote its last chunk (the first sentence's
#     speech-marker before it), its sentences follow one another with no gap
#     beyond what the voice takes (the RTP clock between two markers is the
#     sentence before's length, measured at piper), and it is one act and one
#     speak-complete, spoken whole; B hears it; the thought's passport carries
#     first_token_ms and first_spoken_ms;
#   - B cuts in during the second answer's second sentence: the phrase is cut
#     (one act, barge-in, spoken short of the whole), the model's stream is
#     let go before its end, and the next thought is told what was said and
#     where it was cut ("cut after").
set -eu
exec python3 -u - <<'EOF'
import io
import json
import sys
import threading
import time
import urllib.request as u
sys.path.insert(0, "/")
from lib import Redis, acts, check, ear, get, heard, pair, send, tool, wait

A, B, BRAINS, MODEL, PIPER = "http://body_a:8080", "http://body_b:8080", "http://brains:8080", "http://fake_model:8000", "http://piper:8000/v1"
C_SUBJECT = "00000000-0000-0000-0000-00000000c0c1"
FIRST = ["The train to the city leaves at nine.", "Please be on time at the platform.", "It will not wait for anyone."]
SECOND_START = "The museum opens at ten"

r = Redis()


def now_ms():
    sec, usec = r.command("TIME")
    return int(sec) * 1000 + int(usec) // 1000


def speech(kind):
    """speaking's events of a kind, each with its entry's time (ms)."""
    out = []
    for eid, fields in r.command("XRANGE", "speech_events", "-", "+") or []:
        f = dict(zip(fields[::2], fields[1::2]))
        if f.get("ce_type") == "speechsynth." + kind:
            d = json.loads(f.get("data") or "null") or {}
            d["at_ms"] = int(eid.split("-")[0])
            out.append(d)
    return out


def seconds_of(text):
    """How long piper's ljspeech takes to say text, from its WAV."""
    req = u.Request(PIPER + "/audio/speech", data=json.dumps({"model": "piper", "input": text, "voice": "ljspeech"}).encode(),
                    headers={"Content-Type": "application/json"})
    wav = u.urlopen(req, timeout=60).read()
    rate = int.from_bytes(wav[24:28], "little")
    channels, bits = int.from_bytes(wav[22:24], "little"), int.from_bytes(wav[34:36], "little")
    at = wav.find(b"data") + 8
    return (len(wav) - at) / (rate * channels * bits // 8)


b = wait("B's ear", lambda: ear(B + "/body"))
spec = {"description": "a guide at a railway station", "senses": ["hearing"], "voice": "piper_ljspeech",
        "language": "en", "barge_in": True}
code, out = send("PUT", A + "/bodies/c", spec)
check(code == 201, f"body c made with barge_in: {code} {out}")
c = wait("c's ear", lambda: ear(A + "/bodies/c"))
pair(A, "c", "b", b["ears"][0]["audio_in"])
pair(B, "b", "c", c["ears"][0]["audio_in"])
code, out = send("PUT", BRAINS + "/brains/c", {"subject": C_SUBJECT, "body": A + "/bodies/c",
                                               "policy": {"model_url": MODEL + "/v1", "model": "c", "stream": True}})
print("PUT /brains/c:", code, out)
check(code == 201, "brain c made behind body c, its policy streams")

# 1. An answer said while it is written.
print("B speaks:", tool(B + "/mcp", "speak_aloud", {"text": "Hello. When does the train leave?"}))
phrase = " ".join(FIRST)
said = wait("c's answer", lambda: [x for x in acts(r.entries("body_c_events"), "speak_aloud")
                                   if x["data"]["args"].get("text") == phrase], seconds=120)
check(len(said) == 1 and said[0]["data"]["result"]["completion_cause"] == "normal"
      and said[0]["data"]["result"]["spoken"] == phrase, f"one act, the phrase spoken whole: {said[0]['data']['result']}")
q = [x for x in get(MODEL + "/requests") if x["phrase"] == phrase]
check(len(q) == 1 and q[0]["stream"] and not q[0]["gone"], "the model was asked once, streamed, and wrote to the end")
marks = [m for m in speech("speech-marker") if m.get("text", "").strip() in FIRST]
check([m["text"].strip() for m in marks] == FIRST, f"a speech-marker per sentence: {[m['text'] for m in marks]}")
check(marks[0]["at_ms"] < q[0]["last_chunk_ms"],
      f"the first sentence sounded before the model's last chunk ({q[0]['last_chunk_ms'] - marks[0]['at_ms']} ms before)")
gaps = []
for before, m in zip(marks, marks[1:]):
    apart = ((m["rtp_timestamp"] - before["rtp_timestamp"]) % 2**32) / 48000
    gaps.append(round(apart - seconds_of(before["text"].strip()), 3))
check(all(g < 0.3 for g in gaps), f"the sentences follow with no gap beyond the voice's (seconds between: {gaps})")
done = [x for x in speech("speak-complete") if x.get("spoken") == phrase]
check(len(done) == 1, "one speak-complete for the phrase")
thoughts = [e["data"] for e in r.entries("brain_c_events") if e["ce_type"] == "brain.thought" and e["data"].get("act") == "speak_aloud"]
check(thoughts and "first_token_ms" in thoughts[0] and thoughts[0].get("first_spoken_ms", -1) >= thoughts[0]["first_token_ms"],
      f"the passport: first_token_ms {thoughts[0].get('first_token_ms')}, first_spoken_ms {thoughts[0].get('first_spoken_ms')}, model_ms {thoughts[0].get('model_ms')}")
wait("B to hear it", lambda: heard(r.entries("body_b_events"), phrase), seconds=60)
print("ok: B heard it")

# 2. Cut in during the second sentence of the next answer.
seen = len(speech("speech-marker"))
print("B speaks:", tool(B + "/mcp", "speak_aloud", {"text": "Thank you. And the museum?"}))
second = wait("the second answer's second sentence", lambda: [m for m in speech("speech-marker")[seen:]
                                                              if m.get("text", "").startswith(SECOND_START)], seconds=120)
cut_at = now_ms()
threading.Thread(target=tool, args=(B + "/mcp", "speak_aloud", {"text": "Wait, wait, one moment please."}), daemon=True).start()
cut = wait("the cut act", lambda: [x for x in acts(r.entries("body_c_events"), "speak_aloud")
                                   if x["data"]["args"].get("text", "").startswith("Of course.")], seconds=60)
res = cut[0]["data"]["result"]
print("the cut act:", cut[0]["data"]["args"], res)
check(len(cut) == 1 and res["completion_cause"] == "barge-in" and res["spoken"].startswith("Of course.")
      and "Tickets" not in res["spoken"], "one act, cut by the barge-in, spoken short of the whole")
q2 = wait("the second request", lambda: [x for x in get(MODEL + "/requests") if x["phrase"] and x["phrase"].startswith("Of course.")])
q2 = wait("the stream let go", lambda: [x for x in get(MODEL + "/requests") if x["phrase"] == q2[0]["phrase"] and x["gone"]], seconds=20)
check(q2[0]["last_chunk_ms"] is None and len(q2[0]["sentences_ms"]) < 3,
      f"the model's stream was let go before its end ({len(q2[0]['sentences_ms'])} of 3 sentences written)")
done = [x for x in speech("speak-complete") if x.get("spoken", "").startswith("Of course.")]
check(len(done) == 1 and done[0]["completion_cause"] == "barge-in", "one speak-complete for it, barge-in")
nxt = wait("the next thought", lambda: [x for x in get(MODEL + "/requests") if x["asked_ms"] > cut_at
                                        and "cut after" in x["last"]], seconds=60)
print("the next thought was told:", nxt[0]["last"])
check("while you were saying" in nxt[0]["last"], "the next thought sees what was said and where it was cut")
print("PASS")
EOF
