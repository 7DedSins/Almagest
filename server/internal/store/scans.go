package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ScanEnd is how a scan ended.
type ScanEnd struct {
	State           string    // "OK", "DEGRADED" (some places not seen), "STALE" (suspect) or "UNREACHABLE".
	Detail          string    // The reason, for people. Empty when State is "OK".
	Good            bool      // The scan reached its end, and its result can be believed. Only then may it mark files.
	At              time.Time // When the scan started.
	Absent, Missing []string  // The ids of files that were not found for the first time, and of those that are missing now.

	RunID, Outcome           string // The record from StartRun, and a word such as "PARTIAL" for it. An empty RunID writes no record.
	Seen, New, Changed, Lost int    // Files, for the record.
}

// FinishScan saves the state of the source, the marks of its files and the run, all together or nothing.
func (c *Catalog) FinishScan(ctx context.Context, sourceID string, end ScanEnd) error {
	return c.inTx(ctx, false, func(tx *sql.Tx) error {
		if err := requireID(ctx, tx, "sources", "source", sourceID); err != nil {
			return err
		}

		switch end.State {
		case "OK", "DEGRADED", "UNREACHABLE", "STALE":
		default:
			return fmt.Errorf("unknown scan state %q", end.State)
		}

		detail := saveText(cleanText(end.Detail))

		if end.RunID != "" {
			if err := finishRun(ctx, tx, sourceID, end, detail); err != nil {
				return err
			}
		}

		if !end.Good {
			if len(end.Absent) != 0 || len(end.Missing) != 0 {
				return errors.New("a scan that was not good cannot mark files")
			}

			_, err := tx.ExecContext(ctx, "UPDATE sources SET state = ?, state_detail = ? WHERE id = ?", end.State, detail, sourceID)

			return err
		}

		if err := markScanFiles(ctx, tx, sourceID, end); err != nil {
			return err
		}

		// The subquery runs after the marks. With 10 present files and 2 of them marked, it counts 8.
		_, err := tx.ExecContext(ctx, `UPDATE sources SET state = ?, state_detail = ?, last_good_scan_at = ?,
			last_file_count = (SELECT COUNT(*) FROM files WHERE source_id = sources.id AND presence = 'PRESENT')
			WHERE id = ?`, end.State, detail, saveTime(end.At), sourceID)

		return err
	})
}

// markScanFiles marks files. The WHERE finds no row when an id belongs to another source or when the step is not allowed, for example
// from MISSING back to ABSENT_ONCE. mustAffect then gives an error, and the transaction undoes the marks before it.
func markScanFiles(ctx context.Context, tx *sql.Tx, sourceID string, end ScanEnd) error {
	for _, id := range end.Missing {
		result, err := tx.ExecContext(ctx, `UPDATE files SET presence = 'MISSING'
			WHERE id = ? AND source_id = ? AND presence IN ('PRESENT', 'ABSENT_ONCE')`, id, sourceID)

		if err := mustAffect(result, err, "file", id); err != nil {
			return err
		}
	}

	for _, id := range end.Absent {
		result, err := tx.ExecContext(ctx, `UPDATE files SET presence = 'ABSENT_ONCE'
			WHERE id = ? AND source_id = ? AND presence = 'PRESENT'`, id, sourceID)

		if err := mustAffect(result, err, "file", id); err != nil {
			return err
		}
	}

	return nil
}
