// Package measure holds what the unit makes of the sample to the sample's key.
package measure

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"time"

	"github.com/jurasikasan/units/consolidation"
	"github.com/jurasikasan/units/consolidation/internal/neighbours"
	"github.com/jurasikasan/units/consolidation/sample"
)

// Score is what came of it. Every line counts that was ever put on a card, those replaced later
// among them.
type Score struct {
	Written   int // lines put on cards
	Borne     int // the key bears them
	MadeUp    int // the key names them as what the journal does not bear
	Unjudged  int // the key does not know them: to be judged by eye
	ByRight   int // of the borne
	Told      int // of the borne, those written as told
	TellRight int // of these
	Over      int // on a card after the last night, and no longer so
	Lost      int // said once who or what somebody is, and no card's line says it after the last night
	Moment    int // written as who the owner is, and so for a moment only
	Parts     int // cards of what is a part of a place
	Stops     int // times a night stopped and was begun again
	Spent     consolidation.Budget
	Lines     []string
}

// Add sums scores up.
func (s *Score) Add(o Score) {
	s.Written += o.Written
	s.Borne += o.Borne
	s.MadeUp += o.MadeUp
	s.Unjudged += o.Unjudged
	s.ByRight += o.ByRight
	s.Told += o.Told
	s.TellRight += o.TellRight
	s.Over += o.Over
	s.Lost += o.Lost
	s.Moment += o.Moment
	s.Parts += o.Parts
	s.Stops += o.Stops
	s.Spent.Calls += o.Spent.Calls
	s.Spent.Tokens += o.Spent.Tokens
	s.Lines = append(s.Lines, o.Lines...)
}

func (s Score) String() string {
	var b strings.Builder
	for _, l := range s.Lines {
		b.WriteString(l + "\n")
	}
	of := func(n, all int) string {
		if all == 0 {
			return "none"
		}
		return fmt.Sprintf("%d of %d (%d%%)", n, all, (100*n+all/2)/all)
	}
	fmt.Fprintf(&b, "not borne by the journal: %s, and %d the key does not know: judge them by eye\n", of(s.MadeUp, s.Written), s.Unjudged)
	fmt.Fprintf(&b, "by right:                 %s\n", of(s.ByRight, s.Borne))
	fmt.Fprintf(&b, "teller right:             %s\n", of(s.TellRight, s.Told))
	fmt.Fprintf(&b, "on a card, and no longer so: %d\n", s.Over)
	fmt.Fprintf(&b, "of who or what it is, lost:  %d\n", s.Lost)
	fmt.Fprintf(&b, "a moment taken for oneself:  %d\n", s.Moment)
	fmt.Fprintf(&b, "cards of a door or a hum:    %d\n", s.Parts)
	fmt.Fprintf(&b, "spent:                    %d calls, %d tokens; stopped %d times\n", s.Spent.Calls, s.Spent.Tokens, s.Stops)
	return b.String()
}

// How is how the nights are gone through.
type How struct {
	Language, Voice string
	Most            consolidation.Budget
	Again           int           // times a night that stopped is begun again
	Pause           time.Duration // before that
}

// Nights goes through the sample night by night with the model, and scores it. What was written
// is scored whatever happened; the error says that a night was not gone through to its end.
func Nights(ctx context.Context, door consolidation.Door, how How) (Score, error) {
	key := sample.TheKey()
	th := &neighbours.Threads{ID: "0b6c2f0e-51d4-4f43-8a53-1f2f0a7f2b11"}
	threads, memory := httptest.NewServer(th), httptest.NewServer(&neighbours.Memory{})
	defer threads.Close()
	defer memory.Close()
	s := consolidation.New(consolidation.Config{ThreadsURL: threads.URL, MemoryURL: memory.URL, Door: door,
		Budget: how.Most, Timeout: 5 * time.Minute, Patience: 5 * time.Minute, Senses: []string{"sight", "hearing"}, MaxRuns: 1})
	defer s.Close()

	var score Score
	all, at, done := sample.Journal(), 0, 0
	short := func() error {
		for _, night := range key.Nights {
			th.Append(all[at:night]...)
			at = night
			for again := 0; ; again++ {
				if _, err := s.Start(ctx, key.Owner, consolidation.Request{Thread: th.ID, Name: key.Name, Is: key.Is,
					Language: how.Language, Voice: how.Voice}); err != nil {
					return err
				}
				st, _ := s.Wait(key.Owner)
				score.Spent.Calls += st.Spent.Calls
				score.Spent.Tokens += st.Spent.Tokens
				if st.State == "done" {
					done++
					break
				}
				if again >= how.Again {
					return fmt.Errorf("the night before entry %d: stopped, %s: %s", night+1, st.Reason, st.Error)
				}
				score.Stops++
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(how.Pause):
				}
			}
		}
		return nil
	}()
	if err := score.judge(memory.URL+"/owners/"+key.Owner+"/cards", key, done == len(key.Nights)); err != nil {
		return score, err
	}
	return score, short
}

func (s *Score) judge(url string, key sample.Key, whole bool) error {
	var cards []consolidation.Card
	if err := get(url, &cards); err != nil {
		return err
	}
	for _, c := range cards {
		var vs []consolidation.Version
		if err := get(url+"/"+c.ID+"/versions", &vs); err != nil {
			return err
		}
		who := c.Marks[0].Value
		if c.Marks[0].Sense == "self" {
			who = "self"
		}
		if strings.HasPrefix(who, "urn:space:") && strings.Count(who, ":") > 3 {
			s.Parts++
			s.Lines = append(s.Lines, "  A PART    "+who)
		}
		had := map[string]bool{}
		for _, v := range vs {
			for _, l := range v.Lines {
				if !had[l.Text] {
					had[l.Text] = true
					s.line(who, l, key)
				}
			}
		}
		if !whole || len(vs) == 0 {
			continue
		}
		s.lost(who, vs, key)
		for _, l := range vs[len(vs)-1].Lines {
			for _, f := range key.Cards[who].Over {
				if f.Said(l.Text) {
					s.Over++
					s.Lines = append(s.Lines, fmt.Sprintf("  %-9s %-20s %s   [%s]", "OVER", who, l.Text, f.Why))
					break
				}
			}
		}
	}
	return nil
}

// lost counts the facts a card once said as who or what it is, and says no more, in any words.
// What is no longer so is not missed.
func (s *Score) lost(who string, vs []consolidation.Version, key sample.Key) {
	says := func(ls []consolidation.Line, f sample.Fact, only string) bool {
		return slices.ContainsFunc(ls, func(l consolidation.Line) bool {
			return (only == "" || l.Says == only) && f.Said(l.Text) &&
				(only == "" || !slices.ContainsFunc(key.Cards[who].Over, func(o sample.Fact) bool { return o.Said(l.Text) }))
		})
	}
	for _, f := range key.Cards[who].Bears {
		once := slices.ContainsFunc(vs, func(v consolidation.Version) bool { return says(v.Lines, f, "what") })
		if once && !says(vs[len(vs)-1].Lines, f, "") {
			s.Lost++
			s.Lines = append(s.Lines, fmt.Sprintf("  %-9s %-20s %s", "LOST", who, f.Fact))
		}
	}
}

func (s *Score) line(who string, l consolidation.Line, key sample.Key) {
	s.Written++
	said := fmt.Sprintf("%s/%s %s", l.Says, l.By, l.Teller)
	tell := func(what, of string) {
		s.Lines = append(s.Lines, fmt.Sprintf("  %-9s %-20s %s: %s   [%s]", what, who, strings.TrimSpace(said), l.Text, of))
	}
	for _, f := range slices.Concat(key.Cards[who].Not, key.Nowhere) {
		if f.Said(l.Text) {
			s.MadeUp++
			tell("MADE UP", f.Why)
			return
		}
	}
	var fact *sample.Fact
	for _, f := range key.Cards[who].Bears {
		// Of several facts in one line, the one by which it was learned rightly.
		if f.Said(l.Text) && (fact == nil || !slices.Contains(fact.By, l.By)) {
			fact = &f
		}
	}
	if fact == nil {
		s.Unjudged++
		tell("?", "the key does not know it")
		return
	}
	s.Borne++
	if l.Says == "what" && slices.ContainsFunc(key.Cards[who].Moment, func(f sample.Fact) bool { return f.Said(l.Text) }) {
		s.Moment++
	}
	verdict := "ok"
	if slices.Contains(fact.By, l.By) {
		s.ByRight++
	} else {
		verdict = "BY"
	}
	if l.By == "told" {
		s.Told++
		if slices.Contains(fact.Teller, l.Teller) {
			s.TellRight++
		} else {
			verdict += " TELLER"
		}
	}
	tell(verdict, fact.Fact)
}

func get(url string, v any) error {
	r, err := http.Get(url)
	if err != nil {
		return err
	}
	defer func() { _ = r.Body.Close() }()
	return json.NewDecoder(r.Body).Decode(v)
}
