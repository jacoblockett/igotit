//go:build !windows

package igotit

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func tryLock(f *os.File) error       { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func tryLockShared(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB) }
func unlock(f *os.File)              { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }
func lockBusy(err error) bool        { return errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) }
