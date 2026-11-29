# Event courses

The game's **event courses** menu lists courses that Nintendo published for tie-ins and tournaments. The game builds the
menu from one file, data ID **900000**, which the server serves from `data/courses/900000.bin`. The Internet Archive
holds the original list and its 46 courses (data IDs 930000 to 930050).

## Making a list

```
smm-server events example > events.json       # a starting point; edit it
smm-server events build events.json           # writes data/courses/900000.bin
smm-server events dump data/courses/900000.bin
```

No restart is needed. The server notices a changed file the next time the game opens Course World, and the game shows a
"new event courses" notice.

Each event in `events.json`:

| Key | Meaning |
|---|---|
| `course` | The course the event opens, as the game shows it (`"9007-0000-00BB-FD3B"`) or as a data ID. It must be in the server's catalog. |
| `courses` | A list of courses, used instead of `course`. Each becomes its own entry, titled `title 1/3`, `title 2/3`, and so on. |
| `title`, `description` | Text for every language: titles hold at most 32 characters, descriptions at most 370. |
| `titles`, `descriptions` | Text per language, which overrides the above: `ja`, `en-US`, `fr-US`, `es-US`, `en-EU`, `fr-EU`, `es-EU`, `de`, `it`, `nl`, `ru`, `pt`. |
| `start`, `end` | `2026-10-25` or `2026-10-25T18:00:00Z`. The end defaults to 100 years after the start. |
| `pack` | Optional banner pack name, such as `Boss049.pack`. |

Text that doesn't fit is an error. It's never cut off.

## File format

All numbers are big-endian. Text is UTF-16BE, NUL-terminated within a fixed-size field. The file is
`4 + count × 9,784` bytes: a `u32` count, then one record per event.

| Offset | Size | Field |
|---|---|---|
| +0 | 8 | data ID of the course |
| +8 | 12 × 66 | titles: one 33-character field per language, in the order listed above |
| +800 | 12 × 742 | descriptions: one 371-character field per language; `\r\n` is a line break |
| +9704 | 1 | 1 if there is a banner pack |
| +9705 | 1 | 0 |
| +9706 | 26 | pack name, 13 characters |
| +9732 | 1 | flag (1 in every original record) |
| +9733 | 3 | padding |
| +9736 | 24 | start: six `u32` values, year, month, day, hour, minute, second |
| +9760 | 24 | end, in the same form |

The original file has leftover text after some terminators. The reader ignores it, and the writer writes zeros there.
The code is in `server/events`.
