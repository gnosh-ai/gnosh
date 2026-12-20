package ui

import (
	"fmt"
	"strings"
	"time"

	conway "github.com/bendory/conway-hebrew-calendar"
)

// The Hebrew calendar in gnosh's bar, opened (Jae, 20 December 2026: "once
// expanded show the hebrew calendar too. and see the 'gno' repl, comment
// about that"; spec/DECISIONS.md item 470). gno's REPL greets with the
// Hebrew date (gnovm/cmd/gno/repl.go), and Jae's comment there says why:
// "The hebrew calendar is known to have missing years of 164~168 years ...
// One good estimate for the span of the missing years is 165", and every
// fiftieth year is a Jubilee, which begins in the seventh month. The bar
// takes the day from the package the REPL takes it from, which agrees with
// the exact arithmetic of Dershowitz and Reingold on every day from 1800 to
// 2500 (the test that showed it is in the DECISIONS entry), and says the
// year once more, counted with the missing years. The REPL adds the 165
// years to the Gregorian date before it converts, so that its day and month
// are those of a day 165 years on (on 19 December 2026 it says 2 Tevet
// 5952, a week from 9 Tevet); the bar keeps the day's own day and month,
// since what is missing is years. The day is the civil day, from midnight,
// as the REPL takes it, and not the one that begins at sunset.

// missingYears is the span of the missing years, by the comment's estimate.
const missingYears = 165

// hebrewDay is the Hebrew date of t's day; counted is its year counted with
// the missing years, and jubilee says that year is a fiftieth and the month
// the seventh (the REPL's test). ok is false where the calendar has no day.
func hebrewDay(t time.Time) (d conway.HebrewDate, counted int, jubilee, ok bool) {
	defer func() {
		// (The package panics before the year 1 and at a month it does
		// not know: the bar then has no Hebrew date, and goes on.)
		if recover() != nil {
			d, counted, jubilee, ok = conway.HebrewDate{}, 0, false, false
		}
	}()
	d = conway.ToHebrewDate(t)
	counted = d.Y + missingYears
	return d, counted, counted%50 == 0 && d.M == conway.Tishrei, true
}

// hebrewText says t's day in the Hebrew calendar, as the bar shows it:
//
//	9 Tevet 5787 · 5952 with the missing years
//
// and "· jubilee!" after it in the seventh month of a Jubilee's year; "" when
// the calendar has no day for t.
func hebrewText(t time.Time) string {
	d, counted, jubilee, ok := hebrewDay(t)
	if !ok {
		return ""
	}
	s := fmt.Sprintf("%d %s %d · %d with the missing years", d.D, strings.ReplaceAll(d.M.String(), "_", " "), d.Y, counted)
	if jubilee {
		s += " · jubilee!"
	}
	return s
}
