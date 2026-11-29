# Whole-archive index: how it works

For developers. This describes how the server draws lists from all ~10 million archived levels while downloading only
the ones that are played. For how to build and use an index, see [whole-archive.md](whole-archive.md).

## Pool mode and index mode

| | Pool mode (default) | Index mode |
|---|---|---|
| Levels a list can contain | the local catalog (a few thousand) | every indexed level |
| Filling | background sampling of the metadata API | none: the index is built once |
| Disk | about 50 KB per level | about 4.5 GB for the index, plus the levels played |

With an index, the background pool and its growth are off, and the catalog becomes a cache of the levels actually used.

An index synced from the hub (`server/hubsync`, [whole-archive.md](whole-archive.md#from-the-hub)) is built by the same
builder from the metadata chunks the server holds, and rebuilt as more arrive. `Index.Swap` replaces the open index with
the new file: calls in progress finish on the old one, which is then closed.

## Two stores

- **Index** (`data/index.sqlite`): read-only, one small row per archived level. It holds what's needed to list a level
  and fetch it later. It's attached to the catalog as `archive`.
- **Catalog** (`data/catalog.sqlite`): complete rows (size, `meta_binary`, ratings, rankings) for levels the server has
  listed or served.

```
indexed ──picked for a list──▶ stub ──file fetched──▶ complete ──size limit──▶ removed
(index only)                   (row, no file)         (row + file)             (index only again)
```

`level_sources.fetched` tells stubs apart from complete rows.

## Index schema

```sql
CREATE TABLE levels (
  bucket   INTEGER NOT NULL,   -- difficulty score in whole percent, 0..100
  seq      INTEGER NOT NULL,   -- dense 0..n-1 within the bucket
  id       INTEGER NOT NULL,   -- data ID
  name     TEXT    NOT NULL,
  creator  INTEGER NOT NULL,   -- creator PID
  clears INTEGER NOT NULL, attempts INTEGER NOT NULL, stars INTEGER NOT NULL,
  upload   INTEGER NOT NULL,   -- unix seconds
  expires  INTEGER NOT NULL, rev INTEGER NOT NULL,
  sig      BLOB    NOT NULL,   -- signature part of the original download URL
  dead     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (bucket, seq)
) WITHOUT ROWID;
CREATE TABLE bucket_counts (bucket INTEGER PRIMARY KEY, n INTEGER NOT NULL);
CREATE UNIQUE INDEX levels_id     ON levels(id);
CREATE INDEX        levels_stars  ON levels(stars DESC, id);
CREATE INDEX        levels_upload ON levels(upload DESC, id);
```

- **Wayback URLs.** The original download URL is rebuilt from constants plus `id`, `rev`, `expires` and `sig`, and looked
  up in the Wayback Machine.
- **Size.** A row takes about 385 bytes (`sig` alone is 256 of them), so 10 million levels need about 4-4.5 GB.
- **Metadata.** The index records the difficulty prior it was built with ([difficulty.md](difficulty.md)). The prior is
  part of the fingerprint.

## Drawing a list

The dense `seq` makes a random pick one primary-key lookup, about 30 µs:

1. **Difficulty request** (`ScoreRangeCascadedSearchObject`):
   1. Pick a bucket in the range, weighted by its level count. The 101 counts are kept in memory.
   2. Pick a `seq` at random within that bucket.
   3. Keep the level with the probability that its true clear rate lies in the requested range. Candidates come from 25
      points beyond the range ([difficulty.md](difficulty.md)).
   4. Repeat until the list is full.
2. **Recommended list:** the same over 0-100.
3. **Newest and most starred:** the secondary indexes.
4. **Open by course ID:** `levels_id`.
5. **Dead levels** (`dead = 1`) are skipped and redrawn, so `seq` stays dense.
6. **Seeded lists:** each acceptance draw comes from the seed's own random stream, so a seed gives the same levels in the
   same order on any server with the same index. A known-answer test (`index/seed_vector_test.go`) keeps this fixed.

## From pick to playable level

- **Stub.** A picked level gets a catalog row without a file. Its size is 0 and its `meta_binary` is empty. The importer
  is the same one pool mode uses.
- **Prefetch.** After a list is returned, a background worker downloads its files in list order, one Wayback request a
  second. It completes each stub (file, size, `meta_binary`) and validates the four ASH0 sections.
- **Ensure before use.** Requests that need the real size or `meta_binary` (`GetMeta*`, `PrepareGetObject`,
  `GetObjectInfos`) first call `ensureFetched(id)`: a single-flight fetch that jumps the queue. Listing never triggers a
  download by itself.
- **Failure.** A level with no usable capture is marked dead, removed from the catalog, and redrawn.
- **Size limit.** `SMM_CACHE_MAX_MB` removes the oldest downloaded levels. Levels a local account starred or made are
  kept.

## Building

`smm-server index build` streams the input (`.jsonl`, `.gz` or `.zst`) into a temporary table. It then assigns `seq` with
`row_number()` in `(bucket, id)` order and builds the indexes. Records without a level ID or URL are refused, and levels
with no attempts are skipped. The code is in `server/index`, `server/selection`, `server/challenge` and
`server/pool/lazy.go`.
