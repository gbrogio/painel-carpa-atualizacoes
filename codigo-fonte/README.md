# Código-fonte do Painel Carpa

- `painelexe/` — o programa do painel (Go): servidor local, gadget, Central de Estudos
  (montagem dos PDFs, kit de marcadores, impressão), estoque, Audiovisual e atualização automática.
- `instalador/` — o `Instalar-Painel-Carpa.exe` (embute a pasta `arquivos/`, montada pelo `gerar-versao.sh`).
- `src/` — páginas (central.html, painel.html, audiovisual.html...) e scripts PowerShell que vão junto.
- `ferramentas/extrair-instalador.py` — tira de um instalador os arquivos que não ficam aqui
  (SumatraPDF.exe, pdfjs/, audiovisual/fotos): `python3 extrair-instalador.py Instalar-Painel-Carpa-vN.exe saida/`

Gerar uma versão: `bash gerar-versao.sh N "notas"`; publicar: `bash publicar-versao.sh N "notas"`.
As dependências Go (pdfcpu v0.9.1, go-webview2, x/text...) ficam em `../vendor-src` (veja o go.mod).
