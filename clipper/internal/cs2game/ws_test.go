package cs2game

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"
)

// Um cliente do jeito do plugin: conecta, recebe o playdemo e responde ping.
func TestHubSendsPlayDemo(t *testing.T) {
	h := &Hub{Addr: "127.0.0.1:0"}
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	addr := h.ln.Addr().String()

	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	k := make([]byte, 16)
	rand.Read(k)
	fmt.Fprintf(c, "GET /?process=game HTTP/1.1\r\nHost: localhost\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", base64.StdEncoding.EncodeToString(k))
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != 101 {
		t.Fatalf("handshake: %v %v", resp, err)
	}
	if !h.WaitConnected(2 * time.Second) {
		t.Fatal("não conectou")
	}
	// Ping do cliente (com máscara) volta como pong.
	c.Write([]byte{0x89, 0x80 | 2, 1, 2, 3, 4, 'o' ^ 1, 'i' ^ 2})
	op, p, err := readFrame(br)
	if err != nil || op != 10 || string(p) != "oi" {
		t.Fatalf("pong: %d %q %v", op, p, err)
	}
	if err := h.PlayDemo("/x/bnf.dem"); err != nil {
		t.Fatal(err)
	}
	op, p, err = readFrame(br)
	var msg map[string]string
	if err != nil || op != 1 || json.Unmarshal(p, &msg) != nil || msg["name"] != "playdemo" || msg["payload"] != "/x/bnf.dem" {
		t.Fatalf("playdemo: %d %s %v", op, p, err)
	}
}

func TestEndMarkOnlyOnItsOwnLine(t *testing.T) {
	if reEnd.MatchString("CSDM:         \"cmd\": \"echo bnf_fim_da_demo\",\n") {
		t.Fatal("o JSON impresso pelo plugin não é o fim")
	}
	if !reEnd.MatchString("Demo playback\nbnf_fim_da_demo\r\nmais") {
		t.Fatal("o eco é o fim")
	}
}
