#!/usr/bin/env python3
"""Likeness of a scene and of a deed, asked of any /v1/embeddings door.

    python3 compare.py http://localhost:8099/v1 [--prefix "query: "]

Each case has a text, one that is like it in other words, and three that share
its words and are not like it. Three rows: the scene; the deed by the whole
sentence; the deed by its name alone ("carry away what is shared").

  own    the like one is nearer than its three distractors
  pool   it is the nearest of the whole set's 160 texts
  MRR    mean of 1/place in that pool
  AUC    how often a like pair is closer than an unlike one, over all pairs of
         all cases: whether one threshold could serve
  like, unlike   mean cosines

Prefixes are the engine's work; --prefix is for a door that puts none.
Standard library only.
"""

import argparse
import json
import math
import os
import time
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))


def embed(url, texts, prefix=""):
    out, model = [], ""
    for i in range(0, len(texts), 4):
        body = json.dumps({"model": "compare", "input": [prefix + t for t in texts[i:i + 4]]}).encode()
        req = urllib.request.Request(url + "/embeddings", data=body, headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(req, timeout=120) as r:
            a = json.load(r)
        out += [d["embedding"] for d in sorted(a["data"], key=lambda d: d["index"])]
        model = a["model"]
    return model, [[x / math.hypot(*v) for x in v] for v in out]


def measure(cases, emb):
    """cases: (query, like, [unlike]) texts; emb: text -> vector of length 1."""
    cos = lambda a, b: sum(x * y for x, y in zip(emb[a], emb[b]))
    pool = [t for _, like, unlike in cases for t in [like, *unlike]]
    own = first = mrr = 0.0
    likes, unlikes = [], []
    for query, like, unlike in cases:
        s = cos(query, like)
        others = [cos(query, t) for t in unlike]
        place = 1 + sum(cos(query, t) > s for t in pool)
        own += s > max(others)
        first += place == 1
        mrr += 1 / place
        likes.append(s)
        unlikes += others
    auc = sum((p > n) + (p == n) / 2 for p in likes for n in unlikes) / (len(likes) * len(unlikes))
    return {"n": len(cases), "own": int(own), "pool": int(first), "mrr": mrr / len(cases), "auc": auc,
            "like": sum(likes) / len(likes), "unlike": sum(unlikes) / len(unlikes)}


def load(name):
    with open(os.path.join(HERE, name + ".jsonl"), encoding="utf-8") as f:
        return [json.loads(line) for line in f if line.strip()]


def sets():
    scene, deed = load("scene"), load("deed")
    yield "scene", [(c["query"], c["like"], c["unlike"]) for c in scene]
    for label, k in (("deed, whole", 0), ("deed, named", 1)):
        yield label, [(c["query"][k], c["like"][k], [u[k] for u in c["unlike"]]) for c in deed]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("url")
    ap.add_argument("--prefix", default="")
    a = ap.parse_args()
    for label, cases in sets():
        texts = sorted({t for q, l, u in cases for t in [q, l, *u]})
        t0 = time.monotonic()
        model, vecs = embed(a.url, texts, a.prefix)
        ms = (time.monotonic() - t0) * 1000 / len(texts)
        m = measure(cases, dict(zip(texts, vecs)))
        print(f"{model} | {label:11s} | own {m['own']}/{m['n']} | pool {m['pool']}/{m['n']} | MRR {m['mrr']:.2f} | "
              f"AUC {m['auc']:.2f} | like {m['like']:.2f} unlike {m['unlike']:.2f} | {ms:.0f} ms a text", flush=True)


if __name__ == "__main__":
    main()
