using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Net;
using System.Net.NetworkInformation;
using System.Net.Sockets;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Shared path resolver and window lifecycle coordinator for the 316MB real tools\arcade\ ecosystem:
    ///   - Standalone WebView2 Arcade Lobby &amp; game launcher (Tank, Cocos, Happy, Moyu, MiniGames)
    ///   - Maximized standalone WebView2 FC 517-ROM JSNES Emulator window (1P / 2P)
    ///   - Native WinForms RepublicWindow (红色警戒2：共和国之辉 · Win10/11 repair, LAN IPv4 check &amp; launch)
    ///   - Boss-Key instant hide &amp; restore across all open game windows
    ///
    /// Integration contract for Program.cs (R-INT2):
    ///   - case "open_arcade_window": ArcadeHostManager.OpenArcadeLobby(this, user, baseDir, Icon, entry);
    ///   - case "open_fc_window": ArcadeHostManager.OpenFcWindow(this, twoPlayers, baseDir, Icon);
    ///   - case "open_republic_window": ArcadeHostManager.OpenRepublicWindow(this, user, baseDir, Icon);
    ///   - case "boss_key_hide_arcade": ArcadeHostManager.BossKeyHideAll();
    ///   - case "boss_key_restore_arcade": ArcadeHostManager.BossKeyRestoreAll();
    ///   - On Boss Key global hotkey: ArcadeHostManager.ToggleBossKey();
    /// </summary>
    internal static class ArcadeHostManager
    {
        private static readonly object SyncLock = new object();
        private static ArcadeLobbyForm lobbyForm;
        private static FcEmulatorHostForm fcForm;
        private static RepublicLanHostForm republicForm;
        private static bool bossHidden;
        private static bool lobbyWasVisible;
        private static bool fcWasVisible;
        private static bool republicWasVisible;

        public static bool IsBossHidden
        {
            get { return bossHidden; }
        }

        public static string ResolveArcadeDir(string baseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string[] candidates = new string[]
            {
                Path.Combine(baseDir ?? "", "tools", "arcade"),
                RuntimeLinksStore.ReadLink("arcade"),
                Environment.GetEnvironmentVariable("HUAHUA_ARCADE_DIR"),
                Path.Combine(RuntimeLinksStore.GetDataRoot(), "runtimes", "arcade"),
                Path.Combine(localApp, "花花的工具箱", "tools", "arcade"),
                Path.Combine(localApp, "HuahuaToolboxV6", "tools", "arcade")
            };

            for (int i = 0; i < candidates.Length; i++)
            {
                string valid = NormalizeArcadeDir(candidates[i]);
                if (!string.IsNullOrEmpty(valid)) return valid;
            }

            string cur = baseDir;
            for (int depth = 0; depth < 6 && !string.IsNullOrEmpty(cur); depth++)
            {
                string valid = NormalizeArcadeDir(Path.Combine(cur, "tools", "arcade"));
                if (!string.IsNullOrEmpty(valid)) return valid;
                cur = Path.GetDirectoryName(cur);
            }
            return "";
        }

        public static string NormalizeArcadeDir(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean)) clean = Path.GetDirectoryName(clean);
                if (string.IsNullOrEmpty(clean) || !Directory.Exists(clean)) return "";

                string[] tries = new string[]
                {
                    clean,
                    Path.Combine(clean, "tools", "arcade"),
                    Path.Combine(clean, "arcade")
                };
                for (int i = 0; i < tries.Length; i++)
                {
                    string d = tries[i];
                    if (!Directory.Exists(d)) continue;
                    if (File.Exists(Path.Combine(d, "index.html")) ||
                        File.Exists(Path.Combine(d, "tank.html")) ||
                        Directory.Exists(Path.Combine(d, "fcgame", "roms")))
                    {
                        return Path.GetFullPath(d);
                    }
                }
            }
            catch
            {
            }
            return "";
        }

        public static int CountFcRoms(string arcadeDir)
        {
            if (string.IsNullOrEmpty(arcadeDir)) return 0;
            string romsDir = Path.Combine(arcadeDir, "fcgame", "roms");
            if (!Directory.Exists(romsDir)) return 0;
            try
            {
                return Directory.GetFiles(romsDir, "*.nes", SearchOption.TopDirectoryOnly).Length;
            }
            catch
            {
                return 0;
            }
        }

        public static NativeLaunchResult OpenArcadeLobby(
            IWin32Window owner,
            string userName,
            string baseDir,
            Icon appIcon,
            string entryRelPath,
            Action<string, int> onScoreRecorded)
        {
            string arcadeDir = ResolveArcadeDir(baseDir);
            if (string.IsNullOrEmpty(arcadeDir))
            {
                return new NativeLaunchResult
                {
                    Ok = false,
                    Path = "",
                    Error = "未在本机检测到 tools\\arcade 游戏资产目录，请先挂载或安装完整资源包。"
                };
            }

            lock (SyncLock)
            {
                bossHidden = false;
                if (lobbyForm == null || lobbyForm.IsDisposed)
                {
                    lobbyForm = new ArcadeLobbyForm(arcadeDir, userName, appIcon, entryRelPath, onScoreRecorded);
                }
                else if (!string.IsNullOrWhiteSpace(entryRelPath))
                {
                    lobbyForm.NavigateEntry(entryRelPath);
                }
                ShowAndActivate(lobbyForm, owner);
            }

            return new NativeLaunchResult
            {
                Ok = true,
                Path = arcadeDir,
                Error = ""
            };
        }

        public static NativeLaunchResult OpenFcWindow(
            IWin32Window owner,
            bool twoPlayers,
            string baseDir,
            Icon appIcon)
        {
            string arcadeDir = ResolveArcadeDir(baseDir);
            if (string.IsNullOrEmpty(arcadeDir) || !File.Exists(Path.Combine(arcadeDir, "fcgame", "index.html")))
            {
                return new NativeLaunchResult
                {
                    Ok = false,
                    Path = arcadeDir,
                    Error = "未在本机检测到 FC 怀旧模拟器资产 (tools\\arcade\\fcgame\\index.html)。"
                };
            }

            lock (SyncLock)
            {
                bossHidden = false;
                if (fcForm != null && !fcForm.IsDisposed)
                {
                    fcForm.Close();
                    fcForm.Dispose();
                    fcForm = null;
                }
                fcForm = new FcEmulatorHostForm(arcadeDir, twoPlayers, appIcon);
                ShowAndActivate(fcForm, owner);
            }

            return new NativeLaunchResult
            {
                Ok = true,
                Path = Path.Combine(arcadeDir, "fcgame"),
                Error = ""
            };
        }

        public static NativeLaunchResult OpenRepublicWindow(
            IWin32Window owner,
            string userName,
            string baseDir,
            Icon appIcon)
        {
            string arcadeDir = ResolveArcadeDir(baseDir);
            lock (SyncLock)
            {
                bossHidden = false;
                if (republicForm == null || republicForm.IsDisposed)
                {
                    republicForm = new RepublicLanHostForm(arcadeDir, userName, appIcon);
                }
                ShowAndActivate(republicForm, owner);
            }

            return new NativeLaunchResult
            {
                Ok = true,
                Path = string.IsNullOrEmpty(arcadeDir) ? "" : Path.Combine(arcadeDir, "republic"),
                Error = ""
            };
        }

        public static void BossKeyHideAll()
        {
            lock (SyncLock)
            {
                bossHidden = true;
                lobbyWasVisible = ConcealForm(lobbyForm);
                fcWasVisible = ConcealForm(fcForm);
                republicWasVisible = ConcealForm(republicForm);
            }
        }

        public static void BossKeyRestoreAll()
        {
            lock (SyncLock)
            {
                if (!bossHidden) return;
                bossHidden = false;
                if (lobbyWasVisible) RestoreForm(lobbyForm);
                if (fcWasVisible) RestoreForm(fcForm);
                if (republicWasVisible) RestoreForm(republicForm);
                lobbyWasVisible = false;
                fcWasVisible = false;
                republicWasVisible = false;
            }
        }

        public static bool ToggleBossKey()
        {
            if (bossHidden)
            {
                BossKeyRestoreAll();
                return false;
            }
            BossKeyHideAll();
            return true;
        }

        public static void DisposeAll()
        {
            lock (SyncLock)
            {
                CloseAndDispose(ref lobbyForm);
                CloseAndDispose(ref fcForm);
                CloseAndDispose(ref republicForm);
            }
        }

        private static bool ConcealForm(Form f)
        {
            if (f == null || f.IsDisposed || !f.Visible) return false;
            f.ShowInTaskbar = false;
            f.Hide();
            return true;
        }

        private static void RestoreForm(Form f)
        {
            if (f == null || f.IsDisposed) return;
            f.ShowInTaskbar = true;
            f.Show();
            if (f.WindowState == FormWindowState.Minimized)
            {
                f.WindowState = FormWindowState.Normal;
            }
            f.Activate();
        }

        private static void ShowAndActivate(Form f, IWin32Window owner)
        {
            if (f == null || f.IsDisposed) return;
            f.ShowInTaskbar = true;
            if (!f.Visible)
            {
                if (owner != null) f.Show(owner);
                else f.Show();
            }
            if (f.WindowState == FormWindowState.Minimized)
            {
                f.WindowState = FormWindowState.Normal;
            }
            f.Activate();
        }

        private static void CloseAndDispose<T>(ref T form) where T : Form
        {
            if (form == null) return;
            try
            {
                if (!form.IsDisposed)
                {
                    form.Close();
                    form.Dispose();
                }
            }
            catch
            {
            }
            form = null;
        }
    }

    /// <summary>
    /// Standalone WebView2 Arcade Lobby window serving real tools\arcade\ via arcade.huahua.local virtual host.
    /// </summary>
    internal sealed class ArcadeLobbyForm : Form
    {
        private readonly string arcadeDir;
        private readonly string userName;
        private readonly Icon iconRef;
        private readonly Action<string, int> scoreCallback;
        private readonly WebView2 browser = new WebView2 { Dock = DockStyle.Fill };
        private readonly Label errorBanner = new Label { Dock = DockStyle.Top, Height = 34, Visible = false, ForeColor = Color.Firebrick, Padding = new Padding(10, 8, 10, 0) };
        private string pendingEntry;
        private bool webReady;

        public ArcadeLobbyForm(string dir, string user, Icon appIcon, string initialEntry, Action<string, int> onScore)
        {
            arcadeDir = dir;
            userName = string.IsNullOrWhiteSpace(user) ? "花花创作者" : user.Trim();
            iconRef = appIcon;
            scoreCallback = onScore;
            pendingEntry = SanitizeEntry(initialEntry);

            Text = "花花游戏厅 · 真实街机 / Cocos / 摸鱼 / FC / 红警";
            Size = new Size(1280, 860);
            MinimumSize = new Size(980, 680);
            StartPosition = FormStartPosition.CenterScreen;
            if (appIcon != null) Icon = appIcon;

            Controls.Add(browser);
            Controls.Add(errorBanner);

            Shown += async delegate
            {
                await InitializeWebViewAsync();
            };
        }

        public void NavigateEntry(string relEntry)
        {
            pendingEntry = SanitizeEntry(relEntry);
            if (webReady && !IsDisposed && browser.CoreWebView2 != null)
            {
                browser.Source = new Uri("https://arcade.huahua.local/" + pendingEntry);
            }
        }

        private static string SanitizeEntry(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return "index.html";
            string clean = raw.Trim().Replace('\\', '/').TrimStart('/');
            if (clean.Contains("..")) return "index.html";
            return clean;
        }

        private async Task InitializeWebViewAsync()
        {
            try
            {
                string profileDir = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolbox", "ArcadeBrowser");
                CoreWebView2EnvironmentOptions opts = new CoreWebView2EnvironmentOptions(
                    "--disable-background-timer-throttling --disable-renderer-backgrounding --disable-backgrounding-occluded-windows");
                CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, profileDir, opts);
                if (IsDisposed) return;

                await browser.EnsureCoreWebView2Async(env);
                if (IsDisposed) return;

                browser.CoreWebView2.SetVirtualHostNameToFolderMapping(
                    "arcade.huahua.local",
                    arcadeDir,
                    CoreWebView2HostResourceAccessKind.DenyCors);
                browser.CoreWebView2.Settings.AreDevToolsEnabled = false;
                browser.CoreWebView2.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs e)
                {
                    e.Handled = true;
                };
                browser.CoreWebView2.NavigationStarting += delegate(object s, CoreWebView2NavigationStartingEventArgs e)
                {
                    if (!e.Uri.StartsWith("https://arcade.huahua.local/", StringComparison.OrdinalIgnoreCase))
                    {
                        e.Cancel = true;
                    }
                };
                browser.CoreWebView2.WebMessageReceived += OnArcadeWebMessage;
                webReady = true;
                browser.Source = new Uri("https://arcade.huahua.local/" + pendingEntry);
            }
            catch (Exception ex)
            {
                if (!IsDisposed)
                {
                    errorBanner.Text = "游戏厅启动失败：" + ex.Message;
                    errorBanner.Visible = true;
                }
            }
        }

        private void OnArcadeWebMessage(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            if (IsDisposed || browser.CoreWebView2 == null) return;
            try
            {
                Dictionary<string, object> msg = JsonHelper.ParseObject(e.WebMessageAsJson);
                if (msg == null) return;

                string action = JsonHelper.GetString(msg, "Action", "");
                if (string.IsNullOrEmpty(action)) action = JsonHelper.GetString(msg, "action", "");
                string actLow = action.Trim().ToLowerInvariant();

                if (actLow == "hello")
                {
                    PostReply(action, new Dictionary<string, object> { { "user", userName } });
                    return;
                }
                if (actLow == "fcopen")
                {
                    string mode = JsonHelper.GetString(msg, "Mode", "1");
                    ArcadeHostManager.OpenFcWindow(this, mode == "2", Path.GetDirectoryName(Path.GetDirectoryName(arcadeDir)), iconRef);
                    PostReply(action, new Dictionary<string, object> { { "opened", true } });
                    return;
                }
                if (actLow == "republicopen")
                {
                    ArcadeHostManager.OpenRepublicWindow(this, userName, Path.GetDirectoryName(Path.GetDirectoryName(arcadeDir)), iconRef);
                    PostReply(action, new Dictionary<string, object> { { "opened", true } });
                    return;
                }
                if (actLow == "save" || actLow == "record")
                {
                    string game = JsonHelper.GetString(msg, "Game", "tank");
                    int score = JsonHelper.GetInt(msg, "Score", 0);
                    if (score > 0 && scoreCallback != null)
                    {
                        scoreCallback(game, score);
                    }
                    PostReply(action, new Dictionary<string, object> { { "saved", true }, { "warning", "" } });
                    return;
                }
                if (actLow == "best")
                {
                    PostReply(action, new Dictionary<string, object> { { "best", new object[0] } });
                    return;
                }
                if (actLow == "list" || actLow == "boardlist" || actLow == "ddzlist")
                {
                    PostReply(action, new Dictionary<string, object> { { "rooms", new object[0] } });
                    return;
                }
                PostReply(action, new Dictionary<string, object> { { "ok", true } });
            }
            catch (Exception ex)
            {
                if (!IsDisposed && browser.CoreWebView2 != null)
                {
                    browser.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(new Dictionary<string, object>
                    {
                        { "error", ex.Message }
                    }));
                }
            }
        }

        private void PostReply(string action, object data)
        {
            if (IsDisposed || browser.CoreWebView2 == null) return;
            browser.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(new Dictionary<string, object>
            {
                { "action", action },
                { "data", data }
            }));
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                browser.Dispose();
                errorBanner.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Maximized standalone WebView2 FC Emulator window serving all 517 real .nes ROMs via JSNES 2.1.0.
    /// </summary>
    internal sealed class FcEmulatorHostForm : Form
    {
        private readonly string arcadeDir;
        private readonly bool twoPlayers;
        private readonly WebView2 browser = new WebView2 { Dock = DockStyle.Fill };

        public FcEmulatorHostForm(string dir, bool coopTwoPlayers, Icon appIcon)
        {
            arcadeDir = dir;
            twoPlayers = coopTwoPlayers;
            int romCount = ArcadeHostManager.CountFcRoms(dir);

            Text = "FC 怀旧游戏（" + romCount + " 款真卡带 · " + (twoPlayers ? "双人同机" : "单人模式") + "）";
            Size = new Size(1440, 940);
            MinimumSize = new Size(960, 640);
            StartPosition = FormStartPosition.CenterScreen;
            WindowState = FormWindowState.Maximized;
            if (appIcon != null) Icon = appIcon;

            Controls.Add(browser);

            Shown += async delegate
            {
                try
                {
                    string profile = Path.Combine(
                        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                        "HuahuaToolbox", "FcBrowser");
                    CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, profile);
                    if (IsDisposed) return;

                    await browser.EnsureCoreWebView2Async(env);
                    if (IsDisposed) return;

                    browser.CoreWebView2.SetVirtualHostNameToFolderMapping(
                        "fc.huahua.local",
                        arcadeDir,
                        CoreWebView2HostResourceAccessKind.DenyCors);
                    browser.CoreWebView2.NavigationStarting += delegate(object s, CoreWebView2NavigationStartingEventArgs e)
                    {
                        if (!e.Uri.StartsWith("https://fc.huahua.local/", StringComparison.OrdinalIgnoreCase))
                        {
                            e.Cancel = true;
                        }
                    };
                    browser.CoreWebView2.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs e)
                    {
                        e.Handled = true;
                    };
                    browser.Source = new Uri("https://fc.huahua.local/fcgame/index.html?mode=" + (twoPlayers ? "2" : "1"));
                }
                catch (Exception ex)
                {
                    if (!IsDisposed)
                    {
                        Label err = new Label
                        {
                            Dock = DockStyle.Top,
                            Height = 56,
                            ForeColor = Color.Firebrick,
                            Padding = new Padding(12),
                            Text = "FC 模拟器启动失败：" + ex.Message
                        };
                        Controls.Add(err);
                        err.BringToFront();
                    }
                }
            };
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                browser.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Native WinForms Red Alert 2: Republic of China (共和国之辉) LAN launcher &amp; Win10/11 compatibility helper.
    /// </summary>
    internal sealed class RepublicLanHostForm : Form
    {
        private readonly string arcadeDir;
        private readonly string userName;
        private readonly TextBox infoBox = new TextBox
        {
            Dock = DockStyle.Fill,
            Multiline = true,
            ReadOnly = true,
            ScrollBars = ScrollBars.Vertical,
            Font = new Font("Consolas", 10f),
            BackColor = Color.White
        };
        private readonly Label statusLabel = new Label
        {
            Dock = DockStyle.Bottom,
            Height = 46,
            Padding = new Padding(12, 8, 12, 8),
            Text = "就绪：请核验本机私网 IPv4 地址、运行 Win10/11 兼容修复或启动共和国之辉。"
        };
        private readonly FlowLayoutPanel actionBar = new FlowLayoutPanel
        {
            Dock = DockStyle.Bottom,
            Height = 54,
            Padding = new Padding(10, 8, 10, 8),
            BackColor = Color.FromArgb(245, 247, 250)
        };

        public RepublicLanHostForm(string dir, string user, Icon appIcon)
        {
            arcadeDir = dir ?? "";
            userName = string.IsNullOrWhiteSpace(user) ? Environment.UserName : user.Trim();

            Text = "红色警戒2：共和国之辉 · 局域网联机与启动修复";
            ClientSize = new Size(860, 560);
            MinimumSize = new Size(720, 480);
            StartPosition = FormStartPosition.CenterScreen;
            Font = new Font("Microsoft YaHei UI", 9.5f);
            BackColor = Color.FromArgb(245, 247, 250);
            if (appIcon != null) Icon = appIcon;

            Label guide = new Label
            {
                Dock = DockStyle.Top,
                Height = 82,
                Padding = new Padding(14, 12, 14, 8),
                Text = "共和国之辉 · 原生兼容修复与局域网联机控制台（当前玩家：" + userName + "）\r\n" +
                       "① 首次在 Win10/Win11 运行建议先执行「Win10/11 启动兼容修复」解决黑屏与切屏崩溃。\r\n" +
                       "② 联机时请确认同局域网私网 IPv4 互通，启动游戏后进入「网络」创建或加入房主。"
            };

            AddActionButton("启动共和国之辉 (Game.exe)", delegate { LaunchRepublicExe(); });
            AddActionButton("Win10/11 启动兼容修复", delegate { RunCompatibilityRepair(); });
            AddActionButton("放行局域网防火墙", delegate { AllowLanFirewall(); });
            AddActionButton("刷新本机检测", delegate { RefreshStatusText(); });

            Controls.Add(infoBox);
            Controls.Add(actionBar);
            Controls.Add(statusLabel);
            Controls.Add(guide);

            RefreshStatusText();
        }

        private void AddActionButton(string title, EventHandler onClick)
        {
            Button btn = new Button
            {
                Text = title,
                AutoSize = true,
                Height = 34,
                Padding = new Padding(10, 0, 10, 0),
                Margin = new Padding(4)
            };
            btn.Click += onClick;
            actionBar.Controls.Add(btn);
        }

        private string ResolveInstalledGameExe()
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string[] candidates = new string[]
            {
                Path.Combine(localApp, "HuahuaToolbox", "Republic", "Game.exe"),
                Path.Combine(localApp, "HuahuaToolbox", "RepublicOfChina", "Game.exe"),
                Path.Combine(localApp, "HuahuaToolboxV6", "Republic", "Game.exe"),
                string.IsNullOrEmpty(arcadeDir) ? "" : Path.Combine(arcadeDir, "republic", "Game.exe")
            };
            for (int i = 0; i < candidates.Length; i++)
            {
                if (!string.IsNullOrEmpty(candidates[i]) && File.Exists(candidates[i]))
                {
                    return candidates[i];
                }
            }
            return "";
        }

        private static List<string> EnumeratePrivateLanIPv4()
        {
            List<string> results = new List<string>();
            try
            {
                NetworkInterface[] nics = NetworkInterface.GetAllNetworkInterfaces();
                for (int i = 0; i < nics.Length; i++)
                {
                    NetworkInterface nic = nics[i];
                    if (nic.OperationalStatus != OperationalStatus.Up ||
                        nic.NetworkInterfaceType == NetworkInterfaceType.Loopback)
                    {
                        continue;
                    }
                    UnicastIPAddressInformationCollection addrs = nic.GetIPProperties().UnicastAddresses;
                    for (int j = 0; j < addrs.Count; j++)
                    {
                        IPAddress ip = addrs[j].Address;
                        if (ip == null || ip.AddressFamily != AddressFamily.InterNetwork) continue;
                        byte[] b = ip.GetAddressBytes();
                        if (b.Length != 4 || b[3] == 0 || b[3] == 255) continue;
                        bool isPrivate = (b[0] == 192 && b[1] == 168) ||
                                         (b[0] == 10) ||
                                         (b[0] == 172 && b[1] >= 16 && b[1] <= 31);
                        if (!isPrivate) continue;
                        string ipStr = ip.ToString();
                        if (!results.Contains(ipStr)) results.Add(ipStr);
                    }
                }
            }
            catch
            {
            }
            return results;
        }

        private void RefreshStatusText()
        {
            string manifestPath = string.IsNullOrEmpty(arcadeDir) ? "" : Path.Combine(arcadeDir, "republic", "install-manifest.json");
            string repairPath = string.IsNullOrEmpty(arcadeDir) ? "" : Path.Combine(arcadeDir, "republic", "repair-compatibility.ps1");
            string gameExe = ResolveInstalledGameExe();
            List<string> ips = EnumeratePrivateLanIPv4();

            StringBuilder sb = new StringBuilder();
            sb.AppendLine("=== 共和国之辉 · 本机环境核验 ===");
            sb.AppendLine("游戏资产目录: " + (string.IsNullOrEmpty(arcadeDir) ? "未检测到 tools\\arcade" : arcadeDir));
            sb.AppendLine("安装清单 manifest: " + (File.Exists(manifestPath) ? manifestPath : "未找到"));
            sb.AppendLine("兼容修复脚本: " + (File.Exists(repairPath) ? repairPath : "未找到"));
            sb.AppendLine("已安装 Game.exe: " + (string.IsNullOrEmpty(gameExe) ? "尚未安装（可从团队共享盘安装）" : gameExe));
            sb.AppendLine("本机私网 IPv4 网卡: " + (ips.Count > 0 ? string.Join(", ", ips.ToArray()) : "未检测到可用私网 IPv4"));
            sb.AppendLine();
            if (File.Exists(repairPath))
            {
                try
                {
                    sb.AppendLine("--- repair-compatibility.ps1 ---");
                    sb.AppendLine(File.ReadAllText(repairPath, Encoding.UTF8));
                }
                catch
                {
                }
            }
            infoBox.Text = sb.ToString();
        }

        private void LaunchRepublicExe()
        {
            string gameExe = ResolveInstalledGameExe();
            if (string.IsNullOrEmpty(gameExe))
            {
                statusLabel.Text = "未找到已安装的 Game.exe，请先完成共和国之辉客户端安装。";
                MessageBox.Show(this, "本机尚未安装共和国之辉主程序 (Game.exe)。", "启动提示", MessageBoxButtons.OK, MessageBoxIcon.Information);
                return;
            }
            try
            {
                ProcessStartInfo psi = new ProcessStartInfo(gameExe);
                psi.WorkingDirectory = Path.GetDirectoryName(gameExe);
                psi.UseShellExecute = true;
                Process.Start(psi);
                statusLabel.Text = "已启动共和国之辉：" + gameExe;
            }
            catch (Exception ex)
            {
                statusLabel.Text = "启动失败：" + ex.Message;
            }
        }

        private void RunCompatibilityRepair()
        {
            string repairPath = string.IsNullOrEmpty(arcadeDir) ? "" : Path.Combine(arcadeDir, "republic", "repair-compatibility.ps1");
            if (string.IsNullOrEmpty(repairPath) || !File.Exists(repairPath))
            {
                statusLabel.Text = "未找到 tools\\arcade\\republic\\repair-compatibility.ps1 脚本。";
                return;
            }
            try
            {
                string gameExe = ResolveInstalledGameExe();
                string gameDir = string.IsNullOrEmpty(gameExe) ? Path.GetDirectoryName(repairPath) : Path.GetDirectoryName(gameExe);
                ProcessStartInfo psi = new ProcessStartInfo("powershell.exe",
                    "-NoProfile -ExecutionPolicy Bypass -File \"" + repairPath + "\" -GameDir \"" + gameDir + "\"");
                psi.UseShellExecute = true;
                psi.Verb = "runas";
                Process.Start(psi);
                statusLabel.Text = "已请求管理员权限执行 Win10/11 启动兼容修复脚本。";
            }
            catch (Exception ex)
            {
                statusLabel.Text = "兼容修复已取消或失败：" + ex.Message;
            }
        }

        private void AllowLanFirewall()
        {
            string gameExe = ResolveInstalledGameExe();
            if (string.IsNullOrEmpty(gameExe))
            {
                statusLabel.Text = "请先安装 Game.exe 后再放行局域网防火墙规则。";
                return;
            }
            try
            {
                string safeExe = gameExe.Replace("'", "''");
                string ps = "$ErrorActionPreference='Stop';" +
                            "Get-NetFirewallRule -DisplayName 'HuahuaRepublicGame' -ErrorAction SilentlyContinue | Remove-NetFirewallRule;" +
                            "New-NetFirewallRule -DisplayName 'HuahuaRepublicGame' -Direction Inbound -Action Allow -Profile Private,Domain -RemoteAddress LocalSubnet -Protocol UDP -Program '" + safeExe + "' | Out-Null;";
                string encoded = Convert.ToBase64String(Encoding.Unicode.GetBytes(ps));
                ProcessStartInfo psi = new ProcessStartInfo("powershell.exe", "-NoProfile -NonInteractive -EncodedCommand " + encoded);
                psi.UseShellExecute = true;
                psi.Verb = "runas";
                psi.WindowStyle = ProcessWindowStyle.Hidden;
                Process.Start(psi);
                statusLabel.Text = "已请求放行共和国之辉专用/域局域网 UDP 防火墙规则。";
            }
            catch (Exception ex)
            {
                statusLabel.Text = "防火墙设置未完成：" + ex.Message;
            }
        }
    }
}
