package main

// Controle do audiovisual: itens (cabos, adaptadores, equipamentos...), fotos,
// quem levou, manutenção, baixa e o histórico de movimentações.
// Dados em audiovisual.json (na pasta do painel); começa de audiovisual\inicial.json.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var reFotoAV = regexp.MustCompile(`^[A-Za-z0-9_\-. ]{1,80}\.jpg$`)

func arquivoAV() string    { return filepath.Join(dir, "audiovisual.json") }
func pastaFotosAV() string { return filepath.Join(dir, "audiovisual", "fotos") }

func lerAV() map[string]any {
	d := map[string]any{}
	if err := lerJSON(arquivoAV(), &d); err != nil || len(d) == 0 {
		d = map[string]any{}
		_ = lerJSON(filepath.Join(dir, "audiovisual", "inicial.json"), &d)
	}
	for _, k := range []string{"itens", "movs", "locais"} {
		if _, ok := d[k].([]any); !ok {
			d[k] = []any{}
		}
	}
	return d
}

func lerItemAV(d map[string]any, id string) map[string]any {
	for _, x := range lista(d, "itens") {
		if m, ok := x.(map[string]any); ok && fmt.Sprint(m["id"]) == id {
			return m
		}
	}
	return nil
}

func texto(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func textoCurto(v any, n int) string {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

func mexerNoAV(r *http.Request) (map[string]any, error) {
	var p map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&p); err != nil {
		return nil, err
	}
	muArquivos.Lock()
	defer muArquivos.Unlock()
	d := lerAV()
	acao := texto(p, "acao")
	id := fmt.Sprint(p["id"])
	hoje := time.Now().Format("2006-01-02")
	data := textoCurto(p["data"], 10)
	if data == "" {
		data = hoje
	}
	quem, motivo := textoCurto(p["quem"], 120), textoCurto(p["motivo"], 500)
	registrar := func(it map[string]any, tipo, quem, de, para, motivo, data string) {
		nome := strings.TrimSpace(texto(it, "codigo") + " " + texto(it, "nome"))
		d["movs"] = append(lista(d, "movs"), map[string]any{"id": novoID(), "data": data, "item": fmt.Sprint(it["id"]), "nome": nome,
			"tipo": tipo, "quem": quem, "de": de, "para": para, "motivo": motivo, "criado": agoraTexto()})
	}
	var it map[string]any
	if acao != "salvar" && acao != "apagarMov" && acao != "locais" {
		if it = lerItemAV(d, id); it == nil {
			return nil, fmt.Errorf("item não encontrado")
		}
	}
	switch acao {
	case "salvar":
		m, ok := p["item"].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("item vazio")
		}
		if textoCurto(m["nome"], 300) == "" {
			return nil, fmt.Errorf("falta o nome")
		}
		for _, k := range []string{"fotos", "comQuem", "desde", "motivo", "criado", "alterado"} {
			delete(m, k)
		}
		if mid := fmt.Sprint(m["id"]); m["id"] != nil && mid != "" {
			atual := lerItemAV(d, mid)
			if atual == nil {
				return nil, fmt.Errorf("item não encontrado")
			}
			if texto(atual, "local") != texto(m, "local") {
				registrar(atual, "Mudança de lugar", "", texto(atual, "local"), texto(m, "local"), "", hoje)
			}
			for k, v := range m {
				atual[k] = v
			}
			atual["alterado"] = agoraTexto()
		} else {
			m["id"] = novoID()
			m["fotos"] = []any{}
			m["comQuem"], m["desde"], m["motivo"] = "", "", ""
			m["criado"] = agoraTexto()
			d["itens"] = append(lista(d, "itens"), m)
			registrar(m, "Cadastro", "", "", texto(m, "local"), "", hoje)
		}
	case "retirar":
		if quem == "" {
			return nil, fmt.Errorf("escreva quem levou")
		}
		it["comQuem"], it["desde"], it["motivo"] = quem, data, motivo
		registrar(it, "Retirada", quem, texto(it, "local"), quem, motivo, data)
	case "devolver":
		local := textoCurto(p["local"], 120)
		if local == "" {
			local = texto(it, "local")
		}
		registrar(it, "Devolução", texto(it, "comQuem"), texto(it, "comQuem"), local, motivo, data)
		it["comQuem"], it["desde"], it["motivo"] = "", "", ""
		it["local"] = local
	case "manutencao":
		it["estado"] = "manutencao"
		registrar(it, "Manutenção", quem, texto(it, "local"), quem, motivo, data)
	case "baixa":
		it["estado"] = "descartar"
		registrar(it, "Baixa", quem, texto(it, "local"), "", motivo, data)
	case "apagar":
		l, _ := semID(lista(d, "itens"), id)
		d["itens"] = l
	case "apagarMov":
		l, ok := semID(lista(d, "movs"), id)
		if !ok {
			return nil, fmt.Errorf("registro não encontrado")
		}
		d["movs"] = l
	case "foto":
		dados := texto(p, "dados")
		if i := strings.Index(dados, ","); i >= 0 && strings.HasPrefix(dados, "data:") {
			dados = dados[i+1:]
		}
		b, err := base64.StdEncoding.DecodeString(dados)
		if err != nil || len(b) < 100 || len(b) > 12<<20 || b[0] != 0xFF || b[1] != 0xD8 {
			return nil, fmt.Errorf("foto inválida (precisa ser JPG)")
		}
		base := regexp.MustCompile(`[^A-Za-z0-9_\-]`).ReplaceAllString(texto(it, "codigo"), "")
		if base == "" {
			base = "item"
		}
		nome := fmt.Sprintf("%s-%d.jpg", base, time.Now().UnixMilli())
		if err := os.MkdirAll(pastaFotosAV(), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(pastaFotosAV(), nome), b, 0o644); err != nil {
			return nil, err
		}
		fotos, _ := it["fotos"].([]any)
		it["fotos"] = append([]any{nome}, fotos...)
	case "tirarFoto":
		f := texto(p, "foto")
		fotos, _ := it["fotos"].([]any)
		var novas []any
		for _, x := range fotos {
			if fmt.Sprint(x) != f {
				novas = append(novas, x)
			}
		}
		if novas == nil {
			novas = []any{}
		}
		it["fotos"] = novas
	case "locais":
		l, ok := p["locais"].([]any)
		if !ok || len(l) > 300 {
			return nil, fmt.Errorf("lista inválida")
		}
		d["locais"] = l
	default:
		return nil, fmt.Errorf("ação desconhecida")
	}
	if err := gravarJSON(arquivoAV(), d, false); err != nil {
		return nil, err
	}
	return d, nil
}

func apiAV(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		d, err := mexerNoAV(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		responderJSON(w, d)
		return
	}
	muArquivos.Lock()
	d := lerAV()
	muArquivos.Unlock()
	responderJSON(w, d)
}

// /av-fotos/<nome>.jpg
func fotoAV(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("t") != token {
		http.Error(w, "proibido", http.StatusForbidden)
		return
	}
	nome := strings.TrimPrefix(r.URL.Path, "/av-fotos/")
	if !reFotoAV.MatchString(nome) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(pastaFotosAV(), nome))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = io.Copy(w, f)
}
