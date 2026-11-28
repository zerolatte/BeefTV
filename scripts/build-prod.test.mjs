import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, copyFileSync, writeFileSync, readFileSync, existsSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve, relative, isAbsolute } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../', import.meta.url));
const windows = process.platform === 'win32';
const powershell = join(process.env.SystemRoot || 'C:/Windows', 'System32/WindowsPowerShell/v1.0/powershell.exe');

function fixture() {
    const parent = resolve(tmpdir());
    const directory = mkdtempSync(join(parent, 'beeftv build prod '));
    mkdirSync(join(directory, 'scripts'));
    mkdirSync(join(directory, 'backend'));
    for (const file of ['build_prod.bat', 'scripts/build-prod.ps1']) copyFileSync(join(root, file), join(directory, file));
    for (const file of ['Dockerfile', 'backend/Dockerfile', 'docker-compose.prod.yml']) writeFileSync(join(directory, file), '测试夹具');
    writeFileSync(join(directory, 'VERSION'), 'v8.7.6\r\n');
    return {
        directory,
        dispose() {
            const target = resolve(directory);
            const inside = relative(parent, target);
            if (!inside || inside.startsWith('..') || isAbsolute(inside) || !inside.startsWith('beeftv build prod ')) throw new Error('临时目录越界');
            rmSync(target, { recursive: true, force: true });
        },
    };
}

function run(directory, { fail = '', args = '' } = {}) {
    // 替换 Docker 命令边界，验证真实编排、参数和失败短路，不触发镜像或仓库写入。
    const command = `
$ErrorActionPreference = 'Stop'
function global:docker {
    param([Parameter(ValueFromRemainingArguments=$true)][string[]]$DockerArguments)
    [IO.File]::AppendAllText($env:BEEFTV_BUILD_TEST_LOG, (ConvertTo-Json -InputObject $DockerArguments -Compress) + [Environment]::NewLine, (New-Object Text.UTF8Encoding($false)))
    $global:LASTEXITCODE = 0
    $step = $DockerArguments[0]
    if ($step -eq 'build') { $step = if ($DockerArguments -contains 'backend/Dockerfile') { 'build-backend' } else { 'build-web' } }
    if ($step -eq 'push') { $step = if ($DockerArguments[1] -match '/cg-beeftv-backend:') { 'push-backend' } else { 'push-web' } }
    if ($env:BEEFTV_BUILD_TEST_FAIL -eq $step) { $global:LASTEXITCODE = 17; return }
    if ($DockerArguments[0] -eq 'info') { Write-Output 'linux' }
}
& ([scriptblock]::Create([IO.File]::ReadAllText((Join-Path $env:BEEFTV_BUILD_ROOT 'scripts/build-prod.ps1'), [Text.Encoding]::UTF8))) ${args}
`;
    const log = join(directory, 'docker-calls.jsonl');
    const result = spawnSync(powershell, ['-NoLogo', '-NoProfile', '-EncodedCommand', Buffer.from(command, 'utf16le').toString('base64')], {
        cwd: tmpdir(), encoding: 'utf8', windowsHide: true,
        env: { ...process.env, BEEFTV_BUILD_ROOT: directory, BEEFTV_BUILD_TEST_LOG: log, BEEFTV_BUILD_TEST_FAIL: fail, DOCKER_REGISTRY_USERNAME: '' },
        timeout: 15_000,
    });
    if (result.error) throw result.error;
    const calls = existsSync(log) ? readFileSync(log, 'utf8').trim().split(/\r?\n/).filter(Boolean).map(line => JSON.parse(line)) : [];
    return { ...result, calls };
}

test('从 VERSION 注入两个镜像版本，两次构建后才推送', { skip: !windows }, () => {
    const f = fixture();
    try {
        const result = run(f.directory);
        assert.equal(result.status, 0, result.stderr);
        assert.deepEqual(result.calls.map(args => args[0]), ['info', 'login', 'build', 'build', 'push', 'push']);
        for (const args of result.calls.filter(args => args[0] === 'build')) {
            assert.ok(args.includes('BUILD_VERSION=v8.7.6'));
            assert.ok(args.includes('linux/amd64'));
        }
        assert.equal(result.calls[4][1], 'registry.cn-shanghai.aliyuncs.com/zhike/cg-beeftv-backend:v8.7.6');
        assert.equal(result.calls[5][1], 'registry.cn-shanghai.aliyuncs.com/zhike/cg-beeftv-web:v8.7.6');
    } finally { f.dispose(); }
});

test('支持自定义仓库、命名空间、ARM64 和复用登录', { skip: !windows }, () => {
    const f = fixture();
    try {
        const result = run(f.directory, { args: "-SkipLogin -Registry registry.example.com:5000 -Namespace team/studio -Platform linux/arm64" });
        assert.equal(result.status, 0, result.stderr);
        assert.deepEqual(result.calls.map(args => args[0]), ['info', 'build', 'build', 'push', 'push']);
        assert.ok(result.calls[1].includes('linux/arm64'));
        assert.equal(result.calls[4][1], 'registry.example.com:5000/team/studio/cg-beeftv-web:v8.7.6');
    } finally { f.dispose(); }
});

for (const [fail, expected] of [
    ['info', ['info']],
    ['login', ['info', 'login']],
    ['build-backend', ['info', 'login', 'build']],
    ['build-web', ['info', 'login', 'build', 'build']],
    ['push-backend', ['info', 'login', 'build', 'build', 'push']],
    ['push-web', ['info', 'login', 'build', 'build', 'push', 'push']],
]) test(`${fail} 失败保留非零退出码并停止后续命令`, { skip: !windows }, () => {
    const f = fixture();
    try {
        const result = run(f.directory, { fail });
        assert.notEqual(result.status, 0);
        assert.deepEqual(result.calls.map(args => args[0]), expected);
    } finally { f.dispose(); }
});

for (const version of ['', 'v1.0\nv2.0', 'v1.0;invalid', 'v1.0/prod']) test(`非法版本 ${JSON.stringify(version)} 不调用 Docker`, { skip: !windows }, () => {
    const f = fixture();
    try {
        writeFileSync(join(f.directory, 'VERSION'), version);
        const result = run(f.directory);
        assert.notEqual(result.status, 0);
        assert.deepEqual(result.calls, []);
    } finally { f.dispose(); }
});

test('批处理在含空格路径和其他工作目录下可预览，并传递参数及失败码', { skip: !windows }, () => {
    const f = fixture();
    try {
        const invoke = () => spawnSync(process.env.ComSpec || 'cmd.exe', ['/d', '/s', '/c', `""${join(f.directory, 'build_prod.bat')}" -DryRun -SkipLogin -Namespace test-studio"`], { cwd: tmpdir(), encoding: 'utf8', windowsHide: true, windowsVerbatimArguments: true, timeout: 15_000 });
        const success = invoke();
        assert.equal(success.status, 0, success.stderr);
        assert.ok(success.stdout.includes('/test-studio/cg-beeftv-web:v8.7.6'));
        assert.ok(!success.stdout.includes('docker login'));
        writeFileSync(join(f.directory, 'VERSION'), 'invalid/version');
        assert.notEqual(invoke().status, 0);
    } finally { f.dispose(); }
});
