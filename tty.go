package main

import (
	"os"
)

// tty.go keeps glance dependency-free. The obvious way to detect a terminal is
// golang.org/x/term, but pulling a module just to decide whether to emit color
// breaks the "single static binary, stdlib only" promise. So we do the cheap,
// portable check: ask the OS for the file mode and see if it's a character
// device (which is what a terminal is) rather than a regular file or pipe.
//
// This is good enough for its one job, turning color OFF when output is
// redirected to a file or a CI log, so we don't litter ANSI escapes there.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
