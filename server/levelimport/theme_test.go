package levelimport_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/PretendoNetwork/super-mario-maker/levelimport"
)

func TestThemeOfTheSampleLevel(t *testing.T) {
	bin, err := os.ReadFile("testdata/sample.bin")
	if os.IsNotExist(err) {
		t.Skip("no sample level file: see testdata/README.md")
	}

	theme, err := levelimport.Theme(bin)
	if err != nil {
		t.Fatal(err)
	}

	if theme < levelimport.ThemeOverworld || theme > levelimport.ThemeGhostHouse {
		t.Fatalf("theme %d is not one of the six", theme)
	}

	if _, err := levelimport.Theme([]byte("not a course")); err == nil {
		t.Fatal("a file without course data gave a theme")
	}
}

func TestFixStylesCorrectsEarlierImports(t *testing.T) {
	bin := sample(t)
	chunks, err := levelimport.Split(bin)
	if err != nil {
		t.Fatal(err)
	}

	db := openDB(t)
	dir := t.TempDir()

	if err := levelimport.Import(db, level(778), bin, levelimport.Options{CoursesDir: dir}); err != nil {
		t.Fatal(err)
	}

	right := levelimport.MetaBinary(chunks)
	old := append([]byte{0, 0, 0, levelimport.StyleSMB3}, right[4:]...) // what every import used to store

	if _, err := db.Exec(`UPDATE datastore.objects SET meta_binary = $1 WHERE data_id = 778`, old); err != nil {
		t.Fatal(err)
	}

	want := 1
	if chunks.Style == levelimport.StyleSMB3 {
		want = 0
	}

	for _, expected := range []int{want, 0} { // the second run finds nothing to do
		if n, err := levelimport.FixStyles(db, dir); err != nil || n != expected {
			t.Fatalf("FixStyles = %d, %v; want %d", n, err, expected)
		}
	}

	var meta []byte
	if err := db.QueryRow(`SELECT meta_binary FROM datastore.objects WHERE data_id = 778`).Scan(&meta); err != nil || !bytes.Equal(meta, right) {
		t.Fatalf("meta_binary = %x, want %x (%v)", meta, right, err)
	}
}
