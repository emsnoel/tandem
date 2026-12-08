package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReadAgyAllow(t *testing.T) {
	home := t.TempDir()
	if got := readAgyAllow(home); got != nil {
		t.Fatalf("no settings file: %q", got)
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"model":"m","permissions":{"allow":["mcp(a/*)"," ","command(adb)"],"deny":["x"]}}`)
	if got := readAgyAllow(home); !reflect.DeepEqual(got, []string{"mcp(a/*)", "command(adb)"}) {
		t.Fatalf("allow rules %q", got)
	}
	write(`{not json`)
	if got := readAgyAllow(home); got != nil {
		t.Fatalf("a damaged file gives rules %q", got)
	}
}
