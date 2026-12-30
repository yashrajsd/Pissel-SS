package app

import "testing"

func TestStudyNeedsInput(t *testing.T) {
	for _, st := range []StudyStatus{{}, {Active: "saved"}, {Pending: "generating", Busy: true}} {
		if st.NeedsInput() {
			t.Fatal("background task requested a window", st)
		}
	}
	if !(StudyStatus{Pending: "capture", NewBook: true}).NeedsInput() {
		t.Fatal("new notebook needs input")
	}
}
