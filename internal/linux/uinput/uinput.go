//go:build linux

// Package uinput presses keys on Linux by creating a virtual keyboard
// through the kernel's /dev/uinput. It is how LucidType sends Ctrl+C and
// Ctrl+V on Wayland, where an app can't inject keys any other way.
//
// Opening /dev/uinput needs permission. LucidType's package installs a udev
// rule that gives it to the person logged in at the desk; without it, Open
// returns ErrNoAccess and the caller explains.
package uinput

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Key codes from linux/input-event-codes.h. They are key POSITIONS on a US
// keyboard; the desktop's layout turns them into letters.
const (
	KeyBackspace = 14
	KeyEnter     = 28
	KeyLeftCtrl  = 29
	KeyLeftShift = 42
	KeyC         = 46
	KeyV         = 47
	KeyInsert    = 110
)

const (
	evSyn = 0
	evKey = 1

	uiSetEvBit   = 0x40045564 // _IOW('U', 100, int)
	uiSetKeyBit  = 0x40045565 // _IOW('U', 101, int)
	uiDevSetup   = 0x405c5503 // _IOW('U', 3, struct uinput_setup)
	uiDevCreate  = 0x5501     // _IO('U', 1)
	uiDevDestroy = 0x5502     // _IO('U', 2)
)

// ErrNoAccess means /dev/uinput exists but this user may not open it.
var ErrNoAccess = errors.New("uinput: no permission to open /dev/uinput")

// ErrMissing means the kernel has no /dev/uinput at all.
var ErrMissing = errors.New("uinput: /dev/uinput doesn't exist")

// Keyboard is one virtual keyboard.
type Keyboard struct {
	mu sync.Mutex
	f  *os.File
}

// uinputSetup is struct uinput_setup: input_id (4 × u16), name[80], u32.
type uinputSetup struct {
	Bustype, Vendor, Product, Version uint16
	Name                              [80]byte
	FFEffectsMax                      uint32
}

// Open creates the virtual keyboard. The desktop needs a moment to notice
// a new keyboard, so Open waits briefly before returning.
func Open(name string) (*Keyboard, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY, 0)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrPermission):
			return nil, ErrNoAccess
		case errors.Is(err, os.ErrNotExist):
			return nil, ErrMissing
		}
		return nil, fmt.Errorf("uinput: %w", err)
	}
	fd := int(f.Fd())
	fail := func(what string, err error) (*Keyboard, error) {
		f.Close()
		return nil, fmt.Errorf("uinput: %s: %w", what, err)
	}
	if err := unix.IoctlSetInt(fd, uiSetEvBit, evKey); err != nil {
		return fail("enabling keys", err)
	}
	for _, k := range []int{KeyLeftCtrl, KeyLeftShift, KeyC, KeyV, KeyInsert, KeyEnter, KeyBackspace} {
		if err := unix.IoctlSetInt(fd, uiSetKeyBit, k); err != nil {
			return fail("enabling a key", err)
		}
	}
	setup := uinputSetup{Bustype: 0x06 /* BUS_VIRTUAL */, Vendor: 0x1209, Product: 0x4c54, Version: 1}
	copy(setup.Name[:len(setup.Name)-1], name)
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uiDevSetup, uintptr(unsafe.Pointer(&setup))); errno != 0 {
		return fail("describing the keyboard", errno)
	}
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uiDevCreate, 0); errno != 0 {
		return fail("creating the keyboard", errno)
	}
	time.Sleep(500 * time.Millisecond)
	return &Keyboard{f: f}, nil
}

// Close removes the virtual keyboard.
func (k *Keyboard) Close() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.f == nil {
		return nil
	}
	unix.Syscall(unix.SYS_IOCTL, k.f.Fd(), uiDevDestroy, 0)
	err := k.f.Close()
	k.f = nil
	return err
}

// event writes one struct input_event (64-bit layout: 16-byte time, then
// type, code, value).
func (k *Keyboard) event(typ, code uint16, value int32) error {
	var b [24]byte
	binary.NativeEndian.PutUint16(b[16:], typ)
	binary.NativeEndian.PutUint16(b[18:], code)
	binary.NativeEndian.PutUint32(b[20:], uint32(value))
	_, err := k.f.Write(b[:])
	return err
}

func (k *Keyboard) key(code int, down bool) error {
	v := int32(0)
	if down {
		v = 1
	}
	if err := k.event(evKey, uint16(code), v); err != nil {
		return err
	}
	return k.event(evSyn, 0, 0)
}

// Chord presses the keys in order, then releases them in reverse:
// Chord(KeyLeftCtrl, KeyV) is Ctrl+V.
func (k *Keyboard) Chord(keys ...int) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.f == nil {
		return errors.New("uinput: keyboard is closed")
	}
	const gap = 12 * time.Millisecond
	var firstErr error
	pressed := 0
	for _, c := range keys {
		if err := k.key(c, true); err != nil {
			firstErr = err
			break
		}
		pressed++
		time.Sleep(gap)
	}
	for i := pressed - 1; i >= 0; i-- { // always release what went down
		if err := k.key(keys[i], false); err != nil && firstErr == nil {
			firstErr = err
		}
		time.Sleep(gap)
	}
	return firstErr
}
