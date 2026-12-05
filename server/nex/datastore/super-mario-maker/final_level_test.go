package nex_datastore_super_mario_maker

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/types"
	"github.com/PretendoNetwork/plogger-go"
	"github.com/PretendoNetwork/super-mario-maker/database"
	datastore_smm_db "github.com/PretendoNetwork/super-mario-maker/database/datastore/super-mario-maker"
	"github.com/PretendoNetwork/super-mario-maker/globals"
	"github.com/PretendoNetwork/super-mario-maker/levelimport"
	"github.com/PretendoNetwork/super-mario-maker/selection"
)

func TestOnlyTheTwelveAsksForTheFinalLevel(t *testing.T) {
	extra := func(s ...string) types.List[types.String] {
		l := types.NewList[types.String]()
		for _, v := range s {
			l = append(l, types.String(v))
		}

		return l
	}

	if !finalLevel(extra("1", "96", "100", "", "0", "12")) {
		t.Fatal("the final-level request was not recognised")
	}

	for _, e := range [][]string{{"1", "96", "100", "", "0"}, {"1", "0", "34", "0", "0"}, {"", "", "", "0", "0", "3"}} {
		if finalLevel(extra(e...)) {
			t.Fatalf("%v taken for the final-level request", e)
		}
	}
}

// * the final level is a castle: from the list when it holds one, else from the catalog in the same range, never from
// * another range
func TestTheFinalLevelIsACastle(t *testing.T) {
	globals.Logger = plogger.NewLogger()

	db, err := database.Open(filepath.Join(t.TempDir(), "catalog.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	oldDB, oldSel, oldTheme := database.DB, Selector, CourseTheme

	t.Cleanup(func() { database.DB, Selector, CourseTheme = oldDB, oldSel, oldTheme })

	database.DB = db

	const app = 300000000

	add := func(id, value int64) {
		if _, err := db.Exec(`INSERT INTO datastore.objects (
			data_id, upload_completed, owner, size, name, data_type, meta_binary, permission,
			permission_recipients, delete_permission, delete_permission_recipients, flag, period,
			refer_data_id, tags, persistence_slot_id, extra_data, creation_date, update_date
		) VALUES ($1, TRUE, 1, 1234, 'level', 3, x'00', 0, $2, 3, $2, 0, 0, 0, $2, 0, $2, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
			id, database.Array([]string{})); err != nil {
			t.Fatal(err)
		}

		if _, err := db.Exec(`INSERT INTO datastore.object_custom_rankings (data_id, application_id, value) VALUES ($1, $2, $3)`, id, app, value); err != nil {
			t.Fatal(err)
		}
	}

	for id := int64(1); id <= 9; id++ {
		add(id, 70)
	}

	add(100, 10) // a castle, but far harder than 60-80 %

	castles := map[uint64]bool{7: true, 100: true}
	CourseTheme = func(id uint64) (int, bool) {
		if castles[id] {
			return levelimport.ThemeCastle, true
		}

		return levelimport.ThemeOverworld, true
	}

	Selector = &selection.Selector{DB: db, DifficultyApp: app}

	order := func(l rankingList) []int64 {
		var ids []int64
		for _, c := range l {
			ids = append(ids, int64(c.MetaInfo.DataID))
		}

		return ids
	}

	list := func(ids ...int64) rankingList { return datastore_smm_db.GetCoursesByIDs(0, ids, 0) }

	// * a castle in the list moves to the front, the rest keep their order
	if got := order(castleFirst(list(1, 2, 3, 7, 4), 60, 80)); !slices.Equal(got, []int64{7, 1, 2, 3, 4}) {
		t.Fatalf("castle in the list: %v", got)
	}

	// * no castle in the list: one from the catalog in the range takes the first place, the list keeps its length
	if got := order(castleFirst(list(1, 2, 3), 60, 80)); !slices.Equal(got, []int64{7, 1, 2}) {
		t.Fatalf("castle from the catalog: %v", got)
	}

	// * no castle in the range at all: the list is left as it was
	delete(castles, 7)

	if got := order(castleFirst(list(1, 2, 3), 60, 80)); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("no castle in range: %v", got)
	}

	// * without themes nothing changes
	CourseTheme = nil

	if got := order(castleFirst(list(1, 2, 3), 0, 100)); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("no themes: %v", got)
	}
}
