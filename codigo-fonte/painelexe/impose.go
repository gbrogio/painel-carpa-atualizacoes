// Montagem (imposição) dos PDFs para imprimir:
//   - livreto A5: dobrar ao meio (ordem de livreto)
//   - A5 cortado: cortar o maço ao meio na guilhotina (corte e empilhe)
//   - capa A5: frente e verso lado a lado numa folha A4; ou cada uma numa folha A5
//   - capa no tamanho real (Carta a 100% numa A4), reforço de cor, separar páginas
//     de PDFs com 2 páginas por folha, tirar a capa de dentro do PDF
package main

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
	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func init() { pdfapi.DisableConfigDir() }

const (
	a4L   = 841.89 // A4 deitada, em pontos
	a4A   = 595.28
	a5L   = 419.53 // A5 em pé
	a5A   = 595.28
	ptPMM = 72 / 25.4
)

type opcoesA5 struct {
	Modo     string      // livreto | cortar
	Margem   float64     // margem de corte em mm (o que a guilhotina vai aparar)
	Inverso  bool        // imprimir da última folha para a primeira
	Marcas   bool        // marcas de corte
	Caber    bool        // a página inteira cabe (sem cortar nada); falso = preencher
	Aparar   float64     // mm tirados da borda da própria página antes de encaixar (zoom)
	Seguro   float64     // mm que a impressora não alcança (área imprimível) nas bordas de fora
	Conteudo [][]float64 // automático por página: onde fica o conteúdo (frações x0,y0,x1,y1, y de cima)
	Reforco  float64     // reforço de cor (0 a 1)
	Colofao  []string    // folha "Impresso por" na última página do miolo (vazio = sem)
	ColBorda bool        // borda dupla em volta do "Impresso por"
}

// página especial nos lados: a folha "Impresso por"
const pagColofao = -2

// lados da folha: cada lado tem [esquerda, direita]; 0 = página em branco
func ordemLivreto(n int) [][2]int {
	N := (n + 3) / 4 * 4
	var r [][2]int
	for i := 0; i < N/4; i++ {
		r = append(r, [2]int{N - 2*i, 2*i + 1}, [2]int{2*i + 2, N - 2*i - 1})
	}
	return limitar(r, n)
}

// corte e empilhe: corta o maço ao meio; a pilha da esquerda vai por cima da da direita
func ordemCortar(n int) [][2]int {
	N := (n + 3) / 4 * 4
	meio := N / 2
	var r [][2]int
	for i := 0; i < N/4; i++ {
		// frente: [esq, dir]; verso (virando na borda curta): atrás da esquerda fica a direita
		r = append(r, [2]int{2*i + 1, meio + 2*i + 1}, [2]int{meio + 2*i + 2, 2*i + 2})
	}
	return limitar(r, n)
}

func limitar(r [][2]int, n int) [][2]int {
	for i := range r {
		for j := 0; j < 2; j++ {
			if r[i][j] > n {
				r[i][j] = 0
			}
		}
	}
	return r
}

// inverte a ordem das FOLHAS (mantém frente seguida do verso)
func inverterFolhas(r [][2]int) [][2]int {
	var s [][2]int
	for i := len(r) - 2; i >= 0; i -= 2 {
		s = append(s, r[i], r[i+1])
	}
	return s
}

// ---------- páginas como "formas" (XObject) para desenhar em outro lugar ----------
type montador struct {
	ctx    *model.Context
	formas map[int]types.IndirectRef
	caixas map[int]*types.Rectangle
	aparar float64 // pontos tirados de cada borda da página
}

func novoMontador(ctx *model.Context) *montador {
	return &montador{ctx: ctx, formas: map[int]types.IndirectRef{}, caixas: map[int]*types.Rectangle{}}
}

func (m *montador) forma(pag int) (types.IndirectRef, *types.Rectangle, error) {
	if ir, ok := m.formas[pag]; ok {
		return ir, m.caixas[pag], nil
	}
	d, _, attrs, err := m.ctx.PageDict(pag, true)
	if err != nil || d == nil {
		return types.IndirectRef{}, nil, fmt.Errorf("página %d: %v", pag, err)
	}
	conteudo, err := m.ctx.PageContent(d)
	if err != nil && err != model.ErrNoContent {
		return types.IndirectRef{}, nil, err
	}
	var resObj types.Object = types.NewDict()
	if attrs.Resources != nil {
		resObj = attrs.Resources
	}
	res, err := m.ctx.IndRefForNewObject(resObj)
	if err != nil {
		return types.IndirectRef{}, nil, err
	}
	caixa := attrs.MediaBox
	if attrs.CropBox != nil {
		caixa = attrs.CropBox
	}
	caixa = types.NewRectangle(caixa.LL.X, caixa.LL.Y, caixa.UR.X, caixa.UR.Y)
	if attrs.Rotate%360 != 0 {
		if r := ((attrs.Rotate % 360) + 360) % 360; r == 90 || r == 270 {
			w := caixa.Width()
			caixa.UR.X = caixa.LL.X + caixa.Height()
			caixa.UR.Y = caixa.LL.Y + w
		}
		conteudo = append(model.ContentBytesForPageRotation(attrs.Rotate, caixa.Width(), caixa.Height()), conteudo...)
	}
	if a := m.aparar; a > 0 && caixa.Width() > 4*a && caixa.Height() > 4*a {
		caixa = types.NewRectangle(caixa.LL.X+a, caixa.LL.Y+a, caixa.UR.X-a, caixa.UR.Y-a)
	}
	sd := types.StreamDict{
		Dict: types.Dict(map[string]types.Object{
			"Type":      types.Name("XObject"),
			"Subtype":   types.Name("Form"),
			"BBox":      caixa.Array(),
			"Matrix":    types.NewNumberArray(1, 0, 0, 1, -caixa.LL.X, -caixa.LL.Y),
			"Resources": *res,
		}),
		Content:        conteudo,
		FilterPipeline: []types.PDFFilter{{Name: filter.Flate}},
	}
	sd.InsertName("Filter", filter.Flate)
	if err := sd.Encode(); err != nil {
		return types.IndirectRef{}, nil, err
	}
	ir, err := m.ctx.IndRefForNewObject(sd)
	if err != nil {
		return types.IndirectRef{}, nil, err
	}
	m.formas[pag], m.caixas[pag] = *ir, caixa
	return *ir, caixa, nil
}

// desenha a forma com escala s na posição (dx, dy), recortando em (x,y,w,h); com reforço de cor, desenha 2x
func desenharForma(buf *bytes.Buffer, nome string, s, dx, dy float64, clip *[4]float64, reforco bool) {
	if clip != nil {
		fmt.Fprintf(buf, "q %.3f %.3f %.3f %.3f re W n ", clip[0], clip[1], clip[2], clip[3])
	}
	fmt.Fprintf(buf, "q %.5f 0 0 %.5f %.3f %.3f cm /%s Do Q", s, s, dx, dy, nome)
	if reforco {
		fmt.Fprintf(buf, " q /GSr gs %.5f 0 0 %.5f %.3f %.3f cm /%s Do Q", s, s, dx, dy, nome)
	}
	if clip != nil {
		buf.WriteString(" Q")
	}
	buf.WriteString("\n")
}

// preencher: cobre todo o retângulo (x,y,w,h), cortando o excesso
func (m *montador) colocar(buf *bytes.Buffer, xo types.Dict, pag int, x, y, w, h float64, reforco bool) error {
	ir, cx, err := m.forma(pag)
	if err != nil {
		return err
	}
	nome := fmt.Sprintf("P%d", pag)
	xo.Insert(nome, ir)
	sw, sh := cx.Width(), cx.Height()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	s := math.Max(w/sw, h/sh)
	desenharForma(buf, nome, s, x+(w-sw*s)/2, y+(h-sh*s)/2, &[4]float64{x, y, w, h}, reforco)
	return nil
}

// caber: a página inteira dentro do retângulo, centralizada (nada é cortado)
func (m *montador) colocarMetade(buf *bytes.Buffer, xo types.Dict, pag int, x, y, w, h float64, reforco bool) error {
	ir, cx, err := m.forma(pag)
	if err != nil {
		return err
	}
	nome := fmt.Sprintf("P%d", pag)
	xo.Insert(nome, ir)
	sw, sh := cx.Width(), cx.Height()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	s := math.Min(w/sw, h/sh)
	desenharForma(buf, nome, s, x+(w-sw*s)/2, y+(h-sh*s)/2, nil, reforco)
	return nil
}

// automático por página: amplia até o conteúdo encostar na área segura (seg), sem passar do
// "preencher" e nunca menor que a página inteira; centraliza e empurra o conteúdo para dentro
func (m *montador) colocarAuto(buf *bytes.Buffer, xo types.Dict, pag int, cel, seg [4]float64, cont []float64, reforco bool) error {
	ir, cx, err := m.forma(pag)
	if err != nil {
		return err
	}
	nome := fmt.Sprintf("P%d", pag)
	xo.Insert(nome, ir)
	sw, sh := cx.Width(), cx.Height()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	x0, y0, x1, y1 := 0.0, 0.0, 1.0, 1.0
	if len(cont) == 4 && cont[2] > cont[0] && cont[3] > cont[1] {
		x0, y0, x1, y1 = cont[0], cont[1], cont[2], cont[3]
	}
	// a medida vem da página inteira; tira o que foi aparado
	if m.aparar > 0 {
		W, H := sw+2*m.aparar, sh+2*m.aparar
		conv := func(v, tot, novo float64) float64 { return math.Max(0, math.Min(1, (v*tot-m.aparar)/novo)) }
		x0, x1 = conv(x0, W, sw), conv(x1, W, sw)
		y0, y1 = conv(y0, H, sh), conv(y1, H, sh)
	}
	cw, ch := (x1-x0)*sw, (y1-y0)*sh
	sFill := math.Max(cel[2]/sw, cel[3]/sh)
	sInteira := math.Min(seg[2]/sw, seg[3]/sh)
	s := sFill
	if cw > 0 {
		s = math.Min(s, seg[2]/cw)
	}
	if ch > 0 {
		s = math.Min(s, seg[3]/ch)
	}
	if s < sInteira {
		s = sInteira
	}
	dx := cel[0] + (cel[2]-sw*s)/2
	dy := cel[1] + (cel[3]-sh*s)/2
	// conteúdo na folha (y do PDF cresce para cima)
	cxa, cxb := dx+x0*sw*s, dx+x1*sw*s
	cya, cyb := dy+(1-y1)*sh*s, dy+(1-y0)*sh*s
	if cxb-cxa <= seg[2] {
		if cxa < seg[0] {
			dx += seg[0] - cxa
		} else if cxb > seg[0]+seg[2] {
			dx -= cxb - (seg[0] + seg[2])
		}
	}
	if cyb-cya <= seg[3] {
		if cya < seg[1] {
			dy += seg[1] - cya
		} else if cyb > seg[1]+seg[3] {
			dy -= cyb - (seg[1] + seg[3])
		}
	}
	desenharForma(buf, nome, s, dx, dy, &cel, reforco)
	return nil
}

func marcaCanto(buf *bytes.Buffer, x, y, w, h float64) {
	// marquinhas cinza fora da área da arte, nos 4 cantos
	l := 4 * ptPMM
	g := 1 * ptPMM
	fmt.Fprintf(buf, "q 0.4 G 0.3 w ")
	for _, c := range [][2]float64{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}} {
		sx := -1.0
		if c[0] > x {
			sx = 1
		}
		sy := -1.0
		if c[1] > y {
			sy = 1
		}
		fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S ", c[0]+sx*g, c[1], c[0]+sx*(g+l), c[1])
		fmt.Fprintf(buf, "%.2f %.2f m %.2f %.2f l S ", c[0], c[1]+sy*g, c[0], c[1]+sy*(g+l))
	}
	fmt.Fprintf(buf, "Q\n")
}

// retângulos das duas metades da folha A4 deitada
func metades(modo string, margem float64) [2][4]float64 {
	m := margem * ptPMM
	meio := a4L / 2
	if modo == "livreto" {
		// na dobra não tem margem: as duas páginas se encostam
		return [2][4]float64{{m, m, meio - m, a4A - 2*m}, {meio, m, meio - m, a4A - 2*m}}
	}
	return [2][4]float64{{m, m, meio - 2*m, a4A - 2*m}, {meio + m, m, meio - 2*m, a4A - 2*m}}
}

// área segura de uma metade: encolhe só nas bordas de fora da folha (a impressora não alcança)
func areaSegura(c [4]float64, j int, op opcoesA5) [4]float64 {
	s := op.Seguro * ptPMM
	if s <= 0 {
		return c
	}
	x0, y0, x1, y1 := c[0], c[1], c[0]+c[2], c[1]+c[3]
	if y0 < s {
		y0 = s
	}
	if y1 > a4A-s {
		y1 = a4A - s
	}
	if j == 0 && x0 < s {
		x0 = s
	}
	if j == 1 && x1 > a4L-s {
		x1 = a4L - s
	}
	return [4]float64{x0, y0, x1 - x0, y1 - y0}
}

// ExtGState do reforço de cor: desenha de novo por cima, em "Multiply", com transparência
func gsReforco(ctx *model.Context, reforco float64) (types.IndirectRef, error) {
	if reforco > 1 {
		reforco = 1
	}
	ir, err := ctx.IndRefForNewObject(types.Dict(map[string]types.Object{
		"Type": types.Name("ExtGState"),
		"BM":   types.Name("Multiply"),
		"ca":   types.Float(reforco),
		"CA":   types.Float(reforco),
	}))
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ir, nil
}

// ---------- escrever o PDF novo (páginas montadas) ----------
type escritor struct {
	ctx       *model.Context
	paginas   types.Dict
	paginasIR *types.IndirectRef
	n         int
	gsR       types.IndirectRef
	temGS     bool
	gsExtra   types.Dict // estados gráficos a mais (folha de teste de cor)
}

func novoEscritor(ctx *model.Context, reforco float64) (*escritor, error) {
	e := &escritor{ctx: ctx}
	e.paginas = types.Dict(map[string]types.Object{"Type": types.Name("Pages"), "Count": types.Integer(0)})
	ir, err := ctx.IndRefForNewObject(e.paginas)
	if err != nil {
		return nil, err
	}
	e.paginasIR = ir
	if reforco > 0 {
		if e.gsR, err = gsReforco(ctx, reforco); err != nil {
			return nil, err
		}
		e.temGS = true
	}
	return e, nil
}

func (e *escritor) pagina(pw, ph float64, conteudo []byte, xo types.Dict, fontes bool) error {
	rd := types.Dict(map[string]types.Object{"XObject": xo})
	if e.temGS || len(e.gsExtra) > 0 {
		gd := types.Dict(map[string]types.Object{})
		if e.temGS {
			gd["GSr"] = e.gsR
		}
		for k, v := range e.gsExtra {
			gd[k] = v
		}
		rd["ExtGState"] = gd
	}
	if fontes {
		rd["Font"] = fontesColofao()
	}
	resIR, err := e.ctx.IndRefForNewObject(rd)
	if err != nil {
		return err
	}
	sd, _ := e.ctx.NewStreamDictForBuf(conteudo)
	if err := sd.Encode(); err != nil {
		return err
	}
	cont, err := e.ctx.IndRefForNewObject(*sd)
	if err != nil {
		return err
	}
	pIR, err := e.ctx.IndRefForNewObject(types.Dict(map[string]types.Object{
		"Type": types.Name("Page"), "Parent": *e.paginasIR,
		"MediaBox": types.RectForDim(pw, ph).Array(), "Resources": *resIR, "Contents": *cont,
	}))
	if err != nil {
		return err
	}
	e.n++
	return model.AppendPageTree(pIR, 1, e.paginas)
}

func (e *escritor) gravar(saida string) error {
	raiz, err := e.ctx.Catalog()
	if err != nil {
		return err
	}
	raiz.Update("Pages", *e.paginasIR)
	e.ctx.PageCount = e.n
	// tira coisas que apontam para as páginas antigas
	for _, k := range []string{"Outlines", "PageLabels", "StructTreeRoot", "MarkInfo", "OpenAction", "Names", "Dests", "AcroForm"} {
		raiz.Delete(k)
	}
	tmp := saida + ".tmp"
	if err := pdfapi.WriteContextFile(e.ctx, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, saida)
}

func lerPDF(arq string) (*model.Context, error) {
	ctx, err := pdfapi.ReadContextFile(arq)
	if err != nil {
		return nil, err
	}
	if err := ctx.EnsurePageCount(); err != nil {
		return nil, err
	}
	return ctx, nil
}

// ---------- miolo A5 (e capa A5) lado a lado em A4 deitada ----------
func montarA5(entrada, saida string, lados [][2]int, op opcoesA5, capa bool) (int, error) {
	ctx, err := lerPDF(entrada)
	if err != nil {
		return 0, err
	}
	mt := novoMontador(ctx)
	if !capa && op.Aparar > 0 {
		mt.aparar = op.Aparar * ptPMM
	}
	caixas := metades(op.Modo, op.Margem)
	es, err := novoEscritor(ctx, op.Reforco)
	if err != nil {
		return 0, err
	}
	ref := op.Reforco > 0
	for _, lado := range lados {
		var buf bytes.Buffer
		xo := types.NewDict()
		fontes := false
		// capa de uma página só deitada (capa inteira): ocupa a folha toda
		if capa && lado[1] == -1 {
			m := op.Margem * ptPMM
			if err := mt.colocar(&buf, xo, lado[0], m, m, a4L-2*m, a4A-2*m, ref); err != nil {
				return 0, err
			}
			if err := es.pagina(a4L, a4A, buf.Bytes(), xo, false); err != nil {
				return 0, err
			}
			continue
		}
		for j, pag := range lado {
			c := caixas[j]
			if pag == pagColofao {
				desenharColofao(&buf, c, op)
				fontes = true
				continue
			}
			if pag < 1 || pag > ctx.PageCount {
				continue
			}
			switch {
			case capa:
				err = mt.colocar(&buf, xo, pag, c[0], c[1], c[2], c[3], ref)
			case len(op.Conteudo) > 0:
				var cont []float64
				if pag-1 < len(op.Conteudo) {
					cont = op.Conteudo[pag-1]
				}
				err = mt.colocarAuto(&buf, xo, pag, c, areaSegura(c, j, op), cont, ref)
			case op.Caber:
				s := areaSegura(c, j, op)
				err = mt.colocarMetade(&buf, xo, pag, s[0], s[1], s[2], s[3], ref)
			default:
				err = mt.colocar(&buf, xo, pag, c[0], c[1], c[2], c[3], ref)
			}
			if err != nil {
				return 0, err
			}
			if op.Marcas && op.Margem >= 3 {
				marcaCanto(&buf, c[0], c[1], c[2], c[3])
			}
		}
		if err := es.pagina(a4L, a4A, buf.Bytes(), xo, fontes); err != nil {
			return 0, err
		}
	}
	return len(lados), es.gravar(saida)
}

// juntar vários PDFs num só (para montar)
func juntar(arquivos []string, saida string) (string, func(), error) {
	if len(arquivos) == 1 {
		return arquivos[0], func() {}, nil
	}
	tmp := saida + ".juntar.pdf"
	if err := pdfapi.MergeCreateFile(arquivos, tmp, false, nil); err != nil {
		return "", func() {}, err
	}
	return tmp, func() { os.Remove(tmp) }, nil
}

func paginasDe(arq string) int {
	if inf, err := lerInfoPDFCache(arq); err == nil && inf.Paginas > 0 {
		return inf.Paginas
	}
	if ctx, err := lerPDF(arq); err == nil {
		return ctx.PageCount
	}
	return 0
}

// páginas da frente e de trás da capa (no PDF juntado): 2 arquivos = 1ª de cada; 1 arquivo com
// 2+ páginas = 1ª (frente) e última (trás); 1 página = só a frente
func paginasCapa(usar []string) (frente, tras int, deitada bool, entrada string, limpar func(), err error) {
	limpar = func() {}
	if len(usar) >= 2 {
		n1 := paginasDe(usar[0])
		if n1 < 1 {
			n1 = 1
		}
		return 1, n1 + 1, false, "", limpar, nil
	}
	n := paginasDe(usar[0])
	if n >= 2 {
		return 1, n, false, usar[0], limpar, nil
	}
	if inf, e := lerInfoPDFCache(usar[0]); e == nil && inf.Largura > inf.Altura {
		deitada = true
	}
	return 1, 0, deitada, usar[0], limpar, nil
}

// capa A5: frente e trás lado a lado numa A4 deitada
func montarCapaA5(arquivos []string, saida string, op opcoesA5) error {
	var usar []string
	for _, a := range arquivos {
		if a != "" {
			usar = append(usar, a)
		}
	}
	if len(usar) == 0 {
		return fmt.Errorf("sem arquivo de capa")
	}
	frente, tras, deitada, entrada, _, _ := paginasCapa(usar)
	if entrada == "" {
		e, limpar, err := juntar(usar[:2], saida)
		if err != nil {
			return err
		}
		defer limpar()
		entrada = e
	}
	var lado [2]int
	switch {
	case deitada:
		lado = [2]int{frente, -1}
	case op.Modo == "livreto":
		// livreto: a de trás fica à esquerda e a da frente à direita (dobra no meio)
		lado = [2]int{tras, frente}
		if len(usar) >= 2 {
			// a ordem dos arquivos já vem [trás, frente] para o livreto
			lado = [2]int{frente, tras}
		}
	default:
		lado = [2]int{frente, tras}
	}
	_, err := montarA5(entrada, saida, [][2]int{lado}, op, true)
	return err
}

// capa da frente OU de trás sozinha numa folha A5 (mesma escala da capa em A4)
func montarCapaLado(arquivos []string, saida string, op opcoesA5, tras bool) error {
	var usar []string
	for _, a := range arquivos {
		if a != "" {
			usar = append(usar, a)
		}
	}
	if len(usar) == 0 {
		return fmt.Errorf("sem arquivo de capa")
	}
	frente, pTras, _, entrada, _, _ := paginasCapa(usar)
	if entrada == "" {
		e, limpar, err := juntar(usar[:2], saida)
		if err != nil {
			return err
		}
		defer limpar()
		entrada = e
	}
	pag := frente
	if tras {
		pag = pTras
	}
	if pag < 1 {
		return fmt.Errorf("este livro não tem a capa de trás")
	}
	ctx, err := lerPDF(entrada)
	if err != nil {
		return err
	}
	mt := novoMontador(ctx)
	es, err := novoEscritor(ctx, op.Reforco)
	if err != nil {
		return err
	}
	// mesma caixa da metade da folha A4 (com a margem de corte), numa página A5
	c := metades("cortar", op.Margem)[0]
	var buf bytes.Buffer
	xo := types.NewDict()
	if err := mt.colocar(&buf, xo, pag, c[0], c[1], c[2], c[3], op.Reforco > 0); err != nil {
		return err
	}
	if err := es.pagina(a5L, a5A, buf.Bytes(), xo, false); err != nil {
		return err
	}
	return es.gravar(saida)
}

// capa Carta no tamanho real (100%) numa página A4: os 3 mm que passam ficam de fora
func montarTamanhoReal(entrada, saida string, pagina int, op opcoesA5) error {
	ctx, err := lerPDF(entrada)
	if err != nil {
		return err
	}
	mt := novoMontador(ctx)
	es, err := novoEscritor(ctx, op.Reforco)
	if err != nil {
		return err
	}
	var pags []int
	if pagina > 0 {
		pags = []int{pagina}
	} else {
		for i := 1; i <= ctx.PageCount; i++ {
			pags = append(pags, i)
		}
	}
	for _, pg := range pags {
		ir, cx, err := mt.forma(pg)
		if err != nil {
			return err
		}
		sw, sh := cx.Width(), cx.Height()
		pw, ph := a4A, a4L
		if sw > sh {
			pw, ph = a4L, a4A
		}
		var buf bytes.Buffer
		xo := types.NewDict()
		nome := fmt.Sprintf("P%d", pg)
		xo.Insert(nome, ir)
		desenharForma(&buf, nome, 1, (pw-sw)/2, (ph-sh)/2, &[4]float64{0, 0, pw, ph}, op.Reforco > 0)
		if err := es.pagina(pw, ph, buf.Bytes(), xo, false); err != nil {
			return err
		}
	}
	return es.gravar(saida)
}

// cópia do PDF (ou de uma página só) com o reforço de cor
func montarReforcada(entrada, saida string, pagina int, op opcoesA5) error {
	ctx, err := lerPDF(entrada)
	if err != nil {
		return err
	}
	mt := novoMontador(ctx)
	es, err := novoEscritor(ctx, op.Reforco)
	if err != nil {
		return err
	}
	var pags []int
	if pagina > 0 {
		if pagina > ctx.PageCount {
			return fmt.Errorf("o PDF tem só %d páginas", ctx.PageCount)
		}
		pags = []int{pagina}
	} else {
		for i := 1; i <= ctx.PageCount; i++ {
			pags = append(pags, i)
		}
	}
	for _, pg := range pags {
		ir, cx, err := mt.forma(pg)
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		xo := types.NewDict()
		nome := fmt.Sprintf("P%d", pg)
		xo.Insert(nome, ir)
		desenharForma(&buf, nome, 1, 0, 0, nil, op.Reforco > 0)
		if err := es.pagina(cx.Width(), cx.Height(), buf.Bytes(), xo, false); err != nil {
			return err
		}
	}
	return es.gravar(saida)
}

// PDF com 2 páginas por folha deitada: separa em páginas soltas, na ordem de leitura.
// livreto = as folhas estão na ordem de livreto (ex.: 8,1 | 2,7 | ...); seq = 1,2 | 3,4 | ...
func montarDividido(entrada, saida string, livreto bool) (int, error) {
	ctx, err := lerPDF(entrada)
	if err != nil {
		return 0, err
	}
	n := ctx.PageCount
	type metade struct {
		folha int
		dir   bool
	}
	total := 2 * n
	onde := make([]metade, total+1)
	if livreto {
		N := (total + 3) / 4 * 4
		ord := ordemLivreto(N)
		for i := 0; i < n && i < len(ord); i++ {
			if p := ord[i][0]; p >= 1 && p <= total {
				onde[p] = metade{i + 1, false}
			}
			if p := ord[i][1]; p >= 1 && p <= total {
				onde[p] = metade{i + 1, true}
			}
		}
	} else {
		for i := 0; i < n; i++ {
			onde[2*i+1] = metade{i + 1, false}
			onde[2*i+2] = metade{i + 1, true}
		}
	}
	mt := novoMontador(ctx)
	es, err := novoEscritor(ctx, 0)
	if err != nil {
		return 0, err
	}
	for p := 1; p <= total; p++ {
		m := onde[p]
		if m.folha == 0 {
			continue
		}
		ir, cx, err := mt.forma(m.folha)
		if err != nil {
			return 0, err
		}
		w, h := cx.Width()/2, cx.Height()
		var buf bytes.Buffer
		xo := types.NewDict()
		nome := fmt.Sprintf("P%d", m.folha)
		xo.Insert(nome, ir)
		dx := 0.0
		if m.dir {
			dx = -w
		}
		desenharForma(&buf, nome, 1, dx, 0, &[4]float64{0, 0, w, h}, false)
		if err := es.pagina(w, h, buf.Bytes(), xo, false); err != nil {
			return 0, err
		}
	}
	return es.n, es.gravar(saida)
}

// nome do arquivo gerado, com as opções (para não refazer à toa)
func nomeMontado(base string, op opcoesA5) string {
	partes := []string{base, op.Modo, fmt.Sprintf("margem %gmm", op.Margem)}
	if op.Inverso {
		partes = append(partes, "de tras para frente")
	}
	if op.Marcas {
		partes = append(partes, "marcas")
	}
	if !op.Caber && base == "Miolo A5" {
		partes = append(partes, "pagina inteira")
	}
	if op.Aparar > 0 {
		partes = append(partes, fmt.Sprintf("aparar %gmm", op.Aparar))
	}
	if op.Seguro > 0 {
		partes = append(partes, fmt.Sprintf("area imprimivel %gmm", op.Seguro))
	}
	if len(op.Conteudo) > 0 {
		b, _ := json.Marshal(op.Conteudo)
		partes = append(partes, fmt.Sprintf("auto %08x", crc32.ChecksumIEEE(b)))
	}
	if op.Reforco > 0 {
		partes = append(partes, fmt.Sprintf("cor+%d", int(math.Round(op.Reforco*100))))
	}
	if len(op.Colofao) > 0 {
		partes = append(partes, fmt.Sprintf("fim %08x", crc32.ChecksumIEEE([]byte(strings.Join(op.Colofao, "\n")+fmt.Sprint(op.ColBorda)))))
	}
	return strings.Join(partes, " - ") + ".pdf"
}

// chave curta das origens (nome + data), para o nome dos arquivos gerados
func chaveOrigens(origens []string, extra string) uint32 {
	var b strings.Builder
	for _, o := range origens {
		b.WriteString(filepath.Base(o))
		if st, err := os.Stat(o); err == nil {
			b.WriteString(st.ModTime().String())
		}
		b.WriteString("|")
	}
	b.WriteString(extra)
	return crc32.ChecksumIEEE([]byte(b.String()))
}

func nomeCurto(arq string) string {
	n := strings.TrimSuffix(filepath.Base(arq), filepath.Ext(arq))
	if r := []rune(n); len(r) > 60 {
		n = string(r[:60])
	}
	return n
}

// já existe e é mais novo que as origens?
func jaPronto(saida string, origens []string) bool {
	st, err := os.Stat(saida)
	if err != nil || st.Size() == 0 {
		return false
	}
	for _, o := range origens {
		if so, err := os.Stat(o); err == nil && so.ModTime().After(st.ModTime()) {
			return false
		}
	}
	return true
}

// gera (se ainda não existir ou se o original mudou) e devolve o caminho
func prepararA5(pastaLivro, tipo string, origens []string, op opcoesA5, pagina int) (string, error) {
	pasta := filepath.Join(pastaLivro, "Impressao A5")
	if err := os.MkdirAll(pasta, 0o755); err != nil {
		return "", err
	}
	if len(origens) == 0 || origens[0] == "" {
		return "", fmt.Errorf("sem miolo")
	}
	ref := fmt.Sprintf("cor %.2f", op.Reforco)
	switch tipo {
	case "dividir", "dividirseq":
		rot := "livreto"
		if tipo == "dividirseq" {
			rot = "seq"
		}
		saida := filepath.Join(pasta, fmt.Sprintf("Paginas separadas (%s) %s.pdf", rot, nomeCurto(origens[0])))
		if jaPronto(saida, origens[:1]) {
			return saida, nil
		}
		_, err := montarDividido(origens[0], saida, tipo == "dividir")
		return saida, err
	case "semcapa":
		saida := filepath.Join(pasta, "Miolo sem capa "+nomeCurto(origens[0])+".pdf")
		if jaPronto(saida, origens[:1]) {
			return saida, nil
		}
		n := paginasDe(origens[0])
		if n < 3 {
			return "", fmt.Errorf("o PDF tem poucas páginas")
		}
		tmp := saida + ".tmp.pdf"
		if err := pdfapi.TrimFile(origens[0], tmp, []string{fmt.Sprintf("2-%d", n-1)}, nil); err != nil {
			os.Remove(tmp)
			return "", err
		}
		return saida, os.Rename(tmp, saida)
	case "testecor":
		saida := filepath.Join(pasta, fmt.Sprintf("Teste de cor %s %08x.pdf", nomeCurto(origens[0]), chaveOrigens(origens[:1], fmt.Sprint(pagina)+"v1")))
		if jaPronto(saida, origens[:1]) {
			return saida, nil
		}
		return saida, montarTesteCor(origens[0], saida, pagina)
	case "folheto":
		saida := filepath.Join(pasta, fmt.Sprintf("Folheto A4 %08x.pdf", chaveOrigens(origens, strings.Join(op.Colofao, "\n")+ref)))
		if jaPronto(saida, origens) {
			return saida, nil
		}
		return saida, montarFolheto(origens, saida, op)
	case "capareal":
		saida := filepath.Join(pasta, fmt.Sprintf("Capa A4 tamanho real %08x.pdf", chaveOrigens(origens[:1], fmt.Sprint(pagina)+ref)))
		if jaPronto(saida, origens[:1]) {
			return saida, nil
		}
		return saida, montarTamanhoReal(origens[0], saida, pagina, op)
	case "capaorig", "cor":
		base := "Capa"
		if tipo == "cor" {
			base = "Miolo"
		}
		saida := filepath.Join(pasta, fmt.Sprintf("%s cor reforcada %s %08x.pdf", base, nomeCurto(origens[0]), chaveOrigens(origens[:1], fmt.Sprint(pagina)+ref)))
		if jaPronto(saida, origens[:1]) {
			return saida, nil
		}
		return saida, montarReforcada(origens[0], saida, pagina, op)
	case "capafrente", "capatras":
		lado := "frente"
		if tipo == "capatras" {
			lado = "tras"
		}
		saida := filepath.Join(pasta, fmt.Sprintf("Capa A5 %s (folha A5) %08x.pdf", lado, chaveOrigens(origens, fmt.Sprintf("%g|%s", op.Margem, ref))))
		if jaPronto(saida, origens) {
			return saida, nil
		}
		return saida, montarCapaLado(origens, saida, op, tipo == "capatras")
	case "capa":
		saida := filepath.Join(pasta, nomeMontado(fmt.Sprintf("Capa A5 %08x", chaveOrigens(origens, "")), op))
		if jaPronto(saida, origens) {
			return saida, nil
		}
		return saida, montarCapaA5(origens, saida, op)
	case "miolo":
		saida := filepath.Join(pasta, nomeMontado("Miolo A5", op))
		if jaPronto(saida, origens[:1]) {
			return saida, nil
		}
		n := paginasDe(origens[0])
		if n < 1 {
			return "", fmt.Errorf("não consegui ler o miolo")
		}
		var lados [][2]int
		if len(op.Colofao) > 0 {
			lados = ordemComColofao(n, op.Modo)
		} else if op.Modo == "livreto" {
			lados = ordemLivreto(n)
		} else {
			lados = ordemCortar(n)
		}
		if op.Inverso {
			lados = inverterFolhas(lados)
		}
		_, err := montarA5(origens[0], saida, lados, op, false)
		return saida, err
	}
	return "", fmt.Errorf("tipo inválido")
}

// ---------- /api/preparar ----------
func apiPreparar(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Pasta    string      `json:"pasta"`
		Tipo     string      `json:"tipo"`
		Modo     string      `json:"modo"`
		Margem   float64     `json:"margem"`
		Inverso  bool        `json:"inverso"`
		Marcas   bool        `json:"marcas"`
		Caber    bool        `json:"caber"`
		Aparar   float64     `json:"aparar"`
		Seguro   float64     `json:"seguro"`
		Conteudo [][]float64 `json:"conteudo"`
		Reforco  float64     `json:"reforco"`
		Colofao  []string    `json:"colofao"`
		ColBorda bool        `json:"colofaoBorda"`
		Pagina   int         `json:"pagina"`
		Origens  []string    `json:"origens"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&p); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	tipos := map[string]bool{"miolo": true, "capa": true, "capafrente": true, "capatras": true, "capaorig": true, "capareal": true,
		"cor": true, "dividir": true, "dividirseq": true, "semcapa": true, "folheto": true, "testecor": true}
	if !tipos[p.Tipo] || (p.Modo != "livreto" && p.Modo != "cortar") || p.Margem < 0 || p.Margem > 20 ||
		len(p.Origens) == 0 || (len(p.Origens) > 2 && p.Tipo != "folheto") || len(p.Origens) > 6 ||
		p.Aparar < 0 || p.Aparar > 40 || p.Seguro < 0 || p.Seguro > 10 || p.Reforco < 0 || p.Reforco > 1 || p.Pagina < 0 {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	pasta, ok := dentroDaRaiz(p.Pasta)
	if !ok {
		http.Error(w, "pasta inválida", http.StatusBadRequest)
		return
	}
	var origens []string
	for _, o := range p.Origens {
		a, ok := dentroDaRaiz(o)
		if !ok || !strings.HasSuffix(strings.ToLower(a), ".pdf") || !existe(a) {
			http.Error(w, "arquivo inválido", http.StatusBadRequest)
			return
		}
		origens = append(origens, a)
	}
	if len(p.Conteudo) > 3000 {
		p.Conteudo = nil
	}
	op := opcoesA5{Modo: p.Modo, Margem: p.Margem, Inverso: p.Inverso, Marcas: p.Marcas, Caber: p.Caber,
		Aparar: p.Aparar, Seguro: p.Seguro, Conteudo: p.Conteudo, Reforco: 0, // nunca mexe na cor: quem cuida é a impressora
		Colofao: colofaoDoPedido(p.Tipo, p.Colofao), ColBorda: p.ColBorda}
	if p.Tipo != "miolo" {
		op.Inverso, op.Caber, op.Aparar, op.Seguro, op.Conteudo = false, false, 0, 0, nil
	}
	muArquivos.Lock()
	saida, err := prepararA5(pasta, p.Tipo, origens, op, p.Pagina)
	muArquivos.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	a := arquivoLivro{Nome: filepath.Base(saida), Caminho: saida, Papel: "a5" + p.Tipo}
	if st, err := os.Stat(saida); err == nil {
		a.MB = float64(st.Size()*10/1048576) / 10
	}
	if inf, err := lerInfoPDF(saida); err == nil {
		a.Paginas = inf.Paginas
		a.LarguraMM, a.AlturaMM = inf.LarguraMM(), inf.AlturaMM()
		a.Tamanho, a.Sumatra = nomeDoTamanho(inf.Largura, inf.Altura)
		a.Paisagem = inf.Largura > inf.Altura
	}
	responderJSON(w, a)
}
