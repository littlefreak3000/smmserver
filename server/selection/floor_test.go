package selection_test

import (
	"testing"

	"github.com/PretendoNetwork/super-mario-maker/challenge"
	"github.com/PretendoNetwork/super-mario-maker/difficulty"
	"github.com/PretendoNetwork/super-mario-maker/selection"
)

// * SMM_DIFFICULTY_FLOOR: difficulty lists never offer a level below the floor, whatever range the game asks for, with or
// * without a prior, seeded or not, and not to fill a short list either
func TestAFloorKeepsTooHardLevelsOutOfDifficultyLists(t *testing.T) {
	old := difficulty.Current

	t.Cleanup(func() { difficulty.Current = old })

	for _, prior := range []difficulty.Prior{{}, difficulty.Default} {
		difficulty.Current = prior
		e := newEnv(t, false)

		addLevels(t, e, 6000, 30, 1, 500)  // 0.2 % (0.32 % with the prior): below the floor
		addLevels(t, e, 7000, 30, 3, 500)  // 0.6 %
		addLevels(t, e, 8000, 30, 5, 500)  // 1 %
		addLevels(t, e, 9000, 30, 50, 500) // 10 %

		e.sel.Floor = 0.004
		lo, hi, fine := selection.FineQuery(0.004, 0.02)

		queries := []selection.Query{
			{Kind: selection.Random, App: diffApp, Min: 0, Max: 4, Length: 20, NNID: "A"},               // Super Expert, whole percent
			{Kind: selection.Random, App: diffApp, Min: lo, Max: hi, Fine: fine, Length: 20, NNID: "A"}, // Super Expert, 0.4-2 %
			{Kind: selection.Random, App: diffApp, Min: 0, Max: 100, Length: 20, NNID: "A"},             // "all difficulties"
			{Kind: selection.Random, App: diffApp, Min: 0, Max: 0, Length: 20, NNID: "A"},               // wholly below the floor
			{Kind: selection.Random, App: diffApp, Min: 0, Max: 1, Length: 100, NNID: "A"},              // short: topped up
			{Kind: selection.Random, App: diffApp, Min: 0, Max: 0, Fine: &selection.Fine{Min: 0, Max: 0.003}, Length: 20, NNID: "A"},
		}

		for _, seeded := range []bool{false, true} {
			if seeded {
				e.store.Set(challenge.Everyone, "floor seed") //nolint:errcheck
			}

			for _, q := range queries {
				ids := e.ids(t, q)
				if len(ids) == 0 {
					t.Fatalf("prior %v, seeded %v, %+v: an empty list", prior, seeded, q)
				}

				for _, id := range ids {
					if id < 7000 {
						t.Fatalf("prior %v, seeded %v, %+v: level %d (0.2 %%) was offered under a floor of 0.4 %%", prior, seeded, q, id)
					}
				}
			}
		}

		// * the levels just above the floor are offered
		found := false
		for _, id := range e.ids(t, queries[1]) {
			found = found || (id >= 7000 && id < 8000)
		}

		if !found {
			t.Fatalf("prior %v: no 0.6 %% level in the 0.4-2 %% list", prior)
		}
	}
}

func TestNoFloorChangesNothing(t *testing.T) {
	e := newEnv(t, false)
	addLevels(t, e, 6000, 30, 1, 500)

	ids := e.ids(t, selection.Query{Kind: selection.Random, App: diffApp, Min: 0, Max: 4, Length: 20, NNID: "A"})
	if len(ids) != 20 {
		t.Fatalf("%d levels, want 20", len(ids))
	}

	// * and an unrestricted unseeded request is still left to the normal query
	if _, handled, _ := e.sel.IDs(selection.Query{Kind: selection.Random, App: diffApp, Min: 0, Max: 100, Length: 20, NNID: "A"}); handled {
		t.Fatal("an unrestricted unseeded request was taken by the picker without a floor")
	}
}
