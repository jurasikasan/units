// Command measure goes through the sample's three nights with a model, and holds what was written
// to the sample's key: what share of the lines the journal does not bear, and how often `by`
// and `teller` are right. With no -url the stand-in answers, which measures the meter alone.
//
//	go run ./cmd/measure -url http://router:4000/v1 -model chat -key-file ~/.key
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/jurasikasan/units/consolidation"
	"github.com/jurasikasan/units/consolidation/internal/measure"
	"github.com/jurasikasan/units/consolidation/internal/standin"
)

func main() {
	url := flag.String("url", "", "an OpenAI chat door, with its /v1; none: the stand-in")
	model := flag.String("model", "standin", "the model's name there")
	keyFile := flag.String("key-file", "", "a file with the door's key")
	language := flag.String("language", "Russian", "what the cards are written in")
	runs := flag.Int("runs", 1, "how many times over, each from nothing")
	calls := flag.Int("calls", 60, "the most requests a night")
	voice := flag.String("voice", "", "who speaks: 'a woman'; empty: the model has to see it from her words")
	again := flag.Int("again", 10, "how many times a night that stopped is begun again")
	pause := flag.Duration("pause", time.Minute, "how long to wait before that")
	flag.Parse()
	door := consolidation.Door{URL: *url, Model: *model}
	if *keyFile != "" {
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			log.Fatal(err)
		}
		door.Key = strings.TrimSpace(string(b))
	}
	if *url == "" {
		s := httptest.NewServer(http.Handler(&standin.Model{}))
		defer s.Close()
		door.URL = s.URL
	}
	var all measure.Score
	var failed error
	done := 0
	for i := range *runs {
		began := time.Now()
		s, err := measure.Nights(context.Background(), door, measure.How{Language: *language, Voice: *voice,
			Most: consolidation.Budget{Calls: *calls, Tokens: 1000000}, Again: *again, Pause: *pause})
		fmt.Printf("\nrun %d, %s, %s\n%s", i+1, *model, time.Since(began).Round(time.Second), s)
		all.Add(s)
		done++
		if failed = err; err != nil {
			fmt.Printf("NOT WHOLE, scored as far as it went: %v\n", err)
			break
		}
	}
	if done > 1 {
		all.Lines = nil
		fmt.Printf("\nall %d runs\n%s", done, all)
	}
	if failed != nil {
		log.Fatal(failed)
	}
}
