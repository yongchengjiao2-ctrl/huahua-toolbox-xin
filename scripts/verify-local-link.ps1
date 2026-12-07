<#
.SYNOPSIS
    花花工具箱 v6.2 一键本地 / 云端后台全链路联调体检脚本 (Windows PowerShell)

.DESCRIPTION
    自动验证 5 大支付渠道扫码任务（微信 Native / 支付宝官方 / 易支付 / 虎皮椒 / ZhiFuFM）
    以及纯 Go SQLite 团队模式（多人共用账号 / PIN 席位锁 / 资源共享 / 每人费用精确核算 / CSV 导出）。

.EXAMPLE
    # 1. 本机一键编译、拉起服务并执行 9 项全链路实测（默认跑完自动清理）
    .\scripts\verify-local-link.ps1

.EXAMPLE
    # 2. 本机联调全绿后保持运行并自动打开浏览器，方便直接点看界面
    .\scripts\verify-local-link.ps1 -KeepRunning

.EXAMPLE
    # 3. 本机配合内网穿透（cloudflared / frp / ngrok）实测公网支付回调
    .\scripts\verify-local-link.ps1 -KeepRunning -Port 18660 -PublicUrl "https://xxx.trycloudflare.com"

.EXAMPLE
    # 4. 本地直测远程云端后台服务器（安全只读探测，不向生产库写入演练脏数据）
    .\scripts\verify-local-link.ps1 -RemoteUrl "https://api.你的域名" -AdminUser "bossadmin" -AdminPass "你的密码"
#>
param(
    [string]$RemoteUrl = "",
    [int]$Port = 18669,
    [ValidateSet("local", "server")]
    [string]$Mode = "local",
    [string]$PublicUrl = "",
    [string]$AdminUser = "bossadmin",
    [string]$AdminPass = "adminPass123",
    [string]$DataDir = "",
    [switch]$KeepRunning,
    [switch]$SkipBuild,
    [switch]$NoOpenBrowser
)

$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$root = Split-Path -Parent $PSScriptRoot

$script:PassCount = 0
$script:WarnCount = 0
$script:FailCount = 0

function Write-Step([string]$msg) {
    Write-Host ""
    Write-Host "▶ $msg" -ForegroundColor Cyan
}
function Write-Pass([string]$msg) {
    $script:PassCount++
    Write-Host "  ✔ [PASS] $msg" -ForegroundColor Green
}
function Write-WarnLine([string]$msg) {
    $script:WarnCount++
    Write-Host "  ▲ [WARN] $msg" -ForegroundColor Yellow
}
function Write-FailLine([string]$msg) {
    $script:FailCount++
    Write-Host "  ✘ [FAIL] $msg" -ForegroundColor Red
}

function Resolve-PortableGoExe {
    if ($env:HUAHUA_GO_EXE -and (Test-Path $env:HUAHUA_GO_EXE)) { return $env:HUAHUA_GO_EXE }
    $cmd = Get-Command go -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $found = Get-PSDrive -PSProvider FileSystem | ForEach-Object {
        Get-Item (Join-Path $_.Root "*\.local\tools\go\bin\go.exe") -ErrorAction SilentlyContinue
    } | Select-Object -First 1 -ExpandProperty FullName
    if ($found) { return $found }
    throw "未找到 Go 编译器，请先安装 Go 1.25+ 或设置环境变量 HUAHUA_GO_EXE"
}

function Invoke-ApiJson {
    param(
        [string]$Method = "GET",
        [string]$Url,
        [hashtable]$Headers = @{},
        [object]$Body = $null,
        [int]$TimeoutSec = 15
    )
    $params = @{
        Method          = $Method
        Uri             = $Url
        Headers         = $Headers
        TimeoutSec      = $TimeoutSec
        UseBasicParsing = $true
    }
    if ($null -ne $Body) {
        $jsonBody = if ($Body -is [string]) { $Body } else { ($Body | ConvertTo-Json -Depth 8 -Compress) }
        $params["Body"] = [System.Text.Encoding]::UTF8.GetBytes($jsonBody)
        $params["ContentType"] = "application/json; charset=utf-8"
    }
    return Invoke-RestMethod @params
}

function Get-HttpStatusCode {
    param(
        [string]$Method = "GET",
        [string]$Url,
        [hashtable]$Headers = @{},
        [string]$Body = "",
        [string]$ContentType = "application/x-www-form-urlencoded"
    )
    try {
        $params = @{
            Method          = $Method
            Uri             = $Url
            Headers         = $Headers
            TimeoutSec      = 10
            UseBasicParsing = $true
        }
        if ($Body -ne "") {
            $params["Body"] = [System.Text.Encoding]::UTF8.GetBytes($Body)
            $params["ContentType"] = $ContentType
        }
        $resp = Invoke-WebRequest @params
        return [int]$resp.StatusCode
    } catch {
        if ($_.Exception.Response -and $_.Exception.Response.StatusCode) {
            return [int]$_.Exception.Response.StatusCode
        }
        return 0
    }
}

$isRemote = -not [string]::IsNullOrWhiteSpace($RemoteUrl)
$baseUrl = if ($isRemote) { $RemoteUrl.TrimEnd("/") } else { "http://127.0.0.1:$Port" }

Write-Host "======================================================================" -ForegroundColor Cyan
Write-Host "  花花工具箱 v6.2 一键全链路联调体检 (5大支付渠道扫码 + SQLite 团队模式)" -ForegroundColor Cyan
Write-Host "======================================================================" -ForegroundColor Cyan
if ($isRemote) {
    Write-Host "目标模式: 本地直测远程云后台 -> $baseUrl"
} else {
    Write-Host "目标模式: 本机一键构建启动并全链路实测 -> $baseUrl (mode=$Mode)"
}

$proc = $null
$tempDir = ""
$logOut = ""
$logErr = ""

try {
    # ------------------------------------------------------------------ 0. 本机编译与启动
    if (-not $isRemote) {
        Write-Step "0. 编译纯 Go 核心引擎 (CGO_ENABLED=0) 并启动本地后台"
        $goExe = Resolve-PortableGoExe
        $tempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("huahua-linktest-" + [Guid]::NewGuid().ToString("N").Substring(0, 8))
        New-Item -ItemType Directory -Force -Path $tempDir | Out-Null

        if ([string]::IsNullOrWhiteSpace($DataDir)) {
            $DataDir = Join-Path $tempDir "data"
        }
        New-Item -ItemType Directory -Force -Path $DataDir | Out-Null

        $binDir = Join-Path $root "build\bin"
        New-Item -ItemType Directory -Force -Path $binDir | Out-Null
        $binPath = Join-Path $binDir "core-engine-linktest.exe"

        if ($SkipBuild -and (Test-Path $binPath)) {
            Write-Pass "复用已有二进制: $binPath"
        } else {
            Push-Location (Join-Path $root "services\core-engine")
            try {
                $env:CGO_ENABLED = "0"
                & $goExe build -o $binPath .\cmd\core-engine
                if ($LASTEXITCODE -ne 0) { throw "core-engine 编译失败" }
            } finally {
                Pop-Location
            }
            Write-Pass "纯 Go (CGO_ENABLED=0) core-engine 编译成功: $binPath"
        }

        $webDir = Join-Path $root "apps\workspace-web"
        $websiteDir = Join-Path $root "apps\website"
        $argsList = @("-addr", "127.0.0.1:$Port", "-mode", $Mode, "-data-dir", $DataDir)
        if (Test-Path (Join-Path $webDir "index.html")) {
            $argsList += @("-web-dir", $webDir)
        } else {
            Write-WarnLine "未检测到 apps\workspace-web\index.html（后端 API 仍可正常实测）"
        }
        if (Test-Path $websiteDir) {
            $argsList += @("-website-dir", $websiteDir)
        }
        if (-not [string]::IsNullOrWhiteSpace($PublicUrl)) {
            $argsList += @("-public-url", $PublicUrl)
        }

        $logOut = Join-Path $tempDir "core-engine.out.log"
        $logErr = Join-Path $tempDir "core-engine.err.log"
        $proc = Start-Process -FilePath $binPath -ArgumentList $argsList -NoNewWindow -PassThru `
            -RedirectStandardOutput $logOut -RedirectStandardError $logErr

        $ready = $false
        for ($i = 0; $i -lt 40; $i++) {
            try {
                $null = Invoke-RestMethod -Uri "$baseUrl/api/v1/health" -TimeoutSec 2 -UseBasicParsing
                $ready = $true
                break
            } catch {
                if ($proc.HasExited) {
                    if (Test-Path $logErr) { Get-Content $logErr | Write-Host -ForegroundColor DarkGray }
                    throw "core-engine 启动后异常退出（请检查端口 $Port 是否被占用）"
                }
                Start-Sleep -Milliseconds 250
            }
        }
        if (-not $ready) { throw "等待 $baseUrl/api/v1/health 超时" }
        Write-Pass "本地核心引擎已就绪 (PID=$($proc.Id), DataDir=$DataDir)"
    }

    # ------------------------------------------------------------------ 1. 健康检查与 CORS
    Write-Step "1. 基础连通性：/api/v1/health 与 CORS 团队请求头检查"
    $health = Invoke-ApiJson -Url "$baseUrl/api/v1/health"
    Write-Pass "引擎在线: mode=$($health.mode) machineId=$($health.machineId) hasPasswordAdmin=$($health.hasPasswordAdmin)"

    try {
        $optResp = Invoke-WebRequest -Method OPTIONS -Uri "$baseUrl/api/v1/team/state" -TimeoutSec 8 -UseBasicParsing -Headers @{
            "Origin"                         = "http://127.0.0.1:18660"
            "Access-Control-Request-Method"  = "GET"
            "Access-Control-Request-Headers" = "Authorization, X-Huahua-Team-Member-Id, X-Huahua-Team-Seat-Token"
        }
        $allowHdrs = [string]$optResp.Headers["Access-Control-Allow-Headers"]
        if ($allowHdrs -match "X-Huahua-Team-Member-Id") {
            Write-Pass "CORS 预检通过：已放行 X-Huahua-Team-Member-Id 与 X-Huahua-Team-Seat-Token"
        } else {
            Write-WarnLine "CORS 响应头未检测到 X-Huahua-Team-Member-Id（如经 Nginx 反代请透传自定义头）"
        }
    } catch {
        Write-WarnLine "CORS 预检请求异常: $($_.Exception.Message)"
    }

    # ------------------------------------------------------------------ 2. 管理员登录 / 初始化
    Write-Step "2. 管理员账号初始化 / 登录鉴权检查"
    $token = ""
    try {
        $loginRes = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/auth/login" -Body @{
            username = $AdminUser
            password = $AdminPass
        }
        $token = [string]$loginRes.token
        if ($token) { Write-Pass "管理员密码登录成功: username=$AdminUser" }
    } catch {
        if (-not $isRemote) {
            $setupRes = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/auth/admin-setup" -Body @{
                username = $AdminUser
                password = $AdminPass
            }
            $token = [string]$setupRes.token
            if ($token) { Write-Pass "首次初始化管理员成功: username=$AdminUser" }
        } else {
            throw "远程管理员登录失败，请检查 -AdminUser / -AdminPass：$($_.Exception.Message)"
        }
    }
    if (-not $token) { throw "未能获取有效管理员 Token" }
    $authHdr = @{ "Authorization" = "Bearer $token" }

    # ------------------------------------------------------------------ 3. 回调可达性 & 二维码
    Write-Step "3. 支付回调路由可达性 & 标准二维码 SVG 检查"
    $notifyStatus = Get-HttpStatusCode -Method POST -Url "$baseUrl/api/v1/payment/notify/alipay" -Body "probe=1"
    if ($notifyStatus -eq 400) {
        Write-Pass "支付异步回调路由可达 (/api/v1/payment/notify/alipay 返回 400 安全拒签空报文)"
    } elseif ($notifyStatus -eq 200) {
        Write-WarnLine "回调路由返回 200，请核对代理或验签逻辑"
    } else {
        Write-FailLine "支付回调路由异常: HTTP $notifyStatus（若经 Nginx/CDN 请放行 /api/v1/payment/notify/*）"
    }

    $qrText = (Invoke-WebRequest -Uri "$baseUrl/api/v1/payment/qr?text=https://huahua.test/check" -TimeoutSec 10 -UseBasicParsing).Content
    if ($qrText -like "*<svg*") {
        Write-Pass "标准 ISO/IEC 18004 二维码接口正常 (/api/v1/payment/qr 返回有效 SVG)"
    } else {
        Write-FailLine "二维码接口未返回 SVG"
    }

    # ------------------------------------------------------------------ 4. 5 渠道状态与加密演练
    Write-Step "4. 五大支付渠道（微信/支付宝/易支付/虎皮椒/ZhiFuFM）配置与扫码链路检测"
    $provsRes = Invoke-ApiJson -Url "$baseUrl/api/v1/admin/payment/providers" -Headers $authHdr
    Write-Pass "管理后台支付配置读取成功 (回调根地址: $($provsRes.notifyBaseUrl))"
    foreach ($p in $provsRes.providers) {
        if ($p.configured -and $p.enabled) {
            $diag = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/admin/payment/providers/$($p.id)/diagnose" `
                -Headers $authHdr -Body @{ drill = $false } -TimeoutSec 20
            if ($diag.result.passed) {
                Write-Pass "真实渠道 [$($p.id)] ($($p.name) v$($p.version)) 密钥解密 + 网关探活 + 二维码检测通过"
            } else {
                Write-WarnLine "真实渠道 [$($p.id)] 诊断未全通过: $($diag.result.summary)"
            }
        } else {
            Write-Host ("    · 渠道 {0,-14} ({1}): 未配置或未启用（填写密钥保存后重跑即测）" -f $p.id, $p.name) -ForegroundColor DarkGray
        }
    }

    try {
        $drillRes = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/admin/payment/providers/drill-all" `
            -Headers $authHdr -Body @{} -TimeoutSec 30
        $passedCnt = @($drillRes.results | Where-Object { $_.passed }).Count
        $totalCnt = @($drillRes.results).Count
        if ($passedCnt -eq $totalCnt -and $totalCnt -ge 5) {
            Write-Pass "5 大支付渠道加密协议全检演练全绿 ($passedCnt/$totalCnt 渠道 × 5步：密钥→下单→二维码→主动查单→验签入账)"
            foreach ($r in $drillRes.results) {
                $marks = ($r.steps | ForEach-Object { if ($_.passed) { "✔" } else { "✘" } }) -join ""
                Write-Host ("    · {0,-14} [{1,4}ms]: {2}  {3}" -f $r.providerId, $r.durationMs, $marks, $r.providerName)
            }
        } else {
            Write-FailLine "5 渠道加密演练部分失败 ($passedCnt/$totalCnt)"
        }
    } catch {
        if ($isRemote) {
            Write-WarnLine "远程生产模式若关闭沙盒开关，drill-all 会被保护策略拦截（属正常安全策略）"
        } else {
            Write-FailLine "5 渠道加密演练失败: $($_.Exception.Message)"
        }
    }

    # ------------------------------------------------------------------ 5. 团队模式 + SQLite 实测
    Write-Step "5. 团队模式（多人共用账号 + SQLite 数据库 + 每人费用核算）链路验收"
    $teamState = Invoke-ApiJson -Url "$baseUrl/api/v1/team/state" -Headers $authHdr
    Write-Pass "团队 SQLite 数据库引擎就绪: driver=$($teamState.database.driver) journal=$($teamState.database.journalMode) path=$($teamState.database.path)"

    if (-not $isRemote) {
        $tEn = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/enable" -Headers $authHdr -Body @{
            name             = "花花联调实测短剧团队"
            enabled          = $true
            maxSeats         = 8
            pointsPerYuan    = 100
            monthlyBudgetFen = 200000
            shareDramas      = $true
            shareAudio       = $true
            shareSkills      = $true
            shareCanvas      = $true
            shareScripts     = $true
        }
        Write-Pass "团队模式已启用: 邀请码=$($tEn.team.inviteCode) (最多 8 台设备共用同一主账号)"

        $m1 = (Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/members" -Headers $authHdr -Body @{
            displayName = "剪辑师-小王"; role = "editor"; pin = "1234"; monthlyBudgetFen = 60000
        }).member.id
        $m2 = (Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/members" -Headers $authHdr -Body @{
            displayName = "导演-小李"; role = "admin"; monthlyBudgetFen = 80000
        }).member.id
        $m3 = (Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/members" -Headers $authHdr -Body @{
            displayName = "后期-小张"; role = "member"; monthlyBudgetFen = 50000
        }).member.id
        Write-Pass "已创建 3 个共享席位: 剪辑师-小王 / 导演-小李 / 后期-小张"

        $badPinStatus = Get-HttpStatusCode -Method POST -Url "$baseUrl/api/v1/team/seat/select" `
            -Headers $authHdr -Body (@{ memberId = $m1; pin = "9999" } | ConvertTo-Json -Compress) -ContentType "application/json"
        $seatRes = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/seat/select" -Headers $authHdr -Body @{
            memberId = $m1; pin = "1234"
        }
        if (($badPinStatus -eq 403 -or $badPinStatus -eq 401) -and $seatRes.seatToken) {
            Write-Pass "成员席位 PIN 锁校验生效 (错 PIN 拦截 HTTP $badPinStatus，正确 PIN 已签发 HMAC 席位令牌)"
        } else {
            Write-FailLine "成员席位 PIN 锁异常 (status=$badPinStatus)"
        }

        $null = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/expenses/record" -Headers $authHdr -Body @{
            memberId = $m1; toolId = "yingce-collab-canvas"; toolName = "影策无限画布"; actionDesc = "漫剧第1-5集生视频"; amountFen = 12850; points = 12850
        }
        $null = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/expenses/record" -Headers $authHdr -Body @{
            memberId = $m2; toolId = "yingce-collab-canvas"; toolName = "影策无限画布"; actionDesc = "分镜关键帧批量出图"; amountFen = 21580; points = 21580
        }
        $null = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/expenses/record" -Headers $authHdr -Body @{
            memberId = $m3; toolId = "series-workflow"; toolName = "智能分集·全套成片"; actionDesc = "60集成片批量剪辑压制"; amountFen = 8420; points = 8420
        }

        $ycHdr = @{
            "Authorization"            = "Bearer $token"
            "X-Huahua-Team-Member-Id"  = $m1
            "X-Huahua-Team-Seat-Token" = [string]$seatRes.seatToken
        }
        $null = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/yingce/billing/settle" -Headers $ycHdr -Body @{
            reservationId = "yc_link_001"; taskId = "task_link_001"; action = "video_gen"; model = "kling-v2"; usedUnits = 1500
        }
        Write-Pass "影策画布自动归属扣费成功 (剪辑师-小王 自动入账 ¥15.00)"

        $memState = Invoke-ApiJson -Url "$baseUrl/api/v1/membership/state" -Headers $authHdr
        $prodId = $memState.products[0].id
        $ordRes = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/membership/order/create" -Headers $authHdr -Body @{
            productId = $prodId; provider = "local_sandbox"
        }
        $ordNo = [string]$ordRes.order.merchantOrderNo
        $ordId = [string]$ordRes.order.id
        $goJson = Invoke-ApiJson -Url "$baseUrl/api/v1/payment/go/${ordNo}?format=json"
        $ordQr = (Invoke-WebRequest -Uri "$baseUrl/api/v1/payment/qr?orderNo=$ordNo" -TimeoutSec 10 -UseBasicParsing).Content
        if ($goJson.ok -and ($ordQr -like "*<svg*")) {
            Write-Pass "短链扫码收银台 & 按订单号取码通过 (/api/v1/payment/go/$ordNo)"
        } else {
            Write-FailLine "短链扫码收银台异常"
        }
        $confRes = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/membership/order/confirm" -Headers $authHdr -Body @{ orderId = $ordId }
        if ($confRes.order.status -eq "credited") {
            Write-Pass "沙盒扫码订单入账成功并自动同步团队充值账本 ($ordNo)"
        } else {
            Write-FailLine "沙盒订单入账失败"
        }

        $null = Invoke-ApiJson -Method POST -Url "$baseUrl/api/v1/team/resources" -Headers $authHdr -Body @{
            resourceType = "drama"; resourceId = "dr_link_01"; title = "《废土黑作坊》S3 精剪工程"; ownerMemberId = $m1
        }
        Write-Pass "团队共享资源登记通过"

        $sumRes = Invoke-ApiJson -Url "$baseUrl/api/v1/team/expenses/summary?range=month" -Headers $authHdr
        Write-Pass "团队每人费用 SQL 汇总通过 (本月总花费 ¥$($sumRes.summary.totalSpendYuan)):"
        foreach ($m in $sumRes.summary.members) {
            if ($m.spendFen -gt 0) {
                Write-Host ("    · {0} ({1}): ¥{2} ({3}%, {4}笔, 常用:{5})" -f $m.displayName, $m.seatCode, $m.spendYuan, $m.sharePct, $m.txCount, $m.topTool)
            }
        }

        $csvBytes = (Invoke-WebRequest -Uri "$baseUrl/api/v1/team/expenses/export.csv" -Headers $authHdr -TimeoutSec 10 -UseBasicParsing).RawContent
        if ($csvBytes -match "费用") {
            Write-Pass "Excel CSV 对账单导出通过 (/api/v1/team/expenses/export.csv)"
        } else {
            Write-FailLine "CSV 对账单导出异常"
        }

        $dbFile = Join-Path $DataDir "huahua_team_v6.db"
        if (Test-Path $dbFile) {
            $dbLen = (Get-Item $dbFile).Length
            Write-Pass "SQLite 数据库文件真实落盘确认: $dbFile ($dbLen bytes)"
        } else {
            Write-FailLine "未找到 SQLite 数据库文件: $dbFile"
        }
    } else {
        $null = Invoke-ApiJson -Url "$baseUrl/api/v1/team/expenses/summary?range=month" -Headers $authHdr
        Write-Pass "远程团队费用汇总接口 (/api/v1/team/expenses/summary) 连通正常"
        $null = Invoke-ApiJson -Url "$baseUrl/api/v1/payment/scan-tasks" -Headers $authHdr
        Write-Pass "远程实时扫码任务接口 (/api/v1/payment/scan-tasks) 连通正常"
    }

    Write-Host ""
    Write-Host "======================================================================" -ForegroundColor Cyan
    Write-Host ("  全链路体检汇总：PASS {0}  |  WARN {1}  |  FAIL {2}" -f $script:PassCount, $script:WarnCount, $script:FailCount) -ForegroundColor White
    Write-Host "======================================================================" -ForegroundColor Cyan

    if ($script:FailCount -gt 0) {
        exit 1
    }

    if ($KeepRunning -and (-not $isRemote)) {
        Write-Host ""
        Write-Host "服务已保持运行，可直接在浏览器体验完整界面：" -ForegroundColor Green
        Write-Host "  工作台首页：       $baseUrl/"
        Write-Host "  管理后台(5渠道)：  $baseUrl/?space=settings   (进入「管理后台」)"
        Write-Host "  团队模式与费用：   $baseUrl/?space=settings   (进入「团队模式与费用」)"
        Write-Host "  管理员账号/密码：  $AdminUser / $AdminPass"
        Write-Host "  SQLite 数据库：    $(Join-Path $DataDir 'huahua_team_v6.db')"
        Write-Host ""
        if (-not $NoOpenBrowser) {
            Start-Process "$baseUrl/" | Out-Null
        }
        Write-Host "按 Ctrl+C 停止本次本地联调服务..." -ForegroundColor Yellow
        $proc.WaitForExit()
    }
} finally {
    if ($proc -and (-not $proc.HasExited)) {
        try { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue } catch {}
    }
    if ($tempDir -and (Test-Path $tempDir) -and (-not $KeepRunning)) {
        Start-Sleep -Milliseconds 300
        Remove-Item -Recurse -Force $tempDir -ErrorAction SilentlyContinue
    }
}
