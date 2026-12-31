# =============================================================================
# CrateDesk auf einem Windows-Rechner einrichten, z. B. auf einem Mini-PC.
#
# PowerShell als Administrator oeffnen und ausfuehren:
#   irm https://raw.githubusercontent.com/jeckersberger/Crate_Desk/main/scripts/install-windows.ps1 | iex
#
# Nur pruefen, nichts aendern:  $env:CRATEDESK_CHECK = 1  vor dem Aufruf setzen.
# Ohne Rueckfragen:             $env:CRATEDESK_PORT, $env:CRATEDESK_URL und $env:CRATEDESK_YES = 1 setzen.
#
# CrateDesk laeuft in Docker Desktop, die Dateien liegen in der WSL-Umgebung "Ubuntu"
# unter /opt/cratedesk. Eingerichtet wird mit demselben Skript wie auf einem Server.
# Nur ASCII-Zeichen: Windows PowerShell 5.1 liest Umlaute je nach Aufruf falsch.
# =============================================================================
& {
    $ErrorActionPreference = 'Stop'
    $env:WSL_UTF8 = '1'
    $distro = 'Ubuntu'
    $folder = '/opt/cratedesk'
    $installer = 'https://raw.githubusercontent.com/jeckersberger/Crate_Desk/main/scripts/install.sh'
    $checkOnly = [bool]$env:CRATEDESK_CHECK

    function Step($text) { Write-Host "`n=== $text ===" -ForegroundColor Cyan }
    function Hint($text) { Write-Host "Hinweis: $text" -ForegroundColor Yellow }
    # Beendet nur das Skript, nicht das Fenster: es laeuft auch ueber "irm | iex".
    function Stop-Setup($text) { throw "CRATEDESK: $text" }

    function Ask($question, $default) {
        if ($env:CRATEDESK_YES) { return $default }
        $answer = Read-Host "$question [$default]"
        if ($answer) { $answer.Trim() } else { $default }
    }

    # Fuehrt ein Programm aus und liefert nur, ob es geklappt hat.
    function Test-Command([scriptblock]$command) {
        $previous = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try { & $command *> $null; return $LASTEXITCODE -eq 0 } catch { return $false } finally { $ErrorActionPreference = $previous }
    }

    function Test-Admin {
        $me = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
        $me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
    }

    function Test-PortFree([int]$port) {
        -not (Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue)
    }

    # Netz mit Verbindung nach draussen, nicht die virtuellen Karten von WSL und Docker.
    function Get-LocalNetwork {
        Get-NetIPConfiguration | Where-Object { $_.IPv4DefaultGateway -and $_.NetAdapter.Status -eq 'Up' } |
            Sort-Object { $_.NetIPv4Interface.InterfaceMetric } | Select-Object -First 1
    }

    function Find-DockerDesktop {
        $path = Join-Path $env:ProgramFiles 'Docker\Docker\Docker Desktop.exe'
        if (Test-Path $path) { $path }
    }

    function Test-Distro { Test-Command { wsl.exe -d $distro -u root -- true } }

    function Assert-Computer {
        Step 'Rechner pruefen'
        $system = Get-CimInstance Win32_ComputerSystem
        $build = [Environment]::OSVersion.Version.Build
        $memory = [math]::Round($system.TotalPhysicalMemory / 1GB)
        $free = [math]::Round((Get-PSDrive ($env:SystemDrive.TrimEnd(':'))).Free / 1GB)
        Write-Host "Windows-Build $build, $memory GB Arbeitsspeicher, $free GB frei auf $env:SystemDrive"
        if (-not [Environment]::Is64BitOperatingSystem -or $build -lt 19045) { Stop-Setup 'Noetig ist Windows 10 (22H2) oder Windows 11 mit 64 Bit. Bitte zuerst Windows aktualisieren.' }
        if ($memory -lt 7) { Stop-Setup 'Unter Windows sind mindestens 8 GB Arbeitsspeicher noetig.' }
        if ($free -lt 20) { Stop-Setup "Auf $env:SystemDrive sind mindestens 20 GB freier Speicher noetig." }
        $processor = Get-CimInstance Win32_Processor | Select-Object -First 1
        if (-not $system.HypervisorPresent -and -not $processor.VirtualizationFirmwareEnabled) {
            Stop-Setup 'Die Virtualisierung ist ausgeschaltet. Bitte im BIOS/UEFI "Virtualization", "VT-x" oder "SVM" einschalten.'
        }
    }

    function Install-Linux {
        Step 'WSL mit Ubuntu'
        if (Test-Distro) { Write-Host 'Vorhanden.'; return }
        if ($checkOnly) { Hint 'Ubuntu fehlt und wird bei der Einrichtung installiert.'; return }
        wsl.exe --install -d $distro --no-launch
        if (Test-Distro) { return }
        Stop-Setup 'Windows muss neu gestartet werden, damit WSL laeuft. Danach diesen Befehl einfach noch einmal ausfuehren.'
    }

    function Install-Docker {
        Step 'Docker Desktop'
        $program = Find-DockerDesktop
        if (-not $program) {
            if ($checkOnly) { Hint 'Docker Desktop fehlt und wird bei der Einrichtung installiert.'; return }
            if (-not (Get-Command winget.exe -ErrorAction SilentlyContinue)) { Stop-Setup 'Bitte Docker Desktop von https://www.docker.com installieren und diesen Befehl noch einmal ausfuehren.' }
            # Die Lizenzbedingungen bestaetigt der Mensch am Rechner, nicht das Skript.
            winget.exe install --exact --id Docker.DockerDesktop --source winget
            $program = Find-DockerDesktop
            if (-not $program) { Stop-Setup 'Docker Desktop wurde nicht installiert.' }
        }
        $env:Path = "$(Split-Path $program)\resources\bin;$env:Path"
        if (Test-Command { docker.exe info }) { Write-Host 'Laeuft.' }
        elseif ($checkOnly) { Hint 'Docker Desktop ist installiert, laeuft aber nicht.'; return }
        else {
            Start-Process $program
            Write-Host 'Docker Desktop startet. Beim ersten Mal dort bitte die Bedingungen bestaetigen; eine Anmeldung ist nicht noetig.'
            $end = (Get-Date).AddMinutes(10)
            while (-not (Test-Command { docker.exe info })) {
                if ((Get-Date) -gt $end) { Stop-Setup 'Docker Desktop ist nicht bereit. Bitte dort nachsehen und diesen Befehl noch einmal ausfuehren.' }
                Start-Sleep -Seconds 5
            }
        }
        if (-not (Test-Command { wsl.exe -d $distro -u root -- docker info })) {
            $text = "Docker Desktop ist mit $distro nicht verbunden. Bitte in Docker Desktop unter Settings, Resources, WSL integration den Schalter fuer $distro einschalten"
            if ($checkOnly) { Hint "$text."; return }
            Stop-Setup "$text und diesen Befehl noch einmal ausfuehren."
        }
    }

    function Install-CrateDesk {
        Step 'CrateDesk'
        $network = Get-LocalNetwork
        $address = if ($network) { @($network.IPv4Address)[0].IPAddress } else { 'localhost' }
        $existing = Test-Command { wsl.exe -d $distro -u root -- test -s "$folder/.env" }
        $settings = @("CRATEDESK_DIR=$folder", 'CRATEDESK_YES=1')
        if ($existing) {
            Write-Host 'Schon eingerichtet, die Einstellungen bleiben.'
            $port = [int](wsl.exe -d $distro -u root -- sed -n 's/^TRAEFIK_HTTP_PORT=//p' "$folder/.env")
        } else {
            $free = 80, 8090, 8091, 8092 | Where-Object { Test-PortFree $_ } | Select-Object -First 1
            if ($checkOnly) { Write-Host "Adresse im eigenen Netz: http://$address, freier Port: $free"; return }
            $port = if ($env:CRATEDESK_PORT) { $env:CRATEDESK_PORT } else { Ask 'Port fuer CrateDesk' $free }
            if ($port -notmatch '^\d{1,5}$' -or [int]$port -lt 1 -or [int]$port -gt 65535) { Stop-Setup "Ungueltiger Port: $port" }
            if (-not (Test-PortFree $port)) { Stop-Setup "Port $port ist schon belegt." }
            $url = "http://$address"
            if ([int]$port -ne 80) { $url += ":$port" }
            $url = if ($env:CRATEDESK_URL) { $env:CRATEDESK_URL } else { Ask 'Adresse, unter der CrateDesk aufgerufen wird' $url }
            if ($url -notmatch '^https?://[A-Za-z0-9.:-]+/?$') { Stop-Setup 'Die Adresse muss wie http://192.168.1.20:8090 oder https://lager.example.de aussehen.' }
            $settings += "CRATEDESK_PORT=$port", "CRATEDESK_URL=$url"
        }
        if ($checkOnly) { return }
        wsl.exe -d $distro -u root --cd / -- env @settings bash -c "set -o pipefail; curl -fsSL $installer | bash"
        if ($LASTEXITCODE -ne 0) { Stop-Setup 'Die Einrichtung ist nicht fertig geworden. Die Meldung steht oben.' }
        Set-Network ([int]$port) $network
        Set-DailyTasks
    }

    function Set-Network([int]$port, $network) {
        Step 'Zugriff aus dem eigenen Netz'
        Get-NetFirewallRule -Name 'CrateDesk' -ErrorAction SilentlyContinue | Remove-NetFirewallRule
        New-NetFirewallRule -Name 'CrateDesk' -DisplayName 'CrateDesk' -Direction Inbound -Action Allow -Protocol TCP -LocalPort $port -Profile Private, Domain | Out-Null
        Write-Host "Port $port ist in privaten Netzen freigegeben."
        if ($network -and $network.NetProfile.NetworkCategory -eq 'Public') {
            Hint 'Windows behandelt dieses Netz als oeffentlich, andere Geraete kommen nicht auf CrateDesk. Im eigenen Netz unter Einstellungen, Netzwerk und Internet auf "Privates Netzwerk" umstellen.'
        }
        Hint 'Die Adresse des Rechners sollte sich nicht aendern. Bitte im Router fest vergeben.'
    }

    function Set-DailyTasks {
        Step 'Autostart, Sicherung und Energie'
        $user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
        $principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive
        $options = New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Hours 2)
        $start = New-ScheduledTaskAction -Execute (Find-DockerDesktop)
        Register-ScheduledTask -TaskName 'CrateDesk starten' -Action $start -Trigger (New-ScheduledTaskTrigger -AtLogOn -User $user) -Principal $principal -Settings $options -Force | Out-Null
        $backup = New-ScheduledTaskAction -Execute 'wsl.exe' -Argument "-d $distro -u root -- bash $folder/scripts/backup.sh"
        Register-ScheduledTask -TaskName 'CrateDesk sichern' -Action $backup -Trigger (New-ScheduledTaskTrigger -Daily -At '03:00') -Principal $principal -Settings $options -Force | Out-Null
        Write-Host 'CrateDesk startet nach der Windows-Anmeldung und sichert taeglich um 3 Uhr.'
        if ((Ask 'Soll der Rechner am Stromnetz dauerhaft an bleiben (kein Energiesparmodus)? j/n' 'j') -match '^(j|y)') {
            powercfg.exe /change standby-timeout-ac 0
            powercfg.exe /change hibernate-timeout-ac 0
        }
        Hint 'Nach einem Neustart laeuft CrateDesk erst, wenn sich jemand an Windows anmeldet.'
    }

    try {
        if (-not $checkOnly -and -not (Test-Admin)) { Stop-Setup 'Bitte PowerShell mit Rechtsklick "Als Administrator ausfuehren" oeffnen.' }
        Assert-Computer
        Install-Linux
        Install-Docker
        Install-CrateDesk
        if ($checkOnly) { Write-Host "`nPruefung beendet, es wurde nichts geaendert." -ForegroundColor Green; return }
        Write-Host "`nFertig. Aktualisieren spaeter mit:" -ForegroundColor Green
        Write-Host "  wsl -d $distro -u root -- bash $folder/scripts/deploy.sh"
        Write-Host "Die Dateien liegen im Explorer unter \\wsl.localhost\$distro$($folder -replace '/', '\')"
    } catch {
        if ($_.Exception.Message -notlike 'CRATEDESK: *') { throw }
        Write-Host "`nFEHLER: $($_.Exception.Message.Substring(11))" -ForegroundColor Red
        $global:LASTEXITCODE = 1
    }
}
