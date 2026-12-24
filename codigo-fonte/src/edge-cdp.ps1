# =====================================================================
#  edge-cdp.ps1  —  controla um Edge escondido (DevTools Protocol) para
#  ler páginas que só aparecem com JavaScript (paginação por botões etc.)
#  Usado pelo Baixar-Imprenta.ps1
# =====================================================================

function Achar-EdgeExe {
    foreach ($p in @("${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe",
                     "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe",
                     "$env:LOCALAPPDATA\Microsoft\Edge\Application\msedge.exe")) {
        if ($p -and (Test-Path -LiteralPath $p)) { return $p }
    }
    return $null
}

function Iniciar-EdgeCDP {
    $edge = Achar-EdgeExe
    if (-not $edge) { throw 'Microsoft Edge não encontrado.' }
    $porta = Get-Random -Minimum 9300 -Maximum 9800
    $perfil = Join-Path $env:LOCALAPPDATA 'CarpaPainel\edge-cdp'
    $proc = Start-Process -FilePath $edge -PassThru -WindowStyle Hidden -ArgumentList @(
        '--headless=new', '--disable-gpu', '--no-first-run', '--mute-audio',
        "--remote-debugging-port=$porta", "--user-data-dir=`"$perfil`"", 'about:blank')
    $lista = $null
    for ($i = 0; $i -lt 40 -and -not $lista; $i++) {
        Start-Sleep -Milliseconds 500
        try {
            $wc = New-Object System.Net.WebClient
            $wc.Proxy = $null
            $lista = $wc.DownloadString("http://127.0.0.1:$porta/json/list") | ConvertFrom-Json
            $wc.Dispose()
        } catch {}
    }
    if (-not $lista) { try { Stop-Process -Id $proc.Id -Force } catch {}; throw 'O Edge escondido não respondeu.' }
    $alvo = @($lista | Where-Object { $_.type -eq 'page' })[0]
    $ws = New-Object System.Net.WebSockets.ClientWebSocket
    try { $ws.Options.Proxy = $null } catch {}
    $ws.ConnectAsync([Uri]$alvo.webSocketDebuggerUrl, [Threading.CancellationToken]::None).Wait(15000) | Out-Null
    return @{ Proc = $proc; WS = $ws; Id = 0 }
}

function CDP-Enviar($s, [string]$metodo, $params) {
    $s.Id++
    $id = $s.Id
    $json = @{ id = $id; method = $metodo; params = $params } | ConvertTo-Json -Depth 10 -Compress
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($json)
    $seg = New-Object 'System.ArraySegment[byte]' -ArgumentList @(, $bytes)
    $s.WS.SendAsync($seg, [System.Net.WebSockets.WebSocketMessageType]::Text, $true, [Threading.CancellationToken]::None).Wait(15000) | Out-Null
    $buf = New-Object byte[] 262144
    $limite = (Get-Date).AddSeconds(120)
    while ((Get-Date) -lt $limite) {
        $ms = New-Object System.IO.MemoryStream
        do {
            $rseg = New-Object 'System.ArraySegment[byte]' -ArgumentList @(, $buf)
            $t = $s.WS.ReceiveAsync($rseg, [Threading.CancellationToken]::None)
            if (-not $t.Wait(120000)) { throw 'O Edge escondido parou de responder.' }
            $r = $t.Result
            $ms.Write($buf, 0, $r.Count)
        } while (-not $r.EndOfMessage)
        $txt = [System.Text.Encoding]::UTF8.GetString($ms.ToArray())
        if ($txt -match ('"id":' + $id + '[,}]')) {
            $obj = $txt | ConvertFrom-Json
            if ($obj.id -eq $id) { return $obj }
        }
    }
    throw 'Tempo esgotado esperando o Edge.'
}

# Roda JavaScript na página e devolve o valor (texto)
function CDP-Avaliar($s, [string]$js) {
    $r = CDP-Enviar $s 'Runtime.evaluate' @{ expression = $js; awaitPromise = $true; returnByValue = $true; timeout = 110000 }
    if ($r.result -and $r.result.result) { return $r.result.result.value }
    return $null
}

function CDP-Abrir($s, [string]$url) {
    CDP-Enviar $s 'Page.navigate' @{ url = $url } | Out-Null
    for ($i = 0; $i -lt 60; $i++) {
        Start-Sleep -Milliseconds 500
        try { if ((CDP-Avaliar $s 'document.readyState') -eq 'complete') { break } } catch {}
    }
    Start-Sleep -Milliseconds 1500
}

function Fechar-EdgeCDP($s) {
    if (-not $s) { return }
    try { $s.WS.Dispose() } catch {}
    try { Stop-Process -Id $s.Proc.Id -Force -ErrorAction SilentlyContinue } catch {}
}

# ---------- Aulas das Escrituras: todos os materiais didáticos ----------
$script:JS_AULAS = @'
(async () => {
  const dorme = ms => new Promise(r => setTimeout(r, ms));
  const vistos = new Set(), itens = [];
  for (let i = 0; i < 40 && !document.querySelector('table tbody tr'); i++) await dorme(500);
  for (let pag = 0; pag < 40; pag++) {
    let novos = 0;
    document.querySelectorAll('table tbody tr').forEach(tr => {
      const det = tr.querySelector('a[href*="/material-dida"]');
      if (!det || vistos.has(det.href)) return;
      vistos.add(det.href); novos++;
      const img = tr.querySelector('img');
      const txt = tr.innerText || '';
      const mod = (txt.match(/m[óo]dulo\s*(\d+)/i) || [])[1] || '';
      const tm = tr.querySelector('time');
      itens.push({
        titulo: (img && img.alt) || det.href.split('/').pop(),
        modulo: mod, data: tm ? tm.innerText.trim() : '', url: det.href,
        pdfs: [...tr.querySelectorAll('a[href*="downloads.carpa.com"]')].map(a => a.href),
        imagem: img ? img.src : ''
      });
    });
    const prox = [...document.querySelectorAll('button')].find(b => /»/.test(b.textContent));
    if (!prox || prox.disabled || novos === 0) break;
    prox.click();
    await dorme(2500);
  }
  return JSON.stringify(itens);
})()
'@

# ---------- Material de Apoio: uma página da tabela ----------
$script:JS_APOIO = @'
(async () => {
  const dorme = ms => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 60 && document.querySelectorAll('table tbody tr td').length < 6; i++) await dorme(500);
  await dorme(800);
  const h1 = document.querySelector('h1');
  const total = parseInt(((h1 && h1.innerText) || '').replace(/\D+/g, ' ').trim().split(' ')[0] || '0', 10);
  const linhas = [...document.querySelectorAll('table tbody tr')].map(tr => {
    const td = [...tr.children];
    const t = i => td[i] ? td[i].innerText.trim() : '';
    const l = i => td[i] ? [...td[i].querySelectorAll('a[href*="downloads.carpa.com"]')].map(a => a.href) : [];
    return { codigo: t(1), titulo: t(2), jbp: l(4), oficial: l(5), tomo: !!(td[0] && td[0].querySelector('button')) };
  }).filter(x => x.titulo);
  return JSON.stringify({ total: total, linhas: linhas });
})()
'@

# ---------- Centro del Reino de Paz y Justicia: Recursos y Descargas ----------
$script:JS_CRPJ = @'
(async () => {
  const dorme = ms => new Promise(r => setTimeout(r, ms));
  const sel = 'a[href*="/api/descargar?u="]';
  for (let i = 0; i < 60 && document.querySelectorAll(sel).length < 3; i++) await dorme(500);
  await dorme(1000);
  const vistos = new Set(), itens = [];
  document.querySelectorAll(sel).forEach(a => {
    let u = '';
    try { u = new URL(a.href, location.href).searchParams.get('u') || ''; } catch (e) {}
    if (!/^https:\/\/assets\.centrodelreinodepazyjusticia\.com\//.test(u) || vistos.has(u)) return;
    let box = a.parentElement;
    for (let i = 0; i < 8 && box && !box.querySelector('input[type=checkbox],[role=checkbox]'); i++) box = box.parentElement;
    if (!box || box.querySelectorAll('input[type=checkbox],[role=checkbox]').length !== 1) return;  // só itens da lista de Recursos
    let tipo = '', categoria = '', tema = '';
    {
      const ps = [...box.querySelectorAll('p')];
      if (ps[0]) { const sp = [...ps[0].children].map(x => (x.innerText || x.textContent || '').trim()).filter(Boolean); tipo = sp[0] || ''; categoria = sp[1] || ''; }
      if (ps[1]) tema = ((ps[1].innerText || ps[1].textContent || '').split('·')[0] || '').trim();
    }
    vistos.add(u);
    itens.push({ url: u, tipo: tipo, categoria: categoria, tema: tema });
  });
  return JSON.stringify(itens);
})()
'@

function Ler-CRPJCDP($s, [string]$lang) {
    CDP-Abrir $s "https://www.centrodelreinodepazyjusticia.com/$lang/programas"
    $json = CDP-Avaliar $s $script:JS_CRPJ
    if (-not $json) { return @() }
    return @($json | ConvertFrom-Json)
}

function Ler-AulasCDP($s, [string]$url) {
    CDP-Abrir $s $url
    $json = CDP-Avaliar $s $script:JS_AULAS
    if (-not $json) { return @() }
    return @($json | ConvertFrom-Json)
}

function Ler-MaterialApoioCDP($s, [int]$pagina) {
    CDP-Abrir $s "https://carpa.com/es/material-apoyo?view=table&perPage=64&page=$pagina"
    $json = CDP-Avaliar $s $script:JS_APOIO
    if (-not $json) { return $null }
    return ($json | ConvertFrom-Json)
}
