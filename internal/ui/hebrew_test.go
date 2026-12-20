package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The Hebrew date in the bar (Jae, 20 December 2026: "once expanded show
// the hebrew calendar too. and see the 'gno' repl, comment about that"): the
// day's own Hebrew date, then its year counted with the 165 missing years of
// Jae's comment in gno's REPL, and "jubilee!" in the seventh month of a
// fiftieth year so counted. Known days: the Saturday it was written on, the
// Day of Atonement of 5785 (5950 so counted, a Jubilee's), the first day of
// Hanukkah 5787, the new year 5787, the Day of Atonement of 5835 (6000), and
// the day before 5785 began, which is no Jubilee's.
func TestHebrewText(t *testing.T) {
	for day, want := range map[string]string{
		"2026-12-19": "9 Tevet 5787 · 5952 with the missing years",
		"2024-10-12": "10 Tishrei 5785 · 5950 with the missing years · jubilee!",
		"2026-12-05": "25 Kislev 5787 · 5952 with the missing years",
		"2026-09-12": "1 Tishrei 5787 · 5952 with the missing years",
		"2074-10-01": "10 Tishrei 5835 · 6000 with the missing years · jubilee!",
		"2024-10-02": "29 Elul 5784 · 5949 with the missing years",
	} {
		at, err := time.ParseInLocation("2006-01-02", day, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		if got := hebrewText(at.Add(17 * time.Hour)); got != want {
			t.Errorf("%s: %q, want %q", day, got, want)
		}
	}
	// The second Adar of a leap year, and the first, are named so.
	var names []string
	for at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC); at.Year() == 2027; at = at.AddDate(0, 0, 1) {
		s := hebrewText(at)
		if strings.Contains(s, "_") || s == "" {
			t.Fatalf("%s: %q", at.Format("2006-01-02"), s)
		}
		names = append(names, s)
	}
	all := strings.Join(names, "\n")
	if !strings.Contains(all, " Adar I 5787") || !strings.Contains(all, " Adar II 5787") {
		t.Errorf("5787's two months of Adar are not named Adar I and Adar II")
	}
	// Before the calendar's first year there is no Hebrew date, and no
	// panic.
	if got := hebrewText(time.Date(0, 6, 1, 0, 0, 0, 0, time.UTC)); got != "" {
		t.Errorf("in the year 0: %q", got)
	}
}

// The package the bar and gno's REPL take the Hebrew date from agrees with
// the exact arithmetic of the calendar (Dershowitz and Reingold,
// Calendrical Calculations, chapter 8) on every day from 1900 to 2300.
func TestHebrewDayIsExact(t *testing.T) {
	months := map[int]string{1: "Nissan", 2: "Iyar", 3: "Sivan", 4: "Tamuz", 5: "Av", 6: "Elul", 7: "Tishrei",
		8: "Marcheshvan", 9: "Kislev", 10: "Tevet", 11: "Shevat", 12: "Adar", 13: "Adar_II"}
	differ := 0
	for at := time.Date(1900, 1, 1, 12, 0, 0, 0, time.UTC); at.Year() <= 2300; at = at.AddDate(0, 0, 1) {
		y, m, d := hebrewFromFixed(fixedFrom(at))
		name := months[m]
		if m == 12 && hebrewLeap(y) {
			name = "Adar_I"
		}
		want := fmt.Sprintf("%d %s %d", d, name, y)
		got, _, _, ok := hebrewDay(at)
		if !ok || got.String() != want {
			if differ++; differ <= 5 {
				t.Errorf("%s: %q, the exact %q", at.Format("2006-01-02"), got, want)
			}
		}
	}
	if differ > 0 {
		t.Errorf("%d days differ", differ)
	}
}

// The calendar's exact arithmetic, on days counted from the first of
// January of the year 1 (R.D. 1), for TestHebrewDayIsExact.

const hebrewEpoch = -1373427 // R.D. of 1 Tishrei of the year 1

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func fixedFrom(t time.Time) int { return floorDiv(int(t.Unix()), 86400) + 719163 }

func hebrewLeap(y int) bool { return floorMod(7*y+1, 19) < 7 }

func floorMod(a, b int) int { return a - b*floorDiv(a, b) }

func hebrewElapsed(y int) int {
	months := floorDiv(235*y-234, 19)
	parts := 12084 + 13753*months
	days := 29*months + floorDiv(parts, 25920)
	if floorMod(3*(days+1), 7) < 3 {
		return days + 1
	}
	return days
}

func hebrewNewYear(y int) int {
	ny0, ny1, ny2 := hebrewElapsed(y-1), hebrewElapsed(y), hebrewElapsed(y+1)
	fix := 0
	switch {
	case ny2-ny1 == 356:
		fix = 2
	case ny1-ny0 == 382:
		fix = 1
	}
	return hebrewEpoch + ny1 + fix
}

func hebrewMonthDays(m, y int) int {
	days := hebrewNewYear(y+1) - hebrewNewYear(y)
	switch {
	case m == 2 || m == 4 || m == 6 || m == 10 || m == 13,
		m == 12 && !hebrewLeap(y),
		m == 8 && days != 355 && days != 385,
		m == 9 && (days == 353 || days == 383):
		return 29
	}
	return 30
}

func fixedFromHebrew(y, m, d int) int {
	last := 12
	if hebrewLeap(y) {
		last = 13
	}
	days := hebrewNewYear(y) + d - 1
	if m < 7 {
		for i := 7; i <= last; i++ {
			days += hebrewMonthDays(i, y)
		}
		for i := 1; i < m; i++ {
			days += hebrewMonthDays(i, y)
		}
	} else {
		for i := 7; i < m; i++ {
			days += hebrewMonthDays(i, y)
		}
	}
	return days
}

func hebrewFromFixed(date int) (y, m, d int) {
	y = int(float64(date-hebrewEpoch) / (35975351.0 / 98496.0)) // (then up to the year)
	for hebrewNewYear(y+1) <= date {
		y++
	}
	m = 7
	if date >= fixedFromHebrew(y, 1, 1) {
		m = 1
	}
	for date > fixedFromHebrew(y, m, hebrewMonthDays(m, y)) {
		m++
	}
	return y, m, date - fixedFromHebrew(y, m, 1) + 1
}
