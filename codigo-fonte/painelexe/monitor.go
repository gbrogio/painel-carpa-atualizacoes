//go:build windows

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ---------- acompanhar a fila de impressão do Windows ----------
// Mede quanto tempo cada trabalho leva de verdade (segundos por página em cada
// impressora), mostra o que está imprimindo e avisa no celular (ntfy) quando a
// impressora dá erro ou pede atenção.

type trabalhoVisto struct {
	Impressora string    `json:"impressora"`
	Documento  string    `json:"documento"`
	Paginas    int       `json:"paginas"`
	Impressas  int       `json:"impressas"`
	Status     string    `json:"status"`
	Chegou     time.Time `json:"chegou"`
	Comecou    time.Time `json:"comecou"`
	visto      time.Time
	avisouErro bool
}

type registroTempo struct {
	Impressora string  `json:"impressora"`
	Paginas    int     `json:"paginas"`
	Segundos   float64 `json:"segundos"`
	Quando     string  `json:"quando"`
	Documento  string  `json:"documento"`
}

type configMonitor struct {
	Ntfy         string `json:"ntfy"`         // tópico do ntfy (vazio = sem aviso no celular)
	LimiteFolhas int    `json:"limiteFolhas"` // folhas por bloco antes de parar para esvaziar a bandeja
	AvisarErro   bool   `json:"avisarErro"`
}

var (
	muMon       sync.Mutex
	trabalhos   = map[string]*trabalhoVisto{}
	ultimoFim   = map[string]time.Time{} // por impressora
	monAtivo    bool
	monAte      time.Time
	erroMon     string
	arqTempos   = func() string { return filepath.Join(dir, "tempos-impressao.json") }
	arqCfgMon   = func() string { return filepath.Join(dir, "monitor-impressao.json") }
	reStatusErr = []string{"error", "erro", "offline", "paper", "papel", "intervention", "interven", "blocked", "bloque", "jam", "atolad", "paused", "pausad"}
)

func lerCfgMonitor() configMonitor {
	c := configMonitor{LimiteFolhas: 120, AvisarErro: true}
	if b, err := os.ReadFile(arqCfgMon()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.Ntfy == "" {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		c.Ntfy = "carpa-grafica-" + hex.EncodeToString(b)
		gravarCfgMonitor(c)
	}
	if c.LimiteFolhas < 10 || c.LimiteFolhas > 1000 {
		c.LimiteFolhas = 120
	}
	return c
}

func gravarCfgMonitor(c configMonitor) {
	b, _ := json.MarshalIndent(c, "", "  ")
	_ = os.WriteFile(arqCfgMon(), b, 0o644)
}

// chamado a cada trabalho mandado para a impressora: liga o acompanhamento por um tempo
func acordarMonitor() {
	muMon.Lock()
	monAte = time.Now().Add(3 * time.Minute)
	if monAtivo {
		muMon.Unlock()
		return
	}
	monAtivo = true
	muMon.Unlock()
	go func() {
		for {
			ocupada := lerFilaWindows()
			muMon.Lock()
			if ocupada {
				monAte = time.Now().Add(90 * time.Second)
			}
			if time.Now().After(monAte) {
				monAtivo = false
				muMon.Unlock()
				return
			}
			muMon.Unlock()
			time.Sleep(8 * time.Second)
		}
	}()
}

type jobWin struct {
	Name         string `json:"Name"`
	Document     string `json:"Document"`
	JobStatus    string `json:"JobStatus"`
	Status       string `json:"Status"`
	TotalPages   int    `json:"TotalPages"`
	PagesPrinted int    `json:"PagesPrinted"`
}

// lê a fila; devolve true se tem trabalho nas impressoras Carpa
func lerFilaWindows() bool {
	c := exec.Command(powershell(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
		`[Console]::OutputEncoding=[Text.Encoding]::UTF8; @(Get-CimInstance Win32_PrintJob | Select-Object Name,Document,JobStatus,Status,TotalPages,PagesPrinted) | ConvertTo-Json -Compress`)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := c.Output()
	agora := time.Now()
	muMon.Lock()
	defer muMon.Unlock()
	if err != nil {
		erroMon = "não consegui ler a fila de impressão"
		return true
	}
	erroMon = ""
	out = bytes.TrimSpace(bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF}))
	if len(out) > 0 && out[0] == '{' {
		out = append(append([]byte{'['}, out...), ']')
	}
	var lista []jobWin
	_ = json.Unmarshal(out, &lista)
	vistos := map[string]bool{}
	for _, j := range lista {
		imp := j.Name
		if i := strings.LastIndex(imp, ","); i > 0 {
			imp = strings.TrimSpace(imp[:i])
		}
		if !strings.HasPrefix(imp, "Carpa - ") {
			continue
		}
		vistos[j.Name] = true
		t := trabalhos[j.Name]
		if t == nil {
			t = &trabalhoVisto{Impressora: imp, Documento: j.Document, Chegou: agora}
			trabalhos[j.Name] = t
		}
		t.visto = agora
		if j.TotalPages > t.Paginas {
			t.Paginas = j.TotalPages
		}
		if j.PagesPrinted > t.Impressas {
			t.Impressas = j.PagesPrinted
		}
		t.Status = strings.TrimSpace(j.JobStatus + " " + j.Status)
		st := strings.ToLower(t.Status)
		if t.Comecou.IsZero() && (strings.Contains(st, "printing") || strings.Contains(st, "imprimindo") || j.PagesPrinted > 0) {
			t.Comecou = agora
		}
		if !t.avisouErro {
			for _, e := range reStatusErr {
				if strings.Contains(st, e) {
					t.avisouErro = true
					if cfg := lerCfgMonitor(); cfg.AvisarErro {
						go notificarCelular("⚠️ Impressora precisa de atenção", imp+": "+t.Status+" ("+t.Documento+")", "high")
					}
					break
				}
			}
		}
	}
	// o que sumiu da fila terminou: guarda o tempo
	var novos []registroTempo
	for k, t := range trabalhos {
		if vistos[k] {
			continue
		}
		ini := t.Comecou
		if ini.IsZero() {
			ini = t.Chegou
			if u, ok := ultimoFim[t.Impressora]; ok && u.After(ini) {
				ini = u // estava esperando o trabalho anterior
			}
		}
		fim := t.visto
		seg := fim.Sub(ini).Seconds() + 4 // a leitura é de 8 em 8 s
		if t.Paginas > 0 && seg > 3 && seg/float64(t.Paginas) < 600 && !t.avisouErro {
			novos = append(novos, registroTempo{Impressora: t.Impressora, Paginas: t.Paginas, Segundos: seg, Quando: fim.Format("2006-01-02 15:04"), Documento: t.Documento})
		}
		ultimoFim[t.Impressora] = fim
		delete(trabalhos, k)
	}
	if len(novos) > 0 {
		guardarTempos(novos)
	}
	return len(vistos) > 0
}

func lerTempos() []registroTempo {
	var r []registroTempo
	if b, err := os.ReadFile(arqTempos()); err == nil {
		_ = json.Unmarshal(b, &r)
	}
	return r
}

func guardarTempos(n []registroTempo) {
	r := append(lerTempos(), n...)
	if len(r) > 400 {
		r = r[len(r)-400:]
	}
	b, _ := json.MarshalIndent(r, "", " ")
	_ = os.WriteFile(arqTempos(), b, 0o644)
}

// segundos por página de cada impressora (últimos 30 trabalhos dela)
func mediasTempo() map[string]map[string]float64 {
	r := lerTempos()
	por := map[string][]registroTempo{}
	for _, x := range r {
		por[x.Impressora] = append(por[x.Impressora], x)
	}
	m := map[string]map[string]float64{}
	for imp, l := range por {
		if len(l) > 30 {
			l = l[len(l)-30:]
		}
		var s, p float64
		for _, x := range l {
			s += x.Segundos
			p += float64(x.Paginas)
		}
		if p > 0 {
			m[imp] = map[string]float64{"segPorPagina": s / p, "trabalhos": float64(len(l)), "paginas": p}
		}
	}
	return m
}

func statusImpressao() map[string]any {
	muMon.Lock()
	defer muMon.Unlock()
	l := make([]*trabalhoVisto, 0, len(trabalhos))
	for _, t := range trabalhos {
		l = append(l, t)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Chegou.Before(l[j].Chegou) })
	return map[string]any{"fila": l, "ocupada": len(l) > 0, "acompanhando": monAtivo, "erro": erroMon}
}

// ---------- aviso no celular (app gratuito "ntfy") ----------
func notificarCelular(titulo, texto, prioridade string) error {
	c := lerCfgMonitor()
	if c.Ntfy == "" {
		return fmt.Errorf("sem tópico")
	}
	req, err := http.NewRequest("POST", "https://ntfy.sh/"+c.Ntfy, strings.NewReader(texto))
	if err != nil {
		return err
	}
	req.Header.Set("Title", titulo)
	if prioridade != "" {
		req.Header.Set("Priority", prioridade)
	}
	req.Header.Set("Tags", "printer")
	cli := &http.Client{Timeout: 15 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy respondeu %d", resp.StatusCode)
	}
	return nil
}

// ---------- guardar / restaurar as Preferências das impressoras Carpa ----------
func arqPrefs(nome string) string {
	return filepath.Join(dir, "preferencias-impressoras", strings.ReplaceAll(nome, " ", "_")+".dat")
}

func prefsSalvar(nome string) error {
	if !strings.HasPrefix(nome, "Carpa - ") || !reNomeImp.MatchString(nome) {
		return fmt.Errorf("impressora inválida")
	}
	_ = os.MkdirAll(filepath.Dir(arqPrefs(nome)), 0o755)
	a := arqPrefs(nome)
	os.Remove(a)
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\rundll32.exe`), "printui.dll,PrintUIEntry", "/Ss", "/n", nome, "/a", a, "g", "u")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := c.Run(); err != nil {
		return err
	}
	for i := 0; i < 20 && !existe(a); i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if !existe(a) {
		return fmt.Errorf("o Windows não gravou o arquivo das preferências")
	}
	return nil
}

func prefsRestaurar(nome string) error {
	if !strings.HasPrefix(nome, "Carpa - ") || !reNomeImp.MatchString(nome) {
		return fmt.Errorf("impressora inválida")
	}
	a := arqPrefs(nome)
	if !existe(a) {
		return fmt.Errorf("ainda não tem ajuste salvo desta impressora")
	}
	rd := filepath.Join(os.Getenv("SystemRoot"), `System32\rundll32.exe`)
	script := "& '" + rd + "' printui.dll,PrintUIEntry /Sr /n '" + nome + "' /a '" + strings.ReplaceAll(a, "'", "''") + "' g u r; Start-Sleep -Seconds 2"
	if err := rodarPS(script, false); err == nil {
		return nil
	}
	return rodarPS(script, true) // a parte "padrão de todos" pede administrador
}

func prefsInfo() map[string]any {
	r := map[string]any{}
	for _, n := range []string{"Carpa - Capa", "Carpa - Miolo", "Carpa - Marcadores"} {
		if st, err := os.Stat(arqPrefs(n)); err == nil {
			r[n] = st.ModTime().Format("02/01/2006 15:04")
		}
	}
	return r
}

// ---------- rotas ----------
func apiMonitor(acao string, w http.ResponseWriter, r *http.Request) bool {
	falhar := func(err error) { http.Error(w, err.Error(), http.StatusBadRequest) }
	switch acao {
	case "impressao-status":
		if r.URL.Query().Get("acordar") == "1" {
			acordarMonitor()
		}
		s := statusImpressao()
		s["medias"] = mediasTempo()
		s["config"] = lerCfgMonitor()
		s["prefs"] = prefsInfo()
		responderJSON(w, s)
	case "impressao-tempos":
		responderJSON(w, lerTempos())
	case "impressao-tempos-zerar":
		if r.Method != http.MethodPost {
			falhar(fmt.Errorf("use POST"))
			return true
		}
		_ = os.Remove(arqTempos())
		responderJSON(w, map[string]any{"ok": true})
	case "monitor-config":
		if r.Method != http.MethodPost {
			responderJSON(w, lerCfgMonitor())
			return true
		}
		var c configMonitor
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&c); err != nil {
			falhar(err)
			return true
		}
		atual := lerCfgMonitor()
		if c.Ntfy != "" && len(c.Ntfy) <= 64 && !strings.ContainsAny(c.Ntfy, "/?#& ") {
			atual.Ntfy = c.Ntfy
		}
		if c.LimiteFolhas >= 10 && c.LimiteFolhas <= 1000 {
			atual.LimiteFolhas = c.LimiteFolhas
		}
		atual.AvisarErro = c.AvisarErro
		gravarCfgMonitor(atual)
		responderJSON(w, atual)
	case "notificar":
		var p struct {
			Titulo, Texto, Prioridade string
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&p); err != nil {
			falhar(err)
			return true
		}
		if len(p.Titulo) > 120 || len(p.Texto) > 1000 {
			falhar(fmt.Errorf("texto grande demais"))
			return true
		}
		if err := notificarCelular(p.Titulo, p.Texto, p.Prioridade); err != nil {
			falhar(err)
			return true
		}
		responderJSON(w, map[string]any{"ok": true})
	case "prefs-salvar", "prefs-restaurar":
		var p struct{ Impressora string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&p); err != nil {
			falhar(err)
			return true
		}
		var err error
		if acao == "prefs-salvar" {
			err = prefsSalvar(p.Impressora)
		} else {
			err = prefsRestaurar(p.Impressora)
		}
		if err != nil {
			falhar(err)
			return true
		}
		responderJSON(w, map[string]any{"ok": true, "prefs": prefsInfo()})
	default:
		return false
	}
	return true
}
