# Puts the vmit desktop app on the computer you use, with a Start menu entry.
# No administrator needed. Run it again to update.
#
#   irm https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/desktop.ps1 | iex
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor 3072

  $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
  $file = "vmit-desktop-windows-$arch.exe"
  $from = 'https://github.com/npyrz/vm-it/releases/latest/download'
  if ($env:VMIT_VERSION) { $from = "https://github.com/npyrz/vm-it/releases/download/$env:VMIT_VERSION" }
  $dir = Join-Path $env:LOCALAPPDATA 'Programs\vmit'
  New-Item -ItemType Directory -Force $dir | Out-Null
  $new = Join-Path $dir 'vmit-desktop.new'
  $exe = Join-Path $dir 'vmit-desktop.exe'
  try {
    Write-Host "Downloading $file"
    Invoke-WebRequest "$from/$file" -OutFile $new -UseBasicParsing
    $sums = (New-Object Net.WebClient).DownloadString("$from/SHA256SUMS") -split "`n"
    $line = $sums | Where-Object { ($_.Trim() -split '[ *]+')[1] -eq $file }
    if (-not $line -or ($line.Trim() -split '[ *]+')[0] -ne (Get-FileHash $new -Algorithm SHA256).Hash) {
      throw "The download doesn't match its checksum, so it wasn't installed. Try again."
    }
    try { Move-Item -Force $new $exe } catch { throw 'Close the vmit app first, then run this again.' }
  } finally {
    Remove-Item -Force $new -ErrorAction SilentlyContinue
  }
  $link = (New-Object -ComObject WScript.Shell).CreateShortcut((Join-Path ([Environment]::GetFolderPath('Programs')) 'vmit.lnk'))
  $link.TargetPath = $exe
  $link.WorkingDirectory = $dir
  $link.Description = 'Your spare machines, in one place'
  $link.Save()
  Write-Host 'Done. Look for vmit in the Start menu.'
  $ci = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\CI\Policy' -ErrorAction SilentlyContinue
  if ($ci.VerifiedAndReputablePolicyState -eq 1) {
    Write-Host 'Smart App Control is on here, so Windows may refuse to open it: https://github.com/npyrz/vm-it/blob/main/docs/install.md#windows-wont-let-it-run' -ForegroundColor Yellow
  }
}
