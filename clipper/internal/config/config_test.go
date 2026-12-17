package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExampleRoundTrip(t *testing.T) {
	b, err := json.MarshalIndent(Example(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, b, 0o644)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Poll.Duration != 2*time.Minute || c.Director.Style != "cine" || c.Record.Cmd[0] != "gpu-screen-recorder" {
		t.Fatalf("%+v", c)
	}
}

func TestPartialAndBad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"site":"https://x","work":"/w","cs2":{"console":"keybind"},"director":{"style":"pov"}}`), 0o644)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.CS2.Console != "keybind" || c.CS2.VConsole != "127.0.0.1:29000" || len(c.CS2.Launch) == 0 {
		t.Fatalf("%+v", c.CS2)
	}
	os.WriteFile(p, []byte(`{"site":"http://x","wrok":"/w"}`), 0o644)
	if _, err := Load(p); err == nil {
		t.Fatal("aceitou campo errado")
	}
	os.WriteFile(p, []byte(`{"site":"http://x"}`), 0o644)
	if _, err := Load(p); err == nil {
		t.Fatal("aceitou http")
	}
}
