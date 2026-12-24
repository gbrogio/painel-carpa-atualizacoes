//go:build windows

package main

// Atualização automática: de 6 em 6 horas (e quando pedem pelo botão) olha no
// GitHub se tem versão nova; se tiver, baixa o instalador, confere o SHA-256,
// espera a Central e o Audiovisual fecharem e instala em silêncio. O painel reabre sozinho.
// Para desligar: crie o arquivo sem-atualizacao-automatica.txt na pasta do painel.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var versaoPainel = "0" // trocado na hora de compilar: -ldflags "-X main.versaoPainel=N"

const urlManifesto = "https://raw.githubusercontent.com/gbrogio/painel-carpa-atualizacoes/main/versao.json"

var (
	muVersao    sync.Mutex
	verificando bool
	resultado   string
	ultimaVerif string
)

func atualizacaoDesligada() bool {
	return existe(filepath.Join(dir, "sem-atualizacao-automatica.txt"))
}

func numeroVersao() int {
	n, _ := strconv.Atoi(versaoPainel)
	return n
}

func estadoVersao() map[string]any {
	muVersao.Lock()
	defer muVersao.Unlock()
	return map[string]any{"versao": numeroVersao(), "automatica": !atualizacaoDesligada(), "verificando": verificando,
		"resultado": resultado, "ultimaVerificacao": ultimaVerif}
}

func logAtualizacao(msg string) {
	f, err := os.OpenFile(filepath.Join(dir, "atualizacao.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s v%s %s\r\n", time.Now().Format("2006-01-02 15:04:05"), versaoPainel, msg)
}

func anotarVerif(res string) {
	muVersao.Lock()
	resultado = res
	ultimaVerif = time.Now().Format("02/01/2006 15:04")
	muVersao.Unlock()
	logAtualizacao(res)
}

func iniciarAtualizador() {
	go func() {
		time.Sleep(2 * time.Minute)
		for {
			if !atualizacaoDesligada() {
				verificarAtualizacao()
			}
			time.Sleep(6 * time.Hour)
		}
	}()
}

func verificarAgora() {
	muVersao.Lock()
	ja := verificando
	muVersao.Unlock()
	if !ja {
		go verificarAtualizacao()
	}
}

type manifesto struct {
	Versao  int    `json:"versao"`
	Arquivo string `json:"arquivo"`
	Sha256  string `json:"sha256"`
	Notas   string `json:"notas"`
}

func verificarAtualizacao() {
	muVersao.Lock()
	if verificando {
		muVersao.Unlock()
		return
	}
	verificando = true
	muVersao.Unlock()
	defer func() {
		muVersao.Lock()
		verificando = false
		muVersao.Unlock()
	}()

	cl := http.Client{Timeout: 30 * time.Second}
	resp, err := cl.Get(urlManifesto + "?t=" + strconv.FormatInt(time.Now().Unix(), 10))
	if err != nil {
		anotarVerif("sem internet agora; tenta de novo mais tarde")
		return
	}
	var m manifesto
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&m)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 {
		anotarVerif("não consegui ler a versão nova")
		return
	}
	if m.Versao <= numeroVersao() {
		anotarVerif("está na versão mais nova")
		return
	}
	if !strings.HasPrefix(m.Arquivo, "https://raw.githubusercontent.com/gbrogio/painel-carpa-atualizacoes/") && !strings.HasPrefix(m.Arquivo, "https://github.com/gbrogio/painel-carpa-atualizacoes/") {
		anotarVerif("endereço da versão nova inválido")
		return
	}
	anotarVerif(fmt.Sprintf("baixando a versão %d…", m.Versao))
	pasta := filepath.Join(os.TempDir(), "Painel-Carpa-atualizacao")
	_ = os.MkdirAll(pasta, 0o755)
	destino := filepath.Join(pasta, fmt.Sprintf("Instalar-Painel-Carpa-v%d.exe", m.Versao))
	if err := baixar(m.Arquivo, destino, m.Sha256); err != nil {
		anotarVerif("não consegui baixar a versão nova: " + err.Error())
		return
	}
	anotarVerif(fmt.Sprintf("instalando a versão %d — o painel reabre sozinho", m.Versao))
	// espera a Central e o Audiovisual fecharem (para não perder nada que esteja aberto)
	for appsAbertos() {
		time.Sleep(30 * time.Second)
	}
	c := exec.Command(destino, "/silencioso")
	c.Dir = pasta
	if err := c.Start(); err != nil {
		anotarVerif("não consegui abrir o instalador: " + err.Error())
		return
	}
	logAtualizacao(fmt.Sprintf("instalador da v%d aberto; fechando o painel", m.Versao))
	for _, h := range janelasGadget() {
		pPostMessageW.Call(h, wmClose, 0, 0)
	}
	time.Sleep(1500 * time.Millisecond)
	os.Exit(0)
}

func baixar(url, destino, sha string) error {
	cl := http.Client{Timeout: 10 * time.Minute}
	resp, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	tmp := destino + ".parcial"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 200<<20))
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if sha != "" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sha) {
		os.Remove(tmp)
		return fmt.Errorf("o arquivo baixado veio diferente (SHA-256)")
	}
	os.Remove(destino)
	return os.Rename(tmp, destino)
}
