"""Two voices in one location, heard in a browser through a tap on a third
one's ear. This script is the application (it makes the bodies, puts them in
the room through space, opens the call and attaches the tap), the page (aiortc,
listening only) and the judge: a second tap brings it the packets as they came
to the ear, and it looks for each voice in what the browser got."""

import asyncio, io, socket, struct, threading, time, urllib.request as u, json, wave

import numpy as np

from caller import Call
from lib import Redis, check, get, heard, send, tool, voice, wait

H, S = "http://bodies:8080", "http://space:8080"
ALONE = "good evening, is this seat taken?"
AT_ONCE = {"ann": "the ship leaves in the morning, when the tide is high.",
           "bob": "somebody has eaten all of the bread and most of the cheese."}


class Ear:
    """A tap of the script's own: every packet and when it came."""

    def __init__(self, port=47000):
        self.s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.s.bind(("0.0.0.0", port))
        self.at = f"{socket.gethostbyname(socket.gethostname())}:{port}"
        self.got = []
        threading.Thread(target=self.listen, daemon=True).start()

    def listen(self):
        while True:
            p = self.s.recv(65536)
            self.got.append((time.time(), p))

    def voice(self, ssrc, since):
        """(when its first packet came, its sound by its timestamps) from since on."""
        mine = [(t, p) for t, p in self.got if t >= since and p[8:12].hex() == ssrc]
        first = struct.unpack("!I", mine[0][1][4:8])[0]
        pcm = np.zeros(48000 * 60)
        end = 0
        for _, p in mine:
            head = 12 + (4 + 4 * struct.unpack("!H", p[14:16])[0] if p[0] & 0x10 else 0)
            x = np.frombuffer(p[head:], ">i2")
            at = (struct.unpack("!I", p[4:8])[0] - first) & 0xFFFFFFFF
            pcm[at:at + len(x)] = x
            end = at + len(x)
        return mine[0][0], pcm[:end]


class Page(Call):
    """The browser stand-in, its sound from a frame on."""

    def pcm(self, frm):
        return np.concatenate(self.heard[frm:]).astype(float)


def find(sound, inside):
    """(where sound lies in inside, in samples; how much of it is there: 1 all, 0 none)."""
    n = 1 << (len(sound) + len(inside)).bit_length()
    x = np.fft.irfft(np.fft.rfft(inside, n) * np.conj(np.fft.rfft(sound, n)), n)[:len(inside)]
    at = int(np.argmax(x))
    return at, float(x[at] / np.dot(sound, sound))


def words_of(pcm):
    """What whisper makes of the browser's own sound."""
    f = io.BytesIO()
    with wave.open(f, "wb") as w:
        w.setnchannels(1); w.setsampwidth(2); w.setframerate(48000)
        w.writeframes(np.clip(pcm, -32768, 32767).astype("<i2").tobytes())
    b = "room-showcase"
    body = (f'--{b}\r\nContent-Disposition: form-data; name="model"\r\n\r\nwhisper\r\n--{b}\r\n'
            'Content-Disposition: form-data; name="file"; filename="a.wav"\r\nContent-Type: audio/wav\r\n\r\n').encode() \
        + f.getvalue() + f"\r\n--{b}--\r\n".encode()
    return json.load(u.urlopen(u.Request("http://whisper:8001/v1/audio/transcriptions", data=body,
                                         headers={"Content-Type": f"multipart/form-data; boundary={b}"}), timeout=60))["text"]


def percept(r, who, said):
    """cat's recognition of said by who, and when it came to her stream."""
    for eid, fields in r.command("XRANGE", "body_cat_events", "-", "+") or []:
        e = dict(zip(fields[::2], fields[1::2]))
        e["data"] = json.loads(e.get("data") or "null")
        if (e["data"] or {}).get("source") == f"urn:body:{who}:" and heard([e], said):
            return int(eid.split("-")[0]) / 1000, e["data"]["text"]
    return None


async def main():
    do = asyncio.to_thread
    r, ids = Redis(), {}
    for n in ("ann", "bob", "cat"):
        code, _ = send("PUT", f"{H}/bodies/{n}", {"senses": ["hearing"], "voice": "piper_ljspeech", "language": "en"})
        check(code == 201, f"{n} is made")
        ids[n] = wait(f"{n}'s ear", lambda: (lambda b: b if b["ears"][0]["sense"] else None)(get(f"{H}/bodies/{n}")))["id"]
    check(send("PUT", f"{S}/locations/room", {"title": "Room"})[0] == 201, "a room")
    for n in ids:
        check(send("PUT", f"{S}/occupants/{n}", {"location": "room", "body": f"{H}/bodies/{n}"})[0] == 201, f"{n} comes in")
    wait("ann and bob to be within cat's hearing", lambda: all("cat" in get(f"{H}/bodies/{n}")["mouth"]["targets"] for n in ("ann", "bob")))

    page = await Page().dial(None)
    ear, taps = Ear(), f"{H}/bodies/cat/ear/taps"
    line_in = f"{page.audio_in[0]}:{page.audio_in[1]}"
    check(send("PUT", f"{taps}/page", {"to": line_in})[0] == 201 and send("PUT", f"{taps}/judge", {"to": ear.at})[0] == 201,
          f"cat's ear is tapped to the call's audio_in, {line_in}, and to the judge")

    # One voice, and how long before its words the sound is there.
    began, mark = time.time(), len(page.heard)
    sounded = {}

    async def first_sound():
        while not any(np.abs(f).max() > 500 for f in page.heard[mark:]):
            await asyncio.sleep(0.005)
        sounded["at"] = time.time()
    watch = asyncio.ensure_future(first_sound())
    out = await do(tool, f"{H}/bodies/ann/mcp", "speak_aloud", {"text": ALONE})
    check(out["listeners"] == 2, "ann speaks, to bob and cat")
    await asyncio.sleep(0.7)
    pcm = page.pcm(mark)
    came, ann = ear.voice(voice(ids["ann"]), began)
    _, part = find(ann, pcm)
    check(part > 0.6, f"the browser got ann's voice as it came to cat's ear ({part:.2f} of it, by correlation)")
    text = await do(words_of, pcm)
    check(heard([{"ce_type": "speechrecog.recognition-complete", "data": {"text": text}}], ALONE), f"and her words are in it: {text!r}")
    at, text = await do(wait, "cat to hear ann", lambda: percept(r, "ann", ALONE), 60)
    await watch
    check(sounded["at"] < at, f"the browser sounded {sounded['at'] - came:.2f} s after ann's first packet, cat's words came after {at - came:.2f} s: {text!r}")

    # Two at once.
    began, mark = time.time(), len(page.heard)
    said = await asyncio.gather(*(do(tool, f"{H}/bodies/{n}/mcp", "speak_aloud", {"text": t}) for n, t in AT_ONCE.items()))
    check(all(o["completion_cause"] == "normal" for o in said), "ann and bob speak at once")
    await asyncio.sleep(0.7)
    pcm, lie = page.pcm(mark), {}
    for n in AT_ONCE:
        came, sound = ear.voice(voice(ids[n]), began)
        at, part = find(sound, pcm)
        lie[n] = (came, at / 48000, len(sound) / 48000)
        check(part > 0.6, f"the browser got {n}'s voice, {part:.2f} of it, {len(sound) / 48000:.1f} s")
    (ca, la, da), (cb, lb, db) = lie["ann"], lie["bob"]
    both = min(la + da, lb + db) - max(la, lb)
    check(both > 1, f"both sound together for {both:.1f} s of it")
    check(abs((lb - la) - (cb - ca)) < 0.05, f"in time with one another: bob {(lb - la) * 1000:+.0f} ms from ann, at the ear {(cb - ca) * 1000:+.0f} ms")
    for n, t in AT_ONCE.items():
        _, text = await do(wait, f"cat to hear {n}", lambda: percept(r, n, t), 60)
        check(True, f"cat's hearing has {n}, as before: {text!r}")

    now = get(f"{H}/bodies/cat")["ears"][0]["taps"]["page"]["counts"]
    check(now["errors"] == now["dropped"] == 0 and now["sent"] == len(ear.got), f"space's reconciles left the tap alone, nothing lost: {now}")
    check(send("DELETE", f"{taps}/page")[0] == 204, "the tap is taken off")
    await asyncio.sleep(0.5)
    mark = len(page.heard)
    await do(tool, f"{H}/bodies/bob/mcp", "speak_aloud", {"text": ALONE})
    check(np.abs(page.pcm(mark)).max() < 200, "bob speaks again, and the browser hears nothing")
    await page.pc.close()
    print("PASS")


if __name__ == "__main__":
    asyncio.run(main())
