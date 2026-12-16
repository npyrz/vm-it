# Installs vmit on a spare Windows 10 or 11 machine, or updates it.
# Run it in a terminal opened with "Run as administrator":
#
#   irm https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/install.ps1 | iex
#
# $env:VMIT_VERSION = 'v0.1.0' picks a version; $env:VMIT_ARGS = '--lan' is
# passed on to `vmit install`.
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue' # the progress bar makes downloads crawl
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor 3072 # TLS 1.2

  $me = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
  if (-not $me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Host 'vmit: setting it up to start at boot needs an administrator. Right-click Terminal, choose "Run as administrator", and run this again.' -ForegroundColor Yellow
    return
  }

  $arch = switch ($env:PROCESSOR_ARCHITECTURE) { 'ARM64' { 'arm64' } 'x86' { if ($env:PROCESSOR_ARCHITEW6432) { 'amd64' } else { '386' } } default { 'amd64' } }
  $file = "vmit-windows-$arch.exe"
  $from = 'https://github.com/npyrz/vm-it/releases/latest/download'
  if ($env:VMIT_VERSION) { $from = "https://github.com/npyrz/vm-it/releases/download/$env:VMIT_VERSION" }
  $dir = Join-Path ([IO.Path]::GetTempPath()) ('vmit-' + [Guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory $dir | Out-Null
  try {
    Write-Host "Downloading $file"
    $exe = Join-Path $dir 'vmit.exe'
    Invoke-WebRequest "$from/$file" -OutFile $exe -UseBasicParsing
    Invoke-WebRequest "$from/SHA256SUMS" -OutFile "$dir\sums" -UseBasicParsing
    $line = Get-Content "$dir\sums" | Where-Object { ($_ -split '[ *]+')[1] -eq $file }
    if (-not $line -or ($line -split '[ *]+')[0] -ne (Get-FileHash $exe -Algorithm SHA256).Hash) {
      throw "The download doesn't match its checksum, so it wasn't installed. Try again."
    }
    $more = @(); if ($env:VMIT_ARGS) { $more = $env:VMIT_ARGS -split ' ' }
    $ErrorActionPreference = 'Continue' # vmit reports its own problems
    try { & $exe install @more } catch [Management.Automation.ApplicationFailedException] {
      throw "Windows wouldn't start vmit: $($_.Exception.InnerException.Message) What you can do: https://github.com/npyrz/vm-it/blob/main/docs/install.md#windows-wont-let-it-run"
    }
  } finally {
    Remove-Item -Recurse -Force $dir -ErrorAction SilentlyContinue
  }
}
