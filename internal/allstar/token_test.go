package allstar

import (
	"encoding/base64"
	"testing"
)

func TestClipKeyUsesTheRelaySuffix(t *testing.T) {
	id := base64.StdEncoding.EncodeToString([]byte("gid://beattles/Clip/6ad44cf0987ec0ef6e320444a"))
	if got := ClipKey(id); got != "6ad44cf0987ec0ef6e320444a" {
		t.Fatalf("chave: %q", got)
	}
	if got := ClipKey("ok"); got != "ok" {
		t.Fatalf("id curto: %q", got)
	}
	if ClipKey("gid://nao") != "" || ClipKey("") != "" {
		t.Fatal("id solto não pode virar token")
	}
}
