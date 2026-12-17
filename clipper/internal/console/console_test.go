package console

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPacket(t *testing.T) {
	p := Packet(0x00D20000, "status")
	want := []byte{'C', 'M', 'N', 'D', 0x00, 0xD2, 0x00, 0x00, 0x00, 19, 0x00, 0x00, 's', 't', 'a', 't', 'u', 's', 0}
	if !bytes.Equal(p, want) {
		t.Fatalf("% x", p)
	}
}

func TestVConsoleMirrorsVersion(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		// O jogo abre mandando um pacote qualquer com a versão dele.
		hello := make([]byte, 16)
		copy(hello, "AINF")
		binary.BigEndian.PutUint32(hello[4:], 0x00D50000)
		binary.BigEndian.PutUint16(hello[8:], 16)
		c.Write(hello)
		buf := make([]byte, 12+len("demo_pause")+1)
		io.ReadFull(c, buf)
		got <- buf
	}()
	v, err := DialVConsole(ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if err := v.Send("demo_pause"); err != nil {
		t.Fatal(err)
	}
	b := <-got
	if !bytes.Equal(b, Packet(0x00D50000, "demo_pause")) {
		t.Fatalf("% x", b)
	}
	if err := v.Send("a\nquit"); !errors.Is(err, ErrBadCommand) {
		t.Fatalf("aceitou quebra de linha: %v", err)
	}
}

func TestKeybind(t *testing.T) {
	dir := t.TempDir()
	var pressed []string
	k := &Keybind{CfgDir: dir, Gap: time.Millisecond, Run: func(args ...string) error {
		pressed = append(pressed, args[len(args)-1])
		return nil
	}}
	if err := k.Send("demo_gototick 100", "spec_mode 4"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "bnf_cmd.cfg"))
	if string(b) != "demo_gototick 100\nspec_mode 4\n" || len(pressed) != 1 || pressed[0] != "F13" {
		t.Fatalf("%q %v", b, pressed)
	}
}

func TestNetconSendsLines(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte("oi do jogo\r\n"))
		b := make([]byte, 256)
		var all string
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		for !strings.Contains(all, "demo_pause\n") {
			n, err := c.Read(b)
			all += string(b[:n])
			if err != nil {
				break
			}
		}
		got <- all
	}()
	n, err := DialNetcon(ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	if err := n.Send("playdemo replays/bnf/x", "demo_pause"); err != nil {
		t.Fatal(err)
	}
	if s := <-got; s != "playdemo replays/bnf/x\ndemo_pause\n" {
		t.Fatalf("o jogo recebeu %q", s)
	}
	if err := n.Send("echo a\nquit"); !errors.Is(err, ErrBadCommand) {
		t.Fatalf("comando com quebra de linha passou: %v", err)
	}
}
