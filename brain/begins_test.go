package brain

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// UNIT-321: wherever the thread is cut, the history begins with something
// perceived, and a call stands with its answer.

// strict is what the strictest provider seen asks of a request's messages: the
// first after the system one is a user's, a call comes right after a user's or
// a tool's message, its answer right after it, and no answer without a call.
func strict(msgs []map[string]any) error {
	before, asked := "system", ""
	for i, msg := range msgs {
		role, _ := msg["role"].(string)
		calls, _ := msg["tool_calls"].([]any)
		switch {
		case i == 0 && role != "user":
			return fmt.Errorf("begins with %v", msg)
		case asked != "" && (role != "tool" || msg["tool_call_id"] != asked):
			return fmt.Errorf("%d: the call %s has no answer after it: %v", i, asked, msg)
		case role == "tool" && asked == "":
			return fmt.Errorf("%d: an answer without its call: %v", i, msg)
		case len(calls) > 0 && before != "user" && before != "tool":
			return fmt.Errorf("%d: a call after %s: %v", i, before, msg)
		}
		asked = ""
		if len(calls) > 0 {
			asked = calls[0].(map[string]any)["id"].(string)
		}
		before = role
	}
	if asked != "" {
		return fmt.Errorf("the call %s is the last", asked)
	}
	return nil
}

func asMaps(t *testing.T, of any) (out []map[string]any) {
	t.Helper()
	raw, err := json.Marshal(of)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// aThread is a day: talk, pictures, thoughts with no act, acts that went wrong
// or were cancelled, one whose answer was never written, two perceived during
// an act (a seat writes so), and long rows of acts with nothing perceived.
func aThread() []Entry {
	me, other := self.String(), hearsAs.String()
	es := []Entry{{Sender: me, Kind: "join"}}
	n := 0
	add := func(sender string, blocks ...Block) {
		es = append(es, Entry{Sender: sender, Kind: "create", Content: blocks})
	}
	hear := func() {
		n++
		add(other, Block{Type: "text", Text: fmt.Sprintf("[10:00:00.000 hearing] \"word %d\"", n)})
	}
	think := func() { add(me, Block{Type: "text", Text: "hm"}) }
	call := func(words string) string {
		n++
		id := "call_" + strconv.Itoa(n)
		blocks := []Block{{Type: "tool_call", ID: id, Name: "read", Args: json.RawMessage(`{"page":` + strconv.Itoa(n) + `}`)}}
		if words != "" {
			blocks = append([]Block{{Type: "text", Text: words}}, blocks...)
		}
		add(me, blocks...)
		return id
	}
	answer := func(id, text string, bad bool) {
		add(me, Block{Type: "tool_result", CallID: id, Text: text, IsError: bad})
	}
	for range 2 {
		hear()
		answer(call("I look."), "a page", false)
		hear()
		hear()
		think()
		hear()
		answer(call(""), "no such book", true)
		answer(call(""), "cancelled", true)
		add(other, Block{Type: "text", Text: "[10:00:00.000 sight] a cat"}, Block{Type: "image", SHA256: "ab"})
		call("I try.") // the append after it failed
		hear()
		during := call("")
		hear()
		hear()
		answer(during, "done", false)
		for range 7 {
			answer(call(""), "a page", false)
		}
	}
	hear()
	think()
	for i := range es {
		es[i].Seq = int64(i + 1)
	}
	return es
}

func TestACutAtEveryEntry(t *testing.T) {
	t.Parallel()
	m := &Mind{Cfg: Config{Self: self}}
	thread := aThread()
	told := func(es []Entry) []map[string]any { return asMaps(t, m.recallMessages(es)) }

	// The fault itself: cut with no more care than by number, it is there.
	faults := 0
	for i := range thread {
		if msgs, _ := m.messagesOf(thread[i:], ""); strict(asMaps(t, msgs)) != nil {
			faults++
		}
	}
	if faults < len(thread)/2 {
		t.Fatalf("only %d cuts of %d have the fault", faults, len(thread))
	}

	saidSo, moved := 0, 0
	for _, high := range []int{1, 2, 3, 4, 5, 8, 12, 24} {
		for _, low := range []int{0, 1, 2, 3, high / 2, high - 1} {
			if low >= high && low > 0 {
				continue
			}
			w := Window{High: high, Low: low}
			var was []map[string]any
			var wasFrom int64
			for last := 1; last <= len(thread); last++ {
				es := w.of(thread[max(0, last-high):last], self.String())
				msgs := told(es)
				if err := strict(msgs); err != nil {
					t.Fatalf("%+v of %d: %v", w, last, err)
				}
				first := w.First(int64(last))
				if len(es) > high || len(es) > 0 && es[0].Seq < first {
					t.Fatalf("%+v of %d: %d entries from %d", w, last, len(es), es[0].Seq)
				}
				if len(es) > 0 && es[0].Seq-first > int64(w.least()/2)+1 {
					t.Fatalf("%+v of %d: from %d, the cut at %d", w, last, es[0].Seq, first)
				}
				begun := len(msgs) > 0 && msgs[0]["content"] == NotRecalled
				if begun {
					saidSo++
				} else if len(es) > 0 && es[0].Seq > first {
					moved++
				}
				for _, msg := range msgs {
					if s, _ := msg["content"].(string); strings.Contains(s, "what came of an act") {
						t.Fatalf("%+v of %d: an answer without its call: %v", w, last, msg)
					}
				}
				// Between cuts it begins as it did, whatever came after, up
				// to a call that was still being done and has its answer now.
				if low > 0 && low < high && first == wasFrom && len(was) > 1 {
					keep := 0
					for keep < len(was)-1 && (!strings.Contains(fmt.Sprint(was[keep]), "is not remembered") ||
						strings.Contains(fmt.Sprint(was[keep]), "I try.")) {
						keep++
					}
					a, b := fmt.Sprint(was[:keep]), ""
					if len(msgs) >= keep {
						b = fmt.Sprint(msgs[:keep])
					}
					if a != b {
						t.Fatalf("%+v of %d: between cuts it began\n%s\nand now\n%s", w, last, a, b)
					}
				}
				was, wasFrom = msgs, first
			}
		}
	}
	if saidSo == 0 || moved == 0 {
		t.Fatalf("not both ways seen: %d, %d", saidSo, moved)
	}
}

// What is near is a percept of half of what the cut leaves; past it nothing is
// let go of.
func TestWhereTheRecallBegins(t *testing.T) {
	t.Parallel()
	me, other := self.String(), hearsAs.String()
	thread := func(percepts ...int64) (es []Entry) {
		for seq := int64(1); seq <= 24; seq++ {
			e := Entry{Seq: seq, Sender: me, Kind: "create", Content: []Block{{Type: "text", Text: "I think."}}}
			for _, p := range percepts {
				if p == seq {
					e.Sender = other
				}
			}
			es = append(es, e)
		}
		return es
	}
	w := Window{High: 20, Low: 8} // of 24, the cut is at 13
	for _, c := range []struct {
		percepts []int64
		from     int64
	}{{[]int64{13}, 13}, {[]int64{14, 15}, 14}, {[]int64{17}, 17}, {[]int64{18}, 13}, {[]int64{12, 24}, 13}, {nil, 13}} {
		if es := w.of(thread(c.percepts...), me); es[0].Seq != c.from {
			t.Errorf("percepts at %v: from %d, want %d", c.percepts, es[0].Seq, c.from)
		}
	}
	if es := (Window{High: 24}).of(thread(3), me); es[0].Seq != 1 {
		t.Errorf("nothing cut, and it begins at %d", es[0].Seq)
	}
}

// Through the door: a day spent reading, one percept and a row of acts longer
// than the recall, then somebody speaks. No request would be refused, none
// lacks the act just done, and the row is not broken by a cut.
func TestALongRowIsRecalled(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ high, low int }{{8, 4}, {7, 3}, {3, 2}, {2, 2}, {6, 0}} {
		const row = 12
		body := &handyBody{}
		r := rowRig(t, row, body, func(k int) map[string]any {
			return map[string]any{"role": "assistant", "content": "", "tool_calls": []any{toolCall("call_"+strconv.Itoa(k), map[bool]string{true: "phone__read", false: Mouth}[k < row], `{"k":`+strconv.Itoa(k)+`,"text":"so"}`)}}
		}, func(cfg *Config) { cfg.Recall, cfg.RecallLow = c.high, c.low })
		r.hearNow("u1", "read me the book")
		eventually(t, "a row", func() bool { return r.mind.Counts.Acts.Load() == row })
		time.Sleep(50 * time.Millisecond) // the last answer is written after it
		r.hearNow("u2", "and what is in it?")
		eventually(t, "another thought", func() bool { return len(r.model.got()) > row })
		saidSo := 0
		for i, req := range r.model.got()[:row+1] {
			msgs := asMaps(t, req["messages"])[1:]
			if err := strict(msgs); err != nil {
				t.Fatalf("%+v, request %d: %v", c, i+1, err)
			}
			if msgs[0]["content"] == NotRecalled {
				saidSo++
			}
			if all := fmt.Sprint(msgs); i > 0 && !strings.Contains(all, "call_"+strconv.Itoa(i)) {
				t.Fatalf("%+v, request %d: the act before it is not there: %s", c, i+1, all)
			}
		}
		if saidSo == 0 {
			t.Fatalf("%+v: no request was without a percept", c)
		}
	}
}
