# 花花剪辑 · 视频配声私有暂存服务

独立 Go 模块，适配 [StageVideo](../../services/core-engine/internal/sfxseed/stage.go)。仅供核心服务在用户同意视频配声后调用。上传静音 MP4 至同账号的北京区私有 TOS，返回短期对象引用。没有公开文件读取、URL 抓取、代理转发、列桶、删除或签名 URL 接口。无需方舟模型密钥。此目录未修改主程序。

## 部署前置条件

1. 建立专用普通桶，地域 cn-beijing，开启阻止公开访问，仅所有者 ACL，不设置桶策略，使用同账号 IAM 给服务和方舟分别授权。不要开启版本控制、回收站、对象锁、跨区复制或保留历史副本的功能。桶名仅允许 3–63 个小写英数或中划线，首尾须英数。保留 hh-sfx/v1/ 给本服务专用。参考 [TOS 权限管理](https://docs.volcengine.com/docs/torch-object-storage/overview-of-rights-management?lang=zh) 和 [版本控制](https://docs.volcengine.com/docs/torch-object-storage/get-bucket-versioning?lang=zh)。
2. 使用独立 IAM 身份。桶级需要 GetBucketACL、GetBucketVersioning、GetBucketPolicy 和只列指定前缀的 ListBucket。对象级只授权指定前缀 PutObject、DeleteObject，若平台对私有 ACL 头单独鉴权，按审计补充对应对象 ACL 写权限。无需读对象、跨桶权限或管理员权限。服务必须能得到未设置策略时的 NoSuchBucketPolicy 404，403、任意已有桶策略、ACL 含非所有者、开启或暂停版本控制都拒绝上传。若组织必须设置桶策略，请先评审适配，勿移除预检。
3. 给实际方舟使用的身份单独授权读取该前缀，并确认当前 [Seed Audio 接口](https://docs.volcengine.com/docs/ark/generate-audio-api?lang=zh) 支持该地域、桶与 tos URI。服务只提供私有引用。若目标模型仅接受签名 URL，当前冻结程序无法使用该路径，不应改成公开桶。真实授权和模型读取需上线前由运维隔离验收。
4. 服务出站只需可信 DNS 与固定的 `<桶名>.tos-cn-beijing.volces.com:443`，不跟随 HTTP 重定向，不读取代理变量。入口只允许核心服务网络，使用受信任 CA 证书，主机名与入口一致。双方同步 NTP。限公网访问，关闭反向代理请求体、Authorization、响应与对象标识日志。

## 配置

将以下五个文件由密钥管理系统挂载至专用目录，仓库、镜像和 Compose 文件内不放凭据。容器 UID/GID 65532 必须能只读访问。目录不能包含其他文件。

| 文件名 | 用途 |
|---|---|
| stage_token | 密码学随机 32 字节以上、无填充 Base64URL，长度 43–256，核心服务共享 |
| tos_ak、tos_sk | 专用 TOS IAM 访问凭据，单行，不与模型凭据混用 |
| stage_cert、stage_key | TLS 证书链及对应 PEM 私钥，证书包括入口 DNS 名 |

适配器需要三个非敏感设置。CUT_SFX_STAGE_BUCKET 为桶名，STAGE_TOKEN_EXPIRES_UNIX 为令牌到期 UTC Unix 整秒，STAGE_SECRET_DIR 为上述目录的宿主机绝对路径。令牌过期后上传返回 401，清理循环继续运行。轮换文件后重建容器，协调核心服务令牌同时切换。

在本目录执行以下 Linux 运维命令。先在受控环境审核依赖与镜像，配置示例只用变量名。

```sh
docker compose config --quiet
docker compose build
docker compose up -d
docker compose ps
```

默认只绑定宿主机回环 18443，容器监听 HTTPS 8443。建议使用私有 DNS 指向同机回环或受限的四层 TLS 透传入口。核心服务在其他容器时，回环不是宿主机地址。请使用专用内网或服务网格。不得向浏览器下发共享令牌。GET /readyz 成功 204，存储预检失败、授权过期或出现清理积压时 503。该探针不验证方舟读权限或真实 Put/Delete 许可。

核心服务保持原有三项设置，勿写入前端：

| 核心服务环境变量 | 值 |
|---|---|
| CUT_SFX_STAGE_URL | `https://<证书对应的内网域名>:18443/v1/sfx-stage`，必须为完整地址，无重定向 |
| CUT_SFX_STAGE_TOKEN | 与 stage_token 文件相同的值，由密钥管理系统注入 |
| CUT_SFX_STAGE_BUCKET | 与适配器完全相同的私有桶名 |

也可用 Go 1.24 以上构建 `go build -mod=readonly -trimpath -o sfx-stage .`，在 Linux 非特权进程安装受维护版本的 ffprobe 和根证书，按固定路径 /run/secrets 挂载文件，限制内存、CPU、进程及出站。该模式不读取 STAGE_SECRET_DIR。

## 协议及资源边界

- 仅 POST /v1/sfx-stage。请求须有单个 Bearer Authorization、Content-Type 为 video/mp4、确定 Content-Length，以及单个十进制 X-Expiry-Seconds，正整数且最大 900。拒绝查询参数、编码别名、外部 URL、分块及压缩传输。客户端无法指定目标、桶名、目录、文件名、ACL 和回调。
- 单文件不超过 35 MiB，发布模式已有更严的 22 MiB 限制。检查 MP4 顶层结构、单条 H.264 视频流、无音轨、4–60 秒、12–60 fps、画幅和像素。ffprobe 只读 stdin，仅允许 pipe 协议，禁外部数据引用，超时 6 秒。服务不写媒体临时文件。检测是容器与流元数据检查，不能证明每帧均可解码。
- 单实例并发 3，每自然分钟最多 30 次，挂起对象达 500 时暂停接收。建议只运行一个实例。多实例需要入口统一限流。入口 20 秒读超时，80 秒写超时，原调用端 90 秒上限。错误仅返回通用 HTTP 文本。400/411/413/415/422 检查请求与视频，401 检查令牌，408/504 检查有效期和超时，429 限流，502/503 检查存储与清理。
- 成功响应格式为 `{"uri":"tos://<桶名>/hh-sfx/v1/<到期秒>-<32位随机十六进制>.mp4","ttlSeconds":898}`。TTL 从接收请求开始扣除传输与处理耗时，取剩余整秒。不会授予匿名下载权限。使用 [TOS Go SDK](https://github.com/volcengine/ve-tos-golang-sdk) 的 PutObjectV2，写入 private ACL、内容摘要、禁止覆盖及禁止缓存。

## 清理、监控与停机

- 每秒检查到期项，执行 DeleteObjectV2。PUT 结果不明或写完已超时也入清理队列。删除失败保留条目并阻止新上传，重试直至恢复。启动时及每 30 秒分页扫描专用前缀，只处理匹配完整格式的对象，最多 20 页、每页 1000 条，扫描异常关闭上传。即使没有持久卷，重启也能从对象名恢复截止时间。
- 900 秒为计划最长保留期。**tos URI 本身不具备秒级自动失效能力**。网络中断、服务停机、删除权限异常或对象锁都可能使实际存储时间延长。另设置 [x-tos-object-expires](https://docs.volcengine.com/docs/torch-object-storage/put-object?lang=zh) 为 1 天，按 TOS 过期日规则清理，不等同于 900 秒。若业务硬性要求绝对秒级失效，必须另设独立存储侧访问控制与清理保障，单机服务不提供这一保证。
- 对 /readyz 503、容器退出、删除失败日志与专用前缀过期残留告警。先停核心服务新任务，保留清理进程，核对时钟、区域、ACL、IAM、版本控制和 TOS 审计。恢复后确认重复扫描无过期项。永久下线前停止入口，至少等待最后一单截止并核实专用前缀为空，再关服务和吊销凭据。不要批量删除其他目录或桶。
- 真实上线门槛包括合成材料上传、匿名不可读、方舟身份可读取、到期后对象确认不存在、服务重启后仍能清理。真实存储和模型可能产生费用，需要另行授权。本轮未执行。

## 隔离复验

在本目录运行。首次准备 Go 依赖需要访问官方模块源，测试只使用合成数据、回环 TLS 和内存模拟传输，不读实际密钥文件。需要 ffmpeg、ffprobe、Go。

```sh
GOWORK=off go mod download
GOWORK=off go mod verify
GOWORK=off GOPROXY=off go test -count=1 -timeout 90s -v ./...
GOWORK=off GOPROXY=off go vet ./...
```

2026-12-18 通过 8 个顶层测试及 14 个拒绝子例。TestDesktopContract 读取冻结调用端源文件，在临时目录仅替换包声明，用临时 TLS 证书信任链和回环服务执行原 StageVideo。独立分发不含上级源码时此例跳过。TestOfficialSDK 通过官方 SDK 真实签名再由内存传输检查固定主机、私有 ACL、分页、版本、策略、删除和过期头。其余覆盖过期、非静音、截断、时长上下界、并发与频率限制、删除重试、重启恢复和不确定上传。Linux amd64 交叉编译、go vet、go mod verify、Compose 配置解析通过。未构建镜像、未部署、未连接真实 TOS。
