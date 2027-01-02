package brain

// Repeats (CONTRACT §3): a state equal to the last its source told is nothing
// new to one who still has that telling before it (UNIT-282). All here is the
// loop's own.

// telling is the last state a source told, and where the telling is.
type telling struct {
	what string
	// waiting: its percept is buffered, or in the thought in flight.
	waiting bool
	// unseen: its percept was let go before any thought took it.
	unseen bool
	// seq is its entry in the thread; 0: it was not written.
	seq int64
	// at is Mind.newly when it was told.
	at int64
}

// lost: the percept was let go with no thought made of it.
func (t *telling) lost() {
	if t != nil {
		t.waiting, t.unseen = false, true
	}
}

// repeat: p tells a state (its sender's word, is_state) equal to the last one
// its source told on its channel — the same text, read and frame, on the same
// visit, times aside — and the mind still has that telling: it waits for the
// next thought, or its entry is in the recall of the request to be made. A
// telling that is out of the recall is told again; but not twice with nothing
// else new perceived between, or an act that brings the room each time would
// go on for ever in a room larger than the recall. The same seen on another
// visit (one of the two went and came back) is new. An event that says nothing
// of it is an occurrence: a drum beaten twice is two, whoever beats it. A
// state with no source has nobody to be compared with, and is never a repeat.
func (m *Mind) repeat(p *Percept) bool {
	if !p.IsState || p.From == "" {
		m.newly++
		return false
	}
	key := p.Channel + "\x00" + p.From
	what := p.Text + "\x00" + p.Read + "\x00" + p.Told + "\x00" + p.Visit + "\x00"
	if p.Frame != nil {
		what += p.Frame.SHA256
	}
	old := m.last[key]
	again := old != nil && old.what == what
	if again && !old.unseen && (old.waiting || m.stillRecalled(old.seq) || old.at == m.newly) {
		return true
	}
	if again {
		m.Counts.ToldAgain.Add(1)
		m.Log.Info("percept: a state told again, its telling is out of the recall", "channel", p.Channel, "source", p.From,
			"request_id", p.RequestID)
	} else {
		m.newly++
	}
	p.telling = &telling{what: what, waiting: true, at: m.newly}
	m.last[key] = p.telling
	return false
}

// stillRecalled: the entry seq will be in the recall of the next request,
// what the thought in flight is about to write counted in.
func (m *Mind) stillRecalled(seq int64) bool {
	return seq > 0 && seq >= m.Cfg.Window().First(m.wrote+m.writing)
}

// remembered takes what a thought of ps wrote: the seqs of its entries, its
// percepts' first, fewer when an append failed.
func (m *Mind) remembered(ps []Percept, seqs []int64) {
	for i, p := range ps {
		if p.telling == nil {
			continue
		}
		p.telling.waiting = false
		if i < len(seqs) {
			p.telling.seq = seqs[i]
		}
	}
	if n := len(seqs); n > 0 {
		m.wrote = max(m.wrote, seqs[n-1])
	}
}
