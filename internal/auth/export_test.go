package auth

// HoldHashing takes the one turn at hashing a password, so that a test can
// see what a sign-in does while it waits for it. The function returned gives
// the turn back.
func HoldHashing() (release func()) {
	hashing <- struct{}{}
	return func() { <-hashing }
}
