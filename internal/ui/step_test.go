package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// Off a terminal a step must reduce to exactly one line: the result. Anything
// that redraws would litter a log with cursor control, and announcing the step
// as well as reporting it would double every entry.
func TestStepIsOneLineWhenNotInteractive(t *testing.T) {
	var buf bytes.Buffer
	old := Err
	Err = &buf
	defer func() { Err = old }()
	SetColor(false)

	Start("fetching origin").Done("3 branches")

	got := buf.String()
	if n := strings.Count(strings.TrimRight(got, "\n"), "\n"); n != 0 {
		t.Errorf("expected one line, got %d:\n%s", n+1, got)
	}
	if strings.ContainsAny(got, "\r\x1b") {
		t.Errorf("emitted cursor control off a terminal: %q", got)
	}
	for _, want := range []string{SymOK, "fetching origin", "3 branches"} {
		if !strings.Contains(got, want) {
			t.Errorf("result line is missing %q: %q", want, got)
		}
	}
}

func TestStepDoneAsRelabels(t *testing.T) {
	var buf bytes.Buffer
	old := Err
	Err = &buf
	defer func() { Err = old }()
	SetColor(false)

	Start("fetching origin").DoneAs("fetched origin", "")
	if got := buf.String(); !strings.Contains(got, "fetched origin") || strings.Contains(got, "fetching") {
		t.Errorf("DoneAs did not replace the label: %q", got)
	}
}

// A step must report once. A double Done would print two result lines for one
// piece of work.
func TestStepFinishesOnlyOnce(t *testing.T) {
	var buf bytes.Buffer
	old := Err
	Err = &buf
	defer func() { Err = old }()
	SetColor(false)

	s := Start("work")
	s.Done("")
	s.Done("")
	s.Fail("")
	if n := strings.Count(buf.String(), "\n"); n != 1 {
		t.Errorf("expected exactly one result line, got %d:\n%s", n, buf.String())
	}
}

func TestDurationIsShort(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Millisecond:   "0.4s",
		18300 * time.Millisecond: "18.3s",
		124 * time.Second:        "2m04s",
	} {
		if got := Duration(d); got != want {
			t.Errorf("Duration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestBlockIsIndentedAndTrimmed(t *testing.T) {
	var buf bytes.Buffer
	old := Err
	Err = &buf
	defer func() { Err = old }()
	SetColor(false)

	var many []string
	for i := 0; i < 100; i++ {
		many = append(many, "line")
	}
	Block(strings.Join(many, "\n"))

	got := buf.String()
	if !strings.Contains(got, "earlier lines omitted") {
		t.Errorf("long output was not trimmed:\n%s", got)
	}
	if strings.Count(got, "\n") > 50 {
		t.Errorf("block is still too long: %d lines", strings.Count(got, "\n"))
	}
	Block("")
	if strings.Count(buf.String(), "\n") > 50 {
		t.Error("empty block printed a frame")
	}
}
