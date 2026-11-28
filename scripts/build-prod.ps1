[CmdletBinding()]
param(
    [ValidatePattern('^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?$')]
    [string]$Registry = 'registry.cn-shanghai.aliyuncs.com',
    [ValidatePattern('^[a-z0-9]+(?:[._-][a-z0-9]+)*(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)*$')]
    [string]$Namespace = 'zhike',
    [ValidateSet('linux/amd64', 'linux/arm64')]
    [string]$Platform = 'linux/amd64',
    [string]$RegistryUsername = $env:DOCKER_REGISTRY_USERNAME,
    [string]$GoProxy = 'https://goproxy.cn,direct',
    [switch]$SkipLogin,
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
# 批处理显式按 UTF-8 加载本脚本，兼容 Windows PowerShell 5.1。
$repoRoot = if ($PSScriptRoot) {
    [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
} else {
    [System.IO.Path]::GetFullPath($env:BEEFTV_BUILD_ROOT)
}

function Invoke-Docker {
    param([string[]]$Arguments)
    # 展示命令只用于审阅；执行始终传递参数数组，不拼接执行字符串。
    $display = ($Arguments | ForEach-Object {
        if ($_ -match '\s') { '"' + $_ + '"' } else { $_ }
    }) -join ' '
    Write-Host "[命令] docker $display"
    if ($DryRun) { return }
    & docker @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "Docker $($Arguments[0]) 失败，退出码 $LASTEXITCODE。后续步骤已停止。"
    }
}

Push-Location -LiteralPath $repoRoot
try {
    $versionFile = Join-Path $repoRoot 'VERSION'
    if (-not (Test-Path -LiteralPath $versionFile -PathType Leaf)) { throw '项目根目录缺少 VERSION 文件。' }
    $version = [System.IO.File]::ReadAllText($versionFile, [System.Text.Encoding]::UTF8).Trim()
    if ($version -notmatch '\A[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}\z') {
        throw 'VERSION 必须是单行合法 Docker 标签（最多 128 字符，仅字母、数字、下划线、点和连字符）。'
    }
    foreach ($file in @('Dockerfile', 'backend/Dockerfile', 'docker-compose.prod.yml')) {
        if (-not (Test-Path -LiteralPath (Join-Path $repoRoot $file) -PathType Leaf)) { throw "缺少文件：$file" }
    }

    $backendImage = "${Registry}/${Namespace}/cg-beeftv-backend:${version}"
    $webImage = "${Registry}/${Namespace}/cg-beeftv-web:${version}"
    Write-Host "[信息] 版本：$version；目标架构：$Platform"
    Write-Host "[信息] 后端：$backendImage"
    Write-Host "[信息] 前端：$webImage"
    if ($DryRun) {
        Write-Host '[预览] 仅展示命令，不登录、不构建、不推送。'
    } else {
        if (-not (Get-Command docker -ErrorAction SilentlyContinue)) { throw '未找到 Docker，请安装并启动 Docker Desktop（Linux 容器模式）。' }
        $dockerOS = & docker info --format '{{.OSType}}'
        if ($LASTEXITCODE -ne 0) { throw '无法连接 Docker 引擎，请先启动 Docker。' }
        if ("$dockerOS".Trim() -ne 'linux') { throw '必须使用 Linux 容器模式。' }
    }

    if (-not $SkipLogin) {
        Write-Host '[信息] 登录镜像仓库；密码由 Docker 交互读取，不写入脚本。'
        $loginArgs = @('login', $Registry)
        if ($RegistryUsername) { $loginArgs += @('--username', $RegistryUsername) }
        Invoke-Docker -Arguments $loginArgs
    }

    # 两个镜像均构建成功后才推送，避免构建失败发布不完整版本。
    Invoke-Docker -Arguments @('build', '--platform', $Platform, '--force-rm', '--build-arg', "BUILD_VERSION=$version", '--build-arg', "GOPROXY=$GoProxy", '-f', 'backend/Dockerfile', '-t', $backendImage, '.')
    Invoke-Docker -Arguments @('build', '--platform', $Platform, '--force-rm', '--build-arg', "BUILD_VERSION=$version", '-f', 'Dockerfile', '-t', $webImage, '.')
    Invoke-Docker -Arguments @('push', $backendImage)
    Invoke-Docker -Arguments @('push', $webImage)

    if ($DryRun) { Write-Host '[完成] 命令预览结束。' }
    else {
        Write-Host "[完成] 两个镜像已推送，生产部署请设置 BEEFTV_VERSION=$version。"
        Write-Host '[信息] 将 docker-compose.prod.yml、.env.prod.example 和 VERSION 复制到服务器，按生产部署文档操作。'
    }
} catch {
    [Console]::Error.WriteLine("[失败] $($_.Exception.Message)")
    exit 1
} finally {
    Pop-Location
}
