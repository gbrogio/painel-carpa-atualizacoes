package main

// Kit de marcadores: vários marcadores numa folha só, ocupando o papel inteiro,
// todos iguais ou de tipos diferentes (os de cada tipo ficam juntos). Frente nas
// páginas ímpares e verso nas pares, espelhado para virar na borda longa.
// Marcador que não tem verso: no verso vai o quadro "Impresso por".

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

type pecaKit struct {
	Frente string `json:"frente"`
	Verso  string `json:"verso"`
	Qtd    int    `json:"qtd"`
}

type pedidoKit struct {
	Pecas     []pecaKit `json:"pecas"`
	Papel     string    `json:"papel"` // A4 | letter
	Margem    float64   `json:"margem"`
	Espaco    float64   `json:"espaco"`
	Marcas    bool      `json:"marcas"`
	Preencher bool      `json:"preencher"`
	Folhas    int       `json:"folhas"`
	Reforco   float64   `json:"reforco"`
	Colofao   []string  `json:"colofao"`
	ColBorda  bool      `json:"colofaoBorda"`
}

type resultadoKit struct {
	Arquivo   arquivoLivro `json:"arquivo"`
	Colunas   int          `json:"colunas"`
	Linhas    int          `json:"linhas"`
	PorFolha  int          `json:"porFolha"`
	Folhas    int          `json:"folhas"`
	Total     int          `json:"total"`
	Girado    bool         `json:"girado"`
	TemVerso  bool         `json:"temVerso"`
	LarguraMM float64      `json:"larguraMM"`
	AlturaMM  float64      `json:"alturaMM"`
	Contagem  []int        `json:"contagem"`
}

// divide "total" vagas entre os pesos (sobra vai para os primeiros)
func dividirVagas(total int, pesos []int) []int {
	soma := 0
	for _, p := range pesos {
		soma += p
	}
	c := make([]int, len(pesos))
	if soma == 0 || len(pesos) == 0 {
		return c
	}
	usado := 0
	for i, p := range pesos {
		c[i] = total * p / soma
		usado += c[i]
	}
	for i := 0; usado < total; i, usado = i+1, usado+1 {
		c[i%len(c)]++
	}
	return c
}

func montarKitMarcadores(p pedidoKit, saida string) (resultadoKit, error) {
	var res resultadoKit
	if len(p.Pecas) == 0 {
		return res, fmt.Errorf("nenhum marcador escolhido")
	}
	pw, ph := a4A, a4L
	if p.Papel == "letter" {
		pw, ph = 612, 792
	}
	// junta todos os PDFs (frente e verso de cada) num só, para montar
	var arquivos []string
	idxFrente := make([]int, len(p.Pecas))
	idxVerso := make([]int, len(p.Pecas))
	pag := 1
	for i, pc := range p.Pecas {
		arquivos = append(arquivos, pc.Frente)
		idxFrente[i] = pag
		pag += max(1, paginasDe(pc.Frente))
		idxVerso[i] = 0
		if pc.Verso != "" {
			arquivos = append(arquivos, pc.Verso)
			idxVerso[i] = pag
			pag += max(1, paginasDe(pc.Verso))
		}
	}
	entrada := arquivos[0]
	if len(arquivos) > 1 {
		tmp := saida + ".juntos.pdf"
		defer os.Remove(tmp)
		if err := pdfapi.MergeCreateFile(arquivos, tmp, false, nil); err != nil {
			return res, err
		}
		entrada = tmp
	}
	ctx, err := lerPDF(entrada)
	if err != nil {
		return res, err
	}
	mt := novoMontador(ctx)
	// tamanho do marcador: o maior entre os escolhidos
	mw, mh := 0.0, 0.0
	for _, f := range idxFrente {
		_, cx, err := mt.forma(f)
		if err != nil {
			return res, err
		}
		mw, mh = math.Max(mw, cx.Width()), math.Max(mh, cx.Height())
	}
	m := p.Margem * ptPMM
	e := p.Espaco * ptPMM
	uw, uh := pw-2*m, ph-2*m
	cabe := func(w, h float64) (int, int) {
		c := int(math.Floor((uw + e) / (w + e)))
		l := int(math.Floor((uh + e) / (h + e)))
		return max(0, c), max(0, l)
	}
	c1, l1 := cabe(mw, mh)
	c2, l2 := cabe(mh, mw)
	girado := c2*l2 > c1*l1
	cols, lins := c1, l1
	cw, ch := mw, mh
	if girado {
		cols, lins, cw, ch = c2, l2, mh, mw
	}
	porFolha := cols * lins
	if porFolha == 0 {
		return res, fmt.Errorf("o marcador (%.0f × %.0f mm) não cabe na folha com essa margem", mw/ptPMM, mh/ptPMM)
	}
	// quantos de cada
	pesos := make([]int, len(p.Pecas))
	for i, pc := range p.Pecas {
		pesos[i] = max(1, pc.Qtd)
	}
	var contagem []int
	if p.Preencher {
		folhas := max(1, min(200, p.Folhas))
		contagem = dividirVagas(porFolha*folhas, pesos)
	} else {
		contagem = pesos
	}
	var ordem []int // índice da peça em cada vaga, na ordem
	for i, q := range contagem {
		for k := 0; k < q; k++ {
			ordem = append(ordem, i)
		}
	}
	total := len(ordem)
	if total > 5000 {
		return res, fmt.Errorf("marcadores demais")
	}
	folhas := (total + porFolha - 1) / porFolha
	colofao := limparColofao(p.Colofao)
	temVerso := false
	for i := range p.Pecas {
		if idxVerso[i] > 0 || len(colofao) > 0 {
			temVerso = true
		}
	}
	es, err := novoEscritor(ctx, p.Reforco)
	if err != nil {
		return res, err
	}
	gridW := float64(cols)*cw + float64(cols-1)*e
	gridH := float64(lins)*ch + float64(lins-1)*e
	x0 := (pw - gridW) / 2
	y0 := (ph - gridH) / 2
	// posição da vaga (coluna, linha) na folha; no verso a coluna é espelhada
	posVaga := func(col, lin int) (float64, float64) {
		return x0 + float64(col)*(cw+e), y0 + gridH - float64(lin+1)*ch - float64(lin)*e
	}
	// desenha a página "pg" na vaga, girando se precisar
	desenhar := func(buf *bytes.Buffer, xo types.Dict, pg int, x, y float64, girar180 bool) error {
		ir, cx, err := mt.forma(pg)
		if err != nil {
			return err
		}
		nome := fmt.Sprintf("P%d", pg)
		xo.Insert(nome, ir)
		sw, sh := cx.Width(), cx.Height()
		ref := p.Reforco > 0
		if !girado {
			s := math.Min(cw/sw, ch/sh)
			desenharForma(buf, nome, s, x+(cw-sw*s)/2, y+(ch-sh*s)/2, nil, ref)
			return nil
		}
		// deitado: gira 90° (a frente no sentido anti-horário; o verso no outro, para bater ao virar)
		s := math.Min(cw/sh, ch/sw)
		ww, hh := sh*s, sw*s
		bx, by := x+(cw-ww)/2, y+(ch-hh)/2
		var mtx string
		if !girar180 {
			mtx = fmt.Sprintf("0 %.5f %.5f 0 %.3f %.3f cm", s, -s, bx+ww, by)
		} else {
			mtx = fmt.Sprintf("0 %.5f %.5f 0 %.3f %.3f cm", -s, s, bx, by+hh)
		}
		fmt.Fprintf(buf, "q %s /%s Do Q", mtx, nome)
		if ref {
			fmt.Fprintf(buf, " q /GSr gs %s /%s Do Q", mtx, nome)
		}
		buf.WriteString("\n")
		return nil
	}
	// verso de quem não tem verso: quadro "Impresso por" no pé do marcador (de pé em relação ao marcador)
	quadroVerso := func(buf *bytes.Buffer, x, y float64, girar180 bool) {
		if len(colofao) == 0 {
			return
		}
		lw, lh := mw, mh // medidas do marcador de pé
		fs := 7.0
		bw, _ := medidaColofao(colofao, fs, p.ColBorda)
		if bw > lw*0.86 {
			fs = math.Max(3.5, fs*lw*0.86/bw)
			bw, _ = medidaColofao(colofao, fs, p.ColBorda)
		}
		px := (lw - bw) / 2
		py := math.Min(10*ptPMM, lh*0.08)
		var mtx string
		switch {
		case !girado:
			mtx = fmt.Sprintf("1 0 0 1 %.3f %.3f cm", x+(cw-lw)/2, y+(ch-lh)/2)
		case !girar180:
			mtx = fmt.Sprintf("0 1 -1 0 %.3f %.3f cm", x+(cw+lh)/2, y+(ch-lw)/2)
		default:
			mtx = fmt.Sprintf("0 -1 1 0 %.3f %.3f cm", x+(cw-lh)/2, y+(ch+lw)/2)
		}
		fmt.Fprintf(buf, "q %s\n", mtx)
		quadroColofao(buf, colofao, px, py, fs, p.ColBorda)
		buf.WriteString("Q\n")
	}
	marcasCorte := func(buf *bytes.Buffer) {
		if !p.Marcas {
			return
		}
		buf.WriteString("q 0.45 G 0.3 w\n")
		l := math.Min(5*ptPMM, math.Max(0, y0-1*ptPMM))
		lx := math.Min(5*ptPMM, math.Max(0, x0-1*ptPMM))
		for c := 0; c <= cols; c++ {
			for _, xx := range []float64{x0 + float64(c)*(cw+e), x0 + float64(c)*(cw+e) - e} {
				if (c == 0 && xx < x0) || (c == cols && xx > x0+gridW+0.01) || (e == 0 && xx != x0+float64(c)*(cw+e)) {
					continue
				}
				if l > 0 {
					fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S %.2f %.2f m %.2f %.2f l S\n", xx, 0.5, xx, l, xx, ph-l, xx, ph-0.5)
				}
			}
		}
		for r := 0; r <= lins; r++ {
			for _, yy := range []float64{y0 + float64(r)*(ch+e), y0 + float64(r)*(ch+e) - e} {
				if (r == 0 && yy < y0) || (r == lins && yy > y0+gridH+0.01) || (e == 0 && yy != y0+float64(r)*(ch+e)) {
					continue
				}
				if lx > 0 {
					fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S %.2f %.2f m %.2f %.2f l S\n", 0.5, yy, lx, yy, pw-lx, yy, pw-0.5, yy)
				}
			}
		}
		buf.WriteString("Q\n")
	}
	for f := 0; f < folhas; f++ {
		// frente
		var buf bytes.Buffer
		xo := types.NewDict()
		for k := 0; k < porFolha; k++ {
			i := f*porFolha + k
			if i >= total {
				break
			}
			x, y := posVaga(k%cols, k/cols)
			if err := desenhar(&buf, xo, idxFrente[ordem[i]], x, y, false); err != nil {
				return res, err
			}
		}
		marcasCorte(&buf)
		if err := es.pagina(pw, ph, buf.Bytes(), xo, false); err != nil {
			return res, err
		}
		if !temVerso {
			continue
		}
		// verso (virar na borda longa: a coluna espelha)
		buf.Reset()
		xo = types.NewDict()
		fontes := false
		for k := 0; k < porFolha; k++ {
			i := f*porFolha + k
			if i >= total {
				break
			}
			x, y := posVaga(cols-1-k%cols, k/cols)
			if v := idxVerso[ordem[i]]; v > 0 {
				if err := desenhar(&buf, xo, v, x, y, true); err != nil {
					return res, err
				}
			} else if len(colofao) > 0 {
				quadroVerso(&buf, x, y, true)
				fontes = true
			}
		}
		marcasCorte(&buf)
		if err := es.pagina(pw, ph, buf.Bytes(), xo, fontes); err != nil {
			return res, err
		}
	}
	if err := es.gravar(saida); err != nil {
		return res, err
	}
	papel := "A4"
	if p.Papel == "letter" {
		papel = "letter"
	}
	res = resultadoKit{Colunas: cols, Linhas: lins, PorFolha: porFolha, Folhas: folhas, Total: total, Girado: girado,
		TemVerso: temVerso, LarguraMM: math.Round(mw / ptPMM), AlturaMM: math.Round(mh / ptPMM), Contagem: contagem}
	res.Arquivo = arquivoLivro{Nome: filepath.Base(saida), Caminho: saida, Papel: "kit", Paginas: es.n, Sumatra: papel, Tamanho: papel}
	return res, nil
}

func apiKitMarcadores(w http.ResponseWriter, r *http.Request) {
	var p pedidoKit
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(p.Pecas) == 0 || len(p.Pecas) > 40 || p.Margem < 0 || p.Margem > 25 || p.Espaco < 0 || p.Espaco > 20 || p.Reforco < 0 || p.Reforco > 1 {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	if p.Papel != "letter" {
		p.Papel = "A4"
	}
	for i := range p.Pecas {
		f, ok := dentroDaRaiz(p.Pecas[i].Frente)
		if !ok || !strings.HasSuffix(strings.ToLower(f), ".pdf") || !existe(f) {
			http.Error(w, "arquivo inválido", http.StatusBadRequest)
			return
		}
		p.Pecas[i].Frente = f
		if p.Pecas[i].Verso != "" {
			v, ok := dentroDaRaiz(p.Pecas[i].Verso)
			if !ok || !strings.HasSuffix(strings.ToLower(v), ".pdf") || !existe(v) {
				http.Error(w, "arquivo inválido", http.StatusBadRequest)
				return
			}
			p.Pecas[i].Verso = v
		}
		if p.Pecas[i].Qtd < 1 {
			p.Pecas[i].Qtd = 1
		}
		if p.Pecas[i].Qtd > 2000 {
			p.Pecas[i].Qtd = 2000
		}
	}
	p.Colofao = colofaoDoPedido("kit", p.Colofao)
	pasta := filepath.Join(raizEstudos(), "Kits de marcadores")
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b, _ := json.Marshal(p)
	var datas strings.Builder
	for _, pc := range p.Pecas {
		for _, a := range []string{pc.Frente, pc.Verso} {
			if st, err := os.Stat(a); err == nil {
				datas.WriteString(st.ModTime().String())
			}
		}
	}
	saida := filepath.Join(pasta, fmt.Sprintf("Kit de marcadores %08x.pdf", crc32.ChecksumIEEE(append(b, datas.String()...))))
	muArquivos.Lock()
	res, err := montarKitMarcadores(p, saida)
	muArquivos.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	responderJSON(w, res)
}
