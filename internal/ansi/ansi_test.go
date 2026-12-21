package ansi

import (
	"reflect"
	"testing"
)

func TestParseLineColorsAndReset(t *testing.T) {
	input := "\x1b[0;32mok: [web-01]\x1b[0m plain \x1b[1;33mchanged\x1b[0m"
	got := ParseLine(input)
	want := []Span{
		{Text: "ok: [web-01]", Cls: "ansi-fg-2"},
		{Text: " plain "},
		{Text: "changed", Cls: "ansi-fg-3 ansi-bold"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseLine = %#v, want %#v", got, want)
	}
}

func TestStatefulParserAcrossLines(t *testing.T) {
	p := NewParser()
	line1 := p.Parse("\x1b[31mfatal: error")
	line2 := p.Parse("continued\x1b[0m done")

	if len(line1) != 1 || line1[0].Cls != "ansi-fg-1" {
		t.Fatalf("line1 = %#v", line1)
	}
	want2 := []Span{
		{Text: "continued", Cls: "ansi-fg-1"},
		{Text: " done"},
	}
	if !reflect.DeepEqual(line2, want2) {
		t.Fatalf("line2 = %#v, want %#v", line2, want2)
	}
}

func TestStripAndNonSGRSequences(t *testing.T) {
	raw := "\x1b]0;title\x07\x1b[2K\x1b[38;5;2mok\x1b[0m: [web-01]\r"
	if got := Strip(raw); got != "ok: [web-01]" {
		t.Fatalf("Strip = %q, want %q", got, "ok: [web-01]")
	}
	spans := ParseLine(raw)
	if len(spans) != 2 || spans[0].Cls != "ansi-fg-2" || spans[0].Text != "ok" {
		t.Fatalf("unexpected spans: %#v", spans)
	}
}
