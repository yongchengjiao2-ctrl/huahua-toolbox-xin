using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Real embedded Yingce Personal Edition workspace host (node.exe + host-v3.cjs + canvas-backend + whisper-server).
    /// Supports seamless toggling between docked workspace overlay and standalone top-level window without restarting.
    /// </summary>
    internal sealed class YingceWorkspacePanel : UserControl
    {
        private readonly string baseDir;
        private readonly Action onToggleWindowMode;
        private readonly Action<string> onYingcePathLinked;

        private readonly Panel topBar;
        private readonly Label titleLabel;
        private readonly Button popoutButton;
        private readonly Button reloadButton;
        private readonly Button relinkButton;

        private readonly Panel stagePanel;
        private readonly WebView2 webView;
        private readonly Panel overlayPanel;
        private readonly Label overlayTitle;
        private readonly Label overlayDesc;
        private readonly Button pickDirButton;
        private readonly Button retryButton;

        private Process hostProcess;
        private Stream hostStdinStream;
        private string activeOrigin = "";
        private string activeYingceDir = "";
        private bool bootStarted;
        private bool booting;
        private bool standaloneMode;

        public string ActiveYingceDir
        {
            get { return activeYingceDir; }
        }

        public bool IsEngineReady
        {
            get { return !string.IsNullOrEmpty(activeOrigin) && hostProcess != null && !hostProcess.HasExited; }
        }

        public YingceWorkspacePanel(string appBaseDir, Action toggleWindowModeCallback, Action<string> yingceLinkedCallback)
        {
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onToggleWindowMode = toggleWindowModeCallback;
            onYingcePathLinked = yingceLinkedCallback;

            BackColor = Color.FromArgb(16, 15, 20);
            Font = new Font("Microsoft YaHei UI", 9f);

            topBar = new Panel
            {
                Dock = DockStyle.Top,
                Height = 38,
                BackColor = Color.FromArgb(24, 22, 31),
                Padding = new Padding(10, 4, 10, 4),
                Visible = false
            };
            topBar.Paint += delegate(object s, PaintEventArgs pe)
            {
                using (var pen = new Pen(Color.FromArgb(52, 46, 62)))
                {
                    pe.Graphics.DrawLine(pen, 0, topBar.Height - 1, topBar.Width, topBar.Height - 1);
                }
            };

            titleLabel = new Label
            {
                Text = "✦ 影策个人版 · 无限画布引擎",
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = Color.FromArgb(246, 241, 231),
                Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold),
                AutoEllipsis = true
            };

            popoutButton = CreateHeaderButton("🗗 独立大窗", 98, true);
            popoutButton.Click += delegate
            {
                if (onToggleWindowMode != null) onToggleWindowMode();
            };

            reloadButton = CreateHeaderButton("🔄 刷新画布", 94, false);
            reloadButton.Click += delegate
            {
                if (webView != null && webView.CoreWebView2 != null && !string.IsNullOrEmpty(activeOrigin))
                {
                    webView.CoreWebView2.Navigate(activeOrigin + "/canvas");
                }
                else
                {
                    Task ignored = EnsureStartedAsync(true);
                }
            };

            relinkButton = CreateHeaderButton("📁 选择影策目录", 118, false);
            relinkButton.Click += delegate { PromptSelectYingceFolderAndStart(); };

            var rightButtons = new FlowLayoutPanel
            {
                Dock = DockStyle.Right,
                AutoSize = true,
                WrapContents = false,
                FlowDirection = FlowDirection.LeftToRight,
                BackColor = Color.Transparent,
                Padding = new Padding(0, 1, 0, 0)
            };
            rightButtons.Controls.Add(relinkButton);
            rightButtons.Controls.Add(reloadButton);
            rightButtons.Controls.Add(popoutButton);

            topBar.Controls.Add(titleLabel);
            topBar.Controls.Add(rightButtons);

            stagePanel = new Panel { Dock = DockStyle.Fill, BackColor = Color.FromArgb(16, 15, 20) };
            webView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.FromArgb(16, 15, 20)
            };

            overlayPanel = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(16, 15, 20)
            };

            var card = new Panel
            {
                Size = new Size(640, 310),
                BackColor = Color.FromArgb(28, 26, 35),
                BorderStyle = BorderStyle.FixedSingle
            };

            overlayTitle = new Label
            {
                Text = "✦ 正在启动影策个人版…",
                Font = new Font("Microsoft YaHei UI", 14f, FontStyle.Bold),
                ForeColor = Color.FromArgb(244, 176, 74),
                Location = new Point(30, 26),
                Size = new Size(580, 34)
            };

            overlayDesc = new Label
            {
                Text = "正在拉起本机影策后端（canvas-backend）与语音服务（whisper-server），请稍候…",
                Font = new Font("Microsoft YaHei UI", 9.8f),
                ForeColor = Color.FromArgb(196, 188, 178),
                Location = new Point(30, 72),
                Size = new Size(580, 118)
            };

            pickDirButton = new Button
            {
                Text = "📁 选择本地影策目录（立即关联并启动）",
                Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Bold),
                BackColor = Color.FromArgb(24, 128, 80),
                ForeColor = Color.White,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Location = new Point(30, 210),
                Size = new Size(340, 44),
                Visible = false
            };
            pickDirButton.FlatAppearance.BorderSize = 0;
            pickDirButton.Click += delegate { PromptSelectYingceFolderAndStart(); };

            retryButton = new Button
            {
                Text = "🔄 重试启动",
                Font = new Font("Microsoft YaHei UI", 9.8f),
                BackColor = Color.FromArgb(236, 244, 239),
                ForeColor = Color.FromArgb(24, 88, 58),
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Location = new Point(386, 210),
                Size = new Size(130, 44),
                Visible = false
            };
            retryButton.FlatAppearance.BorderColor = Color.FromArgb(154, 198, 174);
            retryButton.Click += delegate { Task ignored = EnsureStartedAsync(true); };

            card.Controls.AddRange(new Control[] { overlayTitle, overlayDesc, pickDirButton, retryButton });
            overlayPanel.Controls.Add(card);
            overlayPanel.Resize += delegate
            {
                if (!overlayPanel.IsDisposed)
                {
                    card.Location = new Point(
                        Math.Max(16, (overlayPanel.ClientSize.Width - card.Width) / 2),
                        Math.Max(16, (overlayPanel.ClientSize.Height - card.Height) / 2));
                }
            };

            stagePanel.Controls.Add(webView);
            stagePanel.Controls.Add(overlayPanel);
            overlayPanel.BringToFront();

            Controls.Add(stagePanel);
            Controls.Add(topBar);
        }

        private static Button CreateHeaderButton(string text, int width, bool primary)
        {
            var btn = new Button
            {
                Text = text,
                Width = width,
                Height = 28,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Margin = new Padding(6, 0, 0, 0),
                Font = new Font("Microsoft YaHei UI", 8.8f, primary ? FontStyle.Bold : FontStyle.Regular),
                BackColor = primary ? Color.FromArgb(244, 176, 74) : Color.FromArgb(35, 32, 44),
                ForeColor = primary ? Color.FromArgb(29, 20, 8) : Color.FromArgb(240, 234, 224)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(72, 64, 86);
            return btn;
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            standaloneMode = isStandalone;
            topBar.Visible = isStandalone;
            popoutButton.Text = isStandalone ? "⤵ 停靠回工作台" : "🗗 独立大窗";
        }

        private string huahuaCoreOrigin = "";
        private string huahuaAuthToken = "";
        private string huahuaUserId = "";
        private string huahuaTeamId = "";

        public void SyncHuahuaSession(string coreOrigin, string authToken, string userId, string teamId)
        {
            if (!string.IsNullOrWhiteSpace(coreOrigin)) huahuaCoreOrigin = coreOrigin.Trim();
            huahuaAuthToken = authToken ?? "";
            huahuaUserId = userId ?? "";
            huahuaTeamId = teamId ?? "";

            Stream stdin = hostStdinStream;
            if (stdin != null && hostProcess != null && !hostProcess.HasExited)
            {
                try
                {
                    var payload = new Dictionary<string, object>();
                    payload["coreOrigin"] = huahuaCoreOrigin;
                    payload["token"] = huahuaAuthToken;
                    payload["userId"] = huahuaUserId;
                    payload["teamId"] = huahuaTeamId;
                    byte[] cmdBytes = Encoding.UTF8.GetBytes("auth " + JsonHelper.Stringify(payload) + "\n");
                    stdin.Write(cmdBytes, 0, cmdBytes.Length);
                    stdin.Flush();
                }
                catch { }
            }
        }

        private static string GetYingceDataDir(string resolvedYingceDir)
        {
            string envData = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
            if (!string.IsNullOrWhiteSpace(envData))
            {
                return Path.Combine(envData.Trim(), "YingceCanvas");
            }
            // If user installed Yingce 1.3.20–1.3.23 via official install.ps1 (%LOCALAPPDATA%\YingceCanvas\versions\<ver>),
            // reuse its parent %LOCALAPPDATA%\YingceCanvas so existing projects, skills, and assets stay intact!
            if (!string.IsNullOrEmpty(resolvedYingceDir))
            {
                try
                {
                    string parent = Path.GetDirectoryName(resolvedYingceDir);
                    if (!string.IsNullOrEmpty(parent) && string.Equals(Path.GetFileName(parent), "versions", StringComparison.OrdinalIgnoreCase))
                    {
                        string installRoot = Path.GetDirectoryName(parent);
                        if (!string.IsNullOrEmpty(installRoot) && Directory.Exists(Path.Combine(installRoot, "data")))
                        {
                            return installRoot;
                        }
                    }
                }
                catch { }
            }
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string v6Dir = Path.Combine(localApp, "HuahuaToolboxV6", "YingceCanvas");
            string legacyDir = Path.Combine(localApp, "HuahuaToolbox", "YingceCanvas");
            if (!Directory.Exists(v6Dir) && Directory.Exists(legacyDir))
            {
                return legacyDir;
            }
            return v6Dir;
        }

        private void ShowOverlay(string title, string desc, bool showPick, bool showRetry)
        {
            if (IsDisposed) return;
            overlayTitle.Text = title;
            overlayDesc.Text = desc;
            pickDirButton.Visible = showPick;
            retryButton.Visible = showRetry;
            overlayPanel.Visible = true;
            overlayPanel.BringToFront();
        }

        public void PromptSelectYingceFolderAndStart()
        {
            FolderPickResult res = NativeAppsLauncher.PickRuntimeFolder(FindForm(), "yingce");
            if (res.Cancelled) return;
            if (!res.Ok)
            {
                MessageBox.Show(FindForm(), res.Error, "影策目录校验失败", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                return;
            }
            if (onYingcePathLinked != null) onYingcePathLinked(res.Path);
            StopHostProcess();
            bootStarted = false;
            Task ignored = EnsureStartedAsync(true);
        }

        public async Task EnsureStartedAsync(bool forceRestart)
        {
            if (IsDisposed || booting) return;
            if (!forceRestart && bootStarted && IsEngineReady)
            {
                return;
            }
            if (forceRestart)
            {
                StopHostProcess();
            }

            booting = true;
            bootStarted = true;
            try
            {
                string hostScript = RuntimeLinksStore.ResolveYingceHostScript(baseDir);
                if (string.IsNullOrEmpty(hostScript) || !File.Exists(hostScript))
                {
                    titleLabel.Text = "✦ 影策个人版 · 缺少宿主引导脚本 host-v3.cjs";
                    ShowOverlay(
                        "⚠ 缺少影策启动引导脚本（tools\\yingce-host\\host-v3.cjs）",
                        "未能在工具箱目录找到 host-v3.cjs，请确认工具箱安装完整。",
                        false, true);
                    return;
                }

                string yingceDir = RuntimeLinksStore.ResolveYingceDir(baseDir);
                if (string.IsNullOrEmpty(yingceDir))
                {
                    titleLabel.Text = "✦ 影策个人版 · 待关联本机目录";
                    ShowOverlay(
                        "✦ 尚未检测到本机影策个人版目录",
                        "花花工具箱支持免重装直接嵌入原版影策个人版（无限画布）。\n\n" +
                        "系统已自动扫描应用目录、历史目录与环境变量 HUAHUA_YINGCE_DIR，暂未发现本机影策运行时。\n" +
                        "请点击下方按钮选择本地影策目录（包含 runtime\\node\\node.exe 与 runtime\\canvas-backend.exe），或配置环境变量 HUAHUA_YINGCE_DIR，选完立即保存并启动！",
                        true, true);
                    return;
                }

                activeYingceDir = yingceDir;
                string nodeExe = Path.Combine(yingceDir, "runtime", "node", "node.exe");
                if (!File.Exists(nodeExe))
                {
                    ShowOverlay(
                        "⚠ 影策目录缺少 Node 运行时",
                        "在 " + yingceDir + " 中未找到 runtime\\node\\node.exe，请重新选择完整的影策个人版目录。",
                        true, true);
                    return;
                }

                string dataDir = GetYingceDataDir(yingceDir);
                Directory.CreateDirectory(dataDir);

                titleLabel.Text = "✦ 影策 1.3.23 · 正在启动官方算力联动引擎…";
                ShowOverlay(
                    "✦ 正在启动影策 1.3.23 无限画布（官方 API 统一计费）…",
                    "运行目录：" + yingceDir + "\n数据目录：" + dataDir + "\n\n正在拉起本地画布后端、语音识别服务与花花官方算力网关代理，通常耗时 3~15 秒…",
                    false, false);

                var psi = new ProcessStartInfo(nodeExe)
                {
                    WorkingDirectory = yingceDir,
                    UseShellExecute = false,
                    CreateNoWindow = true,
                    RedirectStandardInput = true,
                    RedirectStandardOutput = true,
                    RedirectStandardError = true,
                    StandardOutputEncoding = Encoding.UTF8,
                    StandardErrorEncoding = Encoding.UTF8,
                    Arguments = "\"" + hostScript + "\" \"" + yingceDir + "\" \"" + dataDir + "\" 0"
                };
                psi.EnvironmentVariables.Remove("ELECTRON_RUN_AS_NODE");
                if (!string.IsNullOrWhiteSpace(huahuaCoreOrigin)) psi.EnvironmentVariables["HUAHUA_CORE_ORIGIN"] = huahuaCoreOrigin;
                if (!string.IsNullOrWhiteSpace(huahuaAuthToken)) psi.EnvironmentVariables["HUAHUA_AUTH_TOKEN"] = huahuaAuthToken;
                if (!string.IsNullOrWhiteSpace(huahuaUserId)) psi.EnvironmentVariables["HUAHUA_USER_ID"] = huahuaUserId;
                if (!string.IsNullOrWhiteSpace(huahuaTeamId)) psi.EnvironmentVariables["HUAHUA_TEAM_ID"] = huahuaTeamId;

                hostProcess = Process.Start(psi);
                if (hostProcess == null)
                {
                    throw new InvalidOperationException("无法启动影策本地 Node 宿主进程。");
                }
                // Hold the raw BaseStream without writing/flushing any StreamWriter UTF-8 BOM preamble.
                hostStdinStream = hostProcess.StandardInput.BaseStream;

                var stderrBuf = new StringBuilder();
                hostProcess.ErrorDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (!string.IsNullOrEmpty(e.Data))
                    {
                        lock (stderrBuf)
                        {
                            if (stderrBuf.Length < 4096) stderrBuf.AppendLine(e.Data);
                        }
                    }
                };
                hostProcess.BeginErrorReadLine();

                // Continuously drain stdout via BeginOutputReadLine so the Windows 4KB pipe never deadlocks.
                var handshakeTcs = new TaskCompletionSource<string>();
                hostProcess.OutputDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (e.Data == null)
                    {
                        handshakeTcs.TrySetResult(null);
                        return;
                    }
                    if (!handshakeTcs.Task.IsCompleted && !string.IsNullOrWhiteSpace(e.Data))
                    {
                        handshakeTcs.TrySetResult(e.Data);
                    }
                };
                hostProcess.BeginOutputReadLine();

                Task<string> lineTask = handshakeTcs.Task;
                Task finished = await Task.WhenAny(lineTask, Task.Delay(90000));
                if (finished != lineTask)
                {
                    throw new TimeoutException("影策本地服务启动超时（超过 90 秒）。");
                }

                string line = await lineTask;
                if (IsDisposed)
                {
                    StopHostProcess();
                    return;
                }
                if (string.IsNullOrWhiteSpace(line))
                {
                    string errText;
                    lock (stderrBuf) { errText = stderrBuf.ToString().Trim(); }
                    throw new InvalidOperationException("影策本地服务未返回就绪地址：" + errText);
                }

                Dictionary<string, object> info = JsonHelper.ParseObject(line);
                string origin = JsonHelper.GetString(info, "origin", "");
                string cookieVal = JsonHelper.GetString(info, "cookie", "");
                string cookieName = JsonHelper.GetString(info, "cookieName", "huahua_yingce");

                Uri localUri;
                if (!Uri.TryCreate(origin, UriKind.Absolute, out localUri) ||
                    !string.Equals(localUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                    !string.Equals(localUri.Host, "127.0.0.1", StringComparison.OrdinalIgnoreCase) ||
                    localUri.Port < 1024)
                {
                    throw new InvalidOperationException("影策本地服务地址不合法（未满足 127.0.0.1 环回安全约束）：" + origin);
                }
                activeOrigin = origin;

                string profileDir = Path.Combine(dataDir, "webview-profile");
                CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, profileDir, null);
                if (IsDisposed) return;

                await webView.EnsureCoreWebView2Async(env);
                if (IsDisposed) return;

                CoreWebView2 core = webView.CoreWebView2;
                core.Settings.AreHostObjectsAllowed = false;
                core.Settings.IsWebMessageEnabled = false;

                CoreWebView2Cookie cookie = core.CookieManager.CreateCookie(cookieName, cookieVal, "127.0.0.1", "/");
                cookie.IsHttpOnly = true;
                cookie.SameSite = CoreWebView2CookieSameSiteKind.Strict;
                core.CookieManager.AddOrUpdateCookie(cookie);

                core.NavigationStarting -= OnYingceNavigationStarting;
                core.NavigationStarting += OnYingceNavigationStarting;
                core.NewWindowRequested -= OnYingceNewWindowRequested;
                core.NewWindowRequested += OnYingceNewWindowRequested;
                core.NavigationCompleted -= OnYingceNavigationCompleted;
                core.NavigationCompleted += OnYingceNavigationCompleted;

                titleLabel.Text = "✦ 影策个人版 · 无限画布已就绪 (" + activeOrigin + ")";
                core.Navigate(activeOrigin + "/canvas");
            }
            catch (Exception ex)
            {
                StopHostProcess();
                if (!IsDisposed)
                {
                    titleLabel.Text = "✦ 影策个人版 · 启动失败";
                    ShowOverlay(
                        "⚠ 影策个人版启动遇到问题",
                        ex.Message + "\n\n您可以点击「重试启动」，或点击「选择本地影策目录」重新关联完整目录。",
                        true, true);
                }
            }
            finally
            {
                booting = false;
            }
        }

        private void OnYingceNavigationStarting(object sender, CoreWebView2NavigationStartingEventArgs e)
        {
            Uri uri;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out uri) &&
                string.Equals(uri.GetLeftPart(UriPartial.Authority), activeOrigin, StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            e.Cancel = true;
        }

        private static void OnYingceNewWindowRequested(object sender, CoreWebView2NewWindowRequestedEventArgs e)
        {
            e.Handled = true;
            Uri uri;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out uri) &&
                (string.Equals(uri.Scheme, "https", StringComparison.OrdinalIgnoreCase) ||
                 string.Equals(uri.Scheme, "http", StringComparison.OrdinalIgnoreCase)))
            {
                try { Process.Start(new ProcessStartInfo(uri.AbsoluteUri) { UseShellExecute = true }); } catch { }
            }
        }

        private void OnYingceNavigationCompleted(object sender, CoreWebView2NavigationCompletedEventArgs e)
        {
            if (IsDisposed) return;
            if (e.IsSuccess)
            {
                overlayPanel.Visible = false;
            }
            else
            {
                ShowOverlay(
                    "⚠ 影策页面加载失败",
                    "本地画布页面未能成功加载（状态：" + e.WebErrorStatus + "），请点击重试或刷新画布。",
                    true, true);
            }
        }

        public void StopHostProcess()
        {
            activeOrigin = "";
            Stream stdinStream = hostStdinStream;
            hostStdinStream = null;
            if (stdinStream != null)
            {
                try
                {
                    byte[] quitBytes = Encoding.ASCII.GetBytes("quit\n");
                    stdinStream.Write(quitBytes, 0, quitBytes.Length);
                    stdinStream.Flush();
                }
                catch { }
                try { stdinStream.Close(); stdinStream.Dispose(); } catch { }
            }

            Process proc = hostProcess;
            hostProcess = null;
            if (proc == null) return;
            try
            {
                try { proc.CancelOutputRead(); } catch { }
                try { proc.CancelErrorRead(); } catch { }
                if (!proc.HasExited && !proc.WaitForExit(1500))
                {
                    try { proc.Kill(); } catch { }
                }
            }
            catch { }
            finally
            {
                try { proc.Dispose(); } catch { }
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                StopHostProcess();
                if (webView != null)
                {
                    try { webView.Dispose(); } catch { }
                }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Coordinates the persistent YingceWorkspacePanel between docked overlay mode inside StudioShellForm
    /// and a detached standalone window while keeping the Node/Go/Whisper backend warm.
    /// </summary>
    internal sealed class YingceHostController : IDisposable
    {
        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private readonly Action<string> onPathLinked;
        private readonly Action<string, bool> onOverlayStateChanged;
        private YingceWorkspacePanel panel;
        private Form standaloneForm;
        private bool isDocked;
        private Rectangle lastDockBounds = Rectangle.Empty;

        public YingceHostController(
            StudioShellForm shell,
            string appBaseDir,
            Action<string> pathLinkedCallback,
            Action<string, bool> overlayStateChangedCallback)
        {
            ownerShell = shell;
            baseDir = appBaseDir;
            onPathLinked = pathLinkedCallback;
            onOverlayStateChanged = overlayStateChangedCallback;
        }

        public YingceHostController(StudioShellForm shell, string appBaseDir, Action<string> pathLinkedCallback)
            : this(shell, appBaseDir, pathLinkedCallback, null)
        {
        }

        private void NotifyOverlayState(string mode, bool visible)
        {
            if (onOverlayStateChanged != null)
            {
                try { onOverlayStateChanged(mode, visible); } catch { }
            }
        }

        private YingceWorkspacePanel EnsurePanel()
        {
            if (panel == null || panel.IsDisposed)
            {
                panel = new YingceWorkspacePanel(baseDir, ToggleDockWindowMode, onPathLinked);
                panel.SyncHuahuaSession(coreOrigin, authToken, userId, teamId);
            }
            return panel;
        }

        private string coreOrigin = "";
        private string authToken = "";
        private string userId = "";
        private string teamId = "";

        public void SyncSession(string origin, string token, string uid, string tid)
        {
            if (!string.IsNullOrWhiteSpace(origin)) coreOrigin = origin.Trim();
            authToken = token ?? "";
            userId = uid ?? "";
            teamId = tid ?? "";
            if (panel != null && !panel.IsDisposed)
            {
                panel.SyncHuahuaSession(coreOrigin, authToken, userId, teamId);
            }
        }

        public async Task OpenAsync(string mode, Rectangle dockBounds)
        {
            if (ownerShell.IsDisposed) return;
            YingceWorkspacePanel p = EnsurePanel();
            bool openWindow = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);

            if (openWindow)
            {
                AttachToStandaloneWindow(p);
            }
            else
            {
                AttachDocked(p, dockBounds);
            }
            await p.EnsureStartedAsync(false);
        }

        public void UpdateDockBounds(Rectangle dockBounds)
        {
            if (dockBounds.Width <= 0 || dockBounds.Height <= 0) return;
            lastDockBounds = ClampToShellClient(dockBounds);
            if (isDocked && panel != null && !panel.IsDisposed && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Bounds = lastDockBounds;
            }
        }

        public void HideDock()
        {
            if (panel != null && !panel.IsDisposed && isDocked && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Visible = false;
            }
        }

        private void ToggleDockWindowMode()
        {
            if (panel == null || panel.IsDisposed) return;
            if (isDocked)
            {
                AttachToStandaloneWindow(panel);
                NotifyOverlayState("window", true);
            }
            else
            {
                Rectangle target = !lastDockBounds.IsEmpty
                    ? lastDockBounds
                    : new Rectangle(240, 56, Math.Max(400, ownerShell.ClientSize.Width - 240), Math.Max(300, ownerShell.ClientSize.Height - 56));
                AttachDocked(panel, target);
                NotifyOverlayState("dock", true);
            }
        }

        private void AttachDocked(YingceWorkspacePanel p, Rectangle bounds)
        {
            if (standaloneForm != null && !standaloneForm.IsDisposed)
            {
                if (ReferenceEquals(p.Parent, standaloneForm))
                {
                    standaloneForm.Controls.Remove(p);
                }
                standaloneForm.Hide();
            }

            Rectangle rect = ClampToShellClient(bounds);
            lastDockBounds = rect;
            p.Dock = DockStyle.None;
            p.Bounds = rect;
            p.SetStandaloneMode(false);

            if (!ReferenceEquals(p.Parent, ownerShell))
            {
                ownerShell.Controls.Add(p);
            }
            p.Visible = true;
            p.BringToFront();
            isDocked = true;
        }

        private void AttachToStandaloneWindow(YingceWorkspacePanel p)
        {
            if (ReferenceEquals(p.Parent, ownerShell))
            {
                ownerShell.Controls.Remove(p);
            }
            isDocked = false;

            if (standaloneForm == null || standaloneForm.IsDisposed)
            {
                Rectangle wa = Screen.FromPoint(Cursor.Position).WorkingArea;
                if (wa.Width <= 0 || wa.Height <= 0)
                {
                    wa = Screen.PrimaryScreen != null ? Screen.PrimaryScreen.WorkingArea : new Rectangle(0, 0, 1440, 900);
                }
                int formW = Math.Max(900, Math.Min(1440, wa.Width - 36));
                int formH = Math.Max(600, Math.Min(900, wa.Height - 36));

                standaloneForm = new Form
                {
                    Text = "✦ 影策个人版 · 无限画布（独立大窗）",
                    Size = new Size(formW, formH),
                    MinimumSize = new Size(Math.Min(960, formW), Math.Min(620, formH)),
                    StartPosition = FormStartPosition.CenterScreen,
                    ShowInTaskbar = true,
                    BackColor = Color.FromArgb(16, 15, 20)
                };
                if (ownerShell.Icon != null) standaloneForm.Icon = ownerShell.Icon;
                standaloneForm.FormClosing += delegate(object s, FormClosingEventArgs e)
                {
                    if (!ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                    {
                        e.Cancel = true;
                        standaloneForm.Hide();
                        NotifyOverlayState("window", false);
                    }
                };
            }

            p.Dock = DockStyle.Fill;
            p.SetStandaloneMode(true);
            if (!ReferenceEquals(p.Parent, standaloneForm))
            {
                standaloneForm.Controls.Add(p);
            }
            p.Visible = true;

            if (!standaloneForm.Visible) standaloneForm.Show();
            if (standaloneForm.WindowState == FormWindowState.Minimized) standaloneForm.WindowState = FormWindowState.Normal;
            standaloneForm.BringToFront();
            standaloneForm.Activate();
        }

        private Rectangle ClampToShellClient(Rectangle raw)
        {
            int cw = Math.Max(320, ownerShell.ClientSize.Width);
            int ch = Math.Max(240, ownerShell.ClientSize.Height);
            if (raw.Width < 100 || raw.Height < 100)
            {
                return new Rectangle(240, 56, Math.Max(320, cw - 240), Math.Max(240, ch - 56));
            }
            int x = Math.Max(0, Math.Min(cw - 120, raw.X));
            int y = Math.Max(0, Math.Min(ch - 120, raw.Y));
            int w = Math.Max(120, Math.Min(cw - x, raw.Width));
            int h = Math.Max(120, Math.Min(ch - y, raw.Height));
            return new Rectangle(x, y, w, h);
        }

        public void Dispose()
        {
            if (panel != null)
            {
                try
                {
                    panel.StopHostProcess();
                    panel.Dispose();
                }
                catch { }
                panel = null;
            }
            if (standaloneForm != null)
            {
                try
                {
                    if (!standaloneForm.IsDisposed) standaloneForm.Close();
                    standaloneForm.Dispose();
                }
                catch { }
                standaloneForm = null;
            }
        }
    }
}
