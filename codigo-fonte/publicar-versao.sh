#!/bin/bash
# Publica a versão N no GitHub (instalador + versao.json + código-fonte)
# uso: bash publicar-versao.sh N "notas" [--sem-automatica]
set -e
N="$1"; NOTAS="${2:-}"; AUTO=1
[ "$3" = "--sem-automatica" ] && AUTO=0
bash /home/claude/gerar-versao.sh "$N" "$NOTAS"
bash /home/claude/guardar-codigo.sh
R=/home/claude/painel-carpa-atualizacoes
cp "/home/claude/v$N/Instalar-Painel-Carpa-v$N.exe" "$R/"
[ $AUTO = 1 ] && cp "/home/claude/v$N/versao.json" "$R/versao.json"
cd "$R"
# guarda só as 2 últimas versões do instalador (para dar para voltar)
ls Instalar-Painel-Carpa-v*.exe | sort -V | head -n -2 | xargs -r git rm -q
git add -A
git -c user.name=Claude -c user.email=noreply@anthropic.com commit -q -m "Painel Carpa v$N" -m "$NOTAS"
git -c push.negotiate=true push -q origin main
git log --oneline | head -1
