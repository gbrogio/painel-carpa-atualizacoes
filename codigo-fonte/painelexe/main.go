//go:build windows

// Painel Carpa.exe
// Abre o painel (painel.html) no Edge e transforma a janela num gadget:
// sem barra de título nem botões, sem borda, cantos arredondados, altura
// inteira da tela, fora da barra de tarefas e atrás das outras janelas.
// O painel é arrastado segurando em qualquer lugar e guarda a posição.
// Um servidor local (só 127.0.0.1, com senha aleatória por sessão) entrega o
// painel e recebe os comandos dos botões.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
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
)

const (
	porta        = "127.0.0.1:47391"
	tituloJanela = "Painel Carpa"
)

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	gdi32                 = syscall.NewLazyDLL("gdi32.dll")
	pEnumWindows          = user32.NewProc("EnumWindows")
	pGetWindowTextW       = user32.NewProc("GetWindowTextW")
	pGetClassNameW        = user32.NewProc("GetClassNameW")
	pIsWindowVisible      = user32.NewProc("IsWindowVisible")
	pIsIconic             = user32.NewProc("IsIconic")
	pShowWindow           = user32.NewProc("ShowWindow")
	pSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	pGetForegroundWindow  = user32.NewProc("GetForegroundWindow")
	pPostMessageW         = user32.NewProc("PostMessageW")
	pGetWindowLongPtrW    = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLongPtrW    = user32.NewProc("SetWindowLongPtrW")
	pSetWindowPos         = user32.NewProc("SetWindowPos")
	pGetWindowRect        = user32.NewProc("GetWindowRect")
	pSetWindowRgn         = user32.NewProc("SetWindowRgn")
	pSystemParametersInfo = user32.NewProc("SystemParametersInfoW")
	pMessageBoxW          = user32.NewProc("MessageBoxW")
	pGetDpiForSystem      = user32.NewProc("GetDpiForSystem")
	pSetDpiAwarenessCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	pCreateRoundRectRgn   = gdi32.NewProc("CreateRoundRectRgn")
)

const (
	gwlStyle     = ^uintptr(15) // -16
	gwlExStyle   = ^uintptr(19) // -20
	wsPopup      = 0x80000000
	wsVisible    = 0x10000000
	wsClipSib    = 0x04000000
	wsClipChild  = 0x02000000
	wsCaption    = 0x00C00000
	wsThickFrame = 0x00040000
	wsSysMenu    = 0x00080000
	wsExTool     = 0x00000080
	wsExAppWin   = 0x00040000

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040
	hwndBottom      = 1

	swHide           = 0
	swShowNoActivate = 4
	swRestore        = 9
	wmClose          = 0x0010
	spiGetWorkArea   = 0x0030
	createNoWindow   = 0x08000000
)

type retangulo struct{ L, T, R, B int32 }

var (
	dir            string
	token          string
	area           retangulo
	dpi            = 96
	gx, gy, gw, gh int // posição e tamanho do gadget, em pixels reais
	raio           int
	muAchar        sync.Mutex
	achadas        []uintptr
	cbAchar        = syscall.NewCallback(enumerar)
	muGadget       sync.Mutex
	arrastando     bool
	baseX          int
	tentativasEx   = map[uintptr]int{}
	regiaoAplicada = map[uintptr][2]int{}
	arquivoPosicao = filepath.Join(os.Getenv("LOCALAPPDATA"), `CarpaPainel\posicao.json`)
)

func caixa(msg string) {
	t, _ := syscall.UTF16PtrFromString(tituloJanela)
	m, _ := syscall.UTF16PtrFromString(msg)
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x40)
}

func textoJanela(h uintptr, proc *syscall.LazyProc) string {
	buf := make([]uint16, 512)
	proc.Call(h, uintptr(unsafe.Pointer(&buf[0])), 512)
	return syscall.UTF16ToString(buf)
}

func enumerar(h, _ uintptr) uintptr {
	if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
		return 1
	}
	if textoJanela(h, pGetClassNameW) != "Chrome_WidgetWin_1" {
		return 1
	}
	// o Edge pode acrescentar algo ao título (ex.: " - Perfil 1"), por isso "começa com"
	if t := textoJanela(h, pGetWindowTextW); strings.HasPrefix(t, tituloJanela) {
		achadas = append(achadas, h)
	}
	return 1
}

// Todas as janelas do Edge cujo título começa com "Painel Carpa"
func acharJanelas() []uintptr {
	muAchar.Lock()
	defer muAchar.Unlock()
	achadas = nil
	pEnumWindows.Call(cbAchar, 0)
	return append([]uintptr(nil), achadas...)
}

func retanguloJanela(h uintptr) retangulo {
	var r retangulo
	pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return r
}

// Recorta a janela com cantos arredondados (some o fundo preto nas pontas)
func arredondar(h uintptr, w, a int) {
	if v, ok := regiaoAplicada[h]; ok && v[0] == w && v[1] == a {
		return
	}
	rgn, _, _ := pCreateRoundRectRgn.Call(0, 0, uintptr(w+1), uintptr(a+1), uintptr(2*raio), uintptr(2*raio))
	if rgn != 0 {
		pSetWindowRgn.Call(h, rgn, 1) // o Windows passa a ser dono da região
		regiaoAplicada[h] = [2]int{w, a}
	}
}

// Deixa a janela com cara de gadget
func gadgetizar(h uintptr, posicionar bool) {
	muGadget.Lock()
	defer muGadget.Unlock()
	if arrastando {
		return
	}
	st, _, _ := pGetWindowLongPtrW.Call(h, gwlStyle)
	ex, _, _ := pGetWindowLongPtrW.Call(h, gwlExStyle)
	if st&(wsCaption|wsThickFrame|wsSysMenu) != 0 || st&wsPopup == 0 {
		pSetWindowLongPtrW.Call(h, gwlStyle, wsPopup|wsVisible|wsClipSib|wsClipChild)
		posicionar = true
	}
	if (ex&wsExTool == 0 || ex&wsExAppWin != 0) && tentativasEx[h] < 3 {
		tentativasEx[h]++
		// para sair da barra de tarefas a janela precisa ser escondida e mostrada de novo
		pShowWindow.Call(h, swHide)
		pSetWindowLongPtrW.Call(h, gwlExStyle, (ex|wsExTool)&^wsExAppWin)
		pShowWindow.Call(h, swShowNoActivate)
		posicionar = true
	}
	r := retanguloJanela(h)
	if int(r.R-r.L) != gw || int(r.B-r.T) != gh || int(r.T) != gy {
		posicionar = true
	}
	if posicionar && gw > 0 {
		pSetWindowPos.Call(h, hwndBottom, uintptr(gx), uintptr(gy), uintptr(gw), uintptr(gh),
			swpFrameChanged|swpNoActivate|swpShowWindow)
	}
	arredondar(h, gw, gh)
}

// Mantém o gadget atrás das outras janelas (como um gadget de área de trabalho)
func mandarParaOFundo(h uintptr) {
	if fg, _, _ := pGetForegroundWindow.Call(); fg == h {
		return
	}
	muGadget.Lock()
	ocupado := arrastando
	muGadget.Unlock()
	if !ocupado {
		pSetWindowPos.Call(h, hwndBottom, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
}

// ---------- posição salva ----------
func lerPosicaoX() (int, bool) {
	b, err := os.ReadFile(arquivoPosicao)
	if err != nil {
		return 0, false
	}
	var p struct{ X int }
	if json.Unmarshal(b, &p) != nil {
		return 0, false
	}
	return p.X, true
}

func salvarPosicaoX(x int) {
	_ = os.MkdirAll(filepath.Dir(arquivoPosicao), 0o755)
	b, _ := json.Marshal(map[string]int{"X": x})
	_ = os.WriteFile(arquivoPosicao, b, 0o644)
}

func limitarX(x int) int {
	if x < int(area.L) {
		x = int(area.L)
	}
	if x > int(area.R)-gw {
		x = int(area.R) - gw
	}
	return x
}

// ---------- config.json (chaves liga/desliga da aba Estudos) ----------
var chavesPermitidas = map[string]bool{"BaixarAulas": true, "BaixarMaterialApoio": true, "BaixarImagemCapa": true}

func mudarOpcao(chave string, valor bool) error {
	if !chavesPermitidas[chave] {
		return fmt.Errorf("opção desconhecida")
	}
	arq := filepath.Join(dir, "config.json")
	cfg := map[string]any{}
	if b, err := os.ReadFile(arq); err == nil {
		b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
		_ = json.Unmarshal(b, &cfg)
	}
	cfg[chave] = valor
	b, err := json.MarshalIndent(cfg, "", "    ")
	if err != nil {
		return err
	}
	return os.WriteFile(arq, append([]byte{0xEF, 0xBB, 0xBF}, b...), 0o644)
}

func pastaEstudos() string {
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return ""
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var c struct{ PastaDestino string }
	if json.Unmarshal(b, &c) != nil || c.PastaDestino == "" {
		return ""
	}
	imp := filepath.Join(c.PastaDestino, "Imprenta LGCCC")
	if _, err := os.Stat(imp); err == nil {
		return imp
	}
	return c.PastaDestino
}

// ---------- processos ----------
func rodar(semConsole bool, exe string, args ...string) {
	c := exec.Command(exe, args...)
	c.Dir = dir
	if semConsole {
		// só tira o console; NÃO esconde janelas (senão a tela de Configurações some)
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	}
	_ = c.Start()
}

func powershell() string {
	p := filepath.Join(os.Getenv("WINDIR"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return "powershell.exe"
}

// ---------- janelas do Edge pelo título (Central, Audiovisual) ----------
var (
	muTitulo     sync.Mutex
	tituloBusca  string
	achadasTit   []uintptr
	cbAcharTit   = syscall.NewCallback(enumerarTitulo)
	tituloAV     = "Audiovisual"
	arquivoToken = filepath.Join(os.Getenv("LOCALAPPDATA"), `CarpaPainel\token`)
	perfilEdge   = filepath.Join(os.Getenv("LOCALAPPDATA"), `CarpaPainel\edge-app`)
	edgeExe      string
	reAba        = regexp.MustCompile(`^[a-z]{1,12}$`)
)

func enumerarTitulo(h, _ uintptr) uintptr {
	if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
		return 1
	}
	if textoJanela(h, pGetClassNameW) != "Chrome_WidgetWin_1" {
		return 1
	}
	if t := textoJanela(h, pGetWindowTextW); strings.HasPrefix(t, tituloBusca) {
		achadasTit = append(achadasTit, h)
	}
	return 1
}

// janelas do Edge (modo app) cujo título começa com "titulo"
func acharPorTitulo(titulo string) []uintptr {
	muTitulo.Lock()
	defer muTitulo.Unlock()
	tituloBusca, achadasTit = titulo, nil
	pEnumWindows.Call(cbAcharTit, 0)
	return append([]uintptr(nil), achadasTit...)
}

// abre uma página do painel numa janela própria do Edge (modo app); se já estiver aberta, só traz para frente
func abrirApp(pagina, titulo, aba string) {
	if js := acharPorTitulo(titulo); len(js) > 0 {
		for _, h := range js {
			if ic, _, _ := pIsIconic.Call(h); ic != 0 {
				pShowWindow.Call(h, swRestore)
			}
			pSetForegroundWindow.Call(h)
		}
		return
	}
	if edgeExe == "" {
		if edgeExe = acharEdge(); edgeExe == "" {
			caixa("Não encontrei o Microsoft Edge neste PC.")
			return
		}
	}
	// tamanho em pixels "lógicos" (o Edge aplica o zoom do Windows)
	aw := int(area.R-area.L) * 96 / dpi
	ah := int(area.B-area.T) * 96 / dpi
	w, h := 1100, ah-16
	if w > aw-16 {
		w = aw - 16
	}
	if h < 500 {
		h = 700
	}
	x := int(area.L)*96/dpi + 8
	y := int(area.T)*96/dpi + 8
	u := "http://" + porta + "/" + pagina + "?t=" + token
	if reAba.MatchString(aba) {
		u += "#" + aba
	}
	c := exec.Command(edgeExe,
		"--app="+u,
		fmt.Sprintf("--window-size=%d,%d", w, h),
		fmt.Sprintf("--window-position=%d,%d", x, y),
		"--user-data-dir="+perfilEdge,
		"--no-first-run",
		"--disable-features=msEdgeSidebarV2,msHubApps",
	)
	_ = c.Start()
}

func abrirCentral(aba string) { abrirApp("central.html", tituloCentral, aba) }

// janelas do gadget: a do WebView2 (própria) ou as do Edge
func janelasGadget() []uintptr {
	if hwndGadget != 0 {
		return []uintptr{hwndGadget}
	}
	return acharJanelas()
}

// ---------- servidor local ----------
func api(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("t") != token {
		http.Error(w, "proibido", http.StatusForbidden)
		return
	}
	acao := strings.TrimPrefix(r.URL.Path, "/api/")
	if acao == "av" {
		apiAV(w, r)
		return
	}
	if acao == "versao" {
		if q.Get("agora") == "1" {
			verificarAgora()
		}
		responderJSON(w, estadoVersao())
		return
	}
	if apiCentral(acao, w, r) {
		return
	}
	ps := powershell()
	switch acao {
	case "fechar":
		for _, h := range janelasGadget() {
			pPostMessageW.Call(h, wmClose, 0, 0)
		}
	case "arrastar-inicio":
		muGadget.Lock()
		arrastando = true
		baseX = gx
		muGadget.Unlock()
	case "mover":
		dx, _ := strconv.Atoi(q.Get("dx"))
		muGadget.Lock()
		gx = limitarX(baseX + dx)
		x := gx
		muGadget.Unlock()
		for _, h := range janelasGadget() {
			pSetWindowPos.Call(h, 0, uintptr(x), uintptr(gy), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
		}
	case "arrastar-fim":
		muGadget.Lock()
		arrastando = false
		x := gx
		muGadget.Unlock()
		salvarPosicaoX(x)
	case "opcao":
		if err := mudarOpcao(q.Get("k"), q.Get("v") == "1"); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	case "pasta":
		if p := pastaEstudos(); p != "" {
			_ = exec.Command("explorer.exe", p).Start()
		}
	case "central":
		go abrirCentral(q.Get("aba"))
	case "audiovisual":
		go abrirApp("audiovisual.html", tituloAV, q.Get("aba"))
	case "link":
		u, err := url.Parse(q.Get("u"))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			http.Error(w, "link inválido", http.StatusBadRequest)
			return
		}
		abrirNoWindows(u.String())
	case "rodar":
		rodar(false, ps, "-NoProfile", "-NoExit", "-ExecutionPolicy", "Bypass", "-STA", "-File", filepath.Join(dir, "Baixar-Imprenta.ps1"))
	case "sites":
		rodar(true, ps, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(dir, "abrir-sites.ps1"))
	case "config":
		rodar(true, ps, "-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-File", filepath.Join(dir, "configuracoes.ps1"))
	case "atualizar":
		rodar(true, ps, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(dir, "atualizar-dados.ps1"))
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte("ok"))
}

func arquivo(nome, tipo string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(filepath.Join(dir, nome))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", tipo)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	}
}

// arquivos do pdf.js (leitor de PDF usado para medir as páginas)
func arquivoPdfjs(w http.ResponseWriter, r *http.Request) {
	nome := strings.TrimPrefix(r.URL.Path, "/pdfjs/")
	if nome != "pdf.min.mjs" && nome != "pdf.worker.min.mjs" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(dir, "pdfjs", nome))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = io.Copy(w, f)
}

func larguraConfig() int {
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return 360
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var c struct{ LarguraPainel int }
	if json.Unmarshal(b, &c) != nil || c.LarguraPainel < 280 || c.LarguraPainel > 900 {
		return 360
	}
	return c.LarguraPainel
}

func acharEdge() string {
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("LOCALAPPDATA"), `Microsoft\Edge\Application\msedge.exe`),
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func temArg(nome string) bool {
	for _, a := range os.Args[1:] {
		if strings.EqualFold(strings.TrimLeft(a, "-/"), nome) {
			return true
		}
	}
	return false
}

// já tem um Painel Carpa rodando: pede para ele abrir a Central / o Audiovisual
func pedirAoQueJaRoda() {
	b, err := os.ReadFile(arquivoToken)
	if err != nil {
		return
	}
	t := strings.TrimSpace(string(b))
	acao := ""
	switch {
	case temArg("central"):
		acao = "central"
	case temArg("audiovisual"):
		acao = "audiovisual"
	}
	if acao == "" {
		return
	}
	cl := http.Client{Timeout: 5 * time.Second}
	if resp, err := cl.Get("http://" + porta + "/api/" + acao + "?t=" + url.QueryEscape(t)); err == nil {
		resp.Body.Close()
	}
}

// ainda tem a Central ou o Audiovisual aberto? (o servidor precisa continuar no ar)
func appsAbertos() bool {
	return len(acharPorTitulo(tituloCentral)) > 0 || len(acharPorTitulo(tituloAV)) > 0
}

func main() {
	exe, _ := os.Executable()
	dir = filepath.Dir(exe)
	pSetDpiAwarenessCtx.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4): trabalhar em pixels reais
	_ = mime.AddExtensionType(".mjs", "text/javascript")

	ln, err := net.Listen("tcp", porta)
	if err != nil {
		// Já está aberto: só mostra o gadget (ou abre a Central / o Audiovisual)
		if temArg("central") || temArg("audiovisual") {
			pedirAoQueJaRoda()
			return
		}
		for _, h := range acharJanelas() {
			if ic, _, _ := pIsIconic.Call(h); ic != 0 {
				pShowWindow.Call(h, swRestore)
			}
			pSetForegroundWindow.Call(h)
		}
		return
	}

	b := make([]byte, 16)
	rand.Read(b)
	token = hex.EncodeToString(b)
	_ = os.MkdirAll(filepath.Dir(arquivoToken), 0o755)
	_ = os.WriteFile(arquivoToken, []byte(token), 0o600)

	mux := http.NewServeMux()
	mux.HandleFunc("/painel.html", arquivo("painel.html", "text/html; charset=utf-8"))
	mux.HandleFunc("/central.html", arquivo("central.html", "text/html; charset=utf-8"))
	mux.HandleFunc("/audiovisual.html", arquivo("audiovisual.html", "text/html; charset=utf-8"))
	mux.HandleFunc("/guia-impressao.html", arquivo("guia-impressao.html", "text/html; charset=utf-8"))
	mux.HandleFunc("/dados.js", arquivo("dados.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("/pdfjs/", arquivoPdfjs)
	mux.HandleFunc("/av-fotos/", fotoAV)
	mux.HandleFunc("/api/", api)
	go http.Serve(ln, mux)

	if _, err := os.Stat(filepath.Join(dir, "dados.js")); err != nil {
		c := exec.Command(powershell(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(dir, "atualizar-dados.ps1"), "-Rapido")
		c.Dir = dir
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
		_ = c.Run()
	}

	// Geometria: altura inteira da área útil (do topo até a barra de tarefas)
	pSystemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	if d, _, _ := pGetDpiForSystem.Call(); d >= 96 && d <= 480 {
		dpi = int(d)
	}
	raio = 14 * dpi / 96
	gw = larguraConfig() * dpi / 96
	gh = int(area.B - area.T)
	if gh < 300 {
		gh = 700
	}
	gy = int(area.T)
	gx = int(area.R) - gw
	if x, ok := lerPosicaoX(); ok {
		gx = limitarX(x)
	}

	iniciarAtualizador()
	rodar(true, powershell(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(dir, "atualizar-dados.ps1"))
	if temArg("central") {
		go func() { time.Sleep(1500 * time.Millisecond); abrirCentral("") }()
	}
	if temArg("audiovisual") {
		go func() { time.Sleep(1500 * time.Millisecond); abrirApp("audiovisual.html", tituloAV, "") }()
	}

	urlPainel := "http://" + porta + "/painel.html?t=" + token
	// 1º jeito: janela própria com o WebView2. Se da última vez travou, vai direto para o Edge.
	marca := filepath.Join(os.Getenv("LOCALAPPDATA"), `CarpaPainel\webview2-tentando`)
	if !existe(marca) && temWebView2() {
		_ = os.WriteFile(marca, []byte(time.Now().Format(time.RFC3339)), 0o644)
		ok := rodarGadgetWebView(urlPainel)
		os.Remove(marca)
		if ok {
			esperarAppsEFechar()
			return
		}
	} else {
		os.Remove(marca) // tenta o WebView2 de novo na próxima vez
	}
	rodarGadgetEdge(urlPainel)
	esperarAppsEFechar()
}

// o gadget fechou: espera a Central e o Audiovisual fecharem (eles usam este servidor)
func esperarAppsEFechar() {
	for appsAbertos() {
		time.Sleep(2 * time.Second)
	}
}

// 2º jeito: o painel no Edge em modo app, transformado em gadget
func rodarGadgetEdge(urlPainel string) {
	edge := acharEdge()
	if edge == "" {
		caixa("Não encontrei o Microsoft Edge neste PC. O painel precisa dele para abrir.")
		return
	}
	edgeExe = edge
	cmd := exec.Command(edge,
		"--app="+urlPainel,
		fmt.Sprintf("--window-size=%d,%d", gw*96/dpi, gh*96/dpi),
		fmt.Sprintf("--window-position=%d,%d", gx*96/dpi, gy*96/dpi),
		"--user-data-dir="+perfilEdge,
		"--no-first-run",
		"--disable-features=msEdgeSidebarV2,msHubApps",
	)
	if err := cmd.Start(); err != nil {
		caixa("Não consegui abrir o Edge: " + err.Error())
		return
	}
	// Espera a janela aparecer e transforma em gadget
	var js []uintptr
	for i := 0; i < 120 && len(js) == 0; i++ {
		time.Sleep(250 * time.Millisecond)
		js = acharJanelas()
	}
	if len(js) == 0 {
		caixa("O painel abriu, mas não consegui transformá-lo em gadget.\nFeche a janela do painel e abra de novo pelo atalho \"Painel Carpa\".")
		time.Sleep(10 * time.Minute)
		return
	}
	for _, h := range js {
		gadgetizar(h, true)
	}
	// Fica de olho: mantém o jeito de gadget; se a janela fechar, encerra
	for {
		time.Sleep(600 * time.Millisecond)
		js = acharJanelas()
		if len(js) == 0 {
			return
		}
		for _, h := range js {
			gadgetizar(h, false)
			mandarParaOFundo(h)
		}
	}
}
