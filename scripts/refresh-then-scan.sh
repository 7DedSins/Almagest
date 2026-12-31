#!/bin/sh
# Makes new uploads on a cloud drive show up in Almagest. Run it on the computer that has the rclone mount, by hand or from a timer.
#
# It asks rclone to read its list of folders again, waits until the list stays the same, and then asks Almagest for a scan.
# A file that is still being uploaded changes the list, so half a book is never scanned.
#
# It only reads the mounted folder. It never writes to it.
#
# Settings, as variables:
#   MOUNT_DIR        the mounted folder with your books, for example /mnt/pikpak/ebooks
#   SCAN_URL         the address of Almagest, for example http://127.0.0.1:5200
#   SCAN_TOKEN_FILE  a file with a scan token: Settings, Your devices, "Make a scan token". Only you should be able to read it.
#   RC_URL           rclone's remote control. Default http://127.0.0.1:5572. rclone must run with --rc.
#   RC_DIR           the folder to read again, as rclone sees it, for example ebooks. Empty means everything.
#   WAIT_SECONDS     the time between two looks. Default 60.
#
# A password of the remote control goes into RCLONE_RC_USER and RCLONE_RC_PASS. rclone reads them by itself.
set -eu

: "${MOUNT_DIR:?set MOUNT_DIR to the mounted folder with your books}"
: "${SCAN_URL:?set SCAN_URL to the address of Almagest}"
: "${SCAN_TOKEN_FILE:?set SCAN_TOKEN_FILE to a file with a scan token}"
RC_URL=${RC_URL:-http://127.0.0.1:5572}
RC_DIR=${RC_DIR:-}
WAIT_SECONDS=${WAIT_SECONDS:-60}

if [ ! -r "$SCAN_TOKEN_FILE" ]; then
	echo "cannot read the token file $SCAN_TOKEN_FILE" >&2
	exit 1
fi

# list gives every file with its size and date. It fails when rclone or the folder does not answer. It opens no file.
list() {
	if [ -n "$RC_DIR" ]; then
		rclone rc --url "$RC_URL" vfs/refresh recursive=true dir="$RC_DIR" >/dev/null || return 1
	else
		rclone rc --url "$RC_URL" vfs/refresh recursive=true >/dev/null || return 1
	fi

	(cd "$MOUNT_DIR" && ls -lR .)
}

before=$(list)
tries=0

# Two looks in a row must be the same. After 30 different ones, something is uploading for a long time.
while :; do
	sleep "$WAIT_SECONDS"
	now=$(list)

	if [ "$now" = "$before" ]; then
		break
	fi

	before=$now
	tries=$((tries + 1))

	if [ "$tries" -ge 30 ]; then
		echo "the folder still changes, so no scan was started" >&2
		exit 1
	fi
done

# The token goes to curl through its input, so it does not show in the list of running programs.
printf 'header = "Authorization: Bearer %s"\n' "$(cat "$SCAN_TOKEN_FILE")" |
	curl --config - --fail --silent --show-error --output /dev/null \
		--header 'Content-Type: application/json' --data '{}' "${SCAN_URL%/}/api/v1/scans"

echo "a scan was started"
