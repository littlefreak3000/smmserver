package main

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/PretendoNetwork/super-mario-maker/levelimport"
)

// courseTheme reads the theme of a level's main area from its file in the courses or uploads folder. A level's theme
// never changes, so each is read once.
func courseTheme(dirs ...string) func(dataID uint64) (int, bool) {
	var known sync.Map

	return func(id uint64) (int, bool) {
		if t, ok := known.Load(id); ok {
			return t.(int), true
		}

		name := strconv.FormatUint(id, 10) + ".bin"

		for _, dir := range dirs {
			bin, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				continue
			}

			theme, err := levelimport.Theme(bin)
			if err != nil {
				return 0, false
			}

			known.Store(id, theme)

			return theme, true
		}

		return 0, false
	}
}
