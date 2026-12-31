# silent

A voice that makes no sound, behind OpenAI's speech API: a text is answered
at once with a WAV of silence as long as the text takes to say. For a phrase
whose words go to those who hear it by another way (body CONTRACT §2.7, "In
words") while nobody listens to its sound: speaking plays it as any other, so
its pace, its pauses, where it is cut and what was `spoken` of it are as aloud,
and no engine synthesises anything. Go's standard library, a few megabytes.

```bash
docker build -t silent .
docker run -p 8000:8000 silent
curl -o hi.wav http://localhost:8000/v1/audio/speech -H 'Content-Type: application/json' \
  -d '{"model":"silent","voice":"any","input":"Good evening, is it still snowing?"}'
```

It stands where every engine does: a model of the router's named `silent`
(LiteLLM: `openai/silent`, `api_base: http://silent:8000/v1`), asked for by
speaking as the voice `silent_any`. A cache in front of it gives nothing.

## HTTP (:8000)

```
POST /v1/audio/speech {"model","input","voice":"any","response_format"?} → audio/wav
GET  /v1/audio/voices → {"voices":[{"id":"any","langs":[]}]}
GET  /health → {"status","engine"}
```

16-bit mono at 8 kHz; `model` and `speed` are not read; another `voice`, no
`input` or a `response_format` other than `wav` is a 400, a request over 64 KiB
a 413. A text with no letter or digit is no time at all.

## The pace

| Of the text | Time |
|---|---|
| once, when there is anything to say | 0.52 s |
| a pause inside it: `. , ; : ! ? … —` between words | 0.41 s |
| a letter | 0.073 s |
| a kana, a Han character, a Hangul syllable | 0.175 s |
| a digit | 0.71 s |

Fitted by least squares to 57 phrases in 15 languages as zonos3's native voices
said them (route_tester's lines, 0.7 to 9.7 s each): 49 come out within a
quarter of the real length, and all of them together the same. There is no
voice per language: what told was how much one written character says, and
the languages written in letters came out alike (7 to 14 letters a second,
short phrases slower, for the once-only half second). Of the glyphs only
Japanese was measured; Chinese and Korean are taken to be like it. Voices
differ more than languages do: one Swedish voice took 5.9 s for a phrase another
said in 4.3.

## Tests

`bash check.sh`. In a whole world: `space/showcase/silent.yaml`.
