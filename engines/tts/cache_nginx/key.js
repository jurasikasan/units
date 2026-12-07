// The cache key: the speech request with its fields sorted, so the same
// request spelled another way (key order, spaces, \u escapes) is the same
// key, and a warm-up list written by hand meets what a client marshals.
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
    return v ? JSON.stringify(sorted(v)) : '';
}

// "1" when the request must not be cached: no key, or a stream asked for.
function skip(r) {
    var v = parsed(r);
    return (!v || v.stream_format === 'sse') ? '1' : '';
}

export default { key, skip };
