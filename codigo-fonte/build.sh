#!/bin/bash
# Copia /home/claude/src -> pacote, com BOM+CRLF nos .ps1/.txt e CRLF nos .bat/.vbs (pastas vão inteiras)
set -e
S=/home/claude/src
D=/home/claude/pacote/Painel-Carpa
mkdir -p "$D"
for f in "$S"/*; do
  n=$(basename "$f")
  if [ -d "$f" ]; then rm -rf "$D/$n"; cp -r "$f" "$D/$n"; continue; fi
  case "$n" in
    *.ps1|*.txt) { printf '\xEF\xBB\xBF'; sed 's/^\xEF\xBB\xBF//; s/\r$//; s/$/\r/' "$f"; } > "$D/$n" ;;
    *.bat|*.vbs) sed 's/\r$//; s/$/\r/' "$f" > "$D/$n" ;;
    *) cp "$f" "$D/$n" ;;
  esac
done
echo "ok: $(find "$D" -type f | wc -l) arquivos"
