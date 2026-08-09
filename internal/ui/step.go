package ui

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// A Step is one unit of visible work: a spinner while it runs, replaced in
// place by a result line when it finishes.
//
// Animation happens only on a terminal. Piped, redirected, or under CI the
// spinner is replaced by a single line announcing the work, so logs stay
// readable and nothing emits cursor control it cannot take back.
type Step struct {
	label string
	start time.Time

	live bool
	stop chan struct{}
	done chan struct{}

	mu       sync.Mutex
	finished bool
}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// spinEvery is slow enough not to burn CPU and fast enough to read as motion.
const spinEvery = 90 * time.Millisecond

// showElapsedAfter keeps timings off short operations, where a number is noise
// rather than information.
const showElapsedAfter = 700 * time.Millisecond

// Start begins a step. Every Start must be matched by Done, Fail or Stop.
func Start(label string) *Step {
	s := &Step{label: label, start: time.Now(), live: interactive()}
	if !s.live {
		// No animation to give, and the result line names the step anyway —
		// announcing it as well would double every entry in a log.
		return s
	}
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	go s.spin()
	return s
}

func (s *Step) spin() {
	defer close(s.done)
	t := time.NewTicker(spinEvery)
	defer t.Stop()
	for i := 0; ; i++ {
		select {
		case <-s.stop:
			return
		case <-t.C:
			frame := spinFrames[i%len(spinFrames)]
			fmt.Fprintf(Err, "\r\x1b[2K%s %s%s", Bright(frame), s.label, s.elapsed())
		}
	}
}

func (s *Step) elapsed() string {
	d := time.Since(s.start)
	if d < showElapsedAfter {
		return ""
	}
	return Dim("  " + Duration(d))
}

// halt stops the animation and clears the spinner line, so the caller can write
// a result over it. It is safe to call more than once.
func (s *Step) halt() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return false
	}
	s.finished = true
	if s.live {
		close(s.stop)
		<-s.done // no writes to Err are in flight after this
		fmt.Fprint(Err, "\r\x1b[2K")
	}
	return true
}

// Done replaces the spinner with a success line. detail is optional context,
// shown dimmed after the label.
func (s *Step) Done(detail string) { s.DoneAs(s.label, detail) }

// DoneAs is Done with a different label, so a step announced in the present
// tense can be reported in the past: "fetching origin" becomes "fetched origin".
func (s *Step) DoneAs(label, detail string) {
	if !s.halt() {
		return
	}
	line := Green(SymOK) + " " + label
	if detail != "" {
		line += "  " + Dim(detail)
	}
	fmt.Fprintln(Err, line+s.finalElapsed())
}

// Fail replaces the spinner with a failure line.
func (s *Step) Fail(detail string) {
	if !s.halt() {
		return
	}
	line := Red(SymGone) + " " + s.label
	if detail != "" {
		line += "  " + detail
	}
	fmt.Fprintln(Err, line)
}

// Stop clears the step without printing a result, for when the caller wants to
// report the outcome itself.
func (s *Step) Stop() { s.halt() }

func (s *Step) finalElapsed() string {
	if d := time.Since(s.start); d >= showElapsedAfter {
		return Dim("  " + Duration(d))
	}
	return ""
}

// Duration renders a short human duration: 0.4s, 18.3s, 2m04s.
func Duration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
}

// interactive reports whether stderr is a terminal that can take cursor
// control. CI is excluded explicitly: those logs are files, not screens.
func interactive() bool {
	if os.Getenv("CI") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := Err.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
