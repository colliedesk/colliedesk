package domain

import "testing"

func TestAFillerWordIsNoReason(t *testing.T) {
	for reason, filler := range map[string]bool{
		"placeholder": true, "x": true, " N/A. ": true, "...": true, "": true, "Placeholder": true, "<reason>": true,
		"Same printer": false, "Cảm ơn": false, "Khách hỏi thêm về phiếu #4812": false, "No reason to open a new one: a thank-you": false, "谢谢": false,
	} {
		if got := IsFillerReason(reason); got != filler {
			t.Errorf("IsFillerReason(%q) = %t, want %t", reason, got, filler)
		}
	}
}
