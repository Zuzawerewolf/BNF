package aviso

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/party"
)

func TestBindSoNoIPPedido(t *testing.T) {
	pedido := "10.147.18.5"
	if err := Permitido(pedido, "10.147.18.5:8791"); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"0.0.0.0:8791", "147.15.101.89:8791", "10.147.18.6:8791", "10.8.0.11:8791", ":8791", "10.147.18.5:0"} {
		if err := Permitido(pedido, addr); err == nil {
			t.Errorf("aceitou %s", addr)
		}
	}
	for _, ip := range []string{"", "0.0.0.0", "::", "127.0.0.1"} {
		if err := Permitido(ip, netJoin(ip)); err == nil {
			t.Errorf("aceitou pedido %q", ip)
		}
	}
}

func netJoin(ip string) string {
	if ip == "" {
		return ":8791"
	}
	return ip + ":8791"
}

func TestPaginaGravaENaoAbreSemSegredo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aviso.json")
	h := Novo("segredo-de-teste", path)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(res.Body.String(), "Segredo") {
		t.Fatal("tinha que pedir o segredo")
	}
	req := httptest.NewRequest(http.MethodPost, "/entrar", strings.NewReader("segredo=errado"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res = httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("senha errada: %d", res.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/entrar", strings.NewReader("segredo=segredo-de-teste"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res = httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusSeeOther {
		t.Fatalf("entrar: %d", res.Code)
	}
	cookie := res.Result().Cookies()
	if len(cookie) != 1 || cookie[0].Value == "segredo-de-teste" {
		t.Fatal("o cookie não pode ser o segredo")
	}
	form := "min=3&destaques=on"
	req = httptest.NewRequest(http.MethodPost, "/salvar", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie[0])
	res = httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusSeeOther {
		t.Fatalf("salvar: %d %s", res.Code, res.Body.String())
	}
	got := party.Load(path)
	if got.AutoMin() != 3 || !got.Destaques {
		t.Fatalf("config: %+v", got)
	}
	z := httptest.NewRecorder()
	h.ServeHTTP(z, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if z.Code != 200 || z.Body.String() != "ok" {
		t.Fatalf("health: %d %s", z.Code, z.Body.String())
	}
}
