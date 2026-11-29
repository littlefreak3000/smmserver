package index

import (
	"testing"

	"github.com/PretendoNetwork/super-mario-maker/difficulty"
)

// * a pool band with decimal edges (20.5-31 %): without a prior only levels whose score lies inside it are offered, from the
// * whole-percent buckets that cover it
func TestSampleFineKeepsToTheExactEdges(t *testing.T) {
	x, _, _ := buildIndex(t, 3000, 1)

	ls, err := x.SampleFine(NewSeeded("s", "fine"), 0.205, 0.31, 300, nil)
	if err != nil || len(ls) == 0 {
		t.Fatalf("%d levels, %v", len(ls), err)
	}

	edgeBuckets := 0

	for _, l := range ls {
		s := difficulty.Current.ScoreCounts(l.Clears, l.Attempts)
		if s < 0.205 || s >= 0.31 {
			t.Fatalf("level %d has the score %.4f, outside 0.205-0.31", l.ID, s)
		}

		if p := pct(l); p == 21 || p == 31 {
			edgeBuckets++
		}
	}

	if edgeBuckets == 0 {
		t.Fatal("no level came from the buckets the edges cut through (21 and 31 %)")
	}

	// * repeatable, and a longer request starts with the shorter one
	again, _ := x.SampleFine(NewSeeded("s", "fine"), 0.205, 0.31, 300, nil)
	short, _ := x.SampleFine(NewSeeded("s", "fine"), 0.205, 0.31, 40, nil)

	for i := range short {
		if short[i].ID != ls[i].ID || again[i].ID != ls[i].ID {
			t.Fatalf("position %d differs", i)
		}
	}

	// * an empty or upside-down range
	if out, err := x.SampleFine(NewSeeded("s", "x"), 0.5, 0.2, 10, nil); out != nil || err != nil {
		t.Fatalf("upside-down range: %v %v", out, err)
	}
}

// * a floor is hard, with or without a prior, and no floor gives exactly what Sample gives
func TestSampleRangeKeepsAboveTheFloor(t *testing.T) {
	for _, x := range []*Index{softIndex(t, difficulty.Default), softIndex(t, difficulty.Prior{})} {
		ls, err := x.SampleRange(NewSeeded("s", "floor"), Range{Lo: 0, Hi: 20, Floor: 0.115}, 50, nil)
		if err != nil || len(ls) == 0 {
			t.Fatalf("%d levels, %v", len(ls), err)
		}

		for _, l := range ls {
			if s := x.pv.ScoreCounts(l.Clears, l.Attempts); s < 0.115 {
				t.Fatalf("prior %s: level %d with the score %.4f was offered under a floor of 0.115", x.Prior(), l.ID, s)
			}
		}

		a, _ := x.Sample(NewSeeded("s", "same"), 5, 40, 50, nil)
		b, _ := x.SampleRange(NewSeeded("s", "same"), Range{Lo: 5, Hi: 40}, 50, nil)

		if len(a) != len(b) {
			t.Fatalf("Sample gave %d levels, SampleRange without a floor %d", len(a), len(b))
		}

		for i := range a {
			if a[i].ID != b[i].ID {
				t.Fatalf("position %d differs", i)
			}
		}
	}
}

// * with a prior the exact range is weighted by confidence like a whole-percent one
func TestSampleFineIsSoftWithAPrior(t *testing.T) {
	x := softIndex(t, difficulty.Default)

	got := map[string]int{}

	for r := 0; r < 30; r++ {
		levels, err := x.SampleFine(NewSeeded("round", string(rune('a'+r))), 0.105, 0.135, 20, nil)
		if err != nil {
			t.Fatal(err)
		}

		for _, l := range levels {
			got[kind(l.ID)]++
		}
	}

	// * the well-played 12 % levels sit in 10.5-13.5 %, the well-played 30 % ones do not
	if got["easy"] == 0 || got["middle"] != 0 {
		t.Fatalf("range 10.5-13.5: %v", got)
	}
}
