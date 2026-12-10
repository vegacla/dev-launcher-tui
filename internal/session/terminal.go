package session

import (
	"fmt"
	"os"

	"github.com/charmbracelet/x/term"
)

func terminalRestore() func() {
	input, inputErr := term.GetState(os.Stdin.Fd())
	output, outputErr := term.GetState(os.Stdout.Fd())
	return func() {
		if outputErr == nil {
			// Release modes a forcibly terminated TUI could not restore itself.
			_, _ = fmt.Fprint(os.Stdout, "\x1b[?2026l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[<u\x1b[>4;0m\x1b[?1049l\x1b[?25h")
			_ = term.Restore(os.Stdout.Fd(), output)
		}
		if inputErr == nil {
			_ = term.Restore(os.Stdin.Fd(), input)
		}
	}
}
