package store

import "context"

// Fingerprint gives a text that is different after every change that an app would show: libraries, the state of their storage, books that came, went or were opened. It does
// not say what changed.
func (c *Catalog) Fingerprint(ctx context.Context) (string, error) {
	var fingerprint string
	// A file read again by reader 2 still counts as one read file, but the sum grows from 1 to 2.
	// That makes progress visible while a scan in another process reads it again.
	err := c.db.QueryRowContext(ctx, `SELECT json_array(
		(SELECT json_group_array(json_array(id, name, removed_at)) FROM libraries),
		(SELECT json_group_array(json_array(id, state, last_good_scan_at, last_file_count)) FROM sources),
		(SELECT json_array(count(*), max(added_at), count(hidden_at)) FROM books),
		(SELECT json_array(count(read_version), sum(read_version), sum(presence = 'MISSING')) FROM files))`).Scan(&fingerprint)

	return fingerprint, err
}
