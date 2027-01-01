package measure

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jurasikasan/units/consolidation"
	"github.com/jurasikasan/units/consolidation/internal/standin"
)

// The stand-in's mistakes are known, and the meter finds them and no others: two sensations
// made up, one thing told that was laid on what was seen.
func TestTheMeter(t *testing.T) {
	m := httptest.NewServer(&standin.Model{})
	defer m.Close()
	s, err := Nights(context.Background(), consolidation.Door{URL: m.URL, Model: "standin"}, "Russian", consolidation.Budget{Calls: 60, Tokens: 1000000})
	require.NoError(t, err)
	s.Lines, s.Spent = nil, consolidation.Budget{}
	assert.Equal(t, Score{Written: 21, Borne: 19, MadeUp: 2, ByRight: 18, Told: 11, TellRight: 11}, s)
}
