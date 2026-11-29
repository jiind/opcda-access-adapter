param(
    [Parameter(Mandatory = $true)]
    [string]$AdapterPath,

    [Parameter(Mandatory = $true)]
    [string]$ServerDirectory,

    [Parameter(Mandatory = $true)]
    [ValidateSet('386', 'amd64')]
    [string]$AdapterArch,

    [ValidateRange(1, 100000)]
    [int]$SoakIterations = 200,

    [string]$StabilityProbePath,

    [string]$GRPCProbePath,

    [string]$SubscribeProbePath,
    [string]$LatencyProbePath,

    [string]$OPCUAProbePath,

    [string]$OPCUAClientPython,

    [string]$DAErrorProbePath,

    [ValidateRange(0, 10)]
    [int]$FailureCycles = 0,

    [switch]$Destructive,

    [string]$DestructiveConfirmation,

    [ValidateRange(0, 20)]
    [int]$AdapterCrashCycles = 0,

    [ValidatePattern('^[A-Za-z0-9._]{1,32}$')]
    [string]$RunLabel = 'default'
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
Add-Type -AssemblyName System.Net.Http

if ($Destructive.IsPresent -and $DestructiveConfirmation -cne 'DISPOSABLE_VM_ONLY') {
    throw '-Destructive requires -DestructiveConfirmation DISPOSABLE_VM_ONLY'
}
if (-not $Destructive.IsPresent -and -not [string]::IsNullOrEmpty($DestructiveConfirmation)) {
    throw '-DestructiveConfirmation is valid only with -Destructive'
}

function Assert-True {
    param(
        [Parameter(Mandatory = $true)]
        [bool]$Condition,

        [Parameter(Mandatory = $true)]
        [string]$Message
    )

    if (-not $Condition) {
        throw $Message
    }
}

# The configuration file version the adapter writes. Kept in one place so
# adding a frontend does not require editing every assertion.
$script:ConfigFileVersion = 4

function Invoke-NativeProcess {
    param(
        [Parameter(Mandatory = $true)]
        [string]$FilePath,

        [string[]]$ArgumentList = @(),

        [ValidateRange(1, 1800)]
        [int]$TimeoutSeconds = 30,

        [string]$StandardInputText,

        [int]$ExpectedExitCode = 0,

        [string]$ExpectedErrorPattern,

        [switch]$PassThru
    )

    $startInfo = [Diagnostics.ProcessStartInfo]::new()
    $startInfo.FileName = $FilePath
    $startInfo.UseShellExecute = $false
    $startInfo.CreateNoWindow = $true
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true
    $startInfo.RedirectStandardInput = $PSBoundParameters.ContainsKey('StandardInputText')
    # ProcessStartInfo.ArgumentList is unavailable in Windows PowerShell 5.1.
    # Quote with the CommandLineToArgvW/MSVC rules so this validation script
    # runs on a stock Windows Server VM as well as PowerShell 7 runners.
    $quotedArguments = @($ArgumentList | ForEach-Object {
        $argument = [string]$_
        if ($argument.Length -eq 0) {
            '""'
        }
        elseif ($argument -notmatch '[\s"]') {
            $argument
        }
        else {
            $escaped = [regex]::Replace($argument, '(\\*)"', '$1$1\"')
            $escaped = [regex]::Replace($escaped, '(\\+)$', '$1$1')
            '"' + $escaped + '"'
        }
    })
    $startInfo.Arguments = $quotedArguments -join ' '
    $process = [Diagnostics.Process]::Start($startInfo)
    if ($null -eq $process) {
        throw "could not start $FilePath"
    }
    $standardOutput = $process.StandardOutput.ReadToEndAsync()
    $standardError = $process.StandardError.ReadToEndAsync()
    if ($PSBoundParameters.ContainsKey('StandardInputText')) {
        $process.StandardInput.Write($StandardInputText)
        $process.StandardInput.Close()
    }
    if (-not $process.WaitForExit($TimeoutSeconds * 1000)) {
        try {
            $process.Kill($true)
        }
        catch {
            Write-Warning "could not terminate timed-out native process $($process.Id)"
        }
        throw "$FilePath exceeded its $TimeoutSeconds second validation timeout"
    }
    $outputText = $standardOutput.GetAwaiter().GetResult()
    $errorText = $standardError.GetAwaiter().GetResult()
    if (-not [string]::IsNullOrWhiteSpace($outputText)) {
        Write-Host $outputText.TrimEnd()
    }
    if (-not [string]::IsNullOrWhiteSpace($errorText)) {
        Write-Host $errorText.TrimEnd()
    }
    if ($process.ExitCode -ne $ExpectedExitCode) {
        throw "$FilePath returned exit code $($process.ExitCode), expected $ExpectedExitCode"
    }
    if ($ExpectedErrorPattern -and $errorText -notmatch $ExpectedErrorPattern) {
        throw "$FilePath did not report the expected startup error"
    }
    if ($PassThru) { return $outputText }
}

function ConvertTo-RequestJSON {
    param(
        [Parameter(Mandatory = $true)]
        [object]$Value
    )

    return $Value | ConvertTo-Json -Depth 12 -Compress
}

function Send-AdapterRequest {
    param(
        [Parameter(Mandatory = $true)]
        [ValidateSet('GET', 'POST')]
        [string]$Method,

        [Parameter(Mandatory = $true)]
        [string]$Path,

        [string]$Body
    )

    $methodValue = if ($Method -eq 'GET') { [Net.Http.HttpMethod]::Get } else { [Net.Http.HttpMethod]::Post }
    $request = [Net.Http.HttpRequestMessage]::new($methodValue, "$script:BaseURL$Path")
    if ($PSBoundParameters.ContainsKey('Body')) {
        $request.Content = [Net.Http.StringContent]::new($Body, [Text.Encoding]::UTF8, 'application/json')
    }
    try {
        $response = $script:HTTPClient.SendAsync($request).GetAwaiter().GetResult()
        try {
            $text = $response.Content.ReadAsStringAsync().GetAwaiter().GetResult()
            $json = if ([string]::IsNullOrWhiteSpace($text)) { $null } else { $text | ConvertFrom-Json }
            return [pscustomobject]@{
                Status = [int]$response.StatusCode
                JSON = $json
            }
        }
        finally {
            $response.Dispose()
        }
    }
    finally {
        $request.Dispose()
    }
}

function Require-Status {
    param(
        [Parameter(Mandatory = $true)]
        [object]$Response,

        [Parameter(Mandatory = $true)]
        [int]$Expected,

        [Parameter(Mandatory = $true)]
        [string]$Operation
    )

    if ($Response.Status -ne $Expected) {
        throw "$Operation returned HTTP $($Response.Status), expected $Expected"
    }
    return $Response.JSON
}

function Start-Adapter {
    param(
        [Parameter(Mandatory = $true)]
        [bool]$WriteEnabled,

        [Parameter(Mandatory = $true)]
        [string]$Label
    )

    $env:OPCDA_SOURCE_PROG_ID = $script:ProgID
    Remove-Item Env:OPCDA_SOURCE_CLSID -ErrorAction SilentlyContinue
    $env:OPCDA_FRONTEND = 'http'
    $env:OPCDA_HTTP_LISTEN = '127.0.0.1:18080'
    $env:OPCDA_WRITE_ENABLED = $WriteEnabled.ToString().ToLowerInvariant()
    $env:OPCDA_MAX_HTTP_CONNECTIONS = '64'
    $env:OPCDA_MAX_CONCURRENT_REQUESTS = '32'
    $env:OPCDA_MAX_HTTP_HEADER_BYTES = '32768'
    $env:OPCDA_HTTP_READ_HEADER_TIMEOUT = '5s'
    $env:OPCDA_HTTP_READ_TIMEOUT = '15s'
    $env:OPCDA_HTTP_WRITE_TIMEOUT = '15s'
    $env:OPCDA_HTTP_IDLE_TIMEOUT = '30s'
    $env:OPCDA_RECONNECT_INITIAL = '200ms'
    $env:OPCDA_RECONNECT_MAX = '2s'
    $env:OPCDA_REQUEST_DEADLINE = '10s'
    $env:OPCDA_COM_CALL_WATCHDOG = '15s'

    $stdout = Join-Path $script:WorkingDirectory "adapter-$Label.stdout.log"
    $stderr = Join-Path $script:WorkingDirectory "adapter-$Label.stderr.log"
    return Start-Process -FilePath $script:AdapterExecutable -PassThru `
        -RedirectStandardOutput $stdout -RedirectStandardError $stderr
}

function Start-GRPCAdapter {
    param(
        [Parameter(Mandatory = $true)]
        [bool]$WriteEnabled,

        [Parameter(Mandatory = $true)]
        [int]$Port,

        [Parameter(Mandatory = $true)]
        [string]$Label
    )

    $env:OPCDA_SOURCE_PROG_ID = $script:ProgID
    Remove-Item Env:OPCDA_SOURCE_CLSID -ErrorAction SilentlyContinue
    $env:OPCDA_FRONTEND = 'grpc'
    $env:OPCDA_GRPC_LISTEN = "127.0.0.1:$Port"
    $env:OPCDA_WRITE_ENABLED = $WriteEnabled.ToString().ToLowerInvariant()
    $env:OPCDA_MAX_GRPC_CONNECTIONS = '16'
    $env:OPCDA_MAX_CONCURRENT_GRPC_RPCS = '32'
    $env:OPCDA_MAX_GRPC_STREAMS = '16'
    $env:OPCDA_MAX_GRPC_RECEIVE_BYTES = '1048576'
    $env:OPCDA_MAX_GRPC_SEND_BYTES = '4194304'
    $env:OPCDA_MAX_GRPC_METADATA_BYTES = '32768'
    $env:OPCDA_RECONNECT_INITIAL = '200ms'
    $env:OPCDA_RECONNECT_MAX = '2s'
    $env:OPCDA_REQUEST_DEADLINE = '10s'
    $env:OPCDA_COM_CALL_WATCHDOG = '15s'

    $stdout = Join-Path $script:WorkingDirectory "adapter-$Label.stdout.log"
    $stderr = Join-Path $script:WorkingDirectory "adapter-$Label.stderr.log"
    return Start-Process -FilePath $script:AdapterExecutable -PassThru `
        -RedirectStandardOutput $stdout -RedirectStandardError $stderr
}

function Start-OPCUAAdapter {
    param(
        [Parameter(Mandatory = $true)]
        [int]$Port,

        [Parameter(Mandatory = $true)]
        [bool]$WriteEnabled,

        [Parameter(Mandatory = $true)]
        [string]$Label
    )

    $env:OPCDA_SOURCE_PROG_ID = $script:ProgID
    Remove-Item Env:OPCDA_SOURCE_CLSID -ErrorAction SilentlyContinue
    $env:OPCDA_FRONTEND = 'opcua'
    $env:OPCDA_OPCUA_LISTEN = "127.0.0.1:$Port"
    $env:OPCDA_OPCUA_ENDPOINT_URL = "opc.tcp://127.0.0.1:$Port"
    $env:OPCDA_OPCUA_APPLICATION_URI = 'urn:validation:opcda-access-adapter'
    $env:OPCDA_OPCUA_NAMESPACE_URI = 'urn:validation:opcda-access-adapter:source'
    $env:OPCDA_OPCUA_SECURITY_POLICY_URI = 'http://opcfoundation.org/UA/SecurityPolicy#None'
    $env:OPCDA_OPCUA_TRANSPORT_PROFILE_URI = 'http://opcfoundation.org/UA-Profile/Transport/uatcp-uasc-uabinary'
    $env:OPCDA_OPCUA_SOURCE_FOLDER = 'Source'
    # The subscription scenario needs Write, because the fixture's Test items
    # are static and would otherwise only ever produce the server's initial
    # snapshot. The write-disabled default is covered by the HTTP and gRPC
    # scenarios.
    $env:OPCDA_WRITE_ENABLED = $WriteEnabled.ToString().ToLowerInvariant()
    $env:OPCDA_RECONNECT_INITIAL = '200ms'
    $env:OPCDA_RECONNECT_MAX = '2s'
    $env:OPCDA_REQUEST_DEADLINE = '10s'
    $env:OPCDA_COM_CALL_WATCHDOG = '15s'

    $stdout = Join-Path $script:WorkingDirectory "adapter-$Label.stdout.log"
    $stderr = Join-Path $script:WorkingDirectory "adapter-$Label.stderr.log"
    return Start-Process -FilePath $script:AdapterExecutable -PassThru `
        -RedirectStandardOutput $stdout -RedirectStandardError $stderr
}

function Test-OPCUAFrontend {
    Assert-True ($null -ne $script:OPCUAProbeExecutable) 'OPC UA probe path is required for OPC UA validation'
    $port = if ($AdapterArch -eq '386') { 18751 } else { 18752 }
    $adapter = $null
    $arrayWriter = $null
    $probe = $null
    $signals = Join-Path $script:WorkingDirectory 'opcua-reconnect'
    New-Item -ItemType Directory -Path $signals | Out-Null
    $stdout = Join-Path $script:WorkingDirectory 'opcua-probe.stdout.log'
    $stderr = Join-Path $script:WorkingDirectory 'opcua-probe.stderr.log'
    try {
        $arrayWriter = Start-Adapter -WriteEnabled $true -Label 'opcua-array-writer'
        $null = Wait-Connected -TimeoutSeconds 30
        $adapter = Start-OPCUAAdapter -Port $port -WriteEnabled $true -Label 'opcua'
        $arguments = @(
            '-address', "127.0.0.1:$port",
            '-endpoint-url', "opc.tcp://127.0.0.1:$port",
            '-security-policy-uri', $env:OPCDA_OPCUA_SECURITY_POLICY_URI,
            '-write-enabled',
            '-array-fixture',
            '-analog-fixture',
            '-array-writer-url', $script:BaseURL,
            '-reconnect-signals', ('"{0}"' -f $signals),
            # The subscription scenario waits on real source notifications, so
            # it needs a longer bound than the read-only path.
            '-timeout', '150s'
        )
        $probe = Start-Process -FilePath $script:OPCUAProbeExecutable -ArgumentList $arguments -NoNewWindow -PassThru `
            -RedirectStandardOutput $stdout -RedirectStandardError $stderr
        Invoke-FixtureRecovery -Process $probe -Signals $signals -Frontend 'OPC UA'
        $listeners = @(Get-NetTCPConnection -State Listen -OwningProcess $adapter.Id -ErrorAction SilentlyContinue)
        Assert-True ($listeners.Count -eq 1) 'OPC UA adapter did not expose exactly one TCP listener'
        Assert-True ($listeners[0].LocalAddress -eq '127.0.0.1' -and [int]$listeners[0].LocalPort -eq $port) `
            'OPC UA adapter listener was reachable beyond IPv4 loopback'
        if ($null -ne $script:OPCUAClientPythonExecutable) {
            $clientProbe = Join-Path $PSScriptRoot '../interop/ua_client_reconnect.py'
            $clientResult = Invoke-NativeProcess -FilePath $script:OPCUAClientPythonExecutable -ArgumentList @(
                $clientProbe, "opc.tcp://127.0.0.1:$port",
                '--namespace-uri', $env:OPCDA_OPCUA_NAMESPACE_URI, '--item-id', 'Test/Float'
            ) -TimeoutSeconds 60 -PassThru
            Assert-True ($clientResult -match '(?m)^OPCUA_ASYNCUA_RECONNECT_PASS ') 'asyncua did not report successful recovery'
        }
        Write-Host "OPCUA_FRONTEND_PASS arch=$AdapterArch securityMode=None writeEnabled=true subscription=true valuesLogged=false"
    }
    finally {
        Stop-Adapter $probe
        foreach ($log in @($stdout, $stderr)) {
            if (Test-Path -LiteralPath $log -PathType Leaf) {
                Get-Content -LiteralPath $log | Write-Host
            }
        }
        Stop-Adapter $adapter
        Stop-Adapter $arrayWriter
        Stop-ServerProcesses
    }
}

function Stop-Adapter {
    param([Diagnostics.Process]$Process)

    if ($null -eq $Process) {
        return
    }
    try {
        $Process.Refresh()
        if (-not $Process.HasExited) {
            Stop-Process -Id $Process.Id -Force
            $Process.WaitForExit(5000) | Out-Null
        }
    }
    catch {
        Write-Warning "could not stop adapter process $($Process.Id): $($_.Exception.Message)"
    }
}

function Wait-Connected {
    param(
        [uint64]$MinimumGeneration = 1,
        [int]$TimeoutSeconds = 60
    )

    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    do {
        try {
            $response = Send-AdapterRequest -Method GET -Path '/v1/status'
            if ($response.Status -eq 200 -and
                $response.JSON.state -eq 'connected' -and
                [uint64]$response.JSON.source.connectionGeneration -ge $MinimumGeneration) {
                return $response.JSON
            }
        }
        catch {
            # The listener or source may still be starting. No response body is logged.
        }
        Start-Sleep -Milliseconds 200
    } while ([DateTime]::UtcNow -lt $deadline)

    throw "adapter did not connect with generation >= $MinimumGeneration within $TimeoutSeconds seconds"
}

function Wait-SourceFailure {
    param(
        [Parameter(Mandatory = $true)]
        [string[]]$ExpectedHRESULTs,

        [int]$TimeoutSeconds = 30
    )

    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    do {
        try {
            $response = Send-AdapterRequest -Method GET -Path '/v1/status'
            if ($response.Status -eq 200 -and
                $response.JSON.state -in @('connecting', 'disconnected', 'reconnecting') -and
                $null -ne $response.JSON.source.lastError -and
                $null -ne $response.JSON.source.lastError.hresult) {
                $observed = [string]$response.JSON.source.lastError.hresult.hex
                if ($observed -in $ExpectedHRESULTs) {
                    return $response.JSON
                }
                throw "unexpected source HRESULT $observed while waiting for $($ExpectedHRESULTs -join ', ')"
            }
        }
        catch {
            if ($_.Exception.Message.StartsWith('unexpected source HRESULT')) {
                throw
            }
            # The listener may still be starting. No response body is logged.
        }
        Start-Sleep -Milliseconds 200
    } while ([DateTime]::UtcNow -lt $deadline)

    throw "adapter did not expose source HRESULT $($ExpectedHRESULTs -join ', ') within $TimeoutSeconds seconds"
}

function Get-RegistryValueSnapshot {
    param(
        [Parameter(Mandatory = $true)]
        [Microsoft.Win32.RegistryKey]$Key,

        [Parameter(Mandatory = $true)]
        [string]$Name
    )

    if ($Name -notin $Key.GetValueNames()) {
        return [pscustomobject]@{ Exists = $false; Value = $null; Kind = $null }
    }
    return [pscustomobject]@{
        Exists = $true
        Value = $Key.GetValue($Name, $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        Kind = $Key.GetValueKind($Name)
    }
}

function Restore-RegistryValue {
    param(
        [Parameter(Mandatory = $true)]
        [Microsoft.Win32.RegistryKey]$Key,

        [Parameter(Mandatory = $true)]
        [string]$Name,

        [Parameter(Mandatory = $true)]
        [object]$Snapshot
    )

    if ($Snapshot.Exists) {
        $Key.SetValue($Name, $Snapshot.Value, $Snapshot.Kind)
    }
    else {
        $Key.DeleteValue($Name, $false)
    }
    $Key.Flush()
}

function Convert-SDDLToBinary {
    param(
        [Parameter(Mandatory = $true)]
        [string]$SDDL
    )

    $descriptor = [Security.AccessControl.RawSecurityDescriptor]::new($SDDL)
    $bytes = [byte[]]::new($descriptor.BinaryLength)
    $descriptor.GetBinaryForm($bytes, 0)
    return $bytes
}

function Restore-COMPermissionSnapshots {
    param(
        [Parameter(Mandatory = $true)]
        [Microsoft.Win32.RegistryKey]$Key,

        [Parameter(Mandatory = $true)]
        [object]$LaunchSnapshot,

        [Parameter(Mandatory = $true)]
        [object]$AccessSnapshot,

        [Parameter(Mandatory = $true)]
        [object]$RunAsSnapshot
    )

    $restoreErrors = [Collections.Generic.List[string]]::new()
    foreach ($entry in @(
        [pscustomobject]@{ Name = 'LaunchPermission'; Snapshot = $LaunchSnapshot },
        [pscustomobject]@{ Name = 'AccessPermission'; Snapshot = $AccessSnapshot },
        [pscustomobject]@{ Name = 'RunAs'; Snapshot = $RunAsSnapshot }
    )) {
        try {
            Restore-RegistryValue -Key $Key -Name $entry.Name -Snapshot $entry.Snapshot
        }
        catch {
            [void]$restoreErrors.Add("$($entry.Name): $($_.Exception.Message)")
        }
    }
    if ($restoreErrors.Count -ne 0) {
        throw "one or more COM permission values could not be restored: $($restoreErrors -join '; ')"
    }
}

function Invoke-DestructiveCOMPermissionValidation {
    param(
        [Parameter(Mandatory = $true)]
        [Microsoft.Win32.RegistryView]$RegistryView,

        [Parameter(Mandatory = $true)]
        [string]$AppID
    )

    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $currentSID = $identity.User.Value
    $machineClasses = [Microsoft.Win32.RegistryKey]::OpenBaseKey(
        [Microsoft.Win32.RegistryHive]::LocalMachine,
        $RegistryView
    )
    $appKey = $null
    try {
        $appKey = $machineClasses.OpenSubKey("SOFTWARE\Classes\AppID\$AppID", $true)
        Assert-True ($null -ne $appKey) "AppID $AppID is missing from the expected registry view"

        $launchSnapshot = Get-RegistryValueSnapshot -Key $appKey -Name 'LaunchPermission'
        $accessSnapshot = Get-RegistryValueSnapshot -Key $appKey -Name 'AccessPermission'
        $runAsSnapshot = Get-RegistryValueSnapshot -Key $appKey -Name 'RunAs'
        $permissionAdapter = $null
        try {
            # COM_RIGHTS_EXECUTE | EXECUTE_LOCAL | ACTIVATE_LOCAL. The explicit
            # user deny wins over group membership; no remote right is present.
            $launchDeny = Convert-SDDLToBinary "O:BAG:BAD:(D;;0x0000000B;;;$currentSID)(A;;0x0000000B;;;SY)(A;;0x0000000B;;;BA)"
            $appKey.SetValue('LaunchPermission', $launchDeny, [Microsoft.Win32.RegistryValueKind]::Binary)
            $appKey.Flush()
            Stop-ServerProcesses
            $permissionAdapter = Start-Adapter -WriteEnabled $false -Label 'launch-denied'
            $denied = Wait-SourceFailure -ExpectedHRESULTs @('0x80070005')
            Assert-True ($denied.source.lastError.operation -eq 'CoCreateInstance(IOPCServer)') `
                'Launch denial did not identify CoCreateInstance'
            Restore-RegistryValue -Key $appKey -Name 'LaunchPermission' -Snapshot $launchSnapshot
            $recovered = Wait-Connected -TimeoutSeconds 60
            Assert-True ($null -eq $recovered.source.lastError) `
                'successful reconnect did not clear the source diagnostic'
            Write-Host 'DESTRUCTIVE_COM_LAUNCH_DENIAL_PASS hresult=0x80070005 recovered=true remoteRights=false'
            Stop-Adapter $permissionAdapter
            $permissionAdapter = $null

            # The pinned fixture initializes its own process security. Record
            # whether an AppID AccessPermission deny is enforced or overridden;
            # either way the registry value must be restored exactly.
            $accessDeny = Convert-SDDLToBinary "O:BAG:BAD:(D;;0x00000003;;;$currentSID)(A;;0x00000003;;;SY)(A;;0x00000003;;;BA)"
            $appKey.SetValue('AccessPermission', $accessDeny, [Microsoft.Win32.RegistryValueKind]::Binary)
            $appKey.Flush()
            Stop-ServerProcesses
            $permissionAdapter = Start-Adapter -WriteEnabled $false -Label 'access-denied'
            $accessOutcome = 'server-process-security-overrode-appid'
            try {
                [void](Wait-Connected -TimeoutSeconds 15)
            }
            catch {
                $accessDenied = Wait-SourceFailure -ExpectedHRESULTs @('0x80070005')
                Assert-True ($accessDenied.source.lastError.operation -eq 'CoCreateInstance(IOPCServer)') `
                    'Access denial did not identify CoCreateInstance'
                $accessOutcome = 'appid-access-denied'
            }
            Restore-RegistryValue -Key $appKey -Name 'AccessPermission' -Snapshot $accessSnapshot
            if ($accessOutcome -eq 'appid-access-denied') {
                [void](Wait-Connected -TimeoutSeconds 60)
            }
            Write-Host "DESTRUCTIVE_COM_ACCESS_PERMISSION_OBSERVED outcome=$accessOutcome restored=true remoteRights=false"
            Stop-Adapter $permissionAdapter
            $permissionAdapter = $null

            # A deliberately nonexistent RunAs identity must fail closed. Do
            # not configure or log a password for this negative test.
            $appKey.SetValue('RunAs', '.\opcda-review-missing-account', [Microsoft.Win32.RegistryValueKind]::String)
            $appKey.Flush()
            Stop-ServerProcesses
            $permissionAdapter = Start-Adapter -WriteEnabled $false -Label 'runas-invalid'
            $runAsDenied = Wait-SourceFailure -ExpectedHRESULTs @('0x8000401A', '0x8007052E', '0x80080005')
            Assert-True ($runAsDenied.source.lastError.operation -eq 'CoCreateInstance(IOPCServer)') `
                'RunAs failure did not identify CoCreateInstance'
            $runAsHRESULT = [string]$runAsDenied.source.lastError.hresult.hex
            Restore-RegistryValue -Key $appKey -Name 'RunAs' -Snapshot $runAsSnapshot
            [void](Wait-Connected -TimeoutSeconds 60)
            Write-Host "DESTRUCTIVE_COM_RUNAS_FAILURE_PASS hresult=$runAsHRESULT recovered=true credentialStored=false"
        }
        finally {
            Stop-Adapter $permissionAdapter
            try {
                Restore-COMPermissionSnapshots -Key $appKey `
                    -LaunchSnapshot $launchSnapshot `
                    -AccessSnapshot $accessSnapshot `
                    -RunAsSnapshot $runAsSnapshot
            }
            finally {
                Stop-ServerProcesses
            }
        }
    }
    finally {
        if ($null -ne $appKey) {
            $appKey.Dispose()
        }
        $machineClasses.Dispose()
        $identity.Dispose()
    }
}

function Get-ServerProcesses {
    return @(Get-Process -Name $script:ServerProcessName -ErrorAction SilentlyContinue)
}

function Get-ApplicationLogRecordID {
    try {
        $latest = Get-WinEvent -LogName 'Application' -MaxEvents 1 -ErrorAction Stop
        return [long]$latest.RecordId
    }
    catch {
        if ($_.FullyQualifiedErrorId -notlike 'NoMatchingEventsFound,*') {
            throw
        }
        return [long]0
    }
}

function Get-ApplicationProviderEvents {
    param([string]$ProviderName, [long]$AfterRecordID)

    # Query the recorded provider name even after its registration is removed.
    $filter = "*[System[(EventRecordID > $AfterRecordID) and Provider[@Name='$ProviderName']]]"
    try {
        Get-WinEvent -LogName 'Application' -FilterXPath $filter -ErrorAction Stop
    }
    catch {
        if ($_.FullyQualifiedErrorId -notlike 'NoMatchingEventsFound,*') {
            throw
        }
    }
}

function Wait-ServiceStartupEvents {
    param(
        [Parameter(Mandatory = $true)]
        [string]$ProviderName,

        [Parameter(Mandatory = $true)]
        [long]$AfterRecordID,

        [Parameter(Mandatory = $true)]
        [string]$Frontend,

        [ValidateRange(1, 300)]
        [int]$TimeoutSeconds = 60
    )

    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    do {
        $events = @(Get-ApplicationProviderEvents -ProviderName $ProviderName -AfterRecordID $AfterRecordID)
        $messages = @($events | Where-Object { $_.Properties.Count -gt 0 } | ForEach-Object { [string]$_.Properties[0].Value })
        $listenerSeen = @($messages -like "OPC DA Access Adapter $Frontend listener started on *").Count -gt 0
        $sourceSeen = @($messages -like 'OPC DA source connected (generation *)').Count -gt 0
        if ($listenerSeen -and $sourceSeen) {
            [Console]::WriteLine("SERVICE_STARTUP_EVENT_PASS frontend=$Frontend listener=True sourceConnected=True")
            return $true
        }
        Start-Sleep -Milliseconds 250
    } while ([DateTime]::UtcNow -lt $deadline)
    [Console]::WriteLine("SERVICE_STARTUP_EVENT_CHECK frontend=$Frontend records=$($events.Count) listener=$listenerSeen sourceConnected=$sourceSeen")
    return $false
}

function Assert-ServiceRegistrationAbsent {
    param([string]$ServiceName)

    Assert-True ($null -eq (Get-Service -Name $ServiceName -ErrorAction SilentlyContinue)) "Windows Service $ServiceName remained registered"
    $eventSource = "HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\$ServiceName"
    Assert-True (-not (Test-Path -LiteralPath $eventSource)) "Event Log source $ServiceName remained registered"
}

function Remove-OwnedFixtureService {
    param([string]$ServiceName)

    try {
        if ($null -ne (Get-Service -Name $ServiceName -ErrorAction SilentlyContinue)) {
            Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @(
                'service', 'uninstall', '--name', $ServiceName
            ) -TimeoutSeconds 60
        }
        $eventSource = "HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\$ServiceName"
        if (Test-Path -LiteralPath $eventSource) {
            Remove-Item -LiteralPath $eventSource
        }
    }
    catch {
        Write-Warning "fixture service cleanup failed for $ServiceName ($($_.Exception.Message))"
    }
}

function Test-ServiceEventSourceCollision {
    param([string]$ServiceName, [string]$ConfigPath)

    Assert-ServiceRegistrationAbsent -ServiceName $ServiceName
    $eventSource = "HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\$ServiceName"
    $marker = 'fixture-owned-source'
    New-Item -Path $eventSource | Out-Null
    try {
        New-ItemProperty -LiteralPath $eventSource -Name 'FixtureMarker' -PropertyType String -Value $marker | Out-Null
        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @(
            'service', 'install', '--config', $ConfigPath, '--name', $ServiceName
        ) -TimeoutSeconds 60 -ExpectedExitCode 1 -ExpectedErrorPattern 'install Windows Event Log source.*already exists'
        Assert-True ($null -eq (Get-Service -Name $ServiceName -ErrorAction SilentlyContinue)) 'Event Log conflict left a service registration'
        $sourceKey = Get-Item -LiteralPath $eventSource
        try {
            Assert-True ($sourceKey.GetValueNames().Count -eq 1 -and $sourceKey.GetValue('FixtureMarker') -ceq $marker) 'Event Log conflict changed the existing source'
        }
        finally {
            $sourceKey.Close()
        }
        Write-Host "SERVICE_EVENT_SOURCE_COLLISION_PASS arch=$AdapterArch originalSourcePreserved=true serviceRolledBack=true"
    }
    finally {
        Remove-OwnedFixtureService -ServiceName $ServiceName
    }
    Assert-ServiceRegistrationAbsent -ServiceName $ServiceName
}

function Install-GuidedServiceAfterBindFailure {
    param(
        [string]$Frontend,
        [string]$ServiceName,
        [int]$Port,
        [string]$ConfigPath,
        [string[]]$SetupArguments,
        [string]$Answers
    )

    $address = "127.0.0.1:$Port"
    $bindPrefix = [regex]::Escape("could not bind the $Frontend TCP listener at $address")
    $sourceHint = [regex]::Escape("Check the Windows Application Event Log (source $ServiceName).")
    $bindDiagnostic = "(?s)$bindPrefix.*win32=(10013|10048) service=0.*$sourceHint"
    $install = @('service', 'install', '--config', $ConfigPath, '--name', $ServiceName)
    $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, $Port)
    $listener.ExclusiveAddressUse = $true
    try {
        $listener.Start()
        $failedCheckpoint = Get-ApplicationLogRecordID
        $expectedFailure = @{
            FilePath = $script:AdapterExecutable
            ArgumentList = $SetupArguments
            StandardInputText = $Answers
            TimeoutSeconds = 60
            ExpectedExitCode = 1
            ExpectedErrorPattern = $bindDiagnostic
        }
        Invoke-NativeProcess @expectedFailure
        Assert-ServiceRegistrationAbsent -ServiceName $ServiceName
        Assert-True (Test-Path -LiteralPath $ConfigPath -PathType Leaf) 'failed startup discarded the saved configuration'
        $configHash = (Get-FileHash -LiteralPath $ConfigPath -Algorithm SHA256).Hash
        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList $install -TimeoutSeconds 60 -ExpectedExitCode 1 -ExpectedErrorPattern $bindDiagnostic
        Assert-ServiceRegistrationAbsent -ServiceName $ServiceName
    }
    finally {
        $listener.Stop()
    }

    $deadline = [DateTime]::UtcNow.AddSeconds(20)
    do {
        $failureEvents = @(Get-ApplicationProviderEvents -ProviderName $ServiceName -AfterRecordID $failedCheckpoint | Where-Object {
            $_.Level -eq 2 -and $_.Properties.Count -gt 0 -and $_.Properties[0].Value -like "start adapter: listen on ${address}: *"
        })
        if ($failureEvents.Count -ge 2) { break }
        Start-Sleep -Milliseconds 250
    } while ([DateTime]::UtcNow -lt $deadline)
    Assert-True ($failureEvents.Count -ge 2) 'both failed starts must preserve the bind error in the Application Event Log'

    if ($Frontend -eq 'http') {
        Test-ServiceEventSourceCollision -ServiceName "${ServiceName}Log" -ConfigPath $ConfigPath
    }
    $eventCheckpoint = Get-ApplicationLogRecordID
    Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList $install -TimeoutSeconds 60
    $first = Get-CimInstance Win32_Service -Filter "Name='$ServiceName'"
    Assert-True ($null -ne $first -and $first.State -ceq 'Running' -and $first.ProcessId -gt 0) 'retried service did not enter Running'
    Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList $install -TimeoutSeconds 60 -ExpectedExitCode 1 -ExpectedErrorPattern 'Windows Service .* already exists'
    $after = Get-CimInstance Win32_Service -Filter "Name='$ServiceName'"
    Assert-True ($null -ne $after -and $after.State -ceq 'Running' -and $after.ProcessId -eq $first.ProcessId -and
        $after.PathName -ceq $first.PathName -and $after.StartName -ceq $first.StartName -and
        $after.StartMode -ceq $first.StartMode) 'duplicate install changed the running service'
    Assert-True ((Get-FileHash -LiteralPath $ConfigPath -Algorithm SHA256).Hash -ceq $configHash) 'service install changed the saved configuration'
    Write-Host "SERVICE_STARTUP_ROLLBACK_PASS arch=$AdapterArch frontend=$Frontend listenerConflict=true guidedDiagnostic=true installDiagnostic=true errorRecord=true registrationCleaned=true sameConfigRetry=true duplicateRefused=true"
    return $eventCheckpoint
}

function Stop-ServerProcesses {
    foreach ($process in Get-ServerProcesses) {
        Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue
        $process.WaitForExit(5000) | Out-Null
    }
}

function Register-Server {
    Write-Host 'Registering OPC Foundation local COM test server'
    Invoke-NativeProcess -FilePath $script:ServerExecutable -ArgumentList @('/RegServer')
    $script:ServerRegistered = $true
    Write-Host 'Registered OPC Foundation local COM test server'
}

function Unregister-Server {
    Write-Host 'Unregistering OPC Foundation local COM test server'
    Stop-ServerProcesses
    Invoke-NativeProcess -FilePath $script:ServerExecutable -ArgumentList @('/UnregServer')
    $script:ServerRegistered = $false
    Write-Host 'Unregistered OPC Foundation local COM test server'
}

function Test-LocalDetection {
    $before = @(Get-ServerProcesses)
    Assert-True ($before.Count -eq 0) 'test server was running before registration-only detection'

    $output = @(& $script:AdapterExecutable detect --timeout 10s 2>&1)
    if ($LASTEXITCODE -ne 0) {
        throw "local detection failed with exit code ${LASTEXITCODE}: $($output -join [Environment]::NewLine)"
    }
    try {
        $detected = ($output -join [Environment]::NewLine) | ConvertFrom-Json
    }
    catch {
        throw "local detection did not return valid JSON: $($_.Exception.Message)"
    }
    Assert-True ($detected.scope -ceq 'local') 'detection scope was not local'
    Assert-True ($detected.category -ceq 'OPC_DA_20') 'detection category was not OPC_DA_20'
    Assert-True ($detected.categoryId -ceq '{63D5F432-CFE4-11D1-B2C8-0060083BA1FB}') `
        'detection category ID was not the official OPC DA 2.0 CATID'
    Assert-True ($detected.detectorArchitecture -ceq $AdapterArch) 'detection architecture did not match the adapter build'

    $matches = @($detected.servers | Where-Object {
        $_.progId -ceq $script:ProgID -and ([Guid]$_.clsid) -eq ([Guid]$expectedCLSID)
    })
    Assert-True ($matches.Count -eq 1) 'registered OPC Foundation DA server was not detected exactly once'
    $script:DetectedRegistrations = $detected
    $after = @(Get-ServerProcesses)
    Assert-True ($after.Count -eq 0) 'registration-only detection activated the vendor DA server'
    Write-Host "Local OPC_DA_20 detection passed without vendor activation: $($script:ProgID)"
}

function Get-FixtureSetupChoice {
    for ($index = 0; $index -lt $script:DetectedRegistrations.servers.Count; $index++) {
        $candidate = $script:DetectedRegistrations.servers[$index]
        if ($candidate.progId -ceq $script:ProgID -and ([Guid]$candidate.clsid) -eq ([Guid]$expectedCLSID)) {
            return $index + 1
        }
    }
    throw 'guided setup fixture candidate index was not found'
}

function Test-GuidedSetupWindowsService {
    $script:GuidedServiceName = "OPCDAAccessAdapterFixture$AdapterArch"
    Assert-ServiceRegistrationAbsent -ServiceName $script:GuidedServiceName
    $script:GuidedConfigDirectory = Join-Path $env:ProgramData "OPCDAAccessAdapterValidation-$AdapterArch-$PID"
    New-Item -ItemType Directory -Path $script:GuidedConfigDirectory | Out-Null
    $script:GuidedConfigPath = Join-Path $script:GuidedConfigDirectory 'adapter.json'
    $guidedPort = if ($AdapterArch -eq '386') { 18081 } else { 18082 }
    $answers = "$(Get-FixtureSetupChoice)`r`n1`r`n2`r`ny`r`n"
    try {
        $setupArguments = @(
            'setup',
            '--config', $script:GuidedConfigPath,
            '--listen', "127.0.0.1:$guidedPort",
            '--service-name', $script:GuidedServiceName
        )
        $startup = @{
            Frontend = 'http'
            ServiceName = $script:GuidedServiceName
            Port = $guidedPort
            ConfigPath = $script:GuidedConfigPath
            SetupArguments = $setupArguments
            Answers = $answers
        }
        $eventCheckpoint = Install-GuidedServiceAfterBindFailure @startup

        $guidedConfig = Get-Content -LiteralPath $script:GuidedConfigPath -Raw | ConvertFrom-Json
        Assert-True ($guidedConfig.version -eq $script:ConfigFileVersion) `
            "guided config version was not $($script:ConfigFileVersion)"
        Assert-True (([Guid]$guidedConfig.source.clsid) -eq ([Guid]$expectedCLSID)) 'guided config did not preserve the selected exact CLSID'
        Assert-True ($guidedConfig.frontend.type -ceq 'http') 'guided config selected a non-HTTP frontend'
        Assert-True ($guidedConfig.frontend.httpListen -ceq "127.0.0.1:$guidedPort") 'guided config listener changed'
        Assert-True (-not [bool]$guidedConfig.writeEnabled) 'guided setup enabled Write by default'

        $installed = Get-CimInstance Win32_Service -Filter "Name='$($script:GuidedServiceName)'"
        Assert-True ($null -ne $installed) 'guided setup did not install the Windows Service'
        Assert-True ($installed.StartName -ceq 'NT AUTHORITY\LocalService') 'guided service did not use LocalService'
        Assert-True ($installed.StartMode -ceq 'Auto') 'guided service did not use automatic startup'
        Assert-True ($installed.PathName -match 'service run') 'guided service command did not use the SCM dispatcher'

        $savedBaseURL = $script:BaseURL
        try {
            $script:BaseURL = "http://127.0.0.1:$guidedPort"
            $status = Wait-Connected -TimeoutSeconds 60
            Assert-True (([Guid]$status.source.clsid) -eq ([Guid]$expectedCLSID)) 'guided service connected to a different source'
            Assert-True (-not [bool]$status.writeEnabled) 'guided service reported Write enabled'
            Assert-True ([bool]$status.frontend.http.listening) 'guided service listener was not running'
            $read = Read-Items @('Test/Int32')
            Assert-True ($read.results.Count -eq 1 -and [bool]$read.results[0].ok) 'guided service device Read failed'
        }
        finally {
            $script:BaseURL = $savedBaseURL
        }

        $serviceStarted = Wait-ServiceStartupEvents -ProviderName $script:GuidedServiceName -AfterRecordID $eventCheckpoint -Frontend 'http'
        Assert-True $serviceStarted 'guided service did not report listener startup and DA connection separately'

        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @(
            'service', 'uninstall', '--name', $script:GuidedServiceName
        ) -TimeoutSeconds 60
        Assert-ServiceRegistrationAbsent -ServiceName $script:GuidedServiceName
        Stop-ServerProcesses
        Write-Host "GUIDED_SETUP_SERVICE_PASS arch=$AdapterArch account=LocalService configVersion=$($script:ConfigFileVersion) source=exact-clsid frontend=http writeEnabled=false"
    }
    finally {
        Remove-OwnedFixtureService -ServiceName $script:GuidedServiceName
        Stop-ServerProcesses
        if (Test-Path -LiteralPath $script:GuidedConfigDirectory) {
            Remove-Item -LiteralPath $script:GuidedConfigDirectory -Recurse -Force
        }
    }
}

function Test-OPCUAConfigurationRefusal {
    param(
        [string[]]$SetupOptions,
        [string]$Answers,
        [string]$ServiceName,
        [string]$ConfigPath
    )

    $rawConfig = Get-Content -LiteralPath $ConfigPath -Raw
    $validEndpoint = ($rawConfig | ConvertFrom-Json).frontend.opcua
    $configDirectory = Split-Path -Parent $ConfigPath
    $guidedPath = Join-Path $configDirectory 'invalid-guided-opcua.json'
    $storedPath = Join-Path $configDirectory 'invalid-stored-opcua.json'
    $setup = @('setup', '--config', $guidedPath, '--service-name', $ServiceName,
        '--opcua-endpoint-url', $validEndpoint.endpointUrl) + $SetupOptions
    $endpointCases = @(
        @{ Flag = '--opcua-endpoint-url'; Field = 'endpointUrl'; Value = 'opc.tcp://127.0.0.1:0/source'; Diagnostic = 'endpoint URL port must be between 1 and 65535' },
        @{ Flag = '--opcua-endpoint-url'; Field = 'endpointUrl'; Value = 'opc.tcp:///source'; Diagnostic = 'endpoint URL requires a host' },
        @{ Flag = '--opcua-endpoint-url'; Field = 'endpointUrl'; Value = 'https://127.0.0.1:4840/source'; Diagnostic = 'endpoint URL must use the opc\.tcp scheme' },
        @{ Flag = '--opcua-endpoint-url'; Field = 'endpointUrl'; Value = 'opc.tcp://0.0.0.0:4840/source'; Diagnostic = 'endpoint URL requires a concrete host address' }
    )
    $namespaceCases = @(
        @{ Flag = '--opcua-namespace-uri'; Field = 'namespaceUri'; Value = $validEndpoint.applicationUri; Diagnostic = 'source namespace URI must differ from the application URI' },
        @{ Flag = '--opcua-namespace-uri'; Field = 'namespaceUri'; Value = 'http://opcfoundation.org/UA/'; Diagnostic = 'source namespace URI matches the reserved standard namespace URI' },
        @{ Flag = '--opcua-application-uri'; Field = 'applicationUri'; Value = 'http://opcfoundation.org/UA/'; Diagnostic = 'application URI matches the reserved standard namespace URI' }
    )
    foreach ($case in ($endpointCases + $namespaceCases)) {
        $diagnostic = "OPC UA $($case.Diagnostic)"
        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList ($setup + @($case.Flag, $case.Value)) `
            -StandardInputText $Answers -TimeoutSeconds 30 -ExpectedExitCode 2 -ExpectedErrorPattern "build guided configuration: .*$diagnostic"
        Assert-True (-not (Test-Path -LiteralPath $guidedPath)) 'setup wrote an invalid OPC UA configuration'
        Assert-ServiceRegistrationAbsent -ServiceName $ServiceName

        $config = $rawConfig | ConvertFrom-Json
        $config.frontend.opcua.PSObject.Properties[$case.Field].Value = $case.Value
        [IO.File]::WriteAllText($storedPath, ($config | ConvertTo-Json -Depth 8))
        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @('run', '--config', $storedPath) `
            -TimeoutSeconds 30 -ExpectedExitCode 1 -ExpectedErrorPattern "run configured adapter: .*$diagnostic"
        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @('service', 'install', '--config', $storedPath, '--name', $ServiceName) `
            -TimeoutSeconds 60 -ExpectedExitCode 1 -ExpectedErrorPattern "validate service configuration: .*$diagnostic"
        Assert-ServiceRegistrationAbsent -ServiceName $ServiceName
    }
    Write-Host "OPCUA_ADVERTISED_ENDPOINT_REFUSAL_PASS arch=$AdapterArch cases=$($endpointCases.Count) guided=true fileRun=true service=true configCreated=false"
    Write-Host "OPCUA_NAMESPACE_URI_REFUSAL_PASS arch=$AdapterArch cases=$($namespaceCases.Count) guided=true fileRun=true service=true configCreated=false"
}

function Test-GuidedSetupWindowsServiceForFrontend {
    param(
        [Parameter(Mandatory = $true)]
        [ValidateSet('grpc', 'opcua')]
        [string]$Frontend
    )

    $label = $Frontend.ToUpperInvariant()
    $serviceName = "OPCDAAccessAdapter${label}Fixture$AdapterArch"
    Assert-ServiceRegistrationAbsent -ServiceName $serviceName
    $configDirectory = Join-Path $env:ProgramData "OPCDAAccessAdapter${label}Validation-$AdapterArch-$PID"
    $configPath = Join-Path $configDirectory 'adapter.json'
    $portOffset = if ($AdapterArch -eq '386') { 0 } else { 1 }
    if ($Frontend -eq 'grpc') {
        $choice = 2
        $port = 18551 + $portOffset
        $listenAddress = "127.0.0.1:$port"
        $setupOptions = @('--grpc-listen', $listenAddress)
        $probe = $script:GRPCProbeExecutable
        $probeOptions = @('-address', $listenAddress, '-expected-clsid', $expectedCLSID)
    }
    else {
        $choice = 3
        $port = 18753 + $portOffset
        $listenAddress = "127.0.0.1:$port"
        $endpoint = "opc.tcp://localhost:$port/fixture/source%20line?view=fixture"
        $policy = 'http://opcfoundation.org/UA/SecurityPolicy#None'
        $setupOptions = @(
            '--opcua-listen', $listenAddress,
            '--opcua-application-uri', 'urn:validation:opcua-service:application',
            '--opcua-namespace-uri', 'urn:validation:opcua-service:source',
            '--opcua-security-policy-uri', $policy,
            '--opcua-transport-profile-uri', 'http://opcfoundation.org/UA-Profile/Transport/uatcp-uasc-uabinary'
        )
        $probe = $script:OPCUAProbeExecutable
        $probeOptions = @('-address', $listenAddress, '-endpoint-url', $endpoint, '-security-policy-uri', $policy, '-array-fixture', '-verify-hello-resource', '-verify-session-response-limit')
    }
    Assert-True ($null -ne $probe) "$Frontend probe path is required for service validation"
    $answers = "$(Get-FixtureSetupChoice)`r`n$choice`r`n2`r`ny`r`n"
    New-Item -ItemType Directory -Path $configDirectory | Out-Null
    try {
        $setupArguments = @('setup', '--config', $configPath, '--service-name', $serviceName) + $setupOptions
        if ($Frontend -eq 'opcua') {
            $setupArguments += @('--opcua-endpoint-url', $endpoint)
        }
        $startup = @{
            Frontend = $Frontend
            ServiceName = $serviceName
            Port = $port
            ConfigPath = $configPath
            SetupArguments = $setupArguments
            Answers = $answers
        }
        $eventCheckpoint = Install-GuidedServiceAfterBindFailure @startup

        $guidedConfig = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
        Assert-True ($guidedConfig.version -eq $script:ConfigFileVersion) "$Frontend guided config version was not $($script:ConfigFileVersion)"
        Assert-True (([Guid]$guidedConfig.source.clsid) -eq ([Guid]$expectedCLSID)) "$Frontend guided config changed the exact CLSID"
        Assert-True ($guidedConfig.frontend.type -ceq $Frontend) "$Frontend guided config selected another frontend"
        $configuredListener = $guidedConfig.frontend.PSObject.Properties["${Frontend}Listen"].Value
        Assert-True ($configuredListener -ceq $listenAddress) "$Frontend guided config listener changed"
        Assert-True ($null -eq $guidedConfig.frontend.PSObject.Properties['httpListen']) "$Frontend guided config retained an HTTP listener"
        Assert-True (-not [bool]$guidedConfig.writeEnabled) "$Frontend guided setup enabled Write by default"
        if ($Frontend -eq 'opcua') {
            Assert-True ($guidedConfig.frontend.opcua.endpointUrl -ceq $endpoint) 'guided config changed the advertised OPC UA URL'
        }

        $installed = Get-CimInstance Win32_Service -Filter "Name='$serviceName'"
        Assert-True ($null -ne $installed) "$Frontend guided setup did not install the Windows Service"
        Assert-True ($installed.StartName -ceq 'NT AUTHORITY\LocalService') "$Frontend guided service did not use LocalService"
        Assert-True ($installed.StartMode -ceq 'Auto') "$Frontend guided service did not use automatic startup"
        Assert-True ($installed.PathName -match 'service run') "$Frontend guided service command did not use the SCM dispatcher"

        Invoke-NativeProcess -FilePath $probe -ArgumentList ($probeOptions + @('-timeout', '60s')) -TimeoutSeconds 90
        $listeners = @(Get-NetTCPConnection -State Listen -OwningProcess $installed.ProcessId -ErrorAction SilentlyContinue)
        Assert-True ($listeners.Count -eq 1 -and "$($listeners[0].LocalAddress):$($listeners[0].LocalPort)" -ceq $listenAddress) "$Frontend service did not expose exactly one configured loopback listener"

        $serviceStarted = Wait-ServiceStartupEvents -ProviderName $serviceName -AfterRecordID $eventCheckpoint -Frontend $Frontend
        Assert-True $serviceStarted "$Frontend guided service did not report listener startup and DA connection separately"

        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @(
            'service', 'uninstall', '--name', $serviceName
        ) -TimeoutSeconds 60
        Assert-ServiceRegistrationAbsent -ServiceName $serviceName
        if ($Frontend -eq 'opcua') {
            Test-OPCUAConfigurationRefusal -SetupOptions $setupOptions -Answers $answers -ServiceName $serviceName -ConfigPath $configPath
            Write-Host "OPCUA_SERVICE_ADVERTISED_ENDPOINT_PASS arch=$AdapterArch distinctBindHost=true resourcePath=true discoveryURL=true"
        }
        Write-Host "GUIDED_SETUP_${label}_SERVICE_PASS arch=$AdapterArch account=LocalService configVersion=$($script:ConfigFileVersion) source=exact-clsid frontend=$Frontend writeEnabled=false"
    }
    finally {
        Remove-OwnedFixtureService -ServiceName $serviceName
        Stop-ServerProcesses
        if (Test-Path -LiteralPath $configDirectory) {
            Remove-Item -LiteralPath $configDirectory -Recurse -Force
        }
    }
}

function Test-ReportedServiceListener {
    param(
        [string]$Frontend,
        [string]$ServiceName,
        [long]$AfterRecordID,
        [string]$Output
    )

    $pattern = if ($Frontend -eq 'http') {
        '(?m)^Status: http://127\.0\.0\.1:(?<port>[1-9][0-9]{0,4})/v1/status\r?$'
    }
    else {
        '(?m)^gRPC endpoint: 127\.0\.0\.1:(?<port>[1-9][0-9]{0,4}) \(opcda\.access\.v1\.OPCDAAccess/Status\)\r?$'
    }
    $endpoint = [regex]::Match($Output, $pattern)
    Assert-True $endpoint.Success "$Frontend setup did not print the assigned endpoint"
    $port = [int]$endpoint.Groups['port'].Value
    Assert-True ($port -le 65535) "$Frontend setup reported an invalid TCP port"
    $address = "127.0.0.1:$port"

    $installed = Get-CimInstance Win32_Service -Filter "Name='$ServiceName'"
    Assert-True ($null -ne $installed -and $installed.State -ceq 'Running' -and $installed.ProcessId -gt 0) "$Frontend service is not running"
    $listeners = @(Get-NetTCPConnection -State Listen -OwningProcess $installed.ProcessId -ErrorAction SilentlyContinue)
    Assert-True ($listeners.Count -eq 1 -and $listeners[0].LocalAddress -ceq '127.0.0.1' -and $listeners[0].LocalPort -eq $port) "$Frontend output named a different listener"
    $ready = Wait-ServiceStartupEvents -ProviderName $ServiceName -AfterRecordID $AfterRecordID -Frontend $Frontend
    Assert-True $ready "$Frontend service did not record listener startup and source connection"
    $matchingEvents = @(Get-ApplicationProviderEvents -ProviderName $ServiceName -AfterRecordID $AfterRecordID | Where-Object {
        $_.Properties.Count -gt 0 -and $_.Properties[0].Value -ceq "OPC DA Access Adapter $Frontend listener started on $address"
    })
    Assert-True ($matchingEvents.Count -ge 1) "$Frontend assigned address was missing from this start's event records"

    if ($Frontend -eq 'grpc') {
        Invoke-NativeProcess -FilePath $script:GRPCProbeExecutable -ArgumentList @(
            '-address', $address, '-expected-clsid', $expectedCLSID, '-timeout', '60s'
        ) -TimeoutSeconds 90
        return
    }
    $savedBaseURL = $script:BaseURL
    try {
        $script:BaseURL = "http://$address"
        $status = Wait-Connected -TimeoutSeconds 60
        Assert-True (([Guid]$status.source.clsid) -eq ([Guid]$expectedCLSID)) 'assigned HTTP listener connected to a different source'
        $read = Read-Items @('Test/Int32')
        Assert-True ($read.results.Count -eq 1 -and [bool]$read.results[0].ok) 'assigned HTTP listener could not read the source'
    }
    finally {
        $script:BaseURL = $savedBaseURL
    }
}

function Test-GuidedServiceAssignedPort {
    param([ValidateSet('http', 'grpc')][string]$Frontend)

    $choice = if ($Frontend -eq 'http') { 1 } else { 2 }
    $listenFlag = if ($Frontend -eq 'http') { '--listen' } else { '--grpc-listen' }
    $serviceName = "OPCDAAccessAdapterAssigned${Frontend}$AdapterArch"
    Assert-ServiceRegistrationAbsent -ServiceName $serviceName
    $configDirectory = Join-Path $env:ProgramData "${serviceName}-$PID"
    New-Item -ItemType Directory -Path $configDirectory | Out-Null
    $configPath = Join-Path $configDirectory 'adapter.json'
    $uninstall = @('service', 'uninstall', '--name', $serviceName)
    try {
        $eventCheckpoint = Get-ApplicationLogRecordID
        $setupOutput = Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @(
            'setup', '--config', $configPath, $listenFlag, '127.0.0.1:0', '--service-name', $serviceName
        ) -StandardInputText "$(Get-FixtureSetupChoice)`r`n$choice`r`n2`r`ny`r`n" -TimeoutSeconds 60 -PassThru
        $config = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
        Assert-True ($config.frontend.PSObject.Properties["${Frontend}Listen"].Value -ceq '127.0.0.1:0') 'guided setup did not retain automatic port selection'
        $configHash = (Get-FileHash -LiteralPath $configPath -Algorithm SHA256).Hash
        Test-ReportedServiceListener -Frontend $Frontend -ServiceName $serviceName -AfterRecordID $eventCheckpoint -Output $setupOutput
        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList $uninstall -TimeoutSeconds 60
        Assert-ServiceRegistrationAbsent -ServiceName $serviceName

        $eventCheckpoint = Get-ApplicationLogRecordID
        $installOutput = Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList @(
            'service', 'install', '--config', $configPath, '--name', $serviceName
        ) -TimeoutSeconds 60 -PassThru
        Test-ReportedServiceListener -Frontend $Frontend -ServiceName $serviceName -AfterRecordID $eventCheckpoint -Output $installOutput
        Assert-True ((Get-FileHash -LiteralPath $configPath -Algorithm SHA256).Hash -ceq $configHash) 'direct install changed the saved automatic port configuration'
        Invoke-NativeProcess -FilePath $script:AdapterExecutable -ArgumentList $uninstall -TimeoutSeconds 60
        Assert-ServiceRegistrationAbsent -ServiceName $serviceName
        Write-Host "SERVICE_ASSIGNED_PORT_PASS arch=$AdapterArch frontend=$Frontend guided=true direct=true liveListener=true freshEvent=true configUnchanged=true"
    }
    finally {
        Remove-OwnedFixtureService -ServiceName $serviceName
        Stop-ServerProcesses
        Remove-Item -LiteralPath $configDirectory -Recurse -Force
    }
}

function Wait-FixtureProbeSignal {
    param([Diagnostics.Process]$Process, [string]$Path, [int]$TimeoutSeconds)

    $name = [IO.Path]::GetFileName($Path)
    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    do {
        if (Test-Path -LiteralPath $Path -PathType Leaf) {
            return
        }
        if ($Process.HasExited) {
            throw "fixture probe exited before signaling $name"
        }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $deadline)
    throw "fixture probe timed out awaiting $name"
}

function Invoke-FixtureRecovery {
    param([Diagnostics.Process]$Process, [string]$Signals, [string]$Frontend)

    $null = $Process.Handle
    Wait-FixtureProbeSignal -Process $Process -Path (Join-Path $Signals 'subscribed') -TimeoutSeconds 180
    Unregister-Server
    New-Item -ItemType File -Path (Join-Path $Signals 'unavailable') | Out-Null
    Wait-FixtureProbeSignal -Process $Process -Path (Join-Path $Signals 'invalidated') -TimeoutSeconds 45
    Register-Server
    New-Item -ItemType File -Path (Join-Path $Signals 'available') | Out-Null

    Assert-True ($Process.WaitForExit(60000)) "$Frontend recovery probe timed out"
    Assert-True ($Process.ExitCode -eq 0) "$Frontend probe failed with exit code $($Process.ExitCode)"
}

# Test-MCPFrontend는 독립 Python 클라이언트로 실제 DA의 MCP stdio 경로를 검증한다.
function Test-MCPFrontend {
    Stop-ServerProcesses
    $probe = $null
    $signals = Join-Path $script:WorkingDirectory 'mcp-reconnect'
    New-Item -ItemType Directory -Path $signals | Out-Null
    $stdout = Join-Path $script:WorkingDirectory 'mcp-probe.stdout.log'
    $stderr = Join-Path $script:WorkingDirectory 'mcp-probe.stderr.log'
    try {
        $pythonExecutable = (Get-Command python -ErrorAction Stop).Source
        $mcpProbe = Join-Path $PSScriptRoot '../mcp/check.py'
        $arguments = @(
            ('"{0}"' -f $mcpProbe), '--adapter', ('"{0}"' -f $script:AdapterExecutable),
            '--clsid', $expectedCLSID, '--real-da', '--reconnect-signals', ('"{0}"' -f $signals)
        )
        $probe = Start-Process -FilePath $pythonExecutable -ArgumentList $arguments -NoNewWindow -PassThru `
            -RedirectStandardOutput $stdout -RedirectStandardError $stderr

        # Keep the MCP stdio session open during the fixture outage.
        Invoke-FixtureRecovery -Process $probe -Signals $signals -Frontend 'MCP'
    }
    finally {
        if ($null -ne $probe -and -not $probe.HasExited) {
            Stop-Process -Id $probe.Id -Force -ErrorAction SilentlyContinue
            $probe.WaitForExit(5000) | Out-Null
        }
        foreach ($log in @($stdout, $stderr)) {
            if (Test-Path -LiteralPath $log -PathType Leaf) {
                Get-Content -LiteralPath $log | Write-Host
            }
        }
        Stop-ServerProcesses
    }
}

function Test-SubscribeCore {
    Assert-True ($null -ne $script:SubscribeProbeExecutable) 'subscribe probe path is required for Subscribe validation'
    Write-Host 'Starting DA Subscribe core validation against the real local COM server'
    Stop-ServerProcesses
    try {
        Invoke-NativeProcess -FilePath $script:SubscribeProbeExecutable -ArgumentList @(
            '-clsid', $expectedCLSID,
            '-update-rate', '250ms',
            '-server-process', $script:ServerProcessName,
            '-timeout', '150s'
        ) -TimeoutSeconds 210
    }
    finally {
        # The probe terminates the fixture to induce a disconnect; leave no
        # activated server behind for the scenarios that follow.
        Stop-ServerProcesses
    }
    Write-Host 'Completed DA Subscribe core validation'
}

function Test-ReadLatency {
    Assert-True ($null -ne $script:LatencyProbeExecutable) 'latency probe path is required for latency measurement'
    Write-Host 'Measuring the adapter share of a DA Read against the real local COM server'
    # Batches of 1 and 100 because they answer different questions: what one
    # Read costs, and whether the adapter's share grows with the batch while
    # the source's single device call does not.
    foreach ($batch in @(1, 100)) {
        Invoke-NativeProcess -FilePath $script:LatencyProbeExecutable -ArgumentList @(
            '-clsid', $expectedCLSID,
            '-item', 'Test/Int32',
            '-batch', "$batch",
            '-iterations', '2000',
            '-timeout', '120s'
        ) -TimeoutSeconds 180
    }
    Write-Host 'Completed adapter Read latency measurement'
}

function Test-GRPCWriteEnabledForeground {
    Assert-True ($null -ne $script:GRPCProbeExecutable) 'gRPC probe path is required for gRPC validation'
    $grpcPort = if ($AdapterArch -eq '386') { 18651 } else { 18652 }
    $grpcAdapter = $null
    $probe = $null
    $signals = Join-Path $script:WorkingDirectory 'grpc-reconnect'
    New-Item -ItemType Directory -Path $signals | Out-Null
    $stdout = Join-Path $script:WorkingDirectory 'grpc-probe.stdout.log'
    $stderr = Join-Path $script:WorkingDirectory 'grpc-probe.stderr.log'
    try {
        $grpcAdapter = Start-GRPCAdapter -WriteEnabled $true -Port $grpcPort -Label 'grpc-write-enabled'
        $arguments = @(
            '-address', "127.0.0.1:$grpcPort",
            '-expected-clsid', $expectedCLSID,
            '-write-enabled',
            '-reconnect-signals', ('"{0}"' -f $signals),
            # The write-enabled scenario also drives the Subscribe stream, which
            # waits on real source notifications, so it needs a longer bound.
            '-timeout', '120s'
        )
        $probe = Start-Process -FilePath $script:GRPCProbeExecutable -ArgumentList $arguments -NoNewWindow -PassThru `
            -RedirectStandardOutput $stdout -RedirectStandardError $stderr
        Invoke-FixtureRecovery -Process $probe -Signals $signals -Frontend 'gRPC'
        $listeners = @(Get-NetTCPConnection -State Listen -OwningProcess $grpcAdapter.Id -ErrorAction SilentlyContinue)
        Assert-True ($listeners.Count -eq 1) 'gRPC adapter did not expose exactly one TCP listener'
        Assert-True ($listeners[0].LocalAddress -eq '127.0.0.1' -and [int]$listeners[0].LocalPort -eq $grpcPort) `
            'gRPC adapter listener was reachable beyond IPv4 loopback'
        # The DA error rows need the same write-enabled adapter, so they are
        # recorded here rather than by starting a second one. The probe prints
        # one DA_ERROR_ROW line per row of Tables A.4 and A.5, saying either
        # which HRESULT this source produced or why the row cannot be reached.
        if ($null -ne $script:DAErrorProbeExecutable) {
            Invoke-NativeProcess -FilePath $script:DAErrorProbeExecutable -ArgumentList @(
                '-address', "127.0.0.1:$grpcPort",
                '-timeout', '60s'
            ) -TimeoutSeconds 90
        }
        Write-Host "GRPC_WRITE_ENABLED_FOREGROUND_PASS arch=$AdapterArch frontend=grpc typedWrite=true sourceDeniedWrite=true subscribeStream=true valuesLogged=false"
    }
    finally {
        Stop-Adapter $probe
        foreach ($log in @($stdout, $stderr)) {
            if (Test-Path -LiteralPath $log -PathType Leaf) {
                Get-Content -LiteralPath $log | Write-Host
            }
        }
        Stop-Adapter $grpcAdapter
        Stop-ServerProcesses
    }
}

# The script runs under Set-StrictMode, so a JSON field the adapter omits
# cannot be read directly. This answers whether it is there at all.
function Test-JSONProperty {
    param($Object, [string]$Name)

    return $null -ne $Object.PSObject.Properties[$Name] -and $null -ne $Object.PSObject.Properties[$Name].Value
}

function Get-AvailableItemProperties {
    param([string]$ItemID)

    $body = ConvertTo-RequestJSON ([ordered]@{ itemId = $ItemID })
    $response = Send-AdapterRequest -Method POST -Path '/v1/properties/available' -Body $body
    return Require-Status -Response $response -Expected 200 -Operation 'AvailableItemProperties'
}

function Get-ItemProperties {
    param([string]$ItemID, [int[]]$PropertyIDs)

    $body = ConvertTo-RequestJSON ([ordered]@{ itemId = $ItemID; propertyIds = @($PropertyIDs) })
    $response = Send-AdapterRequest -Method POST -Path '/v1/properties' -Body $body
    return Require-Status -Response $response -Expected 200 -Operation 'ItemProperties'
}

function Read-Items {
    param([string[]]$ItemIDs)

    $items = @($ItemIDs | ForEach-Object { [ordered]@{ itemId = $_ } })
    $body = ConvertTo-RequestJSON ([ordered]@{ source = 'device'; items = $items })
    $response = Send-AdapterRequest -Method POST -Path '/v1/read' -Body $body
    return Require-Status -Response $response -Expected 200 -Operation 'Read'
}

function Test-HTTPOptionalInterfaces {
    param([string]$Profile)

    $probe = Start-Adapter -WriteEnabled $true -Label "http-$Profile"
    try {
        $status = Wait-Connected
        $discovery = if ($Profile -eq 'no-browse-properties') { 'unsupported' } else { 'supported' }
        $callbacks = $Profile -ne 'no-callbacks'
        Assert-True (([Guid]$status.source.clsid -eq [Guid]$expectedCLSID) -and $status.writeEnabled -and
            $status.capabilities.browse -ceq $discovery -and $status.capabilities.properties -ceq $discovery -and
            $status.capabilities.subscribe -eq $callbacks -and $status.capabilities.read -and $status.capabilities.write) `
            'HTTP Status did not report the fixture source and its available DA interfaces'

        $itemID = 'Test/Float'
        $browseBody = ConvertTo-RequestJSON @{ path = @('Test') }
        $browse = Send-AdapterRequest -Method POST -Path '/v1/browse' -Body $browseBody
        $availableBody = ConvertTo-RequestJSON @{ itemId = $itemID }
        $available = Send-AdapterRequest -Method POST -Path '/v1/properties/available' -Body $availableBody
        $propertyBody = ConvertTo-RequestJSON @{ itemId = $itemID; propertyIds = @(5) }
        $properties = Send-AdapterRequest -Method POST -Path '/v1/properties' -Body $propertyBody
        if ($discovery -eq 'unsupported') {
            $browseError = Require-Status -Response $browse -Expected 422 -Operation 'unsupported Browse'
            Assert-True ($browseError.error.code -ceq 'BROWSE_UNSUPPORTED') 'HTTP Browse lost its capability error'
            foreach ($response in @($available, $properties)) {
                $failure = Require-Status -Response $response -Expected 422 -Operation 'unsupported properties'
                Assert-True ($failure.error.code -ceq 'PROPERTIES_UNSUPPORTED') 'HTTP properties lost their capability error'
            }
        }
        else {
            $entries = Require-Status -Response $browse -Expected 200 -Operation 'Browse without callbacks'
            Assert-True (@($entries.entries | Where-Object { $_.kind -eq 'item' -and $_.itemId -ceq $itemID }).Count -eq 1) 'HTTP Browse omitted the known item'
            $list = Require-Status -Response $available -Expected 200 -Operation 'property discovery without callbacks'
            Assert-True (@($list.properties | Where-Object { $_.propertyId -eq 5 }).Count -eq 1) 'HTTP property discovery omitted access rights'
            $value = Require-Status -Response $properties -Expected 200 -Operation 'property Read without callbacks'
            Assert-True ($value.results.Count -eq 1 -and $value.results[0].ok -and $value.results[0].propertyId -eq 5) 'HTTP property Read failed'
        }

        $missing = '__opcda_adapter_invalid_item__'
        $read = (Read-Items @($itemID, $missing)).results
        Assert-True ($read.Count -eq 2 -and $read[0].ok -and $read[0].itemId -ceq $itemID -and
            $read[0].dataType.name -ceq 'VT_R4' -and $read[0].canonicalDataType.name -ceq 'VT_R4' -and
            $read[0].quality -eq 192 -and $read[0].timestampPresent) 'HTTP Read lost the known item or its DA metadata'
        Assert-True (-not $read[1].ok -and $read[1].itemId -ceq $missing -and
            $read[1].hresult.hex -ceq '0xC0040007') 'HTTP Read lost the unknown item HRESULT'
        $writeBody = ConvertTo-RequestJSON @{ items = @(@{
            itemId = $itemID; dataType = 'VT_R4'; valueEncoding = 'json'; value = $read[0].value
        }) }
        $writeResponse = Send-AdapterRequest -Method POST -Path '/v1/write' -Body $writeBody
        $written = Require-Status -Response $writeResponse -Expected 200 -Operation 'same-value Write'
        Assert-True ($written.results.Count -eq 1 -and $written.results[0].ok) 'HTTP typed Write failed'
        $readback = (Read-Items @($itemID)).results
        Assert-True ($readback.Count -eq 1 -and $readback[0].ok -and $readback[0].value -eq $read[0].value) 'HTTP same-value Write did not read back'
        $final = Wait-Connected
        Assert-True ($final.source.connectionGeneration -eq $status.source.connectionGeneration) 'HTTP optional-interface calls changed the connection generation'
        Write-Host "HTTP_REAL_DA_OPTIONAL_INTERFACES_PASS profile=$Profile read=true write=true callbackCapability=$($callbacks.ToString().ToLowerInvariant()) valuesLogged=false"
    }
    finally {
        Stop-Adapter $probe
    }
}

function Test-OptionalDAInterfaces {
    $modePath = Join-Path $script:ServerRoot 'OpcTestServer.validation.ini'
    $modes = [ordered]@{ 'no-browse-properties' = 1; 'no-callbacks' = 2 }
    foreach ($entry in $modes.GetEnumerator()) {
        Stop-ServerProcesses
        Assert-True (@(Get-ServerProcesses).Count -eq 0) 'the previous validation source did not exit'
        $profile = $entry.Key
        $modeFile = [IO.File]::Open($modePath, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
        try {
            try {
                $bytes = [Text.Encoding]::ASCII.GetBytes("[Validation]`r`nProfile=$($entry.Value)`r`n")
                $modeFile.Write($bytes, 0, $bytes.Length)
            }
            finally {
                $modeFile.Dispose()
            }
            Test-HTTPOptionalInterfaces -Profile $profile

            if ($null -ne $script:GRPCProbeExecutable) {
                $port = 18671
                $process = Start-GRPCAdapter -WriteEnabled $true -Port $port -Label "grpc-$profile"
                try {
                    Invoke-NativeProcess -FilePath $script:GRPCProbeExecutable -ArgumentList @(
                        '-address', "127.0.0.1:$port", '-expected-clsid', $expectedCLSID,
                        '-write-enabled', '-optional-interfaces', $profile
                    ) -TimeoutSeconds 70
                }
                finally {
                    Stop-Adapter $process
                }
            }
            if ($null -ne $script:OPCUAProbeExecutable) {
                $port = 18771
                $process = Start-OPCUAAdapter -WriteEnabled $true -Port $port -Label "opcua-$profile"
                try {
                    Invoke-NativeProcess -FilePath $script:OPCUAProbeExecutable -ArgumentList @(
                        '-address', "127.0.0.1:$port", '-endpoint-url', "opc.tcp://127.0.0.1:$port",
                        '-security-policy-uri', $env:OPCDA_OPCUA_SECURITY_POLICY_URI,
                        '-write-enabled', '-optional-interfaces', $profile
                    ) -TimeoutSeconds 70
                }
                finally {
                    Stop-Adapter $process
                }
            }
            Invoke-NativeProcess -FilePath (Get-Command python -ErrorAction Stop).Source -ArgumentList @(
                (Join-Path $PSScriptRoot '../mcp/check.py'), '--adapter', $script:AdapterExecutable,
                '--clsid', $expectedCLSID, '--real-da', '--optional-interfaces', $profile
            ) -TimeoutSeconds 90
        }
        finally {
            try { Stop-ServerProcesses }
            finally { Remove-Item -LiteralPath $modePath }
        }
    }
}

function Test-HTTPRegistrationLimit {
    param([object]$FixtureFloat)

    $previousLimit = [Environment]::GetEnvironmentVariable('OPCDA_MAX_REGISTERED_ITEMS')
    $missing = '__opcda_adapter_invalid_item__'
    $known = 'Test/Int32'
    $floatItem = 'Test/Float'
    Assert-True ($FixtureFloat.ok -and $FixtureFloat.itemId -ceq $floatItem -and
        $FixtureFloat.canonicalDataType.name -ceq 'VT_R4') 'registration-limit Write fixture was unavailable'
    $probe = $null
    $env:OPCDA_MAX_REGISTERED_ITEMS = '1'
    try {
        $probe = Start-Adapter -WriteEnabled $false -Label 'registration-limit-read'
        $null = Wait-Connected
        $read = (Read-Items @($missing, $known, $known)).results
        Assert-True ($read.Count -eq 3 -and $read[0].itemId -ceq $missing -and
            -not $read[0].ok -and $read[0].hresult.hex -ceq '0xC0040007') 'registration-limit Read lost the source error'
        Assert-True ($read[1].itemId -ceq $known -and $read[1].ok -and
            $read[2].itemId -ceq $known -and $read[2].ok) 'registration-limit Read refused a valid item after a failed registration'

        $full = (Read-Items @($floatItem, $known)).results
        Assert-True ($full.Count -eq 2 -and $full[0].itemId -ceq $floatItem -and
            -not $full[0].ok -and $full[0].errorCode -ceq 'REGISTERED_ITEM_LIMIT_EXCEEDED' -and
            $full[1].itemId -ceq $known -and $full[1].ok) 'full registration cache did not retain the existing handle and refuse a new item'

        Stop-Adapter $probe
        $probe = Start-Adapter -WriteEnabled $true -Label 'registration-limit-write'
        $null = Wait-Connected
        $items = @($missing, $floatItem) | ForEach-Object {
            @{ itemId = $_; dataType = 'VT_R4'; valueEncoding = 'json'; value = $FixtureFloat.value }
        }
        $body = ConvertTo-RequestJSON @{ items = @($items) }
        $response = Send-AdapterRequest -Method POST -Path '/v1/write' -Body $body
        $write = (Require-Status -Response $response -Expected 200 -Operation 'registration-limit Write').results
        Assert-True ($write.Count -eq 2 -and $write[0].itemId -ceq $missing -and
            -not $write[0].ok -and $write[0].hresult.hex -ceq '0xC0040007') 'registration-limit Write lost the source error'
        Assert-True ($write[1].itemId -ceq $floatItem -and $write[1].ok -and
            $write[1].hresult.hex -ceq '0x00000000') 'registration-limit Write refused a valid item after a failed registration'
        $readback = (Read-Items @($floatItem)).results
        Assert-True ($readback.Count -eq 1 -and $readback[0].ok -and
            $readback[0].value -eq $FixtureFloat.value) 'registration-limit Write did not read back the same value'
    }
    finally {
        Stop-Adapter $probe
        $env:OPCDA_MAX_REGISTERED_ITEMS = $previousLimit
    }
    Write-Host 'HTTP_REGISTRATION_LIMIT_PASS capacity=1 partialRead=true duplicateRead=true fullCache=true sameValueWrite=true valuesLogged=false'
}

function Read-ArrayFixtureValue {
    param(
        [string]$ItemID,
        [string]$ElementType,
        [int]$ElementCode,
        [object[]]$Elements,
        [object[]]$Dimensions
    )

    $response = Read-Items @($ItemID)
    Assert-True ($response.results.Count -eq 1) 'array Read returned a different item count'
    $item = $response.results[0]
    Assert-True ($item.ok -and $item.itemId -ceq $ItemID -and $item.valueEncoding -ceq 'array') `
        'array Read did not preserve the ItemID or encoding'
    foreach ($type in @($item.dataType, $item.canonicalDataType)) {
        Assert-True ($type.name -ceq $ElementType -and $type.code -eq (0x2000 -bor $ElementCode) -and
            $type.array -and -not (Test-JSONProperty $type 'byRef')) 'array Read did not preserve the VARTYPE'
    }
    Assert-True ($item.value.elementDataType.name -ceq $ElementType -and $item.value.dimensions.Count -eq $Dimensions.Count) `
        'array Read did not preserve the element type or rank'
    for ($dimension = 0; $dimension -lt $Dimensions.Count; $dimension++) {
        $actual = $item.value.dimensions[$dimension]
        $expected = $Dimensions[$dimension]
        Assert-True ($actual.lowerBound -eq $expected.lowerBound -and $actual.length -eq $expected.length) `
            'array Read did not preserve a dimension length or lower bound'
    }
    $actual = ConvertTo-Json -InputObject @($item.value.elements) -Compress
    $expected = ConvertTo-Json -InputObject $Elements -Compress
    Assert-True ($actual -ceq $expected) 'array Read did not preserve the ordered elements'
    return $item.value
}

function Write-ArrayFixtureValue {
    param([string]$ItemID, [string]$ElementType, $Value)

    $body = ConvertTo-RequestJSON @{ items = @(@{
        itemId = $ItemID; dataType = "$ElementType|VT_ARRAY"; valueEncoding = 'array'; value = $Value
    }) }
    $response = Send-AdapterRequest -Method POST -Path '/v1/write' -Body $body
    $result = Require-Status -Response $response -Expected 200 -Operation 'array Write'
    Assert-True ($result.results.Count -eq 1 -and $result.results[0].ok -and
        $result.results[0].itemId -ceq $ItemID -and $result.results[0].hresult.value -eq 0) 'array Write failed'
}

function Test-HTTPArrayRoundTrip {
    $fixtures = @(
        @{ ItemID = 'ValidationArrays/Int32'; Type = 'VT_I4'; Code = 3; Original = @(2, -7, 31); Changed = @(-31, 7, 2)
            Dimensions = @(@{ lowerBound = 0; length = 3 }) },
        @{ ItemID = 'ValidationArrays/String'; Type = 'VT_BSTR'; Code = 8; Original = @('배열', 'fixture'); Changed = @('', '변경')
            Dimensions = @(@{ lowerBound = 0; length = 2 }) },
        @{ ItemID = 'ValidationArrays/Matrix'; Type = 'VT_I4'; Code = 3; Original = @(0, 1, 2, 10, 11, 12)
            Changed = @(0, 1, 2, 10, 11, 42); Dimensions = @(@{ lowerBound = 0; length = 2 }, @{ lowerBound = 0; length = 3 }) },
        @{ ItemID = 'ValidationArrays/OffsetMatrix'; Type = 'VT_I4'; Code = 3; Original = @(0, 1, 2, 10, 11, 12)
            Changed = @(0, 1, 2, 10, 11, 42); Dimensions = @(@{ lowerBound = 1; length = 2 }, @{ lowerBound = -2; length = 3 }) }
    )
    foreach ($fixture in $fixtures) {
        $original = Read-ArrayFixtureValue $fixture.ItemID $fixture.Type $fixture.Code $fixture.Original $fixture.Dimensions
        $changed = @{ elementDataType = $original.elementDataType; dimensions = $original.dimensions; elements = $fixture.Changed }
        try {
            Write-ArrayFixtureValue $fixture.ItemID $fixture.Type $changed
            $null = Read-ArrayFixtureValue $fixture.ItemID $fixture.Type $fixture.Code $fixture.Changed $fixture.Dimensions
        }
        finally {
            Write-ArrayFixtureValue $fixture.ItemID $fixture.Type $original
        }
        $null = Read-ArrayFixtureValue $fixture.ItemID $fixture.Type $fixture.Code $fixture.Original $fixture.Dimensions
    }
    Write-Host "HTTP_REAL_DA_ARRAY_PASS items=$($fixtures.Count) multidimensional=true nonzeroLowerBounds=true restored=true valuesLogged=false"
}

function Test-HTTPSourceArrayBounds {
    $item = 'ValidationArrays/Int32'
    $initial = @(2, -7, 31)
    $originalDimensions = @(@{ lowerBound = 0; length = 3 })
    $original = Read-ArrayFixtureValue $item 'VT_I4' 3 $initial $originalDimensions
    $changed = @{
        elementDataType = $original.elementDataType
        dimensions = @(@{ lowerBound = -2; length = 3 })
        elements = @(31, 2, -7)
    }
    try {
        Write-ArrayFixtureValue $item 'VT_I4' $changed
        # The sample device recreates a zero-based array with a length of
        # the original upper bound plus one. This fixture stores one element.
        $null = Read-ArrayFixtureValue $item 'VT_I4' 3 @($changed.elements[0]) @(@{ lowerBound = 0; length = 1 })
    }
    finally {
        Write-ArrayFixtureValue $item 'VT_I4' $original
    }
    $null = Read-ArrayFixtureValue $item 'VT_I4' 3 $initial $originalDimensions
    Write-Host 'HTTP_REAL_DA_SOURCE_ARRAY_BOUNDS_PASS requestedLowerBound=-2 sourceLowerBound=0 sourceLength=1 restored=true valuesLogged=false'
}

function Get-ResourceSample {
    param([Diagnostics.Process]$Process)

    $Process.Refresh()
    return [pscustomobject]@{
        Handles = [int64]$Process.HandleCount
        PrivateBytes = [int64]$Process.PrivateMemorySize64
    }
}

$script:AdapterExecutable = (Resolve-Path -LiteralPath $AdapterPath).Path
$script:StabilityProbeExecutable = if ([string]::IsNullOrWhiteSpace($StabilityProbePath)) {
    $null
}
else {
    (Resolve-Path -LiteralPath $StabilityProbePath).Path
}
$script:GRPCProbeExecutable = if ([string]::IsNullOrWhiteSpace($GRPCProbePath)) {
    $null
}
else {
    (Resolve-Path -LiteralPath $GRPCProbePath).Path
}
$script:SubscribeProbeExecutable = if ([string]::IsNullOrWhiteSpace($SubscribeProbePath)) {
    $null
}
else {
    (Resolve-Path -LiteralPath $SubscribeProbePath).Path
}
$script:LatencyProbeExecutable = if ([string]::IsNullOrWhiteSpace($LatencyProbePath)) {
    $null
}
else {
    (Resolve-Path -LiteralPath $LatencyProbePath).Path
}
$script:OPCUAProbeExecutable = if ([string]::IsNullOrWhiteSpace($OPCUAProbePath)) {
    $null
}
else {
    (Resolve-Path -LiteralPath $OPCUAProbePath).Path
}
$script:OPCUAClientPythonExecutable = if ([string]::IsNullOrWhiteSpace($OPCUAClientPython)) {
    $null
}
else {
    Assert-True ($null -ne $script:OPCUAProbeExecutable) '-OPCUAClientPython requires -OPCUAProbePath for the shared fixture'
    (Resolve-Path -LiteralPath $OPCUAClientPython).Path
}
$script:DAErrorProbeExecutable = if ([string]::IsNullOrWhiteSpace($DAErrorProbePath)) {
    $null
}
else {
    (Resolve-Path -LiteralPath $DAErrorProbePath).Path
}
$script:ServerRoot = (Resolve-Path -LiteralPath $ServerDirectory).Path
$script:WorkingDirectory = Join-Path ([IO.Path]::GetTempPath()) "opcda-adapter-real-da-$AdapterArch-$RunLabel"
if (Test-Path -LiteralPath $script:WorkingDirectory) {
    throw "validation working directory already exists: $script:WorkingDirectory"
}
New-Item -ItemType Directory -Path $script:WorkingDirectory | Out-Null

$serverPlatform = if ($AdapterArch -eq '386') { 'x86' } else { 'x64' }
$script:ServerProcessName = "OpcTestServer_$serverPlatform"
$script:ServerExecutable = Join-Path $script:ServerRoot "$($script:ServerProcessName).exe"
if ($script:ServerExecutable.Contains('-')) {
    throw 'the upstream test server command-line parser requires a registration path without hyphens'
}
$script:ProgID = "OPC.$($script:ServerProcessName).1"
$expectedCLSID = if ($AdapterArch -eq '386') {
    '{F8582CF3-88FB-11DA-A5ED-0060B0692061}'
}
else {
    '{F8582CF8-88FB-11DA-A5ED-0060B0692061}'
}
$script:AppID = if ($AdapterArch -eq '386') {
    '{F8582CF4-88FB-11DA-A5ED-0060B0692061}'
}
else {
    '{F8582CF9-88FB-11DA-A5ED-0060B0692061}'
}
$registryView = if ($AdapterArch -eq '386') {
    [Microsoft.Win32.RegistryView]::Registry32
}
else {
    [Microsoft.Win32.RegistryView]::Registry64
}
$regsvr32 = if ($AdapterArch -eq '386') {
    Join-Path $env:WINDIR 'SysWOW64\regsvr32.exe'
}
else {
    Join-Path $env:WINDIR 'System32\regsvr32.exe'
}
$proxyNames = @('opccomn_ps.dll', 'opcproxy.dll', 'opcsec_ps.dll')
$registeredProxies = [Collections.Generic.List[string]]::new()
$script:ServerRegistered = $false
$script:DetectedRegistrations = $null
$script:GuidedServiceName = $null
$script:GuidedConfigDirectory = $null
$script:GuidedConfigPath = $null
$adapter = $null
$script:BaseURL = 'http://127.0.0.1:18080'
$script:HTTPClient = [Net.Http.HttpClient]::new()
$script:HTTPClient.Timeout = [TimeSpan]::FromSeconds(12)

try {
    foreach ($proxyName in $proxyNames) {
        $proxyPath = Join-Path $script:ServerRoot $proxyName
        Assert-True (Test-Path -LiteralPath $proxyPath) "missing proxy/stub: $proxyName"
        Write-Host "Registering audited proxy/stub $proxyName"
        Invoke-NativeProcess -FilePath $regsvr32 -ArgumentList @('/s', $proxyPath)
        [void]$registeredProxies.Add($proxyPath)
        Write-Host "Registered audited proxy/stub $proxyName"
    }

    Assert-True (Test-Path -LiteralPath $script:ServerExecutable) 'missing OPC Foundation test server executable'
    Register-Server

    $classes = [Microsoft.Win32.RegistryKey]::OpenBaseKey(
        [Microsoft.Win32.RegistryHive]::ClassesRoot,
        $registryView
    )
    try {
        $classKey = $classes.OpenSubKey("$($script:ProgID)\CLSID")
        Assert-True ($null -ne $classKey) "ProgID was not registered in the expected $serverPlatform registry view"
        try {
            $actualCLSID = [Guid]([string]$classKey.GetValue(''))
            Assert-True ($actualCLSID -eq [Guid]$expectedCLSID) 'registered CLSID does not match the pinned source'
        }
        finally {
            $classKey.Dispose()
        }
    }
    finally {
        $classes.Dispose()
    }

    Write-Host "Registered source=$($script:ProgID) architecture=$serverPlatform using local COM"
    Test-LocalDetection
    Test-OptionalDAInterfaces
    Test-GuidedSetupWindowsService
    Test-GuidedSetupWindowsServiceForFrontend -Frontend grpc
    Test-GuidedServiceAssignedPort -Frontend http
    Test-GuidedServiceAssignedPort -Frontend grpc
    Test-GRPCWriteEnabledForeground
    Test-MCPFrontend
    if ($null -ne $script:SubscribeProbeExecutable) {
        Test-SubscribeCore
    }
    if ($null -ne $script:OPCUAProbeExecutable) {
        Test-GuidedSetupWindowsServiceForFrontend -Frontend opcua
        Test-OPCUAFrontend
    }
    if ($null -ne $script:LatencyProbeExecutable) {
        Test-ReadLatency
    }

    if ($Destructive.IsPresent) {
        Write-Host 'Starting destructive local COM permission validation'
        Invoke-DestructiveCOMPermissionValidation -RegistryView $registryView -AppID $script:AppID
        Write-Host 'Completed destructive local COM permission validation'
    }

    $adapter = Start-Adapter -WriteEnabled $false -Label 'write-disabled'
    Write-Host 'Waiting for initial local-COM connection with Write disabled'
    $status = Wait-Connected
    Write-Host 'Initial local-COM connection established'
    Assert-True ($status.capabilities.browse -eq 'supported') 'Browse capability was not detected'
    Assert-True ([bool]$status.capabilities.read) 'Read capability was not reported'
    Assert-True ([bool]$status.capabilities.write) 'Write capability was not reported'
    Assert-True (-not [bool]$status.writeEnabled) 'Write unexpectedly started enabled'
    Assert-True ([bool]$status.frontend.http.listening) 'HTTP listener was not reported as listening'
    $adapterListeners = @(Get-NetTCPConnection -State Listen -OwningProcess $adapter.Id -ErrorAction SilentlyContinue)
    Assert-True ($adapterListeners.Count -eq 1) 'adapter did not expose exactly one TCP listener'
    Assert-True ($adapterListeners[0].LocalAddress -eq '127.0.0.1' -and
        [int]$adapterListeners[0].LocalPort -eq 18080) `
        'default validation listener was reachable beyond IPv4 loopback'

    $disabledResponse = Send-AdapterRequest -Method POST -Path '/v1/write' -Body '{}'
    $disabled = Require-Status -Response $disabledResponse -Expected 403 -Operation 'disabled Write'
    Assert-True ($disabled.error.layer -eq 'adapter') 'disabled Write error layer was not adapter'
    Assert-True ($disabled.error.code -eq 'WRITE_DISABLED') 'disabled Write did not return WRITE_DISABLED'

    $rootBody = ConvertTo-RequestJSON ([ordered]@{ path = @(); filter = 'all' })
    $rootResponse = Send-AdapterRequest -Method POST -Path '/v1/browse' -Body $rootBody
    $root = Require-Status -Response $rootResponse -Expected 200 -Operation 'root Browse'
    $testBranch = @($root.entries | Where-Object { $_.kind -eq 'branch' -and $_.name -eq 'Test' })
    Assert-True ($testBranch.Count -eq 1) 'root Browse did not return the Test branch exactly once'

    $nestedBody = ConvertTo-RequestJSON ([ordered]@{ path = @('Test'); filter = 'all' })
    $nestedResponse = Send-AdapterRequest -Method POST -Path '/v1/browse' -Body $nestedBody
    $nested = Require-Status -Response $nestedResponse -Expected 200 -Operation 'nested Browse'
    Assert-True ($nested.path.Count -eq 1 -and $nested.path[0] -eq 'Test') 'nested Browse path was not preserved'
    $browseItems = @($nested.entries | Where-Object { $_.kind -eq 'item' })
    Assert-True ($browseItems.Count -eq 3) 'nested Browse did not return exactly three configured items'
    foreach ($expectedItemID in @('Test/Int32', 'Test/Float', 'Test/String')) {
        Assert-True (@($browseItems | Where-Object { $_.itemId -ceq $expectedItemID }).Count -eq 1) `
            "Browse did not preserve exact ItemID $expectedItemID"
    }

    # OPC DA item properties over HTTP. The gRPC probe exercises the same DA
    # path; this checks that the JSON shape carries the source's answers, which
    # is the frontend's own job and is not covered by that probe.
    $available = Get-AvailableItemProperties -ItemID 'Test/Float'
    Assert-True ($available.itemId -ceq 'Test/Float') 'AvailableItemProperties answered for a different ItemID'
    $readable = @($available.properties | Where-Object { [int]$_.propertyId -gt 4 })
    foreach ($property in $available.properties) {
        Assert-True ([int]$property.propertyId -ne 0) 'source reported an item property with identifier 0'
        # QueryAvailableProperties states a VARTYPE for every property, and
        # VT_EMPTY is zero, so the field must be present rather than inferred.
        Assert-True (Test-JSONProperty $property 'dataType') 'an available property carried no dataType'
    }
    if ($readable.Count -gt 0) {
        $ids = @($readable | ForEach-Object { [int]$_.propertyId })
        $properties = Get-ItemProperties -ItemID 'Test/Float' -PropertyIDs $ids
        Assert-True ($properties.results.Count -eq $ids.Count) 'ItemProperties result count did not match the request'
        for ($index = 0; $index -lt $ids.Count; $index++) {
            $result = $properties.results[$index]
            Assert-True ([int]$result.propertyId -eq $ids[$index]) 'ItemProperties returned results out of request order'
            Assert-True (Test-JSONProperty $result 'hresult') 'an item property result carried no HRESULT'
            # A source can answer a property and give nothing. Presence is its
            # own field, so absence is never reported as a failure.
            $carriesValue = Test-JSONProperty $result 'value'
            Assert-True ([bool]$result.valuePresent -eq $carriesValue) `
                'an item property contradicted its own value presence'
            if (-not [bool]$result.ok) {
                Assert-True (-not $carriesValue) 'a failed item property carried a value'
            }
        }
        Write-Host "HTTP_ITEM_PROPERTIES_PASS offered=$($ids -join ',') valuesLogged=false"
    }
    else {
        Write-Host 'HTTP_ITEM_PROPERTIES_PASS offered=none valuesLogged=false'
    }

    $readStarted = [DateTimeOffset]::UtcNow.AddSeconds(-1)
    $partial = Read-Items @('Test/Int32', '__opcda_adapter_invalid_item__', 'ValidationAccess/WriteOnly', 'ValidationAccess/Date')
    $readEnded = [DateTimeOffset]::UtcNow.AddSeconds(1)
    Assert-True ($partial.results.Count -eq 4) 'partial Read result count changed'
    $known = $partial.results[0]
    $unknown = $partial.results[1]
    Assert-True ($known.itemId -ceq 'Test/Int32' -and [bool]$known.ok) 'known Read item failed or moved'
    Assert-True ($known.dataType.name -eq 'VT_I4' -and [int]$known.dataType.code -eq 3) 'actual VARTYPE was not VT_I4'
    Assert-True ($known.canonicalDataType.name -eq 'VT_I4' -and [int]$known.canonicalDataType.code -eq 3) 'canonical VARTYPE was not VT_I4'
    Assert-True ([int]$known.quality -eq 192) 'raw source Quality was not OPC_QUALITY_GOOD (0x00C0)'
    Assert-True (([bool]$known.timestampPresent -and $null -ne $known.timestamp) -or
        (-not [bool]$known.timestampPresent -and $null -eq $known.timestamp)) `
        'source timestamp and timestampPresent contradicted each other'
    Assert-True ([int]$known.hresult.value -eq 0 -and $known.hresult.hex -eq '0x00000000') 'successful item HRESULT was not preserved'
    Assert-True ($unknown.itemId -ceq '__opcda_adapter_invalid_item__' -and -not [bool]$unknown.ok) 'invalid ItemID result failed ordering or success semantics'
    Assert-True ([int]$unknown.hresult.value -lt 0 -and $unknown.hresult.hex -eq '0xC0040007') 'invalid ItemID HRESULT was not OPC_E_UNKNOWNITEMID'
    $deniedRead = $partial.results[2]
    Assert-True ($deniedRead.itemId -ceq 'ValidationAccess/WriteOnly' -and -not [bool]$deniedRead.ok -and
        $deniedRead.hresult.hex -eq '0xC0040006' -and $deniedRead.canonicalDataType.name -eq 'VT_I4' -and
        [int]$deniedRead.accessRights.raw -eq 2) 'Read denial lost the registered item metadata or HRESULT'
    Assert-True (-not (Test-JSONProperty $deniedRead 'dataType') -and -not (Test-JSONProperty $deniedRead 'value') -and
        -not (Test-JSONProperty $deniedRead 'quality') -and -not [bool]$deniedRead.timestampPresent -and
        $null -eq $deniedRead.timestamp) 'failed Read exposed undefined sample metadata'
    Write-Host 'HTTP_DA_READ_FAILURE_PASS hresult=0xC0040006 actualTypeAbsent=true canonicalTypePresent=true valuesLogged=false'
    $dateRead = $partial.results[3]
    Assert-True ($dateRead.itemId -ceq 'ValidationAccess/Date' -and -not [bool]$dateRead.ok -and
        $dateRead.errorCode -ceq 'UNSUPPORTED_VARTYPE' -and $dateRead.hresult.hex -ceq '0x00000000' -and
        $dateRead.dataType.name -ceq 'VT_DATE' -and $dateRead.canonicalDataType.name -ceq 'VT_DATE' -and
        -not (Test-JSONProperty $dateRead 'value')) 'undecoded Date did not preserve its DA type and result'
    Assert-True ([int]$dateRead.quality -eq 0xA1C0) 'undecoded Date lost its raw DA Quality'
    Assert-True ([bool]$dateRead.timestampPresent -and $null -ne $dateRead.timestamp -and
        [DateTimeOffset]$dateRead.timestamp -ge $readStarted -and [DateTimeOffset]$dateRead.timestamp -le $readEnded) `
        'undecoded Date lost the source timestamp for the device Read'
    Write-Host 'HTTP_DA_UNDECODED_SAMPLE_PASS type=VT_DATE qualityPreserved=true timestampPreserved=true valuesLogged=false'

    Stop-Adapter $adapter
    $adapter = $null
    Start-Sleep -Milliseconds 500

    $adapter = Start-Adapter -WriteEnabled $true -Label 'write-enabled'
    Write-Host 'Waiting for local-COM connection with Write explicitly enabled'
    $writeStatus = Wait-Connected
    Write-Host 'Write-enabled local-COM connection established'
    Assert-True ([bool]$writeStatus.writeEnabled) 'explicit Write enablement was not reported'

    Test-HTTPArrayRoundTrip
    Test-HTTPSourceArrayBounds

    $floatRead = Read-Items @('Test/Float')
    $float = $floatRead.results[0]
    Assert-True ([bool]$float.ok -and $float.canonicalDataType.name -eq 'VT_R4') 'safe Write item was not readable as VT_R4'
    Assert-True ([int]$float.accessRights.raw -eq 3 -and [bool]$float.accessRights.read -and [bool]$float.accessRights.write) `
        'read/write access rights were not preserved'

    $mismatchBody = ConvertTo-RequestJSON ([ordered]@{
        items = @([ordered]@{
            itemId = 'Test/Float'
            dataType = 'VT_R8'
            valueEncoding = 'json'
            value = $float.value
        })
    })
    $mismatchResponse = Send-AdapterRequest -Method POST -Path '/v1/write' -Body $mismatchBody
    $mismatch = Require-Status -Response $mismatchResponse -Expected 200 -Operation 'type-mismatch Write'
    Assert-True (-not [bool]$mismatch.results[0].ok -and $mismatch.results[0].errorCode -eq 'TYPE_MISMATCH') `
        'strict typed Write did not reject a canonical VARTYPE mismatch'

    $safeWriteBody = ConvertTo-RequestJSON ([ordered]@{
        items = @([ordered]@{
            itemId = 'Test/Float'
            dataType = $float.canonicalDataType.name
            valueEncoding = $float.valueEncoding
            value = $float.value
        })
    })
    $safeWriteResponse = Send-AdapterRequest -Method POST -Path '/v1/write' -Body $safeWriteBody
    $safeWrite = Require-Status -Response $safeWriteResponse -Expected 200 -Operation 'safe typed Write'
    Assert-True ([bool]$safeWrite.results[0].ok -and [int]$safeWrite.results[0].hresult.value -eq 0) `
        'safe typed value Write failed'

    $stringRead = Read-Items @('Test/String')
    $readOnly = $stringRead.results[0]
    Assert-True ([bool]$readOnly.ok -and $readOnly.canonicalDataType.name -eq 'VT_BSTR') 'read-only BSTR item could not be read'
    Assert-True ([int]$readOnly.accessRights.raw -eq 1 -and [bool]$readOnly.accessRights.read -and -not [bool]$readOnly.accessRights.write) `
        'read-only access rights were not preserved'
    $deniedBody = ConvertTo-RequestJSON ([ordered]@{
        items = @([ordered]@{
            itemId = 'Test/String'
            dataType = $readOnly.canonicalDataType.name
            valueEncoding = $readOnly.valueEncoding
            value = $readOnly.value
        })
    })
    $deniedResponse = Send-AdapterRequest -Method POST -Path '/v1/write' -Body $deniedBody
    $denied = Require-Status -Response $deniedResponse -Expected 200 -Operation 'write-denied source item'
    Assert-True (-not [bool]$denied.results[0].ok -and [int]$denied.results[0].hresult.value -lt 0 -and
        $denied.results[0].hresult.hex -eq '0xC0040006') `
        'source did not deny Write to its read-only item'

    $beforeRestart = Wait-Connected
    $oldGeneration = [uint64]$beforeRestart.source.connectionGeneration
    $oldReconnectCount = [uint64]$beforeRestart.runtime.reconnectCount
    Stop-ServerProcesses
    Unregister-Server
    Write-Host 'OPC DA source intentionally unavailable for reconnect validation'

    $outageBody = ConvertTo-RequestJSON ([ordered]@{
        source = 'device'
        items = @([ordered]@{ itemId = 'Test/Int32' })
    })
    $outageResponse = Send-AdapterRequest -Method POST -Path '/v1/read' -Body $outageBody
    $returnedStaleSuccess = $outageResponse.Status -eq 200 -and
        $null -ne $outageResponse.JSON -and
        $outageResponse.JSON.results.Count -gt 0 -and
        [bool]$outageResponse.JSON.results[0].ok
    Assert-True (-not $returnedStaleSuccess) 'Read returned a successful value while the DA server was unavailable'

    # A Write submitted after the source is unavailable must fail immediately
    # and must not be retained for replay after reconnect. The fixture starts
    # Test/Float at 3.14159, so 17.25 is an unambiguous replay marker.
    $outageWriteBody = ConvertTo-RequestJSON ([ordered]@{
        items = @([ordered]@{
            itemId = 'Test/Float'
            dataType = 'VT_R4'
            valueEncoding = 'json'
            value = 17.25
        })
    })
    $outageWriteResponse = Send-AdapterRequest -Method POST -Path '/v1/write' -Body $outageWriteBody
    Assert-True ($outageWriteResponse.Status -ne 200) `
        'Write submitted during a source outage unexpectedly returned an item result'
    Assert-True ($outageWriteResponse.JSON.error.layer -eq 'adapter' -and
        $outageWriteResponse.JSON.error.code -eq 'RUNTIME_UNAVAILABLE') `
        'Write submitted during a source outage did not fail as RUNTIME_UNAVAILABLE'

    $sawDisconnected = $false
    $stateDeadline = [DateTime]::UtcNow.AddSeconds(10)
    do {
        $stateResponse = Send-AdapterRequest -Method GET -Path '/v1/status'
        if ($stateResponse.Status -eq 200 -and $stateResponse.JSON.state -in @('disconnected', 'reconnecting')) {
            $sawDisconnected = $true
            break
        }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $stateDeadline)
    Assert-True $sawDisconnected 'runtime did not expose disconnected/reconnecting state during a real outage'

    Register-Server
    Write-Host 'Waiting for adapter reconnect with a newer connection generation'
    $reconnected = Wait-Connected -MinimumGeneration ($oldGeneration + 1) -TimeoutSeconds 60
    Write-Host 'Adapter reconnected with a newer connection generation'
    Assert-True ([uint64]$reconnected.source.connectionGeneration -gt $oldGeneration) 'connection generation did not advance after reconnect'
    Assert-True ([uint64]$reconnected.runtime.reconnectCount -gt $oldReconnectCount) 'reconnect count did not advance'
    $afterReconnect = Read-Items @('Test/Int32')
    Assert-True ([bool]$afterReconnect.results[0].ok) 'known ItemID did not lazy re-register after reconnect'
    $afterReconnectFloat = Read-Items @('Test/Float')
    Assert-True ([bool]$afterReconnectFloat.results[0].ok -and
        [double]$afterReconnectFloat.results[0].value -ne 17.25) `
        'outage Write marker appeared after reconnect, indicating forbidden replay'

    for ($crashCycle = 1; $crashCycle -le $AdapterCrashCycles; $crashCycle++) {
        Stop-Adapter $adapter
        $adapter = $null
        Start-Sleep -Milliseconds 100
        $adapter = Start-Adapter -WriteEnabled $true -Label "forced-restart-$crashCycle"
        $crashRecovered = Wait-Connected -TimeoutSeconds 60
        Assert-True ([uint64]$crashRecovered.source.connectionGeneration -eq 1) `
            "forced adapter restart $crashCycle retained a prior-process connection generation"
        $crashRead = Read-Items @('Test/Int32')
        Assert-True ([bool]$crashRead.results[0].ok) `
            "forced adapter restart $crashCycle did not recover a known ItemID"
        Assert-True (@(Get-ServerProcesses).Count -eq 1) `
            "forced adapter restart $crashCycle left an unexpected DA server process count"
        Write-Host "Destructive adapter restart $crashCycle/$AdapterCrashCycles recovered generation=1"
    }

    $adapterBefore = Get-ResourceSample $adapter
    for ($failureCycle = 1; $failureCycle -le $FailureCycles; $failureCycle++) {
        $cycleStatus = Wait-Connected
        $cycleGeneration = [uint64]$cycleStatus.source.connectionGeneration
        $cycleReconnectCount = [uint64]$cycleStatus.runtime.reconnectCount
        Unregister-Server
        Write-Host "Stability failure cycle $failureCycle/${FailureCycles}: source unavailable"

        for ($outageAttempt = 0; $outageAttempt -lt 8; $outageAttempt++) {
            $cycleOutage = $null
            try {
                $cycleOutage = Send-AdapterRequest -Method POST -Path '/v1/read' -Body $outageBody
            }
            catch {
                # A bounded transport failure while the source disappears is acceptable.
            }
            if ($null -ne $cycleOutage) {
                $cycleReturnedSuccess = $cycleOutage.Status -eq 200 -and
                    $null -ne $cycleOutage.JSON -and
                    $cycleOutage.JSON.results.Count -gt 0 -and
                    [bool]$cycleOutage.JSON.results[0].ok
                Assert-True (-not $cycleReturnedSuccess) `
                    "failure cycle $failureCycle returned a successful stale value during outage attempt $outageAttempt"
            }
            Start-Sleep -Milliseconds 50
        }

        $cycleSawDisconnected = $false
        $cycleStateDeadline = [DateTime]::UtcNow.AddSeconds(10)
        do {
            $cycleState = Send-AdapterRequest -Method GET -Path '/v1/status'
            if ($cycleState.Status -eq 200 -and $cycleState.JSON.state -in @('disconnected', 'reconnecting')) {
                $cycleSawDisconnected = $true
                break
            }
            Start-Sleep -Milliseconds 100
        } while ([DateTime]::UtcNow -lt $cycleStateDeadline)
        Assert-True $cycleSawDisconnected "failure cycle $failureCycle did not expose unavailable state"

        Register-Server
        $cycleRecovered = Wait-Connected -MinimumGeneration ($cycleGeneration + 1) -TimeoutSeconds 60
        Assert-True ([uint64]$cycleRecovered.runtime.reconnectCount -gt $cycleReconnectCount) `
            "failure cycle $failureCycle did not advance reconnect count"
        $cycleRead = Read-Items @('Test/Int32')
        Assert-True ([bool]$cycleRead.results[0].ok) `
            "failure cycle $failureCycle did not lazy re-register the known ItemID"
        Write-Host "Stability failure cycle $failureCycle/$FailureCycles recovered generation=$($cycleRecovered.source.connectionGeneration)"
    }

    $serverProcesses = @(Get-ServerProcesses)
    Assert-True ($serverProcesses.Count -eq 1) 'expected exactly one activated OPC test server process before soak'
    $serverBefore = Get-ResourceSample $serverProcesses[0]
    if ($null -ne $script:StabilityProbeExecutable) {
        Write-Host 'Starting HTTP stability profile (normal, invalid, anomalous, rapid, concurrent, overload)'
        Invoke-NativeProcess -FilePath $script:StabilityProbeExecutable -ArgumentList @(
            '-base-url', $script:BaseURL,
            '-rapid-requests', '5000',
            '-workers', '16',
            '-requests-per-worker', '200',
            '-overload-requests', '48',
            '-request-slots', '32',
            '-slow-connections', '48',
            '-header-timeout', '5s',
            '-body-timeout', '15s'
        ) -TimeoutSeconds 1200
        Write-Host 'Completed HTTP stability profile'
    }
    Write-Host "Starting bounded Read soak iterations=$SoakIterations"
    for ($iteration = 0; $iteration -lt $SoakIterations; $iteration++) {
        $soakRead = Read-Items @('Test/Int32')
        Assert-True ([bool]$soakRead.results[0].ok) "soak Read failed at iteration $iteration"
    }
    Write-Host "Completed bounded Read soak iterations=$SoakIterations"
    $adapterAfter = Get-ResourceSample $adapter
    $serverAfterProcesses = @(Get-ServerProcesses)
    Assert-True ($serverAfterProcesses.Count -eq 1) 'expected exactly one activated OPC test server process after soak'
    $serverAfter = Get-ResourceSample $serverAfterProcesses[0]

    $adapterHandleDelta = $adapterAfter.Handles - $adapterBefore.Handles
    $adapterPrivateDelta = $adapterAfter.PrivateBytes - $adapterBefore.PrivateBytes
    $serverHandleDelta = $serverAfter.Handles - $serverBefore.Handles
    $serverPrivateDelta = $serverAfter.PrivateBytes - $serverBefore.PrivateBytes
    Assert-True ($adapterAfter.Handles -lt 2048 -and $adapterHandleDelta -lt 128) 'adapter handle growth exceeded the validation bound'
    Assert-True ($adapterAfter.PrivateBytes -lt 536870912 -and $adapterPrivateDelta -lt 67108864) 'adapter private-byte growth exceeded the validation bound'
    Assert-True ($serverAfter.Handles -lt 2048 -and $serverHandleDelta -lt 128) 'test server handle growth exceeded the validation bound'
    Assert-True ($serverAfter.PrivateBytes -lt 536870912 -and $serverPrivateDelta -lt 67108864) 'test server private-byte growth exceeded the validation bound'

    $registrationFixtureFloat = (Read-Items @('Test/Float')).results[0]
    Stop-Adapter $adapter
    $adapter = $null
    Test-HTTPRegistrationLimit -FixtureFloat $registrationFixtureFloat

    # The adapter logs through log/slog's default handler, which writes
    # key=value text, not JSON. Checking only for the JSON shapes would miss a
    # leak in the format the adapter actually uses, so both are checked. The
    # adapter's ten log messages contain no "value" of any kind, so any match
    # here is a leak rather than a false positive.
    #
    # This is evidence from one run on one server. The guarantee itself is
    # structural and is enforced by TestValueHandlingPackagesDoNotLog: the
    # packages that handle values do not log at all.
    $valueLogMatches = @(Get-ChildItem -LiteralPath $script:WorkingDirectory -Filter 'adapter-*.log' -File |
        Select-String -SimpleMatch -Pattern '"value":', '"valueEncoding":', 'value=', 'valueEncoding=')
    Assert-True ($valueLogMatches.Count -eq 0) 'adapter logs contained a process value in JSON or key=value form'

    $stabilityEnabled = $null -ne $script:StabilityProbeExecutable
    $subscribeEnabled = $null -ne $script:SubscribeProbeExecutable
    $opcuaEnabled = $null -ne $script:OPCUAProbeExecutable
    Write-Host "REAL_DA_VALIDATION_PASS arch=$AdapterArch server=$serverPlatform browse=root+nested read=partial write=disabled+typed+denied reconnect=true failureCycles=$FailureCycles destructive=$($Destructive.IsPresent) adapterCrashCycles=$AdapterCrashCycles stability=$stabilityEnabled subscribe=$subscribeEnabled opcua=$opcuaEnabled soakIterations=$SoakIterations"
    Write-Host "READ_METADATA actualType=$($known.dataType.name) canonicalType=$($known.canonicalDataType.name) qualityRaw=$($known.quality) timestampPresent=$($known.timestampPresent) successHRESULT=$($known.hresult.hex) invalidHRESULT=$($unknown.hresult.hex)"
    Write-Host "RESOURCE_DELTAS adapterHandles=$adapterHandleDelta adapterPrivateBytes=$adapterPrivateDelta serverHandles=$serverHandleDelta serverPrivateBytes=$serverPrivateDelta"
}
finally {
    Stop-Adapter $adapter
    Stop-ServerProcesses
    if ($script:ServerRegistered) {
        try {
            Unregister-Server
        }
        catch {
            Write-Warning "test server cleanup failed: $($_.Exception.Message)"
        }
    }
    for ($index = $registeredProxies.Count - 1; $index -ge 0; $index--) {
        try {
            Invoke-NativeProcess -FilePath $regsvr32 -ArgumentList @('/s', '/u', $registeredProxies[$index])
        }
        catch {
            Write-Warning "proxy/stub cleanup failed: $($_.Exception.Message)"
        }
    }
    $script:HTTPClient.Dispose()
}
