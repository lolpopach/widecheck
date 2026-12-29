package check

import (
	"os"

	"golang.org/x/sys/unix"
)

// rawMode reports whether the program reads single keys. While the terminal is
// still in line mode the system echoes what we type, which looks like an input.
func rawMode(f *os.File) bool {
	raw := true
	if c, err := f.SyscallConn(); err == nil {
		c.Control(func(fd uintptr) {
			if t, err := unix.IoctlGetTermios(int(fd), getTermios); err == nil {
				raw = t.Lflag&unix.ICANON == 0
			}
		})
	}
	return raw
}
