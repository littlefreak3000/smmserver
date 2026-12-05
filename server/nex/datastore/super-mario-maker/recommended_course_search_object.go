package nex_datastore_super_mario_maker

import (
	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	datastore_super_mario_maker "github.com/PretendoNetwork/nex-protocols-go/v2/datastore/super-mario-maker"
	datastore_super_mario_maker_types "github.com/PretendoNetwork/nex-protocols-go/v2/datastore/super-mario-maker/types"
	datastore_types "github.com/PretendoNetwork/nex-protocols-go/v2/datastore/types"
	datastore_smm_db "github.com/PretendoNetwork/super-mario-maker/database/datastore/super-mario-maker"
	"github.com/PretendoNetwork/super-mario-maker/globals"
	"github.com/PretendoNetwork/super-mario-maker/selection"
)

func RecommendedCourseSearchObject(err error, packet nex.PacketInterface, callID uint32, param datastore_types.DataStoreSearchParam, extraData types.List[types.String]) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		globals.Logger.Error(err.Error())
		return nil, nex.NewError(nex.ResultCodes.DataStore.Unknown, err.Error())
	}

	// * This method is used in 100 Mario and Course World
	// *
	// * extraData seems to be a set of filters defining a
	// * range for a courses success rate
	// *
	// * Course World (All)          ["",  "",   "",    "0", "0"]
	// * Course World (Easy)         ["1", "0",  "34",  "0", "0"]
	// * Course World (Normal)       ["1", "35", "74",  "0", "0"]
	// * Course World (Expert)       ["1", "75", "95",  "0", "0"]
	// * Course World (Super Expert) ["1", "96", "100", "0", "0"]
	// *
	// * Indexes 1 and 2 seem to be a min and max for the *failure*
	// * rate of the courses. This is not taken into account yet,
	// * as the SQL query for this would need to be rather complex.
	// * The last 2 values always seem to be 0, and the first seems
	// * to always be 1 besides filtering for "All"
	// *
	// ! All requests are treated as filtering for "All" right now
	// TODO - Use these ranges to properly filter by difficulty

	// HACK The database load is exponential here and
	length := int(param.ResultRange.Length)
	maxLength := 100
	if length < 0 || length > maxLength {
		globals.Logger.Warningf("Limiting request to %d courses (was %d)", maxLength, length)
		length = maxLength
	}

	// * With the whole-archive index and/or a challenge seed the Selector picks the levels, honoring the difficulty
	// * filter (failure-rate range, see recommendedRange). Otherwise: the original random query.
	// TODO - Use the offet? Real client never uses it, but might be nice for completeness sake?
	var pRankingResults types.List[datastore_super_mario_maker_types.DataStoreCustomRankingResult]

	minClear, maxClear, fine := recommendedRange(extraData)

	if Selector != nil {
		var chosen bool

		pRankingResults, chosen = selectedList(selection.Query{
			Kind: selection.Random, App: Selector.DifficultyApp, Min: minClear, Max: maxClear, Fine: fine, Length: length, NNID: requester(packet),
		}, 0, 0)

		if !chosen {
			pRankingResults = nil
		}
	}

	if pRankingResults == nil {
		var nexError *nex.Error

		pRankingResults, nexError = datastore_smm_db.GetRandomCoursesWithLimit(length)
		if nexError != nil {
			return nil, nexError
		}
	}

	// * the last level of a 100 Mario Challenge is a castle, as on Nintendo's server
	if finalLevel(extraData) {
		pRankingResults = castleFirst(pRankingResults, minClear, maxClear)
	}

	ids := make([]uint64, 0, len(pRankingResults))
	for _, c := range pRankingResults {
		ids = append(ids, uint64(c.MetaInfo.DataID))
	}
	globals.Tracef("Recommended: asked %d (extra=%v), returning %d courses %v", param.ResultRange.Length, extraData, len(ids), ids)

	rmcResponseStream := nex.NewByteStreamOut(globals.SecureServer.LibraryVersions, globals.SecureServer.ByteStreamSettings)

	pRankingResults.WriteTo(rmcResponseStream)

	rmcResponse := nex.NewRMCSuccess(globals.SecureEndpoint, rmcResponseStream.Bytes())
	rmcResponse.ProtocolID = datastore_super_mario_maker.ProtocolID
	rmcResponse.MethodID = datastore_super_mario_maker.MethodRecommendedCourseSearchObject
	rmcResponse.CallID = callID

	return rmcResponse, nil
}
