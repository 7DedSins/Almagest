package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"time"
)

// Run is the record of one scan of a source.
type Run struct {
	ID, SourceID             string
	StartedAt, FinishedAt    time.Time // FinishedAt is zero while running or after the program was killed.
	Outcome                  string    // "", "OK", "PARTIAL", "REJECTED_SHRINK", "REJECTED_EMPTY" or "FAILED".
	Seen, New, Changed, Lost int
	Detail                   string // The reason, for people.
}

// StartRun writes that a scan begins, and removes old records. The newest 100 of each source stay.
func (c *Catalog) StartRun(ctx context.Context, sourceID string, at time.Time) (id string, err error) {
	// rand.Text gives a new 26-character id for this scan.
	id = rand.Text()
	err = c.inTx(ctx, false, func(tx *sql.Tx) error {
		if err := requireID(ctx, tx, "sources", "source", sourceID); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx, "INSERT INTO scan_runs (id, source_id, started_at) VALUES (?, ?, ?)",
			id, sourceID, at.UTC().Format(catalogTimeLayout))

		if err != nil {
			return err
		}

		// Keep the new row even if the clock jumped back. Of 100 older rows, keep the newest 99.
		_, err = tx.ExecContext(ctx, `DELETE FROM scan_runs WHERE rowid IN (
			SELECT rowid FROM scan_runs WHERE source_id = ? AND id <> ?
			ORDER BY started_at DESC, rowid DESC LIMIT -1 OFFSET 99)`, sourceID, id)

		return err
	})

	if err != nil {
		return "", err
	}

	return id, nil
}

// FailRun writes that a scan failed and why. FinishScan writes the end of all other scans.
func (c *Catalog) FailRun(ctx context.Context, id, detail string) error {
	result, err := c.db.ExecContext(ctx, "UPDATE scan_runs SET finished_at = ?, outcome = 'FAILED', detail = ? WHERE id = ?",
		saveTime(time.Now()), saveText(cleanText(detail)), id)

	return mustAffect(result, err, "scan run", id)
}

// Runs gives up to limit scans of a source, newest first.
func (c *Catalog) Runs(ctx context.Context, sourceID string, limit int) ([]Run, error) {
	// A running scan has NULL for its finished time and counts. Read the counts as 0.
	return readFor(ctx, c, "sources", "source", sourceID, `SELECT id, source_id, started_at, finished_at,
		COALESCE(outcome, ''), COALESCE(files_seen, 0), COALESCE(files_new, 0), COALESCE(files_changed, 0),
		COALESCE(files_lost, 0), COALESCE(detail, '') FROM scan_runs WHERE source_id = ? ORDER BY started_at DESC, rowid DESC LIMIT ?`,
		func(row scanner) (Run, error) {
			var run Run
			err := row.Scan(&run.ID, &run.SourceID, (*catalogTime)(&run.StartedAt), (*catalogTime)(&run.FinishedAt),
				&run.Outcome, &run.Seen, &run.New, &run.Changed, &run.Lost, &run.Detail)

			return run, err
		}, max(0, limit))
}

// finishRun writes the end of a scan as a part of the transaction of FinishScan.
func finishRun(ctx context.Context, tx *sql.Tx, sourceID string, end ScanEnd, detail any) error {
	switch end.Outcome {
	case "OK", "PARTIAL", "REJECTED_SHRINK", "REJECTED_EMPTY", "FAILED":
	default:
		return fmt.Errorf("unknown scan outcome %q", end.Outcome)
	}

	// A run from another source matches no row, just like an unknown id.
	result, err := tx.ExecContext(ctx, `UPDATE scan_runs SET finished_at = ?, outcome = ?,
		files_seen = ?, files_new = ?, files_changed = ?, files_lost = ?, detail = ? WHERE id = ? AND source_id = ?`,
		saveTime(time.Now()), end.Outcome, end.Seen, end.New, end.Changed, end.Lost, detail, end.RunID, sourceID)

	return mustAffect(result, err, "scan run", end.RunID)
}
