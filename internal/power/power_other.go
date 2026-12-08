//go:build !windows && !darwin && !linux

package power

const supported = false

func inhibit(string) (func(), bool) { return nil, false }

func onMains() (bool, bool) { return false, false }
