# 上游根目录文件的测试副本

只给单元测试用（经 `internal/testpaths.UpstreamFile` 读取），不参与构建和运行。

影策上游把这些文件放在仓库根目录（`backend/` 的上一级），花花画布没有引入上游的
`scripts/` 和根目录 compose 文件，所以把测试读到的那几个文件原样复制到这里：

| 文件 | 上游路径 | 用到它的测试 |
|---|---|---|
| `docker-compose.deploy.yml` | `docker-compose.deploy.yml` | `internal/hostupdate` 的 compose 兜底值检查 |
| `scripts/provider-catalog/catalog.json` | `scripts/provider-catalog/catalog.json` | `internal/app` 的 `TestMetasoCatalogBuild` |

来源：`ddcat-ai/open-ai-canvas` 提交 `85e2cb91300eb8aa5bdeb808bf5633bc7999afbd`
（本仓库分支 `claude/upstream-open-ai-canvas` 的原样快照），内容未改动。
许可证见上游 `LICENSE` / `NOTICE`（MITNC-1.1）。

上游同步由总控统一执行，同步时这里的副本一并更新；也可以用环境变量
`YINGCE_TEST_UPSTREAM_ROOT` 指向一份上游仓库根目录。
