package server

import (
	"testing"
	"time"
)

func TestBackupSchedule(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	daily := BackupSettings{Schedule: "daily", Hour: 3}
	weekly := BackupSettings{Schedule: "weekly", Hour: 3}
	cases := []struct {
		b         BackupSettings
		now, last string
		due       bool
		next      string
	}{
		{daily, "2026-12-12 02:00", "2026-12-11 03:00", false, "2026-12-12 03:00"},
		{daily, "2026-12-12 03:01", "2026-12-11 03:00", true, "2026-12-12 03:01"},
		{daily, "2026-12-12 04:00", "2026-12-12 03:00", false, "2026-12-13 03:00"},
		{daily, "2026-12-12 10:00", "1970-01-01 01:00", true, "2026-12-12 10:00"},
		{weekly, "2026-12-12 03:01", "2026-12-11 03:00", false, "2026-12-18 03:00"},
		{weekly, "2026-12-18 03:01", "2026-12-11 03:00", true, "2026-12-18 03:01"},
		{weekly, "2026-12-18 02:59", "2026-12-11 03:00", false, "2026-12-18 03:00"},
		{BackupSettings{Schedule: "off"}, "2026-12-18 03:01", "1970-01-01 01:00", false, ""},
	}
	for i, c := range cases {
		now, last := at(c.now), at(c.last)
		if got := c.b.due(now, last); got != c.due {
			t.Errorf("%d: due = %v, want %v", i, got, c.due)
		}
		n := c.b.next(now, last)
		if (c.next == "" && !n.IsZero()) || (c.next != "" && !n.Equal(at(c.next))) {
			t.Errorf("%d: next = %v, want %s", i, n, c.next)
		}
	}
}
