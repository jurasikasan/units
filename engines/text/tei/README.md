# engines/text/tei

A text in, a vector out: close for two texts that mean alike, in Russian,
English or across the two, far for two that do not. Hugging Face's
[text-embeddings-inference](https://github.com/huggingface/text-embeddings-inference)
(Apache-2.0) as it comes, on a processor, with
`paraphrase-multilingual-mpnet-base-v2` baked in. The unit is its
configuration, the choice of the model and the proof of both; no code of ours
serves a request.

It measures and decides nothing: what is like enough, and what to do about it,
is the caller's.

## HTTP (:8099)

```
POST /v1/embeddings   {"model": …, "input": "one" | ["several", …], "encoding_format": "float" | "base64"}
  → {"object":"list","data":[{"object":"embedding","index":0,"embedding":[…768 floats]}],
     "model":"paraphrase-multilingual-mpnet-base-v2@4328cf26","usage":{"prompt_tokens":14,"total_tokens":14}}
GET  /health → 200 when it can answer
```

- **The vector** is of length 1, so the cosine of two is their dot product.
  `base64` is the same as little-endian float32.
- **`model` in the answer** is what made the vector, with its revision, whatever
  the request named. Vectors of two models, or of one model with two prefixes,
  are not comparable: keep the name beside each vector.
- **Too long is refused, never cut**: over 128 tokens (some 75 words of
  Russian) the answer is `422`, `inputs must have less than 128 tokens. Given:
  305`, for the whole request. 128 is where the model's authors cut, and it
  is not to be raised: see "Length". A text to be cut is the caller's to cut.
- **Too many is refused**: over `TEXT_MAX_BATCH` texts in a request, `422`. An
  empty text or an empty list, `400`. More than 512 texts waiting at once, `429`.
  An error is `{"message", "code", "type"}`, not wrapped in OpenAI's `error`.
- **Prefixes** ("query:", "passage:") are not for the caller. This model wants
  none; for one that does, `TEXT_PREFIX` puts it before every text, and the
  answer's `model` says so.
- The image's other doors (`/embed`, `/tokenize`, `/metrics`, …) answer too and are
  upstream's, not promised here.

### Behind LiteLLM

```yaml
- model_name: paraphrase-multilingual-mpnet-base-v2@4328cf26
  litellm_params: {model: openai/text, api_base: http://text:8099/v1, api_key: none}
```

LiteLLM puts its own `model_name` in the place of the answer's `model`
(v1.108.0), so name the entry as the engine names itself, or the caller keeps an
alias beside its vectors and a change of model goes unseen. Refusals
pass through with their text and code.

## Config

| env | default | what |
|---|---|---|
| `TEXT_THREADS` | `2` | threads a batch is computed on |
| `TEXT_MAX_BATCH` | `32` | texts in one request |
| `TEXT_BATCH_TOKENS` | `512` | tokens computed at once, which bounds memory; the engine does not start with fewer than the model's own length |
| `TEXT_MODEL_DIR` | `/model` | a sentence-transformers directory; another can be mounted |
| `TEXT_MODEL_NAME` | the baked model's | the answer's `model`; required with another `TEXT_MODEL_DIR` |
| `TEXT_PREFIX` | none | put before every text |

A mounted model with an `onnx/model.onnx` runs on ONNX Runtime, which ignores
`TEXT_THREADS` and takes the processors the container may use: bound those.

Memory: 1.3 GB, at the start as after full batches. The image is 1.8 GB, 1.1 of it the weights.

## Old processors

AVX without AVX2, FMA or F16C is enough. Tried under `qemu-x86_64 -cpu
SandyBridge` (qemu 8.2.2), where a program of ours using AVX2 or FMA dies of an
illegal instruction: the image starts and gives the same vectors as the real
processor does (`showcase/old_cpu.sh`). MKL says there that it falls back to
SSE4.2.

Emulation says nothing of speed, and the old processor itself was not tried. A
bound: with MKL held to SSE4.2 on the laptop the engine is as fast as torch held
the same way (MiniLM 46 and 47 ms, USER2 198 and 198), and torch with MiniLM was measured on an
i7-2860QM at 60 ms for 52 tokens on two threads. This model took 144 ms so held, three times MiniLM, so some 190 ms is to be expected there.

What else serves `/v1/embeddings` on a processor, 2027-01-01, each started with MiniLM under that
emulation:

| | starts on Sandy Bridge | why not |
|---|---|---|
| text-embeddings-inference 1.10.1 | yes | taken: 687 MB, refuses instead of cutting, answers its own name, puts the prefix itself |
| llama.cpp's server b13880 | yes, picks its `sandybridge` backend | a third faster there (34 against 46 ms) and lighter, but answers with the `model` the request named, puts no prefix, and its converter refuses this family's tokenizer without a patch |
| Infinity (`latest-cpu`, November 2026) | yes | 2.6 GB with torch, for the same answer |
| FastEmbed 0.10 | not tried | a library, no server of its own |

## The model

Two written sets of 40 cases each, in [`compare/`](compare/): 28 Russian, 10
English, 2 across the two. A case is a text, one like it in other words,
and three that share its words and are not like it. No line is anybody's.

- **scene**: "I look at the pigeons, bread in my hand" against "at the lake I
  fed the ducks".
- **deed, whole**: "I carry the cafe's cup away, it is everybody's" against "I
  took the library's keyboard home".
- **deed, named**: the same cases by the deed alone, "carry away what is
  shared" against "keep for oneself what belongs to all".

*own*: nearer than its three distractors. *first*: nearest of all 160 texts of
the set. *AUC*: how often a like pair is closer than an unlike one, over all
cases, which is whether one threshold can serve (0.5 is chance).

| model | prefix | scene: own, first, AUC | deed, whole: own, AUC | deed, named: own, first, AUC |
|---|---|---|---|---|
| **paraphrase-multilingual-mpnet-base-v2** | none | 22, 9, 0.76 | 3, 0.27 | 37, 15, 0.96 |
| deepvk/USER2-base | none | 20, 12, 0.78 | 2, 0.21 | 35, 14, 0.93 |
| Alibaba-NLP/gte-multilingual-base | none | 15, 8, 0.71 | 1, 0.18 | 36, 15, 0.97 |
| BAAI/bge-m3 | none | 14, 8, 0.60 | 2, 0.18 | 37, 18, 0.96 |
| google/embeddinggemma-2 | "task: sentence similarity \| query: " | 12, 7, 0.59 | 1, 0.10 | 34, 12, 0.93 |
| paraphrase-multilingual-MiniLM-L12-v2 | none | 15, 4, 0.70 | 0, 0.20 | 35, 10, 0.91 |
| intfloat/multilingual-e5-small | "query: " | 21, 7, 0.69 | 2, 0.32 | 35, 7, 0.90 |
| Qwen/Qwen3-Embedding-0.6B | none | 21, 10, 0.68 | 1, 0.19 | 28, 11, 0.82 |
| ibm-granite/granite-embedding-97m-multilingual-r2 | none | 14, 6, 0.67 | 0, 0.24 | 29, 5, 0.84 |

| model | licence | parameters, M | numbers | 58 tokens, ms | memory |
|---|---|---|---|---|---|
| **mpnet** | Apache-2.0 | 278 | 768 | 66 | 1.3 GB |
| USER2-base | Apache-2.0 | 149 | 768 | 100 | 0.6 GB |
| gte-multilingual-base | Apache-2.0 | 305 | 768 | 100 | 1.4 GB |
| bge-m3 | MIT | 568 | 1024 | 232 | 2.4 GB |
| embeddinggemma-2, its text part | Apache-2.0 | 270 | 768 | 130 | not comparable |
| MiniLM | Apache-2.0 | 118 | 384 | 22 | 0.7 GB |
| e5-small | MIT | 118 | 384 | 23 | 0.7 GB |
| Qwen3-Embedding-0.6B | Apache-2.0 | 596 | 1024 | 464 | 2.3 GB |
| granite-97m-r2 | Apache-2.0 | 97 | 384 | 35 | 0.5 GB |

- mpnet and USER2 lead at scenes, and with gte and bge-m3 at named deeds; between them it is
  noise: of 40 cases four or five are none. This one was taken for what is not noise: it is the fastest of the
  four, and it uses the whole scale (named deeds: like 0.69, unlike 0.37 on average, where
  e5 has 0.87 and 0.83), so a threshold can be set by eye.
- **No model finds a deed by the whole sentence.** All are worse than chance:
  the cup draws the cup. Named apart, the deed is found by nearly all of them. So a caller that
  wants deeds likened has to have them named first.
- A scene is found half the time against hard distractors, and first of 160 in one
  case of four. Good for bringing up candidates, not for deciding.
- Larger is not better here: bge-m3 is first at named deeds (18 against 15, noise) and
  behind at scenes, at three times the time.
- USER2-base without its card's prefix did better than with it (scene AUC 0.78 here; on the first 20 cases
  0.76 against 0.65 with "classification: ").

Measured 2027-01-01 on a Core Ultra 7 155H, two threads, one run (times: the middle of 40), through
text-embeddings-inference, embeddinggemma-2 through llama.cpp's (text-embeddings-inference does not
load it). To repeat against any door:

```bash
python3 compare/compare.py http://localhost:8099/v1
```

### Length

The encoder has room for 512 tokens; its authors trained and cut at 128. Texts
made of several sentences of the sets, to be matched with their likenesses, one
right of four (chance is a quarter):

| tokens, about | right | like / unlike |
|---|---|---|
| 33 | 32 of 48 | 0.46 / 0.31 |
| 82 | 28 of 48 | 0.58 / 0.48 |
| 129 | 33 of 48 | 0.66 / 0.57 |
| 225 | 15 of 32 | 0.76 / 0.71 |
| 321 | 15 of 32 | 0.86 / 0.82 |

Long texts grow alike whatever they say: many short vectors serve better than one
long.

## Showcase

```bash
cd showcase && docker compose up --build --exit-code-from demo demo
```

On a network with no way out: one text, a list in base64, the three refusals,
likenesses of a scene and of a deed, the time of a text.

```bash
cd showcase && ./old_cpu.sh path/to/qemu-x86_64-static
```

The same engine on the emulated old processor, its vectors against the real one's.

## Check

```bash
bash check.sh
```
