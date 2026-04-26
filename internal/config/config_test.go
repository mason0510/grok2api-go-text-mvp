package config

import "testing"

func TestSplitCSV(t *testing.T) {
	got := splitCSV("a, b , ,c")
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("unexpected csv parse result: %#v", got)
	}
}
