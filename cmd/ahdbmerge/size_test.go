package main

import (
	"fmt"
	"strconv"
	"testing"
)

func TestCountConstants(t *testing.T) {
	f, err := ParseAssignment(accountA, savedName)
	if err != nil {
		t.Fatal(err)
	}
	rest := constants{}
	rest.str(savedName)
	rest.walk(f, f.Get("houses"))
	hs, err := ReadHouses(f.Get("houses").Val.(*Table))
	if err != nil {
		t.Fatal(err)
	}
	// rest: AuctionDBForeverSaved settings debug keepScans 3 log, 2 log lines, lastHouse Alliance (houses is a key of
	// the rest, "Alliance" shared with the house name) = 11
	if got := len(rest); got != 11 {
		t.Errorf("rest: %d constants, want 11: %v", got, rest)
	}
	// houses: items daily scans, keys 2589 4306 "6604:12721", 4 values, 6 scan numbers (3 is in the rest already, the
	// "not an item" key isn't read) = 16
	if got := countWith(rest, hs); got != 11+16 {
		t.Errorf("total: %d constants, want %d", got, 11+16)
	}
}

// bigHouses has n items and n suffix variants, item i last seen at ts 1000+i, variant i at 2000+i (after all the
// items).
func bigHouses(n int) Houses {
	h := newHouse()
	for i := range n {
		h.Items[strconv.Itoa(10+i)] = []Point{{int64(1000 + i), 1, 2, 3}}
		h.Items[fmt.Sprintf("%d:5", 10+i)] = []Point{{int64(2000 + i), 1, 2, 3}}
	}
	return Houses{"na-forever-rp Alliance": h}
}

func TestFit(t *testing.T) {
	hs := bigHouses(10)
	got, before, left := fit(constants{}, hs)
	if left != 0 || len(got["na-forever-rp Alliance"].Items) != 20 {
		t.Fatalf("under budget: %d left out, %d items", left, len(got["na-forever-rp Alliance"].Items))
	}
	if before != countWith(constants{}, hs) {
		t.Errorf("before %d", before)
	}
	// a rest that leaves room for only about half the houses' constants
	rest := constants{}
	for i := range budget - 4 - 20 {
		rest.str("x" + strconv.Itoa(i))
	}
	got, before, left = fit(rest, hs)
	if before <= budget || left == 0 {
		t.Fatalf("over budget: before %d, %d left out", before, left)
	}
	if n := countWith(rest, got); n > budget {
		t.Errorf("still %d constants", n)
	}
	h := got["na-forever-rp Alliance"]
	// variants go first, even though seen more recently, then the oldest items
	for i := range 10 {
		if _, ok := h.Items[fmt.Sprintf("%d:5", 10+i)]; ok {
			t.Errorf("variant %d kept", 10+i)
		}
	}
	if _, ok := h.Items["19"]; !ok {
		t.Errorf("most recent item dropped")
	}
	if len(hs["na-forever-rp Alliance"].Items) != 20 {
		t.Errorf("fit changed its input")
	}
}

func TestDrop(t *testing.T) {
	dropList = []string{"na-forever-pvp", "eu-forever-rp Horde"}
	defer func() { dropList = nil }()
	hs := Houses{}
	hs.Merge(Houses{
		"na-forever-pvp Alliance":   newHouse(),
		"na-forever-pvp Horde":      newHouse(),
		"na-forever-pvp-rp Horde":   newHouse(),
		"eu-forever-rp Horde":       newHouse(),
		"eu-forever-rp Alliance":    newHouse(),
		"na-forever-rp Alliance":    newHouse(),
		"na-forever-pvp-rp Neutral": newHouse(),
	})
	want := []string{
		"eu-forever-rp Alliance", "na-forever-pvp-rp Horde", "na-forever-pvp-rp Neutral",
		"na-forever-rp Alliance",
	}
	if len(hs) != len(want) {
		t.Errorf("merged %d houses, want %v", len(hs), want)
	}
	for _, n := range want {
		if hs[n] == nil {
			t.Errorf("%s missing", n)
		}
	}
	hs2 := Houses{"na-forever-pvp Alliance": newHouse(), "na-forever-rp Horde": newHouse()}
	if d := hs2.withoutDropped(); len(d) != 1 || d[0] != "na-forever-pvp Alliance" || len(hs2) != 1 {
		t.Errorf("withoutDropped: %v, left %d", d, len(hs2))
	}
}
