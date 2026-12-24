// Leitura simples de PDF: número de páginas e tamanho da página.
// Não precisa de programa nenhum instalado.
package main

import (
	"bytes"
	"compress/zlib"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"
)

type infoPDF struct {
	Paginas         int
	Largura, Altura float64 // em pontos (1/72 pol), já com a rotação aplicada
}

func (i infoPDF) LarguraMM() float64 { return math.Round(i.Largura * 25.4 / 72) }
func (i infoPDF) AlturaMM() float64  { return math.Round(i.Altura * 25.4 / 72) }

var (
	reDictStream = regexp.MustCompile(`(?s)<<(.{0,1000}?)>>\s*stream\r?\n`)
	reObjStm     = regexp.MustCompile(`/Type\s*/ObjStm`)
	reFlate      = regexp.MustCompile(`/FlateDecode`)
	rePagesTipo  = regexp.MustCompile(`/Type\s*/Pages\b`)
	rePageTipo   = regexp.MustCompile(`/Type\s*/Page[^s\w]`)
	reCount      = regexp.MustCompile(`/Count\s+(\d+)`)
	reMediaBox   = regexp.MustCompile(`/MediaBox\s*\[\s*(-?[\d.]+)\s+(-?[\d.]+)\s+(-?[\d.]+)\s+(-?[\d.]+)\s*\]`)
	reRotate     = regexp.MustCompile(`/Rotate\s+(-?\d+)`)
)

// junta o arquivo com o conteúdo descompactado dos "object streams"
// (PDFs modernos guardam a lista de páginas dentro deles)
func textoPDF(b []byte) []byte {
	saida := append([]byte(nil), b...)
	for _, m := range reDictStream.FindAllSubmatchIndex(b, -1) {
		dict := b[m[2]:m[3]]
		if !reObjStm.Match(dict) || !reFlate.Match(dict) {
			continue
		}
		ini := m[1]
		fim := bytes.Index(b[ini:], []byte("endstream"))
		if fim < 0 {
			continue
		}
		zr, err := zlib.NewReader(bytes.NewReader(b[ini : ini+fim]))
		if err != nil {
			continue
		}
		dados, _ := io.ReadAll(io.LimitReader(zr, 64<<20))
		zr.Close()
		saida = append(saida, '\n')
		saida = append(saida, dados...)
	}
	return saida
}

func lerInfoPDF(caminho string) (infoPDF, error) {
	var inf infoPDF
	b, err := os.ReadFile(caminho)
	if err != nil {
		return inf, err
	}
	t := textoPDF(b)

	// páginas: o maior /Count de um objeto /Type /Pages (a raiz da árvore)
	for _, loc := range rePagesTipo.FindAllIndex(t, -1) {
		a, z := loc[0]-700, loc[1]+700
		if a < 0 {
			a = 0
		}
		if z > len(t) {
			z = len(t)
		}
		for _, c := range reCount.FindAllSubmatch(t[a:z], -1) {
			if n, err := strconv.Atoi(string(c[1])); err == nil && n > inf.Paginas && n < 100000 {
				inf.Paginas = n
			}
		}
	}
	if inf.Paginas == 0 {
		inf.Paginas = len(rePageTipo.FindAllIndex(t, -1))
	}

	// tamanho: o /MediaBox que mais aparece
	conta := map[[2]int]int{}
	melhor, maior := [2]int{}, 0
	for _, loc := range reMediaBox.FindAllSubmatchIndex(t, -1) {
		x1, _ := strconv.ParseFloat(string(t[loc[2]:loc[3]]), 64)
		y1, _ := strconv.ParseFloat(string(t[loc[4]:loc[5]]), 64)
		x2, _ := strconv.ParseFloat(string(t[loc[6]:loc[7]]), 64)
		y2, _ := strconv.ParseFloat(string(t[loc[8]:loc[9]]), 64)
		w, h := math.Abs(x2-x1), math.Abs(y2-y1)
		// rotação da página (procura perto do MediaBox, dentro do mesmo objeto)
		a, z := loc[0]-400, loc[1]+400
		if a < 0 {
			a = 0
		}
		if z > len(t) {
			z = len(t)
		}
		if r := reRotate.FindSubmatch(t[a:z]); r != nil {
			if g, _ := strconv.Atoi(string(r[1])); ((g%360)+360)%360 == 90 || ((g%360)+360)%360 == 270 {
				w, h = h, w
			}
		}
		k := [2]int{int(math.Round(w)), int(math.Round(h))}
		conta[k]++
		if conta[k] > maior {
			maior, melhor = conta[k], k
		}
	}
	inf.Largura, inf.Altura = float64(melhor[0]), float64(melhor[1])
	return inf, nil
}

type tamanhoPapel struct {
	Nome, Sumatra string
	L, A          float64 // pontos, em pé
}

var tamanhos = []tamanhoPapel{
	{"A4", "A4", 595, 842},
	{"Carta", "letter", 612, 792},
	{"Ofício (Legal)", "legal", 612, 1008},
	{"Meia carta", "statement", 396, 612},
	{"Tabloide", "tabloid", 792, 1224},
	{"A3", "A3", 842, 1191},
	{"A5", "A5", 420, 595},
}

// nome do tamanho da página (ex.: "Carta deitada") e o papel equivalente do SumatraPDF
func nomeDoTamanho(w, h float64) (string, string) {
	if w <= 0 || h <= 0 {
		return "desconhecido", ""
	}
	l, a := math.Min(w, h), math.Max(w, h)
	for _, t := range tamanhos {
		if math.Abs(l-t.L) <= 10 && math.Abs(a-t.A) <= 10 {
			n := t.Nome
			if w > h {
				n += " deitada"
			}
			return n, t.Sumatra
		}
	}
	return strconv.Itoa(int(math.Round(w*25.4/72))) + " × " + strconv.Itoa(int(math.Round(h*25.4/72))) + " mm", ""
}

var (
	muCachePDF sync.Mutex
	cachePDF   = map[string]struct {
		mod time.Time
		inf infoPDF
	}{}
)

func lerInfoPDFCache(c string) (infoPDF, error) {
	st, err := os.Stat(c)
	if err != nil {
		return infoPDF{}, err
	}
	muCachePDF.Lock()
	if v, ok := cachePDF[c]; ok && v.mod.Equal(st.ModTime()) {
		muCachePDF.Unlock()
		return v.inf, nil
	}
	muCachePDF.Unlock()
	inf, err := lerInfoPDF(c)
	if err != nil {
		return inf, err
	}
	muCachePDF.Lock()
	cachePDF[c] = struct {
		mod time.Time
		inf infoPDF
	}{st.ModTime(), inf}
	muCachePDF.Unlock()
	return inf, nil
}
