# =====================================================================
#  telas.ps1  —  janelas bonitas do instalador (progresso e "Pronto!")
#  Usado pelo instalar.ps1 quando roda com -Janela
# =====================================================================
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
[System.Windows.Forms.Application]::EnableVisualStyles()

$script:CorAzul   = [System.Drawing.Color]::FromArgb(13, 36, 64)
$script:CorAzul2  = [System.Drawing.Color]::FromArgb(31, 78, 156)
$script:CorVerm   = [System.Drawing.Color]::FromArgb(200, 16, 46)
$script:CorVerde  = [System.Drawing.Color]::FromArgb(26, 140, 74)
$script:CorLaranja= [System.Drawing.Color]::FromArgb(196, 110, 0)
$script:CorCinza  = [System.Drawing.Color]::FromArgb(110, 122, 138)
$script:CorTexto  = [System.Drawing.Color]::FromArgb(16, 33, 58)

function Fonte([float]$t, [bool]$n = $false) {
    $estilo = [System.Drawing.FontStyle]::Regular
    if ($n) { $estilo = [System.Drawing.FontStyle]::Bold }
    return New-Object System.Drawing.Font('Segoe UI', $t, $estilo)
}

# Cabeçalho azul com os arcos da Carpa
function Novo-Cabecalho($form, [string]$titulo, [string]$sub) {
    $cab = New-Object System.Windows.Forms.Panel
    $cab.Dock = 'Top'; $cab.Height = 92; $cab.BackColor = $script:CorAzul
    $cab.Add_Paint({
        param($s, $e)
        $g = $e.Graphics
        $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
        $p1 = New-Object System.Drawing.Pen($script:CorAzul2, 6); $p1.StartCap = 'Round'; $p1.EndCap = 'Round'
        $p2 = New-Object System.Drawing.Pen($script:CorVerm, 6);  $p2.StartCap = 'Round'; $p2.EndCap = 'Round'
        $g.DrawBezier($p1, 24, 62, 36, 30, 60, 24, 86, 36)
        $g.DrawBezier($p2, 34, 66, 46, 42, 66, 38, 86, 48)
        $p1.Dispose(); $p2.Dispose()
    })
    $l1 = New-Object System.Windows.Forms.Label
    $l1.Text = $titulo; $l1.ForeColor = 'White'; $l1.Font = Fonte 15 $true
    $l1.Location = New-Object System.Drawing.Point(104, 20); $l1.AutoSize = $true; $l1.BackColor = 'Transparent'
    $l2 = New-Object System.Windows.Forms.Label
    $l2.Text = $sub; $l2.ForeColor = [System.Drawing.Color]::FromArgb(200, 214, 235); $l2.Font = Fonte 9.5
    $l2.Location = New-Object System.Drawing.Point(106, 52); $l2.AutoSize = $true; $l2.BackColor = 'Transparent'
    $cab.Controls.Add($l1); $cab.Controls.Add($l2)
    $form.Controls.Add($cab)
    return $cab
}

function Nova-Janela([string]$texto, [int]$w, [int]$h) {
    $f = New-Object System.Windows.Forms.Form
    $f.Text = $texto
    $f.ClientSize = New-Object System.Drawing.Size($w, $h)
    $f.StartPosition = 'CenterScreen'
    $f.FormBorderStyle = 'FixedSingle'
    $f.MaximizeBox = $false; $f.MinimizeBox = $false
    $f.BackColor = 'White'; $f.Font = Fonte 10
    $f.AutoScaleMode = 'Dpi'
    $f.TopMost = $true
    try { $f.Icon = [System.Drawing.SystemIcons]::Information } catch {}
    return $f
}

# ---------------- Tela de progresso ----------------
$script:Prog = $null
$script:ProgLinhas = @{}
function Mostrar-Progresso([string[]]$etapas) {
    $f = Nova-Janela 'Instalando o Painel Carpa' 440 (150 + 30 * $etapas.Count)
    $f.ControlBox = $false
    Novo-Cabecalho $f 'Instalando o Painel Carpa' 'Isso leva cerca de 1 minuto.' | Out-Null
    $y = 108
    foreach ($e in $etapas) {
        $ic = New-Object System.Windows.Forms.Label
        $ic.Text = '○'; $ic.Font = Fonte 11 $true; $ic.ForeColor = $script:CorCinza
        $ic.Location = New-Object System.Drawing.Point(26, $y); $ic.Size = New-Object System.Drawing.Size(24, 24)
        $tx = New-Object System.Windows.Forms.Label
        $tx.Text = $e; $tx.Font = Fonte 10; $tx.ForeColor = $script:CorCinza
        $tx.Location = New-Object System.Drawing.Point(52, ($y + 2)); $tx.Size = New-Object System.Drawing.Size(370, 22)
        $f.Controls.Add($ic); $f.Controls.Add($tx)
        $script:ProgLinhas[$e] = @($ic, $tx)
        $y += 30
    }
    $bar = New-Object System.Windows.Forms.ProgressBar
    $bar.Style = 'Marquee'; $bar.MarqueeAnimationSpeed = 30
    $bar.Location = New-Object System.Drawing.Point(26, ($y + 8)); $bar.Size = New-Object System.Drawing.Size(388, 8)
    $f.Controls.Add($bar)
    $f.Show(); [System.Windows.Forms.Application]::DoEvents()
    $script:Prog = $f
}
function Etapa([string]$nome, [string]$estado) {
    # estado: andando | ok | aviso
    if (-not $script:Prog -or -not $script:ProgLinhas.ContainsKey($nome)) { return }
    $ic = $script:ProgLinhas[$nome][0]; $tx = $script:ProgLinhas[$nome][1]
    switch ($estado) {
        'andando' { $ic.Text = '●'; $ic.ForeColor = $script:CorAzul2; $tx.ForeColor = $script:CorTexto; $tx.Font = Fonte 10 $true }
        'ok'      { $ic.Text = '✓'; $ic.ForeColor = $script:CorVerde; $tx.ForeColor = $script:CorTexto; $tx.Font = Fonte 10 }
        'aviso'   { $ic.Text = '!'; $ic.ForeColor = $script:CorLaranja; $tx.ForeColor = $script:CorLaranja; $tx.Font = Fonte 10 }
    }
    [System.Windows.Forms.Application]::DoEvents()
}
function Fechar-Progresso {
    if ($script:Prog) { $script:Prog.Close(); $script:Prog.Dispose(); $script:Prog = $null }
}

# ---------------- Tela final ----------------
function Mostrar-Pronto([string]$dir, [string]$pastaEstudos, [string[]]$avisos) {
    $temAviso = $avisos -and $avisos.Count -gt 0
    $alt = 358
    if ($temAviso) { $alt += 26 * $avisos.Count + 10 }
    $f = Nova-Janela 'Painel Carpa' 460 $alt
    $tituloTxt = 'Tudo pronto!'
    if ($temAviso) { $tituloTxt = 'Instalado, com avisos' }
    Novo-Cabecalho $f $tituloTxt 'O painel já está aberto no lado direito da tela.' | Out-Null

    $y = 108
    $itens = @(
        "Atalho ""Painel Carpa"" na área de trabalho",
        'Atalho "Central de Estudos": escolher, baixar e imprimir',
        'O painel abre sozinho quando o Windows liga',
        'Dados atualizados automaticamente, sem janelas',
        "Estudos salvos em: $pastaEstudos"
    )
    foreach ($t in $itens) {
        $ic = New-Object System.Windows.Forms.Label
        $ic.Text = '✓'; $ic.Font = Fonte 11 $true; $ic.ForeColor = $script:CorVerde
        $ic.Location = New-Object System.Drawing.Point(26, $y); $ic.Size = New-Object System.Drawing.Size(22, 22)
        $tx = New-Object System.Windows.Forms.Label
        $tx.Text = $t; $tx.ForeColor = $script:CorTexto
        $tx.Location = New-Object System.Drawing.Point(50, ($y + 2)); $tx.Size = New-Object System.Drawing.Size(390, 22)
        $tx.AutoEllipsis = $true
        $f.Controls.Add($ic); $f.Controls.Add($tx)
        $y += 28
    }
    if ($temAviso) {
        $y += 4
        foreach ($a in $avisos) {
            $tx = New-Object System.Windows.Forms.Label
            $tx.Text = "!  $a"; $tx.ForeColor = $script:CorLaranja
            $tx.Location = New-Object System.Drawing.Point(26, $y); $tx.Size = New-Object System.Drawing.Size(410, 22)
            $tx.AutoEllipsis = $true
            $f.Controls.Add($tx); $y += 26
        }
    }

    $dica = New-Object System.Windows.Forms.Label
    $dica.Text = 'Dica: na primeira vez que clicar num botão do painel, o Edge pergunta se pode abrir. Marque "Sempre permitir" e clique em Abrir.'
    $dica.ForeColor = $script:CorCinza; $dica.Font = Fonte 9
    $dica.Location = New-Object System.Drawing.Point(26, ($y + 8)); $dica.Size = New-Object System.Drawing.Size(410, 40)
    $f.Controls.Add($dica)

    $btnCfg = New-Object System.Windows.Forms.Button
    $btnCfg.Text = 'Configurações'; $btnCfg.FlatStyle = 'Flat'; $btnCfg.ForeColor = $script:CorAzul2
    $btnCfg.FlatAppearance.BorderColor = $script:CorAzul2
    $btnCfg.Size = New-Object System.Drawing.Size(130, 38)
    $btnCfg.Location = New-Object System.Drawing.Point(26, ($alt - 56))
    $btnCfg.Add_Click({
        Start-Process -FilePath "$env:WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -ArgumentList @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-STA', '-WindowStyle', 'Hidden', '-File', "`"$dir\configuracoes.ps1`"")
    })
    $f.Controls.Add($btnCfg)

    $btnOk = New-Object System.Windows.Forms.Button
    $btnOk.Text = 'Concluir'; $btnOk.FlatStyle = 'Flat'; $btnOk.BackColor = $script:CorAzul2; $btnOk.ForeColor = 'White'
    $btnOk.FlatAppearance.BorderSize = 0; $btnOk.Font = Fonte 10 $true
    $btnOk.Size = New-Object System.Drawing.Size(130, 38)
    $btnOk.Location = New-Object System.Drawing.Point(304, ($alt - 56))
    $btnOk.DialogResult = 'OK'
    $f.Controls.Add($btnOk)
    $f.AcceptButton = $btnOk; $f.CancelButton = $btnOk
    [void]$f.ShowDialog()
}

function Mostrar-Erro([string]$msg) {
    [System.Windows.Forms.MessageBox]::Show($msg, 'Painel Carpa', 'OK', 'Error') | Out-Null
}
