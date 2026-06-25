<#
.SYNOPSIS
    SNISID Windows Hardening Script — CIS-inspired baseline for Windows Server / Windows 11 hardened workstations.

.DESCRIPTION
    Adapts the Souveren OS hardening (AppArmor, nftables, SSHD, auditd, sysctl) to Windows equivalents:
      - WDAC / AppLocker policies        (AppArmor/SELinux)
      - Windows Defender Firewall        (block inbound except allowed)
      - Removable storage GPO registry   (USB block)
      - OpenSSH key-only, no admin       (SSHD)
      - Password policy via SecEdit      (PAM pwquality)
      - Advanced audit policy            (auditd)
      - Kernel ASLR / DEP / CFG / LSA    (sysctl)
      - Unnecessary services             (avahi/cups/bluetooth)
      - TLS 1.2/1.3 SCHANNEL            (TLS stack)
      - BitLocker status + enable        (LUKS)
      - Microsoft Defender tuning

    Pipeline mode (-PipelineMode) outputs JSON + SARIF for CI/CD consumption.
    Exit codes: 0 = pass, 1 = warning, 2 = fail.

.PARAMETER PipelineMode
    When specified, output is JSON-only for CI consumption and exit codes are strict.

.PARAMETER PolicyFile
    Path to a custom JSON policy file. Overrides default compliance expectations.

.PARAMETER OutputDir
    Directory for report output (Markdown + JSON). Defaults to "./reports".

.PARAMETER SkipBitLocker
    Skip BitLocker check (useful in CI VMs where TPM is unavailable).

.PARAMETER ComplianceThreshold
    Minimum compliance percentage to pass. Default 90.

.EXAMPLE
    PS> .\scripts\win-hardening.ps1
    Run hardening check interactively with console output.

.EXAMPLE
    PS> .\scripts\win-hardening.ps1 -PipelineMode -SkipBitLocker -ComplianceThreshold 80
    Run in CI mode, skip BitLocker, pass if >= 80% compliant.

.EXAMPLE
    PS> .\scripts\win-hardening.ps1 -OutputDir C:\reports -PolicyFile .\custom-policy.json
    Run with custom policy and write reports to C:\reports.

.LINK
    https://learn.microsoft.com/en-us/windows/security/threat-protection/
    https://www.cisecurity.org/benchmark/microsoft_windows_desktop/
#>

[CmdletBinding()]
param(
    [switch]$PipelineMode,
    [string]$PolicyFile,
    [string]$OutputDir = "./reports",
    [switch]$SkipBitLocker,
    [int]$ComplianceThreshold = 90
)

# ============================================================
# Internal state
# ============================================================
$script:Results = @()
$script:StartTime = Get-Date
$script:AllPassed = $true
$script:AllWarnings = @()

# ============================================================
# Helper functions
# ============================================================
function Write-Log {
    param([string]$Message, [string]$Status = "INFO")
    if (-not $PipelineMode) {
        $color = @{
            PASS    = "Green"
            FAIL    = "Red"
            WARN    = "Yellow"
            INFO    = "Cyan"
            SKIP    = "Gray"
        }
        $c = $color[$Status]
        if (-not $c) { $c = "White" }
        Write-Host ("{0,-6} {1}" -f $Status, $Message) -ForegroundColor $c
    }
}

function Add-Result {
    param(
        [string]$Check,
        [string]$Status,    # PASS FAIL WARN SKIP
        [string]$Detail = "",
        [int]$Score = 0,
        [string]$Remediation = ""
    )
    $script:Results += [PSCustomObject]@{
        Check       = $Check
        Status      = $Status
        Detail      = $Detail
        Score       = $Score
        Remediation = $Remediation
        Timestamp   = (Get-Date -Format "o")
    }
    if ($Status -eq "FAIL") { $script:AllPassed = $false }
    if ($Status -eq "WARN") { $script:AllWarnings += $Check }
}

# ============================================================
# Policy loading
# ============================================================
function Get-HardeningPolicy {
    $defaultPolicy = @{
        minPasswordLength      = 14
        maxPasswordAge         = 60
        minPasswordAge         = 1
        lockoutThreshold       = 5
        lockoutDuration        = 30
        enableFirewall         = $true
        blockUSB               = $true
        sshKeyOnly             = $true
        sshDisableAdmin        = $true
        tlsMinVersion          = "1.2"
        requireDefender        = $true
        requireBitLocker       = (-not $SkipBitLocker)
        requiredServicesOff    = @(
            "XblAuthManager", "XblGameSave", "XboxNetApiSvc",
            "Spooler", "BthServ", "BluetoothUserService",
            "WMPNetworkSvc", "RemoteRegistry"
        )
        auditPolicyCategories  = @(
            "Account Logon", "Account Management",
            "Detailed Tracking", "DS Access",
            "Logon/Logoff", "Object Access",
            "Policy Change", "Privilege Use", "System"
        )
        kernelASLR             = $true
        kernelDEP              = $true
        kernelCFG              = $true
        lsaProtection          = $true
    }

    if ($PolicyFile -and (Test-Path -LiteralPath $PolicyFile)) {
        try {
            $custom = Get-Content -Raw -LiteralPath $PolicyFile | ConvertFrom-Json
            Write-Log "Loaded custom policy from $PolicyFile" -Status INFO
            return $custom
        }
        catch {
            Write-Log "Failed to parse $PolicyFile, using defaults: $_" -Status WARN
        }
    }
    return $defaultPolicy
}

# ============================================================
# 1. Test-Administrator
# ============================================================
function Test-Administrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = [Security.Principal.WindowsPrincipal] $identity
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

# ============================================================
# 2. Individual hardening checks
# ============================================================
function Check-Firewall {
    $status = "PASS"
    $detail = "Firewall enabled and blocking inbound"
    $score = 100
    $remediation = ""
    try {
        $profiles = Get-NetFirewallProfile
        foreach ($p in $profiles) {
            if ($p.Enabled -ne $true -or $p.DefaultInboundAction -ne "Block") {
                $status = "FAIL"
                $detail = "Profile $($p.Name): Enabled=$($p.Enabled), Inbound=$($p.DefaultInboundAction)"
                $score = 0
                $remediation = "Set-NetFirewallProfile -All -Enabled True -DefaultInboundAction Block"
            }
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot query firewall: $_"
        $score = 50
    }
    Add-Result -Check "Windows Defender Firewall" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-USBBlock {
    $status = "PASS"
    $detail = "Removable storage is blocked"
    $score = 100
    $remediation = ""
    try {
        $path = "HKLM:\SYSTEM\CurrentControlSet\Control\StorageDevicePolicies"
        $val = (Get-ItemProperty -Path $path -Name "WriteProtect" -ErrorAction SilentlyContinue).WriteProtect
        if ($val -ne 1) {
            $status = "FAIL"
            $detail = "StorageDevicePolicies\WriteProtect is not set to 1"
            $score = 0
            $remediation = "Set-ItemProperty -Path '$path' -Name WriteProtect -Value 1"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check USB policy: $_"
        $score = 50
    }
    Add-Result -Check "USB Storage Block" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-AppLocker {
    $status = "PASS"
    $detail = "AppLocker policy is enforced"
    $score = 100
    $remediation = ""
    try {
        $policy = Get-AppLockerPolicy -Local -ErrorAction SilentlyContinue
        if (-not $policy) {
            $status = "FAIL"
            $detail = "No AppLocker policy is configured"
            $score = 0
            $remediation = "Set-AppLockerPolicy -Local -PolicyType Enforce -XmlPolicy ..."
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot query AppLocker: $_"
        $score = 50
    }
    Add-Result -Check "AppLocker / WDAC" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-SSH {
    $status = "PASS"
    $detail = "OpenSSH configured with key-only auth, admin login disabled"
    $score = 100
    $remediation = ""
    try {
        $sshdConfig = "$env:ProgramData\ssh\sshd_config"
        if (-not (Test-Path -LiteralPath $sshdConfig)) {
            $status = "FAIL"
            $detail = "OpenSSH is not installed"
            $score = 0
            $remediation = "Add-WindowsCapability -Online -Name OpenSSH.Server~~~~0.0.1.0"
        }
        else {
            $content = Get-Content -LiteralPath $sshdConfig -Raw
            if ($content -notmatch 'PasswordAuthentication\s+no') {
                $status = "FAIL"
                $detail = "PasswordAuthentication is not disabled"
                $score = 0
                $remediation = "Add 'PasswordAuthentication no' to $sshdConfig"
            }
            if ($content -notmatch 'PermitRootLogin\s+no' -and $content -notmatch 'PermitRootLogin\s+prohibit-password') {
                $status = "FAIL"
                $detail = "Admin login is not restricted"
                $score = 0
                $remediation = "Add 'PermitRootLogin no' or 'prohibit-password' to $sshdConfig"
            }
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check SSH: $_"
        $score = 50
    }
    Add-Result -Check "OpenSSH Hardening" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-PasswordPolicy {
    $status = "PASS"
    $detail = "Password policy meets minimum standards"
    $score = 100
    $remediation = ""
    try {
        $policy = net accounts
        $minPwLen = ($policy | Select-String "Minimum password length").ToString() -replace '\D+' , ''
        $maxAge = ($policy | Select-String "Maximum password age").ToString() -replace '\D+' , ''
        $lockoutThreshold = ($policy | Select-String "Lockout threshold").ToString() -replace '\D+' , ''

        $issues = @()
        if ([int]$minPwLen -lt 14) { $issues += "Min password length is $minPwLen (need 14)" }
        if ([int]$maxAge -gt 60) { $issues += "Max password age is $maxAge days (need <= 60)" }
        if ([int]$lockoutThreshold -gt 10 -or [int]$lockoutThreshold -eq 0) { $issues += "Lockout threshold is $lockoutThreshold (need 5-10)" }

        if ($issues.Count -gt 0) {
            $status = "FAIL"
            $detail = "Password policy issues: $($issues -join '; ')"
            $score = 0
            $remediation = "Run: net accounts /MINPWLEN:14 /MAXPWAGE:60 /LOCKOUTHRESHOLD:5 /LOCKOUTDURATION:30"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check password policy: $_"
        $score = 50
    }
    Add-Result -Check "Password Policy" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-AuditPolicy {
    $status = "PASS"
    $detail = "Advanced audit policy is configured for identity events"
    $score = 100
    $remediation = ""
    try {
        $categories = @(
            "Account Logon", "Account Management",
            "Logon/Logoff", "Object Access",
            "Policy Change", "Privilege Use", "System"
        )
        $missing = @()
        $current = auditpol /get /category:* /r | ConvertFrom-Csv
        foreach ($cat in $categories) {
            $row = $current | Where-Object { $_."Subcategory" -eq $cat -or $_."Category" -eq $cat }
            if (-not $row -or ($row."Inclusion Setting" -notmatch "Success" -and $row."Inclusion Setting" -notmatch "Audit")) {
                $missing += $cat
            }
        }
        if ($missing.Count -gt 0) {
            $status = "FAIL"
            $detail = "Audit categories not enabled: $($missing -join ', ')"
            $score = 0
            $remediation = "auditpol /set /category:`"$($missing[0])`" /success:enable /failure:enable"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check audit policy: $_"
        $score = 50
    }
    Add-Result -Check "Audit Policy" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-KernelHardening {
    $status = "PASS"
    $detail = "Kernel protections (ASLR, DEP, CFG, LSA) are active"
    $score = 100
    $remediation = ""
    $issues = @()
    try {
        # ASLR (MoveImages)
        $aslr = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management" -Name "MoveImages" -ErrorAction SilentlyContinue).MoveImages
        if ($aslr -ne 3 -and $aslr -ne 2) { $issues += "ASLR MoveImages is $aslr (need 2 or 3)" }

        # DEP
        $dep = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management" -Name "DisableExceptionChainValidation" -ErrorAction SilentlyContinue).DisableExceptionChainValidation
        if ($dep -ne 1) { $issues += "DEP DECP is $dep (need 1)" }
        $alwaysDep = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management" -Name "AlwaysInstallDEP" -ErrorAction SilentlyContinue).AlwaysInstallDEP
        if ($alwaysDep -ne 1) { $issues += "AlwaysInstallDEP is $alwaysDep (need 1)" }

        # CFG
        $cfg = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management" -Name "EnableCfg" -ErrorAction SilentlyContinue).EnableCfg
        if ($cfg -ne 1) { $issues += "Control Flow Guard is $cfg (need 1)" }

        # LSA Protection
        $lsa = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Control\Lsa" -Name "RunAsPPL" -ErrorAction SilentlyContinue).RunAsPPL
        if ($lsa -ne 1) { $issues += "LSA Protection (RunAsPPL) is $lsa (need 1)" }

        if ($issues.Count -gt 0) {
            $status = "FAIL"
            $detail = "Kernel hardening issues: $($issues -join '; ')"
            $score = 0
            $remediation = "Set registry keys under HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management and HKLM:\SYSTEM\CurrentControlSet\Control\Lsa"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check kernel hardening: $_"
        $score = 50
    }
    Add-Result -Check "Kernel Hardening (ASLR/DEP/CFG/LSA)" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-Services {
    $status = "PASS"
    $detail = "Unnecessary services are disabled"
    $score = 100
    $remediation = ""
    $policy = Get-HardeningPolicy
    $targetServices = $policy.requiredServicesOff
    $stillRunning = @()
    try {
        foreach ($svc in $targetServices) {
            $s = Get-Service -Name $svc -ErrorAction SilentlyContinue
            if ($s -and $s.StartType -ne "Disabled") {
                $stillRunning += $svc
            }
        }
        if ($stillRunning.Count -gt 0) {
            $status = "FAIL"
            $detail = "Services not disabled: $($stillRunning -join ', ')"
            $score = 0
            $remediation = "Set-Service -Name <name> -StartupType Disabled; Stop-Service -Name <name>"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check services: $_"
        $score = 50
    }
    Add-Result -Check "Unnecessary Services" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-TLS {
    $status = "PASS"
    $detail = "TLS 1.2+ configured, legacy protocols disabled"
    $score = 100
    $remediation = ""
    $issues = @()
    try {
        $protocols = @{
            "TLS 1.0" = "HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL\Protocols\TLS 1.0\Server"
            "TLS 1.1" = "HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL\Protocols\TLS 1.1\Server"
        }
        foreach ($proto in $protocols.Keys) {
            $enabled = (Get-ItemProperty -Path $protocols[$proto] -Name "Enabled" -ErrorAction SilentlyContinue).Enabled
            if ($enabled -ne 0) { $issues += "$proto is enabled (should be disabled)" }
        }
        $tls12 = (Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL\Protocols\TLS 1.2\Server" -Name "Enabled" -ErrorAction SilentlyContinue).Enabled
        if ($tls12 -ne 1) { $issues += "TLS 1.2 is not enabled" }

        if ($issues.Count -gt 0) {
            $status = "FAIL"
            $detail = "TLS issues: $($issues -join '; ')"
            $score = 0
            $remediation = "Configure SCHANNEL registry keys to disable TLS 1.0/1.1 and enable 1.2"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check TLS: $_"
        $score = 50
    }
    Add-Result -Check "TLS Hardening (SCHANNEL)" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-BitLocker {
    if ($SkipBitLocker) {
        Add-Result -Check "BitLocker" -Status "SKIP" -Detail "Skipped via -SkipBitLocker" -Score 100
        return
    }
    $status = "PASS"
    $detail = "BitLocker is enabled on system drive"
    $score = 100
    $remediation = ""
    try {
        $bl = Get-BitLockerVolume -MountPoint $env:SystemDrive -ErrorAction SilentlyContinue
        if (-not $bl -or $bl.ProtectionStatus -ne 1) {
            $status = "FAIL"
            $detail = "BitLocker is not protecting $env:SystemDrive"
            $score = 0
            $remediation = "Enable-BitLocker -MountPoint $env:SystemDrive -TpmProtector"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot check BitLocker: $_"
        $score = 50
    }
    Add-Result -Check "BitLocker" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

function Check-Defender {
    $status = "PASS"
    $detail = "Microsoft Defender real-time protection is active"
    $score = 100
    $remediation = ""
    try {
        $mp = Get-MpPreference
        if ($mp.DisableRealtimeMonitoring -eq $true) {
            $status = "FAIL"
            $detail = "Real-time monitoring is disabled"
            $score = 0
            $remediation = "Set-MpPreference -DisableRealtimeMonitoring \$false"
        }
        if ($mp.DisableIOAVProtection -eq $true) {
            $status = "FAIL"
            $detail = "IOAV protection is disabled"
            $score = 0
            $remediation = "Set-MpPreference -DisableIOAVProtection \$false"
        }
    }
    catch {
        $status = "WARN"
        $detail = "Cannot query Defender: $_"
        $score = 50
    }
    Add-Result -Check "Microsoft Defender" -Status $status -Detail $detail -Score $score -Remediation $remediation
}

# ============================================================
# 3. Invoke-HardeningCheck
# ============================================================
function Invoke-HardeningCheck {
    Write-Log "Starting SNISID Windows hardening checks..." -Status INFO
    Write-Log "Compliance threshold: $ComplianceThreshold%" -Status INFO

    Check-Firewall
    Check-USBBlock
    Check-AppLocker
    Check-SSH
    Check-PasswordPolicy
    Check-AuditPolicy
    Check-KernelHardening
    Check-Services
    Check-TLS
    Check-BitLocker
    Check-Defender

    Write-Log "All checks completed." -Status INFO
}

# ============================================================
# 4. Invoke-HardeningRemediate
# ============================================================
function Invoke-HardeningRemediate {
    Write-Log "Applying hardening remediations..." -Status INFO
    $policy = Get-HardeningPolicy

    foreach ($r in $script:Results) {
        if ($r.Status -eq "FAIL" -and $r.Remediation) {
            Write-Log "  Remediating: $($r.Check)" -Status INFO
            try {
                switch -Wildcard ($r.Check) {
                    "Windows Defender Firewall" {
                        Set-NetFirewallProfile -All -Enabled True -DefaultInboundAction Block
                    }
                    "USB Storage Block" {
                        $path = "HKLM:\SYSTEM\CurrentControlSet\Control\StorageDevicePolicies"
                        if (-not (Test-Path $path)) { New-Item -Path $path -Force | Out-Null }
                        Set-ItemProperty -Path $path -Name "WriteProtect" -Value 1 -Type DWord
                    }
                    "OpenSSH Hardening" {
                        $cfg = "$env:ProgramData\ssh\sshd_config"
                        if (-not (Test-Path $cfg)) {
                            Add-WindowsCapability -Online -Name OpenSSH.Server~~~~0.0.1.0
                        }
                        else {
                            (Get-Content $cfg) -replace '^#?PasswordAuthentication.*', 'PasswordAuthentication no' -replace '^#?PermitRootLogin.*', 'PermitRootLogin no' | Set-Content $cfg
                            Restart-Service sshd -ErrorAction SilentlyContinue
                        }
                    }
                    "Password Policy*" {
                        net accounts /MINPWLEN:14 /MAXPWAGE:60 /LOCKOUTHRESHOLD:5 /LOCKOUTDURATION:30
                    }
                    "Audit Policy" {
                        auditpol /set /category:"Account Logon" /success:enable /failure:enable
                        auditpol /set /category:"Account Management" /success:enable /failure:enable
                        auditpol /set /category:"Logon/Logoff" /success:enable /failure:enable
                        auditpol /set /category:"Object Access" /success:enable /failure:enable
                    }
                    "Kernel Hardening*" {
                        $mem = "HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management"
                        Set-ItemProperty -Path $mem -Name "MoveImages" -Value 3 -Type DWord
                        Set-ItemProperty -Path $mem -Name "DisableExceptionChainValidation" -Value 1 -Type DWord
                        Set-ItemProperty -Path $mem -Name "AlwaysInstallDEP" -Value 1 -Type DWord
                        Set-ItemProperty -Path $mem -Name "EnableCfg" -Value 1 -Type DWord
                        Set-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Control\Lsa" -Name "RunAsPPL" -Value 1 -Type DWord
                    }
                    "Unnecessary Services" {
                        foreach ($svc in $policy.requiredServicesOff) {
                            Set-Service -Name $svc -StartupType Disabled -ErrorAction SilentlyContinue
                            Stop-Service -Name $svc -ErrorAction SilentlyContinue -Force
                        }
                    }
                    "TLS Hardening*" {
                        $disabled = @("TLS 1.0", "TLS 1.1")
                        $enabled  = @("TLS 1.2", "TLS 1.3")
                        foreach ($proto in $disabled) {
                            $path = "HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL\Protocols\$proto\Server"
                            if (-not (Test-Path $path)) { New-Item -Path $path -Force | Out-Null }
                            Set-ItemProperty -Path $path -Name "Enabled" -Value 0 -Type DWord
                        }
                        foreach ($proto in $enabled) {
                            $path = "HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL\Protocols\$proto\Server"
                            if (-not (Test-Path $path)) { New-Item -Path $path -Force | Out-Null }
                            Set-ItemProperty -Path $path -Name "Enabled" -Value 1 -Type DWord
                        }
                    }
                    "BitLocker" {
                        Enable-BitLocker -MountPoint $env:SystemDrive -TpmProtector -SkipHardwareTest
                    }
                    "Microsoft Defender" {
                        Set-MpPreference -DisableRealtimeMonitoring $false
                        Set-MpPreference -DisableIOAVProtection $false
                        Set-MpPreference -SubmitSamplesConsent 1
                        Set-MpPreference -MAPSReporting 2
                    }
                }
                Write-Log "    OK" -Status PASS
            }
            catch {
                Write-Log "    Failed: $_" -Status FAIL
            }
        }
    }
    Write-Log "Remediation complete." -Status INFO
}

# ============================================================
# 5. Out-HardeningReport
# ============================================================
function Out-HardeningReport {
    param([string]$Dir)
    if (-not (Test-Path -LiteralPath $Dir)) { New-Item -ItemType Directory -Path $Dir -Force | Out-Null }

    $total = $script:Results.Count
    $pass = ($script:Results | Where-Object { $_.Status -eq "PASS" }).Count
    $fail = ($script:Results | Where-Object { $_.Status -eq "FAIL" }).Count
    $warn = ($script:Results | Where-Object { $_.Status -eq "WARN" }).Count
    $skip = ($script:Results | Where-Object { $_.Status -eq "SKIP" }).Count
    $compliance = if ($total -gt 0) { [math]::Round(($pass / ($total - $skip)) * 100, 1) } else { 100 }
    $duration = (Get-Date) - $script:StartTime

    # JSON report
    $jsonReport = @{
        metadata = @{
            tool      = "SNISID Win-Hardening"
            version   = "1.0.0"
            timestamp = (Get-Date -Format "o")
            duration  = "$($duration.TotalSeconds)s"
        }
        summary = @{
            total      = $total
            passed     = $pass
            failed     = $fail
            warnings   = $warn
            skipped    = $skip
            compliance = $compliance
            threshold  = $ComplianceThreshold
            status     = if ($compliance -ge $ComplianceThreshold) { "PASS" } else { "FAIL" }
        }
        results = $script:Results
    }
    $jsonPath = Join-Path -Path $Dir -ChildPath "win-hardening-report.json"
    $jsonReport | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $jsonPath
    Write-Log "JSON report written to $jsonPath" -Status INFO

    # Markdown report
    $mdBody = @"
# SNISID Windows Hardening Report

**Date:** $(Get-Date -Format "yyyy-MM-dd HH:mm:ss")
**Compliance:** $compliance% (threshold: $ComplianceThreshold%)

## Summary

| Metric | Value |
|--------|-------|
| Total Checks | $total |
| Passed | $pass |
| Failed | $fail |
| Warnings | $warn |
| Skipped | $skip |
| **Compliance** | **$compliance%** |
| **Status** | **$(if ($compliance -ge $ComplianceThreshold) { 'PASS' } else { 'FAIL' })** |

## Results

| Check | Status | Detail |
|------|--------|--------|
"@
    foreach ($r in $script:Results) {
        $mdBody += "`n| $($r.Check) | $($r.Status) | $($r.Detail) |"
    }

    $mdBody += @"

## Remediation (for failed checks)

| Check | Remediation |
|------|------------|
"@
    foreach ($r in $script:Results | Where-Object { $_.Status -eq "FAIL" }) {
        $mdBody += "`n| $($r.Check) | $($r.Remediation) |"
    }

    $mdPath = Join-Path -Path $Dir -ChildPath "win-hardening-report.md"
    $mdBody | Set-Content -LiteralPath $mdPath
    Write-Log "Markdown report written to $mdPath" -Status INFO

    # SARIF output (pipeline mode)
    if ($PipelineMode) {
        $sarif = @{
            version = "2.1.0"
            runs = @(
                @{
                    tool = @{
                        driver = @{
                            name    = "SNISID Win-Hardening"
                            version = "1.0.0"
                            informationUri = "https://github.com/snisid/win-hardening"
                        }
                    }
                    results = foreach ($r in $script:Results | Where-Object { $_.Status -eq "FAIL" }) {
                        @{
                            ruleId = $r.Check
                            level = "error"
                            message = @{ text = $r.Detail }
                            locations = @(
                                @{
                                    physicalLocation = @{
                                        artifactLocation = @{ uri = "file:///C:/Windows/System32" }
                                    }
                                }
                            )
                            properties = @{
                                remediation = $r.Remediation
                                severity = "high"
                            }
                        }
                    }
                    invocations = @(
                        @{
                            executionSuccessful = ($compliance -ge $ComplianceThreshold)
                            startTimeUtc = $script:StartTime.ToString("o")
                            endTimeUtc = (Get-Date).ToString("o")
                        }
                    )
                }
            )
        }
        $sarifPath = Join-Path -Path $Dir -ChildPath "win-hardening-results.sarif"
        $sarif | ConvertTo-Json -Depth 10 | Set-Content -LiteralPath $sarifPath
        Write-Log "SARIF output written to $sarifPath" -Status INFO
    }

    return $compliance
}

# ============================================================
# 6. Pipeline output
# ============================================================
function Out-PipelineResult {
    param([double]$Compliance)
    $pass = ($script:Results | Where-Object { $_.Status -eq "PASS" }).Count
    $fail = ($script:Results | Where-Object { $_.Status -eq "FAIL" }).Count
    $warn = ($script:Results | Where-Object { $_.Status -eq "WARN" }).Count

    $output = @{
        status     = if ($Compliance -ge $ComplianceThreshold) { "pass" } elseif ($Compliance -ge ($ComplianceThreshold - 20)) { "warning" } else { "fail" }
        summary    = @{
            total      = $script:Results.Count
            passed     = $pass
            failed     = $fail
            warnings   = $warn
            compliance = $Compliance
            threshold  = $ComplianceThreshold
        }
        results    = $script:Results
        repository = @{
            url  = "https://github.com/snisid/platform"
            type = "git"
        }
    }
    $output | ConvertTo-Json -Depth 5 | Write-Host
}

# ============================================================
# Main
# ============================================================
function Main {
    if (-not (Test-Administrator)) {
        $msg = "This script must be run as Administrator."
        if ($PipelineMode) {
            $err = @{ status = "fail"; error = $msg } | ConvertTo-Json
            Write-Host $err
            exit 2
        }
        else {
            Write-Host "ERROR: $msg" -ForegroundColor Red
            exit 2
        }
    }

    Invoke-HardeningCheck

    if ($PipelineMode) {
        # Check-only mode — do not remediate, just report
        $compliance = Out-HardeningReport -Dir $OutputDir
        Out-PipelineResult -Compliance $compliance

        if ($compliance -ge $ComplianceThreshold) {
            exit 0
        }
        elseif ($compliance -ge ($ComplianceThreshold - 20)) {
            exit 1
        }
        else {
            exit 2
        }
    }
    else {
        $compliance = Out-HardeningReport -Dir $OutputDir
        Write-Host "`nCompliance: $compliance% (threshold: $ComplianceThreshold%)" -ForegroundColor $(if ($compliance -ge $ComplianceThreshold) { "Green" } else { "Red" })
        $remediate = Read-Host "Apply remediations for failed checks? (y/N)"
        if ($remediate -eq "y" -or $remediate -eq "Y") {
            # Re-run check first to get fresh results after this check pass
            $script:Results = @()
            Invoke-HardeningCheck
            Invoke-HardeningRemediate
            # Re-run check to confirm fixes
            $script:Results = @()
            Write-Log "Re-running checks after remediation..." -Status INFO
            Invoke-HardeningCheck
            $compliance = Out-HardeningReport -Dir $OutputDir
            Write-Host "`nFinal compliance: $compliance%" -ForegroundColor $(if ($compliance -ge $ComplianceThreshold) { "Green" } else { "Red" })
        }
        if ($compliance -ge $ComplianceThreshold) { exit 0 } else { exit 1 }
    }
}

Main
