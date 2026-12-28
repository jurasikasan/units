"""Our voice ids over ZONOS3-Mini's default voices. Standard library only, so
check.sh can test it without fastapi in the executor's image.

A voice id is `<lang>_<preset>` (`ru_wyatt`, `en_savannah`): the preset is one
of upstream's 27 default voices (gguf/voices/ at the pinned revision), the
language is one the model card declares. The voice decides the language, as in
silero: there is no language field in the request. One thing is read from the
text, its script: English given to a voice of a language not written in Latin
is read as English, in the same voice (reading, UNIT-246).

ZONOS3 is a cloning model: any preset can read any declared language. Upstream
ships presets for ten languages; ours (voices/ in this unit) add ru, uk and
bg (UNIT-192), pl, nl, ar, ja, el, he, sv, da, cs, hu, ro, id and tl
(UNIT-211), and a woman's voice to fr, which has a man's upstream. A language with no preset is read by
a stand-in pair, the American English presets savannah (f) and wyatt (m), with
an accent: in ru, uk and bg route_tester heard short phrases come out as
babble with English fragments, which is why those have native presets now.

Where each preset comes from and under what licence is in voices/SOURCES,
one `<path>|<source>|<licence>` line per clip of ours; upstream's own presets
have no line and take UPSTREAM_SOURCE.
"""

import hashlib
import os
import re
import unicodedata

# The model card's `language:` list (README.md at the pinned revision), BCP 47.
DECLARED = (
    "en fr es de it pt nl pl ru sv tr uk cs da fi el hu no ro sk bg zh ja ko ar he vi id th tl "
    "ms ka hi bn ta te mr gu kn ml pa or ur"
).split()

# Our tag -> upstream's `language` code (registries/languages.json, `server`).
# It only picks the text normalizer; the model reads the language from the text.
_UPSTREAM_CODE = {"en": "en_us", "fr": "fr_fr", "pt": "pt_br", "zh": "cmn"}

# The declared languages not written in Latin letters. Their normalizers spell a
# Latin text letter by letter ("S, O, R, R, Y"), so such a text is never theirs.
NOT_LATIN = frozenset("ru uk bg el zh ja ko ar he hi th ka bn ta te mr gu kn ml pa or ur".split())

# The directory names of gguf/voices/ -> the language its clips speak.
_DIR_LANG = {
    "English": "en", "French": "fr", "German": "de", "Hindi": "hi", "Italian": "it",
    "Korean": "ko", "Mandarin Chinese": "zh", "Portuguese": "pt", "Spanish": "es",
    "Telugu": "te",
    # Ours (voices/ in this unit), not upstream's.
    "Russian": "ru", "Ukrainian": "uk", "Bulgarian": "bg",
    "Polish": "pl", "Dutch": "nl", "Arabic": "ar",
    "Japanese": "ja", "Greek": "el", "Hebrew": "he", "Swedish": "sv", "Danish": "da",
    "Czech": "cs", "Hungarian": "hu", "Romanian": "ro", "Indonesian": "id", "Tagalog": "tl",
}

# Upstream's 27 presets: what gguf/voices/README.md says of them, and the
# repository's licence, since neither says more (README "Pins and licence").
UPSTREAM_SOURCE = ("Zyphra/ZONOS3-Mini gguf/voices/", "Apache-2.0")
SOURCES_FILE = "SOURCES"

# Languages whose presets are all ours: each needs a SOURCES line. fr has both
# kinds, so a clip of ours there without its line is caught by test_voices.py.
OURS = tuple("ru uk bg pl nl ar ja el he sv da cs hu ro id tl".split())

STAND_INS = ("savannah", "wyatt")

AUDIO_EXT = (".wav", ".mp3", ".ogg", ".flac")

# Gender is the second-to-last field of upstream's stems: Cillian_en-Irish_M_1.
_STEM = re.compile(r"^(?P<name>[A-Za-z]+)_.*_(?P<g>[MF])_\d+$")


def upstream_code(lang: str) -> str:
    return _UPSTREAM_CODE.get(lang, lang)


def modes(voice, text: str) -> tuple:
    """zonos3-server's short_text for the first try and for the one after a try
    that made nothing. A word or two (five letters where words are not spaced)
    is made in the short-text mode, anything longer alone: over 305 sentences of
    three to five words the mode understood none better, but it does speak the
    few that are silent alone, "אני מבינה אתכם." every time (UNIT-254)."""
    if voice.lang in ("ja", "zh", "th") and not latin_only(text):
        short = sum(c.isalpha() for c in text) <= 5
    else:
        short = len(text.split()) <= 2
    return ("auto", "off") if short else ("off", "auto")


def heads(heads_dir: str, langs) -> dict:
    """{upstream's language code: its alignment heads file} for langs. With them
    zonos3-server follows the reading, which its short-text mode needs: a text of
    one or two words is made with a pause and a sentence after it, and cut before
    the sentence (UNIT-254). A language without a file is a bug, not a language
    whose short words quietly come out as nothing."""
    out = {}
    for lang in sorted(langs):
        name = "zonos3_mini_heads.json" if lang == "en" else f"zonos3_mini_heads_{lang}.json"
        path = os.path.join(heads_dir, name)
        if not os.path.isfile(path):
            raise ValueError(f"no alignment heads for {lang!r}: {path}")
        out[upstream_code(lang)] = path
    return out


def latin_only(text: str) -> bool:
    """Whether text has letters and all of them are Latin."""
    letters = [c for c in text if c.isalpha()]
    return bool(letters) and all(unicodedata.name(c, "").startswith("LATIN") for c in letters)


def reading(voice, text: str):
    """(upstream's language code, whether the clip's codes go in front) for a
    voice reading text. A Latin-only text in a voice whose language is not
    written in Latin is taken for English; one letter of another script and it
    is the voice's own language. Read so, a preset keeps its codes in front:
    ru_vera with only its embedding garbled the English words (UNIT-246)."""
    if voice.lang in NOT_LATIN and latin_only(text):
        return upstream_code("en"), True
    return upstream_code(voice.lang), voice.native


def upstream_id(rel_path: str) -> str:
    """The id zonos3-server gives a default voice: sha1 of its path relative to
    --tts-default-voices-dir, first 16 hex digits (checked against
    gguf/voices/README.md at the pinned revision)."""
    return "default_" + hashlib.sha1(rel_path.encode("utf-8")).hexdigest()[:16]


def read_sources(path: str) -> dict:
    """{clip path relative to voices/: (source, licence)} from a SOURCES file;
    {} when there is none."""
    out = {}
    if not os.path.exists(path):
        return out
    with open(path, encoding="utf-8") as f:
        for n, line in enumerate(f, 1):
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            parts = [x.strip() for x in line.split("|")]
            if len(parts) != 3 or not all(parts):
                raise ValueError(f"{path}:{n}: not <path>|<source>|<licence>")
            out[parts[0]] = (parts[1], parts[2])
    return out


class Preset:
    def __init__(self, rel_path: str, source=UPSTREAM_SOURCE):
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
        self.source, self.licence = source


def scan(voices_dir: str) -> dict:
    """{preset name: Preset} for every audio clip under voices_dir. A clip
    named in SOURCES must exist, and SOURCES must name each clip of a language
    upstream does not ship: a voice of ours with no stated origin is a bug."""
    sources = read_sources(os.path.join(voices_dir, SOURCES_FILE))
    presets = {}
    for root, _, files in os.walk(voices_dir):
        for f in sorted(files):
            if not f.endswith(AUDIO_EXT):
                continue
            rel = os.path.relpath(os.path.join(root, f), voices_dir)
            p = Preset(rel, sources.get(rel, UPSTREAM_SOURCE))
            if p.lang in OURS and rel not in sources:
                raise ValueError(f"voice file {rel!r} has no line in {SOURCES_FILE}")
            if p.name in presets:
                raise ValueError(f"two presets named {p.name!r}: {presets[p.name].rel_path}, {rel}")
            presets[p.name] = p
    missing = sorted(set(sources) - {p.rel_path for p in presets.values()})
    if missing:
        raise ValueError(f"{SOURCES_FILE} names clips that are not there: {missing}")
    return presets


class Voice:
    """One id of GET /v1/audio/voices: a preset reading one language."""

    def __init__(self, lang: str, preset: Preset):
        self.id = f"{lang}_{preset.name}"
        self.lang = lang
        self.preset = preset
        self.native = preset.lang == lang
        self.gender = preset.gender
        self.source = preset.source
        self.licence = preset.licence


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
