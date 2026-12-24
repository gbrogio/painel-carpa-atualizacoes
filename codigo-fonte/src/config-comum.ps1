# =====================================================================
#  config-comum.ps1  —  configurações do Painel Carpa (valores padrão
#  + leitura/gravação do config.json). Usado pelos outros scripts.
# =====================================================================

function Config-Padrao {
    return [ordered]@{
        PastaDestino     = ''
        # Script da Imprenta
        Idiomas          = @('pt', 'es')
        Secoes           = @('estudios', 'libros', 'material', 'himnario', 'wmb', 'estudios-tematicos')
        BaixarImagemCapa = $true
        BaixarAulas      = $true    # Aulas das Escrituras (materiais das crianças)
        BaixarMaterialApoio = $true # Material de Apoyo (WMB) - Biblioteca Dr. JBP
        BaixarCRPJ       = $true    # Centro del Reino de Paz y Justicia - guias (PDF)
        # 'escolher' = baixa só os estudos marcados na Central de Estudos
        # 'tudo'     = baixa tudo o que existe na Imprenta (como antes)
        ImprentaModo     = 'escolher'
        # Impressão (Central de Estudos > Imprimir)
        Impressao = [ordered]@{
            Impressora      = ''      # vazio = impressora padrão do Windows
            ImpressoraCapa  = ''      # vazio = a mesma do miolo
            PapelMiolo      = 'A4'    # A4 ou letter (Carta)
            PapelCapa       = 'A4'    # tamanho do papel fotográfico 230g
            FrenteVersoAuto = $true   # a impressora faz frente e verso sozinha?
            BandejaCapa     = ''      # nº ou nome da bandeja do papel fotográfico (opcional)
            PaginasPorParte = 100     # imprimir o miolo em partes de N páginas
        }
        # Painel
        LarguraPainel    = 360
        IntervaloMin     = 10
        AlertaDiscoPct   = 90
        AbrirAoIniciar   = $true
        # Links dos botões
        Links = [ordered]@{
            SiteCarpa      = 'https://carpa.com'
            Imprenta       = 'https://imprenta.carpa.com/pt'
            YouTubeOficial = 'https://www.youtube.com/user/grancarpacatedral'
            YouTubePT      = 'https://carpa.com/pt/en-vivo'
            Radio          = 'https://carpa.com/pt/en-vivo'
            Aulas          = 'https://clasesdelasescrituras.com/pt'
            YouTubeAulas   = 'https://www.youtube.com/@ClasesDeLasEscrituras'
            MaterialApoio  = 'https://carpa.com/pt/material-apoyo'
        }
        # Anotações do satélite (aba Satélite)
        Satelite = [ordered]@{
            Nome         = 'Amazonas 3 · 61° O'
            Frequencia   = '4140 MHz'
            FreqOriginal = '4139,4 MHz'
            SymbolRate   = '4543'
            FEC          = '3/4'
            Polarizacao  = 'Horizontal (H)'
            AudioPT      = 'par estéreo 2, canal direito (R)'
            AnelLNB      = '38'
            Skew         = '≈ 22°'
            SkewGraus    = 22
            Azimute      = '336°'
            Bussola      = '≈ 356°'
            Elevacao     = '62°'
            Local        = 'Chácara Mãe Natureza (perto da Tsuru) · Pres. Prudente'
            Observacao   = 'Skew calculado; você lembrava 35° — conferir.'
        }
    }
}

function Ler-Config([string]$Dir) {
    $cfg = Config-Padrao
    $arq = Join-Path $Dir 'config.json'
    if (Test-Path -LiteralPath $arq) {
        try {
            $lido = Get-Content -LiteralPath $arq -Raw -Encoding UTF8 | ConvertFrom-Json
            foreach ($p in $lido.PSObject.Properties) {
                if ($p.Name -in @('Links', 'Satelite', 'Impressao') -and $p.Value) {
                    foreach ($q in $p.Value.PSObject.Properties) { $cfg[$p.Name][$q.Name] = $q.Value }
                } elseif ($cfg.Contains($p.Name)) {
                    $cfg[$p.Name] = $p.Value
                }
            }
        } catch {}
    }
    return $cfg
}

function Salvar-Config([string]$Dir, $cfg) {
    $json = $cfg | ConvertTo-Json -Depth 5
    [System.IO.File]::WriteAllText((Join-Path $Dir 'config.json'), $json, (New-Object System.Text.UTF8Encoding $true))
}

# Atalho "Painel Carpa" na pasta Inicializar do Windows
function Ajustar-Inicializacao([string]$Dir, [bool]$ligar) {
    $lnk = Join-Path ([Environment]::GetFolderPath('Startup')) 'Painel Carpa.lnk'
    if ($ligar) {
        $sh = New-Object -ComObject WScript.Shell
        $a = $sh.CreateShortcut($lnk)
        $exe = Join-Path $Dir 'Painel Carpa.exe'
        if (Test-Path -LiteralPath $exe) { $a.TargetPath = $exe; $a.Arguments = '' }
        else { $a.TargetPath = 'wscript.exe'; $a.Arguments = "`"$Dir\oculto.vbs`" `"$Dir\abrir-painel.ps1`"" }
        $a.WorkingDirectory = $Dir
        $a.IconLocation = "$env:WINDIR\System32\shell32.dll,13"
        $a.Save()
    } elseif (Test-Path -LiteralPath $lnk) {
        Remove-Item -LiteralPath $lnk -Force
    }
}

# Cria/atualiza a tarefa que atualiza os dados de X em X minutos
function Ajustar-Tarefa([string]$Dir, [int]$minutos) {
    if ($minutos -lt 5) { $minutos = 5 }
    $acao = New-ScheduledTaskAction -Execute 'wscript.exe' -Argument "`"$Dir\oculto.vbs`" `"$Dir\atualizar-dados.ps1`""
    $gat  = New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(1) -RepetitionInterval (New-TimeSpan -Minutes $minutos) -RepetitionDuration (New-TimeSpan -Days 3650)
    $conf = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit (New-TimeSpan -Minutes 5)
    Register-ScheduledTask -TaskName 'Painel Carpa - atualizar' -Action $acao -Trigger $gat -Settings $conf -Force | Out-Null
}
