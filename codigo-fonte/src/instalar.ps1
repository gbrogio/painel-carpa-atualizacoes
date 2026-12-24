# =====================================================================
#  instalar.ps1  —  instala o Painel Carpa neste PC (só para este usuário,
#  não precisa ser administrador). Pode rodar de novo sem problema.
#   -Janela : mostra telas de progresso e "Pronto!" em vez do console
# =====================================================================
param([switch]$Janela)
$ErrorActionPreference = 'Stop'
$Dir = $PSScriptRoot
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}
. (Join-Path $Dir 'config-comum.ps1')
if ($Janela) { . (Join-Path $Dir 'telas.ps1') }

$Etapas = @('Pasta dos estudos', 'Botões do painel', 'Atualização automática', 'Atalhos', 'Buscando os dados', 'Abrindo o painel')
$Avisos = @()
function Passo([string]$t) {
    if ($Janela) { Etapa $t 'andando' } else { Write-Host ''; Write-Host "» $t" -ForegroundColor Cyan }
}
function Feito([string]$t, [string]$detalhe = '') {
    if ($Janela) { Etapa $t 'ok' } elseif ($detalhe) { Write-Host "   $detalhe" } else { Write-Host '   ok' }
}
function Aviso([string]$t, [string]$msg) {
    $script:Avisos += $msg
    if ($Janela) { Etapa $t 'aviso' } else { Write-Host "   $msg" -ForegroundColor Yellow }
}

if (-not $Janela) {
    Write-Host '==============================================' -ForegroundColor Yellow
    Write-Host '   Instalando o Painel Carpa' -ForegroundColor Yellow
    Write-Host '==============================================' -ForegroundColor Yellow
    Write-Host "Pasta do painel: $Dir"
}
if ($Dir -like "$env:TEMP*" -or $Dir -like '*\AppData\Local\Temp\*') {
    $m = "Parece que o painel está sendo instalado de dentro do .zip.`nExtraia a pasta primeiro (botão direito no .zip › Extrair tudo) e rode o instalador de lá."
    if ($Janela) { Mostrar-Erro $m } else { Write-Host $m -ForegroundColor Red }
    return
}
if ($Janela) { Mostrar-Progresso $Etapas }

# 1) Pasta onde o script salva o material da Imprenta
$e = 'Pasta dos estudos'; Passo $e
$cfg = Ler-Config $Dir
if (-not $cfg.PastaDestino -or -not (Test-Path -LiteralPath $cfg.PastaDestino)) {
    Add-Type -AssemblyName System.Windows.Forms
    $dlg = New-Object System.Windows.Forms.FolderBrowserDialog
    $dlg.Description = 'Escolha a pasta onde salvar o material da Imprenta (ex.: C:\Imprenta)'
    $dlg.ShowNewFolderButton = $true
    $dono = $null
    if ($Janela -and $script:Prog) { $dono = $script:Prog }
    if ($dlg.ShowDialog($dono) -ne [System.Windows.Forms.DialogResult]::OK) {
        if ($Janela) { Fechar-Progresso; Mostrar-Erro 'Instalação cancelada: nenhuma pasta foi escolhida para os estudos.' }
        else { Write-Host 'Instalação cancelada.' -ForegroundColor Yellow }
        return
    }
    $cfg.PastaDestino = $dlg.SelectedPath
}
Salvar-Config $Dir $cfg
Feito $e $cfg.PastaDestino

# 2) Links especiais (usados quando o painel abre direto no Edge, sem o .exe)
$e = 'Botões do painel'; Passo $e
try {
    function Registrar-Protocolo([string]$nome, [string]$desc, [string]$comando) {
        $k = "HKCU:\Software\Classes\$nome"
        New-Item -Path $k -Force | Out-Null
        Set-ItemProperty -Path $k -Name '(default)' -Value "URL:$desc"
        Set-ItemProperty -Path $k -Name 'URL Protocol' -Value ''
        New-Item -Path "$k\shell\open\command" -Force | Out-Null
        Set-ItemProperty -Path "$k\shell\open\command" -Name '(default)' -Value $comando
    }
    $ps = "$env:WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe"
    $ws = "$env:WINDIR\System32\wscript.exe"
    Registrar-Protocolo 'carpapainel' 'Painel Carpa - Baixar estudos' "`"$ps`" -NoProfile -NoExit -ExecutionPolicy Bypass -STA -File `"$Dir\Baixar-Imprenta.ps1`""
    Registrar-Protocolo 'carpasites'  'Painel Carpa - Abrir sites'     "`"$ws`" `"$Dir\oculto.vbs`" `"$Dir\abrir-sites.ps1`""
    Registrar-Protocolo 'carpaconfig' 'Painel Carpa - Configurações'   "`"$ps`" -NoProfile -ExecutionPolicy Bypass -STA -WindowStyle Hidden -File `"$Dir\configuracoes.ps1`""
    Feito $e
} catch { Aviso $e "Botões especiais: $($_.Exception.Message)" }

# 3) Tarefa agendada: atualiza os dados
$e = 'Atualização automática'; Passo $e
try { Ajustar-Tarefa $Dir ([int]$cfg.IntervaloMin); Feito $e }
catch { Aviso $e 'Não consegui criar a atualização automática; o painel atualiza ao abrir.' }

# 4) Atalhos
$e = 'Atalhos'; Passo $e
try {
    $sh = New-Object -ComObject WScript.Shell
    $desk = [Environment]::GetFolderPath('Desktop')
    $a = $sh.CreateShortcut((Join-Path $desk 'Painel Carpa.lnk'))
    $exe = Join-Path $Dir 'Painel Carpa.exe'
    if (Test-Path -LiteralPath $exe) { $a.TargetPath = $exe; $a.Arguments = '' }
    else { $a.TargetPath = 'wscript.exe'; $a.Arguments = "`"$Dir\oculto.vbs`" `"$Dir\abrir-painel.ps1`"" }
    $a.WorkingDirectory = $Dir; $a.IconLocation = "$env:WINDIR\System32\shell32.dll,13"; $a.Save()
    # Central de Estudos: escolher o que baixar, baixados e impressão
    if (Test-Path -LiteralPath $exe) {
        $c = $sh.CreateShortcut((Join-Path $desk 'Central de Estudos.lnk'))
        $c.TargetPath = $exe; $c.Arguments = '--central'; $c.WorkingDirectory = $Dir
        $c.IconLocation = "$env:WINDIR\System32\shell32.dll,16"; $c.Description = 'Escolher estudos, ver os baixados e imprimir'
        $c.Save()
    }
    # o download agora fica na aba Estudos do painel: tira o atalho antigo, se existir
    $velho = Join-Path $desk 'Baixar estudos (Imprenta).lnk'
    if (Test-Path -LiteralPath $velho) { Remove-Item -LiteralPath $velho -Force -ErrorAction SilentlyContinue }
    Ajustar-Inicializacao $Dir ([bool]$cfg.AbrirAoIniciar)
    Feito $e 'Área de trabalho: "Painel Carpa" e "Central de Estudos"'
} catch { Aviso $e "Atalhos: $($_.Exception.Message)" }

# 5) Primeira coleta de dados
$e = 'Buscando os dados'; Passo $e
if ($Janela) {
    # roda em outro processo para a janela não travar
    $p = Start-Process -FilePath "$env:WINDIR\System32\WindowsPowerShell\v1.0\powershell.exe" -ArgumentList @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-WindowStyle', 'Hidden', '-File', "`"$Dir\atualizar-dados.ps1`"") -WindowStyle Hidden -PassThru
    $limite = (Get-Date).AddSeconds(150)
    while (-not $p.HasExited -and (Get-Date) -lt $limite) { [System.Windows.Forms.Application]::DoEvents(); Start-Sleep -Milliseconds 150 }
    if (Test-Path -LiteralPath (Join-Path $Dir 'dados.js')) { Feito $e } else { Aviso $e 'Os dados ainda não chegaram; o painel tenta de novo sozinho.' }
} else {
    try { & (Join-Path $Dir 'atualizar-dados.ps1'); Feito $e } catch { Aviso $e $_.Exception.Message }
}

# 6) Abre o painel
$e = 'Abrindo o painel'; Passo $e
try { & (Join-Path $Dir 'abrir-painel.ps1'); Feito $e } catch { Aviso $e "Não consegui abrir o painel: $($_.Exception.Message)" }

if ($Janela) {
    Start-Sleep -Milliseconds 600
    Fechar-Progresso
    Mostrar-Pronto $Dir $cfg.PastaDestino $Avisos
} else {
    Write-Host ''
    Write-Host 'Pronto! O painel está aberto no lado direito da tela.' -ForegroundColor Green
    Write-Host 'A engrenagem no painel abre as Configurações (pasta, links, satélite, largura...).' -ForegroundColor Green
}
