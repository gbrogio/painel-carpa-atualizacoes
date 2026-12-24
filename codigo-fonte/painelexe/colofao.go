package main

// Folha "Impresso por": letra serifada pequena, alinhada à esquerda, no pé da
// última página do miolo (a que fica logo antes da contracapa); borda dupla opcional.
// Também usada no verso dos marcadores que não têm verso.

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
)

// ordem das páginas com a folha "Impresso por" como a última página do livro
// (as páginas em branco que completam o múltiplo de 4 ficam antes dela)
func ordemComColofao(n int, modo string) [][2]int {
	total := n + 1
	N := (total + 3) / 4 * 4
	var r [][2]int
	if modo == "livreto" {
		r = ordemLivreto(N)
	} else {
		r = ordemCortar(N)
	}
	for i := range r {
		for j := 0; j < 2; j++ {
			switch p := r[i][j]; {
			case p == N:
				r[i][j] = pagColofao
			case p > n:
				r[i][j] = 0
			}
		}
	}
	return r
}

// linhas limpas (no máximo 12, sem vazias nas pontas)
func limparColofao(l []string) []string {
	var out []string
	for _, s := range l {
		s = strings.TrimSpace(s)
		if len([]rune(s)) > 80 {
			s = string([]rune(s)[:80])
		}
		out = append(out, s)
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

// só o miolo, o poster/díptico e o kit de marcadores levam o "Impresso por"
func colofaoDoPedido(tipo string, l []string) []string {
	if (tipo != "miolo" && tipo != "folheto" && tipo != "kit") || len(l) > 20 {
		return nil
	}
	return limparColofao(l)
}

func fontesColofao() types.Dict {
	f := func(nome string) types.Dict {
		return types.Dict(map[string]types.Object{
			"Type": types.Name("Font"), "Subtype": types.Name("Type1"),
			"BaseFont": types.Name(nome), "Encoding": types.Name("WinAnsiEncoding"),
		})
	}
	return types.Dict(map[string]types.Object{"FC1": f("Times-Roman")})
}

var encWin = encoding.ReplaceUnsupported(charmap.Windows1252.NewEncoder())

func textoColofao(s string) string {
	b, err := encWin.String(s)
	if err != nil {
		b = s
	}
	var o strings.Builder
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c == '(' || c == ')' || c == '\\' {
			o.WriteByte('\\')
		}
		o.WriteByte(c)
	}
	return o.String()
}

func larguraTexto(l string, fs float64) float64 {
	return font.TextWidth(l, "Times-Roman", 1000) / 1000 * fs
}

// quadro "Impresso por" com o canto de baixo à esquerda em (x, y); devolve largura e altura
func quadroColofao(buf *bytes.Buffer, linhas []string, x, y, fs float64, borda bool) {
	ent := fs * 9 / 7
	larg := 0.0
	for _, l := range linhas {
		larg = math.Max(larg, larguraTexto(l, fs))
	}
	alt := float64(len(linhas)-1)*ent + fs
	pad := 0.0
	if borda {
		pad = fs / 7 * 2.4 * ptPMM
	}
	bw, bh := larg+2*pad, alt+2*pad-1
	if borda {
		fmt.Fprintf(buf, "q 0.35 G 0.35 w %.2f %.2f %.2f %.2f re S %.2f %.2f %.2f %.2f re S Q\n",
			x, y, bw, bh, x+1.3, y+1.3, bw-2.6, bh-2.6)
	}
	ty := y + bh - pad - fs + 1
	for _, l := range linhas {
		if l != "" {
			fmt.Fprintf(buf, "BT /FC1 %.2f Tf 0.15 g %.2f %.2f Td (%s) Tj ET\n", fs, x+pad, ty, textoColofao(l))
		}
		ty -= ent
	}
}

// tamanho do quadro (para centralizar ou caber)
func medidaColofao(linhas []string, fs float64, borda bool) (float64, float64) {
	ent := fs * 9 / 7
	larg := 0.0
	for _, l := range linhas {
		larg = math.Max(larg, larguraTexto(l, fs))
	}
	alt := float64(len(linhas)-1)*ent + fs
	pad := 0.0
	if borda {
		pad = fs / 7 * 2.4 * ptPMM
	}
	return larg + 2*pad, alt + 2*pad - 1
}

// c = retângulo da meia folha (x, y, w, h) onde fica a página A5
func desenharColofao(buf *bytes.Buffer, c [4]float64, op opcoesA5) {
	if len(op.Colofao) == 0 {
		return
	}
	// distância da borda da PÁGINA A5 (sem contar o que a guilhotina apara)
	m := op.Margem * ptPMM
	x := c[0] + 14*ptPMM - m
	y := c[1] + 24*ptPMM - m
	if x < c[0]+4*ptPMM {
		x = c[0] + 4*ptPMM
	}
	if y < c[1]+5*ptPMM {
		y = c[1] + 5*ptPMM
	}
	quadroColofao(buf, op.Colofao, x, y, 7, op.ColBorda)
}
