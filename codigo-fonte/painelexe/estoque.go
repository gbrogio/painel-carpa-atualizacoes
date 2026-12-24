package main

// Estoque da gráfica: materiais, entradas/saídas, livros feitos e entregues, ofertas.
// O arquivo estoque.json é lido e gravado como está (campos desconhecidos não se perdem).

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func arquivoEstoque() string { return filepath.Join(dir, "estoque.json") }

func novoID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return time.Now().Format("060102150405") + hex.EncodeToString(b)
}

func agoraTexto() string { return time.Now().Format("2006-01-02 15:04") }

func mat(nome, unidade string, minimo, preco, qtdPacote, capacidade float64) map[string]any {
	m := map[string]any{"id": novoID(), "nome": nome, "unidade": unidade, "minimo": minimo, "precoPacote": preco, "qtdPacote": qtdPacote}
	if capacidade > 0 {
		m["capacidade"] = capacidade
	}
	return m
}

// materiais de quem instala do zero (quem já usa continua com os seus)
func materiaisPadrao() []any {
	l := []any{
		mat("Sulfite 75 g A4", "folhas", 500, 30, 500, 0),
		mat("Papel fotográfico 230 g A4", "folhas", 20, 35, 20, 0),
		mat("Acrílico (capa transparente A4)", "unidades", 10, 30, 50, 0),
		mat("Grampos 26/6", "unidades", 200, 8, 5000, 0),
		mat("Capa térmica até 220 folhas", "unidades", 2, 40, 10, 0),
		mat("Capa térmica até 400 folhas", "unidades", 2, 50, 10, 0),
		mat("Tinta preta", "ml", 30, 120, 127, 0),
		mat("Tinta ciano", "ml", 20, 120, 77, 0),
		mat("Tinta magenta", "ml", 20, 120, 77, 0),
		mat("Tinta amarela", "ml", 20, 120, 77, 0),
	}
	for _, e := range [][2]float64{{7, 25}, {12, 70}, {20, 136}, {25, 160}, {33, 250}, {40, 350}, {50, 450}} {
		l = append(l, mat(fmt.Sprintf("Espiral %g mm", e[0]), "unidades", 5, 25, 100, e[1]))
	}
	return l
}

func lerEstoque() map[string]any {
	e := map[string]any{}
	if err := lerJSON(arquivoEstoque(), &e); err != nil || len(e) == 0 {
		e = map[string]any{"materiais": materiaisPadrao(), "espirais2": true, "espirais3": true}
	}
	for _, k := range []string{"materiais", "movimentos", "livros", "ofertas"} {
		if _, ok := e[k].([]any); !ok {
			e[k] = []any{}
		}
	}
	if v, ok := e["mlPorPagina"].(float64); !ok || v <= 0 {
		e["mlPorPagina"] = 0.02
	}
	if v, ok := e["mlPorCapa"].(float64); !ok || v <= 0 {
		e["mlPorCapa"] = 1.2
	}
	return e
}

func lista(e map[string]any, k string) []any {
	l, _ := e[k].([]any)
	return l
}

func semID(l []any, id string) ([]any, bool) {
	var out []any
	achou := false
	for _, x := range l {
		if m, ok := x.(map[string]any); ok && fmt.Sprint(m["id"]) == id {
			achou = true
			continue
		}
		out = append(out, x)
	}
	if out == nil {
		out = []any{}
	}
	return out, achou
}

// confere o básico de um lançamento e põe id e data de criação
func validarMovimento(m map[string]any) error {
	if len(m) == 0 || len(m) > 60 {
		return fmt.Errorf("lançamento vazio")
	}
	b, _ := json.Marshal(m)
	if len(b) > 20000 {
		return fmt.Errorf("lançamento grande demais")
	}
	m["id"] = novoID()
	m["criado"] = agoraTexto()
	return nil
}

func mexerNoEstoque(r *http.Request) (map[string]any, error) {
	var p map[string]any
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&p); err != nil {
		return nil, err
	}
	muArquivos.Lock()
	defer muArquivos.Unlock()
	e := lerEstoque()
	acao, _ := p["acao"].(string)
	id := fmt.Sprint(p["id"])
	switch acao {
	case "materiais":
		ms, ok := p["materiais"].([]any)
		if !ok || len(ms) > 500 {
			return nil, fmt.Errorf("lista de materiais inválida")
		}
		for _, x := range ms {
			m, ok := x.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("material inválido")
			}
			if n, _ := m["nome"].(string); n == "" {
				return nil, fmt.Errorf("falta o nome do material")
			}
			if _, ok := m["id"]; !ok {
				m["id"] = novoID()
			}
		}
		e["materiais"] = ms
		if v, ok := p["mlPorPagina"].(float64); ok && v > 0 {
			e["mlPorPagina"] = v
		}
		if v, ok := p["mlPorCapa"].(float64); ok && v > 0 {
			e["mlPorCapa"] = v
		}
	case "movimentos", "livros":
		novos, ok := p[acao].([]any)
		if !ok || len(novos) == 0 || len(novos) > 200 {
			return nil, fmt.Errorf("nenhum movimento")
		}
		l := lista(e, acao)
		for _, x := range novos {
			m, ok := x.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("lançamento inválido")
			}
			if err := validarMovimento(m); err != nil {
				return nil, err
			}
			l = append(l, m)
		}
		e[acao] = l
	case "apagar":
		l, ok := semID(lista(e, "movimentos"), id)
		if !ok {
			return nil, fmt.Errorf("lançamento não encontrado")
		}
		e["movimentos"] = l
	case "apagarLivro":
		l, ok := semID(lista(e, "livros"), id)
		if !ok {
			return nil, fmt.Errorf("lançamento não encontrado")
		}
		e["livros"] = l
	case "entregar":
		ids := map[string]bool{}
		if l, ok := p["ids"].([]any); ok {
			for _, x := range l {
				ids[fmt.Sprint(x)] = true
			}
		}
		data, _ := p["data"].(string)
		if data == "" {
			data = time.Now().Format("2006-01-02")
		}
		n := 0
		for _, x := range lista(e, "livros") {
			if m, ok := x.(map[string]any); ok && ids[fmt.Sprint(m["id"])] {
				if pend, _ := m["pendente"].(bool); pend {
					m["pendente"] = false
					m["data"] = data
					n++
				}
			}
		}
		if n == 0 {
			return nil, fmt.Errorf("nada para entregar")
		}
	case "oferta":
		valor, _ := p["valor"].(float64)
		irmao, _ := p["irmao"].(string)
		if valor <= 0 {
			return nil, fmt.Errorf("valor inválido")
		}
		data, _ := p["data"].(string)
		obs, _ := p["obs"].(string)
		e["ofertas"] = append(lista(e, "ofertas"), map[string]any{"id": novoID(), "data": data, "irmao": irmao, "valor": valor, "obs": obs, "criado": agoraTexto()})
	case "apagarOferta":
		l, ok := semID(lista(e, "ofertas"), id)
		if !ok {
			return nil, fmt.Errorf("oferta não encontrada")
		}
		e["ofertas"] = l
	default:
		return nil, fmt.Errorf("ação desconhecida")
	}
	if err := gravarJSON(arquivoEstoque(), e, false); err != nil {
		return nil, err
	}
	return e, nil
}

func apiEstoque(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		e, err := mexerNoEstoque(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		responderJSON(w, e)
		return
	}
	muArquivos.Lock()
	e := lerEstoque()
	if _, err := os.Stat(arquivoEstoque()); err != nil {
		_ = gravarJSON(arquivoEstoque(), e, false)
	}
	muArquivos.Unlock()
	responderJSON(w, e)
}
