package main

// Poster / díptico / folheto: cada página do PDF numa folha A4 (em pé ou
// deitada, conforme a página), inteira dentro da área que a impressora
// alcança. Díptico com 1 painel por página (múltiplo de 4, páginas em pé):
// 2 painéis lado a lado na folha deitada, na ordem de dobrar. Frente e verso
// no papel da capa, com marcas de corte. Na última folha, uma linha pequena
// no pé (dentro da arte, no painel da direita) com o "Impresso por".

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func linhaColofao(l []string) string {
	var p []string
	for _, s := range l {
		if s = strings.TrimSpace(s); s != "" {
			p = append(p, s)
		}
	}
	return strings.Join(p, "  ·  ")
}

func montarFolheto(origens []string, saida string, op opcoesA5) error {
	entrada, limpar, err := juntar(origens, saida)
	if err != nil {
		return err
	}
	defer limpar()
	ctx, err := lerPDF(entrada)
	if err != nil {
		return err
	}
	n := ctx.PageCount
	mt := novoMontador(ctx)
	es, err := novoEscritor(ctx, op.Reforco)
	if err != nil {
		return err
	}
	linha := linhaColofao(op.Colofao)
	seg := 3.5 * ptPMM // área que a impressora alcança (3 mm) + folga
	tam := make([][2]float64, n+1)
	formas := make([]types.IndirectRef, n+1)
	emPe := true
	for pg := 1; pg <= n; pg++ {
		ir, cx, err := mt.forma(pg)
		if err != nil {
			return err
		}
		formas[pg], tam[pg] = ir, [2]float64{cx.Width(), cx.Height()}
		if cx.Width() >= cx.Height() {
			emPe = false
		}
	}
	var lados [][]int
	paineis := emPe && n >= 4 && n%4 == 0
	if paineis {
		for _, l := range ordemLivreto(n) {
			lados = append(lados, []int{l[0], l[1]})
		}
	} else {
		for pg := 1; pg <= n; pg++ {
			lados = append(lados, []int{pg})
		}
	}
	// escala única dos painéis (frente e verso batem na dobra)
	sPainel := math.Inf(1)
	if paineis {
		for pg := 1; pg <= n; pg++ {
			sPainel = math.Min(sPainel, math.Min((a4L-2*seg)/2/tam[pg][0], (a4A-2*seg)/tam[pg][1]))
		}
	}
	for li, lado := range lados {
		var pw, ph, dx, dy, aw2, ah2 float64
		type colocar struct {
			pg       int
			x, y, sc float64
		}
		var cl []colocar
		if paineis {
			pw, ph = a4L, a4A
			w0, w1 := tam[lado[0]][0]*sPainel, tam[lado[1]][0]*sPainel
			h := math.Max(tam[lado[0]][1], tam[lado[1]][1]) * sPainel
			dx = pw/2 - w0
			aw2, ah2 = w0+w1, h
			dy = seg + (ph-2*seg-h)/2
			cl = append(cl, colocar{lado[0], pw/2 - w0, dy + (h-tam[lado[0]][1]*sPainel)/2, sPainel},
				colocar{lado[1], pw / 2, dy + (h-tam[lado[1]][1]*sPainel)/2, sPainel})
		} else {
			pg := lado[0]
			sw, sh := tam[pg][0], tam[pg][1]
			pw, ph = a4A, a4L
			if sw > sh {
				pw, ph = a4L, a4A
			}
			aw, ah := pw-2*seg, ph-2*seg
			sc := math.Min(aw/sw, ah/sh)
			dx = (pw - sw*sc) / 2
			dy = seg + (ah-sh*sc)/2
			aw2, ah2 = sw*sc, sh*sc
			cl = append(cl, colocar{pg, dx, dy, sc})
		}
		var buf bytes.Buffer
		xo := types.NewDict()
		for _, c := range cl {
			nome := fmt.Sprintf("P%d", c.pg)
			xo.Insert(nome, formas[c.pg])
			desenharForma(&buf, nome, c.sc, c.x, c.y, nil, op.Reforco > 0)
		}
		// marcas de corte nos cantos da arte (na margem branca)
		if dx > 2.5*ptPMM && (ph-ah2)/2 > 0.5*ptPMM {
			ini, fim := 1.0*ptPMM, math.Min(5*ptPMM, dx-0.3*ptPMM)
			buf.WriteString("q 0 G 0.3 w\n")
			for _, x := range []float64{dx, dx + aw2} {
				sx := -1.0
				if x > dx {
					sx = 1
				}
				for _, y := range []float64{dy, dy + ah2} {
					fmt.Fprintf(&buf, "%.2f %.2f m %.2f %.2f l S\n", x+sx*ini, y, x+sx*fim, y)
				}
			}
			buf.WriteString("Q\n")
		}
		fontes := false
		if linha != "" && li == len(lados)-1 {
			// folha deitada = díptico aberto: a linha vai só no painel da direita (não cruza a dobra)
			x0, larg := dx, aw2
			if aw2 > ah2 {
				x0, larg = dx+aw2/2, aw2/2
				if paineis {
					x0, larg = pw/2, dx+aw2-pw/2
				}
			}
			w1 := larguraTexto(linha, 1)
			fs := math.Max(4, math.Min(7.5, larg*0.9/w1))
			w := w1 * fs
			fmt.Fprintf(&buf, "BT /FC1 %.2f Tf 0.2 g %.2f %.2f Td (%s) Tj ET\n", fs, x0+(larg-w)/2, dy+2.6*ptPMM, textoColofao(linha))
			fontes = true
		}
		if err := es.pagina(pw, ph, buf.Bytes(), xo, fontes); err != nil {
			return err
		}
	}
	return es.gravar(saida)
}
