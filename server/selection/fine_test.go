package selection_test

import (
	"testing"

	"github.com/PretendoNetwork/super-mario-maker/difficulty"
	"github.com/PretendoNetwork/super-mario-maker/selection"
)

// addLevels adds n archived levels from id base on with the given counts, as an import with the current prior would.
func addLevels(t *testing.T, e *env, base, n, clears, attempts int64) {
	t.Helper()

	for i := int64(0); i < n; i++ {
		id := base + i

		if _, err := e.sel.DB.Exec(`INSERT INTO datastore.objects (data_id, upload_completed, owner, name, data_type) VALUES ($1, 1, 1, 'level', 3)`, id); err != nil {
			t.Fatal(err)
		}

		if _, err := e.sel.DB.Exec(`INSERT INTO datastore.object_custom_rankings (data_id, application_id, value) VALUES ($1, $2, $3)`,
			id, diffApp, difficulty.Current.PercentCounts(clears, attempts)); err != nil {
			t.Fatal(err)
		}

		if _, err := e.sel.DB.Exec(`INSERT INTO datastore.level_sources (data_id, url, clear_rate, attempts, stars, fetched) VALUES ($1, 'u', $2, $3, 0, CURRENT_TIMESTAMP)`,
			id, float64(clears)/float64(attempts), attempts); err != nil {
			t.Fatal(err)
		}
	}
}

// * a band with decimal edges cuts through a whole-percent value: levels at 10.0 % and 10.2 % share the value 10, and only the
// * ones inside the exact range are offered
func TestFineRangesCutInsideAWholePercent(t *testing.T) {
	old := difficulty.Current

	t.Cleanup(func() { difficulty.Current = old })

	difficulty.Current = difficulty.Prior{}
	e := newEnv(t, false)

	addLevels(t, e, 7000, 40, 50, 500) // 10.0 %
	addLevels(t, e, 8000, 40, 51, 500) // 10.2 %

	lo, hi, fine := selection.FineQuery(0.101, 0.2)
	if lo != 10 || hi != 20 {
		t.Fatalf("FineQuery(0.101, 0.2) = %d-%d", lo, hi)
	}

	for round := 0; round < 10; round++ {
		ids := e.ids(t, selection.Query{Kind: selection.Random, App: diffApp, Min: lo, Max: hi, Fine: fine, Length: 20, NNID: "A"})
		if len(ids) != 20 {
			t.Fatalf("%d levels, want 20", len(ids))
		}

		for _, id := range ids {
			if id < 8000 {
				t.Fatalf("level %d (10.0 %%) was offered for 10.1-20 %%: %v", id, ids)
			}
		}
	}

	// * and the other side of the cut
	lo, hi, fine = selection.FineQuery(0, 0.101)
	for _, id := range e.ids(t, selection.Query{Kind: selection.Random, App: diffApp, Min: lo, Max: hi, Fine: fine, Length: 20, NNID: "A"}) {
		if id >= 8000 {
			t.Fatalf("level %d (10.2 %%) was offered for 0-10.1 %%", id)
		}
	}
}
