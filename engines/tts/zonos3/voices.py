"""Our voice ids over ZONOS3-Mini's default voices. Standard library only, so
check.sh can test it without fastapi in the executor's image.

A voice id is `<lang>_<preset>` (`ru_wyatt`, `en_savannah`): the preset is one
of upstream's 27 default voices (gguf/voices/ at the pinned revision), the
language is one the model card declares. The voice decides the language, as in
silero: there is no detection and no language field in the request.

ZONOS3 is a cloning model: any preset can read any declared language. Upstream
ships presets for ten languages only, so a language without one is read by a
stand-in pair, the American English presets savannah (f) and wyatt (m), with
an accent nobody has measured yet. Proper reference voices for those languages
are a separate question (UNIT-190): when one lands under voices/, it is a
native preset of its language like any other.
"""

import hashlib
import os
import re

# The model card's `language:` list (README.md at the pinned revision), BCP 47.
DECLARED = (
    "en fr es de it pt nl pl ru sv tr uk cs da fi el hu no ro sk bg zh ja ko ar he vi id th tl "
    "ms ka hi bn ta te mr gu kn ml pa or ur"
).split()

# Our tag -> upstream's `language` code (registries/languages.json, `server`).
# It only picks the text normalizer; the model reads the language from the text.
_UPSTREAM_CODE = {"en": "en_us", "fr": "fr_fr", "pt": "pt_br", "zh": "cmn"}

# The directory names of gguf/voices/ -> the language its clips speak.
_DIR_LANG = {
    "English": "en", "French": "fr", "German": "de", "Hindi": "hi", "Italian": "it",
    "Korean": "ko", "Mandarin Chinese": "zh", "Portuguese": "pt", "Spanish": "es",
    "Telugu": "te",
}

STAND_INS = ("savannah", "wyatt")

AUDIO_EXT = (".wav", ".mp3", ".ogg", ".flac")

# Gender is the second-to-last field of upstream's stems: Cillian_en-Irish_M_1.
_STEM = re.compile(r"^(?P<name>[A-Za-z]+)_.*_(?P<g>[MF])_\d+$")


def upstream_code(lang: str) -> str:
    return _UPSTREAM_CODE.get(lang, lang)


def upstream_id(rel_path: str) -> str:
    """The id zonos3-server gives a default voice: sha1 of its path relative to
    --tts-default-voices-dir, first 16 hex digits (checked against
    gguf/voices/README.md at the pinned revision)."""
    return "default_" + hashlib.sha1(rel_path.encode("utf-8")).hexdigest()[:16]


class Preset:
    def __init__(self, rel_path: str):
        stem = os.path.splitext(os.path.basename(rel_path))[0]
        m = _STEM.match(stem)
        if not m:
            raise ValueError(f"voice file {rel_path!r} is not <Name>_<style>_<M|F>_<n>")
        d = os.path.dirname(rel_path)
        if d not in _DIR_LANG:
            raise ValueError(f"voice file {rel_path!r}: unknown language directory {d!r}")
        self.name = m.group("name").lower()
        self.gender = "male" if m.group("g") == "M" else "female"
        self.lang = _DIR_LANG[d]
        self.rel_path = rel_path
        self.upstream_id = upstream_id(rel_path)


def scan(voices_dir: str) -> dict:
    """{preset name: Preset} for every audio clip under voices_dir."""
    presets = {}
    for root, _, files in os.walk(voices_dir):
        for f in sorted(files):
            if not f.endswith(AUDIO_EXT):
                continue
            rel = os.path.relpath(os.path.join(root, f), voices_dir)
            p = Preset(rel)
            if p.name in presets:
                raise ValueError(f"two presets named {p.name!r}: {presets[p.name].rel_path}, {rel}")
            presets[p.name] = p
    return presets


class Voice:
    """One id of GET /v1/audio/voices: a preset reading one language."""

    def __init__(self, lang: str, preset: Preset):
        self.id = f"{lang}_{preset.name}"
        self.lang = lang
        self.preset = preset
        self.native = preset.lang == lang
        self.gender = preset.gender


def build(presets: dict) -> dict:
    """{voice id: Voice}: every preset in its own language, and the stand-ins
    in each declared language that has no preset of its own."""
    voices = {}
    native_langs = {p.lang for p in presets.values()}
    for p in presets.values():
        v = Voice(p.lang, p)
        voices[v.id] = v
    stand_ins = [presets[n] for n in STAND_INS if n in presets]
    for lang in DECLARED:
        if lang in native_langs:
            continue
        for p in stand_ins:
            v = Voice(lang, p)
            voices[v.id] = v
    return voices


def resolve(voices: dict, voice_id: str):
    """(Voice, None) or (None, the 400 message)."""
    v = voices.get(voice_id)
    if v is not None:
        return v, None
    lang, sep, _ = voice_id.partition("_")
    if sep and re.fullmatch(r"[a-z]{2,3}", lang) and lang not in DECLARED:
        return None, (f"language {lang!r} is not one ZONOS3-Mini declares; "
                      "it would be guessed, not spoken (see GET /v1/audio/voices)")
    return None, f"unknown voice {voice_id!r} (see GET /v1/audio/voices)"
