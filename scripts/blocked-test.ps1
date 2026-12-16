# Checks what `vmit install` does when Windows refuses to run vmit in the
# background, the way Smart App Control does. It adds a code integrity policy
# to the machine, so only run it on one that gets thrown away (CI does).
#
#   .\scripts\blocked-test.ps1 -Exe bin\vmit.exe -Newer bin\newer.exe
#Requires -PSEdition Desktop -RunAsAdministrator
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$Newer)
$ErrorActionPreference = 'Stop'
if (-not $env:CI) { throw 'This changes what the machine is allowed to run. It is only for CI.' }

$Exe = (Resolve-Path $Exe).Path
$Newer = (Resolve-Path $Newer).Path
$installed = "$env:LOCALAPPDATA\Programs\vmit\vmit.exe"
$data = "$env:LOCALAPPDATA\vmit"
$work = New-Item -ItemType Directory (Join-Path $env:RUNNER_TEMP 'blocked')

function Check($ok, $what) { if (-not $ok) { throw "FAILED: $what" }; Write-Host "ok: $what" }
function Test-Task { $null -ne (Get-ScheduledTask -TaskName vmit -ErrorAction SilentlyContinue) }
function Test-Rule { $null -ne (Get-NetFirewallRule -DisplayName vmit -ErrorAction SilentlyContinue) }
function Test-Up { try { $null = Invoke-RestMethod http://127.0.0.1:8420/api/hello -TimeoutSec 2; $true } catch { $false } }
function Install-Vmit([string]$With = $Exe) {
  $script:said = (cmd /c "`"$With`" install --private 2>&1") -join "`n"
  $script:code = $LASTEXITCODE
  Write-Host $said
}

# Everything may run, except vmit from where the background copy lives.
function Set-Block([string]$Deny) {
  $xml = "$work\policy.xml"
  Copy-Item C:\Windows\schemas\CodeIntegrity\ExamplePolicies\AllowAll.xml $xml -Force
  Set-CIPolicyIdInfo -FilePath $xml -ResetPolicyID -PolicyName 'vmit test' | Out-Null
  $rules = New-CIPolicyRule -FilePathRule $Deny -Deny
  Merge-CIPolicy -OutputFilePath $xml -PolicyPaths $xml -Rules $rules | Out-Null
  Set-RuleOption -FilePath $xml -Option 3 -Delete # 3 is "only watch"
  Set-RuleOption -FilePath $xml -Option 16        # applies without a restart
  Set-RuleOption -FilePath $xml -Option 18        # rules by path work in folders people can write to
  $script:policy = ([xml](Get-Content $xml)).SiPolicy.PolicyID
  ConvertFrom-CIPolicy $xml "$work\$policy.cip" | Out-Null
  CiTool.exe --update-policy "$work\$policy.cip" -json
  Start-Sleep 3
}

Set-Block $installed
try {
  Install-Vmit
  Check ($code -ne 0) 'a blocked install fails'
  Check ($said -match "won't let vmit run" -and $said -match '#windows-wont-let-it-run') 'it says why, and where to read more'
  Check (-not (Test-Task)) 'no task is left trying again'
  Check (-not (Test-Rule)) 'no firewall rule is left'
  Check (-not (Test-Path $installed)) 'the program is gone'
  Check (Test-Path "$data\config.json") 'the settings are kept'
} finally {
  CiTool.exe --remove-policy $policy -json
}
Start-Sleep 3

Install-Vmit
Check ($code -eq 0 -and (Test-Up)) 'it installs once Windows allows it'
Check (-not (Test-Path "$installed.old")) 'nothing spare is left behind'

# An update that gets blocked. The policy can't tell the two versions apart, so
# a job lifts it once Windows has refused the new one.
Set-Block $installed
$lift = Start-Job -ArgumentList $policy {
  param($policy)
  while ((Get-ScheduledTaskInfo vmit).LastTaskResult -ne 2147946951) { Start-Sleep -Milliseconds 500 } # 0x800711C7
  CiTool.exe --remove-policy $policy -json
}
Install-Vmit $Newer
$lift | Receive-Job -Wait -AutoRemoveJob
Check ($code -ne 0 -and $said -match 'the one you had is back') 'a blocked update says the version before is back'
Check ((Get-FileHash $installed).Hash -eq (Get-FileHash $Exe).Hash) 'it really is the version before'
Check (Test-Up) 'and it is running'
Check (-not (Test-Path "$installed.old")) 'nothing spare is left behind'
& $Exe uninstall
