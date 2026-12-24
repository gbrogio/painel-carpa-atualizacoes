@echo off
rem Zera o estoque da grafica e cadastra a contagem de 24/12/2026 (roda uma vez so)
powershell -NoProfile -ExecutionPolicy Bypass -STA -Command "$f='%~f0'; $s=[IO.File]::ReadAllText($f,[Text.Encoding]::UTF8); $i=$s.IndexOf('#PS#'+'INICIO'); Invoke-Expression $s.Substring($i)"
exit /b
#PS#INICIO
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
function Caixa($msg, $botoes = 'OK', $icone = 'Information') {
    return [System.Windows.Forms.MessageBox]::Show($msg, 'Zerar estoque da gráfica', $botoes, $icone)
}
try {
    # ---------- onde está o painel ----------
    $pastas = @()
    try { $pastas += Split-Path -Parent $f } catch {}
    $pastas += 'C:\Painel-Carpa'
    $exe = Get-Process -Name 'Painel Carpa' -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($exe -and $exe.Path) { $pastas = @(Split-Path -Parent $exe.Path) + $pastas }
    $Dir = $null
    foreach ($p in $pastas) { if ($p -and (Test-Path -LiteralPath (Join-Path $p 'Painel Carpa.exe'))) { $Dir = $p; break } }
    if (-not $Dir) { Caixa "Não encontrei a pasta do Painel Carpa (procurei em C:\Painel-Carpa).`nCopie este arquivo para dentro da pasta do painel e rode de novo." 'OK' 'Error' | Out-Null; return }

    $marca = Join-Path $Dir 'estoque-zerado-2026-12.txt'
    if (Test-Path -LiteralPath $marca) {
        Caixa "Este script já rodou neste PC em $((Get-Content -LiteralPath $marca -Raw).Trim()).`nPara não apagar o que foi lançado depois, ele não roda de novo." 'OK' 'Warning' | Out-Null
        return
    }

    # ---------- Central de Estudos aberta? (ela guardaria a lista antiga por cima) ----------
    $central = Get-Process -Name msedge -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowTitle -like 'Central de Estudos*' }
    if ($central) {
        Caixa 'Feche a janela da Central de Estudos antes de continuar e clique em OK.' | Out-Null
    }

    $hoje = Get-Date -Format 'yyyy-MM-dd'
    $agora = Get-Date -Format 'yyyy-MM-dd HH:mm'
    $motivo = 'Estoque inicial — contagem de ' + (Get-Date -Format 'dd/MM/yyyy')

    # ---------- o que vai entrar ----------
    # [nome padrão, regra para achar o material que já existe, quantidade, unidade, capacidade da espiral]
    $contagem = @(
        @('Papel fotográfico 230 g A4', 'fotogr', (18 + 6 * 20), 'folhas', 0),
        @('Sulfite 75 g A4', 'sulfite', (6 * 500), 'folhas', 0),
        @('Acrílico (capa transparente A4)', 'acr[ií]lico|transparente', (16 + 50 + 1), 'unidades', 0),
        @('Tinta amarela', 'tinta.*amarel', (375 + 25 + 15), 'ml', 0),
        @('Tinta magenta', 'tinta.*magenta', (375 + 25 + 15), 'ml', 0),
        @('Tinta ciano', 'tinta.*(ciano|azul|cyan)', (375 + 25), 'ml', 0),
        @('Tinta preta', 'tinta.*(preta|preto|black)', (250 + 25 + 15), 'ml', 0),
        @('Espiral 7 mm', 'espiral\D*0?7\s*mm', 50, 'unidades', 25),
        @('Espiral 12 mm', 'espiral\D*12\s*mm', 49, 'unidades', 70),
        @('Espiral 20 mm', 'espiral\D*20\s*mm', (70 + 50), 'unidades', 136),
        @('Espiral 25 mm', 'espiral\D*25\s*mm', (14 * 3), 'unidades', 160),
        @('Espiral 33 mm', 'espiral\D*33\s*mm', (27 + 12), 'unidades', 250),
        @('Espiral 40 mm', 'espiral\D*40\s*mm', 6, 'unidades', 350),
        @('Espiral 50 mm', 'espiral\D*50\s*mm', 5, 'unidades', 450)
    )

    # ---------- livros que já estão prontos no estoque ----------
    $cfg = $null
    try { $cfg = Get-Content -LiteralPath (Join-Path $Dir 'config.json') -Raw -Encoding UTF8 | ConvertFrom-Json } catch {}
    $titulos = @()
    try { $titulos += (Get-Content -LiteralPath (Join-Path $Dir 'catalogo.json') -Raw -Encoding UTF8 | ConvertFrom-Json).itens | ForEach-Object { [pscustomobject]@{ lang = $_.lang; titulo = $_.titulo } } } catch {}
    try { $titulos += (Get-Content -LiteralPath (Join-Path $Dir 'catalogo-apoio.json') -Raw -Encoding UTF8 | ConvertFrom-Json).itens | ForEach-Object { [pscustomobject]@{ lang = $_.lang; titulo = $_.titulo } } } catch {}
    if ($cfg -and $cfg.PastaDestino) {
        try {
            $reg = Get-Content -LiteralPath (Join-Path $cfg.PastaDestino 'Imprenta LGCCC\baixados.json') -Raw -Encoding UTF8 | ConvertFrom-Json
            foreach ($pr in $reg.PSObject.Properties) { $titulos = @([pscustomobject]@{ lang = $pr.Value.lang; titulo = $pr.Value.titulo }) + $titulos }
        } catch {}
    }
    function Achar-Livro($lang, $mes, $ano, $parte, $romano, $reserva) {
        foreach ($t in $titulos) {
            $x = [string]$t.titulo
            if (($t.lang -eq $lang -or -not $t.lang) -and $x -match $mes -and $x -match $ano -and
                ($x -match "(?i)parte\s*$parte\b" -or $x -match "(?i)\b$parte\s*(ª|a|º)?\s*parte" -or $x -match "(?i)parte\s*$romano\b" -or $x -match "(?i)\bpart\s*$parte\b")) { return $x }
        }
        return $reserva
    }
    $livroES = Achar-Livro 'es' '(?i)mayo' '2026' '1' 'I' 'Estudios de las Escrituras — mayo 2026 (parte 1)'
    $livroPT = Achar-Livro 'pt' '(?i)dezembro' '2025' '3' 'III' 'Estudos das Escrituras — dezembro 2025 (parte 3)'
    $formato = 'A5 argolado (cortado)'

    $resumo = "Vai ZERAR no estoque da gráfica:`n  • entradas e saídas de material, livros feitos, entregas, ofertas e os preços`n" +
        "  (os estudos baixados e o resto do painel não mudam; fica uma cópia do estoque antigo)`n`nE cadastrar:`n" +
        (($contagem | ForEach-Object { '  • ' + $_[0] + ': ' + $_[2] + ' ' + $_[3] }) -join "`n") +
        "`n  • Livros prontos: 4 × $livroES`n  • Livros prontos: 3 × $livroPT`n`nContinuar?"
    if ((Caixa $resumo 'YesNo' 'Question') -ne 'Yes') { Caixa 'Nada foi mudado.' | Out-Null; return }

    # ---------- lê o estoque atual e guarda uma cópia ----------
    $arq = Join-Path $Dir 'estoque.json'
    $est = $null
    if (Test-Path -LiteralPath $arq) {
        Copy-Item -LiteralPath $arq -Destination (Join-Path $Dir ('estoque-antes-de-zerar-' + (Get-Date -Format 'yyyy-MM-dd-HHmm') + '.json')) -Force
        $est = Get-Content -LiteralPath $arq -Raw -Encoding UTF8 | ConvertFrom-Json
    }
    if (-not $est) { $est = [pscustomobject]@{ espirais2 = $true; espirais3 = $true } }
    $mats = @()
    if ($est.PSObject.Properties['materiais'] -and $est.materiais) { $mats = @($est.materiais) }

    function Novo-Id { (Get-Date -Format 'yyMMddHHmmss') + ([guid]::NewGuid().ToString('N').Substring(0, 12)) }
    function Por($o, $k, $v) { if ($o.PSObject.Properties[$k]) { $o.$k = $v } else { $o | Add-Member -NotePropertyName $k -NotePropertyValue $v -Force } }

    # zera os preços de todos os materiais
    foreach ($m in $mats) { Por $m 'precoPacote' 0 }

    $movs = @()
    foreach ($c in $contagem) {
        $m = $mats | Where-Object { [string]$_.nome -match "(?i)$($c[1])" } | Select-Object -First 1
        if (-not $m) {
            $m = [pscustomobject]@{ id = (Novo-Id); nome = $c[0]; unidade = $c[3]; minimo = 0; precoPacote = 0; qtdPacote = 1 }
            if ($c[4] -gt 0) { Por $m 'capacidade' $c[4] }
            $mats += $m
        }
        $movs += [pscustomobject]@{ id = (Novo-Id); data = $hoje; material = [string]$m.nome; tipo = 'Entrada'; qtd = $c[2]; motivo = $motivo; criado = $agora }
    }
    $livros = @(
        [pscustomobject]@{ id = (Novo-Id); data = $hoje; livro = $livroES; formato = $formato; tipo = 'Produzido'; qtd = 4; custo = 0; obs = $motivo; criado = $agora },
        [pscustomobject]@{ id = (Novo-Id); data = $hoje; livro = $livroPT; formato = $formato; tipo = 'Produzido'; qtd = 3; custo = 0; obs = $motivo; criado = $agora }
    )
    Por $est 'materiais' @($mats)
    Por $est 'movimentos' @($movs)
    Por $est 'livros' @($livros)
    Por $est 'ofertas' @()

    $json = ConvertTo-Json -InputObject $est -Depth 30
    $tmp = $arq + '.tmp'
    [IO.File]::WriteAllText($tmp, $json, (New-Object System.Text.UTF8Encoding($false)))
    Move-Item -LiteralPath $tmp -Destination $arq -Force
    Set-Content -LiteralPath $marca -Value (Get-Date -Format 'dd/MM/yyyy HH:mm') -Encoding UTF8

    Caixa ("Pronto! Estoque zerado e contagem cadastrada.`n`nLivros prontos:`n  • 4 × $livroES`n  • 3 × $livroPT`n`nAbra a Central de Estudos › Estoque para conferir.`nUma cópia do estoque antigo ficou na pasta do painel (estoque-antes-de-zerar-...json).") | Out-Null
} catch {
    Caixa ("Deu erro e nada foi mudado:`n" + $_.Exception.Message) 'OK' 'Error' | Out-Null
}
