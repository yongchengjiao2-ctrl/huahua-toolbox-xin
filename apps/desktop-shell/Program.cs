using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Drawing.Text;
using System.Globalization;
using System.IO;
using System.Net;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

[assembly: AssemblyTitle("花花工具箱")]
[assembly: AssemblyDescription("花花工具箱 · 本机与云端双模协作桌面终端（Windows 原生免依赖版）")]
[assembly: AssemblyCompany("Huahua Studio")]
[assembly: AssemblyProduct("花花工具箱")]
[assembly: AssemblyCopyright("Copyright © 2026 Huahua Studio")]
[assembly: AssemblyVersion("6.0.0.0")]
[assembly: AssemblyFileVersion("6.0.0.0")]

namespace HuahuaToolboxV6
{
    internal static class JsonHelper
    {
        private static JavaScriptSerializer CreateSerializer()
        {
            var s = new JavaScriptSerializer();
            s.MaxJsonLength = int.MaxValue;
            return s;
        }

        public static string Serialize(object value)
        {
            return CreateSerializer().Serialize(value);
        }

        public static Dictionary<string, object> ParseObject(string rawJson)
        {
            if (string.IsNullOrWhiteSpace(rawJson)) return null;
            var serializer = CreateSerializer();
            object parsed = serializer.DeserializeObject(rawJson);
            string nested = parsed as string;
            if (!string.IsNullOrWhiteSpace(nested))
            {
                parsed = serializer.DeserializeObject(nested);
            }
            return parsed as Dictionary<string, object>;
        }

        public static string GetString(Dictionary<string, object> dict, string key, string fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            string s = Convert.ToString(val, CultureInfo.InvariantCulture);
            return s != null ? s : fallback;
        }

        public static bool GetBool(Dictionary<string, object> dict, string key, bool fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            if (val is bool) return (bool)val;
            bool parsed;
            if (bool.TryParse(Convert.ToString(val, CultureInfo.InvariantCulture), out parsed))
                return parsed;
            return fallback;
        }

        public static int GetInt(Dictionary<string, object> dict, string key, int fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            if (val is int) return (int)val;
            if (val is long) return (int)(long)val;
            if (val is double) return (int)Math.Round((double)val);
            if (val is decimal) return (int)Math.Round((decimal)val);
            int parsed;
            if (int.TryParse(Convert.ToString(val, CultureInfo.InvariantCulture), NumberStyles.Integer, CultureInfo.InvariantCulture, out parsed))
                return parsed;
            return fallback;
        }

        public static double GetDouble(Dictionary<string, object> dict, string key, double fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            if (val is double) return (double)val;
            if (val is float) return (double)(float)val;
            if (val is decimal) return (double)(decimal)val;
            if (val is int) return (double)(int)val;
            if (val is long) return (double)(long)val;
            double parsed;
            if (double.TryParse(Convert.ToString(val, CultureInfo.InvariantCulture), NumberStyles.Float, CultureInfo.InvariantCulture, out parsed))
                return parsed;
            return fallback;
        }

        public static Dictionary<string, object> GetObject(Dictionary<string, object> dict, string key)
        {
            if (dict == null || key == null) return null;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return null;
            return val as Dictionary<string, object>;
        }
    }

    internal static class Program
    {
        [DllImport("user32.dll", SetLastError = true)]
        private static extern bool SetProcessDpiAwarenessContext(IntPtr dpiFlag);

        [DllImport("shcore.dll", SetLastError = true)]
        private static extern int SetProcessDpiAwareness(int awareness);

        [DllImport("user32.dll", SetLastError = true)]
        private static extern bool SetProcessDPIAware();

        private static void EnablePerMonitorDpiAwareness()
        {
            try
            {
                // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
                if (SetProcessDpiAwarenessContext(new IntPtr(-4))) return;
            }
            catch { }
            try
            {
                // PROCESS_PER_MONITOR_DPI_AWARE = 2
                if (SetProcessDpiAwareness(2) == 0) return;
            }
            catch { }
            try
            {
                SetProcessDPIAware();
            }
            catch { }
        }

        [STAThread]
        private static void Main(string[] args)
        {
            try
            {
                // Enable TLS 1.2 (3072) on all Windows 10/11 .NET Framework 4.8 systems for WebView2 bootstrapper downloads
                ServicePointManager.SecurityProtocol |= (SecurityProtocolType)3072;
            }
            catch { }

            EnablePerMonitorDpiAwareness();
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);

            using (var shell = new StudioShellForm(args))
            {
                Application.Run(shell);
            }
        }
    }

    internal sealed class StudioShellForm : Form
    {
        private const string DefaultWindowTitle = "花花工具箱";
        private const string WebView2BootstrapperUrl = "https://go.microsoft.com/fwlink/p/?LinkId=2124703";
        private const uint FLASHW_STOP = 0;
        private const uint FLASHW_TRAY = 0x00000002;
        private const uint FLASHW_TIMERNOFG = 0x0000000C;

        [StructLayout(LayoutKind.Sequential)]
        private struct FLASHWINFO
        {
            public uint cbSize;
            public IntPtr hwnd;
            public uint dwFlags;
            public uint uCount;
            public uint dwTimeout;
        }

        [DllImport("user32.dll")]
        private static extern bool FlashWindowEx(ref FLASHWINFO pwfi);

        [DllImport("user32.dll")]
        private static extern IntPtr GetForegroundWindow();

        private WebView2 webView;
        private Panel fallbackPanel;
        private NotifyIcon trayIcon;
        private readonly Label bootStatus;
        private readonly string[] launchArgs;
        private Process coreProcess;
        private StreamWriter coreStdin;
        private readonly object coreLogLock = new object();
        private int coreLogLinesWritten;
        private bool taskbarFlashing;
        private bool shellClosing;
        private string coreOrigin = "";
        private string activeTargetUrl = "";
        private string activeDataRoot = "";
        private string runtimeStateFilePath = "";
        private string resolvedNativeMachineId = "";
        private CoreWebView2Environment sharedWebViewEnv;
        private DesktopPetOverlayForm petOverlay;
        private StandaloneChildWebForm standaloneChatForm;
        private readonly Dictionary<string, StandaloneChildWebForm> detachedToolForms =
            new Dictionary<string, StandaloneChildWebForm>(StringComparer.OrdinalIgnoreCase);
        private ChatToastForm activeChatToast;
        private YingceHostController yingceHost;
        private Browser831HostController browser831Host;

        public bool IsShellClosing
        {
            get { return shellClosing; }
        }

        public StudioShellForm(string[] args)
        {
            launchArgs = args != null ? args : new string[0];
            Text = DefaultWindowTitle;
            StartPosition = FormStartPosition.CenterScreen;
            MinimumSize = new Size(1120, 720);
            Size = new Size(1440, 900);
            BackColor = Color.FromArgb(236, 246, 238);
            try
            {
                Icon appIcon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
                if (appIcon != null) Icon = appIcon;
            }
            catch { }

            bootStatus = new Label
            {
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleCenter,
                Font = new Font("Microsoft YaHei UI", 12f, FontStyle.Regular),
                ForeColor = Color.FromArgb(24, 42, 32),
                BackColor = Color.FromArgb(236, 246, 238),
                Text = "❀ 正在启动花花工具箱本机微内核…"
            };
            Controls.Add(bootStatus);

            Activated += delegate { StopTaskbarFlash(); };
            Shown += async delegate { await BootLocalCoreAndWebViewAsync(); };
            FormClosing += delegate
            {
                shellClosing = true;
                CleanupRuntimeStateFile();
                DisposeTrayIcon();
                DismissChatToast();
                DisposeNativeHosts();
                DisposeChildWindows();
                DisposeDesktopPet();
                StopTaskbarFlash();
                StopCoreProcess();
            };
        }

        private async Task BootLocalCoreAndWebViewAsync()
        {
            try
            {
                string baseDir = AppDomain.CurrentDomain.BaseDirectory;
                string envDataDir = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
                string dataRoot = !string.IsNullOrWhiteSpace(envDataDir)
                    ? envDataDir.Trim()
                    : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolboxV6");
                Directory.CreateDirectory(dataRoot);
                activeDataRoot = dataRoot;

                string engineExe = ResolveCoreEnginePath(baseDir);
                string webDir = ResolveWebAssetsPath(baseDir);
                string cliMachineId = ResolveMachineIdArg(launchArgs);
                string machineArg = !string.IsNullOrWhiteSpace(cliMachineId)
                    ? string.Format(CultureInfo.InvariantCulture, " --machine-id \"{0}\"", cliMachineId.Trim())
                    : "";

                // Bind 127.0.0.1:0 in explicit local mode with --watch-stdin so core-engine auto-exits if shell closes or crashes
                var psi = new ProcessStartInfo(engineExe)
                {
                    Arguments = string.Format(
                        CultureInfo.InvariantCulture,
                        "--mode local --watch-stdin --addr 127.0.0.1:0 --data-dir \"{0}\" --web-dir \"{1}\"{2}",
                        Path.Combine(dataRoot, "data"),
                        webDir,
                        machineArg),
                    WorkingDirectory = baseDir,
                    UseShellExecute = false,
                    CreateNoWindow = true,
                    RedirectStandardInput = true,
                    RedirectStandardOutput = true,
                    RedirectStandardError = true,
                    StandardOutputEncoding = Encoding.UTF8,
                    StandardErrorEncoding = Encoding.UTF8
                };

                coreProcess = Process.Start(psi);
                if (coreProcess == null)
                    throw new InvalidOperationException("无法启动 core-engine 本机服务进程。");

                coreStdin = coreProcess.StandardInput;
                var errBuf = new StringBuilder();
                coreProcess.ErrorDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (!string.IsNullOrEmpty(e.Data))
                    {
                        lock (errBuf)
                        {
                            if (errBuf.Length < 4096)
                                errBuf.AppendLine(e.Data);
                        }
                        AppendCoreLogLine("STDERR", e.Data);
                    }
                };
                coreProcess.BeginErrorReadLine();

                // P1-08: Capture first handshake line via OutputDataReceived + BeginOutputReadLine
                // and continuously drain all subsequent stdout output so the Windows 4KB pipe never blocks.
                var handshakeTcs = new TaskCompletionSource<string>();
                coreProcess.OutputDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (e.Data == null)
                    {
                        handshakeTcs.TrySetResult(null);
                        return;
                    }
                    if (!handshakeTcs.Task.IsCompleted && !string.IsNullOrWhiteSpace(e.Data))
                    {
                        if (handshakeTcs.TrySetResult(e.Data))
                            return;
                    }
                    AppendCoreLogLine("STDOUT", e.Data);
                };
                coreProcess.BeginOutputReadLine();

                Task<string> lineTask = handshakeTcs.Task;
                Task finished = await Task.WhenAny(lineTask, Task.Delay(15000));
                if (finished != lineTask)
                    throw new TimeoutException("本机微内核启动超时。");

                string handshakeLine = await lineTask;
                if (string.IsNullOrWhiteSpace(handshakeLine))
                {
                    string errText;
                    lock (errBuf)
                    {
                        errText = errBuf.ToString();
                    }
                    throw new InvalidOperationException("本机微内核未返回握手信息：" + errText);
                }

                Dictionary<string, object> hs = JsonHelper.ParseObject(handshakeLine);
                string origin = JsonHelper.GetString(hs, "origin", "");
                string nativeMachineId = JsonHelper.GetString(hs, "machineId", "");

                Uri uri;
                if (!Uri.TryCreate(origin, UriKind.Absolute, out uri) ||
                    !string.Equals(uri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                    !string.Equals(uri.Host, "127.0.0.1", StringComparison.OrdinalIgnoreCase) ||
                    uri.IsDefaultPort || uri.Port <= 0)
                {
                    throw new InvalidOperationException("微内核地址异常（未满足 127.0.0.1 本机环回安全约束）：" + origin);
                }

                coreOrigin = ExtractNormalizedOrigin(uri);
                resolvedNativeMachineId = nativeMachineId;

                string targetUrl = uri.ToString();
                string remotePreset = ResolveRemoteUrlArg(launchArgs);
                if (string.IsNullOrWhiteSpace(remotePreset))
                {
                    remotePreset = Environment.GetEnvironmentVariable("HUAHUA_REMOTE_URL");
                }
                if (!string.IsNullOrWhiteSpace(remotePreset))
                {
                    targetUrl = targetUrl.TrimEnd('/') + "/?remoteServer=" + Uri.EscapeDataString(remotePreset.Trim());
                }
                activeTargetUrl = targetUrl;

                string wv2Version = DetectWebView2RuntimeVersion(baseDir, launchArgs);
                WriteRuntimeStateFile(dataRoot, wv2Version);

                if (string.IsNullOrEmpty(wv2Version))
                {
                    ShowWebView2FallbackWizard(targetUrl, dataRoot, baseDir, null);
                    return;
                }

                await MountEmbeddedWebViewAsync(targetUrl, dataRoot, baseDir);
            }
            catch (Exception ex)
            {
                bootStatus.Text = "启动遇到问题：\n" + ex.Message;
            }
        }

        private void WriteRuntimeStateFile(string dataRoot, string wv2Version)
        {
            try
            {
                runtimeStateFilePath = Path.Combine(dataRoot, "shell-runtime.json");
                var stateObj = new Dictionary<string, object>
                {
                    { "shellPid", Process.GetCurrentProcess().Id },
                    { "enginePid", coreProcess != null && !coreProcess.HasExited ? coreProcess.Id : 0 },
                    { "origin", coreOrigin },
                    { "targetUrl", activeTargetUrl },
                    { "machineId", resolvedNativeMachineId },
                    { "webview2Available", !string.IsNullOrEmpty(wv2Version) },
                    { "webview2Version", wv2Version ?? "" },
                    { "clrRuntimeVersion", Environment.Version.ToString() },
                    { "startedAtUtc", DateTime.UtcNow.ToString("o", CultureInfo.InvariantCulture) }
                };
                File.WriteAllText(runtimeStateFilePath, JsonHelper.Serialize(stateObj), new UTF8Encoding(false));
            }
            catch { }
        }

        private void CleanupRuntimeStateFile()
        {
            if (string.IsNullOrEmpty(runtimeStateFilePath)) return;
            try
            {
                if (File.Exists(runtimeStateFilePath))
                    File.Delete(runtimeStateFilePath);
            }
            catch { }
        }

        private static string DetectWebView2RuntimeVersion(string baseDir, string[] args)
        {
            if (HasSwitchArg(args, "--simulate-no-webview2") ||
                string.Equals(Environment.GetEnvironmentVariable("HUAHUA_SIMULATE_NO_WEBVIEW2"), "1", StringComparison.OrdinalIgnoreCase))
            {
                return "";
            }

            string[] loaderDirs = new[]
            {
                baseDir,
                Path.Combine(baseDir, "x64")
            };

            foreach (string dir in loaderDirs)
            {
                if (string.IsNullOrEmpty(dir) || !Directory.Exists(dir)) continue;
                try
                {
                    if (File.Exists(Path.Combine(dir, "WebView2Loader.dll")))
                    {
                        CoreWebView2Environment.SetLoaderDllFolderPath(dir);
                    }
                }
                catch { }

                try
                {
                    string ver = CoreWebView2Environment.GetAvailableBrowserVersionString(null);
                    if (!string.IsNullOrWhiteSpace(ver) && ver != "0.0.0.0")
                    {
                        return ver;
                    }
                }
                catch (WebView2RuntimeNotFoundException)
                {
                    return "";
                }
                catch { }
            }
            return "";
        }

        private async Task MountEmbeddedWebViewAsync(string targetUrl, string dataRoot, string baseDir)
        {
            try
            {
                if (fallbackPanel != null)
                {
                    Controls.Remove(fallbackPanel);
                    fallbackPanel.Dispose();
                    fallbackPanel = null;
                }

                if (webView == null)
                {
                    webView = new WebView2 { Dock = DockStyle.Fill, Visible = false };
                    Controls.Add(webView);
                    webView.BringToFront();
                }

                bootStatus.Visible = true;
                bootStatus.BringToFront();
                bootStatus.Text = "❀ 正在加载花花工具箱创作工作台…";

                string profileDir = Path.Combine(dataRoot, "webview-profile");
                CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, profileDir, null);
                sharedWebViewEnv = env;
                await webView.EnsureCoreWebView2Async(env);
                await ConfigureWebViewBridgeAsync(webView.CoreWebView2);
                webView.CoreWebView2.NavigationCompleted += delegate(object sender, CoreWebView2NavigationCompletedEventArgs e)
                {
                    if (!IsDisposed && e.IsSuccess)
                    {
                        bootStatus.Visible = false;
                        webView.Visible = true;
                        webView.BringToFront();
                    }
                };
                webView.CoreWebView2.Navigate(targetUrl);
            }
            catch (Exception ex)
            {
                ShowWebView2FallbackWizard(targetUrl, dataRoot, baseDir, ex.Message);
            }
        }

        private void EnsureTrayGuardian(string targetUrl)
        {
            if (trayIcon != null) return;
            try
            {
                var menu = new ContextMenuStrip();
                menu.Items.Add("🌐 在系统浏览器中打开花花工具箱", null, delegate { OpenUrlInDefaultBrowser(targetUrl); });
                menu.Items.Add("🗔 显示主守护窗口", null, delegate
                {
                    if (!Visible) Show();
                    if (WindowState == FormWindowState.Minimized) WindowState = FormWindowState.Normal;
                    Activate();
                });
                menu.Items.Add(new ToolStripSeparator());
                menu.Items.Add("✕ 退出花花工具箱", null, delegate { Close(); });

                trayIcon = new NotifyIcon
                {
                    Text = "花花工具箱 · 本机微内核运行中",
                    Icon = Icon != null ? Icon : SystemIcons.Application,
                    ContextMenuStrip = menu,
                    Visible = true
                };
                trayIcon.DoubleClick += delegate
                {
                    if (!Visible) Show();
                    if (WindowState == FormWindowState.Minimized) WindowState = FormWindowState.Normal;
                    Activate();
                };
            }
            catch { }
        }

        private void DisposeTrayIcon()
        {
            var ti = trayIcon;
            trayIcon = null;
            if (ti != null)
            {
                try
                {
                    ti.Visible = false;
                    ti.Dispose();
                }
                catch { }
            }
        }

        private static string ExtractNormalizedOrigin(Uri u)
        {
            if (u == null || !u.IsAbsoluteUri) return "";
            string scheme = (u.Scheme ?? "").ToLowerInvariant();
            string host = (u.Host ?? "").ToLowerInvariant();
            string portPart = u.IsDefaultPort ? "" : (":" + u.Port.ToString(CultureInfo.InvariantCulture));
            return scheme + "://" + host + portPart;
        }

        private bool IsTrustedCoreOriginUrl(string rawUrl)
        {
            if (string.IsNullOrWhiteSpace(coreOrigin) || string.IsNullOrWhiteSpace(rawUrl))
                return false;
            Uri parsed;
            if (!Uri.TryCreate(rawUrl.Trim(), UriKind.Absolute, out parsed))
                return false;
            return string.Equals(ExtractNormalizedOrigin(parsed), coreOrigin, StringComparison.Ordinal);
        }

        private static void OpenUrlInDefaultBrowser(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return;
            Uri safeUri;
            if (!Uri.TryCreate(url.Trim(), UriKind.Absolute, out safeUri)) return;
            if (!string.Equals(safeUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) &&
                !string.Equals(safeUri.Scheme, "https", StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            try
            {
                Process.Start(new ProcessStartInfo(safeUri.AbsoluteUri) { UseShellExecute = true });
            }
            catch { }
        }

        private void ShowWebView2FallbackWizard(string targetUrl, string dataRoot, string baseDir, string initDiagnostic)
        {
            if (IsDisposed) return;
            bootStatus.Visible = false;
            EnsureTrayGuardian(targetUrl);

            if (fallbackPanel != null)
            {
                Controls.Remove(fallbackPanel);
                fallbackPanel.Dispose();
                fallbackPanel = null;
            }

            fallbackPanel = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(236, 246, 238)
            };

            var card = new Panel
            {
                Size = new Size(780, 470),
                BackColor = Color.White,
                BorderStyle = BorderStyle.FixedSingle
            };

            EventHandler centerCard = delegate
            {
                if (fallbackPanel != null && !fallbackPanel.IsDisposed)
                {
                    card.Location = new Point(
                        Math.Max(20, (fallbackPanel.ClientSize.Width - card.Width) / 2),
                        Math.Max(20, (fallbackPanel.ClientSize.Height - card.Height) / 2));
                }
            };
            fallbackPanel.Resize += centerCard;

            var titleLbl = new Label
            {
                Text = "❀ 花花工具箱本机微内核已成功启动！",
                Font = new Font("Microsoft YaHei UI", 16f, FontStyle.Bold),
                ForeColor = Color.FromArgb(24, 108, 70),
                Location = new Point(36, 30),
                Size = new Size(708, 38)
            };

            string machineNote = !string.IsNullOrWhiteSpace(resolvedNativeMachineId)
                ? (" · 本机机器码：" + resolvedNativeMachineId)
                : "";
            var subLbl = new Label
            {
                Text = "本机服务地址：" + targetUrl + machineNote +
                       "\n\n检测到当前系统尚未安装微软 Edge WebView2 内嵌窗口组件（常见于部分精简版系统）。\n" +
                       "微内核与全套 43 项工具、最新三栏聊天、影策 100+ 插件及一机一码授权均已就绪，请任选以下方式：",
                Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Regular),
                ForeColor = Color.FromArgb(52, 74, 62),
                Location = new Point(36, 78),
                Size = new Size(708, 96)
            };

            var actionFeedbackLbl = new Label
            {
                Text = string.IsNullOrWhiteSpace(initDiagnostic)
                    ? "💡 提示：使用浏览器模式时请保持本窗口最小化（不要关闭），以便持续守护本机微内核服务。"
                    : ("💡 内嵌组件自检说明：" + initDiagnostic),
                Font = new Font("Microsoft YaHei UI", 9.2f, FontStyle.Regular),
                ForeColor = Color.FromArgb(30, 110, 74),
                Location = new Point(36, 356),
                Size = new Size(708, 52)
            };

            var openBrowserBtn = new Button
            {
                Text = "🌐 立即在系统默认浏览器中打开花花工具箱（无需等待安装，100% 全功能立即可用）",
                Font = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Bold),
                BackColor = Color.FromArgb(26, 126, 82),
                ForeColor = Color.White,
                FlatStyle = FlatStyle.Flat,
                Location = new Point(36, 190),
                Size = new Size(708, 58),
                Cursor = Cursors.Hand
            };
            openBrowserBtn.FlatAppearance.BorderSize = 0;
            openBrowserBtn.Click += delegate
            {
                OpenUrlInDefaultBrowser(targetUrl);
                actionFeedbackLbl.ForeColor = Color.FromArgb(22, 114, 72);
                actionFeedbackLbl.Text = "✓ 已在系统默认浏览器打开 " + targetUrl + " ！请保持本守护窗口运行（可最小化到任务栏/托盘）。";
            };

            var installWv2Btn = new Button
            {
                Text = "⬇ 一键自动下载并静默安装微软官方 WebView2 运行库（约 1.8MB 引导器，装完自动切回内嵌窗口）",
                Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Bold),
                BackColor = Color.FromArgb(240, 248, 243),
                ForeColor = Color.FromArgb(24, 96, 64),
                FlatStyle = FlatStyle.Flat,
                Location = new Point(36, 266),
                Size = new Size(708, 56),
                Cursor = Cursors.Hand
            };
            installWv2Btn.FlatAppearance.BorderColor = Color.FromArgb(148, 198, 170);
            installWv2Btn.FlatAppearance.BorderSize = 1;

            installWv2Btn.Click += async delegate
            {
                installWv2Btn.Enabled = false;
                openBrowserBtn.Enabled = true;
                string tempSetup = Path.Combine(Path.GetTempPath(), "MicrosoftEdgeWebview2Setup_" + Guid.NewGuid().ToString("N").Substring(0, 6) + ".exe");
                try
                {
                    actionFeedbackLbl.ForeColor = Color.FromArgb(36, 98, 168);
                    actionFeedbackLbl.Text = "⏳ 正在从微软官方镜像下载 WebView2 引导安装程序（约 1.8MB）…";

                    using (var wc = new WebClient())
                    {
                        wc.DownloadProgressChanged += delegate(object s, DownloadProgressChangedEventArgs pe)
                        {
                            if (!IsDisposed && !actionFeedbackLbl.IsDisposed)
                            {
                                actionFeedbackLbl.Text = string.Format(
                                    CultureInfo.InvariantCulture,
                                    "⏳ 正在下载微软官方 WebView2 引导器… {0}%",
                                    pe.ProgressPercentage);
                            }
                        };
                        await wc.DownloadFileTaskAsync(new Uri(WebView2BootstrapperUrl), tempSetup);
                    }

                    actionFeedbackLbl.Text = "⚙ 下载完成，正在静默安装微软 WebView2 运行库（通常耗时 15~45 秒，期间您仍可点击上方按钮先用浏览器）…";

                    int exitCode = await Task.Run(delegate
                    {
                        var pSilent = Process.Start(new ProcessStartInfo(tempSetup, "/silent /install")
                        {
                            UseShellExecute = true
                        });
                        if (pSilent != null)
                        {
                            pSilent.WaitForExit();
                            if (pSilent.ExitCode == 0) return 0;
                        }
                        var pInteractive = Process.Start(new ProcessStartInfo(tempSetup, "/install")
                        {
                            UseShellExecute = true
                        });
                        if (pInteractive != null)
                        {
                            pInteractive.WaitForExit();
                            return pInteractive.ExitCode;
                        }
                        return -1;
                    });

                    string newVer = DetectWebView2RuntimeVersion(baseDir, new string[0]);
                    if (!string.IsNullOrEmpty(newVer))
                    {
                        WriteRuntimeStateFile(dataRoot, newVer);
                        actionFeedbackLbl.ForeColor = Color.FromArgb(22, 114, 72);
                        actionFeedbackLbl.Text = "✅ WebView2 v" + newVer + " 安装成功！正在无缝切回内嵌工作台…";
                        await Task.Delay(300);
                        await MountEmbeddedWebViewAsync(targetUrl, dataRoot, baseDir);
                        return;
                    }

                    installWv2Btn.Enabled = true;
                    actionFeedbackLbl.ForeColor = Color.FromArgb(176, 84, 24);
                    actionFeedbackLbl.Text = string.Format(
                        CultureInfo.InvariantCulture,
                        "⚠ 安装程序已退出 (状态码 {0})，暂未检测到运行库生效。您可以直接点击上方绿色按钮在浏览器中 100% 正常使用！",
                        exitCode);
                }
                catch (Exception dlEx)
                {
                    installWv2Btn.Enabled = true;
                    actionFeedbackLbl.ForeColor = Color.FromArgb(180, 52, 46);
                    actionFeedbackLbl.Text = "⚠ 自动下载/安装遇到网络或权限限制：" + dlEx.Message + "。请直接点击上方绿色按钮在默认浏览器中使用！";
                }
                finally
                {
                    try { if (File.Exists(tempSetup)) File.Delete(tempSetup); } catch { }
                }
            };

            var copyUrlLink = new LinkLabel
            {
                Text = "📋 复制本机工作台网址到剪贴板",
                Font = new Font("Microsoft YaHei UI", 9f, FontStyle.Regular),
                Location = new Point(36, 420),
                AutoSize = true
            };
            copyUrlLink.LinkClicked += delegate
            {
                try
                {
                    Clipboard.SetText(targetUrl);
                    actionFeedbackLbl.Text = "✓ 已复制本机工作台地址：" + targetUrl;
                }
                catch { }
            };

            card.Controls.AddRange(new Control[]
            {
                titleLbl, subLbl, openBrowserBtn, installWv2Btn, actionFeedbackLbl, copyUrlLink
            });
            fallbackPanel.Controls.Add(card);
            Controls.Add(fallbackPanel);
            centerCard(this, EventArgs.Empty);
            fallbackPanel.BringToFront();
        }

        private void OnWebMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            if (IsDisposed || !IsHandleCreated) return;
            if (e == null || !IsTrustedCoreOriginUrl(e.Source)) return;
            try
            {
                Dictionary<string, object> root = JsonHelper.ParseObject(e.WebMessageAsJson);
                if (root == null) return;
                string msgType = JsonHelper.GetString(root, "type", "");
                if (string.IsNullOrWhiteSpace(msgType))
                {
                    msgType = JsonHelper.GetString(root, "action", "");
                }
                if (string.IsNullOrWhiteSpace(msgType)) return;

                switch (msgType)
                {
                    case "chat_attention":
                    {
                        string badge = JsonHelper.GetString(root, "badge", "");
                        TriggerTaskbarFlashIfBackground(badge);
                        break;
                    }
                    case "chat_clear_attention":
                        StopTaskbarFlash();
                        DismissChatToast();
                        break;
                    case "chat_toast":
                    {
                        string title = JsonHelper.GetString(root, "title", "花花聊天新消息");
                        string preview = JsonHelper.GetString(root, "preview", "");
                        string channelId = JsonHelper.GetString(root, "channelId", "group:all");
                        string themeId = JsonHelper.GetString(root, "themeId", "green");
                        ShowNonActivatingChatToast(title, preview, channelId, themeId);
                        break;
                    }
                    case "open_standalone_chat":
                    {
                        string channelId = JsonHelper.GetString(root, "channelId", "group:all");
                        Task ignored = OpenStandaloneChatAsync(channelId);
                        break;
                    }
                    case "open_detached_tool":
                    {
                        string toolId = JsonHelper.GetString(root, "toolId", "home");
                        string title = JsonHelper.GetString(root, "title", toolId);
                        Task ignored = OpenDetachedToolAsync(toolId, title);
                        break;
                    }
                    case "desktop_pet_update":
                    {
                        bool enabled = JsonHelper.GetBool(root, "enabled", false);
                        string character = JsonHelper.GetString(root, "character", "huahua-kitten");
                        string charName = JsonHelper.GetString(root, "characterName", "");
                        string action = JsonHelper.GetString(root, "action", "idle");
                        int sizePx = JsonHelper.GetInt(root, "sizePx", 205);
                        bool topMost = JsonHelper.GetBool(root, "topMost", true);
                        ApplyDesktopPetUpdate(enabled, character, charName, action, sizePx, topMost);
                        break;
                    }
                    case "open_real_yingce":
                    {
                        string mode = JsonHelper.GetString(root, "mode", "dock");
                        Rectangle bounds = ParseOverlayBounds(root);
                        Task ignored = HandleOpenRealYingceAsync(mode, bounds);
                        break;
                    }
                    case "update_overlay_bounds":
                    {
                        string target = JsonHelper.GetString(root, "target", "");
                        Rectangle bounds = ParseOverlayBounds(root);
                        HandleUpdateOverlayBounds(target, bounds);
                        break;
                    }
                    case "hide_embedded_overlays":
                    {
                        HandleHideEmbeddedOverlays();
                        break;
                    }
                    case "open_831_browser":
                    {
                        string mode = JsonHelper.GetString(root, "mode", "dock");
                        string url = JsonHelper.GetString(root, "url", Browser831WorkspacePanel.Default831Url);
                        Rectangle bounds = ParseOverlayBounds(root);
                        Task ignored = HandleOpen831BrowserAsync(mode, url, bounds);
                        break;
                    }
                    case "open_huahua_film":
                    {
                        HandleOpenHuahuaFilm();
                        break;
                    }
                    case "open_lx_music":
                    {
                        HandleOpenLxMusic();
                        break;
                    }
                    case "open_lx_music_sources":
                    {
                        HandleOpenLxMusicSources();
                        break;
                    }
                    case "pick_runtime_folder":
                    {
                        string component = JsonHelper.GetString(root, "component", "");
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        HandlePickRuntimeFolder(component, requestId);
                        break;
                    }
                    case "get_native_capabilities":
                    {
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        PushNativeCapabilities(requestId);
                        break;
                    }
                }
            }
            catch
            {
                // Ignore malformed client postMessage payloads safely
            }
        }

        private YingceHostController EnsureYingceHost()
        {
            if (yingceHost == null)
            {
                yingceHost = new YingceHostController(
                    this,
                    AppDomain.CurrentDomain.BaseDirectory,
                    delegate(string linkedPath)
                    {
                        var pickedMsg = new Dictionary<string, object>();
                        pickedMsg["type"] = "runtime_folder_picked";
                        pickedMsg["component"] = "yingce";
                        pickedMsg["ok"] = true;
                        pickedMsg["cancelled"] = false;
                        pickedMsg["path"] = linkedPath ?? "";
                        PostMessageToMainWebView(pickedMsg);
                        PushNativeCapabilities("");
                    });
            }
            return yingceHost;
        }

        private Browser831HostController EnsureBrowser831Host()
        {
            if (browser831Host == null)
            {
                browser831Host = new Browser831HostController(this, AppDomain.CurrentDomain.BaseDirectory);
            }
            return browser831Host;
        }

        private Rectangle ParseOverlayBounds(Dictionary<string, object> root)
        {
            Dictionary<string, object> b = JsonHelper.GetObject(root, "bounds");
            if (b == null) return Rectangle.Empty;

            double x = JsonHelper.GetDouble(b, "x", 0);
            double y = JsonHelper.GetDouble(b, "y", 0);
            double w = JsonHelper.GetDouble(b, "width", 0);
            double h = JsonHelper.GetDouble(b, "height", 0);
            if (w <= 0 || h <= 0) return Rectangle.Empty;

            double dpr = JsonHelper.GetDouble(b, "dpr", 0);
            string unit = JsonHelper.GetString(b, "unit", "");
            bool alreadyPhysical = string.Equals(unit, "physical", StringComparison.OrdinalIgnoreCase) ||
                                   b.ContainsKey("cssWidth") || b.ContainsKey("cssHeight");
            double scale = 1.0;
            if (!alreadyPhysical)
            {
                if (dpr > 0.25 && dpr <= 6.0)
                {
                    scale = dpr;
                }
                else if (string.Equals(unit, "css", StringComparison.OrdinalIgnoreCase))
                {
                    scale = DeviceDpi / 96.0;
                    if (scale <= 0.1) scale = 1.0;
                }
            }

            return new Rectangle(
                (int)Math.Round(x * scale),
                (int)Math.Round(y * scale),
                (int)Math.Round(w * scale),
                (int)Math.Round(h * scale));
        }

        private async Task HandleOpenRealYingceAsync(string mode, Rectangle bounds)
        {
            if (IsDisposed) return;
            bool isDock = !string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (isDock && browser831Host != null)
            {
                browser831Host.HideDock();
            }

            YingceHostController host = EnsureYingceHost();
            await host.OpenAsync(mode, bounds);

            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string yingcePath = RuntimeLinksStore.ResolveYingceDir(baseDir);
            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = "yingce";
            state["mode"] = isDock ? "dock" : "window";
            state["visible"] = true;
            state["detected"] = !string.IsNullOrEmpty(yingcePath);
            state["path"] = yingcePath;
            PostMessageToMainWebView(state);
        }

        private async Task HandleOpen831BrowserAsync(string mode, string url, Rectangle bounds)
        {
            if (IsDisposed) return;
            bool isDock = !string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (isDock && yingceHost != null)
            {
                yingceHost.HideDock();
            }

            Browser831HostController host = EnsureBrowser831Host();
            await host.OpenAsync(mode, url, bounds);

            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string extPath = RuntimeLinksStore.Resolve831ExtensionDir(baseDir);
            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = "browser831";
            state["mode"] = isDock ? "dock" : "window";
            state["visible"] = true;
            state["extDetected"] = !string.IsNullOrEmpty(extPath);
            state["extId"] = host.LoadedExtensionId ?? "";
            PostMessageToMainWebView(state);
        }

        private void HandleUpdateOverlayBounds(string target, Rectangle bounds)
        {
            if (IsDisposed || bounds.IsEmpty) return;
            string t = (target ?? "").Trim().ToLowerInvariant();
            if (t == "yingce" && yingceHost != null)
            {
                yingceHost.UpdateDockBounds(bounds);
            }
            else if ((t == "browser831" || t == "831") && browser831Host != null)
            {
                browser831Host.UpdateDockBounds(bounds);
            }
        }

        private void HandleHideEmbeddedOverlays()
        {
            if (yingceHost != null) yingceHost.HideDock();
            if (browser831Host != null) browser831Host.HideDock();
            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = "all";
            state["visible"] = false;
            PostMessageToMainWebView(state);
        }

        private void HandleOpenHuahuaFilm()
        {
            NativeLaunchResult res = NativeAppsLauncher.LaunchHuahuaFilm(this, AppDomain.CurrentDomain.BaseDirectory);
            var msg = new Dictionary<string, object>();
            msg["type"] = "native_app_launched";
            msg["app"] = "huahua-film";
            msg["ok"] = res.Ok;
            msg["path"] = res.Path ?? "";
            msg["error"] = res.Error ?? "";
            PostMessageToMainWebView(msg);
        }

        private void HandleOpenLxMusic()
        {
            NativeLaunchResult res = NativeAppsLauncher.LaunchLxMusic(this, AppDomain.CurrentDomain.BaseDirectory, Icon);
            var msg = new Dictionary<string, object>();
            msg["type"] = "native_app_launched";
            msg["app"] = "lx-music";
            msg["ok"] = res.Ok;
            msg["path"] = res.Path ?? "";
            msg["error"] = res.Error ?? "";
            PostMessageToMainWebView(msg);
            PushNativeCapabilities("");
        }

        private void HandleOpenLxMusicSources()
        {
            NativeAppsLauncher.ShowLxMusicSourceSettingsDialog(this, Icon);
            var msg = new Dictionary<string, object>();
            msg["type"] = "lx_music_sources_closed";
            msg["ok"] = true;
            PostMessageToMainWebView(msg);
        }

        private void HandlePickRuntimeFolder(string component, string requestId)
        {
            FolderPickResult res = NativeAppsLauncher.PickRuntimeFolder(this, component);
            var msg = new Dictionary<string, object>();
            msg["type"] = "runtime_folder_picked";
            if (!string.IsNullOrEmpty(requestId)) msg["requestId"] = requestId;
            msg["component"] = res.Component ?? component ?? "";
            msg["ok"] = res.Ok;
            msg["cancelled"] = res.Cancelled;
            msg["path"] = res.Path ?? "";
            msg["error"] = res.Error ?? "";
            PostMessageToMainWebView(msg);
            if (res.Ok)
            {
                PushNativeCapabilities("");
            }
        }

        private void PushNativeCapabilities(string requestId)
        {
            Dictionary<string, object> caps = NativeAppsLauncher.CollectNativeCapabilities(
                AppDomain.CurrentDomain.BaseDirectory,
                requestId);
            PostMessageToMainWebView(caps);
        }

        private void PostMessageToMainWebView(object payload)
        {
            if (IsDisposed || webView == null || webView.IsDisposed || webView.CoreWebView2 == null) return;
            try
            {
                string raw = JsonHelper.Serialize(payload);
                if (InvokeRequired)
                {
                    BeginInvoke(new Action(delegate
                    {
                        if (!IsDisposed && webView != null && !webView.IsDisposed && webView.CoreWebView2 != null)
                        {
                            webView.CoreWebView2.PostWebMessageAsJson(raw);
                        }
                    }));
                }
                else
                {
                    webView.CoreWebView2.PostWebMessageAsJson(raw);
                }
            }
            catch { }
        }

        private void DisposeNativeHosts()
        {
            YingceHostController yh = yingceHost;
            yingceHost = null;
            if (yh != null)
            {
                try { yh.Dispose(); } catch { }
            }

            Browser831HostController bh = browser831Host;
            browser831Host = null;
            if (bh != null)
            {
                try { bh.Dispose(); } catch { }
            }
        }

        private void ApplyDesktopPetUpdate(bool enabled, string characterId, string characterName, string action, int sizePx, bool topMost)
        {
            if (!enabled)
            {
                if (petOverlay != null && !petOverlay.IsDisposed)
                {
                    petOverlay.Hide();
                }
                return;
            }
            if (petOverlay == null || petOverlay.IsDisposed)
            {
                petOverlay = new DesktopPetOverlayForm(NotifyPetStateToWeb);
            }
            petOverlay.ApplyPetState(characterId, characterName, action, sizePx, topMost);
            if (!petOverlay.Visible)
            {
                petOverlay.Show();
            }
        }

        private void NotifyPetStateToWeb(bool enabled, string characterId, string action, int sizePx, bool topMost)
        {
            if (IsDisposed || webView == null || webView.CoreWebView2 == null) return;
            try
            {
                var payloadObj = new Dictionary<string, object>
                {
                    { "type", "desktop_pet_native_sync" },
                    { "enabled", enabled },
                    { "characterId", characterId },
                    { "action", action },
                    { "sizePx", sizePx },
                    { "topMost", topMost }
                };
                webView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payloadObj));
            }
            catch { }
        }

        private void DisposeDesktopPet()
        {
            var pet = petOverlay;
            petOverlay = null;
            if (pet != null)
            {
                try
                {
                    if (!pet.IsDisposed) pet.Close();
                    pet.Dispose();
                }
                catch { }
            }
        }

        internal async Task ConfigureWebViewBridgeAsync(CoreWebView2 coreWv)
        {
            if (!string.IsNullOrWhiteSpace(coreOrigin))
            {
                string jsOrigin = JsonHelper.Serialize(coreOrigin);
                string jsMachineId = JsonHelper.Serialize(resolvedNativeMachineId ?? "");
                string jsInit = "if (window.location && window.location.origin === " + jsOrigin + ") { " +
                                "window.__HUAHUA_NATIVE_DESKTOP_SHELL__ = true; " +
                                (!string.IsNullOrWhiteSpace(resolvedNativeMachineId)
                                    ? ("window.__HUAHUA_NATIVE_MACHINE_ID__ = " + jsMachineId + "; ")
                                    : "") +
                                "}";
                await coreWv.AddScriptToExecuteOnDocumentCreatedAsync(jsInit);
            }
            bool allowDevTools = HasSwitchArg(launchArgs, "--devtools");
            if (allowDevTools)
            {
                coreWv.Settings.AreDevToolsEnabled = true;
                coreWv.Settings.AreDefaultContextMenusEnabled = true;
                coreWv.Settings.AreBrowserAcceleratorKeysEnabled = true;
            }
            else
            {
                // 防 AI 破解 L3 桌面壳加固：正式运行未传 --devtools 时关闭 DevTools 与默认右键菜单
                coreWv.Settings.AreDevToolsEnabled = false;
                coreWv.Settings.AreDefaultContextMenusEnabled = false;
                coreWv.Settings.AreBrowserAcceleratorKeysEnabled = false;
            }
            coreWv.Settings.IsWebMessageEnabled = true;
            coreWv.WebMessageReceived += OnWebMessageReceived;
            coreWv.PermissionRequested += delegate(object s, CoreWebView2PermissionRequestedEventArgs pe)
            {
                if (pe == null || !IsTrustedCoreOriginUrl(pe.Uri))
                {
                    if (pe != null) pe.State = CoreWebView2PermissionState.Deny;
                    return;
                }
                if (pe.PermissionKind == CoreWebView2PermissionKind.Microphone ||
                    pe.PermissionKind == CoreWebView2PermissionKind.Camera)
                {
                    pe.State = CoreWebView2PermissionState.Allow;
                }
            };
            coreWv.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs ne)
            {
                if (ne == null || !IsTrustedCoreOriginUrl(ne.Uri)) return;
                Uri reqUri;
                if (!Uri.TryCreate(ne.Uri, UriKind.Absolute, out reqUri)) return;
                string query = reqUri.Query ?? "";
                if (query.IndexOf("standaloneChat=1", StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    ne.Handled = true;
                    string ch = ExtractQueryParam(query, "channelId") ?? "group:all";
                    Task ignored = OpenStandaloneChatAsync(ch);
                    return;
                }
                if (query.IndexOf("detached=1", StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    ne.Handled = true;
                    string tid = ExtractQueryParam(query, "tool") ?? "home";
                    Task ignored = OpenDetachedToolAsync(tid, tid);
                }
            };
        }

        private static string ExtractQueryParam(string query, string key)
        {
            string trimmed = (query ?? "").TrimStart('?');
            string[] parts = trimmed.Split(new[] { '&' }, StringSplitOptions.RemoveEmptyEntries);
            foreach (string part in parts)
            {
                int eq = part.IndexOf('=');
                string k = eq >= 0 ? part.Substring(0, eq) : part;
                if (string.Equals(Uri.UnescapeDataString(k), key, StringComparison.OrdinalIgnoreCase))
                {
                    return eq >= 0 ? Uri.UnescapeDataString(part.Substring(eq + 1)) : "";
                }
            }
            return null;
        }

        private bool IsStandaloneChatForeground()
        {
            if (standaloneChatForm == null || standaloneChatForm.IsDisposed || !standaloneChatForm.Visible) return false;
            if (standaloneChatForm.WindowState == FormWindowState.Minimized) return false;
            IntPtr fg = GetForegroundWindow();
            return standaloneChatForm.ContainsFocus || fg == standaloneChatForm.Handle;
        }

        private async Task OpenStandaloneChatAsync(string channelId)
        {
            string safeCh = string.IsNullOrWhiteSpace(channelId) ? "group:all" : channelId.Trim();
            if (IsDisposed || string.IsNullOrWhiteSpace(coreOrigin)) return;

            string url = string.Format(
                CultureInfo.InvariantCulture,
                "{0}/?standaloneChat=1&channelId={1}",
                coreOrigin,
                Uri.EscapeDataString(safeCh));

            if (sharedWebViewEnv == null)
            {
                OpenUrlInDefaultBrowser(url);
                return;
            }

            DismissChatToast();
            StopTaskbarFlash();

            if (standaloneChatForm == null || standaloneChatForm.IsDisposed)
            {
                standaloneChatForm = new StandaloneChildWebForm(
                    this,
                    sharedWebViewEnv,
                    "花花聊天",
                    new Size(1080, 760),
                    new Size(840, 640),
                    true,
                    Icon);
                await standaloneChatForm.NavigateOrSwitchChannelAsync(url, safeCh);
                standaloneChatForm.Show();
            }
            else
            {
                if (!standaloneChatForm.Visible) standaloneChatForm.Show();
                if (standaloneChatForm.WindowState == FormWindowState.Minimized)
                {
                    standaloneChatForm.WindowState = FormWindowState.Normal;
                }
                standaloneChatForm.BringToFront();
                standaloneChatForm.Activate();
                await standaloneChatForm.NavigateOrSwitchChannelAsync(url, safeCh);
            }
        }

        private async Task OpenDetachedToolAsync(string toolId, string title)
        {
            if (IsDisposed || string.IsNullOrWhiteSpace(coreOrigin)) return;
            string safeTool = string.IsNullOrWhiteSpace(toolId) ? "home" : toolId.Trim();
            string winTitle = string.IsNullOrWhiteSpace(title)
                ? ("花花工具箱 · " + safeTool)
                : ("花花工具箱 · " + title.Trim());
            string url = string.Format(
                CultureInfo.InvariantCulture,
                "{0}/?tool={1}&detached=1",
                coreOrigin,
                Uri.EscapeDataString(safeTool));

            if (sharedWebViewEnv == null)
            {
                OpenUrlInDefaultBrowser(url);
                return;
            }

            StandaloneChildWebForm existing;
            if (detachedToolForms.TryGetValue(safeTool, out existing) && existing != null && !existing.IsDisposed)
            {
                if (!existing.Visible) existing.Show();
                if (existing.WindowState == FormWindowState.Minimized) existing.WindowState = FormWindowState.Normal;
                existing.BringToFront();
                existing.Activate();
                return;
            }

            var child = new StandaloneChildWebForm(
                this,
                sharedWebViewEnv,
                winTitle,
                new Size(1280, 840),
                new Size(900, 620),
                false,
                Icon);
            child.FormClosed += delegate { detachedToolForms.Remove(safeTool); };
            detachedToolForms[safeTool] = child;
            await child.NavigateOrSwitchChannelAsync(url, "");
            child.Show();
        }

        private void ShowNonActivatingChatToast(string title, string preview, string channelId, string themeId)
        {
            if (IsDisposed || !IsHandleCreated) return;
            if (IsStandaloneChatForeground()) return;

            DismissChatToast();
            var toast = new ChatToastForm(
                title,
                preview,
                themeId,
                delegate { Task ignored = OpenStandaloneChatAsync(channelId); });
            activeChatToast = toast;
            toast.FormClosed += delegate
            {
                if (ReferenceEquals(activeChatToast, toast))
                {
                    activeChatToast = null;
                }
            };
            toast.Show();
        }

        private void DismissChatToast()
        {
            var toast = activeChatToast;
            activeChatToast = null;
            if (toast != null)
            {
                try
                {
                    if (!toast.IsDisposed) toast.Close();
                    toast.Dispose();
                }
                catch { }
            }
        }

        private void DisposeChildWindows()
        {
            var chatWin = standaloneChatForm;
            standaloneChatForm = null;
            if (chatWin != null)
            {
                try
                {
                    if (!chatWin.IsDisposed) chatWin.Close();
                    chatWin.Dispose();
                }
                catch { }
            }

            var list = new List<StandaloneChildWebForm>(detachedToolForms.Values);
            foreach (StandaloneChildWebForm kv in list)
            {
                try
                {
                    if (kv != null && !kv.IsDisposed) kv.Close();
                    if (kv != null) kv.Dispose();
                }
                catch { }
            }
            detachedToolForms.Clear();
        }

        private bool IsShellWindowForeground()
        {
            if (IsDisposed || !IsHandleCreated) return true;
            if (WindowState == FormWindowState.Minimized) return false;
            IntPtr fg = GetForegroundWindow();
            return ContainsFocus || fg == Handle || (webView != null && webView.IsHandleCreated && fg == webView.Handle);
        }

        private void TriggerTaskbarFlashIfBackground(string badgeText)
        {
            if (IsDisposed || !IsHandleCreated || IsShellWindowForeground()) return;

            if (!string.IsNullOrWhiteSpace(badgeText))
            {
                Text = "🔔 " + badgeText + " · " + DefaultWindowTitle;
            }
            else if (!Text.StartsWith("🔔", StringComparison.Ordinal))
            {
                Text = "🔔 [新消息] " + DefaultWindowTitle;
            }

            if (taskbarFlashing) return;
            var info = new FLASHWINFO
            {
                cbSize = (uint)Marshal.SizeOf(typeof(FLASHWINFO)),
                hwnd = Handle,
                dwFlags = FLASHW_TRAY | FLASHW_TIMERNOFG,
                uCount = 0,
                dwTimeout = 0
            };
            FlashWindowEx(ref info);
            taskbarFlashing = true;
        }

        private void StopTaskbarFlash()
        {
            if (Text != DefaultWindowTitle)
            {
                Text = DefaultWindowTitle;
            }
            if (IsDisposed || !IsHandleCreated)
            {
                taskbarFlashing = false;
                return;
            }
            var info = new FLASHWINFO
            {
                cbSize = (uint)Marshal.SizeOf(typeof(FLASHWINFO)),
                hwnd = Handle,
                dwFlags = FLASHW_STOP,
                uCount = 0,
                dwTimeout = 0
            };
            FlashWindowEx(ref info);
            taskbarFlashing = false;
        }

        private static string ResolveCoreEnginePath(string baseDir)
        {
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "core-engine.exe"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "build", "bin", "core-engine.exe"))
            };
            foreach (string c in candidates)
            {
                if (File.Exists(c)) return c;
            }
            throw new FileNotFoundException("未找到 core-engine.exe，请先执行构建脚本。");
        }

        private static string ResolveWebAssetsPath(string baseDir)
        {
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "ui"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "apps", "workspace-web")),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "workspace-web")),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "apps", "workspace-web"))
            };
            foreach (string c in candidates)
            {
                if (File.Exists(Path.Combine(c, "index.html"))) return c;
            }
            throw new DirectoryNotFoundException("未找到前端资源目录 apps/workspace-web 或 ui。");
        }

        private static bool HasSwitchArg(string[] args, string flagName)
        {
            if (args == null) return false;
            for (int i = 0; i < args.Length; i++)
            {
                if (string.Equals(args[i], flagName, StringComparison.OrdinalIgnoreCase))
                    return true;
            }
            return false;
        }

        private static string ResolveRemoteUrlArg(string[] args)
        {
            if (args == null) return null;
            for (int i = 0; i < args.Length - 1; i++)
            {
                if (string.Equals(args[i], "--remote-url", StringComparison.OrdinalIgnoreCase) ||
                    string.Equals(args[i], "--server-url", StringComparison.OrdinalIgnoreCase))
                {
                    return args[i + 1];
                }
            }
            return null;
        }

        private static string ResolveMachineIdArg(string[] args)
        {
            if (args == null) return null;
            for (int i = 0; i < args.Length - 1; i++)
            {
                if (string.Equals(args[i], "--machine-id", StringComparison.OrdinalIgnoreCase))
                {
                    return args[i + 1];
                }
            }
            return null;
        }

        private void AppendCoreLogLine(string streamTag, string line)
        {
            if (string.IsNullOrEmpty(line)) return;
            string dataRoot = activeDataRoot;
            if (string.IsNullOrWhiteSpace(dataRoot)) return;
            try
            {
                lock (coreLogLock)
                {
                    string logPath = Path.Combine(dataRoot, "core-engine.log");
                    coreLogLinesWritten++;
                    if ((coreLogLinesWritten & 63) == 0 && File.Exists(logPath))
                    {
                        var fi = new FileInfo(logPath);
                        if (fi.Length > 2 * 1024 * 1024)
                        {
                            string bakPath = logPath + ".1";
                            if (File.Exists(bakPath)) File.Delete(bakPath);
                            File.Move(logPath, bakPath);
                        }
                    }
                    string entry = string.Format(
                        CultureInfo.InvariantCulture,
                        "[{0}][{1}] {2}{3}",
                        DateTime.UtcNow.ToString("yyyy-MM-dd HH:mm:ss.fff", CultureInfo.InvariantCulture),
                        streamTag,
                        line,
                        Environment.NewLine);
                    File.AppendAllText(logPath, entry, new UTF8Encoding(false));
                }
            }
            catch { }
        }

        private void StopCoreProcess()
        {
            var stdin = coreStdin;
            coreStdin = null;
            if (stdin != null)
            {
                try { stdin.Close(); stdin.Dispose(); } catch { }
            }

            var proc = coreProcess;
            coreProcess = null;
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
    }

    /// <summary>
    /// Standalone borderless per-pixel alpha transparent TopMost desktop pet window
    /// supporting Huahua Kitten, Whale Musume, Corgi, Otter &amp; DSH companions with smooth dragging &amp; context menu.
    /// </summary>
    internal sealed class DesktopPetOverlayForm : Form
    {
        private const int WS_EX_LAYERED = 0x00080000;
        private const int WS_EX_TOOLWINDOW = 0x00000080;
        private const byte AC_SRC_OVER = 0x00;
        private const byte AC_SRC_ALPHA = 0x01;
        private const int ULW_ALPHA = 0x00000002;

        [StructLayout(LayoutKind.Sequential)]
        private struct POINT { public int x; public int y; }

        [StructLayout(LayoutKind.Sequential)]
        private struct SIZE { public int cx; public int cy; }

        [StructLayout(LayoutKind.Sequential, Pack = 1)]
        private struct BLENDFUNCTION
        {
            public byte BlendOp;
            public byte BlendFlags;
            public byte SourceConstantAlpha;
            public byte AlphaFormat;
        }

        [DllImport("user32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern bool UpdateLayeredWindow(
            IntPtr hwnd, IntPtr hdcDst, ref POINT pptDst, ref SIZE psize,
            IntPtr hdcSrc, ref POINT pptSrc, int crKey, ref BLENDFUNCTION pblend, int dwFlags);

        [DllImport("user32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern IntPtr GetDC(IntPtr hWnd);

        [DllImport("user32.dll", ExactSpelling = true)]
        private static extern int ReleaseDC(IntPtr hWnd, IntPtr hDC);

        [DllImport("gdi32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern IntPtr CreateCompatibleDC(IntPtr hDC);

        [DllImport("gdi32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern bool DeleteDC(IntPtr hdc);

        [DllImport("gdi32.dll", ExactSpelling = true)]
        private static extern IntPtr SelectObject(IntPtr hDC, IntPtr hObject);

        [DllImport("gdi32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern bool DeleteObject(IntPtr hObject);

        private readonly Action<bool, string, string, int, bool> syncCallback;
        private readonly Timer animTimer = new Timer { Interval = 45 };
        private readonly ContextMenuStrip petMenu = new ContextMenuStrip();
        private ToolStripMenuItem topMostItem;

        private string characterId = "huahua-kitten";
        private string characterLabel = "花花小猫";
        private string actionMode = "idle";
        private int petSizePx = 205;
        private int frameTick;
        private int speechBubbleTicks;
        private string speechText = "喵~ 花花陪你做剧啦！";

        private bool dragging;
        private Point dragCursorStart;
        private Point dragFormStart;

        public DesktopPetOverlayForm(Action<bool, string, string, int, bool> onSyncToWeb)
        {
            syncCallback = onSyncToWeb;
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            StartPosition = FormStartPosition.Manual;
            Size = new Size(205, 205);

            Rectangle workArea = Screen.PrimaryScreen != null
                ? Screen.PrimaryScreen.WorkingArea
                : new Rectangle(0, 0, 1440, 900);
            Location = new Point(Math.Max(40, workArea.Right - 250), Math.Max(40, workArea.Bottom - 250));

            BuildContextMenu();
            ContextMenuStrip = petMenu;

            MouseDown += OnPetMouseDown;
            MouseMove += OnPetMouseMove;
            MouseUp += OnPetMouseUp;
            MouseDoubleClick += delegate
            {
                actionMode = "jump";
                speechText = characterId == "whale-musume" ? "噗噜~ 鲸鱼娘元气满满！" : "❀ 冲鸭！今日成片必爆款！";
                speechBubbleTicks = 65;
                EmitSync(true);
            };

            animTimer.Tick += delegate
            {
                if (!Visible || IsDisposed) return;
                frameTick++;
                if (speechBubbleTicks > 0) speechBubbleTicks--;
                RenderLayeredPetFrame();
            };
            Shown += delegate
            {
                animTimer.Start();
                RenderLayeredPetFrame();
            };
            VisibleChanged += delegate
            {
                if (Visible)
                {
                    animTimer.Start();
                    RenderLayeredPetFrame();
                }
                else
                {
                    animTimer.Stop();
                }
            };
        }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                cp.ExStyle |= WS_EX_LAYERED | WS_EX_TOOLWINDOW;
                return cp;
            }
        }

        public void ApplyPetState(string charId, string charName, string action, int sizePx, bool topMost)
        {
            characterId = string.IsNullOrWhiteSpace(charId) ? "huahua-kitten" : charId.Trim();
            characterLabel = ResolveShortLabel(characterId, charName);
            actionMode = string.IsNullOrWhiteSpace(action) ? "idle" : action.Trim().ToLowerInvariant();
            petSizePx = Math.Max(120, Math.Min(360, sizePx));
            TopMost = topMost;
            if (topMostItem != null) topMostItem.Checked = topMost;

            if (Width != petSizePx || Height != petSizePx)
            {
                Size = new Size(petSizePx, petSizePx);
            }
            speechText = characterId == "whale-musume" ? "🐋 鲸鱼娘深海伴航中~" : ("❀ " + characterLabel + " 已就位");
            speechBubbleTicks = 45;
            if (IsHandleCreated)
            {
                RenderLayeredPetFrame();
            }
        }

        private void BuildContextMenu()
        {
            var roleMenu = new ToolStripMenuItem("🐾 切换角色");
            string[][] roles = new[]
            {
                new[] { "huahua-kitten", "🐱 花花灵动小猫 (默认)" },
                new[] { "whale-musume", "🐋 鲸鱼娘 Whale Musume" },
                new[] { "corgi-companion", "🐶 柯基元气伴侣" },
                new[] { "desk-otter", "🦦 桌面治愈小水獭" },
                new[] { "dsh-default", "✨ DSH 动画伙伴" }
            };
            foreach (string[] r in roles)
            {
                string rid = r[0];
                string rlabel = r[1];
                roleMenu.DropDownItems.Add(rlabel, null, delegate
                {
                    ApplyPetState(rid, rlabel, actionMode, petSizePx, TopMost);
                    EmitSync(true);
                });
            }

            var actMenu = new ToolStripMenuItem("🎭 切换动作");
            string[][] acts = new[]
            {
                new[] { "idle", "待机呼吸" },
                new[] { "wave", "元气挥手" },
                new[] { "jump", "开心跳跃" },
                new[] { "focus", "专注陪剪" }
            };
            foreach (string[] a in acts)
            {
                string act = a[0];
                string alabel = a[1];
                actMenu.DropDownItems.Add(alabel, null, delegate
                {
                    actionMode = act;
                    speechText = "切换动作：" + alabel;
                    speechBubbleTicks = 45;
                    EmitSync(true);
                });
            }

            var sizeMenu = new ToolStripMenuItem("📐 缩放尺寸");
            int[] sizeValues = new[] { 150, 205, 260, 320 };
            string[] sizeLabels = new[] { "紧凑 (150px)", "标准默认 (205px)", "舒展 (260px)", "大号 (320px)" };
            for (int i = 0; i < sizeValues.Length; i++)
            {
                int sz = sizeValues[i];
                string slabel = sizeLabels[i];
                sizeMenu.DropDownItems.Add(slabel, null, delegate
                {
                    ApplyPetState(characterId, characterLabel, actionMode, sz, TopMost);
                    EmitSync(true);
                });
            }

            topMostItem = new ToolStripMenuItem("📌 始终置顶") { Checked = true, CheckOnClick = true };
            topMostItem.Click += delegate
            {
                TopMost = topMostItem.Checked;
                EmitSync(true);
            };

            var hideItem = new ToolStripMenuItem("🙈 隐藏桌宠");
            hideItem.Click += delegate
            {
                Hide();
                EmitSync(false);
            };

            petMenu.Items.Add(roleMenu);
            petMenu.Items.Add(actMenu);
            petMenu.Items.Add(sizeMenu);
            petMenu.Items.Add(new ToolStripSeparator());
            petMenu.Items.Add(topMostItem);
            petMenu.Items.Add(hideItem);
        }

        private void EmitSync(bool enabled)
        {
            if (syncCallback != null)
            {
                syncCallback(enabled, characterId, actionMode, petSizePx, TopMost);
            }
        }

        private void OnPetMouseDown(object sender, MouseEventArgs e)
        {
            if (e.Button == MouseButtons.Left)
            {
                dragging = true;
                dragCursorStart = Cursor.Position;
                dragFormStart = Location;
            }
        }

        private void OnPetMouseMove(object sender, MouseEventArgs e)
        {
            if (!dragging) return;
            Point cur = Cursor.Position;
            Location = new Point(dragFormStart.X + (cur.X - dragCursorStart.X), dragFormStart.Y + (cur.Y - dragCursorStart.Y));
        }

        private void OnPetMouseUp(object sender, MouseEventArgs e)
        {
            if (e.Button == MouseButtons.Left)
            {
                dragging = false;
            }
        }

        private static string ResolveShortLabel(string id, string rawName)
        {
            if (id == "whale-musume") return "鲸鱼娘";
            if (id == "huahua-kitten") return "花花小猫";
            if (id == "corgi-companion") return "元气柯基";
            if (id == "desk-otter") return "小水獭";
            if (!string.IsNullOrWhiteSpace(rawName))
            {
                int idx = rawName.IndexOf('·');
                return idx > 0 ? rawName.Substring(0, idx).Trim() : rawName.Trim();
            }
            return "花花桌宠";
        }

        private void RenderLayeredPetFrame()
        {
            if (IsDisposed || !IsHandleCreated || Width < 32 || Height < 32) return;

            using (var bmp = new Bitmap(Width, Height, PixelFormat.Format32bppArgb))
            {
                using (Graphics g = Graphics.FromImage(bmp))
                {
                    g.SmoothingMode = SmoothingMode.AntiAlias;
                    g.TextRenderingHint = TextRenderingHint.AntiAliasGridFit;
                    g.Clear(Color.Transparent);

                    float scale = petSizePx / 205f;
                    double t = frameTick * 0.14;
                    float bobY;
                    switch (actionMode)
                    {
                        case "jump":
                            bobY = (float)(-Math.Abs(Math.Sin(t * 1.9)) * 18f * scale);
                            break;
                        case "wave":
                            bobY = (float)(Math.Sin(t * 1.5) * 5f * scale);
                            break;
                        case "focus":
                            bobY = (float)(Math.Sin(t * 0.7) * 2.5f * scale);
                            break;
                        default:
                            bobY = (float)(Math.Sin(t) * 4.5f * scale);
                            break;
                    }

                    float cx = Width * 0.5f;
                    float cy = Height * 0.58f + bobY;
                    float bodyR = 54f * scale;

                    // Ground soft shadow
                    float shadowW = 88f * scale * (1f + bobY / (140f * scale));
                    using (var shBrush = new SolidBrush(Color.FromArgb(64, 15, 28, 20)))
                    {
                        g.FillEllipse(shBrush, cx - shadowW * 0.5f, Height - 26f * scale, shadowW, 14f * scale);
                    }

                    Color primary = Color.FromArgb(255, 250, 244, 232);
                    Color accent = Color.FromArgb(255, 46, 138, 92);
                    Color cheek = Color.FromArgb(165, 255, 142, 158);
                    if (characterId == "whale-musume")
                    {
                        primary = Color.FromArgb(255, 224, 244, 255);
                        accent = Color.FromArgb(255, 45, 128, 212);
                    }
                    else if (characterId == "corgi-companion")
                    {
                        primary = Color.FromArgb(255, 246, 192, 118);
                        accent = Color.FromArgb(255, 184, 106, 38);
                    }
                    else if (characterId == "desk-otter")
                    {
                        primary = Color.FromArgb(255, 198, 162, 132);
                        accent = Color.FromArgb(255, 112, 82, 58);
                    }

                    using (var accentBrush = new SolidBrush(accent))
                    using (var bodyBrush = new SolidBrush(primary))
                    using (var outlinePen = new Pen(Color.FromArgb(220, 36, 52, 44), Math.Max(2f, 2.6f * scale)))
                    {
                        if (characterId == "whale-musume")
                        {
                            PointF[] tail = new[]
                            {
                                new PointF(cx + bodyR * 0.65f, cy + bodyR * 0.35f),
                                new PointF(cx + bodyR * 1.15f, cy + bodyR * 0.05f),
                                new PointF(cx + bodyR * 1.05f, cy + bodyR * 0.55f)
                            };
                            g.FillPolygon(accentBrush, tail);
                            float spoutY = cy - bodyR * 1.15f + (float)(Math.Sin(t * 2.0) * 3f * scale);
                            using (var spoutPen = new Pen(Color.FromArgb(190, 110, 198, 255), 2.4f * scale))
                            {
                                spoutPen.StartCap = LineCap.Round;
                                spoutPen.EndCap = LineCap.Round;
                                g.DrawArc(spoutPen, cx - 18f * scale, spoutY, 18f * scale, 18f * scale, 200, 130);
                                g.DrawArc(spoutPen, cx, spoutY, 18f * scale, 18f * scale, 210, 130);
                            }
                        }
                        else
                        {
                            PointF[] leftEar = new[]
                            {
                                new PointF(cx - bodyR * 0.72f, cy - bodyR * 0.45f),
                                new PointF(cx - bodyR * 0.45f, cy - bodyR * 1.08f),
                                new PointF(cx - bodyR * 0.14f, cy - bodyR * 0.72f)
                            };
                            PointF[] rightEar = new[]
                            {
                                new PointF(cx + bodyR * 0.72f, cy - bodyR * 0.45f),
                                new PointF(cx + bodyR * 0.45f, cy - bodyR * 1.08f),
                                new PointF(cx + bodyR * 0.14f, cy - bodyR * 0.72f)
                            };
                            g.FillPolygon(bodyBrush, leftEar);
                            g.DrawPolygon(outlinePen, leftEar);
                            g.FillPolygon(bodyBrush, rightEar);
                            g.DrawPolygon(outlinePen, rightEar);
                        }

                        RectangleF bodyRect = new RectangleF(cx - bodyR, cy - bodyR * 0.88f, bodyR * 2f, bodyR * 1.72f);
                        g.FillEllipse(bodyBrush, bodyRect);
                        if (characterId == "whale-musume")
                        {
                            g.FillPie(accentBrush, bodyRect.X, bodyRect.Y, bodyRect.Width, bodyRect.Height, 180, 180);
                        }
                        g.DrawEllipse(outlinePen, bodyRect);

                        using (var flowerBrush = new SolidBrush(Color.FromArgb(255, 250, 198, 72)))
                        {
                            g.FillEllipse(flowerBrush, cx - 7f * scale, cy - bodyR * 0.76f, 14f * scale, 14f * scale);
                        }

                        int mod = frameTick % 58;
                        bool blink = (mod == 0 || mod == 1);
                        using (var eyeBrush = new SolidBrush(Color.FromArgb(255, 32, 42, 38)))
                        using (var cheekBrush = new SolidBrush(cheek))
                        {
                            g.FillEllipse(cheekBrush, cx - 34f * scale, cy + 2f * scale, 15f * scale, 9f * scale);
                            g.FillEllipse(cheekBrush, cx + 19f * scale, cy + 2f * scale, 15f * scale, 9f * scale);

                            if (blink)
                            {
                                g.DrawLine(outlinePen, cx - 24f * scale, cy - 6f * scale, cx - 12f * scale, cy - 6f * scale);
                                g.DrawLine(outlinePen, cx + 12f * scale, cy - 6f * scale, cx + 24f * scale, cy - 6f * scale);
                            }
                            else
                            {
                                g.FillEllipse(eyeBrush, cx - 23f * scale, cy - 13f * scale, 10f * scale, 12f * scale);
                                g.FillEllipse(eyeBrush, cx + 13f * scale, cy - 13f * scale, 10f * scale, 12f * scale);
                                g.FillEllipse(Brushes.White, cx - 20f * scale, cy - 11f * scale, 4f * scale, 4f * scale);
                                g.FillEllipse(Brushes.White, cx + 16f * scale, cy - 11f * scale, 4f * scale, 4f * scale);
                            }
                        }

                        g.DrawArc(outlinePen, cx - 9f * scale, cy - 1f * scale, 9f * scale, 7f * scale, 0, 180);
                        g.DrawArc(outlinePen, cx, cy - 1f * scale, 9f * scale, 7f * scale, 0, 180);

                        float waveOffset = actionMode == "wave" ? (float)(Math.Sin(t * 3.2) * 12f * scale) : 0f;
                        RectangleF rightPaw = new RectangleF(cx + bodyR * 0.72f, cy + 4f * scale - waveOffset, 18f * scale, 18f * scale);
                        g.FillEllipse(bodyBrush, rightPaw);
                        g.DrawEllipse(outlinePen, rightPaw);

                        if (speechBubbleTicks > 0)
                        {
                            using (var bubbleFont = new Font("Microsoft YaHei UI", Math.Max(8f, 8.8f * scale), FontStyle.Bold))
                            using (var pillBg = new SolidBrush(Color.FromArgb(232, 24, 44, 34)))
                            using (var sf = new StringFormat
                            {
                                Alignment = StringAlignment.Center,
                                LineAlignment = StringAlignment.Center,
                                Trimming = StringTrimming.EllipsisCharacter
                            })
                            {
                                RectangleF pill = new RectangleF(8f * scale, 4f * scale, Width - 16f * scale, 26f * scale);
                                g.FillRectangle(pillBg, pill);
                                g.DrawString(speechText, bubbleFont, Brushes.White, pill, sf);
                            }
                        }
                    }
                }

                ApplyBitmapToLayeredWindow(bmp);
            }
        }

        private void ApplyBitmapToLayeredWindow(Bitmap bitmap)
        {
            IntPtr screenDc = GetDC(IntPtr.Zero);
            IntPtr memDc = CreateCompatibleDC(screenDc);
            IntPtr hBitmap = IntPtr.Zero;
            IntPtr oldBitmap = IntPtr.Zero;
            try
            {
                hBitmap = bitmap.GetHbitmap(Color.FromArgb(0));
                oldBitmap = SelectObject(memDc, hBitmap);
                var size = new SIZE { cx = bitmap.Width, cy = bitmap.Height };
                var pointSource = new POINT { x = 0, y = 0 };
                var topPos = new POINT { x = Left, y = Top };
                var blend = new BLENDFUNCTION
                {
                    BlendOp = AC_SRC_OVER,
                    BlendFlags = 0,
                    SourceConstantAlpha = 255,
                    AlphaFormat = AC_SRC_ALPHA
                };
                UpdateLayeredWindow(Handle, screenDc, ref topPos, ref size, memDc, ref pointSource, 0, ref blend, ULW_ALPHA);
            }
            finally
            {
                if (oldBitmap != IntPtr.Zero) SelectObject(memDc, oldBitmap);
                if (hBitmap != IntPtr.Zero) DeleteObject(hBitmap);
                if (memDc != IntPtr.Zero) DeleteDC(memDc);
                if (screenDc != IntPtr.Zero) ReleaseDC(IntPtr.Zero, screenDc);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                animTimer.Dispose();
                petMenu.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Standalone taskbar window for either "花花聊天" (1080x760, hides back to shell on close)
    /// or any detached workspace tool ("🗗 独立窗口打开").
    /// </summary>
    internal sealed class StandaloneChildWebForm : Form
    {
        private readonly StudioShellForm ownerShell;
        private readonly CoreWebView2Environment webEnv;
        private readonly WebView2 childWebView = new WebView2 { Dock = DockStyle.Fill };
        private readonly bool hideInsteadOfClose;
        private bool initialized;

        public StandaloneChildWebForm(
            StudioShellForm owner,
            CoreWebView2Environment env,
            string windowTitle,
            Size initialSize,
            Size minSize,
            bool hideOnUserClose,
            Icon appIcon)
        {
            ownerShell = owner;
            webEnv = env;
            hideInsteadOfClose = hideOnUserClose;

            Text = windowTitle;
            StartPosition = FormStartPosition.CenterScreen;
            Size = initialSize;
            MinimumSize = minSize;
            ShowInTaskbar = true;
            BackColor = Color.FromArgb(236, 246, 238);
            if (appIcon != null) Icon = appIcon;

            Controls.Add(childWebView);

            FormClosing += delegate(object s, FormClosingEventArgs e)
            {
                // Closing standalone chat ONLY hides back to main shell and NEVER exits the toolbox!
                if (hideInsteadOfClose && !ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                {
                    e.Cancel = true;
                    Hide();
                }
            };
        }

        public async Task NavigateOrSwitchChannelAsync(string targetUrl, string channelId)
        {
            if (IsDisposed) return;
            if (!initialized)
            {
                await childWebView.EnsureCoreWebView2Async(webEnv);
                await ownerShell.ConfigureWebViewBridgeAsync(childWebView.CoreWebView2);
                initialized = true;
                childWebView.CoreWebView2.Navigate(targetUrl);
                return;
            }
            if (childWebView.CoreWebView2 == null) return;
            if (!string.IsNullOrWhiteSpace(channelId))
            {
                var payloadObj = new Dictionary<string, object>
                {
                    { "type", "switch_chat_channel" },
                    { "channelId", channelId }
                };
                childWebView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payloadObj));
            }
            else
            {
                childWebView.CoreWebView2.Navigate(targetUrl);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                childWebView.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Bottom-right 470x160 non-activating chat notification card (WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW),
    /// 1:1 matching v5.6.12 ChatToastForm without stealing keyboard/canvas focus.
    /// </summary>
    internal sealed class ChatToastForm : Form
    {
        private const int WS_EX_NOACTIVATE = 0x08000000;
        private const int WS_EX_TOOLWINDOW = 0x00000080;

        private readonly string headerTitle;
        private readonly string messagePreview;
        private readonly Action openChatCallback;
        private readonly Timer autoDismissTimer = new Timer { Interval = 18000 };
        private readonly Rectangle closeRect = new Rectangle(430, 14, 26, 26);
        private readonly Rectangle actionPillRect = new Rectangle(322, 114, 128, 30);
        private bool hoverClose;
        private bool hoverAction;

        private Color bgCard;
        private Color borderCol;
        private Color titleCol;
        private Color bodyCol;
        private Color accentBg;
        private Color accentFg;

        public ChatToastForm(string title, string preview, string themeId, Action onOpenChat)
        {
            headerTitle = string.IsNullOrWhiteSpace(title) ? "💬 花花即时聊天" : title.Trim();
            messagePreview = string.IsNullOrWhiteSpace(preview) ? "收到一条新消息，点击查看详情" : preview.Trim();
            openChatCallback = onOpenChat;

            ApplyToastPalette(themeId);

            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            DoubleBuffered = true;
            StartPosition = FormStartPosition.Manual;
            Size = new Size(470, 160);

            Rectangle workArea = Screen.PrimaryScreen != null
                ? Screen.PrimaryScreen.WorkingArea
                : new Rectangle(0, 0, 1440, 900);
            Location = new Point(Math.Max(20, workArea.Right - Width - 22), Math.Max(20, workArea.Bottom - Height - 22));
            ApplyRoundedRegion(20);

            autoDismissTimer.Tick += delegate
            {
                autoDismissTimer.Stop();
                if (!IsDisposed) Close();
            };
            Shown += delegate { autoDismissTimer.Start(); };

            MouseMove += delegate(object s, MouseEventArgs e)
            {
                bool hc = closeRect.Contains(e.Location);
                bool ha = actionPillRect.Contains(e.Location);
                Cursor = (hc || ha) ? Cursors.Hand : Cursors.Default;
                if (hc != hoverClose || ha != hoverAction)
                {
                    hoverClose = hc;
                    hoverAction = ha;
                    Invalidate();
                }
            };
            MouseLeave += delegate
            {
                if (hoverClose || hoverAction)
                {
                    hoverClose = false;
                    hoverAction = false;
                    Invalidate();
                }
            };
            MouseClick += delegate(object s, MouseEventArgs e)
            {
                if (e.Button != MouseButtons.Left) return;
                if (closeRect.Contains(e.Location))
                {
                    Close();
                    return;
                }
                Close();
                if (openChatCallback != null) openChatCallback();
            };
        }

        protected override bool ShowWithoutActivation
        {
            get { return true; }
        }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                cp.ExStyle |= WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW;
                return cp;
            }
        }

        private void ApplyRoundedRegion(int radius)
        {
            Region oldRegion = Region;
            using (GraphicsPath path = CreateRoundedPath(new Rectangle(0, 0, Width, Height), radius))
            {
                Region = new Region(path);
            }
            if (oldRegion != null)
            {
                oldRegion.Dispose();
            }
        }

        private static GraphicsPath CreateRoundedPath(Rectangle rect, int radius)
        {
            var path = new GraphicsPath();
            int d = radius * 2;
            path.AddArc(rect.X, rect.Y, d, d, 180, 90);
            path.AddArc(rect.Right - d, rect.Y, d, d, 270, 90);
            path.AddArc(rect.Right - d, rect.Bottom - d, d, d, 0, 90);
            path.AddArc(rect.X, rect.Bottom - d, d, d, 90, 90);
            path.CloseFigure();
            return path;
        }

        private void ApplyToastPalette(string theme)
        {
            string key = (theme ?? "").Trim().ToLowerInvariant();
            switch (key)
            {
                case "dark":
                    bgCard = Color.FromArgb(26, 31, 41);
                    borderCol = Color.FromArgb(62, 76, 98);
                    titleCol = Color.FromArgb(242, 246, 252);
                    bodyCol = Color.FromArgb(186, 198, 214);
                    accentBg = Color.FromArgb(30, 119, 82);
                    accentFg = Color.White;
                    break;
                case "warm":
                    bgCard = Color.FromArgb(255, 250, 238);
                    borderCol = Color.FromArgb(228, 198, 138);
                    titleCol = Color.FromArgb(58, 42, 18);
                    bodyCol = Color.FromArgb(106, 82, 46);
                    accentBg = Color.FromArgb(196, 122, 28);
                    accentFg = Color.White;
                    break;
                case "slate":
                    bgCard = Color.FromArgb(244, 247, 251);
                    borderCol = Color.FromArgb(196, 208, 222);
                    titleCol = Color.FromArgb(30, 41, 59);
                    bodyCol = Color.FromArgb(71, 85, 105);
                    accentBg = Color.FromArgb(59, 108, 172);
                    accentFg = Color.White;
                    break;
                case "purple":
                    bgCard = Color.FromArgb(250, 246, 255);
                    borderCol = Color.FromArgb(210, 192, 238);
                    titleCol = Color.FromArgb(49, 28, 78);
                    bodyCol = Color.FromArgb(92, 68, 126);
                    accentBg = Color.FromArgb(118, 74, 188);
                    accentFg = Color.White;
                    break;
                default:
                    bgCard = Color.FromArgb(244, 251, 246);
                    borderCol = Color.FromArgb(174, 214, 188);
                    titleCol = Color.FromArgb(20, 44, 30);
                    bodyCol = Color.FromArgb(58, 86, 68);
                    accentBg = Color.FromArgb(30, 119, 82);
                    accentFg = Color.White;
                    break;
            }
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            base.OnPaint(e);
            Graphics g = e.Graphics;
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.TextRenderingHint = TextRenderingHint.ClearTypeGridFit;

            using (var bgBrush = new SolidBrush(bgCard))
            {
                g.FillRectangle(bgBrush, ClientRectangle);
            }
            using (GraphicsPath borderPath = CreateRoundedPath(new Rectangle(1, 1, Width - 3, Height - 3), 19))
            using (var borderPen = new Pen(borderCol, 1.6f))
            {
                g.DrawPath(borderPen, borderPath);
            }

            using (var dotBrush = new SolidBrush(Color.FromArgb(7, 181, 105)))
            {
                g.FillEllipse(dotBrush, 20, 20, 10, 10);
            }
            using (var titleFont = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Bold))
            using (var titleBrush = new SolidBrush(titleCol))
            using (var sfTitle = new StringFormat { Trimming = StringTrimming.EllipsisCharacter, FormatFlags = StringFormatFlags.NoWrap })
            {
                var titleRect = new RectangleF(38, 14, 384, 24);
                g.DrawString(headerTitle, titleFont, titleBrush, titleRect, sfTitle);
            }

            if (hoverClose)
            {
                using (var closeHoverBrush = new SolidBrush(Color.FromArgb(36, 128, 128, 128)))
                {
                    g.FillEllipse(closeHoverBrush, closeRect);
                }
            }
            using (var closeFont = new Font("Segoe UI Symbol", 9.5f, FontStyle.Bold))
            using (var closeBrush = new SolidBrush(bodyCol))
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("✕", closeFont, closeBrush, closeRect, sfCenter);
            }

            using (var bodyFont = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Regular))
            using (var bodyBrush = new SolidBrush(bodyCol))
            using (var sfBody = new StringFormat { Trimming = StringTrimming.EllipsisCharacter })
            {
                var bodyRect = new RectangleF(20, 48, 430, 56);
                g.DrawString(messagePreview, bodyFont, bodyBrush, bodyRect, sfBody);
            }

            using (var subFont = new Font("Microsoft YaHei UI", 8.5f, FontStyle.Regular))
            using (var subBrush = new SolidBrush(Color.FromArgb(165, bodyCol)))
            {
                g.DrawString("不抢焦点静默提醒 · 18秒自动收起", subFont, subBrush, new PointF(20, 121));
            }

            using (GraphicsPath pillPath = CreateRoundedPath(actionPillRect, 15))
            using (var pillBrush = new SolidBrush(hoverAction ? ControlPaint.Light(accentBg, 0.12f) : accentBg))
            {
                g.FillPath(pillBrush, pillPath);
            }
            using (var actFont = new Font("Microsoft YaHei UI", 9f, FontStyle.Bold))
            using (var actBrush = new SolidBrush(accentFg))
            using (var sfPill = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("点击进入聊天  ›", actFont, actBrush, actionPillRect, sfPill);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                autoDismissTimer.Dispose();
                if (Region != null)
                {
                    Region.Dispose();
                    Region = null;
                }
            }
            base.Dispose(disposing);
        }
    }
}
