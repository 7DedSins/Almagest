-- Libraries that are made in the browser. The runner records this file as version "0006_library_origin".

-- managed_by is FILE for a library from the settings file, and BROWSER for one that was made while the server ran. Every library from before came from the file.
ALTER TABLE libraries ADD COLUMN managed_by TEXT NOT NULL DEFAULT 'FILE';

-- removed_at hides a library and stops its scans. Its books and everybody's places in them stay, and the same folder brings it back.
ALTER TABLE libraries ADD COLUMN removed_at TEXT;

-- files_lost is how many known files a scan did not find. The owner sees this number before saying that they are really gone.
ALTER TABLE scan_runs ADD COLUMN files_lost INTEGER;
