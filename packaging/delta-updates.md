# Windows 差量更新

从 6.9.30 开始，花花工具箱更新器可以用本机缓存的完整安装包还原新版。服务器继续发布完整的 `HuahuaToolbox-Setup-x64.exe`，差量文件只用于减少下载量。6.9.29 及之前的客户端仍使用原有的更新方式。

## 发布步骤

1. 将各个旧版本实际分发的安装包按版本归档。重新编译的同版本文件可能有不同的 SHA-256。
2. 在原有的 `packaging/build-installer.ps1` 构建命令上加 `-DeltaBaseVersion 6.9.29 -DeltaBaseSetup C:\releases\6.9.29\HuahuaToolbox-Setup-x64.exe`。把示例改成对应版本和路径。旧包应放在输出目录之外。
3. 如果还要支持跨版本更新，或安装包在构建之后做过签名，请用最终分发文件重新生成。每个旧版本执行一次。

```powershell
Push-Location services/core-engine
try {
    go run ./cmd/release-delta 6.9.29 C:\releases\6.9.29\HuahuaToolbox-Setup-x64.exe ..\..\build\dist\HuahuaToolbox-Setup-x64.exe ..\..\build\dist\release-deltas
    if ($LASTEXITCODE -ne 0) { throw "未生成可用差量文件" }
} finally { Pop-Location }
```

4. 命令会试合并并核验新包 SHA-256。若节省不足 10%，可只发布完整包。把对应 `build/dist/release-deltas/<旧版本>-<新版 SHA256>.hhd` 按原名放入服务器数据目录的 `release-deltas` 子目录，和 `releases` 平级。生产容器内路径为 `/data/release-deltas`。先核对上传文件 SHA-256，再启用新版完整包。不要将差量文件作为可执行安装包或独立公开链接发布。
5. 通过旧版的“检查更新”确认稳定通道版本和完整包哈希，再用支持差量的客户端检查下载进度和“准备安装”状态。验证下载端点沿用现有的登录、通道和人机校验规则。

## 恢复和保留

- 差量下载支持暂停续传。合并时检查旧包、差量文件与新版完整包，完成后按原流程校验 PE 和 SHA-256。旧版未缓存、差量不可用或校验失败时，会自动尝试分块复用或下载完整包。
- 只有客户端经过标记、内容未修改的安装缓存会参与自动整理，保留当前包和最近一个可回退包。手动安装时若磁盘余量不足，会跳过缓存。
- 服务器保留在用安装包、回退包、备份及后续要制作差量的基准包。撤下失效的差量文件不影响完整更新。回滚时使用原有完整包和对应的服务端备份。
