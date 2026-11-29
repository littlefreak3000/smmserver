# The whole archive

The archive holds about 10 million levels (about 470 GB of level files). By default the server only offers the few
thousand levels in its pool. There are two ways to go further:

| You want | Use | Disk |
|---|---|---|
| Lists that draw from **every** level, with nothing to download by hand | **the hub** (below) | about 7 GB when complete, plus the levels played |
| The same, built yourself | **the index** (below) | about 4.5 GB, plus the levels played |
| Every level file on disk, for offline play | the Archive Team files | 556 GB; the server can't import them yet |

Don't try `cache build --levels 10000000`. At the polite request rate, that takes about 230 days of constant downloads.

## From the hub

With `SMM_HUB_URL` set, the server copies the metadata of every archived level from the other servers in the network, a
few thousand levels at a time (`SMM_HUB_SYNC`, on by default). It works the same as an index you build yourself:

- On the first start it waits up to a minute for the first 30,000 levels, then starts.
- The rest arrives in the background: all of it in about 8 hours. The index is rebuilt as it grows, while the server runs.
- The copy is kept in `data/hub`: about 3 GB of metadata chunks plus the index built from them.
- Every chunk is checked against a list signed by the network's admin, whoever sent it.
- With `SMM_SHARE_URL`, the server passes its chunks on to other servers (see the settings file).

An index of your own (`data/index.sqlite` or `SMM_INDEX`) takes precedence: then nothing is synced.

## The source

The Archive Team saved the game's levels in 2021, as the archive.org item
[`super_mario_maker_courses_202105`](https://archive.org/details/super_mario_maker_courses_202105). It holds:

- `courses.jsonl.zst` (about 5.5 GB): one metadata record per level. This is what the index is built from.
- 1,000 `chunk*.warc.gz` files (about 540 MB each): the crawled level files.

The item is access-restricted: downloading needs an archive.org login. Enter your login only into archive.org's own
tools, never into this server.

## Building the index

1. Create an archive.org account and sign in.
2. Download **only** `courses.jsonl.zst`, not the whole item. You can use the `ia` tool (Python):
   ```
   pip install internetarchive
   ia configure
   ia download super_mario_maker_courses_202105 courses.jsonl.zst
   ```
   or save the file from the item's page in a signed-in browser.
3. Try a small piece first:
   ```
   smm-server index build --from super_mario_maker_courses_202105/courses.jsonl.zst --out try.sqlite --limit 1000
   ```
   If the records aren't recognised, the command lists the field names it found. Please report them in an issue.
4. Build the full index (minutes to tens of minutes):
   ```
   smm-server index build --from super_mario_maker_courses_202105/courses.jsonl.zst --out data/index.sqlite
   ```
   It prints how many levels it indexed, how many it skipped (levels with no attempts can't be placed by difficulty), and
   the index's **fingerprint**.
5. Restart the server. It uses `data/index.sqlite` automatically (or set `SMM_INDEX` to another path).

`smm-server index info data/index.sqlite` shows an index's level count, clear-rate spread and fingerprint. The builder
also reads `.jsonl` and `.jsonl.gz` files.

## Using the index

- Lists pick from every indexed level. The server downloads the picked levels in the background, and immediately when
  the game opens one.
- A level the Wayback Machine never captured is marked as unavailable and isn't offered again.
- `SMM_LIST_WAIT=<seconds>` makes a list wait that long for its levels to finish downloading.
- `SMM_CACHE_MAX_MB` keeps the downloaded levels within a disk limit.
- For [challenge seeds](../README.md#playing-the-same-levels-everywhere), everyone needs the same index. Compare
  fingerprints, or have one person build the index and share `index.sqlite`.
- An index isn't used in a data folder that holds a locked [cache](cache.md).

How the index works inside the server is described in [whole-archive-index.md](whole-archive-index.md).
