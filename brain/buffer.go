package brain

import (
	"sort"
	"sync/atomic"
	"time"
)

// Counts is what the brain dropped or did, by reason; read on GET /health.
type Counts struct {
	Read         atomic.Int64 // stream entries read
	Ignored      atomic.Int64 // types the brain does not read
	Malformed    atomic.Int64 // entries it cannot read as an event
	Duplicates   atomic.Int64 // an event seen before (source + id)
	Gated        atomic.Int64 // dropped at a closed gate
	Empty        atomic.Int64 // recognitions with no words and no frame
	Expired      atomic.Int64 // outlived their channel's term in the buffer
	Overflow     atomic.Int64 // pushed out of a full buffer
	Thoughts     atomic.Int64 // thoughts made
	ModelErrors  atomic.Int64 // ticks the model did not answer
	FrameErrors  atomic.Int64 // frames that could not be fetched
	MemoryErrs   atomic.Int64 // reads or writes of the thread that failed
	Acts         atomic.Int64 // acts done on the body (one per thought at most)
	ActErrors    atomic.Int64 // acts the body refused or that did not reach it
	IgnoredCalls atomic.Int64 // tool calls past the first in one answer
	Skips        atomic.Int64 // answers with tools offered and no call
	BodyErrors   atomic.Int64 // tool lists the body did not give
	Unthought    atomic.Int64 // percepts let go: the body fell asleep
	OwnActs      atomic.Int64 // the body's records of the brain's own acts, passed over
	Withdrawn    atomic.Int64 // thoughts ended by a policy change, or by the body falling asleep, before the answer came
	Reframed     atomic.Int64 // thoughts withdrawn to be framed anew with new percepts
	Repeats      atomic.Int64 // states equal to the last from their source, dropped
	ToldAgain    atomic.Int64 // states equal to the last from their source, that telling out of the recall
	EventErrors  atomic.Int64 // the brain's own events not published (§2.8)
	Held         atomic.Int64 // thoughts held by an input at reframe or interrupt
	Released     atomic.Int64 // holds the judge released: only backchannels came
	Backchannels atomic.Int64 // inputs the judge took for a backchannel
	Interrupted  atomic.Int64 // acts cancelled by an input at interrupt
	WentOn       atomic.Int64 // thoughts started by an act's answer, nothing perceived (§2.5)
	RowsBounded  atomic.Int64 // acts not gone on from: BRAIN_ACTS_IN_ROW reached
	RowsRepeated atomic.Int64 // acts not gone on from: the same call answered the same (§2.5)
	Turns        atomic.Int64 // turns framed for a realtime seat (§2.9)
}

// Snapshot is the counts as a map, for the health answer.
func (c *Counts) Snapshot() map[string]int64 {
	return map[string]int64{
		"read": c.Read.Load(), "ignored": c.Ignored.Load(), "malformed": c.Malformed.Load(),
		"duplicates": c.Duplicates.Load(), "gated": c.Gated.Load(), "empty": c.Empty.Load(),
		"expired": c.Expired.Load(), "overflow": c.Overflow.Load(), "thoughts": c.Thoughts.Load(),
		"model_errors": c.ModelErrors.Load(), "frame_errors": c.FrameErrors.Load(),
		"memory_errors": c.MemoryErrs.Load(), "acts": c.Acts.Load(), "act_errors": c.ActErrors.Load(),
		"ignored_calls": c.IgnoredCalls.Load(), "skips": c.Skips.Load(), "body_errors": c.BodyErrors.Load(),
		"unthought": c.Unthought.Load(), "own_acts": c.OwnActs.Load(), "withdrawn": c.Withdrawn.Load(),
		"reframed": c.Reframed.Load(), "repeats": c.Repeats.Load(), "told_again": c.ToldAgain.Load(), "event_errors": c.EventErrors.Load(),
		"held": c.Held.Load(), "released": c.Released.Load(), "backchannels": c.Backchannels.Load(),
		"interrupted": c.Interrupted.Load(), "went_on": c.WentOn.Load(), "rows_bounded": c.RowsBounded.Load(),
		"rows_repeated": c.RowsRepeated.Load(), "turns": c.Turns.Load(),
	}
}

// Buffers are what is perceived and not yet thought about: one per channel,
// ordered by perception time. They guard the mind against a flood when it comes
// back to what went on without it, so a percept waits by how many newer ones
// its channel has: Max, the oldest pushed out, and a term over that, Keep.
//
// The term is measured on its own channel's clock — the latest ended_at that
// channel has reported — not on the brain's: a sense whose words come seconds
// after what they tell of (a vision model's latency) is not aged by that lag,
// and the last thing heard before a silence is not forgotten for the silence.
type Buffers struct {
	Keep        map[string]time.Duration // per channel
	KeepDefault time.Duration            // any other channel
	Max         int                      // percepts per channel
	Counts      *Counts

	// Missed is how many were let go with no thought made of them since it was
	// last set to 0; the loop's.
	Missed int
	// Done, when set, takes those let go: nothing more will come of them.
	Done func(...Ref)

	bufs  map[string][]Percept
	clock map[string]time.Time
}

// drop lets go of percepts no thought will have, counted under why.
func (b *Buffers) drop(why *atomic.Int64, ps ...Percept) {
	for _, p := range ps {
		p.telling.lost()
	}
	if b.Done != nil {
		b.Done(refsOf(ps)...)
	}
	why.Add(int64(len(ps)))
	b.Missed += len(ps)
}

func (b *Buffers) keep(ch string) time.Duration {
	if d, ok := b.Keep[ch]; ok {
		return d
	}
	return b.KeepDefault
}

// Add keeps p in its channel's buffer, in perception order, and drops what
// is now older than the channel's lifetime.
func (b *Buffers) Add(p Percept) {
	if b.bufs == nil {
		b.bufs, b.clock = map[string][]Percept{}, map[string]time.Time{}
	}
	ch := p.Channel
	if p.Ended.After(b.clock[ch]) {
		b.clock[ch] = p.Ended
	}
	buf := append(b.bufs[ch], p)
	sort.SliceStable(buf, func(i, j int) bool { return buf[i].Started.Before(buf[j].Started) })
	b.bufs[ch] = buf
	b.expire(ch)
	b.bufs[ch] = b.Bound(b.bufs[ch])
}

// Bound keeps the last Max of each channel in ps, which are in the order of
// perception, and lets the older go.
func (b *Buffers) Bound(ps []Percept) []Percept {
	over := map[string]int{}
	for _, p := range ps {
		over[p.Channel]++
	}
	kept := make([]Percept, 0, len(ps))
	for _, p := range ps {
		if over[p.Channel]--; b.Max > 0 && over[p.Channel] >= b.Max {
			b.drop(&b.Counts.Overflow, p)
			continue
		}
		kept = append(kept, p)
	}
	return kept
}

func (b *Buffers) expire(ch string) {
	keep, now := b.keep(ch), b.clock[ch]
	kept := b.bufs[ch][:0]
	for _, p := range b.bufs[ch] {
		if now.Sub(p.Ended) > keep {
			b.drop(&b.Counts.Expired, p)
			continue
		}
		kept = append(kept, p)
	}
	b.bufs[ch] = kept
}

// Len is how many percepts wait, over all channels.
func (b *Buffers) Len() int {
	n := 0
	for _, buf := range b.bufs {
		n += len(buf)
	}
	return n
}

// Any: a percept waits for which it is true.
func (b *Buffers) Any(which func(Percept) bool) bool {
	for _, buf := range b.bufs {
		if anyOf(buf, which) {
			return true
		}
	}
	return false
}

// Take empties every buffer and gives what was in them, ordered by
// perception time (started_at; channel and then arrival break ties).
func (b *Buffers) Take() []Percept {
	var out []Percept
	for ch, buf := range b.bufs {
		out = append(out, buf...)
		delete(b.bufs, ch)
	}
	return byPerception(out)
}

// byPerception orders percepts by started_at; channel and then arrival
// break ties.
func byPerception(out []Percept) []Percept {
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Started.Equal(out[j].Started) {
			return out[i].Started.Before(out[j].Started)
		}
		if out[i].Channel != out[j].Channel {
			return out[i].Channel < out[j].Channel
		}
		return out[i].Received.Before(out[j].Received)
	})
	return out
}

// Bind groups percepts (ordered by perception time) into moments: a percept
// joins the moment before it when it starts within bind of that moment's
// end (overlapping is within) and the moment holds another channel than
// its own. Two percepts of one channel alone are two moments; a percept of
// another channel between them may bind all three.
func Bind(ps []Percept, bind time.Duration) [][]Percept {
	var out [][]Percept
	var end time.Time
	for _, p := range ps {
		if n := len(out); n > 0 && !p.Started.After(end.Add(bind)) && hasOther(out[n-1], p.Channel) {
			out[n-1] = append(out[n-1], p)
			if p.Ended.After(end) {
				end = p.Ended
			}
			continue
		}
		out = append(out, []Percept{p})
		end = p.Ended
	}
	return out
}

func hasOther(moment []Percept, ch string) bool {
	for _, p := range moment {
		if p.Channel != ch {
			return true
		}
	}
	return false
}

// Span is the perception time a set of percepts covers.
func Span(ps []Percept) (start, end time.Time) {
	for i, p := range ps {
		if i == 0 || p.Started.Before(start) {
			start = p.Started
		}
		if i == 0 || p.Ended.After(end) {
			end = p.Ended
		}
	}
	return start, end
}
