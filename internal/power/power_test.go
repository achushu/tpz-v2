package power

import "testing"

// TestInhibitAndMainsAnswerOnEveryPlatform (22.3): a hold is taken where the
// platform allows and released cleanly; releasing twice is harmless; the
// mains reading never fails, it only says whether it knows.
func TestInhibitAndMainsAnswerOnEveryPlatform(t *testing.T) {
	h := Inhibit("test")
	if h.Held() != Supported() && Supported() {
		// A supported platform may still refuse (a container without the
		// tool); that is reported, not fatal.
		t.Logf("platform supports a hold but refused it")
	}
	h.Release()
	h.Release()
	if h.Held() {
		t.Error("held after release")
	}
	mains, known := OnMains()
	t.Logf("mains %v known %v", mains, known)
	if !known && mains {
		t.Error("mains reported without knowing")
	}
}
