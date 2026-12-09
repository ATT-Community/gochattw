package main

import "testing"

func TestTruncateRunes(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"abcdef", 4, "abc…"},
		{"abc", 5, "abc"},
		{"abc", 0, ""},
		{"áéíóú", 3, "áé…"},
		{"x", 1, "x"},
	}
	for _, c := range cases {
		if got := truncateRunes(c.in, c.n); got != c.want {
			t.Errorf("truncateRunes(%q, %d) = %q, quer %q", c.in, c.n, got, c.want)
		}
	}
}

func TestRuneLen(t *testing.T) {
	if got := runeLen("ação"); got != 4 {
		t.Fatalf("runeLen = %d", got)
	}
}
