package fixture

import "testing"

// alawDecode is G.711's A-law expansion, to hold ALaw to it.
func alawDecode(a byte) int {
	a ^= 0x55
	seg := int(a>>4) & 7
	mant := int(a & 0x0f)
	v := mant<<4 + 8
	if seg > 0 {
		v = (mant<<4 + 0x108) << (seg - 1)
	}
	if a&0x80 == 0 {
		return -v
	}
	return v
}

func TestALaw(t *testing.T) {
	if ALaw(0) != 0xd5 || ALaw(32767) != 0xaa || ALaw(-32768) != 0x2a {
		t.Fatalf("ALaw(0)=%#x ALaw(max)=%#x ALaw(min)=%#x, want 0xd5 0xaa 0x2a", ALaw(0), ALaw(32767), ALaw(-32768))
	}
	for s := -32768; s <= 32767; s += 7 {
		got := alawDecode(ALaw(int16(s)))
		d := got - s
		if d < 0 {
			d = -d
		}
		// A-law's step is 1/16 of its segment: under 4.5% of the value
		if lim := 16 + abs(s)/22; d > lim {
			t.Fatalf("%d → %d, off by %d (limit %d)", s, got, d, lim)
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestUnknownKind(t *testing.T) {
	if _, err := Leg("nonsense"); err == nil {
		t.Fatal("an unknown kind wrote a leg")
	}
}
