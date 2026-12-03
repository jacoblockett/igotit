package setup

import (
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"strings"
	"unsafe"
)

func acquire(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); err != nil {
		f.Close()
		return nil, fmt.Errorf("another installer is running: %w", err)
	}
	return f, nil
}
func release(f *os.File) {
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &windows.Overlapped{})
	_ = f.Close()
}

func notifyEnvironment() {
	name, _ := windows.UTF16PtrFromString("Environment")
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(0xffff, 0x001a, 0, uintptr(unsafe.Pointer(name)), 2, 2000, 0)
}
func userPath(c Config, s *State, add bool) (func() error, error) {
	noop := func() error { return nil }
	if c.IgnoreEnvironment {
		return noop, nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return noop, err
	}
	defer k.Close()
	old, kind, err := k.GetStringValue("Path")
	present := true
	if err == registry.ErrNotExist {
		old = ""
		kind = registry.EXPAND_SZ
		present = false
	} else if err != nil {
		return noop, err
	}
	parts := strings.Split(old, ";")
	newParts := []string{}
	found := false
	for _, p := range parts {
		if strings.EqualFold(strings.TrimRight(p, `\/`), strings.TrimRight(c.Bin, `\/`)) {
			found = true
			if !add && s.WindowsPathAdded {
				continue
			}
		}
		newParts = append(newParts, p)
	}
	if add && !found {
		if old == "" {
			newParts = nil
		}
		newParts = append(newParts, c.Bin)
		s.WindowsPathAdded = true
	}
	if !add {
		s.WindowsPathAdded = false
	}
	value := strings.Join(newParts, ";")
	if value == old {
		return noop, nil
	}
	set := func(key registry.Key, v string) error {
		if kind == registry.SZ {
			return key.SetStringValue("Path", v)
		}
		return key.SetExpandStringValue("Path", v)
	}
	if err := set(k, value); err != nil {
		return noop, err
	}
	notifyEnvironment()
	return func() error {
		key, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE|registry.QUERY_VALUE)
		if err != nil {
			return err
		}
		defer key.Close()
		current, _, err := key.GetStringValue("Path")
		if err != nil {
			return err
		}
		if current != value {
			return fmt.Errorf("PATH changed during setup; preserving the concurrent edit")
		}
		if present {
			err = set(key, old)
		} else {
			err = key.DeleteValue("Path")
		}
		notifyEnvironment()
		return err
	}, nil
}
