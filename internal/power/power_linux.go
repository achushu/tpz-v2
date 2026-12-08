//go:build linux

package power

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const supported = true

// inhibit takes a systemd sleep and idle inhibitor for as long as a child
// process lives; systems without systemd report that they cannot.
func inhibit(why string) (func(), bool) {
	if _, err := exec.LookPath("systemd-inhibit"); err != nil {
		return nil, false
	}
	cmd := exec.Command("systemd-inhibit", "--what=sleep:idle", "--who=tpz", "--why="+why, "--mode=block", "sleep", "infinity")
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	go cmd.Wait()
	return func() { cmd.Process.Kill() }, true
}

// onMains reads the power supplies under /sys: a machine with no battery is
// on mains; one with a battery is on mains when a Mains supply is online.
func onMains() (bool, bool) {
	entries, err := os.ReadDir("/sys/class/power_supply")
	if err != nil {
		return false, false
	}
	battery, mainsSeen, online := false, false, false
	for _, e := range entries {
		dir := filepath.Join("/sys/class/power_supply", e.Name())
		typ, _ := os.ReadFile(filepath.Join(dir, "type"))
		switch strings.TrimSpace(string(typ)) {
		case "Battery":
			battery = true
		case "Mains":
			mainsSeen = true
			on, _ := os.ReadFile(filepath.Join(dir, "online"))
			if strings.TrimSpace(string(on)) == "1" {
				online = true
			}
		}
	}
	switch {
	case !battery:
		return true, true
	case mainsSeen:
		return online, true
	}
	return false, false
}
