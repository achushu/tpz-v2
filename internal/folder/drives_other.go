//go:build !windows

package folder

// drives is nil where the file system has one root.
func drives() []Entry { return nil }
