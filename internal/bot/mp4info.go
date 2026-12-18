package bot

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// O Telegram mostra o vídeo quadrado quando o sendVideo não diz a largura e a altura: ele
// nem sempre lê isso do arquivo, e nunca quando o vídeo vai por link. Por isso a bot lê o
// cabeçalho do MP4 (a caixa moov) e manda width, height e duration junto.

// vidInfo é o tamanho e a duração de um vídeo. Zero é desconhecido.
type vidInfo struct {
	W, H int
	Secs int
}

func (v vidInfo) ok() bool { return v.W > 0 && v.H > 0 }

// put acrescenta os campos do sendVideo que o vídeo tiver.
func (v vidInfo) put(field func(k, val string)) {
	if !v.ok() {
		return
	}
	field("width", fmt.Sprint(v.W))
	field("height", fmt.Sprint(v.H))
	if v.Secs > 0 {
		field("duration", fmt.Sprint(v.Secs))
	}
}

// moovMax é o maior moov que a bot aceita ler; o de um clipe de 30 s tem poucos KB.
const moovMax = 8 << 20

// mp4Info acha o moov entre as caixas de cima do arquivo, esteja no começo ou no fim, e lê
// nele a duração (mvhd) e o tamanho da trilha de vídeo (tkhd da trilha com hdlr "vide").
func mp4Info(r io.ReaderAt, size int64) (vidInfo, error) {
	var hdr [16]byte
	for off := int64(0); size <= 0 || off+8 <= size; {
		if _, err := r.ReadAt(hdr[:8], off); err != nil {
			return vidInfo{}, err
		}
		n := int64(binary.BigEndian.Uint32(hdr[:4]))
		kind := string(hdr[4:8])
		head := int64(8)
		switch n {
		case 1:
			if _, err := r.ReadAt(hdr[8:16], off+8); err != nil {
				return vidInfo{}, err
			}
			n, head = int64(binary.BigEndian.Uint64(hdr[8:16])), 16
		case 0:
			if size <= 0 {
				return vidInfo{}, errors.New("mp4: caixa até o fim sem tamanho do arquivo")
			}
			n = size - off
		}
		if n < head {
			return vidInfo{}, errors.New("mp4: caixa inválida")
		}
		if kind == "moov" {
			if n-head > moovMax {
				return vidInfo{}, errors.New("mp4: moov grande demais")
			}
			buf := make([]byte, n-head)
			if _, err := r.ReadAt(buf, off+head); err != nil && !(errors.Is(err, io.EOF) && len(buf) > 0) {
				return vidInfo{}, err
			}
			return parseMoov(buf), nil
		}
		off += n
	}
	return vidInfo{}, errors.New("mp4: sem moov")
}

// boxes chama f para cada caixa de b.
func boxes(b []byte, f func(kind string, body []byte)) {
	for len(b) >= 8 {
		n := int(binary.BigEndian.Uint32(b[:4]))
		head := 8
		if n == 1 && len(b) >= 16 {
			n, head = int(binary.BigEndian.Uint64(b[8:16])), 16
		} else if n == 0 {
			n = len(b)
		}
		if n < head || n > len(b) {
			return
		}
		f(string(b[4:8]), b[head:n])
		b = b[n:]
	}
}

func parseMoov(moov []byte) vidInfo {
	var v vidInfo
	boxes(moov, func(kind string, body []byte) {
		switch kind {
		case "mvhd":
			// versão 0: 4 bytes de cada; versão 1: criação e modificação com 8, duração com 8.
			if len(body) >= 20 && body[0] == 0 {
				scale, dur := binary.BigEndian.Uint32(body[12:16]), binary.BigEndian.Uint32(body[16:20])
				if scale > 0 {
					v.Secs = int((uint64(dur) + uint64(scale)/2) / uint64(scale))
				}
			} else if len(body) >= 32 && body[0] == 1 {
				scale, dur := binary.BigEndian.Uint32(body[20:24]), binary.BigEndian.Uint64(body[24:32])
				if scale > 0 {
					v.Secs = int((dur + uint64(scale)/2) / uint64(scale))
				}
			}
		case "trak":
			var w, h int
			video := false
			boxes(body, func(kind string, body []byte) {
				switch kind {
				case "tkhd":
					// Largura e altura são os 8 últimos bytes, em ponto fixo 16.16.
					if len(body) >= 8 {
						t := body[len(body)-8:]
						w, h = int(binary.BigEndian.Uint32(t[:4])>>16), int(binary.BigEndian.Uint32(t[4:])>>16)
					}
				case "mdia":
					boxes(body, func(kind string, body []byte) {
						if kind == "hdlr" && len(body) >= 12 && string(body[8:12]) == "vide" {
							video = true
						}
					})
				}
			})
			if video && w > 0 && h > 0 && !v.ok() {
				v.W, v.H = w, h
			}
		}
	})
	return v
}

// httpRange lê pedaços de uma URL com o cabeçalho Range.
type httpRange struct {
	ctx context.Context
	c   *http.Client
	url string
}

func (h httpRange) ReadAt(p []byte, off int64) (int, error) {
	req, err := http.NewRequestWithContext(h.ctx, http.MethodGet, h.url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+int64(len(p))-1))
	res, err := h.c.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("range: HTTP %d", res.StatusCode)
	}
	n, err := io.ReadFull(res.Body, p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n, err
}

// size pede o tamanho do arquivo pelo Content-Range de um pedaço de 1 byte.
func (h httpRange) size() int64 {
	req, err := http.NewRequestWithContext(h.ctx, http.MethodGet, h.url, nil)
	if err != nil {
		return 0
	}
	req.Header.Set("Range", "bytes=0-0")
	res, err := h.c.Do(req)
	if err != nil {
		return 0
	}
	res.Body.Close()
	var a, b, total int64
	if _, err := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &total); err != nil {
		return 0
	}
	return total
}

var urlInfo sync.Map // url → vidInfo

// videoInfo lê o tamanho de um vídeo por link, guardando o resultado. Falha vira zero: o
// vídeo vai do mesmo jeito, só sem as dimensões.
func (t *Telegram) videoInfo(ctx context.Context, url string) vidInfo {
	if v, ok := urlInfo.Load(url); ok {
		return v.(vidInfo)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	h := httpRange{ctx: ctx, c: http.DefaultClient, url: url}
	v, err := mp4Info(h, h.size())
	if err != nil {
		return vidInfo{}
	}
	urlInfo.Store(url, v)
	return v
}
