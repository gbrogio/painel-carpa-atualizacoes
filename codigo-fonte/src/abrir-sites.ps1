# Botão "Site + Imprenta": abre os dois links das Configurações no navegador padrão
$Dir = $PSScriptRoot
. (Join-Path $Dir 'config-comum.ps1')
$cfg = Ler-Config $Dir
foreach ($u in @($cfg.Links.SiteCarpa, $cfg.Links.Imprenta)) {
    if ($u -match '^https?://\S+$') { Start-Process $u; Start-Sleep -Milliseconds 700 }
}
