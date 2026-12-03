// Package dtmf finds in-band DTMF digits (ITU-T Q.23) in 16 kHz mono audio.
// It knows samples and times only: no session, no events, no I/O.
//
// Each 20 ms block, every 10 ms, is run through Goertzel filters at the
// eight DTMF frequencies and at the second harmonic of the strongest row
// and column. A block holds a digit when all of these hold:
//
//   - energy: the row and the column tone are each at least MinAmplitude;
//   - twist: the column (high group) is at most ReverseTwist above the row,
//     the row at most NormalTwist above the column (a line loses highs);
//   - relative peak: no other row, no other column within RelativePeak of
//     the strongest one;
//   - tone to total: the two tones are at least ToneToTotal of the block's
//     energy, so a voice whose harmonics fall on a row and a column, with
//     the rest of its harmonics beside them, is not a digit (talk-off).
//     A tone 1.5% off its frequency (Q.24's tolerance) still holds about
//     0.7 of a block, the synthetic vowels of the tests at most 0.39;
//   - second harmonic: neither tone has a second harmonic within
//     SecondHarmonic of it: a DTMF tone is a sine, a voice is a pulse train;
//   - a filled block: the block's two halves differ by at most HalfRatio in
//     energy, so a block that only grazes a tone's edge does not count and
//     a tone's length is told by the blocks it fills.
//
// A digit begins once it has held for MinTone and ends once no block has
// held it for MinGap, so a tone that drops out for a block is one digit, and
// the same key pressed twice needs a pause between. With the defaults, at
// every phase against the blocks: a tone of 20 ms or less is never a digit,
// one of 40 ms always is; a dropout of 20 ms or less never parts a tone, a
// pause of 40 ms always does.
//
// Why 16 kHz: it is what every payload type becomes inside hearing (C5 §4),
// so the detector is written once and sees PCMU, PCMA and L16 alike. The DTMF
// band and its second harmonics (697–3266 Hz) are well inside it. The linear
// 8→16 kHz interpolation costs at most ~1.2 dB at 1633 Hz, which lands on the
// normal-twist side, the side the limit is wide on.
package dtmf

import (
	"math"
	"time"
)

// Rate is the sample rate the detector works at.
const Rate = 16000

// Block is one analysis block: 20 ms, 50 Hz bins, wide enough apart for the
// nearest DTMF frequencies (697 and 770 Hz, 73 Hz apart).
const Block = 320

// Hop is the step between blocks: 10 ms.
const Hop = 160

// Rows and Cols are the DTMF low and high group frequencies (Q.23).
var (
	Rows = [4]float64{697, 770, 852, 941}
	Cols = [4]float64{1209, 1336, 1477, 1633}
)

// Keys is the keypad, by row and column.
var Keys = [4][4]byte{
	{'1', '2', '3', 'A'},
	{'4', '5', '6', 'B'},
	{'7', '8', '9', 'C'},
	{'*', '0', '#', 'D'},
}

// Freqs is the row and the column of a key; ok is false for anything else.
func Freqs(key byte) (row, col float64, ok bool) {
	for r := range Keys {
		for c := range Keys[r] {
			if Keys[r][c] == key {
				return Rows[r], Cols[c], true
			}
		}
	}
	return 0, 0, false
}

// Params are the detector's guards. Zero fields take the defaults.
type Params struct {
	MinTone        time.Duration // a tone shorter than this is no digit; default 40 ms
	MinGap         time.Duration // a pause shorter than this does not end a tone; default 40 ms
	MinAmplitude   float64       // each tone's peak amplitude, int16 scale; default 400 (≈ -38 dBFS)
	NormalTwist    float64       // dB the row may be above the column; default 8
	ReverseTwist   float64       // dB the column may be above the row; default 4
	RelativePeak   float64       // dB another tone of a group must be below the strongest; default 8
	ToneToTotal    float64       // share of the block's energy the two tones must hold; default 0.55
	SecondHarmonic float64       // dB a tone's second harmonic must be below it; default 8
	HalfRatio      float64       // dB the two halves of a block may differ by; default 6
}

func (p Params) withDefaults() Params {
	def := func(v *float64, d float64) {
		if *v <= 0 {
			*v = d
		}
	}
	if p.MinTone <= 0 {
		p.MinTone = 40 * time.Millisecond
	}
	if p.MinGap <= 0 {
		p.MinGap = 40 * time.Millisecond
	}
	def(&p.MinAmplitude, 400)
	def(&p.NormalTwist, 8)
	def(&p.ReverseTwist, 4)
	def(&p.RelativePeak, 8)
	def(&p.ToneToTotal, 0.55)
	def(&p.SecondHarmonic, 8)
	def(&p.HalfRatio, 6)
	return p
}

// Change is a digit beginning or ending.
type Change struct {
	Digit byte
	// Start is when the tone began, to within a hop (10 ms).
	Start time.Time
	// End is when it was last heard; on a beginning, so far.
	End time.Time
	// Ended is false when the digit began, true when it ended.
	Ended bool
}

// Detector finds digits in one stream. It is not safe for concurrent use.
type Detector struct {
	p Params
	// needHits blocks in a row make a digit; needMiss blocks without it end it.
	needHits, needMiss int
	// thresholds as power ratios
	normal, reverse, peak, harm, half, minPow float64
	coefRow, coefCol                          [4]float64
	coefRow2, coefCol2                        [4]float64

	buf      []int16
	bufStart time.Time // the time of buf[0]
	next     time.Time // the time of the sample after the last one pushed
	started  bool

	on              byte // the digit sounding now, 0 for none
	onStart, onEnd  time.Time
	miss            int
	cand            byte
	candHits        int
	candStart, cEnd time.Time
	scratch         []float64
}

// New makes a detector with p's guards.
func New(p Params) *Detector {
	p = p.withDefaults()
	d := &Detector{p: p}
	hop := time.Second * Hop / Rate
	blk := time.Second * Block / Rate
	// A tone of MinTone fills at least this many blocks whole (one at its
	// start, one every hop after, until the last that ends inside it).
	d.needHits = max(1, int((p.MinTone-blk)/hop)+1)
	// A pause of MinGap leaves at least this many blocks unfilled; a dropout
	// of under three quarters of it never does.
	d.needMiss = max(1, int(p.MinGap/hop))
	db := func(x float64) float64 { return math.Pow(10, x/10) }
	d.normal, d.reverse = db(p.NormalTwist), db(p.ReverseTwist)
	d.peak, d.harm, d.half = db(p.RelativePeak), db(p.SecondHarmonic), db(p.HalfRatio)
	d.minPow = p.MinAmplitude * p.MinAmplitude
	coef := func(f float64) float64 { return 2 * math.Cos(2*math.Pi*f/Rate) }
	for i := range 4 {
		d.coefRow[i], d.coefCol[i] = coef(Rows[i]), coef(Cols[i])
		d.coefRow2[i], d.coefCol2[i] = coef(2*Rows[i]), coef(2*Cols[i])
	}
	d.scratch = make([]float64, Block)
	return d
}

// Push takes samples whose first one is at first and returns the digits
// that began or ended in them, in order. A jump forward in time (a sender
// that suppressed silence) is a pause: the tone before it ends there.
func (d *Detector) Push(pcm []int16, first time.Time) []Change {
	var out []Change
	if d.started && first.Sub(d.next) > time.Second*Hop/Rate {
		// No audio between d.next and first: whatever was sounding stopped.
		out = d.flush(out)
	}
	if !d.started || len(d.buf) == 0 {
		d.bufStart = first
		d.started = true
	}
	d.buf = append(d.buf, pcm...)
	d.next = first.Add(time.Duration(len(pcm)) * time.Second / Rate)
	for len(d.buf) >= Block {
		blockStart := d.bufStart
		blockEnd := blockStart.Add(time.Second * Block / Rate)
		key := d.block(d.buf[:Block])
		out = d.step(out, key, blockStart, blockEnd)
		d.buf = d.buf[Hop:]
		d.bufStart = d.bufStart.Add(time.Second * Hop / Rate)
	}
	return out
}

// Now is the time just after the last sample pushed.
func (d *Detector) Now() time.Time { return d.next }

// Sounding says whether a digit is sounding now.
func (d *Detector) Sounding() bool { return d.on != 0 }

// End ends whatever is sounding: the stream stopped.
func (d *Detector) End() []Change {
	return d.flush(nil)
}

func (d *Detector) flush(out []Change) []Change {
	if d.on != 0 {
		out = append(out, Change{Digit: d.on, Start: d.onStart, End: d.onEnd, Ended: true})
	}
	d.on, d.miss, d.cand, d.candHits = 0, 0, 0, 0
	d.buf = d.buf[:0]
	return out
}

// step advances the digit state by one block's verdict (0: no digit).
func (d *Detector) step(out []Change, key byte, start, end time.Time) []Change {
	if d.on != 0 {
		if key == d.on {
			d.miss = 0
			d.onEnd = end
			return out
		}
		d.miss++
		if d.miss >= d.needMiss {
			out = append(out, Change{Digit: d.on, Start: d.onStart, End: d.onEnd, Ended: true})
			d.on, d.miss = 0, 0
		}
	}
	switch key {
	case 0:
		d.cand, d.candHits = 0, 0
		return out
	case d.cand:
		d.candHits++
		d.cEnd = end
	default:
		d.cand, d.candHits, d.candStart, d.cEnd = key, 1, start, end
	}
	if d.on == 0 && d.candHits >= d.needHits {
		d.on, d.onStart, d.onEnd, d.miss = d.cand, d.candStart, d.cEnd, 0
		// The same tone goes on: it is this digit, not a new candidate.
		d.cand, d.candHits = 0, 0
		out = append(out, Change{Digit: d.on, Start: d.onStart, End: d.onEnd})
	}
	return out
}

// goertzel is the power of x at the frequency of coef, scaled to the
// squared amplitude of a sine at that frequency.
func goertzel(x []float64, coef float64) float64 {
	var s1, s2 float64
	for _, v := range x {
		s1, s2 = v+coef*s1-s2, s1
	}
	p := s1*s1 + s2*s2 - coef*s1*s2
	n := float64(len(x))
	return 4 * p / (n * n)
}

// block says which key one block holds, 0 for none.
func (d *Detector) block(pcm []int16) byte {
	x := d.scratch
	var e1, e2 float64
	for i, s := range pcm {
		v := float64(s)
		x[i] = v
		if i < Block/2 {
			e1 += v * v
		} else {
			e2 += v * v
		}
	}
	total := (e1 + e2) / Block // mean square
	if total < d.minPow {      // two tones of MinAmplitude hold minPow between them
		return 0
	}
	if e1 > e2*d.half || e2 > e1*d.half {
		return 0
	}
	var rows, cols [4]float64
	r, c := 0, 0
	for i := range 4 {
		rows[i] = goertzel(x, d.coefRow[i])
		cols[i] = goertzel(x, d.coefCol[i])
		if rows[i] > rows[r] {
			r = i
		}
		if cols[i] > cols[c] {
			c = i
		}
	}
	R, C := rows[r], cols[c]
	if R < d.minPow || C < d.minPow {
		return 0
	}
	if C > R*d.reverse || R > C*d.normal {
		return 0
	}
	for i := range 4 {
		if i != r && rows[i]*d.peak > R {
			return 0
		}
		if i != c && cols[i]*d.peak > C {
			return 0
		}
	}
	// A sine of amplitude A has mean square A²/2.
	if (R+C)/2 < d.p.ToneToTotal*total {
		return 0
	}
	if goertzel(x, d.coefRow2[r])*d.harm > R || goertzel(x, d.coefCol2[c])*d.harm > C {
		return 0
	}
	return Keys[r][c]
}
