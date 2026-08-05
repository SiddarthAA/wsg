package workspace

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/SiddarthAA/wsg/internal/ui"
	"github.com/SiddarthAA/wsg/internal/wsgerr"
)

// LockTimeout bounds how long a mutating command waits for a concurrent one to
// finish before giving up. Long enough to sit behind a `pnpm install` in a
// post_create hook, short enough that a stuck process is reported rather than
// hung on forever.
const LockTimeout = 10 * time.Minute

type lockHandle struct {
	f    *os.File
	once sync.Once
}

// Lock takes an exclusive advisory lock on .wsg/lock, so two concurrent
// mutating commands cannot both create or remove worktrees. Read-only commands
// (ls, path) do not lock, and stay responsive while a switch is installing
// dependencies.
//
// It blocks rather than failing fast: an agent that fires `wsg switch` twice
// should end up with two worktrees, not one worktree and one error. Nothing
// here prompts.
func (w *Workspace) Lock() error {
	if w.lock != nil {
		return nil // already held by this process
	}
	path := filepath.Join(w.Meta(), LockFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return wsgerr.Errorf("creating %s: %v", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return wsgerr.Errorf("opening lock %s: %v", path, err)
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		w.lock = &lockHandle{f: f}
		return nil
	}

	// Contended. Tell the user why they are waiting, then block.
	ui.Printf("%s waiting for another wsg command to finish…\n", ui.Dim("·"))
	done := make(chan error, 1)
	go func() { done <- syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }()

	select {
	case err := <-done:
		if err != nil {
			f.Close()
			return wsgerr.Errorf("acquiring lock %s: %v", path, err)
		}
		w.lock = &lockHandle{f: f}
		return nil
	case <-time.After(LockTimeout):
		f.Close()
		return wsgerr.Errorf("timed out after %s waiting for the workspace lock", LockTimeout).
			WithHint("another wsg process may be stuck; check with: lsof %s", path)
	}
}

// Unlock releases the workspace lock. Safe to call more than once, and safe to
// defer immediately after Lock.
func (w *Workspace) Unlock() {
	if w.lock == nil {
		return
	}
	h := w.lock
	h.once.Do(func() {
		syscall.Flock(int(h.f.Fd()), syscall.LOCK_UN)
		h.f.Close()
	})
	w.lock = nil
}
