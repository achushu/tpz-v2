//go:build race

package gateway

// raceBuild reports that the tests were built with the race detector, which
// slows the server and the simulated clients several-fold. The helpers'
// waits are lengthened by it (patience) and the latency limits of 22.2 are
// reported without being asserted, since they are limits for the program as
// it ships.
const raceBuild = true
