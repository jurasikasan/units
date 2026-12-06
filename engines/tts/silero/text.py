"""Pure text helpers for the Silero engine.

Imports only the standard library, on purpose: the check gate (check.sh) runs
on an image with no third-party packages, and a test that imports server.py
would drag in torch. Keep it that way — if a helper needs a runtime
dependency, it belongs in server.py, not here.
"""

import re

# The letters each language is written in, per the "Supported alphabets"
# table of the silero-models README for the v5 CIS models, keyed by the BCP 47
# code /voices reports. Azerbaijani and Uzbek take Latin and Cyrillic;
# Armenian and Georgian their own scripts (the model transliterates them
# internally). Chuvash adds the Latin look-alikes ă ĕ ç ÿ that Chuvash text
# is commonly typed with — Silero's own Chuvash sample is written so.
ALPHABETS = {
    # The README's Latin row writes the schwa as Cyrillic ә; Azerbaijani Latin
    # text (Silero's own sample "Mən") uses Latin ə, U+0259. Both kept.
    "az": "abcçdeәəfgğhxıijkqlmnoöprsştuüvyz" "абвгғдеәжзиыјкҝлмноөпрстуүфхһчҹш",
    "hy": "աբգդեզէըթժիլխծկհձղճմյնշոչպջռսվտրցւփքօֆև",
    "ba": "абвгдежзийклмнопрстуфхцчшщъыьэюяёғҙҡңҫүһәө",
    "be": "абвгдежзйклмнопрстуфхцчшыьэюяёіў",
    "ka": "აბგდევზთიკლმნოპჟრსტუფქღყშჩცძწჭხჯჰ",
    "kbd": "абвгдежзийклмнопрстуфхцчшщъыьэюяёӏ",
    "kk": "абвгдежзийклмнопрстуфхцчшщыьэюяіғқңүұһәө",
    "xal": "абвгдежзийклмнопрстуфхцчшщъыьэюяҗңүһәө",
    "ky": "абвгдежзийклмнопрстуфхцчшыьэюяёңүө",
    "mdf": "абвгдежзийклмнопрстуфхцчшщъыьэюяё",
    "ru": "абвгдеёжзийклмнопрстуфхцчшщъыьэюя",
    "tg": "абвгдежзийклмнопрстуфхчшъэюяёғқҳҷӣӯ",
    "tt": "абвгдежзийклмнопрстуфхцчшъыьэюяҗңүһәө",
    "udm": "абвгдежзийклмнопрстуфхцчшщъыьэюяёӝӟӥӧӵ",
    "uz": "абвгдежзийклмнопрстуфхцчшъьэюяёўғқҳ" "abcdefghijklmnopqrstuvxyz",
    "uk": "абвгґдеєжзиіїйклмнопрстуфхцчшщьюя",
    "kjh": "абвгдежзийклмнопрстуфхцчшщъыьэюяёіғңҷӧӱ",
    "cv": "абвгдежзийклмнопрстуфхцчшщъыьэюяёҫӑӗӳ" "ăĕçÿ",
    "myv": "абвгдежзийклмнопрстуфхцчшщъыьэюяё",
    "sah": "абвгдежзийклмнопрстуфхцчшщъыьэюяёҕҥүһө",
}

# Silero's stress mark: a "+" before the stressed vowel, "к+ошка".
STRESS_MARK = "+"

_multi_space = re.compile(r" {2,}")


def clean(text: str, lang: str) -> str:
    """Drop every letter that is not in lang's alphabet; keep everything else.

    Only letters go: digits, punctuation, the stress mark and spaces stay.
    The voice decides the language, so a Latin word in Russian text is a word
    the voice cannot read, and English sent to a Russian voice cleans to no
    letters at all — the caller's 400, as it was before v5.
    """
    alphabet = ALPHABETS[lang]
    # [:1]: "İ".lower() is "i" plus a combining dot, two characters.
    kept = "".join(
        ch for ch in text if not ch.isalpha() or ch.lower()[:1] in alphabet
    )
    return _multi_space.sub(" ", kept).strip()


def has_letters(text: str) -> bool:
    return any(ch.isalpha() for ch in text)


def needs_accentor(text: str, lang: str, stressed: dict) -> bool:
    """True when the engine must place the stress marks itself.

    Only for languages the model expects stress in (stressed: lang →
    accentor), and only when the caller sent none: one "+" anywhere means the
    caller stressed the text, and it is passed as sent, never stressed twice.
    """
    return lang in stressed and STRESS_MARK not in text


MAX_CHARS = 200  # safe margin under Silero's limit; the real limit is unmeasured


def chunk(text: str, max_chars: int = MAX_CHARS) -> list[str]:
    """Split text into chunks of at most max_chars.

    Prefers sentence boundaries; a sentence longer than max_chars is split at
    word boundaries so no chunk ends mid-word (the only exception is a single
    token longer than max_chars, which has no boundary to cut at).
    """
    chunks, current = [], ""
    for sentence in re.split(r"(?<=[.!?…])\s+", text):
        sentence = sentence.strip()
        if not sentence:
            continue
        if len(current) + len(sentence) + 1 <= max_chars:
            current = (current + " " + sentence).strip()
        else:
            if current:
                chunks.append(current)
            parts = _split_long(sentence, max_chars)
            chunks.extend(parts[:-1])
            current = parts[-1]
    if current:
        chunks.append(current)
    return chunks


def _split_long(sentence: str, max_chars: int) -> list[str]:
    """Split an over-limit sentence at word boundaries.

    Greedy: cut at the last space strictly before max_chars. Joining the
    parts with a single space reproduces the input.
    """
    parts = []
    while len(sentence) > max_chars:
        cut = sentence.rfind(" ", 0, max_chars)
        if cut <= 0:
            cut = max_chars  # single token longer than max_chars — no boundary exists
        parts.append(sentence[:cut])
        sentence = sentence[cut:].lstrip(" ")
    if sentence:
        parts.append(sentence)
    return parts
