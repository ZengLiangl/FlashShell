//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package data

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockNginxCertStateFile(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX)
}

func unlockNginxCertStateFile(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_UN)
}
