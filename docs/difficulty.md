# Difficulty

The game's difficulty lists (the 100 Mario Challenge and the difficulty filter) ask for levels in a range of difficulty.
In the original game, difficulty was the clear rate: clears divided by attempts. The server uses the same scale, from 0
to 100 percent, but adjusts levels that have few attempts.

## The adjusted clear rate

A clear rate means little with few attempts: 3 clears in 3 attempts isn't really "100 %". The server pulls such levels
towards a typical level, as if a few extra attempts at the typical clear rate had been added:

```
score = (clears + mean × strength) / (attempts + strength)
```

The default is `mean 0.2, strength 3`. These values come from a random sample of 300 archived levels, whose median is
about 200 attempts:
- a level with 400 or more attempts moves by less than a point;
- 21 clears in 21 attempts becomes 90 %, and 4 clears in 8 becomes 42 %.

Levels with no attempts aren't in the difficulty lists.

## Levels with few plays appear in neighbouring ranges

Each level is offered for a range with the probability that its true clear rate is in that range. With 600 attempts at
12 %, a level practically always lands in 5-19 %. With 12 attempts at 12 %, it lands in 5-19 % about two times in three,
and otherwise in 0-4 % or 20-49 %. Lists stay mostly true to their range, with a few borderline levels from next door.

## The difficulty buttons

Each of the game's four buttons maps to one band of `SMM_POOL_BANDS`, lowest clear rate first:

| `SMM_POOL_BANDS` | Super Expert | Expert | Normal | Easy |
|---|---|---|---|---|
| `5,20,50` (default) | 0-4 % | 5-19 % | 20-49 % | 50-100 % |
| `10,30,60,85` | 0-9 % | 10-29 % | 30-59 % | 60-85 % |
| `0.5,2,5` | 0-0.5 % | 0.5-2 % | 2-5 % | 5-100 % |

- The numbers are the top edge of each band. A level exactly on an edge belongs to the band above it.
- Edges can have up to two decimals, for example to split the hardest levels more finely. A band with a
  decimal edge uses the level's exact score, not its score rounded to whole percent. Challenge seeds on bands with only
  whole edges give the same lists as before.
- The last number is the top of Easy. When it's below 100, easier levels are left out.
- You can set 4 to 9 bands. With more than 4, the buttons share the bands evenly.
- The pool keeps the same number of levels in every band, so each button has levels to offer.
- The start-up log prints each button's range.

## Settings

| Setting | Effect |
|---|---|
| `SMM_DIFFICULTY_PRIOR` | `MEAN,STRENGTH` (default `0.2,3`). A higher strength pulls harder. `off` uses raw clear rates. |
| `SMM_POOL_BANDS` | The band edges above. |
| `SMM_DIFFICULTY_CEILING` | Highest clear rate a level may have in difficulty lists, for example `80`. The pool stops downloading easier levels, and the lists skip any it already holds. Newest and most-starred lists aren't affected. |
| `SMM_DIFFICULTY_FLOOR` | Lowest clear rate a level may have in difficulty lists, up to two decimals, for example `0.4`. Super Expert then starts there. The pool stops downloading harder levels, and the lists skip any it already holds, even with the prior's soft edges. It must be below the top of the hardest band. Newest and most-starred lists aren't affected. |

Changing these settings needs only a restart: the server recomputes every level's value at start.

## Caches and the index

Which band a level falls into depends on `SMM_DIFFICULTY_PRIOR`, so a [cache](cache.md) and a
[whole-archive index](whole-archive.md) each record the setting they were built with and keep using it. For an index,
the setting is part of its fingerprint and challenge codes. Rebuild the index if you change it.

## Limits

Attempts include every retry by the same player. A hard level that people keep retrying looks harder than the share of
players who finish it. The archive has no per-player counts, so the server can't correct for this.
