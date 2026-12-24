# Remove o Painel Carpa deste PC (não apaga os estudos baixados)
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}
Get-Process -Name 'Painel Carpa' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
try { Unregister-ScheduledTask -TaskName 'Painel Carpa - atualizar' -Confirm:$false -ErrorAction Stop; Write-Host 'Tarefa agendada removida.' } catch {}
foreach ($k in @('HKCU:\Software\Classes\carpapainel', 'HKCU:\Software\Classes\carpasites', 'HKCU:\Software\Classes\carpaconfig')) {
    if (Test-Path $k) { Remove-Item $k -Recurse -Force }
}
Write-Host 'Botões especiais removidos.'
$desk  = [Environment]::GetFolderPath('Desktop')
$start = [Environment]::GetFolderPath('Startup')
foreach ($f in @((Join-Path $desk 'Painel Carpa.lnk'), (Join-Path $start 'Painel Carpa.lnk'), (Join-Path $desk 'Baixar estudos (Imprenta).lnk'), (Join-Path $desk 'Central de Estudos.lnk'))) {
    if (Test-Path -LiteralPath $f) { Remove-Item -LiteralPath $f -Force }
}
Write-Host 'Atalhos removidos.'
$cache = Join-Path $env:LOCALAPPDATA 'CarpaPainel'
if (Test-Path -LiteralPath $cache) { Remove-Item -LiteralPath $cache -Recurse -Force -ErrorAction SilentlyContinue }
Write-Host ''
Write-Host 'Painel desinstalado. Os estudos baixados continuam na pasta de sempre.' -ForegroundColor Green
Write-Host 'Se quiser, apague também esta pasta do painel.' -ForegroundColor Green
