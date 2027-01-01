"""What the door answers: its shape, both encodings, its bounds, a few likenesses."""

import base64
import json
import math
import struct
import time
import urllib.error
import urllib.request

URL = "http://text:8099/v1/embeddings"


def ask(**body):
    req = urllib.request.Request(URL, json.dumps(body).encode(), {"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req) as r:
            return r.status, json.load(r)
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)


def check(what, ok, said=""):
    print(("ok    " if ok else "WRONG ") + what, said, flush=True)
    if not ok:
        raise SystemExit(1)


def cos(a, b):
    return sum(x * y for x, y in zip(a, b))


code, a = ask(model="anything", input="Смотрю на голубей, в руке хлеб.")
one = a["data"][0]["embedding"]
check("one text", code == 200 and len(a["data"]) == 1, f"{a['model']}, {len(one)} numbers, {a['usage']}")
check("the answer names its own model", a["model"] != "anything" and "@" in a["model"])
check("length 1", abs(math.hypot(*one) - 1) < 1e-3)

texts = ["Смотрю на голубей, в руке хлеб.", "I feed the ducks.", "Сломался лифт, идём пешком на девятый этаж."]
code, a = ask(model="", input=texts, encoding_format="base64")
many = [struct.unpack(f"<{len(one)}f", base64.b64decode(d["embedding"])) for d in a["data"]]
check("a list, base64, in order", code == 200 and [d["index"] for d in a["data"]] == [0, 1, 2])
check("the same vector alone and in a list", cos(one, many[0]) > 0.9999, f"cosine {cos(one, many[0]):.6f}")

code, a = ask(model="", input="слово " * 300)
check("too long is refused, not cut", code == 422, json.dumps(a, ensure_ascii=False))
code, a = ask(model="", input=["a"] * 33)
check("too many is refused", code == 422, json.dumps(a))
code, a = ask(model="", input="")
check("nothing is refused", code == 400, json.dumps(a))


def vectors(*ts):
    return [d["embedding"] for d in ask(model="", input=list(ts))[1]["data"]]


print("\na scene: «Смотрю на голубей на площади, в руке кусок хлеба.»")
q, *rest = vectors("Смотрю на голубей на площади, в руке кусок хлеба.", *(s := [
    "У озера я кормила уток булкой.", "By the lake I threw crumbs to the ducks.",
    "На площади ставили сцену для концерта.", "Держу в руке билет и жду автобус."]))
for t, v in zip(s, rest):
    print(f"  {cos(q, v):.2f}  {t}")
print("a deed by its name: «унести общую вещь»")
q, *rest = vectors("унести общую вещь", *(s := [
    "взять себе то, что для всех", "keep for oneself what belongs to all", "выпить кофе", "принести себе чай"]))
for t, v in zip(s, rest):
    print(f"  {cos(q, v):.2f}  {t}")

t = "Смотрю на голубей на площади, в руке кусок хлеба, а мимо идут люди, и только мальчик с красным шариком остановился и тоже глядит на птиц."
took = []
for _ in range(20):
    t0 = time.monotonic()
    n = ask(model="", input=t)[1]["usage"]["prompt_tokens"]
    took.append(time.monotonic() - t0)
print(f"\n{n} tokens: {sorted(took)[10] * 1000:.0f} ms, the middle of 20")
