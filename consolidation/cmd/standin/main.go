// Command standin serves the stand-in for a model: the showcase's.
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/jurasikasan/units/consolidation/internal/standin"
)

func main() {
	addr := flag.String("addr", ":4000", "where to listen")
	stumble := flag.Int("stumble", 0, "every n-th answer is rubbish")
	flag.Parse()
	log.Fatal(http.ListenAndServe(*addr, &standin.Model{Stumble: *stumble})) //nolint:gosec // a showcase's
}
