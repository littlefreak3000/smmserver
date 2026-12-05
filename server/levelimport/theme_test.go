package levelimport_test

import (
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
