# R009 · 6.9.17 接口与数据索引

对应 [R17-plan](R17-plan.md)。以下为本地工作树源码入口，供各窗口核对。路由存在不代表已上线、已获权限或通过付费调用。字段演进见 [R17-contract](R17-contract.md)，联调前以对应构建版本的结构体和处理函数为准。

## 管理端

路径均在 /api/v1 下。管理端先核对 [权限策略](../../services/core-engine/internal/adminaccess/policy.go) 与具体处理器。角色、方法、计费锁与供应商鉴权是不同条件。表中列常用方法，不授予额外权限。

| 模块 | 方法与相对路径 | 对接对象 |
|---|---|---|
| 软件、功能 | GET/PUT webmaster/applications、webmaster/features | 软件与功能标识，显示名可编辑 |
| 资源与引用 | GET webmaster/resources、webmaster/config-drafts/references | 从功能反查资源和草稿引用 |
| 渠道 | GET/PUT cut/admin/channels | [Channel 与 ChannelModel](../../services/core-engine/internal/cutgw/channels.go) |
| 连接检查 | GET/POST cut/admin/route-health，POST cut/admin/connection-test | [网关分派](../../services/core-engine/internal/cutgw/gateway.go)，匿名目录探测与模型调用分开核验 |
| 方案与步骤 | GET/PUT cut/admin/edit-skills、cut/admin/workflows | 方案引用和 [工作流](../../services/core-engine/internal/cutgw/workflows.go) |
| 使用统计 | GET cut/admin/skill-usage | 分别核对去重人数与成功次数 |
| 价格 | GET/PUT webmaster/feature-prices | 用户售价另行维护 |
| 编译 | POST webmaster/config-drafts/compile | [草稿入口](../../services/core-engine/cmd/core-engine/configdraft.go) 与 [编译器](../../services/core-engine/internal/configdraft/compiler.go) |
| 发布 | GET/POST webmaster/config-release | 核对发布清单、版本、回滚范围 |
| 任务与财务 | GET webmaster/cut-progress、webmaster/cut-orders、webmaster/business-report | 任务状态、订单与汇总交叉核对 |
| 钱包与充值 | GET/POST webmaster/wallet/changes、webmaster/recharge/reviews，GET webmaster/recharge/finance | 测试环境核对操作、余额和流水 |

## 客户端

下列路径在 /api/v1/cut 下。按已登录账户分开缓存，客户端不携带上游密钥。

| 顺序 | 方法与路径 | 核对入口 |
|---|---|---|
| 1 | GET client-config | [发布配置](../../services/core-engine/cmd/core-engine/client_release.go)，检查版本、可见方案和条件请求 |
| 2 | POST task-quotes、task-confirmations | [报价与确认](../../services/core-engine/cmd/core-engine/task_quote.go)，比较用户、方案和报价 |
| 3 | POST task-input、task-run、task-result、task-applied | [提交、运行、结果与应用回执](../../services/core-engine/cmd/core-engine/cut_execution.go) |
| 4 | GET task-progress，POST task-cancel | [进度与取消](../../services/core-engine/cmd/core-engine/cut_progress.go)，按 taskId 关联 |
| 兼容接口 | GET v1/models、v1/balance | 查目录或余额不代表推理已开放 |

## 关键字段与联调边界

- 渠道用 id、name、baseUrl、directory、headers、models、rev。核对 hasKey 和 hasSecret 标志，不回传凭证明文。模型用 id、kind、protocol、capability、parameters、isDefault、basePrice、multiplier。costMicros 是供应商成本估计，不能直接作为钱包扣款额。
- 功能用 featureId，方案关联 skillId、旧 id 和 planId。分类按功能隔离。新协议的 selected、enabled、inputs、pricing 见方案约定。验收时对照管理员勾选清单、编译结果、客户端可见集合，保留旧数据兼容用例。
- 同一任务核对报价、确认、结果、应用回执与账本。客户端收到配置和工程应用任务结果是两个不同事件。记录版本、请求方法、路径、脱敏标识、状态码和耗时，禁止记录令牌或用户素材。
- 官网见 [下载逻辑](../../apps/website/app.js) 的 GET /api/v1/site/download/latest，按 surface、version、sha256 核对。客户端另查 [更新器](../../services/core-engine/internal/updater/manager.go) 和 [镜像](../../services/core-engine/internal/updater/mirror.go)。核对字节数、SHA-256、Range 与切换后偏移。

