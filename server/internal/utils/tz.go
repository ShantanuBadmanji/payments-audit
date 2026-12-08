package utils

import (
	"errors"
	"fmt"
	"time"
)

const DateLayout = "2006-01-02"

// LoadTimezone loads an IANA timezone. "Local" and "" are rejected so the
// result never depends on the server's own timezone.
func LoadTimezone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("invalid timezone %q", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q", name)
	}
	return loc, nil
}

// ValidTimezone reports whether name is a loadable IANA timezone.
func ValidTimezone(name string) bool {
	_, err := LoadTimezone(name)
	return err == nil
}

// ParseDate parses a YYYY-MM-DD calendar date in loc, returning local midnight.
func ParseDate(s string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation(DateLayout, s, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date %q, expected YYYY-MM-DD", s)
	}
	return t, nil
}

// DayBounds returns the UTC half-open interval [start, end) covering the
// calendar day date in loc. Because it is computed from local midnights it is
// DST-safe: a day can be 23 or 25 hours long.
func DayBounds(date string, loc *time.Location) (start, end time.Time, err error) {
	return RangeBounds(date, date, loc)
}

// RangeBounds returns the UTC half-open interval from local midnight of
// startDate up to local midnight after endDate (both dates inclusive).
func RangeBounds(startDate, endDate string, loc *time.Location) (start, end time.Time, err error) {
	s, err := ParseDate(startDate, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	e, err := ParseDate(endDate, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if e.Before(s) {
		return time.Time{}, time.Time{}, errors.New("end date is before start date")
	}
	next := time.Date(e.Year(), e.Month(), e.Day()+1, 0, 0, 0, 0, loc)
	return s.UTC(), next.UTC(), nil
}

// DaysBetween counts calendar days in [startDate, endDate], inclusive.
func DaysBetween(startDate, endDate string) (int, error) {
	s, err := time.Parse(DateLayout, startDate)
	if err != nil {
		return 0, fmt.Errorf("invalid date %q", startDate)
	}
	e, err := time.Parse(DateLayout, endDate)
	if err != nil {
		return 0, fmt.Errorf("invalid date %q", endDate)
	}
	return int(e.Sub(s).Hours()/24) + 1, nil
}
