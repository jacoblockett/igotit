//go:build !windows

package setup

import (
	"fmt"
	"golang.org/x/sys/unix"
	"os"
)

func acquire(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another installer is running: %w", err)
	}
	return f, nil
}
func release(f *os.File) { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN); _ = f.Close() }
func userPath(c Config, s *State, add bool) (func() error, error) {
	return func() error { return nil }, nil
}
