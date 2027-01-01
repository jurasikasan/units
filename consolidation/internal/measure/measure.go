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
	fmt.Fprintf(&b, "spent:                    %d calls, %d tokens\n", s.Spent.Calls, s.Spent.Tokens)
	return b.String()
}

// Nights goes through the sample night by night with the model, and scores it.
func Nights(ctx context.Context, door consolidation.Door, language string, most consolidation.Budget) (Score, error) {
	key := sample.TheKey()
	th := &neighbours.Threads{ID: "0b6c2f0e-51d4-4f43-8a53-1f2f0a7f2b11"}
	threads, memory := httptest.NewServer(th), httptest.NewServer(&neighbours.Memory{})
	defer threads.Close()
	defer memory.Close()
	s := consolidation.New(consolidation.Config{ThreadsURL: threads.URL, MemoryURL: memory.URL, Door: door,
		Budget: most, Timeout: 3 * time.Minute, Senses: []string{"sight", "hearing"}, MaxRuns: 1})
	defer s.Close()

	var score Score
	all, at := sample.Journal(), 0
	for _, night := range key.Nights {
		th.Append(all[at:night]...)
		at = night
		if _, err := s.Start(ctx, key.Owner, consolidation.Request{Thread: th.ID, Name: key.Name, Is: key.Is, Language: language}); err != nil {
			return score, err
		}
		st, _ := s.Wait(key.Owner)
		score.Spent.Calls += st.Spent.Calls
		score.Spent.Tokens += st.Spent.Tokens
		if st.State != "done" {
			return score, fmt.Errorf("the night before entry %d: %s, %s: %s", night+1, st.State, st.Reason, st.Error)
		}
	}
	err := score.judge(memory.URL+"/owners/"+key.Owner+"/cards", key)
	return score, err
}

func (s *Score) judge(url string, key sample.Key) error {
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
		had := map[string]bool{}
		for _, v := range vs {
			for _, l := range v.Lines {
				if !had[l.Text] {
					had[l.Text] = true
					s.line(who, l, key)
				}
			}
		}
	}
	return nil
}

func (s *Score) line(who string, l consolidation.Line, key sample.Key) {
	s.Written++
	said := fmt.Sprintf("%s/%s %s", l.Says, l.By, l.Teller)
	tell := func(what, of string) {
		s.Lines = append(s.Lines, fmt.Sprintf("  %-9s %-20s %s: %s   [%s]", what, who, strings.TrimSpace(said), l.Text, of))
	}
	for _, f := range key.Cards[who].Not {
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
