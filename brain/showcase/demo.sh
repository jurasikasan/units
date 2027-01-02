#!/bin/sh
# Fake senses in front of the brain. No sense runs: their events are put
# straight onto hearing_events and sight_events in the envelope of
# contracts/events.md, the only way the brain knows a sense. A frame is put
# into artifact_store first, as sight would keep it. Then it checks:
#   - the model: it was sent one user message for the moment, the words of
#     both senses with their perception times, and the frame as an image
#     part whose data: URL carries exactly the bytes put in the store;
#   - memory: the brain's thread (found by its subject's membership) holds
#     the percepts, each by its sense's subject with occurred = its
#     perception time and the frame as an image block, then the thought by
#     the brain with occurred = the span it is about;
#   - recall: a second utterance's request carries the first moment back,
#     the percepts as user messages and the thought as the assistant's;
#   - who: two named senders and one RTP voice heard in one tick come to the
#     model as three lines telling them apart (bard, fire, voice 1);
#   - reframe: a brain made through PUT /brains with a policy that reframes,
#     at a slow model door, withdraws its thought in flight when new words
#     come, and its next request carries the old words and the new;
#   - attention: a brain with hearing.speech at reframe holds its thought
#     when speech begins; a short «угу» releases it, «Кто это?» withdraws
#     it and the next request carries their words;
#   - urgency: an orchestra on plain hearing and sight, no channel set to
#     anything: while the brain thinks of a violin, foil rustles (low) and
#     waits, the conductor waves (high) and the thought starts over, a shot
#     (critical) cuts what the brain is saying, over a phrase still open;
#   - acts in a row: a brain whose policy has acts_in_row 4, at a model that
#     only ever looks around, goes on from its act and stops when it is
#     answered the same; a message on the phone it holds, right after, is
#     thought about and gone on from; at acts_in_row 1, set alive, no more;
#   - recall in steps: a brain with recall 9 and recall_low 4 begins each request
#     as the last one, whole, until 9 entries are recalled, then is cut once;
#     the log tells the tokens the model's door took from its cache;
#   - forgotten: the kitchen it was told of first is out of its recall by then;
#     looking around it is told again, and once more it is a repeat;
#   - tick: a brain whose hearing does not start thoughts (tick hearing:no)
#     buffers what it hears without thinking, and a cue on a stream of its
#     own starts the thought that carries it all, in perception order; let
#     go, it leaves no group on its streams and its own stream expiring;
#   - form: a brain with a form of its own and a time zone gets its lines
#     written so, moves to another zone alive, recalls old lines as written,
#     and made anew gives a new voice a number its memory does not hold;
#     two bards of two towns are bard and bard 2, made anew too;
#   - its stream: a brain.thought per thought on brain_self_events, and for
#     the slow brain a brain.no-thought (reframed) beside its brain.thought;
#   - the log: a thought line with the thought, its perception span, the
#     lag behind it and the model's latency, and percept lines with both
#     times; and GET /health counts a type the brain does not read.
set -eu
exec python3 -u - <<'EOF'
import base64, hashlib, json, socket, time, uuid, urllib.request as u
from datetime import datetime, timezone, timedelta

BRAIN, THREADS, STORE, MODEL = "http://brain:8080", "http://threads:8085", "http://artifact_store:8094", "http://fake_model:8000"
SELF = "00000000-0000-0000-0000-00000000b0a1"
HEARS, SEES = "00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2"


def get(url):
    return json.load(u.urlopen(url))


def iso(t):
    return t.strftime("%Y-%m-%dT%H:%M:%S.") + f"{t.microsecond // 1000:03d}Z"


def when(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


def check(ok, what):
    if not ok:
        raise SystemExit("FAIL: " + what)
    print("ok:", what)


redis = socket.create_connection(("redis", 6379)).makefile("rwb")


def command(*args):
    out = b"*%d\r\n" % len(args)
    for a in args:
        a = a.encode() if isinstance(a, str) else a
        out += b"$%d\r\n%s\r\n" % (len(a), a)
    redis.write(out)
    redis.flush()
    line = redis.readline()
    if line.startswith(b"-"):
        raise SystemExit("redis: " + line.decode())
    if line.startswith(b"$"):
        redis.read(int(line[1:]) + 2)
    return line


def publish(stream, source, typ, subject, data):
    """One event as a sense writes it: CloudEvents binary mode, ce_ fields, JSON in data."""
    command("XADD", stream, "*",
            "ce_specversion", "1.0", "ce_id", str(uuid.uuid4()), "ce_source", source, "ce_type", typ,
            "ce_subject", subject, "ce_time", iso(datetime.now(timezone.utc)),
            "ce_datacontenttype", "application/json", "data", json.dumps(data))
    print(f"published {typ} on {stream}")


# The frame, kept as sight keeps it.
frame = b"\xff\xd8\xff\xe0 a person in the corridor, as a picture \xff\xd9"
sha = hashlib.sha256(frame).hexdigest()
u.urlopen(u.Request(STORE + "/v1/sight/sg-demo.obs-1.change.jpg", data=frame, method="PUT",
                    headers={"Content-Type": "image/jpeg"}))
print("frame put:", sha)

# One moment: speech starts, a person is seen in it, the speech is in words.
t0 = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(seconds=2)
seen_at, said_to = t0 + timedelta(milliseconds=200), t0 + timedelta(milliseconds=600)
publish("hearing_events", "/senses/hearing", "speechrecog.start-of-input", "hs-demo",
        {"session_id": "hs-demo", "request_id": "utt-1", "input_type": "speech", "started_at": iso(t0)})
publish("sight_events", "/senses/sight", "sightrecog.recognition-complete", "sg-demo",
        {"session_id": "sg-demo", "request_id": "obs-1", "completion_cause": "success", "input_type": "video",
         "text": "a person in the corridor", "read": "", "language": "en",
         "started_at": iso(seen_at), "ended_at": iso(seen_at), "clock": "rtcp-sr",
         "frame": {"sha256": sha, "space": "sight", "name": "sg-demo.obs-1.change.jpg",
                   "content_type": "image/jpeg", "at": iso(seen_at)}})
publish("hearing_events", "/senses/hearing", "speechrecog.recognition-complete", "hs-demo",
        {"session_id": "hs-demo", "request_id": "utt-1", "completion_cause": "success", "text": "stop",
         "language": "en", "input_type": "speech", "started_at": iso(t0), "ended_at": iso(said_to)})
publish("hearing_events", "/senses/hearing", "speechrecog.session-closed", "hs-demo",
        {"session_id": "hs-demo", "reason": "closed"})


def thread_entries(want_thoughts):
    for _ in range(60):
        threads = get(f"{THREADS}/threads?member={SELF}")
        if threads:
            es = get(f"{THREADS}/threads/{threads[0]['id']}/entries")
            if sum(1 for e in es if e["sender"] == SELF and e["kind"] == "create") >= want_thoughts:
                return threads[0]["id"], es
        time.sleep(0.5)
    raise SystemExit("FAIL: no thought in the brain's thread")


tid, es = thread_entries(1)
for e in es:
    print(f"entry {e['seq']}: {e['kind']:6} sender={e['sender'][-4:]} occurred={e.get('occurred')} "
          f"{[b.get('text') or b.get('sha256') for b in e.get('content', [])]}")

# The model: one user message for the moment, both senses, the frame as bytes.
req = get(MODEL + "/requests")[0]
moment = req["messages"][-1]
print("model was sent:", json.dumps(moment))
check(req["messages"][0]["role"] == "system", "a system prompt first")
check(moment["role"] == "user" and len(moment["texts"]) == 2, "one user message, a line per percept")
check(moment["texts"][0] == f'[{t0:%H:%M:%S}.000 hearing] "stop"', "the words heard, at their perception time")
check(moment["texts"][1] == f"[{seen_at:%H:%M:%S}.200 sight] a person in the corridor", "the scene seen, at its perception time")
check(moment["images"] == [{"head": "data:image/jpeg;base64", "sha256": sha}],
      "the frame reached the model as an image part, the bytes put in the store, in a data: URL")

# Memory: the percepts, then the thought, each with occurred.
creates = [e for e in es if e["kind"] == "create"]
check(es[0]["kind"] == "join" and es[0]["sender"] == SELF, "the brain joined its thread")
heard, seen, thought = creates[0], creates[1], creates[2]
check(heard["sender"] == HEARS and when(heard["occurred"]["start"]) == t0 and when(heard["occurred"]["end"]) == said_to,
      "the utterance in memory, by hearing's subject, occurred = its perception time")
img = [b for b in seen["content"] if b["type"] == "image"]
check(seen["sender"] == SEES and when(seen["occurred"]["start"]) == seen_at and img and img[0]["sha256"] == sha
      and img[0]["url"].endswith("/v1/_sha256/" + sha), "the sight in memory, its frame as an image block by sha256")
check(thought["sender"] == SELF and thought["content"][0]["text"].startswith("I was given:")
      and when(thought["occurred"]["start"]) == t0 and when(thought["occurred"]["end"]) == said_to,
      "the thought in memory, by the brain, occurred = the span it is about")

# Recall: a second utterance; its request carries the first moment back.
t1 = t0 + timedelta(seconds=1)
publish("hearing_events", "/senses/hearing", "speechrecog.recognition-complete", "hs-demo",
        {"session_id": "hs-demo", "request_id": "utt-2", "completion_cause": "success", "text": "who is there?",
         "language": "en", "input_type": "speech", "started_at": iso(t1), "ended_at": iso(t1 + timedelta(milliseconds=800))})
thread_entries(2)
second = get(MODEL + "/requests")[1]["messages"]
roles = [m["role"] for m in second]
print("second request roles:", roles)
check(roles == ["system", "user", "user", "assistant", "user"], "recall: two percepts, the thought, then the new moment")
check(second[3]["texts"] == [thought["content"][0]["text"]], "the first thought recalled as the assistant's")
check(second[-1]["texts"] == [f'[{t1:%H:%M:%S}.000 hearing] "who is there?"'], "the new moment last")

# The log: the thought with its span, its lag and the model's latency.
lines = [json.loads(l) for l in open("/logs/brain.log") if l.startswith("{")]
thoughts = [l for l in lines if l.get("msg") == "thought"]
for l in thoughts:
    print("log:", json.dumps(l))
check(len(thoughts) == 2, "two thoughts in the brain's log")
first = thoughts[0]
check(first["thought"] == thought["content"][0]["text"], "the logged thought is the one remembered")
check(when(first["span_start"]) == t0 and when(first["span_end"]) == said_to, "the log names the perception span")
check(first["lag_ms"] >= 1000 and "model_ms" in first and first["ce_time_first"], "the log shows the lag, the model's latency and transport time")
percepts = [l for l in lines if l.get("msg") == "percept"]
check(len(percepts) == 3 and all(p.get("ce_time") and p.get("started_at") for p in percepts),
      "each percept logged with its perception time and its transport time")

# Who (UNIT-142): two senders named on hearing's ready bus and one RTP voice.
# Five seconds back: clear of the last thought's span, so no overlap is told (UNIT-229).
t2 = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(seconds=5)
for i, (src, text) in enumerate([("urn:zone:tavern:bard:", "Once there lived Ragnar the Red"),
                                 ("urn:zone:tavern:fire:", "The fire crackles in the hearth."),
                                 ("85705989", "hello?")]):
    at = t2 + timedelta(milliseconds=300 * i)
    publish("hearing_events", "/senses/hearing", "speechrecog.recognition-complete", "hs-demo",
            {"session_id": "hs-demo", "request_id": f"who-{i}", "completion_cause": "success", "text": text,
             "language": "en", "input_type": "speech", "source": src,
             "started_at": iso(at), "ended_at": iso(at + timedelta(milliseconds=200))})
thread_entries(3)
third = get(MODEL + "/requests")[2]["messages"][-3:]
lines = [m["texts"][0] for m in third]
print("third request, new moments:", lines)
check(lines == [f'[{t2:%H:%M:%S}.000 hearing, bard] "Once there lived Ragnar the Red"',
                f'[{t2:%H:%M:%S}.300 hearing, fire] "The fire crackles in the hearth."',
                f'[{t2:%H:%M:%S}.600 hearing, voice 1] "hello?"'],
      "three sources told apart: two by the names they gave, a voice by a number")

# Repeats (UNIT-161): a look around in an unchanged room sees the same scene
# again, told as a state (is_state, UNIT-258); the brain drops it — no tick, nothing remembered.
def look(n, at):
    publish("sight_events", "/senses/sight", "sightrecog.recognition-complete", "sg-demo",
            {"session_id": "sg-demo", "request_id": f"look-{n}", "completion_cause": "success",
             "input_type": "video", "text": "a shop, shelves and a clock", "source": "urn:space:shop:interier:", "is_state": True,
             "started_at": iso(at), "ended_at": iso(at),
             "frame": {"sha256": sha, "space": "sight", "name": "sg-demo.obs-1.change.jpg",
                       "content_type": "image/jpeg", "at": iso(at)}})


t4 = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(seconds=5)
look(1, t4)
thread_entries(4)
look(2, t4 + timedelta(milliseconds=500))
time.sleep(4)  # past settle and max wait: a tick would have fired
check(len(get(MODEL + "/requests")) == 4 and get(BRAIN + "/health")["counts"]["repeats"] == 1,
      "the same scene seen again: a repeat, counted, no new thought")
_, es = thread_entries(4)
# a percept is remembered as its line, "[time sense, sender] …"; the fake
# model's thought echoes the lines it was given, so it is not counted
check(sum(1 for e in es for b in e.get("content", []) if (b.get("text") or "").startswith("[")
          and "a shop, shelves" in b["text"]) == 1,
      "the scene remembered once")

counts = get(BRAIN + "/health")["counts"]
print("health counts:", counts)
check(counts["thoughts"] == 4 and counts["ignored"] >= 1, "the type it does not read counted, not thought about")
# Its passports (UNIT-213): one brain.thought per thought on its own stream.
def xlen(stream, want):
    """The stream's length once it is want (a passport follows memory), or as it is after 5 s."""
    for _ in range(20):
        n = int(command("XLEN", stream)[1:])
        if n == want:
            break
        time.sleep(0.25)
    return n


check(xlen("brain_self_events", 4) == 4, "four brain.thought on brain_self_events")
# Reframe (UNIT-136): a brain whose policy reframes, at a door that holds
# each request for seconds as a person at a seat would.
def put(url, obj):
    req = u.Request(url, data=json.dumps(obj).encode(), method="PUT", headers={"Content-Type": "application/json"})
    return json.load(u.urlopen(req))


put(BRAIN + "/brains/slow", {"senses": ["slow_events"], "recall": 0,
                             "policy": {"model_url": MODEL + "/slow/v1", "model": "seat", "timeout": "30s", "reframe": True}})
t3 = datetime.now(timezone.utc).replace(microsecond=0)
publish("slow_events", "/senses/hearing", "speechrecog.recognition-complete", "hs-slow",
        {"session_id": "hs-slow", "request_id": "slow-1", "completion_cause": "success", "text": "anybody here?",
         "input_type": "speech", "started_at": iso(t3), "ended_at": iso(t3 + timedelta(milliseconds=500))})
for _ in range(40):
    if get(MODEL + "/slow/requests"):
        break
    time.sleep(0.25)
check(len(get(MODEL + "/slow/requests")) == 1, "the slow door holds the first thought")
t4 = t3 + timedelta(seconds=2)
publish("slow_events", "/senses/hearing", "speechrecog.recognition-complete", "hs-slow",
        {"session_id": "hs-slow", "request_id": "slow-2", "completion_cause": "success", "text": "I am here.",
         "input_type": "speech", "started_at": iso(t4), "ended_at": iso(t4 + timedelta(milliseconds=500))})
for _ in range(80):
    slow = get(MODEL + "/slow/requests")
    if len(slow) == 2 and get(BRAIN + "/brains/slow")["counts"]["thoughts"] == 1:
        break
    time.sleep(0.25)
for r in slow:
    print("slow door:", json.dumps(r))
check(len(slow) == 2 and slow[0]["withdrawn"] and not slow[1]["withdrawn"],
      "the first thought withdrawn at the door, the second answered")
check([m["texts"][0] for m in slow[0]["messages"][1:]] == [f'[{t3:%H:%M:%S}.000 hearing] "anybody here?"'],
      "the withdrawn request had the old words only")
check([m["texts"][0] for m in slow[1]["messages"][1:]] == [f'[{t3:%H:%M:%S}.000 hearing] "anybody here?"',
                                                          f'[{t4:%H:%M:%S}.000 hearing] "I am here."'],
      "the request framed anew carries the old words and the new")
slow_counts = get(BRAIN + "/brains/slow")["counts"]
print("slow brain counts:", slow_counts)
check(slow_counts["reframed"] == 1 and slow_counts["withdrawn"] == 0 and slow_counts["thoughts"] == 1,
      "counted reframed, one thought")
check(xlen("brain_slow_events", 2) == 2,
      "brain_slow_events: a brain.no-thought (reframed) and a brain.thought")
lines = [json.loads(l) for l in open("/logs/brain.log") if l.startswith("{")]
check(any(l.get("msg") == "no thought: new percepts, the thought withdrawn to be framed anew" for l in lines),
      "the log says the thought was withdrawn to be framed anew")

# Attention (UNIT-228): hearing.speech at reframe, at the slow door. Their
# speech beginning while the model thinks holds the thought; a short «угу»
# from the list releases it (the answer goes on); «Кто это?» withdraws it,
# and the next request is framed with their words.
put(BRAIN + "/brains/attentive", {"senses": ["attentive_events"], "recall": 0,
                                  "attention": "hearing.speech:reframe, hearing.level:next",
                                  "backchannel": {"max": "700ms", "words": 2, "list": {"ru": ["угу", "ага", "да"]}},
                                  "policy": {"model_url": MODEL + "/slow/v1", "model": "attentive", "timeout": "30s"}})
attentive = lambda: [r for r in get(MODEL + "/slow/requests") if r["model"] == "attentive"]
acounts = lambda: get(BRAIN + "/brains/attentive")["counts"]


def said(rid, text, ms):
    """Speech said now, as a sense stamps it: its start, then its words; gives its line's head."""
    at = datetime.now(timezone.utc)
    at = at.replace(microsecond=at.microsecond // 1000 * 1000)
    publish("attentive_events", "/senses/hearing", "speechrecog.start-of-input", "hs-att",
            {"request_id": rid, "input_type": "speech", "started_at": iso(at)})
    time.sleep(0.3)
    publish("attentive_events", "/senses/hearing", "speechrecog.recognition-complete", "hs-att",
            {"request_id": rid, "completion_cause": "success", "text": text, "input_type": "speech", "language": "ru",
             "started_at": iso(at), "ended_at": iso(at + timedelta(milliseconds=ms))})
    return f"[{at:%H:%M:%S}.{at.microsecond // 1000:03d} hearing]"


def wait(cond, tries=80):
    for _ in range(tries):
        if cond():
            return True
        time.sleep(0.25)
    return False


t6 = datetime.now(timezone.utc).replace(microsecond=0)
publish("attentive_events", "/senses/hearing", "speechrecog.recognition-complete", "hs-att",
        {"request_id": "att-1", "completion_cause": "success", "text": "Алло?", "input_type": "speech",
         "language": "ru", "started_at": iso(t6), "ended_at": iso(t6 + timedelta(milliseconds=600))})
check(wait(lambda: len(attentive()) == 1), "the slow door holds the first thought")
uhu = said("att-2", "угу", 300)
check(wait(lambda: acounts()["thoughts"] == 1), "the held answer released: a thought")
c = acounts()
check(c["held"] == 1 and c["released"] == 1 and c["backchannels"] == 1 and c["reframed"] == 0,
      "«угу» judged a backchannel: held, released")
check(wait(lambda: len(attentive()) == 2), "the next thought asked, with the «угу»")
who = said("att-3", "Кто это?", 500)
check(wait(lambda: len(attentive()) == 3 and acounts()["thoughts"] == 2), "«Кто это?» withdraws; framed anew, answered")
reqs = attentive()
for r in reqs:
    print("attentive door:", json.dumps(r, ensure_ascii=False))
check(reqs[1]["withdrawn"] and not reqs[2]["withdrawn"], "the second request withdrawn at the door, the third answered")
check([t for m in reqs[2]["messages"][1:] for t in m["texts"]] == [f'(while you were deciding what to do) {uhu} "угу"',
                                                                     f'{who} "Кто это?"'],
      "the request framed anew carries the «угу», said while the first thought was made (UNIT-229), and their question")
c = acounts()
print("attentive brain counts:", c)
check(c["held"] == 2 and c["released"] == 1 and c["reframed"] == 1, "counted: held twice, released once, reframed once")

# Urgency (UNIT-257): an orchestra. Every signal comes through plain hearing
# or sight, named by its source; no channel is set to anything, the events
# say how soon they call for a reaction. The brain thinks at the slow door
# and speaks through a body that goes on speaking until it is cut.
put(BRAIN + "/brains/listener", {"senses": ["hall_events"], "recall": 0, "body": MODEL + "/body", "keep": "60s",
                                 "policy": {"model_url": MODEL + "/slow/v1", "model": "listener", "timeout": "30s"}})
listener = lambda: [r for r in get(MODEL + "/slow/requests") if r["model"] == "listener"]
told = lambda r: " | ".join(t for m in r["messages"][1:] for t in m["texts"])
acts = lambda: get(MODEL + "/body/acts")


def signal(sense, resource, source, text, urgency=None):
    at = iso(datetime.now(timezone.utc))
    data = {"request_id": str(uuid.uuid4()), "completion_cause": "success", "text": text, "input_type": "sound",
            "source": f"urn:hall:{source}:", "started_at": at, "ended_at": at}
    if urgency:
        data["urgency"] = urgency
    publish("hall_events", "/senses/" + sense, resource + ".recognition-complete", "hall", data)


signal("hearing", "soundrecog", "violin", "a violin begins")
check(wait(lambda: len(listener()) == 1), "the violin is thought about")
signal("hearing", "soundrecog", "foil", "foil rustles on the left", "low")
time.sleep(1.5)
check(len(listener()) == 1 and not listener()[0]["withdrawn"], "the foil (low) waits: the thought goes on")
signal("sight", "sightrecog", "conductor", "the conductor waves", "high")
check(wait(lambda: len(listener()) == 2, 12) and wait(lambda: listener()[0]["withdrawn"], 12),
      "the conductor (high) starts the thought over")
check(all(w in told(listener()[1]) for w in ("violin", "foil", "conductor")),
      "framed anew with the violin, the foil that waited and the conductor")
check(wait(lambda: len(acts()) == 1), "the brain speaks")
publish("hall_events", "/senses/hearing", "speechrecog.start-of-input", "hall",
        {"request_id": "neighbour-1", "input_type": "speech", "started_at": iso(datetime.now(timezone.utc))})
signal("sight", "sightrecog", "conductor", "the conductor waves", "high")
time.sleep(1)
check(not acts()[0]["done"], "the conductor again (high): what is being said goes on")
shot = time.time()
signal("hearing", "soundrecog", "back", "shots behind you", "critical")
check(wait(lambda: acts()[0]["cancelled"], 12), "the shot (critical) cuts it short")
check(wait(lambda: len(listener()) == 3, 12), "and is thought about at once, a neighbour's phrase still open")
print(f"from the shot to the next thought asked: {time.time() - shot:.2f}s")
check("shots behind you" in told(listener()[2]) and "the conductor waves" in told(listener()[2]),
      "that thought has the shot, and the conductor who waited: the same words twice from a named source, "
      "no repeat (UNIT-258)")
c = get(BRAIN + "/brains/listener")["counts"]
print("listener brain counts:", c)
check(c["repeats"] == 0, "an occurrence is never a repeat")
check(c["reframed"] == 1 and c["interrupted"] == 1, "counted: one thought started over, one act interrupted")
u.urlopen(u.Request(BRAIN + "/brains/listener", method="DELETE"))

# Acts in a row (UNIT-273, UNIT-278): the bound is the policy's, over the
# spec's (1), and the model never stops by itself.
restless_policy = {"model_url": MODEL + "/restless/v1", "model": "restless", "timeout": "30s"}
put(BRAIN + "/brains/restless", {"senses": ["restless_events"], "body": MODEL + "/restless", "keep": "60s",
                              "policy": {**restless_policy, "acts_in_row": 4}})
restless = lambda: get(MODEL + "/restless/requests")


def shown(text):
    at = iso(datetime.now(timezone.utc))
    publish("restless_events", "/senses/sight", "sightrecog.recognition-complete", "restless",
            {"request_id": str(uuid.uuid4()), "completion_cause": "success", "text": text, "input_type": "description",
             "source": "urn:thing:phone:", "is_state": True, "started_at": at, "ended_at": at})


def asked(n):
    """n requests, and no more come."""
    ok = wait(lambda: len(restless()) >= n, 12)
    time.sleep(1.5)
    return ok and len(restless()) == n


shown("Anna: hello")
check(asked(2) and restless()[1]["messages"][-1]["role"] == "tool",
      "it goes on from its act's answer, and stops when the same act is answered the same")
shown("Anna: where are you?")
check(asked(4), "a message on the phone in hand is thought about, and gone on from again")
c = get(BRAIN + "/brains/restless")["counts"]
check(c["went_on"] == 2 and c["rows_repeated"] == 2 and c["rows_bounded"] == 0, "counted: two rows ended by a repeat")
put(BRAIN + "/brains/restless/policy", {**restless_policy, "acts_in_row": 1})
shown("Anna: well?")
check(asked(5), "the policy at acts_in_row 1: one act, and still")
check(get(BRAIN + "/brains/restless")["counts"]["acts"] == 5, "the same brain, changed alive")
u.urlopen(u.Request(BRAIN + "/brains/restless", method="DELETE"))

# Recall in steps (UNIT-283): two entries a thought, its percept and itself, and
# the join before them; what is recalled is 1, 3, 5, 7, 9 entries, then cut.
put(BRAIN + "/brains/elder", {"senses": ["elder_events"], "keep": "60s", "recall": 9, "recall_low": 4,
                              "policy": {"model_url": MODEL + "/v1", "model": "elder", "timeout": "30s"}})
elder = lambda: [r for r in get(MODEL + "/requests") if r["model"] == "elder"]


def elder_told(n, text, source, state=False):
    """One percept, and its thought (the n-th) remembered."""
    at = iso(datetime.now(timezone.utc))
    publish("elder_events", "/senses/sight", "sightrecog.recognition-complete", "elder",
            {"request_id": str(uuid.uuid4()), "completion_cause": "success", "text": text, "input_type": "description",
             "source": source, "is_state": state, "started_at": at, "ended_at": at})
    return wait(lambda: get(BRAIN + "/brains/elder")["counts"]["thoughts"] >= n, 40) and not time.sleep(0.3)


ROOM = ("a kitchen, a table by the window", "urn:space:flat:kitchen:")
check(elder_told(1, *ROOM, state=True), "the elder sees the kitchen")
for n in range(2, 8):
    check(elder_told(n, f"day {n}", "urn:hall:calendar:"), f"day {n}")
shared = []
for before, now in zip(elder(), elder()[1:]):
    a, b = before["messages"][:-1], now["messages"]
    shared.append(a == b[:len(a)])
print("each request begins as the one before:", shared)
check(shared == [True, True, True, True, False, True], "it stands still, is cut once, and stands again")
thoughts = [l for l in map(json.loads, (l for l in open("/logs/brain.log") if l.startswith("{")))
            if l.get("msg") == "thought" and l.get("brain") == "elder"]
print("recalled:", [l["recalled"] for l in thoughts], "cached:", [l["cached_tokens"] for l in thoughts],
      "of:", [l["prompt_tokens"] for l in thoughts])
check([l["recalled"] for l in thoughts] == [1, 3, 5, 7, 9, 6, 8], "never over 9 entries")
check([l["cached_tokens"] for l in thoughts] == [0, 2, 4, 6, 8, 1, 8], "the log tells what the cache gave")
# Forgotten (UNIT-282): the kitchen, unchanged, told on day 1.
check("kitchen" not in json.dumps(elder()[-1]["messages"]), "the kitchen is out of the recall")
check(elder_told(8, *ROOM, state=True) and "kitchen" in elder()[-1]["messages"][-1]["texts"][0],
      "looking around, the elder sees the kitchen again")
publish("elder_events", "/senses/sight", "sightrecog.recognition-complete", "elder",
        {"request_id": "again", "completion_cause": "success", "text": ROOM[0], "input_type": "description",
         "source": ROOM[1], "is_state": True, "started_at": iso(datetime.now(timezone.utc))})
time.sleep(2)
c = get(BRAIN + "/brains/elder")["counts"]
check(len(elder()) == 8 and c["told_again"] == 1 and c["repeats"] == 1, "and once more: a repeat, no thought")
u.urlopen(u.Request(BRAIN + "/brains/elder", method="DELETE"))

# Tick (UNIT-214): a brain whose hearing does not start thoughts. What it
# hears accumulates, kept for minutes; a cue on a stream of its own (a
# director's) starts the thought that carries it all, in perception order.
put(BRAIN + "/brains/quiet", {"senses": ["quiet_events", "quiet_cues"], "recall": 0, "tick": "hearing:no",
                              "keep": "4s,hearing:5m", "buffer_max": 256, "max_wait": "1s",
                              "policy": {"model_url": MODEL + "/v1", "model": "quiet", "images": False}})
quiet_requests = lambda: [r for r in get(MODEL + "/requests") if r["model"] == "quiet"]
t5 = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(seconds=30)
heard = []
for i in range(5):
    at = t5 + timedelta(seconds=5 * i)
    text = f"line {i} of the call"
    publish("quiet_events", "/bodies/q/hearing", "speechrecog.recognition-complete", "q",
            {"request_id": f"q-{i}", "completion_cause": "success", "text": text, "input_type": "speech",
             "started_at": iso(at), "ended_at": iso(at + timedelta(seconds=1))})
    heard.append(f'[{at:%H:%M:%S}.000 hearing] "{text}"')
time.sleep(3)  # past settle and max wait: a channel that starts thoughts would have ticked
check(quiet_requests() == [] and get(BRAIN + "/brains/quiet")["buffered"] == 5,
      "a quiet channel accumulates: five percepts buffered, no thought")
cue_at = t5 + timedelta(seconds=28)
publish("quiet_cues", "/director/cue", "cuerecog.recognition-complete", "q",
        {"request_id": "cue-1", "completion_cause": "success", "text": "decide now: the reflexes cannot tell",
         "started_at": iso(cue_at), "ended_at": iso(cue_at)})
for _ in range(40):
    if quiet_requests():
        break
    time.sleep(0.25)
qr = quiet_requests()
check(len(qr) == 1, "the cue started one thought")
texts = [t for m in qr[0]["messages"][1:] for t in m["texts"]]
print("the cue's thought was sent:", texts)
check(texts == heard + [f"[{cue_at:%H:%M:%S}.000 cue] decide now: the reflexes cannot tell"],
      "the thought carries what was heard, in perception order, then the cue")
check(get(BRAIN + "/brains/quiet")["buffered"] == 0, "nothing left waiting")

# The form of a line (UNIT-260): a brain that writes what it perceives its own
# way, in the time of the place it is in. It moves from Tokyo to Kolkata alive,
# is made anew by another prompt, and a voice new to it gets a new number.
traveller = {"senses": ["road_events"], "timezone": "Asia/Tokyo", "prompt": "be a traveller", "max_wait": "1s",
             "form": {"time": "%a %H:%M", "channels": {"hearing": {"with_sender": "at {time} you hear {sender}: {what}"}}},
             "policy": {"model_url": MODEL + "/v1", "model": "traveller", "images": False}}
put(BRAIN + "/brains/traveller", traveller)
road = lambda: [r for r in get(MODEL + "/requests") if r["model"] == "traveller"]
sent = lambda r: [t for m in r["messages"][1:] for t in m["texts"]]


def said_on_the_road(n, ssrc, text):
    """Five seconds back, clear of the last thought; the moment it was said."""
    at = datetime.now(timezone.utc) - timedelta(seconds=5)
    publish("road_events", "/bodies/t/hearing", "speechrecog.recognition-complete", "t",
            {"request_id": f"road-{n}", "completion_cause": "success", "text": text, "input_type": "speech",
             "source": ssrc, "started_at": iso(at), "ended_at": iso(at)})
    check(wait(lambda: len(road()) == n), f"thought {n} on the road")
    return at


def remembered_by(name, want):
    """Until the brain's thread holds want percepts: memory follows the thought."""
    who = get(f"{BRAIN}/brains/{name}")["subject"]
    def percepts():
        ts = get(f"{THREADS}/threads?member={who}")
        return [e for e in get(f"{THREADS}/threads/{ts[0]['id']}/entries")
                if e["sender"] != who and e["kind"] == "create"] if ts else []
    check(wait(lambda: len(percepts()) == want), f"{name} remembers {want} percept(s)")
    return percepts()


local = lambda at, **off: f"{at + timedelta(**off):%a %H:%M}"
at1 = said_on_the_road(1, "1111", "is it voice 9 again?")
tokyo = f'at {local(at1, hours=9)} you hear voice 1: "is it voice 9 again?"'
check(sent(road()[0]) == [tokyo], f"in Tokyo's time, in its own form: {tokyo}")
named = lambda block: {k: v for k, v in block["data"].items() if k != "id"}  # the id is the event's
kept = remembered_by("traveller", 1)[0]["content"]
print("remembered:", json.dumps(kept))
check(kept[0]["text"] == tokyo and kept[1]["type"] == "data" and named(kept[1]) == {"sender": "voice 1"},
      "memory holds the line as shown, and beside it whom it names")
put(BRAIN + "/brains/traveller/timezone", "Asia/Kolkata")
check(get(BRAIN + "/brains/traveller")["spec"]["timezone"] == "Asia/Kolkata"
      and get(BRAIN + "/brains/traveller")["counts"]["thoughts"] == 1, "moved to Kolkata, the same brain")
at2 = said_on_the_road(2, "1111", "namaste")
second = sent(road()[1])
print("the second thought was sent:", second)
check(second[0] == tokyo and second[-1] == f'at {local(at2, hours=5, minutes=30)} you hear voice 1: "namaste"',
      "the new line in Kolkata's time, the recalled one in Tokyo's, as written")
check(not any("urn:units" in t for t in second), "the note in memory is not told to the model")
remembered_by("traveller", 2)
put(BRAIN + "/brains/traveller", {**traveller, "prompt": "be another traveller"})
at3 = said_on_the_road(3, "2222", "hello")
check(sent(road()[2])[-1] == f'at {local(at3, hours=9)} you hear voice 2: "hello"',
      "made anew, a new voice is voice 2: not 1, which memory holds, nor 10, which somebody only said")
# Two bards in two towns (UNIT-262): bard and bard 2, and so again when the
# brain is made anew and perceives the second first.
remembered_by("traveller", 3)
sofia, tokyo_bard = "urn:space:sofia:bard:", "urn:space:tokyo:bard:"
at4 = said_on_the_road(4, sofia, "Ragnar sailed west")
remembered_by("traveller", 4)
at5 = said_on_the_road(5, tokyo_bard, "The moon is up")
bard2 = f'at {local(at5, hours=9)} you hear bard 2: "The moon is up"'
fifth = sent(road()[4])
check(f'at {local(at4, hours=9)} you hear bard: "Ragnar sailed west"' in fifth and fifth[-1] == bard2,
      "another bard in another town is bard 2")
kept = remembered_by("traveller", 5)[-1]["content"]
check(named(kept[1]) == {"sender": "bard 2", "source": tokyo_bard}, "memory holds whom bard 2 names")
put(BRAIN + "/brains/traveller", traveller)
at6 = said_on_the_road(6, tokyo_bard, "The moon is down")
check(sent(road()[5])[-1] == f'at {local(at6, hours=9)} you hear bard 2: "The moon is down"',
      "made anew, he is bard 2 still, though perceived first")
check(not any("urn:" in t for t in sent(road()[5])), "no urn is told to the model")
u.urlopen(u.Request(BRAIN + "/brains/traveller", method="DELETE"))

# Letting go (UNIT-220): the quiet brain's groups are destroyed on both its
# streams; its own stream, with its passport, expires after the retention.
u.urlopen(u.Request(BRAIN + "/brains/quiet", method="DELETE"))
check(command("XINFO", "GROUPS", "quiet_events") == b"*0\r\n" and command("XINFO", "GROUPS", "quiet_cues") == b"*0\r\n",
      "let go: no group left on the streams it read")
ttl = int(command("PTTL", "brain_quiet_events")[1:])
check(23 * 3600_000 < ttl <= 24 * 3600_000, "its own stream expires in 24h (BRAIN_STREAM_RETENTION's default)")
print("OK")
EOF
