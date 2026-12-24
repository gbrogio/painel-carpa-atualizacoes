//go:build windows

// Instalar-Painel-Carpa.exe
// Copia o Painel Carpa para C:\Painel-Carpa (ou para a pasta onde ele já roda) e
// abre o instalador (instalar.ps1 -Janela), que cria atalhos, tarefa e abre o painel.
//   /silencioso : usado pela atualização automática — sem janelas; espera o painel
//                 fechar, copia os arquivos e abre o painel de novo.
// Fotos e dados do usuário (config.json, estoque.json, audiovisual.json...) não são tocados.
package main

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed all:arquivos
var arquivos embed.FS

const pastaPadrao = `C:\Painel-Carpa`

var (
	silencioso bool
	logArq     *os.File
	user32     = syscall.NewLazyDLL("user32.dll")
	pMsgBox    = user32.NewProc("MessageBoxW")
)

const createNoWindow = 0x08000000

func logar(f string, a ...any) {
	if logArq != nil {
		fmt.Fprintf(logArq, time.Now().Format("2006-01-02 15:04:05")+" "+f+"\r\n", a...)
	}
}

func caixa(msg string, erro bool) {
	if silencioso {
		logar("%s", msg)
		return
	}
	t, _ := syscall.UTF16PtrFromString("Painel Carpa")
	m, _ := syscall.UTF16PtrFromString(msg)
	icone := uintptr(0x40)
	if erro {
		icone = 0x10
	}
	pMsgBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), icone)
}

func powershell() string {
	p := filepath.Join(os.Getenv("WINDIR"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return "powershell.exe"
}

func semJanela(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return c
}

// pasta de onde roda o Painel Carpa.exe agora (se estiver aberto)
func pastaDoQueRoda() string {
	out, err := semJanela(exec.Command(powershell(), "-NoProfile", "-Command",
		"(Get-Process -Name 'Painel Carpa' -ErrorAction SilentlyContinue | Select-Object -First 1).Path")).Output()
	if err != nil {
		return ""
	}
	p := strings.TrimSpace(string(out))
	if p == "" {
		return ""
	}
	return filepath.Dir(p)
}

func painelRodando() bool {
	out, err := semJanela(exec.Command("tasklist", "/FI", "IMAGENAME eq Painel Carpa.exe", "/NH")).Output()
	return err == nil && strings.Contains(strings.ToLower(string(out)), "painel carpa.exe")
}

// fecha o painel (espera ele sair sozinho; depois força)
func fecharPainel(espera time.Duration) {
	limite := time.Now().Add(espera)
	for painelRodando() && time.Now().Before(limite) {
		time.Sleep(500 * time.Millisecond)
	}
	if painelRodando() {
		logar("forçando o fechamento do painel")
		_ = semJanela(exec.Command("taskkill", "/IM", "Painel Carpa.exe", "/F")).Run()
		time.Sleep(1500 * time.Millisecond)
	}
}

func copiar(destino string) (int, error) {
	n := 0
	err := fs.WalkDir(arquivos, "arquivos", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, "arquivos"), "/")
		if rel == "" {
			return os.MkdirAll(destino, 0o755)
		}
		alvo := filepath.Join(destino, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(alvo, 0o755)
		}
		// fotos do audiovisual: só as que ainda não existem (as do usuário ficam)
		if strings.HasPrefix(rel, "audiovisual/fotos/") {
			if _, err := os.Stat(alvo); err == nil {
				return nil
			}
		}
		src, err := arquivos.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		tmp := alvo + ".novo"
		dst, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if _, err := io.Copy(dst, src); err != nil {
			dst.Close()
			os.Remove(tmp)
			return err
		}
		dst.Close()
		// o .exe antigo pode estar preso por alguns segundos: tenta de novo
		var e error
		for i := 0; i < 20; i++ {
			if e = os.Rename(tmp, alvo); e == nil {
				break
			}
			if i == 5 {
				_ = os.Rename(alvo, alvo+".velho")
			}
			time.Sleep(500 * time.Millisecond)
		}
		if e != nil {
			os.Remove(tmp)
			return fmt.Errorf("%s: %v", rel, e)
		}
		os.Remove(alvo + ".velho")
		n++
		return nil
	})
	return n, err
}

func main() {
	for _, a := range os.Args[1:] {
		if strings.EqualFold(strings.TrimLeft(a, "-/"), "silencioso") {
			silencioso = true
		}
	}
	if silencioso {
		pasta := filepath.Join(os.TempDir(), "Painel-Carpa-atualizacao")
		_ = os.MkdirAll(pasta, 0o755)
		logArq, _ = os.OpenFile(filepath.Join(pasta, "instalador.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		defer logArq.Close()
		logar("início da instalação silenciosa")
	}
	destino := pastaDoQueRoda()
	if destino == "" {
		destino = pastaPadrao
	}
	logar("pasta: %s", destino)
	if silencioso {
		fecharPainel(40 * time.Second)
	} else {
		fecharPainel(3 * time.Second)
	}
	n, err := copiar(destino)
	if err != nil {
		caixa("Não consegui copiar os arquivos do Painel Carpa:\n"+err.Error(), true)
		if silencioso {
			// tenta abrir o painel que já estava lá
			_ = exec.Command(filepath.Join(destino, "Painel Carpa.exe")).Start()
		}
		return
	}
	logar("%d arquivos copiados", n)
	if silencioso {
		c := exec.Command(filepath.Join(destino, "Painel Carpa.exe"))
		c.Dir = destino
		if err := c.Start(); err != nil {
			logar("não abriu o painel: %v", err)
		}
		logar("pronto")
		return
	}
	c := exec.Command(powershell(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-WindowStyle", "Hidden",
		"-File", filepath.Join(destino, "instalar.ps1"), "-Janela")
	c.Dir = destino
	semJanela(c)
	if err := c.Start(); err != nil {
		caixa("Os arquivos foram copiados para "+destino+", mas não consegui abrir o instalador:\n"+err.Error(), true)
	}
}
