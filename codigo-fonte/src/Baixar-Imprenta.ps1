# =====================================================================
#  Baixar-Imprenta.ps1
#  Baixa o material de https://imprenta.carpa.com (Estudos, Livros,
#  Material, Hinário, WMB, Estudos Temáticos) em Português e Espanhol,
#  separado em pastas por idioma / seção / item / versão.
#
#  Modos:
#   - normal ........ baixa os estudos escolhidos na Central de Estudos
#                     (ou TUDO, se em Configurações estiver "baixar tudo")
#                     + Aulas, Material de Apoyo e guias (se ligados)
#   - -SoFila ....... baixa só os estudos escolhidos (botão da Central)
#   - -SoCatalogo ... só atualiza a lista de estudos (catalogo.json)
#
#  Pode rodar de novo quando quiser: o que já foi baixado é pulado.
# =====================================================================
param(
    [string]$Destino,
    [switch]$SoCatalogo,
    [switch]$Rapido,
    [switch]$SoFila
)

# ---------------- CONFIGURAÇÃO (pode editar) ----------------
$NomesIdioma = @{
    'pt' = 'Português (PT-BR)'
    'es' = 'Español (ES)'
}
# Idiomas a baixar (tire um da lista se não quiser)
$Idiomas = [ordered]@{
    'pt' = $NomesIdioma['pt']
    'es' = $NomesIdioma['es']
}

# Seções do site: caminho na URL + nome da pasta em cada idioma
$SecoesTodas = @(
    @{ Caminho = 'estudios';           pt = 'Estudos';            es = 'Estudios' }
    @{ Caminho = 'libros';             pt = 'Livros';             es = 'Libros' }
    @{ Caminho = 'material';           pt = 'Material';           es = 'Material' }
    @{ Caminho = 'himnario';           pt = 'Hinário';            es = 'Himnario' }
    @{ Caminho = 'wmb';                pt = 'WMB';                es = 'WMB' }
    @{ Caminho = 'estudios-tematicos'; pt = 'Estudos Temáticos';  es = 'Estudios Temáticos' }
)
$Secoes = $SecoesTodas

# Também salvar a imagem de capa (foto do item) além dos PDFs/ZIPs
$BaixarImagemCapa = $true
# ------------------------------------------------------------

# Se o Painel Carpa estiver junto, usa o que foi escolhido em Configurações
$script:Cfg = $null
$comum = Join-Path $PSScriptRoot 'config-comum.ps1'
if (Test-Path -LiteralPath $comum) {
    . $comum
    $script:Cfg = Ler-Config $PSScriptRoot
    $filtroIdiomas = @($script:Cfg.Idiomas)
    $filtroSecoes  = @($script:Cfg.Secoes)
    if ($filtroIdiomas.Count -gt 0) {
        foreach ($k in @($Idiomas.Keys)) { if ($filtroIdiomas -notcontains $k) { $Idiomas.Remove($k) } }
    }
    if ($filtroSecoes.Count -gt 0) {
        $Secoes = @($SecoesTodas | Where-Object { $filtroSecoes -contains $_.Caminho })
    }
    $BaixarImagemCapa = [bool]$script:Cfg.BaixarImagemCapa
}
$BaixarAulas = $true
$BaixarMaterialApoio = $true
$BaixarCRPJ = $true
if ($script:Cfg -and $null -ne $script:Cfg.BaixarCRPJ) { $BaixarCRPJ = [bool]$script:Cfg.BaixarCRPJ }
if ($script:Cfg) {
    if ($null -ne $script:Cfg.BaixarAulas) { $BaixarAulas = [bool]$script:Cfg.BaixarAulas }
    if ($null -ne $script:Cfg.BaixarMaterialApoio) { $BaixarMaterialApoio = [bool]$script:Cfg.BaixarMaterialApoio }
}
$ModoImprenta = 'escolher'
if ($script:Cfg -and $script:Cfg.ImprentaModo -eq 'tudo') { $ModoImprenta = 'tudo' }
if (-not $script:Cfg) { $ModoImprenta = 'tudo' }   # script usado sozinho, sem o painel

$ErrorActionPreference = 'Stop'
$Base = 'https://imprenta.carpa.com'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}

$script:Baixados = 0
$script:Pulados  = 0
$script:Falhas   = 0
$script:Log      = $null
$script:Raiz     = $null
$script:Registro = @{}
$script:RegistroMudou = 0
$ArqCatalogo  = Join-Path $PSScriptRoot 'catalogo.json'
$ArqFila      = Join-Path $PSScriptRoot 'fila.json'
$ArqApoio     = Join-Path $PSScriptRoot 'catalogo-apoio.json'
$ArqProgresso = Join-Path $PSScriptRoot 'progresso.json'

function Escrever([string]$msg, [string]$cor = 'Gray') {
    Write-Host $msg -ForegroundColor $cor
    if ($script:Log) {
        try { Add-Content -LiteralPath $script:Log -Value ("[{0:yyyy-MM-dd HH:mm:ss}] {1}" -f (Get-Date), $msg) -Encoding UTF8 } catch {}
    }
}

function Gravar-Json([string]$arq, $obj, [int]$prof = 6) {
    $json = $obj | ConvertTo-Json -Depth $prof -Compress
    $tmp = "$arq.tmp"
    [System.IO.File]::WriteAllText($tmp, $json, (New-Object System.Text.UTF8Encoding $false))
    Move-Item -LiteralPath $tmp -Destination $arq -Force
}

function Ler-Json([string]$arq) {
    if (-not (Test-Path -LiteralPath $arq)) { return $null }
    try { return ([System.IO.File]::ReadAllText($arq, [System.Text.Encoding]::UTF8) | ConvertFrom-Json) } catch { return $null }
}

# Andamento, para a Central de Estudos mostrar
function Progresso([bool]$rodando, [string]$etapa, [int]$feitos, [int]$total, [string]$atual) {
    try {
        Gravar-Json $ArqProgresso ([ordered]@{
            rodando = $rodando; etapa = $etapa; feitos = $feitos; total = $total; atual = $atual
            quando  = (Get-Date).ToString('yyyy-MM-ddTHH:mm:ss')
        })
    } catch {}
}

function Novo-WebClient {
    $wc = New-Object System.Net.WebClient
    $wc.Encoding = [System.Text.Encoding]::UTF8
    $wc.Headers.Add('User-Agent', 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) ImprentaDownloader/1.0')
    return $wc
}

function Get-Html([string]$url) {
    for ($i = 1; $i -le 3; $i++) {
        try {
            $wc = Novo-WebClient
            try { return $wc.DownloadString($url) } finally { $wc.Dispose() }
        } catch {
            if ($i -eq 3) {
                Escrever "   ! Não foi possível abrir $url ($($_.Exception.Message))" 'Red'
                return $null
            }
            Start-Sleep -Seconds (3 * $i)
        }
    }
}

function Limpar-Texto([string]$s) {
    if (-not $s) { return '' }
    $t = [regex]::Replace($s, '<[^>]+>', ' ')
    $t = [System.Net.WebUtility]::HtmlDecode($t)
    return ($t -replace '\s+', ' ').Trim()
}

function Nome-Seguro([string]$s, [int]$max = 80) {
    if (-not $s) { $s = 'sem-nome' }
    foreach ($c in [System.IO.Path]::GetInvalidFileNameChars()) { $s = $s.Replace([string]$c, ' ') }
    $s = ($s -replace '\s+', ' ').Trim()
    if ($s.Length -gt $max) { $s = $s.Substring(0, $max).Trim() }
    $s = $s.TrimEnd('.', ' ')
    if (-not $s) { $s = 'sem-nome' }
    return $s
}

function Garantir-Pasta([string]$p) {
    if (-not (Test-Path -LiteralPath $p)) { New-Item -ItemType Directory -Path $p -Force | Out-Null }
}

function Baixar-Arquivo([string]$url, [string]$destino) {
    if ((Test-Path -LiteralPath $destino) -and ((Get-Item -LiteralPath $destino).Length -gt 0)) {
        $script:Pulados++
        return
    }
    $tmp = "$destino.part"
    for ($i = 1; $i -le 3; $i++) {
        try {
            $wc = Novo-WebClient
            try { $wc.DownloadFile($url, $tmp) } finally { $wc.Dispose() }
            Move-Item -LiteralPath $tmp -Destination $destino -Force
            $script:Baixados++
            Escrever ("      + " + [System.IO.Path]::GetFileName($destino)) 'Green'
            return
        } catch {
            if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue }
            if ($i -eq 3) {
                $script:Falhas++
                Escrever "      ! Falha: $url ($($_.Exception.Message))" 'Red'
                return
            }
            Start-Sleep -Seconds (3 * $i)
        }
    }
}

function Id-Do-Item([string]$url) {
    return ($url -replace '^https://imprenta\.carpa\.com/', '').TrimEnd('/')
}

# Lista os itens de uma seção (título, link e imagem), percorrendo ?page=1,2,3...
# Com $conhecidos (url -> item), para assim que uma página não trouxer nada novo.
function Get-ItensDetalhe([string]$lang, [string]$secao, [hashtable]$conhecidos) {
    $itens  = New-Object System.Collections.Generic.List[object]
    $porUrl = @{}
    $padrao = '<a\s[^>]*?href="(?<h>(?:https://imprenta\.carpa\.com)?/' + $lang +
              '/(?:libro|libros|serie|series|material|himnario|wmb|estudio|estudios-tematicos)/[^"?#]+)"[^>]*>(?<in>.*?)</a>'
    for ($p = 1; $p -le 300; $p++) {
        $url = "$Base/$lang/$secao"
        if ($p -gt 1) { $url += "?page=$p" }
        $html = Get-Html $url
        if (-not $html) { break }
        $novos = 0; $desconhecidos = 0
        foreach ($m in [regex]::Matches($html, $padrao, 'Singleline,IgnoreCase')) {
            $h = $m.Groups['h'].Value
            if ($h.StartsWith('/')) { $h = $Base + $h }
            $h = $h.TrimEnd('/')
            $inner = $m.Groups['in'].Value
            if (-not $porUrl.ContainsKey($h)) {
                $o = [pscustomobject]@{ Url = $h; Titulo = ''; Cab = ''; Alt = ''; Imagem = '' }
                $porUrl[$h] = $o; $itens.Add($o); $novos++
                if (-not $conhecidos -or -not $conhecidos.ContainsKey($h)) { $desconhecidos++ }
            }
            $o = $porUrl[$h]
            $mh = [regex]::Match($inner, '<h[1-6][^>]*>(.*?)</h[1-6]>', 'Singleline,IgnoreCase')
            if ($mh.Success -and -not $o.Cab) { $o.Cab = Limpar-Texto $mh.Groups[1].Value }
            $ma = [regex]::Match($inner, '\salt="([^"]+)"', 'IgnoreCase')
            if ($ma.Success -and -not $o.Alt) { $o.Alt = Limpar-Texto $ma.Groups[1].Value }
            $mi = [regex]::Match($inner, 'https://images\.carpa\.com/[^"''\s),]+?\.(?:png|jpe?g|webp)', 'IgnoreCase')
            if ($mi.Success -and -not $o.Imagem) { $o.Imagem = $mi.Value }
            $txt = Limpar-Texto $inner
            if ($txt -and $txt.Length -lt 160 -and (-not $o.Titulo -or $txt.Length -lt $o.Titulo.Length)) { $o.Titulo = $txt }
        }
        if ($novos -eq 0) { break }
        Write-Host ("   página {0}: {1} itens (total {2})" -f $p, $novos, $itens.Count) -ForegroundColor DarkGray
        if ($conhecidos -and $desconhecidos -eq 0) { break }
    }
    foreach ($o in $itens) {
        if ($o.Cab) { $o.Titulo = $o.Cab }
        elseif ($o.Alt) { $o.Titulo = $o.Alt }
        if (-not $o.Titulo) {
            $o.Titulo = (($o.Url -split '/')[-1] -replace '-', ' ')
            $o.Titulo = $o.Titulo.Substring(0, 1).ToUpper() + $o.Titulo.Substring(1)
        }
    }
    return ,$itens
}

function Get-Itens([string]$lang, [string]$secao) {
    $l = New-Object System.Collections.Generic.List[string]
    foreach ($o in (Get-ItensDetalhe $lang $secao $null)) { $l.Add($o.Url) }
    return ,$l
}

function Pasta-Esperada([string]$lang, $secaoDef, [string]$titulo) {
    if (-not $script:Raiz) { return '' }
    return (Join-Path (Join-Path (Join-Path $script:Raiz $NomesIdioma[$lang]) $secaoDef[$lang]) (Nome-Seguro $titulo 70))
}

# ---------------- Catálogo (lista de tudo o que existe na Imprenta) ----------------
function Ler-Catalogo { return (Ler-Json $ArqCatalogo) }

function Atualizar-Catalogo([bool]$rapido) {
    $antigo   = Ler-Catalogo
    $antigos  = @{}
    $primeira = $true
    if ($antigo -and $antigo.itens) {
        $primeira = $false
        foreach ($i in @($antigo.itens)) { if ($i.url) { $antigos[$i.url] = $i } }
    }
    if ($primeira) { $rapido = $false }
    $hoje  = (Get-Date).ToString('yyyy-MM-dd')
    $lista = New-Object System.Collections.Generic.List[object]
    $ids   = @{}
    $novidades = 0
    $passo = 0
    $totalPassos = $Idiomas.Count * $SecoesTodas.Count
    foreach ($lang in $Idiomas.Keys) {
        foreach ($s in $SecoesTodas) {
            $passo++
            Progresso $true 'Atualizando a lista de estudos' $passo $totalPassos "$($NomesIdioma[$lang]) / $($s[$lang])"
            Escrever "   Lista: $($NomesIdioma[$lang]) / $($s[$lang])" 'DarkGray'
            $conhecidos = $null
            if ($rapido) { $conhecidos = $antigos }
            $lidos = Get-ItensDetalhe $lang $s.Caminho $conhecidos
            $daSecao = New-Object System.Collections.Generic.List[object]
            $vistos = @{}
            foreach ($o in $lidos) {
                $vistos[$o.Url] = $true
                $desde = ''
                if ($antigos.ContainsKey($o.Url)) { $desde = [string]$antigos[$o.Url].desde }
                elseif (-not $primeira) { $desde = $hoje; $novidades++ }
                $daSecao.Add([ordered]@{
                    id = (Id-Do-Item $o.Url); url = $o.Url; lang = $lang
                    secao = $s.Caminho; secaoNome = $s[$lang]
                    titulo = $o.Titulo; imagem = $o.Imagem; desde = $desde
                    pasta = (Pasta-Esperada $lang $s $o.Titulo)
                })
            }
            if ($rapido -and $lidos.Count -gt 0) {
                # o resto da seção continua como estava
                foreach ($i in @($antigo.itens)) {
                    if ($i.lang -eq $lang -and $i.secao -eq $s.Caminho -and -not $vistos.ContainsKey($i.url)) {
                        $daSecao.Add([ordered]@{
                            id = [string]$i.id; url = [string]$i.url; lang = $lang
                            secao = $s.Caminho; secaoNome = $s[$lang]
                            titulo = [string]$i.titulo; imagem = [string]$i.imagem; desde = [string]$i.desde
                            pasta = (Pasta-Esperada $lang $s ([string]$i.titulo))
                        })
                    }
                }
            } elseif ($lidos.Count -eq 0 -and -not $primeira) {
                # site fora do ar? mantém o que já tínhamos
                foreach ($i in @($antigo.itens)) {
                    if ($i.lang -eq $lang -and $i.secao -eq $s.Caminho) { $daSecao.Add($i) }
                }
            }
            foreach ($i in $daSecao) {
                if ($ids.ContainsKey($i.id)) { continue }   # mesmo livro em duas seções: fica na primeira
                $ids[$i.id] = $true
                $lista.Add($i)
            }
        }
    }
    Gravar-Json $ArqCatalogo ([ordered]@{
        atualizadoEm = (Get-Date).ToString('dd/MM/yyyy HH:mm')
        raiz  = [string]$script:Raiz
        itens = $lista.ToArray()
    })
    Escrever "   Lista atualizada: $($lista.Count) itens ($novidades novos)" 'Gray'
    return $lista
}

# ---------------- Material de Apoio (Biblioteca Dr. JBP) na Central ----------------
# A tabela de carpa.com/es/material-apoyo é montada com JavaScript, então a lista
# é lida com o Edge escondido e guardada em catalogo-apoio.json (no máximo 1x por dia).
# Cada linha vira um item que dá para escolher na Central; os PDFs vêm de downloads.carpa.com.
function Id-Apoio([string]$s) {
    $t = $s.Normalize([Text.NormalizationForm]::FormD)
    $t = [regex]::Replace($t, '\p{Mn}', '').ToLowerInvariant()
    $t = [regex]::Replace($t, '[^a-z0-9]+', '-').Trim('-')
    if ($t.Length -gt 80) { $t = $t.Substring(0, 80).Trim('-') }
    if (-not $t) { $t = 'item' }
    return $t
}

function Pasta-Apoio([bool]$tomo, [string]$nome) {
    $sub = 'Mensajes'; if ($tomo) { $sub = 'Tomos' }
    return (Join-Path (Join-Path (Join-Path $script:Raiz 'Material de Apoyo (WMB)') $sub) (Nome-Seguro $nome 80))
}

function Atualizar-CatalogoApoio([double]$horas) {
    $ant = Ler-Json $ArqApoio
    if ($ant -and $ant.lidoEm) {
        try {
            $quando = [datetime]::ParseExact([string]$ant.lidoEm, 'yyyy-MM-dd HH:mm', $null)
            if (((Get-Date) - $quando).TotalHours -lt $horas) { return }
        } catch {}
    }
    $cdpArq = Join-Path $PSScriptRoot 'edge-cdp.ps1'
    if (-not (Test-Path -LiteralPath $cdpArq)) { return }
    . $cdpArq
    $cdp = $null
    $lista = New-Object System.Collections.Generic.List[object]
    $ids = @{}
    $antigos = @{}
    if ($ant -and $ant.itens) { foreach ($i in @($ant.itens)) { $antigos[[string]$i.id] = $i } }
    $hoje = (Get-Date).ToString('yyyy-MM-dd')
    try {
        $cdp = Iniciar-EdgeCDP
        $pagina = 1; $paginas = 1
        do {
            Progresso $true 'Lendo o Material de Apoio' $pagina $paginas ''
            $r = $null
            try { $r = Ler-MaterialApoioCDP $cdp $pagina } catch { Escrever "   ! Material de Apoio, página $pagina : $($_.Exception.Message)" 'Red' }
            if (-not $r -or -not $r.linhas -or @($r.linhas).Count -eq 0) { break }
            if ($pagina -eq 1) { $paginas = [math]::Max(1, [math]::Ceiling([int]$r.total / 64)) }
            foreach ($l in @($r.linhas)) {
                $jbp = @(@($l.jbp) | Where-Object { $_ -match '^https://downloads\.carpa\.com/' })
                $ofi = @(@($l.oficial) | Where-Object { $_ -match '^https://downloads\.carpa\.com/' })
                if ($jbp.Count + $ofi.Count -eq 0) { continue }
                $nome = [string]$l.titulo
                if ($l.codigo) { $nome = "$($l.codigo) - $($l.titulo)" }
                $tomo = [bool]$l.tomo
                $base = 'apoio/' + (Id-Apoio $nome)
                $id = $base; $k = 2
                while ($ids.ContainsKey($id)) { $id = "$base-$k"; $k++ }
                $ids[$id] = $true
                $desde = ''
                if ($antigos.ContainsKey($id)) { $desde = [string]$antigos[$id].desde } elseif ($antigos.Count -gt 0) { $desde = $hoje }
                $secao = 'apoio-mensagens'; $secaoNome = 'Material de Apoio · Mensagens'
                if ($tomo) { $secao = 'apoio-tomos'; $secaoNome = 'Material de Apoio · Tomos' }
                $pasta = ''
                if ($script:Raiz) { $pasta = Pasta-Apoio $tomo $nome }
                $lista.Add([ordered]@{
                    id = $id; url = 'https://carpa.com/es/material-apoyo'; lang = 'es'
                    secao = $secao; secaoNome = $secaoNome; titulo = $nome; imagem = ''; desde = $desde
                    pasta = $pasta; tomo = $tomo; jbp = $jbp; oficial = $ofi
                })
            }
            $pagina++
        } while ($pagina -le $paginas -and $pagina -le 200)
    } catch {
        Escrever "   ! Não consegui ler o Material de Apoio: $($_.Exception.Message)" 'Red'
    } finally {
        if ($cdp) { Fechar-EdgeCDP $cdp }
    }
    if ($lista.Count -eq 0) { return }   # site fora do ar: fica a lista antiga
    Gravar-Json $ArqApoio ([ordered]@{ lidoEm = (Get-Date).ToString('yyyy-MM-dd HH:mm'); itens = $lista.ToArray() })
    Escrever "   Material de Apoio: $($lista.Count) itens na lista" 'Gray'
}

function Baixar-ItemApoio($it) {
    $cat = Ler-Json $ArqApoio
    $item = $null
    if ($cat -and $cat.itens) { $item = @($cat.itens) | Where-Object { $_.id -eq $it.id } | Select-Object -First 1 }
    if (-not $item) { Escrever "   ! $($it.titulo): não está mais na lista do Material de Apoio. Atualize a lista." 'Red'; return $false }
    $pasta = Pasta-Apoio ([bool]$item.tomo) ([string]$item.titulo)
    Garantir-Pasta $pasta
    Escrever "   > $($item.titulo)" 'Cyan'
    $falhasAntes = $script:Falhas
    $arquivos = New-Object System.Collections.Generic.List[object]
    foreach ($par in @(@{ L = @($item.jbp); T = 'Biblioteca Dr. JBP' }, @{ L = @($item.oficial); T = 'Publicación oficial' })) {
        foreach ($u in $par.L) {
            if ($u -notmatch '^https://downloads\.carpa\.com/') { continue }
            $nomeArq = Nome-Do-Download $u $par.T
            Baixar-Arquivo $u (Join-Path $pasta $nomeArq)
            $arquivos.Add([ordered]@{ grupo = ''; texto = $par.T; arquivo = $nomeArq; original = '' })
        }
    }
    $ok = ($script:Falhas -eq $falhasAntes)
    Registrar ([string]$item.id) ([string]$item.url) 'es' ([string]$item.secao) ([string]$item.titulo) $pasta $ok $arquivos.ToArray()
    return $ok
}

# ---------------- Registro do que já foi baixado (baixados.json) ----------------
function Ler-Registro {
    $script:Registro = @{}
    if (-not $script:Raiz) { return }
    $j = Ler-Json (Join-Path $script:Raiz 'baixados.json')
    if ($j) { foreach ($p in $j.PSObject.Properties) { $script:Registro[$p.Name] = $p.Value } }
}

function Salvar-Registro {
    if (-not $script:Raiz -or $script:RegistroMudou -eq 0) { return }
    try { Gravar-Json (Join-Path $script:Raiz 'baixados.json') $script:Registro 6; $script:RegistroMudou = 0 } catch {}
}

function Registrar([string]$id, [string]$url, [string]$lang, [string]$secao, [string]$titulo, [string]$pasta, [bool]$ok, $arquivos) {
    # @() de uma List<> dentro de @{} dá "Os tipos de argumento não correspondem" no PowerShell: vira array antes
    $lista = @(); if ($null -ne $arquivos) { $lista = @($arquivos | ForEach-Object { $_ }) }
    $script:Registro[$id] = [ordered]@{
        url = $url; lang = $lang; secao = $secao; titulo = $titulo; pasta = $pasta; ok = $ok
        quando = (Get-Date).ToString('yyyy-MM-dd HH:mm'); arquivos = $lista
    }
    $script:RegistroMudou++
    if ($script:RegistroMudou -ge 5) { Salvar-Registro }
}

function Ja-Baixado([string]$id) {
    $r = $script:Registro[$id]
    return ($r -and $r.ok -and $r.pasta -and (Test-Path -LiteralPath $r.pasta))
}

function Nome-Do-Download([string]$url, [string]$texto) {
    $orig = ''
    $m = [regex]::Match($url, '[?&]download=([^&]+)')
    if ($m.Success) { $orig = [System.Uri]::UnescapeDataString($m.Groups[1].Value.Replace('+', ' ')) }
    foreach ($c in [System.IO.Path]::GetInvalidFileNameChars()) { $orig = $orig.Replace([string]$c, ' ') }
    $ext = [System.IO.Path]::GetExtension($orig)
    if (-not $ext) {
        $t = [regex]::Match($url, '[?&]type=([a-z0-9]+)')
        if ($t.Success) { $ext = '.' + $t.Groups[1].Value } else { $ext = '.pdf' }
    }
    $semExt = [System.IO.Path]::GetFileNameWithoutExtension($orig)
    if ($texto -and $semExt) { $nome = "$texto - $semExt" }
    elseif ($texto)          { $nome = $texto }
    elseif ($semExt)         { $nome = $semExt }
    else                     { $nome = 'arquivo' }
    return (Nome-Seguro $nome 90) + $ext.ToLower()
}

function Processar-Item([string]$url, [string]$pastaSecao, [string]$lang, [string]$secao = '') {
    $id = Id-Do-Item $url
    $html = Get-Html $url
    if (-not $html) { $script:Falhas++; return $false }
    $falhasAntes = $script:Falhas

    # Título (h1); se não achar, usa o final da URL
    $titulo = ''
    $h1 = [regex]::Match($html, '<h1[^>]*>(.*?)</h1>', 'Singleline,IgnoreCase')
    if ($h1.Success) { $titulo = Limpar-Texto $h1.Groups[1].Value }
    if (-not $titulo) { $titulo = ($url -split '/')[-1] }

    # Percorre a página em ordem: cada <h3> é um grupo (Versão Tomo, Versão Argola, Outros...)
    $padrao = '<h3[^>]*>(?<h3>.*?)</h3>|<a\s[^>]*?href="(?<href>https://downloads\.carpa\.com/[^"]+)"[^>]*>(?<txt>.*?)</a>'
    $grupo  = ''
    $vistos = @{}
    $lista  = New-Object System.Collections.Generic.List[object]
    foreach ($m in [regex]::Matches($html, $padrao, 'Singleline,IgnoreCase')) {
        if ($m.Groups['h3'].Success) { $grupo = Limpar-Texto $m.Groups['h3'].Value; continue }
        $href = [System.Net.WebUtility]::HtmlDecode($m.Groups['href'].Value)
        if ($vistos.ContainsKey($href)) { continue }
        $vistos[$href] = $true
        $lista.Add([pscustomobject]@{ Grupo = $grupo; Url = $href; Texto = (Limpar-Texto $m.Groups['txt'].Value) })
    }

    if ($lista.Count -eq 0) {
        Escrever "   - $titulo (sem arquivos para baixar)" 'DarkGray'
        Registrar $id $url $lang $secao $titulo '' $true @()
        return $true
    }

    Escrever "   > $titulo ($($lista.Count) arquivos)" 'Cyan'
    $pastaItem = Join-Path $pastaSecao (Nome-Seguro $titulo 70)
    Garantir-Pasta $pastaItem

    $arquivos = New-Object System.Collections.Generic.List[object]
    foreach ($a in $lista) {
        $pasta = $pastaItem
        $rel = ''
        if ($a.Grupo) {
            $rel = Nome-Seguro $a.Grupo 40
            $pasta = Join-Path $pastaItem $rel
            Garantir-Pasta $pasta
        }
        $nomeArq = Nome-Do-Download $a.Url $a.Texto
        Baixar-Arquivo $a.Url (Join-Path $pasta $nomeArq)
        if ($rel) { $rel = "$rel\$nomeArq" } else { $rel = $nomeArq }
        $orig = ''
        $mo = [regex]::Match($a.Url, '[?&]download=([^&]+)')
        if ($mo.Success) { $orig = [System.Uri]::UnescapeDataString($mo.Groups[1].Value) }
        $arquivos.Add([ordered]@{ grupo = $a.Grupo; texto = $a.Texto; arquivo = $rel; original = $orig })
    }

    if ($BaixarImagemCapa) {
        $img = [regex]::Match($html, 'https://images\.carpa\.com/imprenta/[A-Za-z0-9_\-]+\.(png|jpe?g|webp)', 'IgnoreCase')
        if ($img.Success) {
            if ($lang -eq 'pt') { $nomeImg = 'Capa (imagem)' } else { $nomeImg = 'Portada (imagen)' }
            Baixar-Arquivo $img.Value (Join-Path $pastaItem ($nomeImg + '.' + $img.Groups[1].Value.ToLower()))
        }
    }
    $ok = ($script:Falhas -eq $falhasAntes)
    Registrar $id $url $lang $secao $titulo $pastaItem $ok $arquivos.ToArray()
    return $ok
}

# ---------------- Fila (estudos escolhidos na Central de Estudos) ----------------
function Ler-Fila {
    $f = Ler-Json $ArqFila
    if ($f -and $f.itens) { return @($f.itens) }
    return @()
}

function Tirar-Da-Fila([string]$id) {
    $resto = @(Ler-Fila | Where-Object { $_.id -ne $id })
    try { Gravar-Json $ArqFila ([ordered]@{ itens = $resto }) } catch {}
}

function Processar-Fila {
    $tentados = @{}
    $feitos = 0
    while ($true) {
        $pend = @(Ler-Fila | Where-Object { $_.id -and -not $tentados.ContainsKey([string]$_.id) })
        if ($pend.Count -eq 0) { break }
        $total = $feitos + $pend.Count
        if ($feitos -eq 0) {
            Escrever ''
            Escrever "==================== Estudos escolhidos ($($pend.Count)) ====================" 'Yellow'
        }
        $it = $pend[0]
        $id = [string]$it.id
        $tentados[$id] = $true
        $feitos++
        $lang = [string]$it.lang
        if (-not $NomesIdioma.ContainsKey($lang)) { $lang = ($id -split '/')[0] }
        $def = $SecoesTodas | Where-Object { $_.Caminho -eq [string]$it.secao } | Select-Object -First 1
        if (-not $def) { $def = $SecoesTodas[0] }
        $url = [string]$it.url
        if ($url -notmatch '^https://imprenta\.carpa\.com/') { $url = "$Base/$id" }
        Progresso $true 'Baixando os estudos escolhidos' $feitos $total ([string]$it.titulo)
        Write-Progress -Activity 'Estudos escolhidos' -Status "$feitos de $total - $($it.titulo)" -PercentComplete ([int](100 * $feitos / [math]::Max(1, $total)))
        $pastaSecao = Join-Path (Join-Path $script:Raiz $NomesIdioma[$lang]) $def[$lang]
        Garantir-Pasta $pastaSecao
        $ok = $false
        if ($id -like 'apoio/*') {
            try { $ok = Baixar-ItemApoio $it }
            catch { $script:Falhas++; Escrever "   ! Erro em $($it.titulo) : $($_.Exception.Message)" 'Red' }
            if ($ok) { Tirar-Da-Fila $id }
            else { Escrever "   ! $($it.titulo): ficou incompleto, continua na lista para tentar de novo." 'Red' }
            continue
        }
        try { $ok = Processar-Item $url $pastaSecao $lang $def.Caminho }
        catch { $script:Falhas++; Escrever "   ! Erro em $url : $($_.Exception.Message)" 'Red' }
        if ($ok) { Tirar-Da-Fila $id }
        else { Escrever "   ! $($it.titulo): ficou incompleto, continua na lista para tentar de novo." 'Red' }
    }
    Write-Progress -Activity 'Estudos escolhidos' -Completed
    Salvar-Registro
}

# ---------------- INÍCIO ----------------
# A pasta escolhida fica salva em config.json (ao lado deste script),
# assim o painel e as próximas execuções já sabem onde salvar.
$ArquivoConfig = Join-Path $PSScriptRoot 'config.json'
if (-not $Destino -and $script:Cfg -and $script:Cfg.PastaDestino) { $Destino = $script:Cfg.PastaDestino }
if (-not $Destino -and (Test-Path -LiteralPath $ArquivoConfig)) {
    try { $Destino = (Get-Content -LiteralPath $ArquivoConfig -Raw -Encoding UTF8 | ConvertFrom-Json).PastaDestino } catch {}
}
if ($Destino -and -not (Test-Path -LiteralPath $Destino)) { $Destino = $null }

# Só a lista: não pergunta nada, não baixa nada
if ($SoCatalogo) {
    if ($Destino) { $script:Raiz = Join-Path $Destino 'Imprenta LGCCC' }
    try { Atualizar-Catalogo ([bool]$Rapido) | Out-Null }
    catch { Escrever "Erro ao atualizar a lista: $($_.Exception.Message)" 'Red' }
    # Material de Apoio: 1x por dia na atualização automática; na manual, se tiver mais de 1 hora
    $horasApoio = 24; if (-not $Rapido) { $horasApoio = 1 }
    try { Atualizar-CatalogoApoio $horasApoio }
    catch { Escrever "Erro ao ler o Material de Apoio: $($_.Exception.Message)" 'Red' }
    Progresso $false '' 0 0 ''
    return
}

if (-not $Destino) {
    Add-Type -AssemblyName System.Windows.Forms
    $dlg = New-Object System.Windows.Forms.FolderBrowserDialog
    $dlg.Description = 'Escolha a pasta onde salvar o material da Imprenta LGCCC'
    $dlg.ShowNewFolderButton = $true
    if ($dlg.ShowDialog() -ne [System.Windows.Forms.DialogResult]::OK) {
        Write-Host 'Nenhuma pasta escolhida. Saindo.' -ForegroundColor Yellow
        return
    }
    $Destino = $dlg.SelectedPath
    try {
        if ($script:Cfg) { $script:Cfg.PastaDestino = $Destino; Salvar-Config $PSScriptRoot $script:Cfg }
        else { @{ PastaDestino = $Destino } | ConvertTo-Json | Set-Content -LiteralPath $ArquivoConfig -Encoding UTF8 }
    } catch {}
}

$Raiz = Join-Path $Destino 'Imprenta LGCCC'
$script:Raiz = $Raiz
Garantir-Pasta $Raiz
$script:Log = Join-Path $Raiz 'log.txt'
Ler-Registro

Escrever "Salvando em: $Raiz" 'Yellow'
if ($Raiz.Length -gt 60) {
    Escrever 'Aviso: a pasta escolhida tem um caminho longo. Se alguns arquivos falharem, use uma pasta curta, ex.: C:\Imprenta' 'Yellow'
}

# Confere o espaço livre antes de começar
try {
    $drive = New-Object System.IO.DriveInfo ([System.IO.Path]::GetPathRoot($Raiz))
    $livreGB = [math]::Round($drive.AvailableFreeSpace / 1GB, 1)
    $usoPct  = [math]::Round(100 * (1 - $drive.AvailableFreeSpace / $drive.TotalSize))
    Escrever "Espaço livre em $($drive.Name): $livreGB GB ($usoPct% usado)" 'Gray'
    $limite = 95
    if ($script:Cfg -and $script:Cfg.AlertaDiscoPct) { $limite = [math]::Max([int]$script:Cfg.AlertaDiscoPct, 95) }
    if ($livreGB -lt 5 -or $usoPct -ge $limite) {
        Escrever 'ATENÇÃO: o disco está quase cheio. Libere espaço antes de baixar.' 'Red'
        $resp = Read-Host 'Continuar mesmo assim? (S/N)'
        if ($resp -notmatch '^[sS]') { Escrever 'Cancelado.' 'Yellow'; Progresso $false '' 0 0 ''; return }
    }
} catch {}
$inicioExecucao = Get-Date

try {
    # 1) Estudos escolhidos na Central de Estudos
    Processar-Fila

    # 2) Modo "baixar tudo": percorre a lista inteira (só o que ainda não foi baixado)
    if ($ModoImprenta -eq 'tudo' -and -not $SoFila) {
        Escrever ''
        Escrever 'Atualizando a lista da Imprenta...' 'Yellow'
        $catalogo = Atualizar-Catalogo $true
        foreach ($lang in $Idiomas.Keys) {
            foreach ($s in $Secoes) {
                $daSecao = @($catalogo | Where-Object { $_.lang -eq $lang -and $_.secao -eq $s.Caminho })
                $falta = @($daSecao | Where-Object { -not (Ja-Baixado $_.id) })
                Escrever ''
                Escrever "## $($NomesIdioma[$lang]) / $($s[$lang]): $($daSecao.Count) itens, $($falta.Count) para baixar" 'Magenta'
                if ($falta.Count -eq 0) { continue }
                $pastaSecao = Join-Path (Join-Path $Raiz $NomesIdioma[$lang]) $s[$lang]
                Garantir-Pasta $pastaSecao
                $n = 0
                foreach ($i in $falta) {
                    $n++
                    Progresso $true "Baixando $($s[$lang]) ($($NomesIdioma[$lang]))" $n $falta.Count ([string]$i.titulo)
                    Write-Progress -Activity "$($NomesIdioma[$lang]) - $($s[$lang])" -Status "$n de $($falta.Count)" -PercentComplete ([int](100 * $n / $falta.Count))
                    try { Processar-Item $i.url $pastaSecao $lang $s.Caminho | Out-Null }
                    catch { $script:Falhas++; Escrever "   ! Erro em $($i.url) : $($_.Exception.Message)" 'Red' }
                }
                Write-Progress -Activity "$($NomesIdioma[$lang]) - $($s[$lang])" -Completed
                Salvar-Registro
            }
        }
    }
} finally {
    Salvar-Registro
}

# =====================================================================
#  Aulas das Escrituras (materiais das crianças) e Material de Apoio (WMB)
#  Esses sites montam as listas com JavaScript: usamos um Edge escondido.
# =====================================================================
$cdpArq = Join-Path $PSScriptRoot 'edge-cdp.ps1'
if (-not $SoFila -and ($BaixarAulas -or $BaixarMaterialApoio -or $BaixarCRPJ) -and (Test-Path -LiteralPath $cdpArq)) {
    Progresso $true 'Aulas, Material de Apoyo e guias' 0 0 ''
    . $cdpArq
    $cdp = $null
    try {
        $cdp = Iniciar-EdgeCDP

        if ($BaixarAulas) {
            $aulasDef = @{
                pt = @{ Url = 'https://clasesdelasescrituras.com/pt/material-didatico'; Pasta = 'Aulas das Escrituras (Material didático)'; Capa = 'Capa (imagem)' }
                es = @{ Url = 'https://clasesdelasescrituras.com/es/material-didactico'; Pasta = 'Clases de las Escrituras (Material didáctico)'; Capa = 'Portada (imagen)' }
            }
            foreach ($lang in $Idiomas.Keys) {
                $def = $aulasDef[$lang]
                if (-not $def) { continue }
                Escrever ''
                Escrever "## $($def.Pasta) — $($Idiomas[$lang])" 'Magenta'
                $itens = @()
                try { $itens = Ler-AulasCDP $cdp $def.Url } catch { Escrever "   ! Não consegui ler a lista: $($_.Exception.Message)" 'Red' }
                Escrever "   $($itens.Count) materiais encontrados" 'Gray'
                $pastaBase = Join-Path (Join-Path $Raiz $Idiomas[$lang]) $def.Pasta
                $n = 0
                foreach ($a in $itens) {
                    $n++
                    Write-Progress -Activity $def.Pasta -Status "$n de $($itens.Count)" -PercentComplete ([int](100 * $n / [math]::Max(1, $itens.Count)))
                    $nome = $a.titulo
                    if ($a.modulo) { $nome = ('Módulo {0:D2} - {1}' -f [int]$a.modulo, $a.titulo) }
                    $pasta = Join-Path $pastaBase (Nome-Seguro $nome 80)
                    Garantir-Pasta $pasta
                    Escrever "   > $nome" 'Cyan'
                    foreach ($u in @($a.pdfs)) {
                        if ($u -notmatch '^https://downloads\.carpa\.com/') { continue }
                        Baixar-Arquivo $u (Join-Path $pasta (Nome-Do-Download $u 'Material'))
                    }
                    if ($BaixarImagemCapa -and $a.imagem -match '^https://images\.carpa\.com/[^?]+\.(png|jpe?g|webp)') {
                        Baixar-Arquivo ($a.imagem -replace '\?.*$', '') (Join-Path $pasta ($def.Capa + '.' + $Matches[1].ToLower()))
                    }
                }
                Write-Progress -Activity $def.Pasta -Completed
            }
        }

        if ($BaixarCRPJ) {
            $crpjDef = @{
                pt = @{ Pasta = 'Centro do Reino de Paz e Justiça (Guias)'; Tema = 'Outros' }
                es = @{ Pasta = 'Centro del Reino de Paz y Justicia (Guías)'; Tema = 'Otros' }
            }
            foreach ($lang in $Idiomas.Keys) {
                $def = $crpjDef[$lang]
                if (-not $def) { continue }
                Escrever ''
                Escrever "## $($def.Pasta) — $($Idiomas[$lang])" 'Magenta'
                $itens = @()
                try { $itens = Ler-CRPJCDP $cdp $lang } catch { Escrever "   ! Não consegui ler a lista: $($_.Exception.Message)" 'Red' }
                Escrever "   $($itens.Count) arquivos encontrados" 'Gray'
                $pastaBase = Join-Path (Join-Path $Raiz $Idiomas[$lang]) $def.Pasta
                $n = 0
                foreach ($g in $itens) {
                    $n++
                    Write-Progress -Activity $def.Pasta -Status "$n de $($itens.Count)" -PercentComplete ([int](100 * $n / [math]::Max(1, $itens.Count)))
                    if ($g.url -notmatch '^https://assets\.centrodelreinodepazyjusticia\.com/') { continue }
                    $cat = 'Geral'; if ($g.categoria) { $cat = $g.categoria }
                    $tema = $def.Tema; if ($g.tema) { $tema = $g.tema }
                    $pasta = Join-Path (Join-Path $pastaBase (Nome-Seguro $cat 50)) (Nome-Seguro $tema 60)
                    Garantir-Pasta $pasta
                    $nomeArq = [System.Uri]::UnescapeDataString(($g.url -split '/')[-1] -replace '\?.*$', '')
                    $nomeArq = [System.Uri]::UnescapeDataString($nomeArq)
                    foreach ($c in [System.IO.Path]::GetInvalidFileNameChars()) { $nomeArq = $nomeArq.Replace([string]$c, ' ') }
                    if (-not $nomeArq.ToLower().EndsWith('.pdf')) { $nomeArq += '.pdf' }
                    Baixar-Arquivo $g.url (Join-Path $pasta $nomeArq)
                }
                Write-Progress -Activity $def.Pasta -Completed
            }
        }

        if ($BaixarMaterialApoio) {
            Escrever ''
            Escrever '## Material de Apoyo (WMB) — Biblioteca Dr. JBP' 'Magenta'
            $pastaMA = Join-Path $Raiz 'Material de Apoyo (WMB)'
            $pagina = 1; $paginas = 1; $total = 0; $feitos = 0
            do {
                $r = $null
                try { $r = Ler-MaterialApoioCDP $cdp $pagina } catch { Escrever "   ! Página $pagina : $($_.Exception.Message)" 'Red' }
                if (-not $r -or -not $r.linhas -or @($r.linhas).Count -eq 0) { break }
                if ($pagina -eq 1) {
                    $total = [int]$r.total
                    $paginas = [math]::Max(1, [math]::Ceiling($total / 64))
                    Escrever "   $total itens ($paginas páginas)" 'Gray'
                }
                foreach ($l in @($r.linhas)) {
                    $feitos++
                    Write-Progress -Activity 'Material de Apoyo (WMB)' -Status "$feitos de $total" -PercentComplete ([int](100 * [math]::Min(1, $feitos / [math]::Max(1, $total))))
                    $arqs = @(@($l.jbp) | Where-Object { $_ }) + @(@($l.oficial) | Where-Object { $_ })
                    if ($arqs.Count -eq 0) { continue }
                    $sub = 'Mensajes'; if ($l.tomo) { $sub = 'Tomos' }
                    $nome = $l.titulo
                    if ($l.codigo) { $nome = "$($l.codigo) - $($l.titulo)" }
                    $pasta = Join-Path (Join-Path $pastaMA $sub) (Nome-Seguro $nome 80)
                    Garantir-Pasta $pasta
                    foreach ($u in @($l.jbp)) { if ($u -match '^https://downloads\.carpa\.com/') { Baixar-Arquivo $u (Join-Path $pasta (Nome-Do-Download $u 'Biblioteca Dr. JBP')) } }
                    foreach ($u in @($l.oficial)) { if ($u -match '^https://downloads\.carpa\.com/') { Baixar-Arquivo $u (Join-Path $pasta (Nome-Do-Download $u 'Publicación oficial')) } }
                }
                $pagina++
            } while ($pagina -le $paginas -and $pagina -le 200)
            Write-Progress -Activity 'Material de Apoyo (WMB)' -Completed
        }
    } catch {
        $script:Falhas++
        Escrever "   ! Não consegui usar o Edge escondido: $($_.Exception.Message)" 'Red'
    } finally {
        Fechar-EdgeCDP $cdp
    }
}

Escrever ''
Escrever '==================== CONCLUÍDO ====================' 'Yellow'
Escrever "Baixados agora: $script:Baixados | Já existiam (pulados): $script:Pulados | Falhas: $script:Falhas" 'Yellow'
Escrever "Pasta: $Raiz" 'Yellow'
Progresso $false '' 0 0 ''

# Resumo para o painel (aba Estudos)
try {
    [ordered]@{
        ultimaExecucao = $inicioExecucao.ToString('dd/MM/yyyy HH:mm')
        baixados       = $script:Baixados
        pulados        = $script:Pulados
        falhas         = $script:Falhas
    } | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $Raiz 'status.json') -Encoding UTF8
} catch {}

# Atualiza o painel na hora, se ele estiver instalado
$atualizador = Join-Path $PSScriptRoot 'atualizar-dados.ps1'
if (Test-Path -LiteralPath $atualizador) {
    try { & $atualizador -Rapido } catch {}
}
if (-not $SoFila) { try { Start-Process explorer.exe -ArgumentList "`"$Raiz`"" } catch {} }
if ($SoFila) {
    Escrever 'Esta janela fecha sozinha em 10 segundos. Veja os baixados na Central de Estudos.' 'Gray'
    Start-Sleep -Seconds 10
}
