package space

import (
	"context"
	"testing"
)

// UNIT-291: told to, space pairs a mouth with an ear in words beside its
// sound; not told to, by the sound only, though the ear has a ready bus. A
// space started with the other setting mends what stands.
func TestPairedInWords(t *testing.T) {
	r := newRig(t)
	start := func(inWords bool) {
		t.Helper()
		r.restart()
		r.world.InWords = inWords
		if err := r.world.Reload(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	r.bodies.make("a", "", true)
	r.bodies.make("b", "", true)
	r.put("a", "tavern")
	r.put("b", "tavern")
	same(t, "by sound", r.bodies.targets("a"), map[string]string{"b": r.bodies.ear("b")})
	same(t, "and only so", r.bodies.words("a"), map[string]string{})

	start(true)
	same(t, "the sound stays", r.bodies.targets("a"), map[string]string{"b": r.bodies.ear("b")})
	same(t, "the words beside it", r.bodies.words("a"), map[string]string{"b": r.bodies.url("b") + "/ear/in"})
	same(t, "both ways", r.bodies.words("b"), map[string]string{"a": r.bodies.url("a") + "/ear/in"})
	same(t, "said by the one who says it", r.bodies.as["a>b"], "urn:body:a:")
	puts := r.bodies.puts
	r.world.Reconcile(context.Background())
	same(t, "paired once", r.bodies.puts, puts)

	r.put("b", "square")
	same(t, "apart, not told", len(r.bodies.words("a"))+len(r.bodies.targets("a")), 0)
	r.put("b", "tavern")
	same(t, "together again", len(r.bodies.words("a")), 1)

	start(false)
	same(t, "by sound again", r.bodies.words("a"), map[string]string{})
	same(t, "still heard", len(r.bodies.targets("a")), 1)
}

// An ear whose host gives no URL has no ready bus to tell: sound only.
func TestPlanInWordsNeedsAReadyBus(t *testing.T) {
	ear := `{"ears":[{"audio_in":"bodies:1"}],"mouth":{"open":true,"targets":{}}}`
	pair, _ := Plan([]Here{{Name: "a", Location: "x", Self: self(t, ear)},
		{Name: "b", Location: "x", Self: self(t, `{"ears":[{"audio_in":"bodies:2","hearing_in":"http://bodies/b"}]}`)},
		{Name: "c", Location: "x", Self: self(t, `{"ears":[{"audio_in":"bodies:3"}]}`)}}, true)
	if len(pair) != 2 || pair[0] != (Pair{"a", "b", "bodies:2", "http://bodies/b"}) || pair[1] != (Pair{"a", "c", "bodies:3", ""}) {
		t.Errorf("%+v", pair)
	}
}
