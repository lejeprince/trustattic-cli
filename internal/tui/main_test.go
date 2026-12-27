package tui

import (
	"os"
	"testing"
	"time"
)

// TestMain keeps every test off the real config file and in one time zone.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "trustattic-tui-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("XDG_CONFIG_HOME", home)
	time.Local = time.FixedZone("TST", 2*60*60)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
