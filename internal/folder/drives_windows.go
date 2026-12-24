//go:build windows

package folder

import "syscall"

var procGetLogicalDrives = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives")

// drives are the machine's drives, as Windows knows them: none is touched, so
// a network drive that does not answer holds nothing up.
func drives() []Entry {
	mask, _, _ := procGetLogicalDrives.Call()
	found := []Entry{}
	for i := 0; i < 26; i++ {
		if mask&(1<<i) != 0 {
			name := string(rune('A'+i)) + `:\`
			found = append(found, Entry{Name: name, Path: name})
		}
	}
	return found
}
