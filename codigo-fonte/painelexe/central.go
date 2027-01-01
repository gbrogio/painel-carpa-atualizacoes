//go:build windows

// Central de Estudos: escolher o que baixar, ver o que já foi baixado e
// imprimir (capa no papel fotográfico + miolo) com as configurações certas.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
)

const tituloCentral = "Central de Estudos"

var muArquivos sync.Mutex

// ---------- utilidades ----------
func lerJSON(arq string, v any) error {
	b, err := os.ReadFile(arq)
	if err != nil {
		return err
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	return json.Unmarshal(b, v)
}

func gravarJSON(arq string, v any, bom bool) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if bom {
		b = append([]byte{0xEF, 0xBB, 0xBF}, b...)
	}
	tmp := arq + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, arq)
}

func responderJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func existe(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Raiz dos estudos: ...\Imprenta LGCCC (todo arquivo aberto/impresso tem que estar aqui dentro)
func raizEstudos() string {
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return ""
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var c struct{ PastaDestino string }
	if json.Unmarshal(b, &c) != nil || c.PastaDestino == "" {
		return ""
	}
	return filepath.Join(c.PastaDestino, "Imprenta LGCCC")
}

func dentroDaRaiz(p string) (string, bool) {
	raiz := raizEstudos()
	if raiz == "" || p == "" {
		return "", false
	}
	abs, err := filepath.Abs(filepath.Clean(p))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(raiz, abs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", false
	}
	return abs, true
}

// tem algum PDF na pasta (até 2 níveis)?
func temPDF(pasta string) bool {
	ents, err := os.ReadDir(pasta)
	if err != nil {
		return false
	}
	for _, e := range ents {
		n := strings.ToLower(e.Name())
		if !e.IsDir() && strings.HasSuffix(n, ".pdf") {
			return true
		}
	}
	for _, e := range ents {
		if e.IsDir() {
			if sub, err := os.ReadDir(filepath.Join(pasta, e.Name())); err == nil {
				for _, s := range sub {
					if !s.IsDir() && strings.HasSuffix(strings.ToLower(s.Name()), ".pdf") {
						return true
					}
				}
			}
		}
	}
	return false
}

// ---------- catálogo, registro e fila ----------
type itemCatalogo struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Lang      string `json:"lang"`
	Secao     string `json:"secao"`
	SecaoNome string `json:"secaoNome"`
	Titulo    string `json:"titulo"`
	Imagem    string `json:"imagem"`
	Desde     string `json:"desde"`
	Pasta     string `json:"pasta"`
	Estado    string `json:"estado"` // baixado | incompleto | semArquivos | ""
	EmFila    bool   `json:"emFila"`
	Quando    string `json:"quando,omitempty"`
}

type arquivoRegistro struct {
	Grupo    string `json:"grupo"`
	Texto    string `json:"texto"`
	Arquivo  string `json:"arquivo"`
	Original string `json:"original"`
}

type registro struct {
	URL      string            `json:"url"`
	Lang     string            `json:"lang"`
	Secao    string            `json:"secao"`
	Titulo   string            `json:"titulo"`
	Pasta    string            `json:"pasta"`
	OK       bool              `json:"ok"`
	Quando   string            `json:"quando"`
	Arquivos []arquivoRegistro `json:"arquivos"`
}

type itemFila struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Lang   string `json:"lang"`
	Secao  string `json:"secao"`
	Titulo string `json:"titulo"`
}

func lerRegistro() map[string]registro {
	reg := map[string]registro{}
	if raiz := raizEstudos(); raiz != "" {
		_ = lerJSON(filepath.Join(raiz, "baixados.json"), &reg)
	}
	return reg
}

func lerFila() []itemFila {
	var f struct {
		Itens []itemFila `json:"itens"`
	}
	_ = lerJSON(filepath.Join(dir, "fila.json"), &f)
	return f.Itens
}

func gravarFila(itens []itemFila) error {
	if itens == nil {
		itens = []itemFila{}
	}
	return gravarJSON(filepath.Join(dir, "fila.json"), map[string]any{"itens": itens}, false)
}

type progresso struct {
	Rodando bool   `json:"rodando"`
	Etapa   string `json:"etapa"`
	Feitos  int    `json:"feitos"`
	Total   int    `json:"total"`
	Atual   string `json:"atual"`
	Quando  string `json:"quando"`
}

func lerProgresso() progresso {
	var p progresso
	_ = lerJSON(filepath.Join(dir, "progresso.json"), &p)
	if p.Rodando {
		t, err := time.ParseInLocation("2006-01-02T15:04:05", p.Quando, time.Local)
		if err != nil || time.Since(t) > 10*time.Minute {
			p.Rodando = false // janela foi fechada no meio
		}
	}
	return p
}

func modoImprenta() string {
	var c struct{ ImprentaModo string }
	_ = lerJSON(filepath.Join(dir, "config.json"), &c)
	if c.ImprentaModo == "tudo" {
		return "tudo"
	}
	return "escolher"
}

func estadoDo(id, pastaCatalogo string, reg map[string]registro) (string, string, string) {
	if r, ok := reg[id]; ok {
		switch {
		case r.OK && r.Pasta == "":
			return "semArquivos", "", r.Quando
		case r.OK && existe(r.Pasta):
			return "baixado", r.Pasta, r.Quando
		case !r.OK && existe(r.Pasta):
			return "incompleto", r.Pasta, r.Quando
		}
	}
	// baixado antes de existir o registro (versões antigas do script)
	if pastaCatalogo != "" && temPDF(pastaCatalogo) {
		return "baixado", pastaCatalogo, ""
	}
	return "", "", ""
}

func catalogoCompleto() map[string]any {
	var cat struct {
		AtualizadoEm string         `json:"atualizadoEm"`
		Itens        []itemCatalogo `json:"itens"`
	}
	_ = lerJSON(filepath.Join(dir, "catalogo.json"), &cat)
	// Material de Apoio (lista própria, atualizada 1x por dia)
	var apoio struct {
		Itens []itemCatalogo `json:"itens"`
	}
	if lerJSON(filepath.Join(dir, "catalogo-apoio.json"), &apoio) == nil {
		ja := map[string]bool{}
		for _, it := range cat.Itens {
			ja[it.ID] = true
		}
		for _, it := range apoio.Itens {
			if !ja[it.ID] {
				cat.Itens = append(cat.Itens, it)
			}
		}
	}
	reg := lerRegistro()
	fila := map[string]bool{}
	for _, f := range lerFila() {
		fila[f.ID] = true
	}
	vistos := map[string]bool{}
	itens := make([]itemCatalogo, 0, len(cat.Itens))
	for _, it := range cat.Itens {
		vistos[it.ID] = true
		it.Estado, it.Pasta, it.Quando = estadoDo(it.ID, it.Pasta, reg)
		it.EmFila = fila[it.ID]
		itens = append(itens, it)
	}
	// baixados que não estão (mais) na lista do site
	for id, r := range reg {
		if vistos[id] || !r.OK || r.Pasta == "" || !existe(r.Pasta) {
			continue
		}
		itens = append(itens, itemCatalogo{ID: id, URL: r.URL, Lang: r.Lang, Secao: r.Secao, SecaoNome: r.Secao,
			Titulo: r.Titulo, Pasta: r.Pasta, Estado: "baixado", Quando: r.Quando})
	}
	return map[string]any{
		"atualizadoEm": cat.AtualizadoEm,
		"modo":         modoImprenta(),
		"progresso":    lerProgresso(),
		"temPasta":     raizEstudos() != "",
		"itens":        itens,
	}
}

var reID = regexp.MustCompile(`^(pt|es|apoio)/[A-Za-z0-9][A-Za-z0-9\-_./]{0,200}$`)

var ultimosRecusados int

func mexerNaFila(r *http.Request) error {
	var pedido struct {
		Acao  string     `json:"acao"`
		Itens []itemFila `json:"itens"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&pedido); err != nil {
		return err
	}
	muArquivos.Lock()
	defer muArquivos.Unlock()
	atual := lerFila()
	ids := map[string]int{}
	for i, f := range atual {
		ids[f.ID] = i
	}
	switch pedido.Acao {
	case "adicionar":
		ultimosRecusados = 0
		for _, it := range pedido.Itens {
			okURL := strings.HasPrefix(it.URL, "https://imprenta.carpa.com/") ||
				(strings.HasPrefix(it.ID, "apoio/") && strings.HasPrefix(it.URL, "https://carpa.com/"))
			if !reID.MatchString(it.ID) || strings.Contains(it.ID, "..") || !okURL {
				ultimosRecusados++
				continue
			}
			if _, ja := ids[it.ID]; ja {
				continue
			}
			if len(it.Titulo) > 300 {
				it.Titulo = it.Titulo[:300]
			}
			ids[it.ID] = len(atual)
			atual = append(atual, it)
		}
	case "remover":
		tirar := map[string]bool{}
		for _, it := range pedido.Itens {
			tirar[it.ID] = true
		}
		novo := atual[:0]
		for _, f := range atual {
			if !tirar[f.ID] {
				novo = append(novo, f)
			}
		}
		atual = novo
	case "limpar":
		atual = nil
	default:
		return fmt.Errorf("ação desconhecida")
	}
	return gravarFila(atual)
}

func scriptBaixar(visivel bool, args ...string) {
	a := append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-File", filepath.Join(dir, "Baixar-Imprenta.ps1")}, args...)
	if visivel {
		rodar(false, powershell(), a...)
		return
	}
	c := exec.Command(powershell(), a...)
	c.Dir = dir
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	_ = c.Start()
}

func gravarConfig(mudar func(cfg map[string]any)) error {
	muArquivos.Lock()
	defer muArquivos.Unlock()
	arq := filepath.Join(dir, "config.json")
	cfg := map[string]any{}
	_ = lerJSON(arq, &cfg)
	mudar(cfg)
	return gravarJSON(arq, cfg, true)
}

// ---------- livro: arquivos e o papel de cada um ----------
type arquivoLivro struct {
	Papel     string  `json:"papel"` // sencillo | booklet | capaTomo | capaFrente | capaVerso | carta | tabloide | outro
	Nome      string  `json:"nome"`
	Caminho   string  `json:"caminho"`
	Grupo     string  `json:"grupo"`
	Paginas   int     `json:"paginas"`
	LarguraMM float64 `json:"larguraMM"`
	AlturaMM  float64 `json:"alturaMM"`
	Tamanho   string  `json:"tamanho"`  // nome do tamanho (A4, Carta, Meia carta...)
	Sumatra   string  `json:"sumatra"`  // nome do papel para o SumatraPDF (A4, letter...)
	Paisagem  bool    `json:"paisagem"` // página deitada
	MB        float64 `json:"mb"`
}

func papelDoArquivo(nome string) string {
	n := strings.ToLower(strings.TrimSuffix(strings.ToLower(nome), ".pdf"))
	tem := func(p ...string) bool {
		for _, x := range p {
			if strings.Contains(n, x) {
				return true
			}
		}
		return false
	}
	atras := tem("back", "atras", "atrás", "verso", "reverso", "contra")
	switch {
	case tem("marcador", "marca-pagina", "marca pagina", "marcapagina", "marca-página", "separador", "bookmark"):
		if atras {
			return "marcVerso"
		}
		return "marcFrente"
	case tem("argolla", "argola", "anillad"):
		if tem("pegado", "inteira", "completa", "abierta", "aberta") {
			return "capaInteira"
		}
		if atras {
			return "capaVerso"
		}
		if tem("front", "frente", "portada", "capa") {
			return "capaFrente"
		}
		return "capaFrente"
	case tem("booklet") && tem("portada", "capa", "cover"):
		return "capaBooklet"
	case tem("portada", "capa_", "-capa", "capa ", " capa", "cover"):
		return "capaTomo"
	case tem("booklet"):
		return "booklet"
	case tem("sencillo", "simples"):
		return "sencillo"
	case tem("tabloide", "tabloid"):
		return "tabloide"
	case tem("-carta", "_carta", " carta") || strings.HasSuffix(n, "carta"):
		return "carta"
	}
	return "outro"
}

func infoLivro(id, pasta string) (map[string]any, error) {
	reg := lerRegistro()
	titulo := filepath.Base(pasta)
	var lista []arquivoLivro
	if r, ok := reg[id]; ok && r.Pasta != "" {
		pasta = r.Pasta
		titulo = r.Titulo
	}
	p, ok := dentroDaRaiz(pasta)
	if !ok || !existe(p) {
		return nil, fmt.Errorf("pasta não encontrada")
	}
	_ = filepath.WalkDir(p, func(c string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if rel, _ := filepath.Rel(p, c); strings.Count(rel, string(os.PathSeparator)) >= 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".pdf") {
			return nil
		}
		a := arquivoLivro{Nome: d.Name(), Caminho: c, Papel: papelDoArquivo(d.Name())}
		if rel, err := filepath.Rel(p, filepath.Dir(c)); err == nil && rel != "." {
			a.Grupo = rel
		}
		if st, err := os.Stat(c); err == nil {
			a.MB = float64(st.Size()*10/1048576) / 10
		}
		if inf, err := lerInfoPDFCache(c); err == nil {
			a.Paginas = inf.Paginas
			a.LarguraMM, a.AlturaMM = inf.LarguraMM(), inf.AlturaMM()
			a.Tamanho, a.Sumatra = nomeDoTamanho(inf.Largura, inf.Altura)
			a.Paisagem = inf.Largura > inf.Altura
		}
		lista = append(lista, a)
		return nil
	})
	return map[string]any{"id": id, "titulo": titulo, "pasta": p, "arquivos": lista}, nil
}

// ---------- impressoras ----------
var (
	muImp      sync.Mutex
	cacheImp   []map[string]any
	cacheImpEm time.Time
)

func impressoras() []map[string]any {
	muImp.Lock()
	defer muImp.Unlock()
	if cacheImp != nil && time.Since(cacheImpEm) < time.Minute {
		return cacheImp
	}
	cmd := exec.Command(powershell(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
		`[Console]::OutputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Drawing
@(Get-CimInstance Win32_Printer | ForEach-Object {
  $b = @(); try { $ps = New-Object System.Drawing.Printing.PrinterSettings; $ps.PrinterName = $_.Name; $b = @($ps.PaperSources | ForEach-Object { $_.SourceName }) } catch {}
  [pscustomobject]@{ Name = $_.Name; Default = [bool]$_.Default; Papeis = @($_.PrinterPaperNames); Bandejas = $b }
}) | ConvertTo-Json -Compress -Depth 3`)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.Output()
	lista := []map[string]any{}
	if err == nil {
		out = bytes.TrimSpace(bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF}))
		if len(out) > 0 && out[0] == '{' {
			out = append(append([]byte{'['}, out...), ']')
		}
		_ = json.Unmarshal(out, &lista)
	}
	cacheImp, cacheImpEm = lista, time.Now()
	return lista
}

// ---------- impressão com o SumatraPDF ----------
type pedidoImpressao struct {
	Arquivo    string `json:"arquivo"`
	Impressora string `json:"impressora"`
	Dialogo    bool   `json:"dialogo"`
	Duplex     string `json:"duplex"`  // long | short | simplex
	Escala     string `json:"escala"`  // noscale | fit | shrink
	Papel      string `json:"papel"`   // A4 | letter | legal | statement | tabloid | A3 | A5
	Bandeja    string `json:"bandeja"` // número ou nome
	Paginas    string `json:"paginas"` // ex.: 1-100
	Paridade   string `json:"paridade"`
	Copias     int    `json:"copias"`
	Cor        string `json:"cor"` // color | monochrome | ""
}

var (
	rePaginas = regexp.MustCompile(`^\d{1,5}(-\d{1,5})?(,\d{1,5}(-\d{1,5})?)*$`)
	reBandeja = regexp.MustCompile(`^[\p{L}\p{N} ._()\-]{1,40}$`)
)

func sumatra() string {
	for _, p := range []string{filepath.Join(dir, "SumatraPDF.exe"), filepath.Join(dir, `ferramentas\SumatraPDF.exe`)} {
		if existe(p) {
			return p
		}
	}
	return ""
}

func imprimir(p pedidoImpressao) error {
	arq, ok := dentroDaRaiz(p.Arquivo)
	if !ok || !strings.HasSuffix(strings.ToLower(arq), ".pdf") || !existe(arq) {
		return fmt.Errorf("arquivo inválido")
	}
	exe := sumatra()
	if exe == "" {
		return fmt.Errorf("SumatraPDF.exe não encontrado na pasta do painel")
	}
	var conf []string
	if p.Paginas != "" {
		if !rePaginas.MatchString(p.Paginas) {
			return fmt.Errorf("páginas inválidas")
		}
		conf = append(conf, p.Paginas)
	}
	switch p.Paridade {
	case "odd", "even":
		conf = append(conf, p.Paridade)
	case "":
	default:
		return fmt.Errorf("paridade inválida")
	}
	switch p.Duplex {
	case "long":
		conf = append(conf, "duplexlong")
	case "short":
		conf = append(conf, "duplexshort")
	case "simplex", "":
		conf = append(conf, "simplex")
	case "padrao": // deixa o que estiver salvo na impressora
	default:
		return fmt.Errorf("frente e verso inválido")
	}
	switch p.Escala {
	case "noscale", "fit", "shrink":
		conf = append(conf, p.Escala)
	case "":
		conf = append(conf, "shrink")
	default:
		return fmt.Errorf("escala inválida")
	}
	switch p.Papel {
	case "A3", "A4", "A5", "letter", "legal", "statement", "tabloid":
		conf = append(conf, "paper="+p.Papel)
	case "":
	default:
		return fmt.Errorf("papel inválido")
	}
	if p.Bandeja != "" {
		if !reBandeja.MatchString(p.Bandeja) || strings.Contains(p.Bandeja, ",") {
			return fmt.Errorf("bandeja inválida")
		}
		conf = append(conf, "bin="+p.Bandeja)
	}
	switch p.Cor {
	case "color", "monochrome":
		conf = append(conf, p.Cor)
	}
	if p.Copias > 1 && p.Copias <= 50 {
		conf = append(conf, strconv.Itoa(p.Copias)+"x")
	}

	impressora := strings.TrimSpace(p.Impressora)
	if impressora != "" {
		achou := false
		for _, i := range impressoras() {
			if n, _ := i["Name"].(string); n == impressora {
				achou = true
			}
		}
		if !achou {
			return fmt.Errorf("impressora não encontrada")
		}
	}
	var args []string
	if p.Dialogo {
		args = []string{"-print-dialog", "-exit-when-done"}
	} else {
		if impressora != "" {
			args = []string{"-print-to", impressora}
		} else {
			args = []string{"-print-to-default"}
		}
		args = append(args, "-print-settings", strings.Join(conf, ","), "-silent", "-exit-when-done")
	}
	args = append(args, arq)
	c := exec.Command(exe, args...)
	c.Dir = filepath.Dir(exe)
	if p.Dialogo {
		return c.Start() // janela de impressão: espera a pessoa, não entra na fila
	}
	prioridadeBaixa(c)
	select {
	case filaImpressao <- c:
		return nil
	default:
		return fmt.Errorf("fila de impressão cheia; espere um pouco")
	}
}

// Um Sumatra por vez, na ordem em que os trabalhos chegaram: vários ao mesmo tempo
// enchem a memória e a CPU e podem embaralhar a ordem na impressora.
var filaImpressao = make(chan *exec.Cmd, 1000)

func init() {
	go func() {
		for c := range filaImpressao {
			if err := c.Start(); err != nil {
				continue
			}
			fim := make(chan struct{})
			go func() { _ = c.Wait(); close(fim) }()
			select {
			case <-fim:
			case <-time.After(20 * time.Minute): // não trava a fila se um Sumatra ficar preso
				_ = c.Process.Kill()
				<-fim
			}
		}
	}()
}

// ---------- impressoras "Carpa - Capa" e "Carpa - Miolo" (cópias da Epson) ----------
var reNomeImp = regexp.MustCompile(`^[^"'` + "`" + `$;|&<>\r\n]{1,200}$`)

func rodarPS(script string, elevado bool) error {
	if !elevado {
		c := exec.Command(powershell(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
		out, err := c.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	// como administrador (o Windows pergunta): script em Base64 UTF-16
	u := utf16le(script)
	enc := base64Enc(u)
	outer := "Start-Process -FilePath '" + powershell() + "' -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '-NoProfile','-ExecutionPolicy','Bypass','-EncodedCommand','" + enc + "'"
	c := exec.Command(powershell(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", outer)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func criarImpressoras(base string) (map[string]any, error) {
	base = strings.TrimSpace(base)
	if base == "" || !reNomeImp.MatchString(base) {
		return nil, fmt.Errorf("escolha a impressora Epson primeiro")
	}
	achou := false
	for _, i := range impressoras() {
		if n, _ := i["Name"].(string); n == base {
			achou = true
		}
	}
	if !achou {
		return nil, fmt.Errorf("impressora não encontrada")
	}
	script := "$ErrorActionPreference='Stop'; $b = Get-Printer -Name '" + strings.ReplaceAll(base, "'", "''") + "'; " +
		"foreach ($n in @('Carpa - Capa','Carpa - Miolo','Carpa - Marcadores')) { if (-not (Get-Printer -Name $n -ErrorAction SilentlyContinue)) { Add-Printer -Name $n -DriverName $b.DriverName -PortName $b.PortName } }"
	if err := rodarPS(script, false); err != nil {
		if err2 := rodarPS(script, true); err2 != nil {
			return nil, fmt.Errorf("não consegui criar as impressoras: %v", err2)
		}
	}
	muImp.Lock()
	cacheImp = nil
	muImp.Unlock()
	return map[string]any{"ok": true, "impressoras": impressoras()}, nil
}

func preferenciasImpressora(nome string) error {
	if nome != "Carpa - Capa" && nome != "Carpa - Miolo" && nome != "Carpa - Marcadores" {
		achou := false
		for _, i := range impressoras() {
			if n, _ := i["Name"].(string); n == nome {
				achou = true
			}
		}
		if !achou {
			return fmt.Errorf("impressora não encontrada")
		}
	}
	return exec.Command(filepath.Join(os.Getenv("WINDIR"), `System32\rundll32.exe`), "printui.dll,PrintUIEntry", "/e", "/n", nome).Start()
}

// ---------- quantas páginas tem cada livro (lista "Baixados") ----------
func apiPaginasLivros(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Itens []struct {
			ID    string `json:"id"`
			Pasta string `json:"pasta"`
		} `json:"itens"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(p.Itens) > 400 {
		p.Itens = p.Itens[:400]
	}
	res := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, it := range p.Itens {
		it := it
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			info, err := infoLivro(it.ID, it.Pasta)
			if err != nil {
				return
			}
			lista, _ := info["arquivos"].([]arquivoLivro)
			melhor, n := -1, 0
			prio := map[string]int{"sencillo": 3, "booklet": 2, "outro": 1, "carta": 1}
			for _, a := range lista {
				pg := a.Paginas
				if a.Paisagem {
					pg *= 2
				}
				if pr := prio[a.Papel]; pr > melhor || (pr == melhor && pg > n) {
					if pr == 0 && melhor >= 0 {
						continue
					}
					melhor, n = pr, pg
				}
			}
			if n > 0 {
				mu.Lock()
				res[it.ID] = n
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	responderJSON(w, res)
}

// ---------- rotas /api/... da Central ----------
func apiCentral(acao string, w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	falhar := func(err error) {
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
	switch acao {
	case "catalogo":
		responderJSON(w, catalogoCompleto())
	case "fila":
		if r.Method != http.MethodPost {
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return true
		}
		if err := mexerNaFila(r); err != nil {
			falhar(err)
			return true
		}
		responderJSON(w, map[string]any{"ok": true, "recusados": ultimosRecusados})
	case "baixar-fila":
		if raizEstudos() == "" {
			// sem pasta escolhida: roda o script completo, que pergunta a pasta
			scriptBaixar(true, "-SoFila")
		} else if !lerProgresso().Rodando {
			scriptBaixar(true, "-SoFila")
		}
		responderJSON(w, map[string]any{"ok": true})
	case "atualizar-catalogo":
		if !lerProgresso().Rodando {
			if q.Get("completo") == "1" {
				scriptBaixar(false, "-SoCatalogo")
			} else {
				scriptBaixar(false, "-SoCatalogo", "-Rapido")
			}
		}
		responderJSON(w, map[string]any{"ok": true})
	case "modo":
		v := q.Get("v")
		if v != "tudo" && v != "escolher" {
			falhar(fmt.Errorf("modo inválido"))
			return true
		}
		if err := gravarConfig(func(c map[string]any) { c["ImprentaModo"] = v }); err != nil {
			falhar(err)
			return true
		}
		responderJSON(w, map[string]any{"ok": true})
	case "livro":
		info, err := infoLivro(q.Get("id"), q.Get("pasta"))
		if err != nil {
			falhar(err)
			return true
		}
		responderJSON(w, info)
	case "impressoras":
		responderJSON(w, map[string]any{"impressoras": impressoras(), "sumatra": sumatra() != ""})
	case "impressao-config":
		if r.Method == http.MethodPost {
			var c struct {
				Impressora      string `json:"Impressora"`
				ImpressoraCapa  string `json:"ImpressoraCapa"`
				PapelMiolo      string `json:"PapelMiolo"`
				PapelCapa       string `json:"PapelCapa"`
				FrenteVersoAuto bool   `json:"FrenteVersoAuto"`
				BandejaCapa     string `json:"BandejaCapa"`
				BandejaMiolo    string `json:"BandejaMiolo"`
				PaginasPorParte int    `json:"PaginasPorParte"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&c); err != nil {
				falhar(err)
				return true
			}
			papelOK := map[string]bool{"A4": true, "letter": true, "legal": true, "A3": true, "A5": true, "statement": true, "tabloid": true}
			if !papelOK[c.PapelMiolo] {
				c.PapelMiolo = "A4"
			}
			if !papelOK[c.PapelCapa] {
				c.PapelCapa = "A4"
			}
			if c.BandejaCapa != "" && !reBandeja.MatchString(c.BandejaCapa) {
				c.BandejaCapa = ""
			}
			if c.BandejaMiolo != "" && !reBandeja.MatchString(c.BandejaMiolo) {
				c.BandejaMiolo = ""
			}
			if c.PaginasPorParte < 0 || c.PaginasPorParte > 2000 {
				c.PaginasPorParte = 100
			}
			if c.PaginasPorParte%2 == 1 {
				c.PaginasPorParte++
			}
			if len(c.Impressora) > 200 || len(c.ImpressoraCapa) > 200 {
				falhar(fmt.Errorf("nome de impressora longo demais"))
				return true
			}
			if err := gravarConfig(func(m map[string]any) { m["Impressao"] = c }); err != nil {
				falhar(err)
				return true
			}
			responderJSON(w, map[string]any{"ok": true})
			return true
		}
		var cfg struct{ Impressao map[string]any }
		_ = lerJSON(filepath.Join(dir, "config.json"), &cfg)
		responderJSON(w, cfg.Impressao)
	case "imprimir":
		if r.Method != http.MethodPost {
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return true
		}
		var p pedidoImpressao
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&p); err != nil {
			falhar(err)
			return true
		}
		if err := imprimir(p); err != nil {
			falhar(err)
			return true
		}
		acordarMonitor()
		responderJSON(w, map[string]any{"ok": true})
	case "abrir":
		// abre um PDF no leitor padrão (para conferir antes de imprimir)
		if p, ok := dentroDaRaiz(q.Get("arquivo")); ok && strings.HasSuffix(strings.ToLower(p), ".pdf") && existe(p) {
			abrirNoWindows(p)
		} else {
			falhar(fmt.Errorf("arquivo inválido"))
			return true
		}
		responderJSON(w, map[string]any{"ok": true})
	case "pdf":
		// o PDF para o pdf.js medir as páginas (só dentro da pasta dos estudos)
		p, ok := dentroDaRaiz(q.Get("caminho"))
		if !ok || !strings.HasSuffix(strings.ToLower(p), ".pdf") {
			falhar(fmt.Errorf("arquivo inválido"))
			return true
		}
		f, err := os.Open(p)
		if err != nil {
			falhar(err)
			return true
		}
		defer f.Close()
		st, _ := f.Stat()
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, "", st.ModTime(), f)
	case "preparar":
		apiPreparar(w, r)
	case "kitMarcadores":
		apiKitMarcadores(w, r)
	case "paginasLivros":
		apiPaginasLivros(w, r)
	case "criarImpressoras":
		res, err := criarImpressoras(q.Get("base"))
		if err != nil {
			falhar(err)
			return true
		}
		responderJSON(w, res)
	case "preferenciasImpressora":
		if err := preferenciasImpressora(q.Get("nome")); err != nil {
			falhar(err)
			return true
		}
		responderJSON(w, map[string]any{"ok": true})
	case "estoque":
		apiEstoque(w, r)
	case "abrir-pasta":
		if p, ok := dentroDaRaiz(q.Get("caminho")); ok && existe(p) {
			_ = exec.Command("explorer.exe", p).Start()
		} else if raiz := raizEstudos(); raiz != "" && existe(raiz) {
			_ = exec.Command("explorer.exe", raiz).Start()
		}
		responderJSON(w, map[string]any{"ok": true})
	default:
		return apiMonitor(acao, w, r)
	}
	return true
}

var (
	shell32        = syscall.NewLazyDLL("shell32.dll")
	pShellExecuteW = shell32.NewProc("ShellExecuteW")
)

func abrirNoWindows(p string) {
	verbo, _ := syscall.UTF16PtrFromString("open")
	arq, _ := syscall.UTF16PtrFromString(p)
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbo)), uintptr(unsafe.Pointer(arq)), 0, 0, 1)
}

func utf16le(s string) []byte {
	var b []byte
	for _, r := range s {
		if r > 0xFFFF {
			r -= 0x10000
			h, l := 0xD800+(r>>10), 0xDC00+(r&0x3FF)
			b = append(b, byte(h), byte(h>>8), byte(l), byte(l>>8))
			continue
		}
		b = append(b, byte(r), byte(r>>8))
	}
	return b
}

func base64Enc(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

var _ = pdfapi.ReadContextFile
