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
	// largura final em mm (o lado menor do marcador); 0 = tamanho da página do PDF.
	// O marcador inteiro é reduzido/ampliado na mesma proporção (frente e verso).
	Largura float64 `json:"largura"`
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
	Girar180  bool      `json:"girar180"`
	AjVerso   float64   `json:"ajusteVerso"` // mm: + desce o verso (olhando o verso de pé), - sobe // verso de cabeça para baixo (como sai na Epson ao virar a folha na bandeja)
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
	Tamanhos  [][4]float64 `json:"tamanhos"` // por tipo: largura e altura do PDF, largura e altura finais (mm)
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

// vaga de um marcador na folha (x, y = canto de baixo à esquerda, em pontos)
type vagaKit struct {
	peca       int
	x, y, w, h float64
	girado     bool
}

// arruma os marcadores em fileiras (cada tipo no seu tamanho), de cima para baixo;
// devolve as folhas com as vagas. Fileira só mistura tipos de mesma altura.
func arrumarKit(ordem []int, tam [][2]float64, gir []bool, uw, uh, e float64) [][]vagaKit {
	var folhas [][]vagaKit
	var atual []vagaKit
	x, yTopo, alt := 0.0, 0.0, 0.0
	ultimo := -1
	for _, pc := range ordem {
		w, h := tam[pc][0], tam[pc][1]
		if gir[pc] {
			w, h = h, w
		}
		novaFila := ultimo < 0 || x+w > uw+0.01 || (pc != ultimo && math.Abs(h-alt) > 0.6)
		if novaFila && ultimo >= 0 {
			yTopo += alt + e
			x, alt = 0, 0
		}
		if yTopo+h > uh+0.01 {
			if len(atual) > 0 {
				folhas = append(folhas, atual)
			}
			atual = nil
			x, yTopo, alt = 0, 0, 0
			if w > uw+0.01 || h > uh+0.01 {
				return nil // não cabe nem sozinho
			}
		}
		atual = append(atual, vagaKit{peca: pc, x: x, y: yTopo, w: w, h: h, girado: gir[pc]})
		x += w + e
		if h > alt {
			alt = h
		}
		ultimo = pc
	}
	if len(atual) > 0 {
		folhas = append(folhas, atual)
	}
	return folhas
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
	m := p.Margem * ptPMM
	e := p.Espaco * ptPMM
	uw, uh := pw-2*m, ph-2*m
	cabe := func(w, h float64) (int, int) {
		c := int(math.Floor((uw + e) / (w + e)))
		l := int(math.Floor((uh + e) / (h + e)))
		return max(0, c), max(0, l)
	}
	// tamanho de cada marcador e se vai deitado (o que couber mais numa folha)
	tam := make([][2]float64, len(p.Pecas))
	gir := make([]bool, len(p.Pecas))
	grade := make([][3]int, len(p.Pecas)) // colunas, linhas, por folha
	for i, f := range idxFrente {
		_, cx, err := mt.forma(f)
		if err != nil {
			return res, err
		}
		w, h := cx.Width(), cx.Height()
		w0, h0 := w, h
		if lg := p.Pecas[i].Largura; lg > 0 {
			f := lg * ptPMM / math.Min(w, h)
			w, h = w*f, h*f
		}
		res.Tamanhos = append(res.Tamanhos, [4]float64{
			math.Round(w0/ptPMM*10) / 10, math.Round(h0/ptPMM*10) / 10,
			math.Round(w/ptPMM*10) / 10, math.Round(h/ptPMM*10) / 10})
		tam[i] = [2]float64{w, h}
		c1, l1 := cabe(w, h)
		c2, l2 := cabe(h, w)
		gir[i] = c2*l2 > c1*l1
		if gir[i] {
			grade[i] = [3]int{c2, l2, c2 * l2}
		} else {
			grade[i] = [3]int{c1, l1, c1 * l1}
		}
		if grade[i][2] == 0 {
			return res, fmt.Errorf("o marcador (%.0f × %.0f mm) não cabe na folha com essa margem", w/ptPMM, h/ptPMM)
		}
	}
	// quantos de cada
	pesos := make([]int, len(p.Pecas))
	for i, pc := range p.Pecas {
		pesos[i] = max(1, pc.Qtd)
	}
	montarOrdem := func(cont []int) []int {
		var o []int
		for i, q := range cont {
			for k := 0; k < q; k++ {
				o = append(o, i)
			}
		}
		return o
	}
	contagem := pesos
	if p.Preencher {
		// enche as folhas: vai pondo 1 de cada vez (quem está mais atrasado pelo peso) enquanto couber
		folhas := max(1, min(200, p.Folhas))
		contagem = make([]int, len(p.Pecas))
		cheio := make([]bool, len(p.Pecas))
		for n := 0; n < 3000; n++ {
			esc := -1
			for i := range contagem {
				if cheio[i] {
					continue
				}
				if esc < 0 || float64(contagem[i])/float64(pesos[i]) < float64(contagem[esc])/float64(pesos[esc]) {
					esc = i
				}
			}
			if esc < 0 {
				break
			}
			contagem[esc]++
			if len(arrumarKit(montarOrdem(contagem), tam, gir, uw, uh, e)) > folhas {
				contagem[esc]--
				cheio[esc] = true
			}
		}
	}
	ordem := montarOrdem(contagem)
	total := len(ordem)
	if total == 0 {
		return res, fmt.Errorf("nenhum marcador coube")
	}
	if total > 5000 {
		return res, fmt.Errorf("marcadores demais")
	}
	layout := arrumarKit(ordem, tam, gir, uw, uh, e)
	if layout == nil {
		return res, fmt.Errorf("um dos marcadores não cabe na folha")
	}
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
	// desenha a página "pg" na vaga; no verso gira para o outro lado (para bater ao virar na borda longa)
	desenhar := func(buf *bytes.Buffer, xo types.Dict, pg int, v vagaKit, x, y float64, verso bool) error {
		ir, cx, err := mt.forma(pg)
		if err != nil {
			return err
		}
		nome := fmt.Sprintf("P%d", pg)
		xo.Insert(nome, ir)
		sw, sh := cx.Width(), cx.Height()
		ref := p.Reforco > 0
		if !v.girado {
			s := math.Min(v.w/sw, v.h/sh)
			desenharForma(buf, nome, s, x+(v.w-sw*s)/2, y+(v.h-sh*s)/2, nil, ref)
			return nil
		}
		s := math.Min(v.w/sh, v.h/sw)
		ww, hh := sh*s, sw*s
		bx, by := x+(v.w-ww)/2, y+(v.h-hh)/2
		var mtx string
		if !verso {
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
	quadroVerso := func(buf *bytes.Buffer, v vagaKit, x, y float64) {
		lw, lh := tam[v.peca][0], tam[v.peca][1] // medidas do marcador de pé
		fs := 7.0
		bw, _ := medidaColofao(colofao, fs, p.ColBorda)
		if bw > lw*0.86 {
			fs = math.Max(3.5, fs*lw*0.86/bw)
			bw, _ = medidaColofao(colofao, fs, p.ColBorda)
		}
		px := (lw - bw) / 2
		py := math.Min(10*ptPMM, lh*0.08)
		var mtx string
		if !v.girado {
			mtx = fmt.Sprintf("1 0 0 1 %.3f %.3f cm", x+(v.w-lw)/2, y+(v.h-lh)/2)
		} else {
			mtx = fmt.Sprintf("0 -1 1 0 %.3f %.3f cm", x+(v.w-lh)/2, y+(v.h+lw)/2)
		}
		fmt.Fprintf(buf, "q %s\n", mtx)
		quadroColofao(buf, colofao, px, py, fs, p.ColBorda)
		buf.WriteString("Q\n")
	}
	// posição na folha: o bloco todo centralizado; y do PDF cresce para cima
	type caixaPag struct{ ox, oy, larg, alt float64 }
	medir := func(vs []vagaKit) caixaPag {
		l, a := 0.0, 0.0
		for _, v := range vs {
			l = math.Max(l, v.x+v.w)
			a = math.Max(a, v.y+v.h)
		}
		return caixaPag{m + (uw-l)/2, m + (uh-a)/2, l, a}
	}
	// marcas de corte pequenas: só na margem, fora da parte que a impressora não alcança (3 mm)
	marcasCorte := func(buf *bytes.Buffer, vs []vagaKit, cp caixaPag, espelho bool) {
		if !p.Marcas {
			return
		}
		limite := 3.2 * ptPMM
		folga := 0.8 * ptPMM
		buf.WriteString("q 0.45 G 0.25 w\n")
		// cortes na horizontal: começo e fim de cada fileira, nas margens da esquerda e da direita
		esq0, esq1 := limite, cp.ox-folga
		dir0, dir1 := cp.ox+cp.larg+folga, pw-limite
		ys := map[float64]bool{}
		for _, v := range vs {
			ys[math.Round((v.y)*10)/10] = true
			ys[math.Round((v.y+v.h)*10)/10] = true
		}
		for yy := range ys {
			py := ph - cp.oy - yy
			if esq1-esq0 > 0.5 {
				fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S\n", esq0, py, esq1, py)
			}
			if dir1-dir0 > 0.5 {
				fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S\n", dir0, py, dir1, py)
			}
		}
		// cortes na vertical: nas margens de cima (1ª fileira) e de baixo (última fileira)
		cima0, cima1 := ph-cp.oy+folga, ph-limite
		baixo0 := limite
		ultY := 0.0
		for _, v := range vs {
			ultY = math.Max(ultY, v.y)
		}
		for _, v := range vs {
			x0 := cp.ox + v.x
			x1 := x0 + v.w
			if espelho {
				x0, x1 = pw-x1, pw-x0
			}
			if v.y == 0 && cima1-cima0 > 0.5 {
				fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S %.2f %.2f m %.2f %.2f l S\n", x0, cima0, x0, cima1, x1, cima0, x1, cima1)
			}
			if v.y == ultY {
				baixo1 := ph - cp.oy - v.y - v.h - folga
				if baixo1-baixo0 > 0.5 {
					fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S %.2f %.2f m %.2f %.2f l S\n", x0, baixo0, x0, baixo1, x1, baixo0, x1, baixo1)
				}
			}
		}
		buf.WriteString("Q\n")
	}
	for _, vs := range layout {
		cp := medir(vs)
		// frente
		var buf bytes.Buffer
		xo := types.NewDict()
		for _, v := range vs {
			x, y := cp.ox+v.x, ph-cp.oy-v.y-v.h
			if err := desenhar(&buf, xo, idxFrente[v.peca], v, x, y, false); err != nil {
				return res, err
			}
		}
		marcasCorte(&buf, vs, cp, false)
		if err := es.pagina(pw, ph, buf.Bytes(), xo, false); err != nil {
			return res, err
		}
		if !temVerso {
			continue
		}
		// verso (virar na borda longa: espelha da esquerda para a direita)
		buf.Reset()
		xo = types.NewDict()
		fontes := false
		for _, v := range vs {
			x, y := pw-(cp.ox+v.x)-v.w, ph-cp.oy-v.y-v.h
			if iv := idxVerso[v.peca]; iv > 0 {
				if err := desenhar(&buf, xo, iv, v, x, y, true); err != nil {
					return res, err
				}
			} else if len(colofao) > 0 {
				quadroVerso(&buf, v, x, y)
				fontes = true
			}
		}
		marcasCorte(&buf, vs, cp, true)
		conteudo := buf.Bytes()
		if p.AjVerso != 0 { // ajuste fino: no desenho do verso, "para baixo" é y negativo
			conteudo = append([]byte(fmt.Sprintf("q 1 0 0 1 0 %.3f cm\n", -p.AjVerso*72/25.4)), append(conteudo, []byte("\nQ\n")...)...)
		}
		if p.Girar180 {
			conteudo = append([]byte(fmt.Sprintf("q -1 0 0 -1 %.3f %.3f cm\n", pw, ph)), append(conteudo, []byte("\nQ\n")...)...)
		}
		if err := es.pagina(pw, ph, conteudo, xo, fontes); err != nil {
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
	g := grade[0]
	tams := res.Tamanhos
	res = resultadoKit{Tamanhos: tams, Colunas: g[0], Linhas: g[1], PorFolha: g[2], Folhas: len(layout), Total: total, Girado: gir[0],
		TemVerso: temVerso, LarguraMM: math.Round(tam[0][0] / ptPMM), AlturaMM: math.Round(tam[0][1] / ptPMM), Contagem: contagem}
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
	p.Reforco = 0 // nunca mexe na cor
	for i := range p.Pecas {
		if p.Pecas[i].Largura != 0 && (p.Pecas[i].Largura < 20 || p.Pecas[i].Largura > 290) {
			p.Pecas[i].Largura = 0
		}
	}
	if p.AjVerso < -5 || p.AjVerso > 5 {
		p.AjVerso = 0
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
