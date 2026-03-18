package engine

import "testing"

func TestNormalizeMode(t *testing.T) {
	if got, want := normalizeMode("0644"), "644"; got != want {
		t.Fatalf("normalizeMode(0644) = %q, want %q", got, want)
	}
	if got, want := normalizeMode("755"), "755"; got != want {
		t.Fatalf("normalizeMode(755) = %q, want %q", got, want)
	}
}

func TestShellQuote(t *testing.T) {
	input := "it's ok"
	got := shellQuote(input)
	want := `'it'"'"'s ok'`
	if got != want {
		t.Fatalf("shellQuote(%q) = %q, want %q", input, got, want)
	}
}
