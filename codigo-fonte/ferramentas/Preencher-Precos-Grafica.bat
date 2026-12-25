@echo off
rem Preenche os precos (custo por unidade) dos materiais da grafica no estoque do Painel Carpa
powershell -NoProfile -ExecutionPolicy Bypass -STA -Command "$f='%~f0'; $s=[IO.File]::ReadAllText($f,[Text.Encoding]::UTF8); $i=$s.IndexOf('#PS#'+'INICIO'); Invoke-Expression $s.Substring($i)"
exit /b
#PS#INICIO
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
function Caixa($msg, $botoes = 'OK', $icone = 'Information') {
    return [System.Windows.Forms.MessageBox]::Show($msg, 'Preços da gráfica', $botoes, $icone)
}
try {
    $pastas = @()
    try { $pastas += Split-Path -Parent $f } catch {}
    $pastas += 'C:\Painel-Carpa'
    $exe = Get-Process -Name 'Painel Carpa' -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($exe -and $exe.Path) { $pastas = @(Split-Path -Parent $exe.Path) + $pastas }
    $Dir = $null
    foreach ($p in $pastas) { if ($p -and (Test-Path -LiteralPath (Join-Path $p 'Painel Carpa.exe'))) { $Dir = $p; break } }
    if (-not $Dir) { Caixa "Não encontrei a pasta do Painel Carpa (procurei em C:\Painel-Carpa).`nCopie este arquivo para dentro da pasta do painel e rode de novo." 'OK' 'Error' | Out-Null; return }
    $arq = Join-Path $Dir 'estoque.json'
    if (-not (Test-Path -LiteralPath $arq)) { Caixa 'Não achei o estoque (estoque.json) na pasta do painel.' 'OK' 'Error' | Out-Null; return }

    $central = Get-Process -Name msedge -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowTitle -like 'Central de Estudos*' }
    if ($central) { Caixa 'Feche a janela da Central de Estudos antes de continuar e clique em OK.' | Out-Null }

    # [nome padrão, regra para achar o material, preço do pacote (R$), quantidade no pacote, unidade, capacidade, de onde veio]
    $precos = @(
        @('Sulfite 75 g A4', 'sulfite', 37.00, 500, 'folhas', 0, 'resma Report 500 folhas'),
        @('Papel fotográfico 230 g A4', 'fotogr', 157.80, 400, 'folhas', 0, '2 pacotes de 200 (Evolut)'),
        @('Acrílico (capa transparente A4)', 'acr[ií]lico|transparente', 78.00, 100, 'unidades', 0, 'Cristal Line 100 un. (Nagare)'),
        @('Tinta preta', 'tinta.*(preta|preto|black)', 112.25, 1000, 'ml', 0, 'kit InkTec 4 x 1 L por R$ 449'),
        @('Tinta ciano', 'tinta.*(ciano|azul|cyan)', 112.25, 1000, 'ml', 0, 'kit InkTec 4 x 1 L por R$ 449'),
        @('Tinta magenta', 'tinta.*magenta', 112.25, 1000, 'ml', 0, 'kit InkTec 4 x 1 L por R$ 449'),
        @('Tinta amarela', 'tinta.*amarel', 112.25, 1000, 'ml', 0, 'kit InkTec 4 x 1 L por R$ 449'),
        @('Espiral 7 mm', 'espiral\D*0?7\s*mm', 24.90, 100, 'unidades', 25, 'pacote 100 un. (Lassane)'),
        @('Espiral 12 mm', 'espiral\D*12\s*mm', 33.90, 100, 'unidades', 70, 'pacote 100 un. (Lassane)'),
        @('Espiral 20 mm', 'espiral\D*20\s*mm', 34.99, 80, 'unidades', 136, 'pacote 80 un. (Click Suprimentos)'),
        @('Espiral 25 mm', 'espiral\D*25\s*mm', 34.99, 48, 'unidades', 160, 'pacote 48 un.'),
        @('Espiral 33 mm', 'espiral\D*33\s*mm', 34.99, 27, 'unidades', 250, 'pacote 27 un.'),
        @('Espiral 40 mm', 'espiral\D*40\s*mm', 52.66, 18, 'unidades', 350, 'pacote 18 un. (Plastyline)'),
        @('Espiral 50 mm', 'espiral\D*50\s*mm', 52.66, 12, 'unidades', 450, 'pacote 12 un. (Plastyline)')
    )
    $cultura = [Globalization.CultureInfo]'pt-BR'
    $linhas = $precos | ForEach-Object { '  • ' + $_[0] + ': R$ ' + $_[2].ToString('N2', $cultura) + ' / ' + $_[3] + ' = R$ ' + ($_[2] / $_[3]).ToString('N4', $cultura) + ' por ' + ($(if ($_[4] -eq 'ml') { 'ml' } elseif ($_[4] -eq 'folhas') { 'folha' } else { 'unidade' })) }
    if ((Caixa ("Vai colocar estes preços no estoque da gráfica (só os preços; quantidades e lançamentos não mudam):`n`n" + ($linhas -join "`n") + "`n`nContinuar?") 'YesNo' 'Question') -ne 'Yes') { Caixa 'Nada foi mudado.' | Out-Null; return }

    Copy-Item -LiteralPath $arq -Destination (Join-Path $Dir ('estoque-antes-dos-precos-' + (Get-Date -Format 'yyyy-MM-dd-HHmm') + '.json')) -Force
    $est = Get-Content -LiteralPath $arq -Raw -Encoding UTF8 | ConvertFrom-Json
    $mats = @()
    if ($est.PSObject.Properties['materiais'] -and $est.materiais) { $mats = @($est.materiais) }
    function Novo-Id { (Get-Date -Format 'yyMMddHHmmss') + ([guid]::NewGuid().ToString('N').Substring(0, 12)) }
    function Por($o, $k, $v) { if ($o.PSObject.Properties[$k]) { $o.$k = $v } else { $o | Add-Member -NotePropertyName $k -NotePropertyValue $v -Force } }
    $novos = 0
    foreach ($c in $precos) {
        $m = $mats | Where-Object { [string]$_.nome -match "(?i)$($c[1])" } | Select-Object -First 1
        if (-not $m) {
            $m = [pscustomobject]@{ id = (Novo-Id); nome = $c[0]; unidade = $c[4]; minimo = 0; precoPacote = 0; qtdPacote = 1 }
            if ($c[5] -gt 0) { Por $m 'capacidade' $c[5] }
            $mats += $m; $novos++
        }
        Por $m 'precoPacote' ([double]$c[2])
        Por $m 'qtdPacote' ([double]$c[3])
    }
    Por $est 'materiais' @($mats)
    $json = ConvertTo-Json -InputObject $est -Depth 30
    $tmp = $arq + '.tmp'
    [IO.File]::WriteAllText($tmp, $json, (New-Object System.Text.UTF8Encoding($false)))
    Move-Item -LiteralPath $tmp -Destination $arq -Force
    Caixa ("Pronto! Preços cadastrados em $($precos.Count) materiais" + $(if ($novos) { " ($novos novos)" } else { '' }) + ".`n`nAbra a Central de Estudos › Estoque para conferir.`nUma cópia de antes ficou na pasta do painel (estoque-antes-dos-precos-...json).") | Out-Null
} catch {
    Caixa ("Deu erro e nada foi mudado:`n" + $_.Exception.Message) 'OK' 'Error' | Out-Null
}
