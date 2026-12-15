// key.js under the image's own njs: `njs -p <dir of key.js> key_test.js`
// (check.sh runs it in the built image). A failure throws and exits non-zero.
import k from 'key.js';

var failed = 0;
function ok(cond, what) {
    if (!cond) {
        failed++;
        console.log('FAIL ' + what);
    }
}
function req(input, extra) {
    var v = { model: 'zonos3', voice: 'ru_vera', input: input };
    Object.keys(extra || {}).forEach(function (f) { v[f] = extra[f]; });
    return { requestText: JSON.stringify(v) };
}
function key(input, extra) { return k.key(req(input, extra)); }

// The key before UNIT-221, verbatim: a text already plain must keep it.
function sortedBefore(v) {
    if (Array.isArray(v)) {
        return v.map(sortedBefore);
    }
    if (v !== null && typeof v === 'object') {
        var out = {};
        Object.keys(v).sort().forEach(function (f) { out[f] = sortedBefore(v[f]); });
        return out;
    }
    return v;
}
function keyBefore(text) {
    try {
        var v = JSON.parse(text);
        return (v !== null && typeof v === 'object' && !Array.isArray(v)) ? JSON.stringify(sortedBefore(v)) : '';
    } catch (e) {
        return '';
    }
}

// Said the same: one entry.
[
    ['“Hello —  world…”', '"Hello - world..."'],
    ['Hello —  world…', 'Hello - world...'],
    ['  Hello, world!\n', 'Hello, world!'],
    ['«Алло» – это я', '"Алло" - это я'],
    ['„Ja“, sagte er', '"Ja", sagte er'],
    ['it’s ‘fine’', "it's 'fine'"],
    ['5 − 3', '5 - 3'],
    ['a\t\tb c　d', 'a b c d'],
].forEach(function (p) {
    ok(key(p[0]) === key(p[1]), 'one entry: ' + JSON.stringify(p[0]) + ' and ' + JSON.stringify(p[1]));
    ok(k.spoken(p[0]) === p[1], 'spoken(' + JSON.stringify(p[0]) + ') = ' + JSON.stringify(k.spoken(p[0])));
});

// Read differently: two entries.
[
    ['Hello.', 'Hello?'],
    ['Hello.', 'Hello!'],
    ['Hello', 'Hello,'],
    ['Wait: now', 'Wait; now'],
    ['NATO', 'nato'],
    ['US', 'us'],
    ['Hello', 'Hello world'],
].forEach(function (p) {
    ok(key(p[0]) !== key(p[1]), 'two entries: ' + JSON.stringify(p[0]) + ' and ' + JSON.stringify(p[1]));
});

// A text already plain keeps today's key, byte for byte, whatever the fields.
[
    req('Алло, здравствуйте!').requestText,
    '{"model": "zonos3", "voice": "ru_vera", "input": "Алло? Вы меня слышите?"}',
    '{"input": "Хорошо, до свидания.", "voice": "ru_vera", "model": "zonos3", "response_format": "wav"}',
    '{ "input" : "\\u0410\\u043b\\u043b\\u043e", "voice":"ru_vera",  "model":"zonos3", "speed": 1.0 }',
    req('Say "yes" - or \'no\'... fine.', { instructions: 'slowly — calm' }).requestText,
    '{"model":"zonos3","voice":"ru_vera","input":"x","stream_format":"sse"}',
    '{"model":"zonos3","voice":"ru_vera","input":42}',
    '{"model":"zonos3","voice":"ru_vera"}',
].forEach(function (text) {
    ok(k.key({ requestText: text }) === keyBefore(text), 'key as before for ' + text);
});

// Only input: another field is keyed as it comes.
ok(key('x', { instructions: 'a — b' }) !== key('x', { instructions: 'a - b' }), 'instructions not normalised');

// No key without one JSON object, as before.
['', 'not json', '[1,2]', 'null'].forEach(function (text) {
    ok(k.key({ requestText: text }) === '', 'no key for ' + JSON.stringify(text));
});

if (failed) {
    throw new Error(failed + ' failed');
}
console.log('key_test: ok');
