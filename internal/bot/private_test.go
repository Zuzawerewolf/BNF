package bot

import "testing"

func TestPrivateChatUsesLinkedID(t *testing.T) {
	b := &Bot{}
	m := map[string]string{"76561198000000001": "424242"}
	b.links.Store(&m)
	id, ok := b.PrivateChat("76561198000000001")
	if !ok || id != 424242 {
		t.Fatalf("chat = %d %v", id, ok)
	}
	if _, ok := b.PrivateChat("outro"); ok {
		t.Fatal("steam sem vínculo não pode inventar chat")
	}
	handle := map[string]string{"76561198000000001": "zuza"}
	b.links.Store(&handle)
	if _, ok := b.PrivateChat("76561198000000001"); ok {
		t.Fatal("@ não é id de chat")
	}
}
