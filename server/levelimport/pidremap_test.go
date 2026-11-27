package levelimport_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/PretendoNetwork/super-mario-maker/database"
	"github.com/PretendoNetwork/super-mario-maker/levelimport"
	"github.com/PretendoNetwork/super-mario-maker/upstream"
)

// The archived creator of level() has PID 1799947827. These tests give a local player that PID too.
const sharedPID = 1799947827

func mii() []byte {
	b := make([]byte, 140)
	copy(b, "BPFC")

	return b
}

func addAccount(t *testing.T, db *sql.DB, nnid string, pid int64) {
	t.Helper()

	if _, err := db.Exec(`INSERT INTO datastore.accounts (nnid, pid, created) VALUES ($1, $2, $3)`, nnid, pid, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}

// addObject inserts an object the way the game's own uploads look (owner, data type, period).
func addObject(t *testing.T, db *sql.DB, owner int64, dataType, slot, period int) {
	t.Helper()

	if _, err := db.Exec(`INSERT INTO datastore.objects (upload_completed, owner, size, name, data_type, meta_binary, permission, permission_recipients,
			delete_permission, delete_permission_recipients, flag, period, refer_data_id, tags, persistence_slot_id, extra_data, creation_date, update_date)
		VALUES (1, $1, 0, 'mine', $2, x'00', 0, '[]', 3, '[]', 256, $4, 0, '[]', $3, '[]', $5, $5)`, owner, dataType, slot, period, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}

func ownerOf(t *testing.T, db *sql.DB, dataID int64) int64 {
	t.Helper()

	var owner int64
	if err := db.QueryRow(`SELECT owner FROM datastore.objects WHERE data_id = $1`, dataID).Scan(&owner); err != nil {
		t.Fatal(err)
	}

	return owner
}

func withRecord(lvl upstream.Level, pid int64, nnid string) upstream.Level {
	lvl.WorldRecordPID, lvl.WorldRecordHolderNNID, lvl.WorldRecordMs = pid, nnid, 12345
	lvl.WorldRecordCreated = time.Date(2017, 7, 21, 14, 13, 42, 0, time.UTC)
	lvl.WorldRecordUpdated = time.Date(2018, 1, 2, 3, 4, 5, 0, time.UTC)
	lvl.WorldRecordMii = mii()

	return lvl
}

func TestAnArchivedCreatorIsKeptApartFromALocalPlayerWithTheSamePID(t *testing.T) {
	db := openDB(t)
	addAccount(t, db, "SomePlayer", sharedPID)
	addObject(t, db, sharedPID, 1, 0, 90)     // the player's own profile, as the game uploads it
	addObject(t, db, sharedPID, 3, 65535, 90) // a level the player uploaded

	a := withRecord(level(500), sharedPID, "Zaxonork")
	a.CreatorMii = mii()

	if err := levelimport.ImportStub(db, a, levelimport.Options{}); err != nil {
		t.Fatal(err)
	}

	if got := ownerOf(t, db, 500); got != database.RemapFirst {
		t.Fatalf("archived level owned by %d, want %d", got, database.RemapFirst)
	}

	// * a second level by the same person goes to the same number
	if err := levelimport.ImportStub(db, level(501), levelimport.Options{}); err != nil {
		t.Fatal(err)
	}

	if got := ownerOf(t, db, 501); got != database.RemapFirst {
		t.Fatalf("second archived level owned by %d, want %d", got, database.RemapFirst)
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.objects WHERE owner = $1 AND data_type = 1 AND name = 'Zaxonork'`, database.RemapFirst); n != 1 {
		t.Fatalf("%d archived profiles under the new number, want 1", n)
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.course_records WHERE best_pid = $1 AND first_pid = $1`, database.RemapFirst); n != 1 {
		t.Fatalf("%d archived records under the new number, want 1", n)
	}

	// * the player keeps exactly their own things
	if n := count(t, db, `SELECT COUNT(*) FROM datastore.objects WHERE owner = $1`, sharedPID); n != 2 {
		t.Fatalf("player owns %d objects, want their profile and their upload", n)
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.objects WHERE owner = $1 AND data_type = 1 AND period = 90`, sharedPID); n != 1 {
		t.Fatal("the player's own profile moved")
	}
}

func TestACatalogBuiltBeforeThePlayerArrivedIsSeparatedWhenTheyDo(t *testing.T) {
	db := openDB(t)

	lvl := withRecord(level(600), sharedPID, "Zaxonork")
	lvl.CreatorMii = mii()

	if err := levelimport.ImportStub(db, lvl, levelimport.Options{}); err != nil {
		t.Fatal(err)
	}

	if got := ownerOf(t, db, 600); got != sharedPID {
		t.Fatalf("with no local player the archived PID is kept, got %d", got)
	}

	// * the player arrives and sets a record of their own on another level
	addAccount(t, db, "SomePlayer", sharedPID)

	if _, err := db.Exec(`INSERT INTO datastore.course_records (data_id, slot, first_pid, best_pid, best_score, creation_date, update_date)
		VALUES (601, 0, $1, $1, 999, $2, $2)`, sharedPID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	moved, err := database.SeparateAllAccounts(db)
	if err != nil || len(moved) != 1 {
		t.Fatalf("moved %v, %v; want one person moved", moved, err)
	}

	if got := ownerOf(t, db, 600); got != database.RemapFirst {
		t.Fatalf("archived level owned by %d, want %d", got, database.RemapFirst)
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.objects WHERE owner = $1`, sharedPID); n != 0 {
		t.Fatalf("player still owns %d archived objects", n)
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.course_records WHERE data_id = 600 AND best_pid = $1`, database.RemapFirst); n != 1 {
		t.Fatal("the archived record did not move")
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.course_records WHERE data_id = 601 AND best_pid = $1 AND first_pid = $1`, sharedPID); n != 1 {
		t.Fatal("the player's own record moved")
	}

	// * running it again changes nothing
	if moved, err := database.SeparateAllAccounts(db); err != nil || len(moved) != 0 {
		t.Fatalf("second run moved %v, %v", moved, err)
	}
}

func TestAPlayerWhoAdoptedTheirOriginalAccountKeepsTheirLevels(t *testing.T) {
	db := openDB(t)
	addAccount(t, db, "zaxonork", sharedPID) // the archive's name, in another case

	lvl := level(700)
	lvl.CreatorMii = mii()

	if err := levelimport.ImportStub(db, lvl, levelimport.Options{}); err != nil {
		t.Fatal(err)
	}

	if got := ownerOf(t, db, 700); got != sharedPID {
		t.Fatalf("owned by %d, want the player's own PID", got)
	}

	if to, err := database.SeparateArchivedIdentity(db, sharedPID, "zaxonork"); err != nil || to != 0 {
		t.Fatalf("moved to %d, %v; want nothing moved", to, err)
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.pid_remap`); n != 0 {
		t.Fatalf("%d remap rows, want none", n)
	}
}

func TestALevelImportedWithoutItsCreatorsNameIsGivenBackWhenTheNameTurnsOutToMatch(t *testing.T) {
	db := openDB(t)
	addAccount(t, db, "Zaxonork", sharedPID)

	// * the whole-archive index names no creator: a stranger is assumed
	unnamed := level(800)
	unnamed.Creator = ""

	if err := levelimport.ImportStub(db, unnamed, levelimport.Options{}); err != nil {
		t.Fatal(err)
	}

	if got := ownerOf(t, db, 800); got != database.RemapFirst {
		t.Fatalf("unnamed level owned by %d, want %d", got, database.RemapFirst)
	}

	// * a full answer names the creator: it is the player, so both levels are theirs again
	named := level(801)
	named.CreatorMii = mii()

	if err := levelimport.ImportStub(db, named, levelimport.Options{}); err != nil {
		t.Fatal(err)
	}

	for _, id := range []int64{800, 801} {
		if got := ownerOf(t, db, id); got != sharedPID {
			t.Fatalf("level %d owned by %d, want the player's PID", id, got)
		}
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.pid_remap`); n != 0 {
		t.Fatalf("%d remap rows left, want none", n)
	}
}

func TestPeopleWithoutALocalNamesakeKeepTheirPID(t *testing.T) {
	db := openDB(t)
	addAccount(t, db, "SomePlayer", 1234567890)

	if err := levelimport.ImportStub(db, withRecord(level(900), 1700000001, "Other"), levelimport.Options{}); err != nil {
		t.Fatal(err)
	}

	if got := ownerOf(t, db, 900); got != sharedPID {
		t.Fatalf("owned by %d, want %d", got, sharedPID)
	}

	if n := count(t, db, `SELECT COUNT(*) FROM datastore.course_records WHERE best_pid = 1700000001`); n != 1 {
		t.Fatal("record holder's PID changed")
	}
}
