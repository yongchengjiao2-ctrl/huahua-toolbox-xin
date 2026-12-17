# HH-01 上线基线核对

核对范围为后台开发起点 `0b7654c7` 至立项时生产代码 `1c50328a`。两者为祖先关系，单向相差 7 次提交，共 406 个文件。计划文档另行提交，不能将只有计划文档的旧代码直接部署。

| 提交 | 已存在的行为 | 后续处理及检查 |
|---|---|---|
| 4652fb08 | 独立剪辑、云端逐步预检、站长渠道和官网更新集成 | 保留应用入口、渠道和锁定预检，复核旧功能到新功能 ID 的映射 |
| 8bae31a6 | 清理旧剧集粗剪分类和重复入口 | 迁移旧链接到独立剪辑，确认新菜单不会复活旧入口 |
| 4fc73bab | 工作台更新提示和校验镜像下载 | 保留镜像校验和官网回退，验证更新提示及异常下载路径 |
| fc8486cf | 偏好、镜头连续性、播放器、账号同步、目录导入和封面 | 避免覆盖用户本地偏好；回归登录、项目打开和已有草稿 |
| f43298db | 6.9.16 分步光标、对话与粗剪匹配、软件 API 和安装包校验 | 延续步骤事件、能力匹配与安装包验证，区别编辑器光标和云端任务进度 |
| 57438179 | 渠道密钥加密、剪辑能力配置、Skill 列表 | 保留密文及现有路由，先盘点一次性导入与独立凭据的来源，再规划共享引用 |
| 1c50328a | API 页面内关联 Skill、价格和公开目录测试 | 迁移 serviceIds 与修订号；已存关联不等于运行时分步路由，目录可达不等于鉴权成功 |

## HH-02 的输入

- 建议从包含 1c50328a 的确认版本建立隔离开发线，纳入本表并核对后续提交。禁止用旧后台树整体覆盖 main，也不要把当前 E 盘剪辑目录当作生产基线。
- 对照 `apps/webmaster-admin`、`services/core-engine/internal/cutgw`、`services/core-engine/cmd/core-engine/cut_channel_test.go`、`services/core-engine/internal/updater`、`apps/website` 和打包版本文件。特别复查内嵌控制台和独立后台是否读写同一份数据。
- 18 条内置 Skill 来自 `services/core-engine/internal/cutgw/edit_skills.json`。用户自建和已编辑方案应独立盘点，不允许拿默认文件覆盖已保存配置。
- 此项只核对 Git 差异。历史全量测试有 16 项失败记录，下一项需重测并分类，未在此项宣称迁移、运行或恢复已通过。

## 复核命令

```sh
git rev-list --left-right --count 0b7654c7...1c50328a
git log --reverse --oneline 0b7654c7..1c50328a
git diff --shortstat 0b7654c7..1c50328a
git diff --stat 0b7654c7..1c50328a -- apps/webmaster-admin services/core-engine/internal/cutgw
```
