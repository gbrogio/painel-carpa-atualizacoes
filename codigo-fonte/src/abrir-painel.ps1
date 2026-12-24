# Abre o Painel Carpa como uma janela fina no lado direito da tela (Edge em modo app)
$Dir = $PSScriptRoot
# Se existir o "Painel Carpa.exe", ele abre o painel com a barra de título estilizada
$exe = Join-Path $Dir 'Painel Carpa.exe'
if (Test-Path -LiteralPath $exe) { Start-Process -FilePath $exe -WorkingDirectory $Dir; return }

. (Join-Path $Dir 'config-comum.ps1')
$Largura = [int](Ler-Config $Dir).LarguraPainel   # muda em Configurações › Painel
if ($Largura -lt 280) { $Largura = 360 }

if (-not (Test-Path -LiteralPath (Join-Path $Dir 'dados.js'))) {
    try { & (Join-Path $Dir 'atualizar-dados.ps1') -Rapido } catch {}
}

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$wa = [System.Windows.Forms.Screen]::PrimaryScreen.WorkingArea
$escala = 1.0
try { $g = [System.Drawing.Graphics]::FromHwnd([IntPtr]::Zero); $escala = $g.DpiX / 96; $g.Dispose() } catch {}
$alturaTela = [int]($wa.Height / $escala)
$direita    = [int]($wa.Right / $escala)
$topo       = [int]($wa.Top / $escala)
$x = $direita - $Largura

$edge = $null
foreach ($p in @("${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe",
                 "$env:ProgramFiles\Microsoft\Edge\Application\msedge.exe",
                 "$env:LOCALAPPDATA\Microsoft\Edge\Application\msedge.exe")) {
    if ($p -and (Test-Path -LiteralPath $p)) { $edge = $p; break }
}
$url = ([System.Uri](Join-Path $Dir 'painel.html')).AbsoluteUri
if (-not $edge) { Start-Process $url; return }

$perfil = Join-Path $env:LOCALAPPDATA 'CarpaPainel\edge-app'
Start-Process -FilePath $edge -ArgumentList @(
    "--app=`"$url`"",
    "--window-size=$Largura,$alturaTela",
    "--window-position=$x,$topo",
    "--user-data-dir=`"$perfil`"",
    '--no-first-run',
    '--allow-file-access-from-files'
)

# Atualiza tudo em segundo plano (programação e último estudo usam o Edge escondido)
Start-Process -FilePath 'wscript.exe' -ArgumentList @("`"$Dir\oculto.vbs`"", "`"$Dir\atualizar-dados.ps1`"")
