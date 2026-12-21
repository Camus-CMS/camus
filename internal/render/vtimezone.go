package render

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A calendar that writes times on the clock of a time zone (TZID) describes the zone itself (VTIMEZONE, RFC 5545
// 3.6.5): when its clocks change, and by how much. Go knows the changes of a zone but not its rules, so vtimezone finds
// the changes of a year and writes each as a yearly rule ("the last Sunday of March"), where the following years keep
// to it, else as the list of its days.

// zoneYears is how many years after the first one vtimezone checks a rule against, or lists the changes of.
const zoneYears = 20

// zoneChange is a change of the clocks of a zone: the moment, the offsets before and after (seconds east of UTC), and
// the name and the kind of the time after it.
type zoneChange struct {
	at       time.Time
	from, to int
	name     string
	daylight bool
}

// wall is the time the clocks showed just before the change, which is what a VTIMEZONE names it by (as a time without
// a zone, here in UTC).
func (c zoneChange) wall() time.Time { return c.at.UTC().Add(time.Duration(c.from) * time.Second) }

// vtimezone describes loc from the year first on, for the dates of a calendar that begin in that year or later.
func vtimezone(loc *time.Location, first int) []string {
	lines := []string{"BEGIN:VTIMEZONE", "TZID:" + loc.String()}
	changes := zoneChanges(loc, first)
	if len(changes) == 0 { // a zone without summer time
		name, offset := time.Date(first, 1, 1, 0, 0, 0, 0, loc).Zone()
		start := time.Date(first, 1, 1, 0, 0, 0, 0, time.UTC).Format(icsLocal)
		lines = append(lines, "BEGIN:STANDARD", "DTSTART:"+start, "TZOFFSETFROM:"+zoneOffset(offset),
			"TZOFFSETTO:"+zoneOffset(offset), "TZNAME:"+name, "END:STANDARD")
		return append(lines, "END:VTIMEZONE")
	}
	later := make([][]zoneChange, zoneYears)
	for n := range later {
		later[n] = zoneChanges(loc, first+1+n)
	}
	for _, change := range changes {
		kind := "STANDARD"
		if change.daylight {
			kind = "DAYLIGHT"
		}
		lines = append(lines, "BEGIN:"+kind, "DTSTART:"+change.wall().Format(icsLocal))
		rule, ok := yearlyRule(change, later)
		if ok {
			lines = append(lines, "RRULE:"+rule)
		} else if days := changeDays(change, later); len(days) > 0 {
			lines = append(lines, "RDATE:"+strings.Join(days, ","))
		}
		lines = append(lines, "TZOFFSETFROM:"+zoneOffset(change.from), "TZOFFSETTO:"+zoneOffset(change.to),
			"TZNAME:"+change.name, "END:"+kind)
	}
	return append(lines, "END:VTIMEZONE")
}

// zoneChanges are the changes of the clocks of loc in a year, in order.
func zoneChanges(loc *time.Location, year int) []zoneChange {
	var changes []zoneChange
	day, end := time.Date(year, 1, 1, 0, 0, 0, 0, loc), time.Date(year+1, 1, 1, 0, 0, 0, 0, loc)
	_, offset := day.Zone()
	for ; day.Before(end); day = day.Add(24 * time.Hour) {
		next := day.Add(24 * time.Hour)
		if _, after := next.Zone(); after == offset {
			continue
		}
		low, high := day.Unix(), next.Unix() // the change lies after low and at or before high, to the second
		for high-low > 1 {
			middle := low + (high-low)/2
			if _, at := time.Unix(middle, 0).In(loc).Zone(); at == offset {
				low = middle
			} else {
				high = middle
			}
		}
		at := time.Unix(high, 0).In(loc)
		name, after := at.Zone()
		changes = append(changes, zoneChange{at: at, from: offset, to: after, name: name, daylight: at.IsDST()})
		offset = after
	}
	return changes
}

// sameKind finds the change of a later year that is of the same kind as change (between the same offsets).
func sameKind(change zoneChange, year []zoneChange) (zoneChange, bool) {
	for _, other := range year {
		if other.from == change.from && other.to == change.to {
			return other, true
		}
	}
	return zoneChange{}, false
}

// yearlyRule writes a change as a yearly rule on a weekday of its month ("FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU"), if every
// later year keeps to it.
func yearlyRule(change zoneChange, later [][]zoneChange) (string, bool) {
	wall := change.wall()
	nth := weekOfMonth(wall)
	for _, year := range later {
		other, ok := sameKind(change, year)
		if !ok {
			return "", false
		}
		at := other.wall()
		if at.Month() != wall.Month() || at.Weekday() != wall.Weekday() || weekOfMonth(at) != nth ||
			at.Hour() != wall.Hour() || at.Minute() != wall.Minute() || at.Second() != wall.Second() {
			return "", false
		}
	}
	return fmt.Sprintf("FREQ=YEARLY;BYMONTH=%d;BYDAY=%d%s", wall.Month(), nth,
		strings.ToUpper(wall.Weekday().String()[:2])), true
}

// weekOfMonth is the week of its month a day lies in, 1 to 4, or -1 in the last seven days.
func weekOfMonth(day time.Time) int {
	if day.AddDate(0, 0, 7).Month() != day.Month() {
		return -1
	}
	return (day.Day()-1)/7 + 1
}

// changeDays lists the later changes of the same kind as change, where no yearly rule describes them.
func changeDays(change zoneChange, later [][]zoneChange) []string {
	var days []string
	for _, year := range later {
		if other, ok := sameKind(change, year); ok {
			days = append(days, other.wall().Format(icsLocal))
		}
	}
	return days
}

// zoneOffset writes an offset as iCalendar does: +0100, -0330, +053030.
func zoneOffset(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign, seconds = "-", -seconds
	}
	out := sign + fmt.Sprintf("%02d%02d", seconds/3600, seconds%3600/60)
	if rest := seconds % 60; rest != 0 {
		out += strconv.Itoa(rest/10) + strconv.Itoa(rest%10)
	}
	return out
}
