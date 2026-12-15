// The cache key: the speech request with its fields sorted, so the same
// request spelled another way (key order, spaces, \u escapes) is the same
// key, and a warm-up list written by hand meets what a client marshals.
// Its `input` is taken as said, not as typed: typographic quotes, dashes and
// the ellipsis as their plain kin, whitespace runs one space, trimmed. Case
// and . ? ! , : ; stay, they are read aloud differently. Only the key: the
// upstream gets the text as asked. A text already plain keys as before.
// Anything that is not one JSON object gets no key and is not cached.

function sorted(v) {
    if (Array.isArray(v)) {
        return v.map(sorted);
    }
    if (v !== null && typeof v === 'object') {
        var out = {};
        Object.keys(v).sort().forEach(function (k) { out[k] = sorted(v[k]); });
        return out;
    }
    return v;
}

// What the voice reads the same, made one spelling. No NFC: this image's njs
// has no String.prototype.normalize.
function spoken(text) {
    return text
        .replace(/[\u201C\u201D\u201E\u00AB\u00BB]/g, '"')  // “ ” „ « »
        .replace(/[\u2018\u2019]/g, "'")                      // ‘ ’
        .replace(/[\u2013\u2014\u2212]/g, '-')                // – — −
        .replace(/\u2026/g, '...')                             // …
        .replace(/[ \t\n\v\f\r\u00A0\u1680\u2000-\u200A\u2028\u2029\u202F\u205F\u3000]+/g, ' ')
        .replace(/^ | $/g, '');
}

function parsed(r) {
    var text = r.requestText;
    if (!text) {
        return null; // no body, or one that went to a file: never a key
    }
    try {
        var v = JSON.parse(text);
        return (v !== null && typeof v === 'object' && !Array.isArray(v)) ? v : null;
    } catch (e) {
        return null;
    }
}

// The request, canonical; empty when there is nothing to cache by.
function key(r) {
    var v = parsed(r);
    if (!v) {
        return '';
    }
    if (typeof v.input === 'string') {
        v.input = spoken(v.input);
    }
    return JSON.stringify(sorted(v));
}

// "1" when the request must not be cached: no key, or a stream asked for.
function skip(r) {
    var v = parsed(r);
    return (!v || v.stream_format === 'sse') ? '1' : '';
}

export default { key, skip, spoken };
