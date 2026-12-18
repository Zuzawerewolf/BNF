package cs2game

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Hub é o servidor WebSocket que faz o papel do app do CS Demo Manager para o plugin. O plugin
// só lê o roteiro (<demo>.json) no +playdemo da abertura do jogo ou quando o app manda
// {"name":"playdemo","payload":<demo>} por aqui (ws://localhost:4574?process=game). Com o jogo
// aberto de fundo, é por aqui que cada demo começa.
type Hub struct {
	Addr string // padrão 127.0.0.1:4574
	Log  func(format string, args ...any)

	mu   sync.Mutex
	conn net.Conn
	ln   net.Listener
	wmu  sync.Mutex
}

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Start abre a porta. Chamar uma vez; Close fecha.
func (h *Hub) Start() error {
	addr := h.Addr
	if addr == "" {
		addr = "127.0.0.1:4574"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("servidor do plugin em %s: %w", addr, err)
	}
	h.mu.Lock()
	h.ln = ln
	h.mu.Unlock()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go h.serve(c)
		}
	}()
	return nil
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ln != nil {
		h.ln.Close()
	}
	if h.conn != nil {
		h.conn.Close()
		h.conn = nil
	}
}

// Connected diz se o plugin está conectado.
func (h *Hub) Connected() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.conn != nil
}

// WaitConnected espera o plugin conectar (ele tenta a cada 2 s).
func (h *Hub) WaitConnected(timeout time.Duration) bool {
	end := time.Now().Add(timeout)
	for !h.Connected() {
		if time.Now().After(end) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
	return true
}

// PlayDemo pede ao plugin para ler o roteiro da demo e tocá-la.
func (h *Hub) PlayDemo(demo string) error {
	b, _ := json.Marshal(map[string]string{"name": "playdemo", "payload": demo})
	return h.send(1, b)
}

func (h *Hub) send(op byte, payload []byte) error {
	h.mu.Lock()
	c := h.conn
	h.mu.Unlock()
	if c == nil {
		return errors.New("o plugin não está conectado")
	}
	h.wmu.Lock()
	defer h.wmu.Unlock()
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := c.Write(frame(op, payload))
	return err
}

// frame monta um quadro do servidor (sem máscara, FIN ligado).
func frame(op byte, payload []byte) []byte {
	b := []byte{0x80 | op}
	switch n := len(payload); {
	case n < 126:
		b = append(b, byte(n))
	case n < 1<<16:
		b = append(b, 126, byte(n>>8), byte(n))
	default:
		b = append(b, 127)
		b = binary.BigEndian.AppendUint64(b, uint64(n))
	}
	return append(b, payload...)
}

func (h *Hub) serve(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	key := req.Header.Get("Sec-WebSocket-Key")
	if !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") || key == "" {
		io.WriteString(c, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n")
		return
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(sum[:]) + "\r\n\r\n"
	if _, err := io.WriteString(c, resp); err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	h.mu.Lock()
	if h.conn != nil {
		h.conn.Close()
	}
	h.conn = c
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.conn == c {
			h.conn = nil
		}
		h.mu.Unlock()
	}()
	for {
		op, payload, err := readFrame(br)
		if err != nil {
			return
		}
		switch op {
		case 8: // close
			h.send(8, nil)
			return
		case 9: // ping
			h.send(10, payload)
		case 1:
			if h.Log != nil && !strings.Contains(string(payload), `"status"`) {
				h.Log("plugin: %s", payload)
			}
		}
	}
}

// readFrame lê um quadro do cliente (sempre com máscara). Fragmentos vêm como quadros soltos,
// o que basta para as mensagens curtas do plugin.
func readFrame(r *bufio.Reader) (op byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err = io.ReadFull(r, hdr[:]); err != nil {
		return
	}
	op = hdr[0] & 0x0f
	masked := hdr[1]&0x80 != 0
	n := uint64(hdr[1] & 0x7f)
	switch n {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(r, b[:]); err != nil {
			return
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(r, b[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if n > 16<<20 {
		return 0, nil, errors.New("quadro grande demais")
	}
	var mask [4]byte
	if masked {
		if _, err = io.ReadFull(r, mask[:]); err != nil {
			return
		}
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(r, payload); err != nil {
		return
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return op, payload, nil
}
