# Caches

A **cache** is a data folder filled with a chosen set of archived levels ahead of time. Use one to:

- **give everyone the same levels.** Built from a seed, a cache holds the same levels on every computer. That's useful for
  contests, or for friends on different PCs.
- **play offline** with a large collection.
- **share** a set as a zip, so others don't have to download each level.

Stop the server before running these commands.

## Build

```
smm-server cache build --seed "spring contest" --levels 400
```

- `--levels N` is the number of levels, rounded up to a multiple of 4. They're spread evenly over the four difficulty
  bands.
- `--seed WORDS` makes the build repeatable. Everyone who builds the same seed at the same size gets the same levels.
  Upper or lower case and extra spaces don't matter. Without a seed the levels are random.
- Ctrl+C stops a build. Running the same command again continues it.
- Running it again with a larger `--levels` adds levels. The result is the same as building the larger size at once.
- A seeded build needs an empty data folder, for example `SMM_DATA_DIR=./contest smm-server cache build ...`. `--force`
  skips this check, but the result is then no longer repeatable.

When the build finishes, it prints a **fingerprint**: eight characters that identify the exact set of levels. For a
contest, announce the seed, the size and the fingerprint, so players can check theirs match.

`smm-server cache info` shows a folder's level count, size, fingerprint, seed and lock state.

## Play

A seeded cache is **locked**:
- the server fetches no new levels, and the size limit (`SMM_CACHE_MAX_MB`) removes none;
- the seed is on for everyone, so random lists give every player the same levels in the same order;
- the server warns at start if the folder no longer matches its fingerprint.

`smm-server cache unlock` lets the server fetch levels again. `smm-server cache lock` fixes the set again.

## Share

```
smm-server cache export my-cache.zip      # on the computer that built it
smm-server cache import my-cache.zip      # on another computer, into an empty data folder (--force replaces one)
```

The zip holds the levels and their files, but no player data (accounts, players' profiles and records, seeds). Stars
and ratings stay with the levels, so build caches you want to share in a folder nobody has played in. Import checks the
result against the fingerprint.

## Sizes

Downloads are paced to be polite to the volunteer-run archive services, not limited by your connection:

| Levels | Disk | Time |
|---|---|---|
| 400 | 20 MB | 15 minutes |
| 4,000 | 200 MB | 2.5 hours |
| 40,000 | 2 GB | 1 day |

For large sets, build once and share the zip. The whole archive (about 10 million levels) needs the
[index](whole-archive.md) instead.

## When two copies differ

- If the archive services fail to return a level during one build but not another, the two caches differ. Their
  fingerprints show it. Share one person's zip instead.
- A cache records the difficulty setting (`SMM_DIFFICULTY_PRIOR`) it was built with, because that setting decides which
  band each level falls in. The cache keeps using it, whatever the server's own setting says.
