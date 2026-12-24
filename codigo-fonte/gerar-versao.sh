#!/bin/bash
# Gera Painel Carpa.exe + instalador da versão N e o versao.json
# uso: bash gerar-versao.sh N "notas"
set -e
N="$1"; NOTAS="${2:-}"
[ -n "$N" ] || { echo "uso: gerar-versao.sh N notas"; exit 1; }
source /home/claude/env.sh
rm -rf /home/claude/pacote && mkdir -p /home/claude/pacote/Painel-Carpa
cd /home/claude/painelexe
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.versaoPainel=$N" -o "/home/claude/pacote/Painel-Carpa/Painel Carpa.exe" .
bash /home/claude/build.sh
cd /home/claude/instalador
rm -rf arquivos && cp -r /home/claude/pacote/Painel-Carpa arquivos
[ -f go.mod ] || printf 'module instalador\n\ngo 1.24\n' > go.mod
mkdir -p /home/claude/v$N
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o "/home/claude/v$N/Instalar-Painel-Carpa-v$N.exe" .
SHA=$(sha256sum "/home/claude/v$N/Instalar-Painel-Carpa-v$N.exe" | cut -d' ' -f1)
python3 - "$N" "$SHA" "$NOTAS" > "/home/claude/v$N/versao.json" <<'PY'
import json,sys
n,sha,notas=sys.argv[1:4]
print(json.dumps({"versao":int(n),"arquivo":f"https://raw.githubusercontent.com/gbrogio/painel-carpa-atualizacoes/main/Instalar-Painel-Carpa-v{n}.exe","sha256":sha,"notas":notas},ensure_ascii=False,indent=2))
PY
ls -la "/home/claude/v$N"
