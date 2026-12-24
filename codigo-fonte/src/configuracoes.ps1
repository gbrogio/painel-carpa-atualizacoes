# =====================================================================
#  configuracoes.ps1  —  janela de Configurações do Painel Carpa
#  Abre pelo botão de engrenagem do painel.
# =====================================================================
$Dir = $PSScriptRoot
. (Join-Path $Dir 'config-comum.ps1')

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()

$cfg = Ler-Config $Dir
$fonte = New-Object System.Drawing.Font('Segoe UI', 9.5)

$form = New-Object System.Windows.Forms.Form
$form.Text = 'Painel Carpa — Configurações'
$form.Font = $fonte
$form.AutoScaleMode = 'Font'
$form.ClientSize = New-Object System.Drawing.Size(520, 560)
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedDialog'
$form.MaximizeBox = $false
$form.MinimizeBox = $false

$abas = New-Object System.Windows.Forms.TabControl
$abas.Location = New-Object System.Drawing.Point(10, 10)
$abas.Size = New-Object System.Drawing.Size(500, 490)
$form.Controls.Add($abas)

function Nova-Aba([string]$t) {
    $p = New-Object System.Windows.Forms.TabPage
    $p.Text = $t
    $p.Padding = New-Object System.Windows.Forms.Padding(10)
    $p.AutoScroll = $true
    $abas.TabPages.Add($p)
    return $p
}
function Rotulo($pai, [string]$t, [int]$x, [int]$y, [int]$w = 460, [bool]$negrito = $false) {
    $l = New-Object System.Windows.Forms.Label
    $l.Text = $t; $l.Location = New-Object System.Drawing.Point($x, $y); $l.Size = New-Object System.Drawing.Size($w, 20)
    if ($negrito) { $l.Font = New-Object System.Drawing.Font('Segoe UI', 9.5, [System.Drawing.FontStyle]::Bold) }
    $pai.Controls.Add($l); return $l
}
function Caixa($pai, [string]$valor, [int]$x, [int]$y, [int]$w = 460) {
    $t = New-Object System.Windows.Forms.TextBox
    $t.Text = [string]$valor; $t.Location = New-Object System.Drawing.Point($x, $y); $t.Size = New-Object System.Drawing.Size($w, 24)
    $pai.Controls.Add($t); return $t
}
function Marca($pai, [string]$t, [bool]$v, [int]$x, [int]$y, [int]$w = 220) {
    $c = New-Object System.Windows.Forms.CheckBox
    $c.Text = $t; $c.Checked = $v; $c.Location = New-Object System.Drawing.Point($x, $y); $c.Size = New-Object System.Drawing.Size($w, 24)
    $pai.Controls.Add($c); return $c
}
function Numero($pai, [int]$v, [int]$min, [int]$max, [int]$x, [int]$y) {
    $n = New-Object System.Windows.Forms.NumericUpDown
    $n.Minimum = $min; $n.Maximum = $max; $n.Value = [math]::Min($max, [math]::Max($min, $v))
    $n.Location = New-Object System.Drawing.Point($x, $y); $n.Size = New-Object System.Drawing.Size(80, 24)
    $pai.Controls.Add($n); return $n
}

# ---------------- Aba GERAL ----------------
$g = Nova-Aba 'Geral'
Rotulo $g 'Pasta onde os estudos são salvos' 10 12 460 $true | Out-Null
$txtPasta = Caixa $g $cfg.PastaDestino 10 36 300
$btnProc = New-Object System.Windows.Forms.Button
$btnProc.Text = 'Procurar...'; $btnProc.Location = New-Object System.Drawing.Point(318, 34); $btnProc.Size = New-Object System.Drawing.Size(80, 28)
$g.Controls.Add($btnProc)
$btnAbrir = New-Object System.Windows.Forms.Button
$btnAbrir.Text = 'Abrir'; $btnAbrir.Location = New-Object System.Drawing.Point(404, 34); $btnAbrir.Size = New-Object System.Drawing.Size(66, 28)
$g.Controls.Add($btnAbrir)
Rotulo $g 'Os arquivos vão para "Imprenta LGCCC" dentro dessa pasta.' 10 66 | Out-Null
$btnProc.Add_Click({
    $d = New-Object System.Windows.Forms.FolderBrowserDialog
    $d.Description = 'Escolha a pasta onde salvar o material da Imprenta'
    $d.ShowNewFolderButton = $true
    if ($txtPasta.Text -and (Test-Path -LiteralPath $txtPasta.Text)) { $d.SelectedPath = $txtPasta.Text }
    if ($d.ShowDialog() -eq 'OK') { $txtPasta.Text = $d.SelectedPath }
})
$btnAbrir.Add_Click({
    $p = $txtPasta.Text
    if ($p -and (Test-Path -LiteralPath $p)) {
        $imp = Join-Path $p 'Imprenta LGCCC'
        if (Test-Path -LiteralPath $imp) { $p = $imp }
        Start-Process explorer.exe -ArgumentList "`"$p`""
    }
})

Rotulo $g 'Idiomas para baixar' 10 102 460 $true | Out-Null
$chkPT = Marca $g 'Português (PT-BR)' ($cfg.Idiomas -contains 'pt') 10 126
$chkES = Marca $g 'Español (ES)' ($cfg.Idiomas -contains 'es') 240 126

Rotulo $g 'O que baixar' 10 164 460 $true | Out-Null
$secoesDef = @(
    @('estudios', 'Estudos'), @('libros', 'Livros (tomos)'), @('material', 'Material (dípticos, marcadores...)'),
    @('himnario', 'Hinário'), @('wmb', 'WMB'), @('estudios-tematicos', 'Estudos Temáticos')
)
$chkSec = @{}
$i = 0
foreach ($s in $secoesDef) {
    $x = 10 + 230 * ($i % 2); $y = 188 + 28 * [math]::Floor($i / 2)
    $chkSec[$s[0]] = Marca $g $s[1] ($cfg.Secoes -contains $s[0]) $x $y 225
    $i++
}
$chkCapa = Marca $g 'Salvar também a imagem de capa de cada item' ([bool]$cfg.BaixarImagemCapa) 10 284 460
Rotulo $g 'Outros sites' 10 320 460 $true | Out-Null
$chkAulas = Marca $g 'Aulas das Escrituras (materiais das crianças, PDF)' ([bool]$cfg.BaixarAulas) 10 344 460
$chkApoio = Marca $g 'Material de Apoyo (WMB): livros e mensagens em PDF' ([bool]$cfg.BaixarMaterialApoio) 10 372 460
$chkCRPJ = Marca $g 'Centro do Reino de Paz e Justiça: guias de emergência (PDF)' ([bool]$cfg.BaixarCRPJ) 10 400 460

# ---------------- Aba PAINEL ----------------
$p2 = Nova-Aba 'Painel'
Rotulo $p2 'Largura do painel (px)' 10 16 300 | Out-Null
$numLarg = Numero $p2 ([int]$cfg.LarguraPainel) 280 700 320 12
Rotulo $p2 'Atualizar os dados a cada (minutos)' 10 52 300 | Out-Null
$numInt = Numero $p2 ([int]$cfg.IntervaloMin) 5 120 320 48
Rotulo $p2 'Avisar quando o disco passar de (%)' 10 88 300 | Out-Null
$numAlerta = Numero $p2 ([int]$cfg.AlertaDiscoPct) 50 99 320 84
$chkIni = Marca $p2 'Abrir o painel quando o Windows ligar' ([bool]$cfg.AbrirAoIniciar) 10 124 460
Rotulo $p2 'A nova largura vale na próxima vez que o painel abrir.' 10 164 | Out-Null

# ---------------- Aba LINKS ----------------
$p3 = Nova-Aba 'Links'
$linksDef = @(
    @('SiteCarpa', 'Botão Carpa · site'),
    @('Imprenta', 'Botão Carpa · Imprenta (abre junto)'),
    @('YouTubeOficial', 'Botão YouTube oficial (Porto Rico)'),
    @('YouTubePT', 'Botão YouTube PT-BR (Brasil)'),
    @('Radio', 'Rádio em português'),
    @('Aulas', 'Aulas das Escrituras (site)'),
    @('YouTubeAulas', 'Aulas das Escrituras (YouTube)'),
    @('MaterialApoio', 'Material de Apoio (biblioteca)')
)
$txtLinks = @{}
$y = 8
foreach ($l in $linksDef) {
    Rotulo $p3 $l[1] 10 $y 440 $true | Out-Null
    $txtLinks[$l[0]] = Caixa $p3 $cfg.Links[$l[0]] 10 ($y + 20) 440
    $y += 50
}
Rotulo $p3 'Use endereços que começam com https://' 10 $y | Out-Null

# ---------------- Aba SATÉLITE ----------------
$p4 = Nova-Aba 'Satélite'
$satDef = @(
    @('Nome', 'Satélite'), @('Frequencia', 'Frequência (a usada)'), @('FreqOriginal', 'Frequência original'),
    @('SymbolRate', 'Symbol Rate'), @('FEC', 'FEC'), @('Polarizacao', 'Polarização'), @('AudioPT', 'Áudio em português'),
    @('AnelLNB', 'Anel do LNB'), @('Skew', 'Skew (texto)'), @('Azimute', 'Azimute'), @('Bussola', 'Azimute na bússola'),
    @('Elevacao', 'Elevação'), @('Local', 'Local'), @('Observacao', 'Observação')
)
$txtSat = @{}
$y = 12
foreach ($s in $satDef) {
    Rotulo $p4 $s[1] 10 ($y + 3) 150 | Out-Null
    $txtSat[$s[0]] = Caixa $p4 $cfg.Satelite[$s[0]] 165 $y 290
    $y += 30
}
Rotulo $p4 'Inclinação do desenho do LNB (graus)' 10 ($y + 3) 220 | Out-Null
$numSkew = Numero $p4 ([int]$cfg.Satelite.SkewGraus) -90 90 235 $y

# ---------------- Botões ----------------
$btnPadrao = New-Object System.Windows.Forms.Button
$btnPadrao.Text = 'Restaurar padrão'; $btnPadrao.Location = New-Object System.Drawing.Point(10, 514); $btnPadrao.Size = New-Object System.Drawing.Size(130, 32)
$form.Controls.Add($btnPadrao)
$btnCancelar = New-Object System.Windows.Forms.Button
$btnCancelar.Text = 'Cancelar'; $btnCancelar.Location = New-Object System.Drawing.Point(300, 514); $btnCancelar.Size = New-Object System.Drawing.Size(100, 32)
$btnCancelar.DialogResult = 'Cancel'
$form.Controls.Add($btnCancelar)
$btnSalvar = New-Object System.Windows.Forms.Button
$btnSalvar.Text = 'Salvar'; $btnSalvar.Location = New-Object System.Drawing.Point(410, 514); $btnSalvar.Size = New-Object System.Drawing.Size(100, 32)
$form.Controls.Add($btnSalvar)
$form.AcceptButton = $btnSalvar
$form.CancelButton = $btnCancelar

$btnPadrao.Add_Click({
    $r = [System.Windows.Forms.MessageBox]::Show('Voltar links, satélite e opções do painel para o padrão? (A pasta dos estudos é mantida.)', 'Restaurar padrão', 'YesNo', 'Question')
    if ($r -ne 'Yes') { return }
    $d = Config-Padrao
    $chkPT.Checked = $true; $chkES.Checked = $true
    foreach ($k in $chkSec.Keys) { $chkSec[$k].Checked = $true }
    $chkCapa.Checked = $true; $chkAulas.Checked = $true; $chkApoio.Checked = $true; $chkCRPJ.Checked = $true
    $numLarg.Value = $d.LarguraPainel; $numInt.Value = $d.IntervaloMin; $numAlerta.Value = $d.AlertaDiscoPct; $chkIni.Checked = $true
    foreach ($k in $txtLinks.Keys) { $txtLinks[$k].Text = $d.Links[$k] }
    foreach ($k in $txtSat.Keys) { $txtSat[$k].Text = $d.Satelite[$k] }
    $numSkew.Value = $d.Satelite.SkewGraus
})

$btnSalvar.Add_Click({
    # validações
    if (-not $txtPasta.Text -or -not (Test-Path -LiteralPath $txtPasta.Text)) {
        [System.Windows.Forms.MessageBox]::Show('Escolha uma pasta que exista para os estudos.', 'Configurações', 'OK', 'Warning') | Out-Null
        $abas.SelectedIndex = 0; return
    }
    if (-not $chkPT.Checked -and -not $chkES.Checked) {
        [System.Windows.Forms.MessageBox]::Show('Marque pelo menos um idioma.', 'Configurações', 'OK', 'Warning') | Out-Null
        $abas.SelectedIndex = 0; return
    }
    foreach ($k in $txtLinks.Keys) {
        if ($txtLinks[$k].Text -notmatch '^https?://\S+$') {
            [System.Windows.Forms.MessageBox]::Show("O link '$k' precisa começar com https://", 'Configurações', 'OK', 'Warning') | Out-Null
            $abas.SelectedIndex = 2; $txtLinks[$k].Focus(); return
        }
    }
    $intervaloAntes = [int]$cfg.IntervaloMin
    $iniAntes = [bool]$cfg.AbrirAoIniciar

    $cfg.PastaDestino = $txtPasta.Text
    $cfg.Idiomas = @(); if ($chkPT.Checked) { $cfg.Idiomas += 'pt' }; if ($chkES.Checked) { $cfg.Idiomas += 'es' }
    $cfg.Secoes = @(); foreach ($s in $secoesDef) { if ($chkSec[$s[0]].Checked) { $cfg.Secoes += $s[0] } }
    $cfg.BaixarImagemCapa = $chkCapa.Checked
    $cfg.BaixarAulas = $chkAulas.Checked
    $cfg.BaixarMaterialApoio = $chkApoio.Checked
    $cfg.BaixarCRPJ = $chkCRPJ.Checked
    $cfg.LarguraPainel = [int]$numLarg.Value
    $cfg.IntervaloMin = [int]$numInt.Value
    $cfg.AlertaDiscoPct = [int]$numAlerta.Value
    $cfg.AbrirAoIniciar = $chkIni.Checked
    foreach ($k in $txtLinks.Keys) { $cfg.Links[$k] = $txtLinks[$k].Text.Trim() }
    foreach ($k in $txtSat.Keys) { $cfg.Satelite[$k] = $txtSat[$k].Text.Trim() }
    $cfg.Satelite.SkewGraus = [int]$numSkew.Value

    try { Salvar-Config $Dir $cfg } catch {
        [System.Windows.Forms.MessageBox]::Show("Não consegui salvar: $($_.Exception.Message)", 'Configurações', 'OK', 'Error') | Out-Null; return
    }
    $avisos = @()
    if ($cfg.IntervaloMin -ne $intervaloAntes) {
        try { Ajustar-Tarefa $Dir $cfg.IntervaloMin } catch { $avisos += 'Não consegui mudar o intervalo da atualização automática.' }
    }
    if ($cfg.AbrirAoIniciar -ne $iniAntes) {
        try { Ajustar-Inicializacao $Dir $cfg.AbrirAoIniciar } catch { $avisos += 'Não consegui mudar o "abrir quando o Windows ligar".' }
    }
    # Atualiza o painel em segundo plano (ele recarrega em até 1 minuto)
    try { Start-Process -FilePath 'wscript.exe' -ArgumentList @("`"$Dir\oculto.vbs`"", "`"$Dir\atualizar-dados.ps1`"") } catch {}
    $msg = 'Configurações salvas. O painel atualiza em até 1 minuto.'
    if ($avisos.Count) { $msg += "`n`n" + ($avisos -join "`n") }
    [System.Windows.Forms.MessageBox]::Show($msg, 'Configurações', 'OK', 'Information') | Out-Null
    $form.Close()
})

[void]$form.ShowDialog()
