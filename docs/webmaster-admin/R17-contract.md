# 6.9.17 方案接口约定（04）

沿用后台鉴权。GET /api/v1/cut/admin/edit-skills 取 rev 与 skills，PUT /api/v1/cut/admin/edit-skills?draft=1 单条提交完整 skill。示例

```json
{"rev":1,"skill":{"id":"demo","skillId":"demo","featureId":"cut.copywrite","name":"口播","summary":"保留对白","description":"保留对白","category":"访谈","enabled":true,"selected":true,"prompt":"保留对白","inputs":{"script":"required","suggestion":"optional","duration":"optional","voice":"hidden","sound":"hidden","subtitle":"optional"},"pricing":{"unit":"minute","points":2,"basis":"input","rounding":"ceil"}}}
```

- 方案键为 featureId + skillId，旧 id 和工作流 planId 均为 skillId 的别名。现有引用图仍要求 id 全局唯一。旧 featureId 空归 cut.copywrite。description 与 summary 同步，修改时建议同时写。category 为功能内自由分类。归档用 enabled=false，取消发布勾选用 selected=false，省略 selected 沿用旧逻辑。对话和声音仍保留后台绑定方案，客户端可直接使用首个已发布方案。
- inputs 可省略，六项值为 required、optional、hidden。pricing 可省略，旧配置继续按原费率。unit 为 free、call、minute，points 为整数，免费为 0，其余为正数。basis 为 input 或 output，rounding 为 ceil 或 exact。
- 04 在 internal/catalog 定义 PlanPricing（Unit string、Points int64、Basis string、Rounding string）和 PlanInputs（六个 string），cutgw.FrozenWorkflow.Pricing 为 *catalog.PlanPricing，Inputs 为 *catalog.PlanInputs。02 报价按 doc.Workflow.Pricing 取值。04 维护 catalog.ClientPlan 及 configdraft 公共视图字段。内部 Document.workflow 与客户端 GET /api/v1/cut/client-config 的 plans[] 同层新增 skillId、description、category、selected、inputs、pricing，保留 planId、planName、summary、rates。未发布不透出。
- POST /api/v1/webmaster/config-release 的 preview 可加 FeatureID 限定单功能替换，Plans 仅传该功能已勾选方案。省略 FeatureID 沿用完整清单。pilot、pass、full、rollback 沿用原流程与鉴权。

```json
{"Action":"preview","FeatureID":"cut.copywrite","Tester":"test-user","Revision":1,"Seq":5,"Plans":[{"FeatureID":"cut.copywrite","PlanID":"demo"}]}
```

### 编辑与步骤补充

- edit-skills 顶层 categories 是功能 ID 到有序分类名数组的映射，例 `{"cut.copywrite":["访谈","口播"]}`。全量提交 skills、rev、categories 可同步移动方案与改名，保留旧引用。单条更新省略 categories 保留旧值。删除方案用全量提交，使用 enabled=false 可归档保留配置。
- PUT /api/v1/cut/admin/workflows 的 steps[] 沿用 id、featureId、skillId、primary、backup、parameters、onFailure，支持 enabled 布尔值（默认开）、prompt（附加步骤指令）、dependsOn（已在前面启用的步骤 ID 数组）。关闭的步骤只留在草稿，不参与执行与计费。模板继承复用已配置的 primary 和 parameters，不复制密钥。相同模型跨功能时，选择对应能力的独立服务路由。对话和声音可省略主步骤 skillId，默认绑定当前 planId。对话、声音不让用户选方案时后台仍须写入功能默认方案。
- GET /api/v1/cut/admin/workflows?featureId=cut.copywrite 读取完整草稿及 issues。单功能下线全部用 FeatureID 与显式空 Plans 数组。单功能预览后续动作由服务端保留 FeatureID，无需重复传递。

### 实装补充与兼容

- 输入项省略保留原值。携带 selected 的完整方案省略 pricing 表示恢复旧定价。不带 selected 的旧编辑器省略 pricing 保留原价。新表单、独立价格与含声音的粗剪快照要求客户端至少 6.9.17。旧发布清单与旧版摘要格式保持可读。
- 工作流步骤可加 `"inheritFrom":{"featureId":"cut.vision","planId":"visual","stepId":"scan","revision":2}`。后端校验同能力、启用、来源版本及模型一致性，允许省略 primary、parameters 从来源复制，独立保留目标步骤的 Skill 和指令。来源与依赖写入内部快照，更新来源不追改已复制版本。直接传 primary 和 parameters 仍可独立保存，此时不会推测来源。
- 粗剪的 cut.tts、cut.sfx.text 各至多一次，在主步骤后。步骤输出、输入配置、用户授权及报价分别受执行器和客户端约束。关闭项不编译。后端隐藏敏感配置，预览和差异使用快照，不输出模型密钥。
- 手动目录仅做本地合法性检查。固定 OpenAI 与 Gemini 目录通过匿名 GET 拉取，401 不代表密钥失效，不补发密钥，截断/分页未完整时保留原列表。已有 A6 公开目录单独处理。

