package nex_datastore_super_mario_maker

import (
	"github.com/PretendoNetwork/nex-go/v2/types"
	datastore_super_mario_maker_types "github.com/PretendoNetwork/nex-protocols-go/v2/datastore/super-mario-maker/types"
	datastore_smm_db "github.com/PretendoNetwork/super-mario-maker/database/datastore/super-mario-maker"
	"github.com/PretendoNetwork/super-mario-maker/globals"
	"github.com/PretendoNetwork/super-mario-maker/levelimport"
)

// CourseTheme returns the theme of a level's main area (levelimport.ThemeCastle and so on); ok is false when the server
// does not hold the level's file. Set by the home server; nil leaves the final level of a challenge to chance.
var CourseTheme func(dataID uint64) (theme int, ok bool)

// castleCandidates is how many random levels of the range are looked at for a castle when the list holds none.
const castleCandidates = 300

// finalLevel says whether a RecommendedCourseSearchObject asks for the last level of a 100 Mario Challenge. The game then
// sends a sixth filter value, "12" (seen on Easy and Super Expert runs), and plays the first level of the list. What 12
// means is not known; it may be the castle and airship themes as bits (1<<2 | 1<<3).
func finalLevel(extra types.List[types.String]) bool {
	return len(extra) >= 6 && string(extra[5]) == "12"
}

type rankingList = types.List[datastore_super_mario_maker_types.DataStoreCustomRankingResult]

// castleFirst moves a castle level to the front of the list the final level is played from: the first castle in the
// list, or else a castle of the catalog in the same clear-rate range (lo-hi percent), which then replaces the last
// entry. The list is unchanged when there is none.
func castleFirst(list rankingList, lo, hi int64) rankingList {
	if CourseTheme == nil || len(list) == 0 {
		return list
	}

	for i, c := range list {
		if theme, ok := CourseTheme(uint64(c.MetaInfo.DataID)); ok && theme == levelimport.ThemeCastle {
			if i > 0 {
				castle := list[i]
				copy(list[1:i+1], list[:i])
				list[0] = castle
			}

			globals.Tracef("Final level of the challenge: castle %d (from the list)", uint64(c.MetaInfo.DataID))

			return list
		}
	}

	if Selector == nil {
		return list
	}

	ids, err := Selector.InRange(lo, hi, castleCandidates)
	if err != nil {
		globals.Logger.Warningf("Looking for a castle level failed: %v", err)
		return list
	}

	for _, id := range ids {
		if theme, ok := CourseTheme(uint64(id)); !ok || theme != levelimport.ThemeCastle {
			continue
		}

		castle := datastore_smm_db.GetCoursesByIDs(0, []int64{id}, 0)
		if len(castle) == 0 {
			continue
		}

		globals.Tracef("Final level of the challenge: castle %d (from the catalog)", id)

		return append(castle, list[:len(list)-1]...)
	}

	globals.Tracef("Final level of the challenge: no castle level in %d-%d%%", lo, hi)

	return list
}
