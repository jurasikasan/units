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

// ulawDecode is G.711's mu-law expansion, to hold ULaw to it.
func ulawDecode(u byte) int {
	u = ^u
	v := (int(u&0x0f)<<3 + 0x84) << ((u >> 4) & 7)
	if u&0x80 != 0 {
		return 0x84 - v
	}
	return v - 0x84
}

func TestULaw(t *testing.T) {
	if ULaw(0) != 0xff || ULaw(32767) != 0x80 || ULaw(-32768) != 0x00 {
		t.Fatalf("ULaw(0)=%#x ULaw(max)=%#x ULaw(min)=%#x, want 0xff 0x80 0x00", ULaw(0), ULaw(32767), ULaw(-32768))
	}
	for s := -32768; s <= 32767; s += 7 {
		got := ulawDecode(ULaw(int16(s)))
		d := got - s
		if d < 0 {
			d = -d
		}
		// mu-law's step is 1/16 of its segment, and it clips at 32635
		if lim := 8 + abs(s)/16; d > lim {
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
