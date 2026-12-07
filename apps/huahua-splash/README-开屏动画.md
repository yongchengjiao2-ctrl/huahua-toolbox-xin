# 花花星点开屏动画

## 文件
- `dots.html`：动画全部源码（HTML + CSS + JS 都在这一个文件里）
- `assets/dots2.jpg`：花花的点阵原图，光点按这张图生成

两个文件要保持这个目录结构。

## 打开方式
不能直接双击 `dots.html` 打开（`file://` 方式下浏览器禁止读取图片像素，光点出不来），需要经过一个本地网址。

- 本地预览：在这个文件夹里运行 `python -m http.server 8765`，然后打开 http://127.0.0.1:8765/dots.html
- 放进 WinForms / WebView2：把文件夹映射成虚拟域名再加载
  ```csharp
  await webView.EnsureCoreWebView2Async();
  webView.CoreWebView2.SetVirtualHostNameToFolderMapping(
      "splash.local", @"<程序目录>\splash", CoreWebView2HostResourceAccessKind.Allow);
  webView.Source = new Uri("https://splash.local/dots.html");
  ```

## 传入登录用户
可以通过网址参数传入（都是可选的，不传就显示默认的花花头像）：
- `avatar`：头像图片地址（建议和页面同源，例如 `https://splash.local/user/avatar.jpg`）
- `name`：显示的名字
- `team`：名字下面那一行

例如：`dots.html?avatar=user/avatar.jpg&name=小王&team=剪辑一组`

## 时间轴（毫秒）
| 段落 | 时间 |
|---|---|
| 01 星尘汇聚 | 0 – 3200 |
| 02 注视 | 3200 – 5200 |
| 03 品牌 | 5200 – 7700 |
| 04 登录 | 7700 – 9800 |
| 05 确认身份（10790 确认完毕） | 9800 – 11200 |
| 06 加载工作台 | 11200 – 13900 |
| 07 进入 | 13900 – 15400 |

总长度 `D=15400`；进入工作台的时间点 `B=14000`。这两个值、登录用的账号和加载项 `LOADS` 都在 `<script>` 的开头附近，可以直接改。

## 注意
- 字体（ZCOOL XiaoWei、Noto Sans SC 等）从 Google Fonts 在线加载。没有网络时会改用系统字体，动画照常播放，只是字标没那么好看。如果要完全离线，可以把字体文件下载到 `assets/` 里，再改成用 `@font-face` 加载。
- 页面现在带有演示用的播放控制条、分镜卡片和“换头像”按钮。放进软件时，通常只保留中间 1280×720 的舞台，并在播放结束后通知软件切换到主界面。
- 光点由 WebGL 绘制，显卡不支持时会自动改用 CPU 绘制。
