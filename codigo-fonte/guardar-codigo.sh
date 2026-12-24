#!/bin/bash
# Copia o código-fonte para o repositório (pasta codigo-fonte)
set -e
R=/home/claude/painel-carpa-atualizacoes/codigo-fonte
rm -rf "$R" && mkdir -p "$R/painelexe" "$R/instalador" "$R/src" "$R/ferramentas"
cp /home/claude/painelexe/*.go /home/claude/painelexe/go.mod "$R/painelexe/"
cp /home/claude/instalador/main.go "$R/instalador/"
cp /home/claude/build.sh /home/claude/gerar-versao.sh /home/claude/publicar-versao.sh /home/claude/guardar-codigo.sh /home/claude/env.sh "$R/"
cp /home/claude/ferramentas/* "$R/ferramentas/" 2>/dev/null || true
cd /home/claude/src
for f in *; do
  case "$f" in SumatraPDF.exe|pdfjs|audiovisual) continue ;; esac
  cp -r "$f" "$R/src/"
done
mkdir -p "$R/src/audiovisual" && cp audiovisual/inicial.json "$R/src/audiovisual/"
cp /home/claude/ferramentas/LEIA-ME-CODIGO.md "$R/README.md" 2>/dev/null || true
echo "código guardado em $R"
