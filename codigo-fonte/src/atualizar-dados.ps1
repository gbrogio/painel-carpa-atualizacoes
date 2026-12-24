# =====================================================================
#  atualizar-dados.ps1  —  coleta os dados do Painel Carpa
#  Roda escondido de X em X minutos (tarefa agendada; intervalo nas Configurações).
#  Gera dados.js, que o painel.html lê.
#   -Rapido : não abre o Edge (pula programação e último estudo do carpa.com)
# =====================================================================
param([switch]$Rapido)

$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$Dir     = $PSScriptRoot
$Cache   = Join-Path $Dir 'dados.json'
$Saida   = Join-Path $Dir 'dados.js'
$Estado  = Join-Path $Dir 'estado.json'

# ---------- utilidades ----------
function Ler-Json($p) {
    if (Test-Path -LiteralPath $p) {
        try { return (Get-Content -LiteralPath $p -Raw -Encoding UTF8 | ConvertFrom-Json) } catch {}
    }
    return $null
}
function Get-Html([string]$url) {
    try {
        $wc = New-Object System.Net.WebClient
        $wc.Encoding = [System.Text.Encoding]::UTF8
        $wc.Headers.Add('User-Agent', 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) PainelCarpa/1.0')
        try { return $wc.DownloadString($url) } finally { $wc.Dispose() }
    } catch { return $null }
}
function Limpar([string]$s) {
    if (-not $s) { return '' }
    $t = [regex]::Replace($s, '<[^>]+>', ' ')
    return (([System.Net.WebUtility]::HtmlDecode($t)) -replace '\s+', ' ').Trim()
}
function Nome-Seguro([string]$s, [int]$max = 80) {   # igual ao Baixar-Imprenta.ps1
    if (-not $s) { $s = 'sem-nome' }
    foreach ($c in [System.IO.Path]::GetInvalidFileNameChars()) { $s = $s.Replace([string]$c, ' ') }
    $s = ($s -replace '\s+', ' ').Trim()
    if ($s.Length -gt $max) { $s = $s.Substring(0, $max).Trim() }
    $s = $s.TrimEnd('.', ' ')
    if (-not $s) { $s = 'sem-nome' }
    return $s
}
function Achar-Edge {
    foreach ($p in @("${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe",
                     "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe",
                     "$env:LOCALAPPDATA\Microsoft\Edge\Application\msedge.exe")) {
        if ($p -and (Test-Path -LiteralPath $p)) { return $p }
    }
    return $null
}
# Abre a página no Edge invisível e devolve o HTML já montado pelo JavaScript
function Get-Renderizado([string]$url) {
    $edge = Achar-Edge
    if (-not $edge) { return $null }
    $perfil = Join-Path $env:LOCALAPPDATA 'CarpaPainel\edge-headless'
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $edge
    $psi.Arguments = "--headless --disable-gpu --no-first-run --mute-audio --user-data-dir=`"$perfil`" --virtual-time-budget=20000 --dump-dom `"$url`""
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = [System.Text.Encoding]::UTF8
    try {
        $p = [System.Diagnostics.Process]::Start($psi)
        $tarefa = $p.StandardOutput.ReadToEndAsync()
        $null = $p.StandardError.ReadToEndAsync()
        if (-not $p.WaitForExit(60000)) { try { $p.Kill() } catch {}; return $null }
        return $tarefa.Result
    } catch { return $null }
}
function Linhas-De-Texto([string]$html) {
    $t = [regex]::Replace($html, '<script[\s\S]*?</script>|<style[\s\S]*?</style>', '', 'IgnoreCase')
    $t = [regex]::Replace($t, '<[^>]+>', "`n")
    $out = New-Object System.Collections.Generic.List[string]
    foreach ($l in ($t -split "`n")) {
        $x = ([System.Net.WebUtility]::HtmlDecode($l) -replace '\s+', ' ').Trim()
        if ($x) { $out.Add($x) }
    }
    return ,$out
}

$anterior = Ler-Json $Cache
$dados = [ordered]@{}
$dados.geradoEm = (Get-Date).ToString('yyyy-MM-ddTHH:mm:ss')

# ---------- pasta de downloads ----------
. (Join-Path $Dir 'config-comum.ps1')
$cfg = Ler-Config $Dir
$Destino = $null
if ($cfg.PastaDestino) { $Destino = $cfg.PastaDestino }
# O painel lê daqui os links, as anotações do satélite e o limite do disco
$dados.config = [ordered]@{
    Links          = $cfg.Links
    Satelite       = $cfg.Satelite
    AlertaDiscoPct = [int]$cfg.AlertaDiscoPct
    IntervaloMin   = [int]$cfg.IntervaloMin
    BaixarAulas         = [bool]$cfg.BaixarAulas
    BaixarMaterialApoio = [bool]$cfg.BaixarMaterialApoio
    BaixarCRPJ          = [bool]$cfg.BaixarCRPJ
    BaixarImagemCapa    = [bool]$cfg.BaixarImagemCapa
}
$Raiz = $null
if ($Destino) { $Raiz = Join-Path $Destino 'Imprenta LGCCC' }

# ---------- disco ----------
try {
    $alvo = 'C:\'
    if ($Destino) { $alvo = [System.IO.Path]::GetPathRoot($Destino) }
    $d = New-Object System.IO.DriveInfo $alvo
    $dados.disco = [ordered]@{
        letra   = $d.Name.TrimEnd('\')
        totalGB = [math]::Round($d.TotalSize / 1GB)
        livreGB = [math]::Round($d.AvailableFreeSpace / 1GB, 1)
        usoPct  = [int][math]::Round(100 * (1 - $d.AvailableFreeSpace / $d.TotalSize))
    }
} catch { $dados.disco = $null }

# ---------- pasta Imprenta + último download ----------
$dados.imprentaGB = $null
$dados.download = $null
if ($Raiz -and (Test-Path -LiteralPath $Raiz)) {
    try {
        $soma = (Get-ChildItem -LiteralPath $Raiz -Recurse -File -ErrorAction SilentlyContinue | Measure-Object -Property Length -Sum).Sum
        $dados.imprentaGB = [math]::Round(($soma / 1GB), 1)
    } catch {}
    $st = Ler-Json (Join-Path $Raiz 'status.json')
    if ($st) { $dados.download = $st }
}

# ---------- estudos novos na Imprenta ----------
function Estudos-Imprenta([string]$lang, [string]$pastaLang, [string]$secao) {
    $html = Get-Html "https://imprenta.carpa.com/$lang/estudios"
    if (-not $html) { return $null }
    $titulos = New-Object System.Collections.Generic.List[string]
    $padrao = '<a[^>]*href="(?:https://imprenta\.carpa\.com)?/' + $lang + '/libro/[^"]+"[^>]*>([\s\S]*?)</a>'
    foreach ($m in [regex]::Matches($html, $padrao, 'IgnoreCase')) {
        $alt = [regex]::Match($m.Groups[1].Value, 'alt="([^"]+)"')
        $t = ''
        if ($alt.Success) { $t = Limpar $alt.Groups[1].Value }
        if ($t -and -not $titulos.Contains($t)) { $titulos.Add($t) }
    }
    if ($titulos.Count -eq 0) { return $null }
    $novos = 0
    if ($Raiz) {
        $base = Join-Path (Join-Path $Raiz $pastaLang) $secao
        foreach ($t in $titulos) {
            if (-not (Test-Path -LiteralPath (Join-Path $base (Nome-Seguro $t 70)))) { $novos++ }
        }
    } else { $novos = $titulos.Count }
    return [ordered]@{ maisRecente = $titulos[0]; novos = $novos }
}
$dados.imprenta = [ordered]@{
    pt = Estudos-Imprenta 'pt' 'Português (PT-BR)' 'Estudos'
    es = Estudos-Imprenta 'es' 'Español (ES)' 'Estudios'
}
if (-not $dados.imprenta.pt -and $anterior) { $dados.imprenta.pt = $anterior.imprenta.pt }
if (-not $dados.imprenta.es -and $anterior) { $dados.imprenta.es = $anterior.imprenta.es }

# ---------- Aulas das Escrituras (materiais didáticos) ----------
function Ler-Aulas([string]$lang) {
    $secao = 'material-didactico'
    if ($lang -eq 'pt') { $secao = 'material-didatico' }
    $base = "https://clasesdelasescrituras.com/$lang"
    $html = Get-Html "$base/$secao"
    if (-not $html) { return $null }
    $urls = New-Object System.Collections.Generic.List[string]
    foreach ($m in [regex]::Matches($html, 'href="((?:https://clasesdelasescrituras\.com)?/' + $lang + '/' + $secao + '/[^"?#]+)"')) {
        $u = $m.Groups[1].Value
        if ($u.StartsWith('/')) { $u = 'https://clasesdelasescrituras.com' + $u }
        if (-not $urls.Contains($u)) { $urls.Add($u) }
        if ($urls.Count -ge 3) { break }
    }
    $itens = @()
    foreach ($u in $urls) {
        $d = Get-Html $u
        if (-not $d) { continue }
        $titulo = ''
        $h1 = [regex]::Match($d, '<h1[^>]*>([\s\S]*?)</h1>', 'IgnoreCase')
        if ($h1.Success) { $titulo = Limpar $h1.Groups[1].Value }
        if (-not $titulo) { $og = [regex]::Match($d, 'property="og:title"\s+content="([^"]+)"'); if ($og.Success) { $titulo = Limpar $og.Groups[1].Value } }
        $texto = Limpar $d
        $mod = [regex]::Match($texto, '(?:M[óo]dulo|Module)\s*:?\s*(\d+)', 'IgnoreCase')
        $data = [regex]::Match($texto, '(\d{1,2} de [a-zçãéíóú]+ de \d{4})', 'IgnoreCase')
        $pdf = [regex]::Match($d, 'https://downloads\.carpa\.com/ebn/[^"''\s<>]+')
        $itens += [ordered]@{
            titulo = $titulo
            url    = $u
            modulo = $(if ($mod.Success) { $mod.Groups[1].Value } else { '' })
            data   = $(if ($data.Success) { $data.Groups[1].Value } else { '' })
            pdf    = $(if ($pdf.Success) { [System.Net.WebUtility]::HtmlDecode($pdf.Value) } else { '' })
        }
    }
    if ($itens.Count -eq 0) { return $null }
    return ,$itens
}
$aulasPT = $null; $aulasES = $null
try { $aulasPT = Ler-Aulas 'pt' } catch {}
try { $aulasES = Ler-Aulas 'es' } catch {}
if (-not $aulasPT -and $anterior -and $anterior.aulas) { $aulasPT = $anterior.aulas.pt }
if (-not $aulasES -and $anterior -and $anterior.aulas) { $aulasES = $anterior.aulas.es }
$dados.aulas = [ordered]@{ pt = $aulasPT; es = $aulasES }

# ---------- programação (carpa.com › Ao vivo) ----------
function Ler-Programacao {
    $html = Get-Renderizado 'https://carpa.com/pt/en-vivo'
    if (-not $html) { return $null }
    $L = Linhas-De-Texto $html
    $itens = New-Object System.Collections.Generic.List[object]
    for ($i = 0; $i -lt $L.Count; $i++) {
        $m = [regex]::Match($L[$i], '^(\d{1,2}):(\d{2})\s*/\s*(\d{1,2}):(\d{2})$')
        if (-not $m.Success) { continue }
        $j = $i + 1
        if ($j -lt $L.Count -and $L[$j] -match '^local') { $j++ }
        if ($j + 1 -ge $L.Count) { break }
        $titulo = $L[$j]; $tipo = $L[$j + 1] -replace '^·\s*', ''
        $agora = $false
        for ($k = $j + 2; $k -lt [math]::Min($j + 7, $L.Count); $k++) {
            if ($L[$k] -match '^\d{1,2}:\d{2}\s*/') { break }
            if ($L[$k] -eq 'Agora' -or $L[$k] -eq 'Ahora') { $agora = $true }
        }
        $itens.Add([pscustomobject]@{ h = [int]$m.Groups[1].Value; mi = [int]$m.Groups[2].Value; titulo = $titulo; tipo = $tipo; agora = $agora })
    }
    if ($itens.Count -eq 0) { return $null }
    # Dá data para cada horário: a lista é em ordem e passa da meia-noite
    $ancora = 0
    for ($i = 0; $i -lt $itens.Count; $i++) { if ($itens[$i].agora) { $ancora = $i; break } }
    $hoje = (Get-Date).Date
    $a = $itens[$ancora]
    $dtA = $hoje.AddHours($a.h).AddMinutes($a.mi)
    if ($itens[$ancora].agora -and $dtA -gt (Get-Date)) { $dtA = $dtA.AddDays(-1) }
    $datas = New-Object 'object[]' $itens.Count
    $datas[$ancora] = $dtA
    for ($i = $ancora + 1; $i -lt $itens.Count; $i++) {
        $x = $datas[$i - 1].Date.AddHours($itens[$i].h).AddMinutes($itens[$i].mi)
        if ($x -lt $datas[$i - 1]) { $x = $x.AddDays(1) }
        $datas[$i] = $x
    }
    for ($i = $ancora - 1; $i -ge 0; $i--) {
        $x = $datas[$i + 1].Date.AddHours($itens[$i].h).AddMinutes($itens[$i].mi)
        if ($x -gt $datas[$i + 1]) { $x = $x.AddDays(-1) }
        $datas[$i] = $x
    }
    $lista = @()
    for ($i = 0; $i -lt $itens.Count; $i++) {
        $lista += [ordered]@{ inicio = $datas[$i].ToString('yyyy-MM-ddTHH:mm:00'); titulo = $itens[$i].titulo; tipo = $itens[$i].tipo }
    }
    return ,$lista
}

# ---------- último estudo do carpa.com ----------
function Ler-UltimoEstudo {
    $html = Get-Renderizado 'https://carpa.com/pt'
    if (-not $html) { return $null }
    $ms = [regex]::Matches($html, 'href="(/pt/estudios/\d{4}/\d{2}/[^"#?]+)"')
    if ($ms.Count -eq 0) { return $null }
    $primeiro = $ms[0].Groups[1].Value
    $ini = $ms[0].Index; $fim = $html.Length
    foreach ($m in $ms) { if ($m.Groups[1].Value -ne $primeiro) { $fim = $m.Index; break } }
    $bloco = $html.Substring($ini, [math]::Min($fim - $ini, 20000))
    $titulo = ''
    $h2 = [regex]::Match($bloco, '<h2[^>]*>([\s\S]*?)</h2>', 'IgnoreCase')
    if ($h2.Success) { $titulo = Limpar $h2.Groups[1].Value }
    if (-not $titulo) { $alt = [regex]::Match($bloco, 'alt="([^"]+)"'); if ($alt.Success) { $titulo = Limpar $alt.Groups[1].Value } }
    $num = [regex]::Match((Limpar $bloco), '(?:Estudo|Estudio)\s*#\s*(\d+)')
    $yt  = [regex]::Match($bloco, 'https://youtu\.be/[A-Za-z0-9_\-]+')
    $mp3 = [regex]::Match($bloco, 'https://downloads\.carpa\.com/activities/[^"]+type=mp3[^"]*')
    $epb = [regex]::Match($bloco, 'https://assets\.carpa\.com/epub/[^"]+')
    $o = [ordered]@{
        titulo  = $titulo
        url     = 'https://carpa.com' + $primeiro
        numero  = $(if ($num.Success) { $num.Groups[1].Value } else { '' })
        youtube = $(if ($yt.Success) { $yt.Value } else { '' })
        audio   = $(if ($mp3.Success) { [System.Net.WebUtility]::HtmlDecode($mp3.Value) } else { '' })
        epub    = $(if ($epb.Success) { $epb.Value } else { '' })
    }
    return $o
}

if ($Rapido) {
    if ($anterior) { $dados.agenda = $anterior.agenda; $dados.ultimoEstudo = $anterior.ultimoEstudo }
} else {
    $ag = $null; try { $ag = Ler-Programacao } catch {}
    if ($ag) { $dados.agenda = $ag } elseif ($anterior) { $dados.agenda = $anterior.agenda }
    $ue = $null; try { $ue = Ler-UltimoEstudo } catch {}
    if ($ue -and $ue.titulo) { $dados.ultimoEstudo = $ue } elseif ($anterior) { $dados.ultimoEstudo = $anterior.ultimoEstudo }
}

# ---------- salvar ----------
$json = $dados | ConvertTo-Json -Depth 6
[System.IO.File]::WriteAllText($Cache, $json, (New-Object System.Text.UTF8Encoding $false))
[System.IO.File]::WriteAllText($Saida, "window.DADOS = $json;", (New-Object System.Text.UTF8Encoding $false))

# ---------- aviso do Windows quando o disco passar de 90% (1x por dia) ----------
try {
    if ($dados.disco -and $dados.disco.usoPct -ge [int]$cfg.AlertaDiscoPct) {
        $est = Ler-Json $Estado
        $hojeTxt = (Get-Date).ToString('yyyy-MM-dd')
        if (-not $est -or $est.avisoDisco -ne $hojeTxt) {
            [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
            [Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
            $msg = "Disco $($dados.disco.letra) com $($dados.disco.usoPct)% usado. Restam $($dados.disco.livreGB) GB."
            $xml = New-Object Windows.Data.Xml.Dom.XmlDocument
            $xml.LoadXml("<toast><visual><binding template=`"ToastGeneric`"><text>Painel Carpa: disco quase cheio</text><text>$([System.Security.SecurityElement]::Escape($msg))</text></binding></visual></toast>")
            $app = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
            [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($app).Show((New-Object Windows.UI.Notifications.ToastNotification $xml))
            @{ avisoDisco = $hojeTxt } | ConvertTo-Json | Set-Content -LiteralPath $Estado -Encoding UTF8
        }
    }
} catch {}

# ---------- lista de estudos da Central (catalogo.json), no máximo 1x por hora ----------
try {
    $cat  = Join-Path $Dir 'catalogo.json'
    $prog = Ler-Json (Join-Path $Dir 'progresso.json')
    $ocupado = $false
    if ($prog -and $prog.rodando) {
        try { $ocupado = ((Get-Date) - [datetime]::Parse($prog.quando)).TotalMinutes -lt 10 } catch {}
    }
    $velho = $true
    if (Test-Path -LiteralPath $cat) { $velho = ((Get-Date) - (Get-Item -LiteralPath $cat).LastWriteTime).TotalMinutes -ge 60 }
    if (-not $Rapido -and $velho -and -not $ocupado) {
        Start-Process -FilePath "$env:WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -WindowStyle Hidden -ArgumentList @(
            '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', "`"$(Join-Path $Dir 'Baixar-Imprenta.ps1')`"", '-SoCatalogo', '-Rapido')
    }
} catch {}
