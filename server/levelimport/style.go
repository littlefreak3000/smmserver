package levelimport

import (
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
)

// Game styles as the first field of meta_binary numbers them; course lists draw their style from it. A level the game
// uploaded itself has 0 for Super Mario Bros.; sending 1 for every level showed them all as Super Mario Bros. 3.
const (
	StyleSMB  = 0 // "M1"
	StyleSMB3 = 1 // "M3"
	StyleSMW  = 2 // "MW"
	StyleNSMB = 3 // "WU"
)

// styleOffset is where a decompressed course area names its game style (two ASCII characters).
const styleOffset = 0x6A

func styleOf(course []byte) uint32 {
	switch string(course[styleOffset : styleOffset+2]) {
	case "M3":
		return StyleSMB3
	case "MW":
		return StyleSMW
	case "WU":
		return StyleNSMB
	}

	return StyleSMB
}

// FixStyles rewrites the style in meta_binary of archive levels imported before it followed the course file, and returns
// how many changed. Those all say SMB3, so only rows that say so are read; levels players uploaded here are not touched.
// Idempotent. A level whose file is missing or unreadable is left alone.
func FixStyles(db *sql.DB, coursesDir string) (int, error) {
	rows, err := db.Query(`SELECT o.data_id, o.meta_binary FROM datastore.objects o
		JOIN datastore.level_sources l ON l.data_id = o.data_id
		WHERE length(o.meta_binary) = 44 AND substr(o.meta_binary, 1, 4) = X'00000001'`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	wrong := map[int64][]byte{} // data ID -> corrected meta_binary

	for rows.Next() {
		var id int64
		var meta []byte
		if err := rows.Scan(&id, &meta); err != nil {
			return 0, err
		}

		bin, err := os.ReadFile(filepath.Join(coursesDir, strconv.FormatInt(id, 10)+".bin"))
		if err != nil {
			continue
		}

		chunks, err := Split(bin)
		if err != nil || chunks.Style == StyleSMB3 {
			continue
		}

		binary.BigEndian.PutUint32(meta, chunks.Style)
		wrong[id] = meta
	}

	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck

	for id, meta := range wrong {
		if _, err := tx.Exec(`UPDATE datastore.objects SET meta_binary = $1 WHERE data_id = $2`, meta, id); err != nil {
			return 0, err
		}
	}

	return len(wrong), tx.Commit()
}
