$ErrorActionPreference = 'Stop'

Write-Host "MMS project folder: $PSScriptRoot"
$storefront = Join-Path $PSScriptRoot 'storefront-angular'
$angularCli = Join-Path $storefront 'node_modules\@angular\cli\bin\ng.js'
$port = 4200
$url = "http://localhost:$port/"
$node = (Get-Command node.exe -CommandType Application).Source

if (-not (Test-Path -LiteralPath $angularCli -PathType Leaf)) {
    throw 'Storefront dependencies are missing. Run start-storefront.cmd once to install them.'
}

$listenerIds = @(Get-NetTCPConnection -State Listen -ErrorAction Stop |
    Where-Object LocalPort -EQ $port |
    Select-Object -ExpandProperty OwningProcess -Unique)

if ($listenerIds.Count -gt 1) {
    throw "More than one process is listening on port $port. No processes were stopped."
}

if ($listenerIds.Count -eq 1) {
    $listenerId = $listenerIds[0]
    $running = Get-CimInstance Win32_Process -Filter "ProcessId = $listenerId"
    $serveCommand = '^(?:"[^"]+"|\S+)\s+(?:"(?<cli>[^"]+)"|(?<cli>\S+))\s+serve(?:\s|$)'

    if ($running.Name -ne 'node.exe' -or $running.CommandLine -notmatch $serveCommand -or
        -not [IO.Path]::IsPathRooted($Matches['cli']) -or
        [IO.Path]::GetFullPath($Matches['cli']) -ne $angularCli) {
        throw "Cannot identify process $listenerId on port $port as this MMS storefront. Close the old server if it belongs to MMS, then retry."
    }

    Write-Host "Stopping MMS storefront (PID $listenerId)..."
    $oldServer = Get-Process -Id $listenerId
    Stop-Process -InputObject $oldServer
    if (-not $oldServer.WaitForExit(10000)) {
        throw 'The previous MMS storefront did not stop within 10 seconds.'
    }
}

$logDirectory = Join-Path $env:TEMP ('mms-storefront-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $logDirectory | Out-Null
$outputLog = Join-Path $logDirectory 'out.log'
$errorLog = Join-Path $logDirectory 'err.log'

Write-Host "Starting the MMS storefront at $url ..."
$server = Start-Process -FilePath $node -WorkingDirectory $storefront `
    -ArgumentList "`"$angularCli`" serve --host 127.0.0.1 --port $port" `
    -RedirectStandardOutput $outputLog -RedirectStandardError $errorLog `
    -WindowStyle Hidden -PassThru

$deadline = (Get-Date).AddSeconds(60)
do {
    if ($server.HasExited) {
        throw "The storefront exited with code $($server.ExitCode). Logs: $logDirectory"
    }

    if (Get-NetTCPConnection -OwningProcess $server.Id -LocalPort $port -State Listen -ErrorAction SilentlyContinue) {
        try {
            $response = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 3
            if ($response.StatusCode -eq 200) {
                Write-Host "MMS storefront is ready at $url"
                Write-Host "Logs: $logDirectory"
                return
            }
        } catch {
            # Angular may still be building while the port is open.
        }
    }

    Start-Sleep -Seconds 1
} while ((Get-Date) -lt $deadline)

throw "The storefront did not respond within 60 seconds. Logs: $logDirectory"
