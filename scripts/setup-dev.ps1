param(
    [switch]$NoDocker
)

Write-Host "=== SNISID Dev Environment Setup ===" -ForegroundColor Cyan

# 1. Check Docker
$dockerOk = $false
try { docker ps 2>&1 | Out-Null; $dockerOk = $true } catch {}

if (-not $dockerOk -and -not $NoDocker) {
    Write-Host "[!] Docker Desktop n'est pas en cours d'exécution." -ForegroundColor Yellow
    Write-Host "    Tentative de démarrage..."
    Start-Process "C:\Program Files\Docker\Docker\Docker Desktop.exe"
    Start-Sleep -Seconds 30
    try { docker ps 2>&1 | Out-Null; $dockerOk = $true } catch {}
}

if ($dockerOk) {
    Write-Host "[1/3] Docker OK, démarrage des services..." -ForegroundColor Green
    Set-Location $PSScriptRoot\..
    docker compose up -d --build
    Write-Host "[2/3] Services démarrés. Attente de la base de données..." -ForegroundColor Green
    Start-Sleep -Seconds 10
    docker compose exec -T postgres pg_isready -U snisid 2>$null
    Write-Host "[3/3] Exécution des migrations Alembic..." -ForegroundColor Green
    docker compose exec -T backend alembic upgrade head 2>$null
    Write-Host "[OK] Environnement prêt !" -ForegroundColor Cyan
    Write-Host "     Backend: http://localhost:8000"
    Write-Host "     Frontend: http://localhost:3000"
    Write-Host "     Keycloak: http://localhost:8080 (admin/admin)"
} else {
    Write-Host "[!] Docker Desktop indisponible sur cette machine." -ForegroundColor Red
    Write-Host "    Ressources insuffisantes (RAM: $( [math]::Round((Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory/1024) ) MB libre)."
    Write-Host ""
    Write-Host "Solutions :" -ForegroundColor Yellow
    Write-Host "  1. Lancer Docker Desktop manuellement"
    Write-Host "  2. Exécuter sur une machine avec >4GB RAM"
    Write-Host "  3. Utiliser GitHub Actions CI (ubuntu-latest)"
    Write-Host ""
    Write-Host "Pour build CI: git push origin main"
}
