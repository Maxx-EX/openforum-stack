#Requires -Version 5.1
<#
.SYNOPSIS
  OpenForum installer for Windows (Docker Desktop / WSL2 backend).

.DESCRIPTION
  Prepares an install directory, generates .env with random secrets, then runs
  `docker compose up -d --build` with the chosen edition overlay. There is no
  native Windows client — the site is served over HTTP and installed as a PWA.

.PARAMETER Edition
  lite | standard | pro | full | enterprise | custom

.PARAMETER Dir
  Install directory. Defaults to .\openforum

.PARAMETER Domain
  Public hostname, used to build SITE_URL.

.PARAMETER Port
  Host port mapped to the API (default 8080).

.EXAMPLE
  .\install.ps1 -Edition standard -Domain forum.example.com
#>
[CmdletBinding()]
param(
  [ValidateSet('lite', 'standard', 'pro', 'full', 'enterprise', 'custom')]
  [string]$Edition = 'standard',
  [string]$Dir = (Join-Path (Get-Location) 'openforum'),
  [string]$Domain = 'localhost',
  [int]$Port = 8080,
  [switch]$DryRun,
  [switch]$SkipDockerCheck,
  [switch]$Yes
)

$ErrorActionPreference = 'Stop'
$Version = '1.0.0'
$root = Split-Path -Parent $PSScriptRoot

function Write-Step($text) { Write-Host "`n> $text" -ForegroundColor Cyan }
function Write-Ok($text) { Write-Host "  [ok] $text" -ForegroundColor Green }
function Write-Warn($text) { Write-Host "  [!] $text" -ForegroundColor Yellow }
function Fail($text) { Write-Host "  [x] $text" -ForegroundColor Red; exit 1 }

function New-Secret {
  $bytes = New-Object byte[] 36
  [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
  ([Convert]::ToBase64String($bytes) -replace '[^A-Za-z0-9]', '').Substring(0, 40)
}

Write-Host "OpenForum installer $Version" -ForegroundColor White

Write-Step 'Checking the host'
if (-not $SkipDockerCheck) {
  if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    Fail 'docker is required (install Docker Desktop, or pass -SkipDockerCheck)'
  }
  docker info *> $null
  if ($LASTEXITCODE -ne 0) { Fail 'Docker Desktop is installed but not running' }
  docker compose version *> $null
  if ($LASTEXITCODE -ne 0) { Fail 'docker compose v2 is required' }
  Write-Ok "docker $(docker version --format '{{.Server.Version}}')"
} else {
  Write-Warn 'docker checks skipped'
}

$siteUrl = if ($Domain -eq 'localhost') { "http://localhost:$Port" } else { "https://$Domain" }

Write-Step 'Plan'
@"
  directory : $Dir
  edition   : $Edition
  site      : $siteUrl
  port      : $Port -> 8080
"@ | Write-Host

if ($DryRun) { Write-Warn 'dry run - nothing changed'; exit 0 }
if (-not $Yes) {
  $answer = Read-Host '  Proceed? [Y/n]'
  if ($answer -and $answer -notmatch '^[Yy]') { Write-Host 'cancelled'; exit 1 }
}

Write-Step "Preparing $Dir"
New-Item -ItemType Directory -Force -Path $Dir | Out-Null
foreach ($item in @('backend-go', 'backend-python', 'deploy', 'editions', 'docs', 'frontend', 'installer')) {
  $src = Join-Path $root $item
  if (Test-Path $src) {
    Copy-Item -Recurse -Force (Join-Path $src '*') (New-Item -ItemType Directory -Force -Path (Join-Path $Dir $item))
  }
}
Get-ChildItem $root -File | Where-Object { $_.Name -in @('Makefile', 'README.md') } |
  ForEach-Object { Copy-Item $_.FullName -Destination $Dir -Force }
Write-Ok 'project files copied'

Write-Step 'Writing .env'
$envFile = Join-Path $Dir '.env'
if (Test-Path $envFile) {
  Write-Ok '.env already exists - keeping current secrets'
} else {
  $template = Get-Content (Join-Path $Dir 'deploy\.env.example') -Raw
  $storage = if ($Edition -in @('pro', 'full', 'enterprise')) { 's3' } else { 'local' }
  $video = if ($Edition -in @('lite', 'standard')) { 'false' } else { 'true' }
  $template = $template.
    Replace('SITE_URL=https://forum.example.com', "SITE_URL=$siteUrl").
    Replace('HTTP_PORT=8080', "HTTP_PORT=$Port").
    Replace('POSTGRES_PASSWORD=change-me-postgres', "POSTGRES_PASSWORD=$(New-Secret)").
    Replace('OF_SECURITY_SECRET=change-me-please-use-a-long-random-string', "OF_SECURITY_SECRET=$(New-Secret)").
    Replace('OF_AI_API_KEY=change-me-ai-key', "OF_AI_API_KEY=$(New-Secret)").
    Replace('MINIO_ROOT_PASSWORD=change-me-minio', "MINIO_ROOT_PASSWORD=$(New-Secret)").
    Replace('STORAGE_DRIVER=local', "STORAGE_DRIVER=$storage").
    Replace('OF_VIDEO_ENABLED=false', "OF_VIDEO_ENABLED=$video")
  Set-Content -Path $envFile -Value $template -Encoding UTF8 -NoNewline
  Write-Ok 'generated secrets in .env'
}

Write-Step 'Building and starting containers (first run compiles Go and the PWA)'
Push-Location $Dir
try {
  docker compose -f deploy/compose/base.yml -f "deploy/compose/$Edition.yml" --profile $Edition --env-file .env up -d --build
  if ($LASTEXITCODE -ne 0) { Fail 'compose failed - see the output above' }

  Write-Step 'Waiting for the API'
  $healthy = $false
  for ($i = 0; $i -lt 90; $i++) {
    try {
      Invoke-RestMethod -Uri "http://127.0.0.1:$Port/api/v1/healthz" -TimeoutSec 3 | Out-Null
      $healthy = $true
      break
    } catch { Start-Sleep -Seconds 2 }
  }
  if ($healthy) { Write-Ok 'API is healthy' } else { Write-Warn 'API did not answer in time - check: docker compose logs api' }
} finally {
  Pop-Location
}

Write-Host @"

OpenForum is installed.

  1. Open $siteUrl/install and finish the wizard.
  2. Log in at $siteUrl/login.
  3. In Edge/Chrome choose "Install this site as an app" for the desktop/PWA
     experience - there is no native Windows client.

  Backups : .\installer\backup.sh from WSL, or pg_dump against the container
  Secrets : $envFile - back it up, never commit it.
"@ -ForegroundColor Green
