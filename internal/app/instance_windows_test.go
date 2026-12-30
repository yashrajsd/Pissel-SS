package app

import (
	"fmt"
	"os"
	"testing"
)

func TestDesktopInstance(t *testing.T) {
	name := fmt.Sprintf("Local\\Pissel.Test.%d", os.Getpid())
	calls := 0
	get := func(tray bool) func() {
		release, err := acquireDesktop(name, tray, func() { calls++ })
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	release := get(false)
	if release == nil {
		t.Fatal("missing first instance")
	}
	if get(true) != nil || calls != 0 || get(false) != nil || calls != 1 {
		t.Fatal("incorrect duplicate activation")
	}
	release()
	again := get(false)
	if again == nil {
		t.Fatal("restart blocked")
	}
	again()
}
