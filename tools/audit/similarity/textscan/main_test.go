package main

import (
	"reflect"
	"testing"
)

func TestWordsAndFold(t *testing.T) {
	if got := words("hello, world_1 @x"); !reflect.DeepEqual(got, []string{"hello", "world_1", "@x"}) {
		t.Errorf("words = %q", got)
	}
	// Case-folded (the sharp s is two letters), and the brand made one token.
	if got := fold("Crush is CRUSHING Stra\U000000dfe"); got != "@ is @ing strasse" {
		t.Errorf("fold = %q", got)
	}
	if countWords("a b-c  d") != 4 {
		t.Errorf("countWords")
	}
}

func TestSentences(t *testing.T) {
	text := "One two three four five. Six seven eight nine ten!\n\n- a b c d e f\n1. g h i j k\n| x | y |"
	want := []string{"one two three four five", "six seven eight nine ten", "a b c d e f", "g h i j k"}
	if got := sentences(fold(text)); !reflect.DeepEqual(got, want) {
		t.Errorf("sentences = %q", got)
	}
	// A run of four words is no sentence.
	if got := sentences("a b c d. e f g h i"); !reflect.DeepEqual(got, []string{"e f g h i"}) {
		t.Errorf("sentences = %q", got)
	}
}

func TestBestOrder(t *testing.T) {
	l := []best{{5, 0, 3, "b"}, {7, 1, 0, "a"}, {7, 1, 2, "a"}, {7, 0, 9, "z"}}
	sortDesc(l)
	want := []best{{7, 1, 2, "a"}, {7, 1, 0, "a"}, {7, 0, 9, "z"}, {5, 0, 3, "b"}}
	if !reflect.DeepEqual(l, want) {
		t.Errorf("order = %v", l)
	}
}
