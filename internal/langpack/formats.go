package langpack

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

// Formats is how a language writes dates, times and numbers (formats.yaml). A pack that has the file gives all of it,
// but clock_hour and between_half; one that has none writes like its base language (de-CH like de), else like English.
//
// The patterns of a day fill in {weekday} (Sat), {weekday_long} (Saturday), {day} (3), {day2} (03), {month} (October),
// {month_short} (Oct), {month_number} (10), {month2} (10) and {year}; those of a time of day {hour} (8, 20), {hour2}
// (08, 20), {hour12} (8), {minute2} (05) and {ampm} (am, pm). The others say in their comments what they fill in.
type Formats struct {
	Weekdays     []string `yaml:"weekdays"`      // short, Sunday first: Sun, Mon …
	WeekdaysLong []string `yaml:"weekdays_long"` // Sunday first
	Months       []string `yaml:"months"`
	MonthsShort  []string `yaml:"months_short"`

	Full   string `yaml:"full"`   // a day with its weekday: Sat, 24 October 2026
	Long   string `yaml:"long"`   // 24 October 2026
	Medium string `yaml:"medium"` // 24 Oct 2026
	Short  string `yaml:"short"`  // 24/10/2026

	Clock       string   `yaml:"clock"`        // a time of day: 8:30 pm
	ClockHour   string   `yaml:"clock_hour"`   // a full hour, where it leaves out the minutes: 8 pm
	AMPM        []string `yaml:"ampm"`         // what {ampm} says before and after noon
	At          string   `yaml:"at"`           // a time of day on its own: {time}, as 20:00 Uhr
	Between     string   `yaml:"between"`      // from one time to another on a day: {from}–{to}
	BetweenHalf string   `yaml:"between_half"` // the same in one half of the day, {from} without {ampm}: 8–11 pm
	DateTime    string   `yaml:"date_time"`    // a day and a time: {date}, {time}
	Until       string   `yaml:"until"`        // from a time to a time on another day: {from} until {to}
	Span        string   `yaml:"span"`         // from a day to another: {from} – {to}

	List          string `yaml:"list"`           // the last of a list: {list} and {last}
	ListSeparator string `yaml:"list_separator"` // between the others: ", "
	Ordinal       Text   `yaml:"ordinal"`        // {n} as an ordinal number, by the ordinal plural categories: 1st
	// Nth: the weeks of a month, for "the second Tuesday": first, second, third, fourth, fifth, last
	Nth     []string `yaml:"nth"`
	Repeats Repeats  `yaml:"repeats"`

	Cancelled string `yaml:"cancelled"`  // an event, or a date of a series, that does not take place
	Postponed string `yaml:"postponed"`  // an event that does not take place at its date, the new one still to come
	MovedDay  string `yaml:"moved_day"`  // a date moved from another day: Moved from {date}
	MovedTime string `yaml:"moved_time"` // moved from another time on its day: Moved from {time}

	Decimal string `yaml:"decimal"` // the decimal separator: "." or ","

	// VagueLinks are the texts of links that say nothing of where they lead ("here", "more"), in lower case: the
	// accessibility check names a link with one of them (see package a11y). Optional.
	VagueLinks []string `yaml:"vague_links"`

	code string // the language whose plural rules the forms follow
}

// Repeats are the sentences of the rule of a recurring event (see Formats.Repeat). Each takes the interval in {n}, and
// its forms go by it: "Every day" for one, "Every {n} days" for the others.
type Repeats struct {
	Daily          Text   `yaml:"daily"`           // {n}
	Weekly         Text   `yaml:"weekly"`          // {n}, the weekdays in {days}: Every {n} weeks on {days}
	Monthly        Text   `yaml:"monthly"`         // by date: {n}, {day}, {ordinal}: Every month on the {ordinal}
	MonthlyWeekday Text   `yaml:"monthly_weekday"` // by weekday: {n}, {nth}, {days}: Every month on the {nth} {days}
	Yearly         Text   `yaml:"yearly"`          // {n}, {day}, {ordinal}, {month}: Every year on {day} {month}
	Until          string `yaml:"until"`           // the rule in {rule}, its last day in {date}: {rule}, until {date}
	Count          Text   `yaml:"count"`           // {rule} and the number of dates in {n}: {rule}, {n} times
}

// Rule is what the sentence of the rule of a recurring event says (see Formats.Repeat).
type Rule struct {
	Every    string         // day, week, month or year
	Interval int            // every how many of them
	Days     []time.Weekday // week: the weekdays; month by weekday: the weekday
	MonthDay int            // month by date, year: the day of the month
	Nth      int            // month by weekday: 1 to 5, -1 for the last
	Month    time.Month     // year
	Until    string         // the last day, written out; "" for none
	Count    int            // how many dates; 0 for any number
}

// the placeholders of the patterns
var (
	dayPlaceholders = []string{
		"{weekday}", "{weekday_long}", "{day}", "{day2}", "{month}", "{month_short}", "{month_number}", "{month2}",
		"{year}",
	}
	clockPlaceholders = []string{"{hour}", "{hour2}", "{hour12}", "{minute2}", "{ampm}"}
)

// pattern is a pattern of Formats for the checks: its name in formats.yaml, the text, the placeholders it may have,
// whether it must be there.
type pattern struct {
	name     string
	text     Text
	allowed  []string
	required bool
}

func (f *Formats) patterns() []pattern {
	plain := func(s string) Text { return Text{Plain: s} }
	return []pattern{
		{"full", plain(f.Full), dayPlaceholders, true},
		{"long", plain(f.Long), dayPlaceholders, true},
		{"medium", plain(f.Medium), dayPlaceholders, true},
		{"short", plain(f.Short), dayPlaceholders, true},
		{"clock", plain(f.Clock), clockPlaceholders, true},
		{"clock_hour", plain(f.ClockHour), clockPlaceholders, false},
		{"at", plain(f.At), []string{"{time}"}, true},
		{"between", plain(f.Between), []string{"{from}", "{to}"}, true},
		{"between_half", plain(f.BetweenHalf), []string{"{from}", "{to}"}, false},
		{"date_time", plain(f.DateTime), []string{"{date}", "{time}"}, true},
		{"until", plain(f.Until), []string{"{from}", "{to}"}, true},
		{"span", plain(f.Span), []string{"{from}", "{to}"}, true},
		{"list", plain(f.List), []string{"{list}", "{last}"}, true},
		{"list_separator", plain(f.ListSeparator), nil, true},
		{"ordinal", f.Ordinal, []string{"{n}"}, true},
		{"repeats.daily", f.Repeats.Daily, []string{"{n}"}, true},
		{"repeats.weekly", f.Repeats.Weekly, []string{"{n}", "{days}"}, true},
		{"repeats.monthly", f.Repeats.Monthly, []string{"{n}", "{day}", "{ordinal}"}, true},
		{"repeats.monthly_weekday", f.Repeats.MonthlyWeekday, []string{"{n}", "{nth}", "{days}"}, true},
		{"repeats.yearly", f.Repeats.Yearly, []string{"{n}", "{day}", "{ordinal}", "{month}"}, true},
		{"repeats.until", plain(f.Repeats.Until), []string{"{rule}", "{date}"}, true},
		{"repeats.count", f.Repeats.Count, []string{"{rule}", "{n}"}, true},
		{"cancelled", plain(f.Cancelled), nil, true},
		{"postponed", plain(f.Postponed), nil, true},
		{"moved_day", plain(f.MovedDay), []string{"{date}"}, true},
		{"moved_time", plain(f.MovedTime), []string{"{time}"}, true},
		{"decimal", plain(f.Decimal), nil, true},
	}
}

// readFormats reads formats.yaml; nil and the problems where it is not complete or not right.
func readFormats(data []byte) (*Formats, []string) {
	var formats Formats
	if err := yaml.UnmarshalWithOptions(data, &formats, yaml.Strict()); err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", FormatsFile, err)}
	}
	var problems []string
	for _, list := range []struct {
		name  string
		items []string
		count int
	}{
		{"weekdays", formats.Weekdays, 7},
		{"weekdays_long", formats.WeekdaysLong, 7},
		{"months", formats.Months, 12},
		{"months_short", formats.MonthsShort, 12},
		{"nth", formats.Nth, 6},
	} {
		if len(list.items) != list.count || slices.Contains(list.items, "") {
			problems = append(problems, fmt.Sprintf("%s: %s needs %d names", FormatsFile, list.name, list.count))
		}
	}
	usesAMPM := false
	for _, pattern := range formats.patterns() {
		if pattern.text.Empty() {
			if pattern.required {
				problems = append(problems, fmt.Sprintf("%s: %s is missing", FormatsFile, pattern.name))
			}
			continue
		}
		if problem := pattern.text.problem(); problem != "" {
			problems = append(problems, fmt.Sprintf("%s: %s: %s", FormatsFile, pattern.name, problem))
		}
		forms := pattern.text.Forms
		if forms == nil {
			forms = map[string]string{"": pattern.text.Plain}
		}
		for _, form := range forms {
			for _, used := range placeholders(form) {
				if !slices.Contains(pattern.allowed, used) {
					problems = append(problems,
						fmt.Sprintf("%s: %s: %s is no placeholder of it", FormatsFile, pattern.name, used))
				}
				usesAMPM = usesAMPM || used == "{ampm}"
			}
		}
	}
	if usesAMPM && (len(formats.AMPM) != 2 || slices.Contains(formats.AMPM, "")) {
		problems = append(problems, fmt.Sprintf("%s: ampm needs what {ampm} says before and after noon", FormatsFile))
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return &formats, nil
}

// Date writes a day in a style: full (Sat, 24 October 2026), long (24 October 2026), medium (24 Oct 2026) or short
// (24/10/2026); any other style is long.
func (f *Formats) Date(style string, day time.Time) string {
	pattern := f.Long
	switch style {
	case "full":
		pattern = f.Full
	case "medium":
		pattern = f.Medium
	case "short":
		pattern = f.Short
	}
	return fill(pattern,
		"{weekday}", f.Weekdays[day.Weekday()], "{weekday_long}", f.WeekdaysLong[day.Weekday()],
		"{day}", strconv.Itoa(day.Day()), "{day2}", fmt.Sprintf("%02d", day.Day()),
		"{month}", f.Months[day.Month()-1], "{month_short}", f.MonthsShort[day.Month()-1],
		"{month_number}", strconv.Itoa(int(day.Month())), "{month2}", fmt.Sprintf("%02d", int(day.Month())),
		"{year}", strconv.Itoa(day.Year()))
}

// Time writes a time of day: 20:00, 8 pm.
func (f *Formats) Time(t time.Time) string {
	if t.Minute() == 0 && f.ClockHour != "" {
		return f.clock(f.ClockHour, t, true)
	}
	return f.clock(f.Clock, t, true)
}

// clock fills a pattern of a time of day in; without ampm, {ampm} stays empty.
func (f *Formats) clock(pattern string, moment time.Time, ampm bool) string {
	hour12 := moment.Hour() % 12
	if hour12 == 0 {
		hour12 = 12
	}
	half := ""
	if ampm && len(f.AMPM) == 2 {
		half = f.AMPM[moment.Hour()/12]
	}
	return strings.TrimSpace(fill(pattern,
		"{hour}", strconv.Itoa(moment.Hour()), "{hour2}", fmt.Sprintf("%02d", moment.Hour()),
		"{hour12}", strconv.Itoa(hour12),
		"{minute2}", fmt.Sprintf("%02d", moment.Minute()), "{ampm}", half))
}

// TimeAt writes a time of day on its own: 20:00 Uhr, 8 pm.
func (f *Formats) TimeAt(t time.Time) string { return fill(f.At, "{time}", f.Time(t)) }

// TimeSpan writes the times from one to another on a day: 20:00–23:00 Uhr, 8–11 pm.
func (f *Formats) TimeSpan(from, to time.Time) string {
	if f.BetweenHalf != "" && (from.Hour() < 12) == (to.Hour() < 12) {
		pattern := f.Clock
		if from.Minute() == 0 && f.ClockHour != "" {
			pattern = f.ClockHour
		}
		return fill(f.BetweenHalf, "{from}", f.clock(pattern, from, false), "{to}", f.Time(to))
	}
	return fill(f.Between, "{from}", f.Time(from), "{to}", f.Time(to))
}

// DayAndTime writes a day and a time of day, both written already: Sat, 24 October 2026, 8 pm.
func (f *Formats) DayAndTime(date, clock string) string {
	return fill(f.DateTime, "{date}", date, "{time}", clock)
}

// FromTo writes from a time to a time on another day, both written already.
func (f *Formats) FromTo(from, to string) string { return fill(f.Until, "{from}", from, "{to}", to) }

// DaySpan writes from one day to another, both written already.
func (f *Formats) DaySpan(from, to string) string { return fill(f.Span, "{from}", from, "{to}", to) }

// Join writes a list: "Tuesday", "Tuesday and Thursday", "Monday, Tuesday and Thursday".
func (f *Formats) Join(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return fill(f.List, "{list}", strings.Join(items[:len(items)-1], f.ListSeparator), "{last}", items[len(items)-1])
}

// OrdinalOf writes a number as an ordinal one: 1st, 1.
func (f *Formats) OrdinalOf(number int) string {
	text := f.Ordinal.Plain
	if f.Ordinal.Forms != nil {
		text = f.Ordinal.Forms["other"]
		if form, ok := f.Ordinal.Forms[OrdinalCategory(f.code, number)]; ok {
			text = form
		}
		if form, ok := f.Ordinal.Forms["="+strconv.Itoa(number)]; ok {
			text = form
		}
	}
	return fill(text, "{n}", strconv.Itoa(number))
}

// WeekdayList writes weekdays out, Monday first: "Tuesday and Thursday".
func (f *Formats) WeekdayList(days []time.Weekday) string {
	names := make([]string, 0, len(days))
	for offset := 1; offset <= 7; offset++ {
		for _, day := range days {
			if day == time.Weekday(offset%7) {
				names = append(names, f.WeekdaysLong[day])
			}
		}
	}
	return f.Join(names)
}

// Repeat says what rule a recurring event follows: "Every Tuesday and Thursday, until 30 June 2027", "Jeden Monat am
// zweiten Dienstag".
func (f *Formats) Repeat(rule Rule) string {
	interval := strconv.Itoa(rule.Interval)
	form := func(text Text) string { return text.For(f.code, rule.Interval) }
	var out string
	switch rule.Every {
	case "day":
		out = fill(form(f.Repeats.Daily), "{n}", interval)
	case "week":
		out = fill(form(f.Repeats.Weekly), "{n}", interval, "{days}", f.WeekdayList(rule.Days))
	case "month":
		if rule.Nth != 0 {
			out = fill(form(f.Repeats.MonthlyWeekday), "{n}", interval, "{nth}", f.Nth[nthIndex(rule.Nth)],
				"{days}", f.WeekdayList(rule.Days))
		} else {
			out = fill(form(f.Repeats.Monthly), "{n}", interval, "{day}", strconv.Itoa(rule.MonthDay),
				"{ordinal}", f.OrdinalOf(rule.MonthDay))
		}
	case "year":
		out = fill(form(f.Repeats.Yearly), "{n}", interval, "{day}", strconv.Itoa(rule.MonthDay),
			"{ordinal}", f.OrdinalOf(rule.MonthDay), "{month}", f.Months[rule.Month-1])
	}
	switch {
	case rule.Until != "":
		out = fill(f.Repeats.Until, "{rule}", out, "{date}", rule.Until)
	case rule.Count > 0:
		out = fill(f.Repeats.Count.For(f.code, rule.Count), "{rule}", out, "{n}", strconv.Itoa(rule.Count))
	}
	return out
}

// nthIndex is the place of a week of the month (1 to 5, -1 for the last) in Nth.
func nthIndex(nth int) int {
	if nth < 1 || nth > 5 {
		return 5
	}
	return nth - 1
}

// Number writes a number written with a decimal point ("1.5") with the decimal separator of the language.
func (f *Formats) Number(s string) string { return strings.Replace(s, ".", f.Decimal, 1) }

// fill fills the placeholders of a text in from pairs of a placeholder (with its braces) and a value.
func fill(text string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(text)
}
