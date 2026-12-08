//go:build darwin

package power

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const supported = true

// inhibit runs caffeinate bound to this process: it prevents idle sleep
// until the process exits or the child is stopped.
func inhibit(string) (func(), bool) {
	cmd := exec.Command("caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	go cmd.Wait()
	return func() { cmd.Process.Kill() }, true
}

func onMains() (bool, bool) {
	out, err := exec.Command("pmset", "-g", "batt").Output()
	if err != nil {
		return false, false
	}
	s := string(out)
	switch {
	case strings.Contains(s, "AC Power"):
		return true, true
	case strings.Contains(s, "Battery Power"):
		return false, true
	}
	return false, false
}
