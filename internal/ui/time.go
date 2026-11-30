package ui

import (
	"strconv"
	"time"
)

// Ago says when t was, seen from now, in English (NFR-51): "just now",
// "5 minutes ago", "yesterday", "3 days ago", then the date ("2 Oct
// 2026"). Future times read "in 5 minutes", "tomorrow". Days count calendar dates in t's location.
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	future := d < 0
	if future {
		d = -d
	}
	unit := func(n int, one string) string {
		s := strconv.Itoa(n) + " " + one
		if n != 1 {
			s += "s"
		}
		if future {
			return "in " + s
		}
		return s + " ago"
	}
	switch {
	case d < 45*time.Second:
		if future {
			return "in a moment"
		}
		return "just now"
	case d < 90*time.Second:
		return unit(1, "minute")
	case d < 45*time.Minute:
		return unit(int((d+30*time.Second)/time.Minute), "minute")
	case d < 90*time.Minute:
		return unit(1, "hour")
	case d < 20*time.Hour:
		return unit(int((d+30*time.Minute)/time.Hour), "hour")
	}
	days := calendarDays(t, now)
	if days < 0 {
		days = -days
	}
	switch {
	case days <= 1 && future:
		return "tomorrow"
	case days <= 1:
		return "yesterday"
	case days < 7:
		return unit(days, "day")
	}
	return Date(t, now)
}

// Date is an absolute date as tickit writes it everywhere: "27 Nov 2026".
// now is kept for the callers that pass it.
func Date(t, _ time.Time) string { return t.Format(DateLayout) }

// DateLayout is the layout of Date, for a date without a time.Time.
const DateLayout = "2 Jan 2006"

// Absolute is the full date and time with its zone, for a title: "Friday,
// 16 October 2026, 13:24 CEST".
func Absolute(t time.Time) string {
	return t.Format("Monday, 2 January 2006, 15:04 MST")
}

// calendarDays counts the dates from t to now in t's location.
func calendarDays(t, now time.Time) int {
	now = now.In(t.Location())
	a := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}
