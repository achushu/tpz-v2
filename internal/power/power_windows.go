//go:build windows

package power

import (
	"runtime"
	"syscall"
	"unsafe"
)

const supported = true

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	procSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")
	procGetSystemPowerStatus    = kernel32.NewProc("GetSystemPowerStatus")
)

const (
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
	esContinuous      = 0x80000000
)

// inhibit sets the execution state on a thread of its own: the flag is per
// thread and ES_CONTINUOUS lasts until that thread clears it or exits, so the
// goroutine locks its thread and waits for the release.
func inhibit(string) (func(), bool) {
	if err := procSetThreadExecutionState.Find(); err != nil {
		return nil, false
	}
	done := make(chan struct{})
	ok := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		r, _, _ := procSetThreadExecutionState.Call(uintptr(esContinuous | esSystemRequired))
		ok <- r != 0
		if r == 0 {
			return
		}
		<-done
		procSetThreadExecutionState.Call(uintptr(esContinuous))
	}()
	if !<-ok {
		return nil, false
	}
	var once bool
	return func() {
		if !once {
			once = true
			close(done)
		}
	}, true
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

func onMains() (bool, bool) {
	if err := procGetSystemPowerStatus.Find(); err != nil {
		return false, false
	}
	var st systemPowerStatus
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&st)))
	if r == 0 || st.ACLineStatus == 255 {
		return false, false
	}
	return st.ACLineStatus == 1, true
}
