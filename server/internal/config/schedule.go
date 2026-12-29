package config

import (
	"fmt"
	"strings"
	"time"
)

// Schedule says when a folder is scanned without being asked: "every 6h" is {Every: 6h}, "daily 02:05" is {Daily: true, Hour: 2, Minute: 5}.
// The zero value is "off".
type Schedule struct {
	Every        time.Duration
	Daily        bool
	Hour, Minute int
}

// ParseSchedule reads the text of a scan setting.
func ParseSchedule(text string) (Schedule, error) {
	text = strings.TrimSpace(text)

	if text == "off" {
		return Schedule{}, nil
	}

	// "every   6h" splits into "every" and "  6h". TrimLeft removes only the separator spaces.
	word, value, _ := strings.Cut(text, " ")
	value = strings.TrimLeft(value, " ")

	switch word {
	case "every":
		duration, err := time.ParseDuration(value)

		if err == nil {
			// Two scans within scan.RestTime, 10 minutes, count as one for missing files. The shortest time must be longer than that.
			if duration < 15*time.Minute {
				return Schedule{}, fmt.Errorf("%q is too often. The shortest is %q", text, "every 15m")
			}

			return Schedule{Every: duration}, nil
		}
	case "daily":
		// The length check rejects "2:00", which time.Parse accepts as 02:00.
		if len(value) == len("02:00") {
			clock, err := time.Parse("15:04", value)

			if err == nil {
				return Schedule{Daily: true, Hour: clock.Hour(), Minute: clock.Minute()}, nil
			}
		}
	}

	return Schedule{}, fmt.Errorf("%q is not a time to scan. Use %q, %q or %q", text, "off", "every 6h", "daily 02:00")
}

// Off is true when nothing is scanned by itself.
func (s Schedule) Off() bool {
	return s.Every == 0 && !s.Daily
}

// Next gives the time of the next scan. last is when the last one started, or the zero time. An "every" that was missed while the program was
// off is due at once. A missed "daily" waits for the next night, because people chose the hour on purpose.
func (s Schedule) Next(last, now time.Time) time.Time {
	if s.Off() {
		return time.Time{}
	}

	if s.Daily {
		year, month, day := now.Date()
		next := time.Date(year, month, day, s.Hour, s.Minute, 0, 0, now.Location())

		// After today's 02:00, make tomorrow's 02:00 by date. A clock change can make the day 23 hours long.
		for !next.After(now) {
			day++
			next = time.Date(year, month, day, s.Hour, s.Minute, 0, 0, now.Location())
		}

		return next
	}

	if last.IsZero() {
		return now
	}

	// If the clock went from 10:00 back to 09:00, count the wait from 09:00.
	if last.After(now) {
		last = now
	}

	next := last.Add(s.Every)

	if next.Before(now) {
		return now
	}

	return next
}
