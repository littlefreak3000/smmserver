package levelimport

import (
	"errors"

	"github.com/PretendoNetwork/super-mario-maker/ash0"
)

// Course themes, the byte at 0x6D of a decompressed course area.
const (
	ThemeOverworld   = 0
	ThemeUnderground = 1
	ThemeCastle      = 2
	ThemeAirship     = 3
	ThemeWater       = 4
	ThemeGhostHouse  = 5
)

const themeOffset = 0x6D

// Theme returns the theme of a level's main area, from its stored course file (.bin).
func Theme(bin []byte) (int, error) {
	c, err := Split(bin)
	if err != nil {
		return 0, err
	}

	raw, err := ash0.Decompress(c.Course)
	if err != nil {
		return 0, err
	}

	if len(raw) <= themeOffset {
		return 0, errors.New("the course data is too small")
	}

	return int(raw[themeOffset]), nil
}
