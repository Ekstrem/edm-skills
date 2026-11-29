#!/usr/bin/env pwsh
# Запуск тестов без testhost (обход S6). Примеры:
#   powershell -ExecutionPolicy Bypass -File scripts/run-tests.ps1
#   powershell -ExecutionPolicy Bypass -File scripts/run-tests.ps1 -Project src/My.Domain.Tests
#   powershell -ExecutionPolicy Bypass -File scripts/run-tests.ps1 -NoBuild -Configuration Debug
#
# Работает и в Windows PowerShell 5.1, и в PowerShell 7. Файл сохранён с BOM:
# без BOM PowerShell 5.1 читает кириллицу как ANSI и скрипт не парсится.
param(
    [string]$Project,
    [string]$Configuration = 'Release',
    [switch]$NoBuild
)
$ErrorActionPreference = 'Stop'

# КОРЕНЬ ПОИСКА — каталог репозитория, а не текущий каталог.
# Скрипт лежит в <репозиторий>/scripts/, поэтому корень на уровень выше.
# Никогда не искать от $PWD: если скрипт запущен из родительской папки с чужими проектами,
# рекурсивный поиск соберёт и перезапишет их bin/obj.
$repoRoot = Split-Path -Parent $PSScriptRoot

# Флаги для песочницы: одна параллельная сборка, иначе «paging file too small».
$buildFlags = @('-m:1', '-p:BuildInParallel=false', '-p:UseSharedCompilation=false', '-nologo')

$projects = if ($Project) {
    # Явный путь: относительный считается от корня репозитория.
    $explicit = if ([System.IO.Path]::IsPathRooted($Project)) { $Project } else { Join-Path $repoRoot $Project }
    if (-not (Test-Path -LiteralPath $explicit)) { throw "Проект не найден: $explicit" }
    @(Get-Item -LiteralPath $explicit)
} else {
    Get-ChildItem -LiteralPath $repoRoot -Recurse -Filter *.csproj |
        Where-Object { $_.Name -like '*.Tests.csproj' -or $_.Name -like '*IntegrationTests.csproj' } |
        Where-Object { $_.FullName -notmatch '[\\/](bin|obj)[\\/]' } |
        Sort-Object FullName
}

if (-not $projects) { throw "Тестовые проекты не найдены в $repoRoot" }

Write-Host "Корень: $repoRoot" -ForegroundColor DarkGray
Write-Host "Проектов: $($projects.Count)" -ForegroundColor DarkGray

$failed = @()
foreach ($p in $projects) {
    Write-Host "`n=== $($p.BaseName)" -ForegroundColor Cyan

    if (-not $NoBuild) {
        # Собираем ОДИН проект, а не всё решение: после локальной правки это в разы быстрее.
        & dotnet build $p.FullName -c $Configuration @buildFlags
        if ($LASTEXITCODE -ne 0) { $failed += $p.BaseName; continue }
    }

    & dotnet run --project $p.FullName -c $Configuration --no-build
    if ($LASTEXITCODE -ne 0) { $failed += $p.BaseName }
}

Write-Host "`n=== ИТОГ" -ForegroundColor Cyan
if ($failed.Count) {
    Write-Host ("FAILED: " + ($failed -join ', ')) -ForegroundColor Red
    exit 1
}
Write-Host "PASSED: $($projects.Count) project(s)" -ForegroundColor Green
