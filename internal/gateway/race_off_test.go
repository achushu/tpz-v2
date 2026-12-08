//go:build !race

package gateway

// raceBuild is false in an ordinary build; see race_on_test.go.
const raceBuild = false
