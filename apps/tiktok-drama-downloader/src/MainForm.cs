using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Net;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace TikTokDramaDownloader
{
    internal sealed class AutoVerifyOptions
    {
        public string DramaUrl = "";
        public string OutputRootDir = "";
        public string ReportJsonPath = "";
        public string BrowserMode = "chrome";
    }

    internal sealed partial class MainForm : Form
    {
        public const string AppVersionString = "3.1.0";
        public static Size? StartupWindowSizeOverride;
        public static string CaptureUiPngPath;
        public static string CaptureParseUrl;
        public static string CaptureInputOnly;

        private readonly AppSettings _settings;
        private readonly BrowserDirectStreamServer _directStreamServer;
        private readonly LocalUsProxyRelay _usProxyRelay;
        private readonly AutoVerifyOptions _autoVerify;

        private CoreWebView2Environment _webEnv;
        private CoreWebView2Environment _domesticWebEnv;
        private SplitContainer _split;
        private WebView2 _uiWebView;
        private Panel _browserContainer;
        private WebView2 _browserBarWebView;
        private WebView2 _tiktokWebView;
        private WebView2 _domesticWebView;
        private WebView2 _downloaderWebView; // Dedicated hidden same-origin WebView2 for uninterrupted binary streaming!
        private WebView2 _domesticExtractorWebView; // Dedicated off-screen Domestic Direct (--no-proxy-server) WebView2 for Douyin/XHS stream extraction!
        private Panel _fallbackPanel;
        private string _currentBrowserUrl = "https://www.tiktok.com/";
        private string _currentDomesticBrowserUrl = "https://www.douyin.com/";

        private DramaCatalog _currentCatalog;
        private string _lastCatalogError = "";
        private CancellationTokenSource _batchCts;
        private volatile bool _isDownloading;
        private volatile bool _isReadingCatalog;
        private volatile bool _isPaused;
        private bool _tiktokBrowserBooted;
        private bool _domesticBrowserBooted;
        private bool _isDomesticBrowserActive;
        private string _activeSelectedPlatform = PlatformNames.Auto;
        private bool _downloaderWebViewReady;

        private readonly object _netUrlsLock = new object();
        private readonly List<string> _capturedMediaUrls = new List<string>();
        private readonly object _domNetUrlsLock = new object();
        private readonly List<string> _domesticExtractorMediaUrls = new List<string>();
        private readonly List<string> _domesticBrowserMediaUrls = new List<string>();
        private readonly SemaphoreSlim _domesticExtractLock = new SemaphoreSlim(1, 1);
        private bool _isTikTokLoggedIn;
        private UsRegionStatus _lastUsStatus;
        private PlatformDecisionResult _lastPlatformDecision;
        private readonly SemaphoreSlim _usCheckLock = new SemaphoreSlim(1, 1);

        public MainForm(AutoVerifyOptions autoVerify = null)
        {
            _autoVerify = autoVerify;
            _settings = AppSettings.Load();
            if (_autoVerify != null && !string.IsNullOrWhiteSpace(_autoVerify.OutputRootDir))
            {
                _settings.DownloadRoot = _autoVerify.OutputRootDir;
                _settings.BrowserMode = string.IsNullOrWhiteSpace(_autoVerify.BrowserMode) ? "chrome" : _autoVerify.BrowserMode;
            }

            _directStreamServer = new BrowserDirectStreamServer();
            _usProxyRelay = new LocalUsProxyRelay();
            _usProxyRelay.RefreshUpstream(_settings.ProxyUrl, forceDetect: true);

            Text = "全能短剧与视频下载器 v" + AppVersionString + " · TikTok / YouTube / 抖音 / 小红书 / B站 / 红果 全能直下版";
            StartPosition = FormStartPosition.CenterScreen;
            MinimumSize = new Size(740, 520);
            Rectangle wa = Screen.PrimaryScreen != null ? Screen.PrimaryScreen.WorkingArea : new Rectangle(0, 0, 1366, 768);
            int initW = Math.Max(760, Math.Min(1260, wa.Width - 36));
            int initH = Math.Max(540, Math.Min(800, wa.Height - 36));
            if (StartupWindowSizeOverride.HasValue)
            {
                initW = Math.Max(740, StartupWindowSizeOverride.Value.Width);
                initH = Math.Max(520, StartupWindowSizeOverride.Value.Height);
            }
            Size = new Size(initW, initH);
            BackColor = Color.FromArgb(9, 11, 16);
            ForeColor = Color.FromArgb(242, 244, 250);
            Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Regular);

            try
            {
                Icon exeIcon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
                if (exeIcon != null) Icon = exeIcon;
            }
            catch { }

            BuildLayout();
        }

        private string EffectiveProxyUrl => _usProxyRelay.LocalProxyUrl;

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            NativeWin32.ApplyModernWindowChrome(Handle);
        }

        protected override async void OnShown(EventArgs e)
        {
            base.OnShown(e);
            await InitializeWebViewsAsync();

            if (_autoVerify != null)
            {
                _ = RunAutomatedFullDramaVerificationAsync(_autoVerify);
            }
            else if (!string.IsNullOrWhiteSpace(CaptureUiPngPath))
            {
                _ = RunUiPreviewCaptureAndExitAsync();
            }
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            try { _batchCts?.Cancel(); } catch { }
            try { _directStreamServer?.Dispose(); } catch { }
            try { _usProxyRelay?.Dispose(); } catch { }
            try { ProxyToolboxManager.StopBuiltInEngine(); } catch { }
            try
            {
                if (_settings.RestoreNodeOnExit)
                {
                    UsTikTokNodeManager.RestoreOriginalNodesOnExit();
                }
            }
            catch { }
            try
            {
                if (_autoVerify == null && !_toolboxWorker) _settings.Save();
            }
            catch { }
            base.OnFormClosing(e);
        }

        private void BuildLayout()
        {
            _split = new SplitContainer
            {
                Dock = DockStyle.Fill,
                Orientation = Orientation.Vertical,
                SplitterWidth = 2,
                BackColor = Color.FromArgb(24, 30, 46)
            };
            _split.Panel1.BackColor = Color.FromArgb(9, 11, 16);
            _split.Panel2.BackColor = Color.FromArgb(13, 15, 22);

            _uiWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.FromArgb(9, 11, 16)
            };
            _split.Panel1.Controls.Add(_uiWebView);

            // Hidden 1x1 same-origin stream downloader WebView2 so concurrent binary pipes never collide with episode navigation
            _downloaderWebView = new WebView2
            {
                Size = new Size(1, 1),
                Location = new Point(-200, -200),
                Visible = false,
                TabStop = false
            };
            _split.Panel1.Controls.Add(_downloaderWebView);

            // Off-screen (Visible = true at negative coordinates so Chromium actively hydrates <video> & MSE DASH streams!)
            // Domestic Direct (--no-proxy-server) WebView2 for silent Douyin / Xiaohongshu extraction
            _domesticExtractorWebView = new WebView2
            {
                Size = new Size(420, 740),
                Location = new Point(-3200, -3200),
                Visible = true,
                TabStop = false,
                DefaultBackgroundColor = Color.FromArgb(10, 12, 18)
            };
            _split.Panel1.Controls.Add(_domesticExtractorWebView);

            _browserContainer = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(13, 15, 22)
            };

            _browserBarWebView = new WebView2
            {
                Dock = DockStyle.Top,
                Height = 44,
                DefaultBackgroundColor = Color.FromArgb(17, 21, 33)
            };

            _tiktokWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.FromArgb(10, 12, 18)
            };

            _domesticWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                Visible = false,
                DefaultBackgroundColor = Color.FromArgb(10, 12, 18)
            };

            _browserContainer.Controls.Add(_domesticWebView);
            _browserContainer.Controls.Add(_tiktokWebView);
            _browserContainer.Controls.Add(_browserBarWebView);
            _split.Panel2.Controls.Add(_browserContainer);

            Controls.Add(_split);

            Load += (s, e) =>
            {
                try
                {
                    _split.Panel2Collapsed = !_settings.BrowserPaneExpanded;
                    ApplyResponsiveSplitConstraints(rebalanceSplitter: true);
                }
                catch { }
            };

            _split.SizeChanged += (s, e) =>
            {
                if (!_split.Panel2Collapsed)
                {
                    ApplyResponsiveSplitConstraints(rebalanceSplitter: false);
                }
            };
        }

        private void ApplyResponsiveSplitConstraints(bool rebalanceSplitter)
        {
            if (_split == null || _split.IsDisposed || _split.Panel2Collapsed) return;
            int w = _split.ClientSize.Width;
            if (w < 520) return;

            try
            {
                int p1Min = w >= 1040 ? 480 : (w >= 820 ? 390 : 320);
                int p2Min = w >= 1040 ? 340 : (w >= 820 ? 290 : 230);
                if (p1Min + p2Min + _split.SplitterWidth + 20 > w)
                {
                    p1Min = Math.Max(240, (int)(w * 0.52));
                    p2Min = Math.Max(180, w - p1Min - _split.SplitterWidth - 16);
                }

                // Relax min sizes before adjusting SplitterDistance to avoid WinForms range exceptions
                _split.Panel1MinSize = 160;
                _split.Panel2MinSize = 140;

                int minDist = p1Min;
                int maxDist = Math.Max(minDist, w - p2Min - _split.SplitterWidth);
                int cur = _split.SplitterDistance;
                int desired = rebalanceSplitter
                    ? (int)(w * (w >= 1040 ? 0.61 : 0.57))
                    : cur;

                _split.SplitterDistance = Math.Max(minDist, Math.Min(desired, maxDist));
                _split.Panel1MinSize = p1Min;
                _split.Panel2MinSize = p2Min;
            }
            catch { }
        }

        private static string GetPlatformDefaultHomeUrl(string platform)
        {
            switch ((platform ?? "").Trim().ToLowerInvariant())
            {
                case PlatformNames.Douyin:
                    return "https://www.douyin.com/";
                case PlatformNames.Xiaohongshu:
                    return "https://www.xiaohongshu.com/explore";
                case PlatformNames.Bilibili:
                    return "https://www.bilibili.com/";
                case PlatformNames.Hongguo:
                    return "https://hongguoduanju.com/";
                case PlatformNames.YouTube:
                    return "https://www.youtube.com/";
                default:
                    return TikTokEngine.SiteOrigin + "/";
            }
        }

        private void SwitchRightBrowserChannel(string platform, bool autoNavigateDefaultHome = false)
        {
            if (IsDisposed) return;
            if (InvokeRequired)
            {
                BeginInvoke(new Action(() => SwitchRightBrowserChannel(platform, autoNavigateDefaultHome)));
                return;
            }

            string plat = (platform ?? PlatformNames.Auto).Trim().ToLowerInvariant();
            bool useDomestic = PlatformRouter.UsesDomesticDirect(plat);
            _isDomesticBrowserActive = useDomestic;

            if (_domesticWebView != null) _domesticWebView.Visible = useDomestic;
            if (_tiktokWebView != null) _tiktokWebView.Visible = !useDomestic;

            if (autoNavigateDefaultHome)
            {
                string homeUrl = GetPlatformDefaultHomeUrl(plat);
                if (useDomestic)
                {
                    NavigateDomesticRaw(homeUrl);
                }
                else if (plat == PlatformNames.YouTube)
                {
                    NavigateOverseasRaw(homeUrl);
                }
                else
                {
                    _ = NavigateTikTokUsGuardedAsync(homeUrl);
                }
            }

            SyncBrowserBarState();
        }

        private void NavigateDomesticRaw(string url)
        {
            if (InvokeRequired)
            {
                BeginInvoke(new Action(() => NavigateDomesticRaw(url)));
                return;
            }
            try
            {
                if (_domesticWebView?.CoreWebView2 != null && !string.IsNullOrWhiteSpace(url))
                {
                    _domesticBrowserBooted = true;
                    _currentDomesticBrowserUrl = url;
                    SyncBrowserBarState(isLoading: true);
                    _domesticWebView.CoreWebView2.Navigate(url);
                }
            }
            catch { }
        }

        private void NavigateOverseasRaw(string url)
        {
            if (InvokeRequired)
            {
                BeginInvoke(new Action(() => NavigateOverseasRaw(url)));
                return;
            }
            try
            {
                if (_tiktokWebView?.CoreWebView2 != null && !string.IsNullOrWhiteSpace(url))
                {
                    _tiktokBrowserBooted = true;
                    _currentBrowserUrl = url;
                    SyncBrowserBarState(isLoading: true);
                    _tiktokWebView.CoreWebView2.Navigate(url);
                }
            }
            catch { }
        }

        private void SyncBrowserBarState(bool? isLoading = null)
        {
            if (IsDisposed) return;
            if (InvokeRequired)
            {
                BeginInvoke(new Action(() => SyncBrowserBarState(isLoading)));
                return;
            }
            try
            {
                if (_browserBarWebView?.CoreWebView2 == null) return;
                WebView2 activeView = _isDomesticBrowserActive ? _domesticWebView : _tiktokWebView;
                bool canBack = activeView?.CoreWebView2 != null && activeView.CoreWebView2.CanGoBack;
                string activeUrl = _isDomesticBrowserActive ? (_currentDomesticBrowserUrl ?? "") : (_currentBrowserUrl ?? "");
                string channelMode = _isDomesticBrowserActive
                    ? "domestic"
                    : (string.Equals(_activeSelectedPlatform, PlatformNames.YouTube, StringComparison.OrdinalIgnoreCase) ? "overseas" : "us");

                var payload = new Dictionary<string, object>
                {
                    ["type"] = "sync_bar",
                    ["url"] = activeUrl,
                    ["canGoBack"] = canBack,
                    ["muted"] = _settings.PlayerMuted,
                    ["loggedIn"] = _isTikTokLoggedIn,
                    ["channelMode"] = channelMode,
                    ["platform"] = _activeSelectedPlatform ?? PlatformNames.Auto
                };
                if (isLoading.HasValue)
                    payload["loading"] = isLoading.Value;
                _browserBarWebView.CoreWebView2.PostWebMessageAsJson(JsonUtil.Serialize(payload));
            }
            catch { }
        }

        private async void OnBrowserBarMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            Dictionary<string, object> msg = null;
            try
            {
                string raw = null;
                try { raw = e.TryGetWebMessageAsString(); } catch { }
                if (string.IsNullOrWhiteSpace(raw)) raw = e.WebMessageAsJson;
                msg = JsonUtil.ParseObject(raw);
            }
            catch { }
            if (msg == null) return;

            WebView2 activeView = _isDomesticBrowserActive ? _domesticWebView : _tiktokWebView;

            switch (JsonUtil.GetString(msg, "type"))
            {
                case "bar_ready":
                    SyncBrowserBarState();
                    break;
                case "bar_back":
                    try { if (activeView?.CoreWebView2 != null && activeView.CoreWebView2.CanGoBack) activeView.CoreWebView2.GoBack(); } catch { }
                    break;
                case "bar_reload":
                {
                    string cur = (JsonUtil.GetString(msg, "url") ?? (_isDomesticBrowserActive ? _currentDomesticBrowserUrl : _currentBrowserUrl) ?? "").Trim();
                    if (string.IsNullOrEmpty(cur) || cur.StartsWith("about:", StringComparison.OrdinalIgnoreCase))
                        cur = GetPlatformDefaultHomeUrl(_activeSelectedPlatform);
                    if (_isDomesticBrowserActive)
                        NavigateDomesticRaw(cur);
                    else if (cur.IndexOf("tiktok.com", StringComparison.OrdinalIgnoreCase) >= 0)
                        await NavigateTikTokUsGuardedAsync(cur);
                    else
                        NavigateOverseasRaw(cur);
                    break;
                }
                case "bar_home":
                {
                    string home = GetPlatformDefaultHomeUrl(_activeSelectedPlatform);
                    if (_isDomesticBrowserActive)
                        NavigateDomesticRaw(home);
                    else if (home.IndexOf("tiktok.com", StringComparison.OrdinalIgnoreCase) >= 0)
                        await NavigateTikTokUsGuardedAsync(home);
                    else
                        NavigateOverseasRaw(home);
                    break;
                }
                case "bar_login":
                {
                    if (_isDomesticBrowserActive)
                    {
                        string loginHome = GetPlatformDefaultHomeUrl(_activeSelectedPlatform);
                        NavigateDomesticRaw(loginHome);
                    }
                    else
                    {
                        await NavigateTikTokUsGuardedAsync(TikTokEngine.SiteOrigin + "/login");
                    }
                    break;
                }
                case "bar_grab_current":
                {
                    await GrabCurrentBrowserVideoAsync();
                    break;
                }
                case "bar_toggle_mute":
                    _settings.PlayerMuted = !_settings.PlayerMuted;
                    _settings.Save();
                    ApplyWebViewMute();
                    SyncBrowserBarState();
                    SendToUi("settings_saved", new Dictionary<string, object> { ["settings"] = SerializeSettings() });
                    break;
                case "bar_collapse":
                    SetBrowserPaneExpanded(false);
                    break;
                case "bar_navigate":
                {
                    string rawTarget = (JsonUtil.GetString(msg, "url") ?? "").Trim();
                    if (!string.IsNullOrEmpty(rawTarget))
                    {
                        var (target, detected, isShareInput) = await ResolveBrowserOmniboxInputAsync(rawTarget);
                        if (!string.IsNullOrEmpty(target))
                        {
                            if (PlatformRouter.UsesDomesticDirect(detected))
                            {
                                SwitchRightBrowserChannel(detected, autoNavigateDefaultHome: false);
                                NavigateDomesticRaw(target);
                            }
                            else if (target.IndexOf("tiktok.com", StringComparison.OrdinalIgnoreCase) >= 0)
                            {
                                SwitchRightBrowserChannel(PlatformNames.TikTok, autoNavigateDefaultHome: false);
                                await NavigateTikTokUsGuardedAsync(target);
                            }
                            else
                            {
                                SwitchRightBrowserChannel(PlatformNames.YouTube, autoNavigateDefaultHome: false);
                                NavigateOverseasRaw(target);
                            }

                            // If user pasted a drama/video share link into the right browser bar, also sync & parse it on the left!
                            if (isShareInput && !_isDownloading && !_isReadingCatalog)
                            {
                                SendToUi("sync_link_input", new Dictionary<string, object> { ["link"] = rawTarget, ["platform"] = detected });
                                _ = ReadCatalogFlowAsync(rawTarget, detected);
                            }
                        }
                    }
                    break;
                }
            }
        }

        private async Task<(string Url, string Platform, bool IsShareOrVideoLink)> ResolveBrowserOmniboxInputAsync(string rawText)
        {
            string s = (rawText ?? "").Trim();
            if (string.IsNullOrEmpty(s)) return ("", _activeSelectedPlatform, false);

            string detected = PlatformRouter.DetectPlatform(s, _activeSelectedPlatform);

            // 1. Hongguo share copy text ("漫剧《...》 https://novelquickapp.com/s/...") -> resolve directly to PC web player URL!
            if (HongguoEngine.IsHongguoInput(s))
            {
                string playerUrl = await Task.Run(() => HongguoEngine.ResolveNavigableWebPlayerUrlAsync(s, CancellationToken.None));
                return (playerUrl, PlatformNames.Hongguo, true);
            }

            // 2. Douyin share copy text ("7.43 复制打开抖音 https://v.douyin.com/...") -> resolve directly to douyin.com/video/{id}
            if (DouyinEngine.IsDouyinInput(s))
            {
                try
                {
                    var (canonUrl, _) = await Task.Run(() => DouyinEngine.ResolveCanonicalVideoUrlAsync(s, CancellationToken.None));
                    return (canonUrl, PlatformNames.Douyin, true);
                }
                catch { }
            }

            // 3. Xiaohongshu share copy text ("... http://xhslink.com/o/...")
            if (XiaohongshuEngine.IsXiaohongshuInput(s))
            {
                try
                {
                    string xhsUrl = XiaohongshuEngine.ExtractRawUrl(s);
                    return (xhsUrl, PlatformNames.Xiaohongshu, true);
                }
                catch { }
            }

            // 4. Bare Bilibili BV ID
            var bvMatch = System.Text.RegularExpressions.Regex.Match(s, @"(?<![0-9A-Za-z])(BV1[0-9A-Za-z]{9})(?![0-9A-Za-z])");
            if (bvMatch.Success && s.IndexOf("http", StringComparison.OrdinalIgnoreCase) < 0)
            {
                return ("https://www.bilibili.com/video/" + bvMatch.Groups[1].Value, PlatformNames.Bilibili, true);
            }

            // 5. Extract embedded https?:// URL if user pasted multi-word share copy text
            var urlMatch = System.Text.RegularExpressions.Regex.Match(s, @"https?://[^\s""'<>，。！？）】\]]+");
            if (urlMatch.Success)
            {
                string clean = urlMatch.Value.TrimEnd(')', ']', '>', '，', '。', '；', ',', ';');
                bool hadSurroundingText = clean.Length + 4 < s.Length;
                return (clean, detected, hadSurroundingText);
            }

            // 6. Domain without scheme (e.g. www.bilibili.com/...) vs plain search keyword!
            if (s.IndexOf('.') > 0 && s.IndexOf(' ') < 0)
            {
                string withHttps = s.StartsWith("http://", StringComparison.OrdinalIgnoreCase) || s.StartsWith("https://", StringComparison.OrdinalIgnoreCase)
                    ? s
                    : ("https://" + s);
                if (Uri.TryCreate(withHttps, UriKind.Absolute, out _))
                    return (withHttps, PlatformRouter.DetectPlatform(withHttps, _activeSelectedPlatform), false);
            }

            // 7. User typed a drama/video keyword directly into the omnibox -> search on active platform!
            string kw = Uri.EscapeDataString(s);
            switch ((_activeSelectedPlatform ?? "").ToLowerInvariant())
            {
                case PlatformNames.Bilibili:
                    return ("https://search.bilibili.com/all?keyword=" + kw, PlatformNames.Bilibili, false);
                case PlatformNames.Douyin:
                case PlatformNames.Hongguo:
                    return ("https://www.douyin.com/search/" + kw, PlatformNames.Douyin, false);
                case PlatformNames.Xiaohongshu:
                    return ("https://www.xiaohongshu.com/search_result?keyword=" + kw, PlatformNames.Xiaohongshu, false);
                default:
                    return ("https://www.youtube.com/results?search_query=" + kw, PlatformNames.YouTube, false);
            }
        }

        private void UpdateMuteButtonState()
        {
            SyncBrowserBarState();
        }

        private void ApplyWebViewMute()
        {
            try
            {
                if (_tiktokWebView?.CoreWebView2 != null)
                    _tiktokWebView.CoreWebView2.IsMuted = _settings.PlayerMuted;
                if (_domesticWebView?.CoreWebView2 != null)
                    _domesticWebView.CoreWebView2.IsMuted = _settings.PlayerMuted;
            }
            catch { }
        }

        private void SetBrowserPaneExpanded(bool expanded)
        {
            _settings.BrowserPaneExpanded = expanded;
            if (_autoVerify == null) _settings.Save();
            if (_split != null)
            {
                _split.Panel2Collapsed = !expanded;
                if (expanded)
                {
                    ApplyResponsiveSplitConstraints(rebalanceSplitter: _split.SplitterDistance < 380);
                    _ = EnsureActiveBrowserHomeLoadedAsync();
                }
            }
            SendToUi("browser_pane_state", new Dictionary<string, object> { ["expanded"] = expanded });
        }

        private async Task EnsureActiveBrowserHomeLoadedAsync()
        {
            if (_isDomesticBrowserActive)
            {
                if (_domesticBrowserBooted || _domesticWebView?.CoreWebView2 == null) return;
                _domesticBrowserBooted = true;
                NavigateDomesticRaw(GetPlatformDefaultHomeUrl(_activeSelectedPlatform));
                return;
            }

            if (_tiktokBrowserBooted || _tiktokWebView?.CoreWebView2 == null) return;
            _tiktokBrowserBooted = true;
            if (string.Equals(_activeSelectedPlatform, PlatformNames.YouTube, StringComparison.OrdinalIgnoreCase))
            {
                NavigateOverseasRaw("https://www.youtube.com/");
            }
            else
            {
                await NavigateTikTokUsGuardedAsync(TikTokEngine.SiteOrigin + "/");
            }
        }

        private static string TryProbeWebView2Version()
        {
            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            foreach (string d in new[] { baseDir, Path.Combine(baseDir, "x64") })
            {
                try
                {
                    if (Directory.Exists(d) && File.Exists(Path.Combine(d, "WebView2Loader.dll")))
                    {
                        CoreWebView2Environment.SetLoaderDllFolderPath(d);
                        break;
                    }
                }
                catch { }
            }

            try
            {
                string ver = CoreWebView2Environment.GetAvailableBrowserVersionString(null);
                if (!string.IsNullOrWhiteSpace(ver) && ver != "0.0.0.0")
                    return ver;
            }
            catch { }
            return "";
        }

        private static async Task ApplyUsBrowserEnvironmentCdpAsync(CoreWebView2 core)
        {
            if (core == null) return;
            try
            {
                await core.CallDevToolsProtocolMethodAsync("Emulation.setTimezoneOverride", "{\"timezoneId\":\"America/Los_Angeles\"}");
            }
            catch { }
            try
            {
                await core.CallDevToolsProtocolMethodAsync("Emulation.setLocaleOverride", "{\"locale\":\"en-US\"}");
            }
            catch { }
            try
            {
                await core.CallDevToolsProtocolMethodAsync("Network.enable", "{}");
                await core.CallDevToolsProtocolMethodAsync("Network.setExtraHTTPHeaders", "{\"headers\":{\"Accept-Language\":\"en-US,en;q=0.9\"}}");
            }
            catch { }
        }

        private async Task InitializeWebViewsAsync()
        {
            string wvVer = TryProbeWebView2Version();
            if (string.IsNullOrEmpty(wvVer))
            {
                ShowMissingWebView2FallbackPanel();
                return;
            }

            try
            {
                if (_fallbackPanel != null)
                {
                    Controls.Remove(_fallbackPanel);
                    _fallbackPanel.Dispose();
                    _fallbackPanel = null;
                }

                // Pre-start built-in imported node engine if user previously enabled it.
                // NOTE: Do NOT force-switch Clash to US on startup before the user picks a platform on the Home Screen!
                _usProxyRelay.RefreshUpstream(_settings.ProxyUrl, forceDetect: true);
                _ = Task.Run(async () =>
                {
                    try
                    {
                        if (_settings.BuiltInNodeEnabled && !string.IsNullOrWhiteSpace(_settings.BuiltInNodeInput))
                        {
                            string fb = ProxyDetector.DetectEffectiveProxy(_settings.ProxyUrl).ProxyUrl;
                            await ProxyToolboxManager.StartBuiltInNodeEngineAsync(_settings.BuiltInNodeInput, fb, CancellationToken.None);
                        }
                    }
                    catch { }
                });

                string profileDir = Path.Combine(AppSettings.GetUserDataRoot(), "BrowserProfile");
                Directory.CreateDirectory(profileDir);

                var sbArgs = new StringBuilder(
                    "--lang=en-US " +
                    "--force-webrtc-ip-handling-policy=disable_non_proxied_udp " +
                    "--autoplay-policy=no-user-gesture-required " +
                    "--disable-features=msSmartScreenProtection,CalculateNativeWinOcclusion");

                if (!string.IsNullOrWhiteSpace(EffectiveProxyUrl))
                {
                    sbArgs.Append(" --proxy-server=\"").Append(EffectiveProxyUrl).Append("\"");
                    sbArgs.Append(" --proxy-bypass-list=\"127.0.0.1;localhost;*.local;<local>\"");
                }

                var envOpts = new CoreWebView2EnvironmentOptions
                {
                    Language = "en-US",
                    AdditionalBrowserArguments = sbArgs.ToString()
                };

                try
                {
                    _webEnv = await CoreWebView2Environment.CreateAsync(null, profileDir, envOpts);
                }
                catch
                {
                    string altProfileDir = Path.Combine(AppSettings.GetUserDataRoot(), "BrowserProfileV2");
                    Directory.CreateDirectory(altProfileDir);
                    _webEnv = await CoreWebView2Environment.CreateAsync(null, altProfileDir, envOpts);
                }

                if (!_toolboxWorker)
                {
                // 1. Left Studio UI WebView2
                await _uiWebView.EnsureCoreWebView2Async(_webEnv);
                _uiWebView.CoreWebView2.Settings.AreDefaultContextMenusEnabled = true;
                _uiWebView.CoreWebView2.Settings.AreDevToolsEnabled = false;
                _uiWebView.CoreWebView2.Settings.IsStatusBarEnabled = false;
                _uiWebView.CoreWebView2.WebMessageReceived += OnUiMessageReceived;

                string uiFolder = ResolveUiFolder();
                _uiWebView.CoreWebView2.SetVirtualHostNameToFolderMapping(
                    "app.ttdl.local",
                    uiFolder,
                    CoreWebView2HostResourceAccessKind.Allow);
                _uiWebView.CoreWebView2.Navigate("https://app.ttdl.local/index.html");

                // 1b. Right Browser Modern Glass Header Bar WebView2
                await _browserBarWebView.EnsureCoreWebView2Async(_webEnv);
                _browserBarWebView.CoreWebView2.Settings.AreDefaultContextMenusEnabled = false;
                _browserBarWebView.CoreWebView2.Settings.AreDevToolsEnabled = false;
                _browserBarWebView.CoreWebView2.Settings.IsStatusBarEnabled = false;
                _browserBarWebView.CoreWebView2.WebMessageReceived += OnBrowserBarMessageReceived;
                _browserBarWebView.CoreWebView2.SetVirtualHostNameToFolderMapping(
                    "app.ttdl.local",
                    uiFolder,
                    CoreWebView2HostResourceAccessKind.Allow);
                _browserBarWebView.CoreWebView2.Navigate("https://app.ttdl.local/browser-bar.html");
                }

                // 2. Right Collapsible Built-in US TikTok Browser WebView2
                await _tiktokWebView.EnsureCoreWebView2Async(_webEnv);
                _tiktokWebView.CoreWebView2.Settings.IsStatusBarEnabled = false;
                _tiktokWebView.CoreWebView2.Settings.UserAgent = TikTokEngine.DefaultUserAgent;
                _tiktokWebView.CoreWebView2.IsMuted = _settings.PlayerMuted;
                UpdateMuteButtonState();
                await ApplyUsBrowserEnvironmentCdpAsync(_tiktokWebView.CoreWebView2);

                _tiktokWebView.CoreWebView2.AddWebResourceRequestedFilter("https://*", CoreWebView2WebResourceContext.All);
                _tiktokWebView.CoreWebView2.WebResourceRequested += OnTikTokWebResourceRequested;
                _tiktokWebView.CoreWebView2.NavigationStarting += (s, e) =>
                {
                    SyncBrowserBarState(isLoading: true);
                    // Hard guard: never let TikTok pages open if strict US check explicitly failed
                    if (!string.IsNullOrEmpty(e.Uri) &&
                        e.Uri.IndexOf("tiktok.com", StringComparison.OrdinalIgnoreCase) >= 0 &&
                        _settings.StrictUsOnly &&
                        _lastUsStatus != null &&
                        !_lastUsStatus.IsUs)
                    {
                        e.Cancel = true;
                        RenderNonUsBlockedPage(_lastUsStatus);
                    }
                };
                _tiktokWebView.CoreWebView2.SourceChanged += (s, e) =>
                {
                    try
                    {
                        string src = _tiktokWebView.CoreWebView2.Source ?? "";
                        if (!src.StartsWith("data:", StringComparison.OrdinalIgnoreCase) && !src.StartsWith("about:", StringComparison.OrdinalIgnoreCase))
                        {
                            _currentBrowserUrl = src;
                            SyncBrowserBarState();
                        }
                    }
                    catch { }
                };
                _tiktokWebView.CoreWebView2.NavigationCompleted += async (s, e) =>
                {
                    try
                    {
                        string src = _tiktokWebView.CoreWebView2.Source ?? "";
                        if (!src.StartsWith("data:", StringComparison.OrdinalIgnoreCase) && !src.StartsWith("about:", StringComparison.OrdinalIgnoreCase))
                            _currentBrowserUrl = src;
                    }
                    catch { }
                    await RefreshTikTokLoginStateAsync();
                    SyncBrowserBarState(isLoading: false);
                };
                _tiktokWebView.CoreWebView2.NewWindowRequested += (s, e) =>
                {
                    if (!string.IsNullOrWhiteSpace(e.Uri))
                    {
                        e.Handled = true;
                        if (e.Uri.IndexOf("tiktok.com", StringComparison.OrdinalIgnoreCase) >= 0)
                            _ = NavigateTikTokUsGuardedAsync(e.Uri);
                        else
                            NavigateOverseasRaw(e.Uri);
                    }
                };

                // 3. Dedicated Background Stream Downloader WebView2 (parked on static same-origin robots.txt)
                await _downloaderWebView.EnsureCoreWebView2Async(_webEnv);
                _downloaderWebView.CoreWebView2.Settings.IsStatusBarEnabled = false;
                _downloaderWebView.CoreWebView2.Settings.UserAgent = TikTokEngine.DefaultUserAgent;
                _downloaderWebView.CoreWebView2.IsMuted = true;
                await ApplyUsBrowserEnvironmentCdpAsync(_downloaderWebView.CoreWebView2);
                _downloaderWebView.CoreWebView2.NavigationCompleted += (s, e) =>
                {
                    if (e.IsSuccess) _downloaderWebViewReady = true;
                };

                // 4. Domestic China Direct (--no-proxy-server) Environment & Dual WebViews (Right-Pane Domestic Browser + Off-Screen Stream Extractor)
                string domProfileDir = Path.Combine(AppSettings.GetUserDataRoot(), "DomesticBrowserProfile");
                Directory.CreateDirectory(domProfileDir);
                var domEnvOpts = new CoreWebView2EnvironmentOptions
                {
                    Language = "zh-CN",
                    AdditionalBrowserArguments =
                        "--lang=zh-CN " +
                        "--no-proxy-server " +
                        "--autoplay-policy=no-user-gesture-required " +
                        "--disable-features=msSmartScreenProtection,CalculateNativeWinOcclusion"
                };

                try
                {
                    _domesticWebEnv = await CoreWebView2Environment.CreateAsync(null, domProfileDir, domEnvOpts);
                }
                catch
                {
                    string altDomProfile = Path.Combine(AppSettings.GetUserDataRoot(), "DomesticBrowserProfileV2");
                    Directory.CreateDirectory(altDomProfile);
                    _domesticWebEnv = await CoreWebView2Environment.CreateAsync(null, altDomProfile, domEnvOpts);
                }

                const string domesticDesktopUa = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";

                await _domesticWebView.EnsureCoreWebView2Async(_domesticWebEnv);
                _domesticWebView.CoreWebView2.Settings.IsStatusBarEnabled = false;
                _domesticWebView.CoreWebView2.Settings.UserAgent = domesticDesktopUa;
                _domesticWebView.CoreWebView2.IsMuted = _settings.PlayerMuted;
                _domesticWebView.CoreWebView2.AddWebResourceRequestedFilter("http*://*", CoreWebView2WebResourceContext.All);
                _domesticWebView.CoreWebView2.WebResourceRequested += OnDomesticBrowserResourceRequested;
                _domesticWebView.CoreWebView2.NavigationStarting += (s, e) =>
                {
                    if (_isDomesticBrowserActive) SyncBrowserBarState(isLoading: true);
                };
                _domesticWebView.CoreWebView2.SourceChanged += (s, e) =>
                {
                    try
                    {
                        string src = _domesticWebView.CoreWebView2.Source ?? "";
                        if (!src.StartsWith("data:", StringComparison.OrdinalIgnoreCase) && !src.StartsWith("about:", StringComparison.OrdinalIgnoreCase))
                        {
                            _currentDomesticBrowserUrl = src;
                            if (_isDomesticBrowserActive) SyncBrowserBarState();
                        }
                    }
                    catch { }
                };
                _domesticWebView.CoreWebView2.NavigationCompleted += (s, e) =>
                {
                    try
                    {
                        string src = _domesticWebView.CoreWebView2.Source ?? "";
                        if (!src.StartsWith("data:", StringComparison.OrdinalIgnoreCase) && !src.StartsWith("about:", StringComparison.OrdinalIgnoreCase))
                            _currentDomesticBrowserUrl = src;
                    }
                    catch { }
                    if (_isDomesticBrowserActive) SyncBrowserBarState(isLoading: false);
                };
                _domesticWebView.CoreWebView2.NewWindowRequested += (s, e) =>
                {
                    if (!string.IsNullOrWhiteSpace(e.Uri))
                    {
                        e.Handled = true;
                        NavigateDomesticRaw(e.Uri);
                    }
                };

                await _domesticExtractorWebView.EnsureCoreWebView2Async(_domesticWebEnv);
                _domesticExtractorWebView.CoreWebView2.Settings.IsStatusBarEnabled = false;
                _domesticExtractorWebView.CoreWebView2.Settings.UserAgent = domesticDesktopUa;
                _domesticExtractorWebView.CoreWebView2.IsMuted = true;
                _domesticExtractorWebView.CoreWebView2.AddWebResourceRequestedFilter("http*://*", CoreWebView2WebResourceContext.All);
                _domesticExtractorWebView.CoreWebView2.WebResourceRequested += OnDomesticExtractorResourceRequested;
                _domesticExtractorWebView.CoreWebView2.NewWindowRequested += (s, e) => { e.Handled = true; };

                await RefreshTikTokLoginStateAsync();
            }
            catch (Exception ex)
            {
                if (_autoVerify != null || _toolboxWorker) throw;
                MessageBox.Show(this, "初始化浏览器环境失败：" + ex.Message, "全能短剧与视频下载器", MessageBoxButtons.OK, MessageBoxIcon.Error);
            }
        }

        private async Task EnsureDownloaderOriginParkedAsync(CancellationToken ct)
        {
            if (_downloaderWebView == null || IsDisposed) return;
            bool hasCore = true;
            string src = "";
            if (InvokeRequired)
            {
                Invoke(new Action(() =>
                {
                    hasCore = _downloaderWebView.CoreWebView2 != null;
                    if (hasCore) src = _downloaderWebView.CoreWebView2.Source ?? "";
                }));
            }
            else
            {
                hasCore = _downloaderWebView.CoreWebView2 != null;
                if (hasCore) src = _downloaderWebView.CoreWebView2.Source ?? "";
            }
            if (!hasCore) return;

            if (_downloaderWebViewReady && src.StartsWith("https://www.tiktok.com/", StringComparison.OrdinalIgnoreCase))
                return;

            _downloaderWebViewReady = false;
            if (InvokeRequired)
                Invoke(new Action(() => _downloaderWebView.CoreWebView2?.Navigate("https://www.tiktok.com/robots.txt")));
            else
                _downloaderWebView.CoreWebView2?.Navigate("https://www.tiktok.com/robots.txt");

            for (int i = 0; i < 24 && !_downloaderWebViewReady; i++)
            {
                await Task.Delay(200, ct);
            }
        }

        private async Task<UsRegionStatus> EnsureUsNodeAndBroadcastAsync(bool showToastOnSwitch = false, CancellationToken ct = default)
        {
            await _usCheckLock.WaitAsync(ct).ConfigureAwait(false);
            try
            {
                _usProxyRelay.RefreshUpstream(_settings.ProxyUrl, forceDetect: true);
                UsRegionStatus st = await UsTikTokNodeManager.EnsureUsTikTokNodeAsync(
                    EffectiveProxyUrl,
                    _settings.ProxyUrl,
                    _settings.PreferredUsNode,
                    ct).ConfigureAwait(false);

                _lastUsStatus = st;
                SendToUi("us_region_state", SerializeUsStatus(st));

                if (st.IsUs)
                {
                    _ = EnsureDownloaderOriginParkedAsync(CancellationToken.None);
                    if (showToastOnSwitch && st.AutoSwitchedClash)
                    {
                        SendToUi("toast", new Dictionary<string, object>
                        {
                            ["kind"] = "success",
                            ["message"] = "已自动锁定美国 TikTok 专线：" + UsTikTokNodeManager.CleanNodeDisplayName(st.ActiveUsNodeName) +
                                          " (" + (string.IsNullOrEmpty(st.Colo) ? st.ExitIp : st.Colo) + ")"
                        });
                    }
                }
                return st;
            }
            finally
            {
                _usCheckLock.Release();
            }
        }

        private Dictionary<string, object> SerializeUsStatus(UsRegionStatus st)
        {
            if (st == null)
            {
                return new Dictionary<string, object>
                {
                    ["isUs"] = false,
                    ["summaryLabel"] = "🇺🇸 正在锁定美国节点…",
                    ["availableUsNodes"] = new List<string>()
                };
            }
            return new Dictionary<string, object>
            {
                ["isUs"] = st.IsUs,
                ["countryCode"] = st.CountryCode ?? "",
                ["exitIp"] = st.ExitIp ?? "",
                ["colo"] = st.Colo ?? "",
                ["activeUsNode"] = st.ActiveUsNodeName ?? "",
                ["availableUsNodes"] = st.AvailableUsNodes ?? new List<string>(),
                ["summaryLabel"] = st.SummaryLabel ?? "",
                ["errorMessage"] = st.ErrorMessage ?? "",
                ["autoSwitchedClash"] = st.AutoSwitchedClash,
                ["preferredUsNode"] = _settings.PreferredUsNode ?? ""
            };
        }

        private void RenderNonUsBlockedPage(UsRegionStatus st)
        {
            if (InvokeRequired)
            {
                BeginInvoke(new Action(() => RenderNonUsBlockedPage(st)));
                return;
            }
            try
            {
                if (_tiktokWebView?.CoreWebView2 == null) return;
                string loc = string.IsNullOrEmpty(st?.CountryCode) ? "未连接外网" : (st.CountryCode + " · " + st.ExitIp);
                string html =
                    "<!doctype html><html lang=\"zh-CN\"><meta charset=\"utf-8\"><style>" +
                    "body{margin:0;height:100vh;display:flex;align-items:center;justify-content:center;background:#0a0c14;color:#f3f5fc;font:14px/1.7 'Microsoft YaHei UI',sans-serif;padding:24px}" +
                    ".box{max-width:440px;background:#131826;border:1px solid rgba(255,46,99,.45);border-radius:16px;padding:26px 28px;box-shadow:0 20px 50px rgba(0,0,0,.6)}" +
                    "h2{margin:0 0 10px;font-size:17px;color:#ff6b8b}p{margin:8px 0;color:#a5b0ca;font-size:13px}" +
                    ".tag{display:inline-block;padding:3px 10px;border-radius:99px;background:rgba(255,46,99,.15);color:#ff8da6;font-family:Consolas,monospace;font-size:12px;margin-bottom:8px}" +
                    "</style><body><div class=\"box\">" +
                    "<div class=\"tag\">当前检测出口：" + System.Net.WebUtility.HtmlEncode(loc) + "</div>" +
                    "<h2>⛔ 已强制拦截非美国 TikTok 节点</h2>" +
                    "<p>为确保 TikTok 登录界面 100% 正常打开且美区短剧不触发锁区限制，本软件已开启<b>「仅允许美国 US 节点通信」</b>保护。</p>" +
                    "<p>解决方法：<br>1. 打开您的 Clash / 代理软件，确认订阅内有<b>美国 (US)</b>节点，然后点击软件顶部<b>「校验美区」</b>自动锁定；<br>2. 或在软件左上角<b>「⚙ 设置」</b>中填入美国专线代理（支持 <code>ip:端口:账号:密码</code>）。</p>" +
                    "</div></body></html>";
                _tiktokWebView.CoreWebView2.NavigateToString(html);
            }
            catch { }
        }

        private async Task<bool> NavigateTikTokUsGuardedAsync(string url)
        {
            UsRegionStatus st = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
            if (_settings.StrictUsOnly && !st.IsUs)
            {
                RenderNonUsBlockedPage(st);
                SendToUi("toast", new Dictionary<string, object>
                {
                    ["kind"] = "error",
                    ["message"] = st.ErrorMessage
                });
                return false;
            }
            NavigateTikTokRaw(url);
            return true;
        }

        private void NavigateTikTokRaw(string url)
        {
            if (InvokeRequired)
            {
                BeginInvoke(new Action(() => NavigateTikTokRaw(url)));
                return;
            }
            try
            {
                if (_tiktokWebView?.CoreWebView2 != null)
                {
                    _tiktokBrowserBooted = true;
                    _currentBrowserUrl = url;
                    SyncBrowserBarState(isLoading: true);
                    _tiktokWebView.CoreWebView2.Navigate(url);
                }
            }
            catch { }
        }

        /// <summary>
        /// Evaluates synchronous OR asynchronous (Promise-returning) JavaScript in a specified WebView2
        /// via DevTools Protocol Runtime.evaluate (awaitPromise: true, returnByValue: true)!
        /// </summary>
        private Task<Dictionary<string, object>> EvaluateWebViewObjectAsync(string jsExpression, CancellationToken ct)
        {
            return EvaluateOnTargetWebViewAsync(_tiktokWebView, jsExpression, ct);
        }

        private async Task<Dictionary<string, object>> EvaluateOnTargetWebViewAsync(WebView2 targetView, string jsExpression, CancellationToken ct)
        {
            if (targetView == null || IsDisposed) return null;
            if (InvokeRequired)
            {
                var tcs = new TaskCompletionSource<Dictionary<string, object>>(TaskCreationOptions.RunContinuationsAsynchronously);
                BeginInvoke(new Action(async () =>
                {
                    try { tcs.TrySetResult(await EvaluateOnTargetWebViewAsync(targetView, jsExpression, ct)); }
                    catch (Exception ex) { tcs.TrySetException(ex); }
                }));
                return await tcs.Task.ConfigureAwait(false);
            }
            if (targetView.CoreWebView2 == null) return null;

            string paramsJson = JsonUtil.Serialize(new Dictionary<string, object>
            {
                ["expression"] = jsExpression,
                ["awaitPromise"] = true,
                ["returnByValue"] = true
            });

            string rawCdp = await targetView.CoreWebView2.CallDevToolsProtocolMethodAsync("Runtime.evaluate", paramsJson);
            var root = JsonUtil.ParseObject(rawCdp);
            if (root == null) return null;
            if (root.ContainsKey("exceptionDetails"))
            {
                var exDet = root["exceptionDetails"] as Dictionary<string, object>;
                string exTxt = JsonUtil.GetString(exDet, "text", "JS 执行错误");
                if (exDet != null && exDet.TryGetValue("exception", out object innerObj) && innerObj is Dictionary<string, object> inner)
                {
                    exTxt = JsonUtil.GetString(inner, "description", exTxt);
                }
                throw new InvalidOperationException(exTxt);
            }

            if (root.TryGetValue("result", out object resObj) && resObj is Dictionary<string, object> resDict)
            {
                if (resDict.TryGetValue("value", out object valObj))
                {
                    if (valObj is Dictionary<string, object> dictVal) return dictVal;
                    if (valObj is string strVal) return JsonUtil.ParseObject(strVal);
                    if (valObj is bool boolVal) return new Dictionary<string, object> { ["value"] = boolVal };
                }
            }
            return null;
        }

        private static string ResolveUiFolder()
        {
            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            foreach (string c in new[]
            {
                Path.Combine(baseDir, "ui"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "ui"))
            })
            {
                if (Directory.Exists(c) && File.Exists(Path.Combine(c, "index.html")))
                    return c;
            }
            throw new DirectoryNotFoundException("未找到界面资源目录 ui\\index.html。");
        }

        private void ShowMissingWebView2FallbackPanel()
        {
            _split.Visible = false;
            _fallbackPanel = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(12, 14, 22),
                Padding = new Padding(48)
            };

            var lblTitle = new Label
            {
                AutoSize = true,
                Location = new Point(48, 48),
                Text = "需要安装 Microsoft Edge WebView2 运行时组件",
                Font = new Font("Microsoft YaHei UI", 16f, FontStyle.Bold),
                ForeColor = Color.White
            };

            var lblDesc = new Label
            {
                AutoSize = false,
                Location = new Point(48, 96),
                Size = new Size(760, 80),
                Text = "检测到当前电脑缺少 Windows 网页渲染组件（WebView2 Runtime）。点击下方按钮即可一键自动从微软官方下载并静默安装（约 15~30 秒），完成后软件将自动进入主界面。",
                Font = new Font("Microsoft YaHei UI", 10.5f),
                ForeColor = Color.FromArgb(190, 198, 218)
            };

            var lblStatus = new Label
            {
                AutoSize = true,
                Location = new Point(48, 245),
                Text = "",
                Font = new Font("Microsoft YaHei UI", 10f),
                ForeColor = Color.FromArgb(16, 185, 129)
            };

            var btnInstall = new Button
            {
                Location = new Point(48, 184),
                Size = new Size(340, 46),
                Text = "⬇ 一键自动安装微软官方 WebView2 组件",
                FlatStyle = FlatStyle.Flat,
                BackColor = Color.FromArgb(255, 51, 102),
                ForeColor = Color.White,
                Font = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Bold),
                Cursor = Cursors.Hand
            };
            btnInstall.FlatAppearance.BorderSize = 0;
            btnInstall.Click += async (s, e) =>
            {
                btnInstall.Enabled = false;
                lblStatus.Text = "正在从微软官方下载 WebView2 引导安装程序…";
                try
                {
                    string bootstrapper = Path.Combine(Path.GetTempPath(), "MicrosoftEdgeWebview2Setup.exe");
                    using (var wc = new WebClient())
                    {
                        await wc.DownloadFileTaskAsync(new Uri("https://go.microsoft.com/fwlink/p/?LinkId=2124703"), bootstrapper);
                    }
                    lblStatus.Text = "正在静默安装 WebView2 运行时，请稍候…";
                    await Task.Run(() =>
                    {
                        var p = Process.Start(new ProcessStartInfo
                        {
                            FileName = bootstrapper,
                            Arguments = "/silent /install",
                            UseShellExecute = true
                        });
                        p?.WaitForExit(180000);
                    });

                    if (!string.IsNullOrEmpty(TryProbeWebView2Version()))
                    {
                        _split.Visible = true;
                        await InitializeWebViewsAsync();
                        return;
                    }
                    lblStatus.Text = "安装已完成，请重新启动软件。";
                }
                catch (Exception ex)
                {
                    lblStatus.Text = "自动安装失败：" + ex.Message;
                }
                finally
                {
                    btnInstall.Enabled = true;
                }
            };

            _fallbackPanel.Controls.Add(lblTitle);
            _fallbackPanel.Controls.Add(lblDesc);
            _fallbackPanel.Controls.Add(btnInstall);
            _fallbackPanel.Controls.Add(lblStatus);
            Controls.Add(_fallbackPanel);
            _fallbackPanel.BringToFront();
        }

        private void OnTikTokWebResourceRequested(object sender, CoreWebView2WebResourceRequestedEventArgs e)
        {
            try
            {
                string uri = e.Request?.Uri;
                if (string.IsNullOrEmpty(uri)) return;
                if (!TikTokEngine.IsAllowedMediaUrl(uri)) return;
                if (uri.IndexOf("/media-video-", StringComparison.OrdinalIgnoreCase) >= 0 ||
                    uri.IndexOf("/media-audio-", StringComparison.OrdinalIgnoreCase) >= 0 ||
                    e.ResourceContext == CoreWebView2WebResourceContext.Media ||
                    uri.IndexOf("mime_type=video", StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    lock (_netUrlsLock)
                    {
                        if (!_capturedMediaUrls.Contains(uri))
                        {
                            _capturedMediaUrls.Add(uri);
                            if (_capturedMediaUrls.Count > 260)
                                _capturedMediaUrls.RemoveRange(0, 80);
                        }
                    }
                }
            }
            catch { }
        }

        private void ClearCapturedMediaUrls()
        {
            lock (_netUrlsLock) { _capturedMediaUrls.Clear(); }
        }

        private List<string> SnapshotCapturedMediaUrls()
        {
            lock (_netUrlsLock) { return new List<string>(_capturedMediaUrls); }
        }

        private void OnDomesticBrowserResourceRequested(object sender, CoreWebView2WebResourceRequestedEventArgs e)
        {
            try
            {
                string uri = e.Request?.Uri;
                if (string.IsNullOrEmpty(uri)) return;
                if (!DouyinEngine.IsAllowedDouyinMediaUrl(uri) && !XiaohongshuEngine.IsAllowedXhsMediaUrl(uri))
                    return;

                lock (_domNetUrlsLock)
                {
                    _domesticBrowserMediaUrls.Remove(uri);
                    _domesticBrowserMediaUrls.Add(uri);
                    if (_domesticBrowserMediaUrls.Count > 240)
                        _domesticBrowserMediaUrls.RemoveRange(0, 60);
                }
            }
            catch { }
        }

        private void OnDomesticExtractorResourceRequested(object sender, CoreWebView2WebResourceRequestedEventArgs e)
        {
            try
            {
                string uri = e.Request?.Uri;
                if (string.IsNullOrEmpty(uri)) return;
                if (!DouyinEngine.IsAllowedDouyinMediaUrl(uri) && !XiaohongshuEngine.IsAllowedXhsMediaUrl(uri))
                    return;

                lock (_domNetUrlsLock)
                {
                    if (!_domesticExtractorMediaUrls.Contains(uri))
                    {
                        _domesticExtractorMediaUrls.Add(uri);
                        if (_domesticExtractorMediaUrls.Count > 200)
                            _domesticExtractorMediaUrls.RemoveRange(0, 60);
                    }
                }
            }
            catch { }
        }

        private static string BuildDomesticLiveInspectScript()
        {
            return "(function(){" +
                   "var href=String(location.href||'');var path=String(location.pathname||'');" +
                   "if(path.indexOf('/login')===0){return {href:href,redirectedToLogin:true};}" +
                   "var vids=Array.prototype.slice.call(document.querySelectorAll('video'));" +
                   "var bestVid=null;var bestScore=-1;" +
                   "for(var i=0;i<vids.length;i++){var v=vids[i];var r=v.getBoundingClientRect();" +
                   "var area=Math.max(0,r.width)*Math.max(0,r.height);" +
                   "var score=(area>1000?100:0)+(!v.paused?50:0)+(v.readyState>=2?30:0)+(v.duration>0?20:0);" +
                   "if(score>bestScore){bestScore=score;bestVid=v;}}" +
                   "if(bestVid){try{bestVid.muted=true;if(bestVid.paused){var p=bestVid.play();if(p&&p.catch)p.catch(function(){});}}catch(e){}}" +
                   "var directUrls=[];function pushUrl(u){if(!u||typeof u!=='string')return;if(u.indexOf('//')===0)u='https:'+u;if(u.indexOf('http')===0&&directUrls.indexOf(u)<0)directUrls.push(u);}" +
                   "var title='';var desc='';var author='';var cover='';var videoId='';" +
                   "var dur=(bestVid&&bestVid.duration&&isFinite(bestVid.duration))?bestVid.duration:0;" +
                   "try{var st=window.__INITIAL_STATE__;if(st){" +
                   "var mId=(href.match(/\\/(?:explore|discovery\\/item|item)\\/([0-9a-fA-F]{24})/)||[])[1]||'';" +
                   "var note=null;if(st.noteData&&st.noteData.data&&st.noteData.data.noteData){note=st.noteData.data.noteData;}" +
                   "if(!note&&st.note&&st.note.noteDetailMap){var map=st.note.noteDetailMap._rawValue||st.note.noteDetailMap;" +
                   "if(mId&&map[mId]&&map[mId].note)note=map[mId].note;else{var keys=Object.keys(map);for(var k=keys.length-1;k>=0;k--){var cand=map[keys[k]]&&map[keys[k]].note;if(cand&&cand.video){note=cand;mId=keys[k];break;}}}}" +
                   "if(note&&note._rawValue)note=note._rawValue;" +
                   "if(note){videoId=note.noteId||note.id||mId||'';title=note.title||note.desc||'';desc=note.desc||'';" +
                   "if(note.user)author=note.user.nickName||note.user.nickname||'';" +
                   "if(note.imageList&&note.imageList.length>0)cover=note.imageList[0].urlDefault||note.imageList[0].url||'';" +
                   "var nv=note.video;if(nv){if(nv.capa&&nv.capa.duration>0)dur=nv.capa.duration;" +
                   "if(nv.consumer&&nv.consumer.originVideoKey){var ok=String(nv.consumer.originVideoKey).replace(/^\\/+/, '');if(ok){pushUrl('https://sns-video-bd.xhscdn.com/'+ok);pushUrl('https://sns-video-qc.xhscdn.com/'+ok);}}" +
                   "var stream=nv.media&&nv.media.stream;if(stream){['h264','h265'].forEach(function(codec){var arr=stream[codec];if(Array.isArray(arr)){arr.slice().sort(function(a,b){return ((b.height||0)*(b.avgBitrate||1))-((a.height||0)*(a.avgBitrate||1));}).forEach(function(it){pushUrl(it.masterUrl);if(Array.isArray(it.backupUrls))it.backupUrls.forEach(pushUrl);});}});}}}" +
                   "}}catch(e){}" +
                   "if(bestVid){pushUrl(bestVid.currentSrc);pushUrl(bestVid.src);var srcs=bestVid.querySelectorAll('source');for(var s=0;s<srcs.length;s++)pushUrl(srcs[s].src);}" +
                   "try{var entries=performance.getEntriesByType('resource')||[];for(var pe=entries.length-1;pe>=0;pe--){var nm=entries[pe]&&entries[pe].name;if(nm&&(nm.indexOf('douyinvod.com')>0||nm.indexOf('bytevcloudcdn.com')>0||nm.indexOf('xhscdn.com')>0||nm.indexOf('/video/tos/')>0))pushUrl(nm);}}catch(e){}" +
                   "var dyScope=document.querySelector('[data-e2e=\"feed-active-video\"]')||document;" +
                   "if(!videoId){var vidAttr=(dyScope.getAttribute&&dyScope.getAttribute('data-e2e-vid'))||'';if(!vidAttr){var subVid=dyScope.querySelector('[data-e2e-vid]');if(subVid)vidAttr=subVid.getAttribute('data-e2e-vid')||'';}if(/^\\d{15,22}$/.test(vidAttr))videoId=vidAttr;}" +
                   "if(!videoId){var vLink=dyScope.querySelector('a[href*=\"/video/\"]');if(vLink&&vLink.href){var vm=vLink.href.match(/\\/video\\/(\\d{15,22})/);if(vm)videoId=vm[1];}}" +
                   "if(!title){var tEl=dyScope.querySelector('[data-e2e=\"video-desc\"], h1, #detail-title, .title');if(tEl&&tEl.innerText)title=tEl.innerText.trim();if(!title)title=(document.title||'').trim();}" +
                   "if(!author){var aEl=dyScope.querySelector('[data-e2e=\"video-author-name\"], [data-e2e=\"feed-video-nickname\"], .author-wrapper .username, .name');if(aEl&&aEl.innerText)author=aEl.innerText.trim();}" +
                   "if(!cover){var ogImg=document.querySelector('meta[property=\"og:image\"]');if(ogImg&&ogImg.content)cover=ogImg.content;else if(bestVid&&bestVid.poster)cover=bestVid.poster;}" +
                   "return {href:href,videoId:videoId,title:String(title||'').split('\\n')[0].slice(0,120),desc:String(desc||'').slice(0,300),author:String(author||'').replace(/^@+/,'').slice(0,60),cover:cover||'',duration:dur||0,videoCount:vids.length,directUrls:directUrls};" +
                   "})()";
        }

        private async Task<DomesticWebMediaCapture> ResolveViaDomesticWebViewAsync(string targetUrl, string platform, CancellationToken ct)
        {
            for (int w = 0; w < 40 && !IsDisposed; w++)
            {
                bool ready = false;
                if (InvokeRequired)
                    Invoke(new Action(() => ready = _domesticExtractorWebView?.CoreWebView2 != null));
                else
                    ready = _domesticExtractorWebView?.CoreWebView2 != null;
                if (ready) break;
                await Task.Delay(200, ct).ConfigureAwait(false);
            }

            await _domesticExtractLock.WaitAsync(ct).ConfigureAwait(false);
            try
            {
                lock (_domNetUrlsLock) { _domesticExtractorMediaUrls.Clear(); }

                if (InvokeRequired)
                    Invoke(new Action(() => _domesticExtractorWebView.CoreWebView2?.Navigate(targetUrl)));
                else
                    _domesticExtractorWebView.CoreWebView2?.Navigate(targetUrl);

                var sw = Stopwatch.StartNew();
                string inspectJs = BuildDomesticLiveInspectScript();
                DomesticWebMediaCapture bestCapture = null;

                while (sw.ElapsedMilliseconds < 14000)
                {
                    ct.ThrowIfCancellationRequested();
                    await Task.Delay(380, ct).ConfigureAwait(false);

                    Dictionary<string, object> probe = null;
                    try
                    {
                        probe = await EvaluateOnTargetWebViewAsync(_domesticExtractorWebView, inspectJs, ct).ConfigureAwait(false);
                    }
                    catch { }

                    if (probe == null) continue;
                    string href = JsonUtil.GetString(probe, "href", targetUrl);
                    if (JsonUtil.GetBool(probe, "redirectedToLogin", false))
                    {
                        return new DomesticWebMediaCapture
                        {
                            PageUrl = href,
                            RedirectedToLogin = true
                        };
                    }

                    List<string> netUrls;
                    lock (_domNetUrlsLock) { netUrls = new List<string>(_domesticExtractorMediaUrls); }

                    var domDirect = new List<string>();
                    if (probe.TryGetValue("directUrls", out object duObj) && duObj is System.Collections.IEnumerable duList)
                    {
                        foreach (object item in duList)
                        {
                            string u = Convert.ToString(item ?? "").Trim();
                            if (!string.IsNullOrEmpty(u)) domDirect.Add(u);
                        }
                    }

                    List<MediaCandidate> candidates;
                    if (string.Equals(platform, PlatformNames.Douyin, StringComparison.OrdinalIgnoreCase))
                    {
                        var combined = new List<string>(netUrls.Count + domDirect.Count);
                        combined.AddRange(netUrls);
                        combined.AddRange(domDirect);
                        candidates = DouyinEngine.BuildCandidatesFromCapturedUrls(combined, preferMostRecentIdentity: false);
                    }
                    else
                    {
                        candidates = new List<MediaCandidate>();
                        var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                        // Prioritize DOM __INITIAL_STATE__ originVideoKey master URLs first, then network URLs!
                        foreach (string u in domDirect.Concat(netUrls))
                        {
                            if (XiaohongshuEngine.IsAllowedXhsMediaUrl(u) && seen.Add(u))
                                candidates.Add(new MediaCandidate { VideoUrl = u });
                        }
                    }

                    if (candidates.Count > 0)
                    {
                        string rawTitle = JsonUtil.GetString(probe, "title", "");
                        bool titleReady = !string.IsNullOrWhiteSpace(rawTitle) &&
                                          !string.Equals(rawTitle.Trim(), "抖音-记录美好生活", StringComparison.Ordinal) &&
                                          !string.Equals(rawTitle.Trim(), "小红书", StringComparison.Ordinal);
                        bool hasDashAudioPair = candidates.Any(c => !string.IsNullOrEmpty(c.AudioUrl));

                        bestCapture = new DomesticWebMediaCapture
                        {
                            PageUrl = href,
                            VideoId = JsonUtil.GetString(probe, "videoId", ""),
                            Title = rawTitle,
                            Description = JsonUtil.GetString(probe, "desc", ""),
                            Author = JsonUtil.GetString(probe, "author", ""),
                            CoverUrl = JsonUtil.GetString(probe, "cover", ""),
                            Duration = JsonUtil.GetDouble(probe, "duration", 0),
                            Candidates = candidates
                        };

                        // For Douyin, wait briefly if DASH audio hasn't arrived yet or React title hasn't hydrated yet
                        if (string.Equals(platform, PlatformNames.Douyin, StringComparison.OrdinalIgnoreCase))
                        {
                            if ((hasDashAudioPair || sw.ElapsedMilliseconds >= 4500) && (titleReady || sw.ElapsedMilliseconds >= 3800))
                                return bestCapture;
                        }
                        else
                        {
                            if (titleReady || sw.ElapsedMilliseconds >= 3200)
                                return bestCapture;
                        }
                    }
                }

                return bestCapture;
            }
            finally
            {
                try
                {
                    if (!IsDisposed)
                    {
                        if (InvokeRequired)
                            BeginInvoke(new Action(() => { try { _domesticExtractorWebView?.CoreWebView2?.Navigate("about:blank"); } catch { } }));
                        else
                            _domesticExtractorWebView?.CoreWebView2?.Navigate("about:blank");
                    }
                }
                catch { }
                _domesticExtractLock.Release();
            }
        }

        private async Task GrabCurrentBrowserVideoAsync()
        {
            if (_isDownloading)
            {
                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "warning", ["message"] = "当前正在执行下载任务，请等待完成后再提取新视频。" });
                return;
            }

            WebView2 activeView = _isDomesticBrowserActive ? _domesticWebView : _tiktokWebView;
            string currentUrl = _isDomesticBrowserActive ? (_currentDomesticBrowserUrl ?? "") : (_currentBrowserUrl ?? "");
            if (activeView?.CoreWebView2 == null)
            {
                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "warning", ["message"] = "请先打开内置浏览器并进入需要下载的视频页面。" });
                return;
            }

            Dictionary<string, object> probe = null;
            try
            {
                probe = await EvaluateOnTargetWebViewAsync(activeView, BuildDomesticLiveInspectScript(), CancellationToken.None);
            }
            catch { }

            string href = probe != null ? JsonUtil.GetString(probe, "href", currentUrl) : currentUrl;
            if (string.IsNullOrWhiteSpace(href) || href.StartsWith("about:", StringComparison.OrdinalIgnoreCase))
            {
                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "warning", ["message"] = "请先在右侧浏览器打开任意需要下载的视频或短剧页面。" });
                return;
            }

            string detected = PlatformRouter.DetectPlatform(href, _activeSelectedPlatform);

            // Live instant capture for Xiaohongshu & Douyin right out of the visible Domestic Direct WebView2 ("只要能查看的视频都需要可以下载下来")!
            if (_isDomesticBrowserActive && (detected == PlatformNames.Xiaohongshu || detected == PlatformNames.Douyin) && probe != null)
            {
                List<string> netUrls;
                lock (_domNetUrlsLock) { netUrls = new List<string>(_domesticBrowserMediaUrls); }

                var domDirect = new List<string>();
                if (probe.TryGetValue("directUrls", out object duObj) && duObj is System.Collections.IEnumerable duList)
                {
                    foreach (object item in duList)
                    {
                        string u = Convert.ToString(item ?? "").Trim();
                        if (!string.IsNullOrEmpty(u)) domDirect.Add(u);
                    }
                }

                string domVideoId = JsonUtil.GetString(probe, "videoId", "");
                if (detected == PlatformNames.Douyin)
                {
                    string urlAwemeId = DouyinEngine.TryExtractAwemeId(href);
                    string targetAwemeId = !string.IsNullOrEmpty(urlAwemeId) ? urlAwemeId : domVideoId;

                    // If we know the exact active aweme_id on feed/modal, resolve cleanly via single-video URL first so stream matches 100%
                    if (!string.IsNullOrEmpty(targetAwemeId))
                    {
                        string singleUrl = "https://www.douyin.com/video/" + targetAwemeId;
                        SendToUi("sync_link_input", new Dictionary<string, object> { ["link"] = singleUrl, ["platform"] = PlatformNames.Douyin });
                        DramaCatalog exactCat = await ReadCatalogFlowAsync(singleUrl, PlatformNames.Douyin);
                        if (exactCat != null && exactCat.Episodes.Count > 0)
                        {
                            SendToUi("toast", new Dictionary<string, object> { ["kind"] = "success", ["message"] = "✓ 已成功提取当前观看的抖音无水印视频，点击左下方「立即极速下载」即可保存！" });
                            return;
                        }
                    }

                    // Fallback: directly capture the currently playing live media stream from the visible browser!
                    var combined = new List<string>(netUrls.Count + domDirect.Count);
                    combined.AddRange(netUrls);
                    combined.AddRange(domDirect);
                    var liveCands = DouyinEngine.BuildCandidatesFromCapturedUrls(combined, preferMostRecentIdentity: true);
                    if (liveCands.Count > 0)
                    {
                        string vid = !string.IsNullOrEmpty(targetAwemeId) ? targetAwemeId : ("DY" + DateTime.Now.ToString("HHmmss"));
                        string cleanTitle = DouyinEngine.CleanDouyinTitle(JsonUtil.GetString(probe, "title", ""));
                        if (string.IsNullOrWhiteSpace(cleanTitle)) cleanTitle = "抖音视频_" + vid;
                        string author = JsonUtil.GetString(probe, "author", "抖音创作者");
                        double dur = JsonUtil.GetDouble(probe, "duration", 0);

                        var liveCat = new DramaCatalog
                        {
                            Platform = PlatformNames.Douyin,
                            PlatformBadge = "🎶 国内抖音 · 内置浏览器实时无水印提取",
                            IsSingleVideo = true,
                            SourceLink = href,
                            DramaId = vid,
                            StartEpisode = 1,
                            Title = cleanTitle,
                            Description = "从内置国内直连浏览器实时捕获的高清无水印视频流",
                            CoverUrl = JsonUtil.GetString(probe, "cover", ""),
                            AuthorNickname = string.IsNullOrWhiteSpace(author) ? "抖音创作者" : author,
                            TotalEpisodes = 1,
                            TotalDurationSec = (int)Math.Round(dur)
                        };
                        liveCat.Episodes[1] = new DramaEpisodeInfo
                        {
                            Number = 1,
                            ItemId = vid,
                            Title = cleanTitle,
                            PageUrl = href,
                            Duration = dur,
                            Author = liveCat.AuthorNickname,
                            CoverUrl = liveCat.CoverUrl,
                            DirectCandidates = liveCands
                        };
                        _currentCatalog = liveCat;
                        SendToUi("sync_link_input", new Dictionary<string, object> { ["link"] = href, ["platform"] = PlatformNames.Douyin });
                        BroadcastCatalogLoaded(liveCat);
                        SendToUi("toast", new Dictionary<string, object> { ["kind"] = "success", ["message"] = "✓ 已从当前播放画面实时捕获抖音无水印视频流，点击左下方「立即极速下载」即可保存！" });
                        return;
                    }
                }
                else if (detected == PlatformNames.Xiaohongshu)
                {
                    var xhsCands = new List<MediaCandidate>();
                    var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                    foreach (string u in domDirect.Concat(netUrls.AsEnumerable().Reverse()))
                    {
                        if (XiaohongshuEngine.IsAllowedXhsMediaUrl(u) && seen.Add(u))
                            xhsCands.Add(new MediaCandidate { VideoUrl = u });
                    }

                    if (xhsCands.Count > 0)
                    {
                        string vid = !string.IsNullOrEmpty(domVideoId) ? domVideoId : ("XHS" + DateTime.Now.ToString("HHmmss"));
                        string title = JsonUtil.GetString(probe, "title", "").Trim();
                        if (string.IsNullOrWhiteSpace(title) || title == "小红书") title = "小红书视频_" + vid;
                        string author = JsonUtil.GetString(probe, "author", "小红书创作者");
                        double dur = JsonUtil.GetDouble(probe, "duration", 0);

                        var liveCat = new DramaCatalog
                        {
                            Platform = PlatformNames.Xiaohongshu,
                            PlatformBadge = "📕 国内小红书 · 内置浏览器实时无水印提取",
                            IsSingleVideo = true,
                            SourceLink = href,
                            DramaId = vid,
                            StartEpisode = 1,
                            Title = title,
                            Description = JsonUtil.GetString(probe, "desc", "从内置国内直连浏览器实时提取的无水印视频"),
                            CoverUrl = JsonUtil.GetString(probe, "cover", ""),
                            AuthorNickname = string.IsNullOrWhiteSpace(author) ? "小红书创作者" : author,
                            TotalEpisodes = 1,
                            TotalDurationSec = (int)Math.Round(dur)
                        };
                        liveCat.Episodes[1] = new DramaEpisodeInfo
                        {
                            Number = 1,
                            ItemId = vid,
                            Title = title,
                            PageUrl = href,
                            Duration = dur,
                            Author = liveCat.AuthorNickname,
                            CoverUrl = liveCat.CoverUrl,
                            DirectCandidates = xhsCands
                        };
                        _currentCatalog = liveCat;
                        SendToUi("sync_link_input", new Dictionary<string, object> { ["link"] = href, ["platform"] = PlatformNames.Xiaohongshu });
                        BroadcastCatalogLoaded(liveCat);
                        SendToUi("toast", new Dictionary<string, object> { ["kind"] = "success", ["message"] = "✓ 已从当前页面提取小红书无水印视频，点击左下方「立即极速下载」即可保存！" });
                        return;
                    }
                }
            }

            // Universal fallback for Bilibili / Hongguo / YouTube / TikTok (or Douyin/XHS URL parse)
            SendToUi("sync_link_input", new Dictionary<string, object> { ["link"] = href, ["platform"] = detected });
            DramaCatalog cat = await ReadCatalogFlowAsync(href, detected);
            if (cat != null && cat.Episodes.Count > 0)
            {
                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "success", ["message"] = "✓ 已识别当前浏览器页面视频，点击左下方按钮即可开始下载！" });
            }
        }

        private async Task<string> BuildWebViewCookieHeaderAsync()
        {
            if (_tiktokWebView == null || IsDisposed) return "";
            if (InvokeRequired)
            {
                var tcs = new TaskCompletionSource<string>(TaskCreationOptions.RunContinuationsAsynchronously);
                BeginInvoke(new Action(async () =>
                {
                    try { tcs.TrySetResult(await BuildWebViewCookieHeaderAsync()); }
                    catch { tcs.TrySetResult(""); }
                }));
                return await tcs.Task.ConfigureAwait(false);
            }
            if (_tiktokWebView.CoreWebView2 == null) return "";
            try
            {
                var cookies = await _tiktokWebView.CoreWebView2.CookieManager.GetCookiesAsync(TikTokEngine.SiteOrigin);
                if (cookies == null || cookies.Count == 0) return "";
                var parts = new List<string>(cookies.Count);
                foreach (var c in cookies)
                {
                    if (!string.IsNullOrEmpty(c.Name) && !string.IsNullOrEmpty(c.Value))
                        parts.Add(c.Name + "=" + c.Value);
                }
                return string.Join("; ", parts);
            }
            catch
            {
                return "";
            }
        }

        private async Task RefreshTikTokLoginStateAsync()
        {
            if (_tiktokWebView == null || IsDisposed) return;
            if (InvokeRequired)
            {
                var tcs = new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
                BeginInvoke(new Action(async () =>
                {
                    try { await RefreshTikTokLoginStateAsync(); }
                    finally { tcs.TrySetResult(true); }
                }));
                await tcs.Task.ConfigureAwait(false);
                return;
            }
            if (_tiktokWebView.CoreWebView2 == null) return;
            try
            {
                var cookies = await _tiktokWebView.CoreWebView2.CookieManager.GetCookiesAsync(TikTokEngine.SiteOrigin);
                bool loggedIn = cookies != null && cookies.Any(c =>
                    (c.Name == "sessionid" || c.Name == "sessionid_ss") && !string.IsNullOrWhiteSpace(c.Value));

                _isTikTokLoggedIn = loggedIn;
                SyncBrowserBarState();
                SendToUi("login_state", new Dictionary<string, object> { ["loggedIn"] = loggedIn });
            }
            catch { }
        }

        private Dictionary<string, object> SerializeSettings()
        {
            return new Dictionary<string, object>
            {
                ["downloadRoot"] = _settings.DownloadRoot,
                ["browserMode"] = _settings.BrowserMode,
                ["folderNaming"] = _settings.FolderNaming,
                ["fileNaming"] = _settings.FileNaming,
                ["exportMp3"] = _settings.ExportMp3,
                ["proxyUrl"] = _settings.ProxyUrl,
                ["effectiveProxy"] = EffectiveProxyUrl,
                ["proxyLabel"] = _usProxyRelay.UpstreamLabel,
                ["playerMuted"] = _settings.PlayerMuted,
                ["browserPaneExpanded"] = _settings.BrowserPaneExpanded,
                ["concurrency"] = _settings.Concurrency,
                ["preferredUsNode"] = _settings.PreferredUsNode,
                ["restoreNodeOnExit"] = _settings.RestoreNodeOnExit,
                ["strictUsOnly"] = _settings.StrictUsOnly,
                ["builtInNodeInput"] = _settings.BuiltInNodeInput,
                ["builtInNodeEnabled"] = _settings.BuiltInNodeEnabled,
                ["videoQuality"] = _settings.VideoQuality
            };
        }

        private Dictionary<string, object> SerializeProxyToolboxState()
        {
            var clientList = ProxyToolboxManager.GetMainstreamProxyClients().Select(c => new Dictionary<string, object>
            {
                ["id"] = c.Id,
                ["name"] = c.Name,
                ["version"] = c.Version,
                ["badge"] = c.Badge,
                ["protocols"] = c.Protocols,
                ["description"] = c.Description,
                ["isBundledOffline"] = c.IsBundledOffline,
                ["isInstalled"] = c.IsInstalled,
                ["supportsProtocolImport"] = c.SupportsOneClickProtocolImport
            }).ToList();

            return new Dictionary<string, object>
            {
                ["builtInRunning"] = ProxyToolboxManager.IsBuiltInRunning,
                ["builtInSummary"] = ProxyToolboxManager.ActiveSourceSummary,
                ["builtInInput"] = _settings.BuiltInNodeInput ?? "",
                ["clients"] = clientList
            };
        }

        private List<int> GetExistingDownloadedEpisodes(DramaCatalog catalog)
        {
            var list = new List<int>();
            if (catalog == null) return list;
            try
            {
                string folder = _settings.ResolveDramaFolder(catalog);
                if (!Directory.Exists(folder)) return list;
                foreach (int ep in catalog.Episodes.Keys)
                {
                    string fp = Path.Combine(folder, _settings.ResolveEpisodeFileName(catalog, ep));
                    if (File.Exists(fp) && new FileInfo(fp).Length > 4096)
                        list.Add(ep);
                }
            }
            catch { }
            return list;
        }

        private void SendToUi(string type, Dictionary<string, object> payload = null)
        {
            if (_toolboxWorker)
            {
                if (type == "episode_saved") _workerFile = JsonUtil.GetString(payload, "filePath");
                if (payload != null && payload.ContainsKey("error")) _workerError = JsonUtil.GetString(payload, "error");
                if (type == "toast" && JsonUtil.GetString(payload, "kind") == "error") _workerError = JsonUtil.GetString(payload, "message");
                return;
            }
            if (IsDisposed) return;
            if (InvokeRequired)
            {
                BeginInvoke(new Action(() => SendToUi(type, payload)));
                return;
            }
            try
            {
                if (_uiWebView?.CoreWebView2 == null) return;
                var msg = payload != null ? new Dictionary<string, object>(payload) : new Dictionary<string, object>();
                msg["type"] = type;
                _uiWebView.CoreWebView2.PostWebMessageAsJson(JsonUtil.Serialize(msg));
            }
            catch { }
        }

        private async void OnUiMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            Dictionary<string, object> msg = null;
            try
            {
                string raw = null;
                try { raw = e.TryGetWebMessageAsString(); } catch { }
                if (string.IsNullOrWhiteSpace(raw)) raw = e.WebMessageAsJson;
                msg = JsonUtil.ParseObject(raw);
            }
            catch { }

            if (msg == null) return;
            string type = JsonUtil.GetString(msg, "type");

            switch (type)
            {
                case "ui_ready":
                {
                    bool ffmpegOk = false;
                    try { ffmpegOk = File.Exists(FfmpegProcessor.ResolveFfmpegPath()); } catch { }
                    await RefreshTikTokLoginStateAsync();
                    SendToUi("init_state", new Dictionary<string, object>
                    {
                        ["version"] = AppVersionString,
                        ["settings"] = SerializeSettings(),
                        ["ffmpegReady"] = ffmpegOk,
                        ["loggedIn"] = _isTikTokLoggedIn,
                        ["chromeExtDetected"] = AppSettings.DetectDefaultBrowserMode() == "chrome",
                        ["usRegion"] = SerializeUsStatus(_lastUsStatus),
                        ["proxyToolbox"] = SerializeProxyToolboxState(),
                        ["activePlatform"] = _activeSelectedPlatform,
                        ["platformDecision"] = _lastPlatformDecision != null ? _lastPlatformDecision.ToDictionary() : null
                    });

                    try
                    {
                        string readyFile = Path.Combine(AppSettings.GetUserDataRoot(), "ui-ready.json");
                        File.WriteAllText(readyFile, JsonUtil.Serialize(new Dictionary<string, object>
                        {
                            ["pid"] = Process.GetCurrentProcess().Id,
                            ["version"] = AppVersionString,
                            ["ffmpegReady"] = ffmpegOk,
                            ["proxy"] = EffectiveProxyUrl,
                            ["upstreamProxy"] = _usProxyRelay.UpstreamLabel,
                            ["homePortalReady"] = true,
                            ["domesticDirectReady"] = _domesticWebEnv != null,
                            ["webviewVersion"] = _webEnv != null ? _webEnv.BrowserVersionString : "",
                            ["readyAt"] = DateTime.Now.ToString("O")
                        }), new UTF8Encoding(false));
                    }
                    catch { }
                    break;
                }

                case "select_platform":
                {
                    string plat = JsonUtil.GetString(msg, "platform", PlatformNames.TikTok).Trim().ToLowerInvariant();
                    bool openBrowser = JsonUtil.GetBool(msg, "openBrowser", false);
                    _activeSelectedPlatform = plat;
                    SwitchRightBrowserChannel(plat, autoNavigateDefaultHome: openBrowser || !_split.Panel2Collapsed);
                    if (openBrowser && _split.Panel2Collapsed)
                    {
                        SetBrowserPaneExpanded(true);
                    }

                    SendToUi("platform_decision_checking", new Dictionary<string, object>
                    {
                        ["platform"] = plat,
                        ["message"] = "正在根据所选剧集/视频类型自动配置专属网络通道并检查登录要求…"
                    });

                    await RefreshTikTokLoginStateAsync();
                    PlatformDecisionResult decision = await Task.Run(() => PlatformNetworkManager.DecideAndVerifyAsync(
                        plat,
                        _settings,
                        _usProxyRelay,
                        _isTikTokLoggedIn,
                        CancellationToken.None));

                    _lastPlatformDecision = decision;
                    if (decision.UsStatus != null)
                    {
                        _lastUsStatus = decision.UsStatus;
                        SendToUi("us_region_state", SerializeUsStatus(_lastUsStatus));
                        if (_lastUsStatus.IsUs)
                        {
                            _ = EnsureDownloaderOriginParkedAsync(CancellationToken.None);
                        }
                    }

                    SyncBrowserBarState();
                    SendToUi("platform_decision_state", decision.ToDictionary());
                    break;
                }

                case "grab_browser_video":
                {
                    await GrabCurrentBrowserVideoAsync();
                    break;
                }

                case "cross_search_drama":
                {
                    string keyword = (JsonUtil.GetString(msg, "keyword") ?? "").Trim();
                    string targetPlat = (JsonUtil.GetString(msg, "platform", PlatformNames.Bilibili) ?? PlatformNames.Bilibili).Trim().ToLowerInvariant();
                    if (!string.IsNullOrEmpty(keyword))
                    {
                        _activeSelectedPlatform = targetPlat;
                        SwitchRightBrowserChannel(targetPlat, autoNavigateDefaultHome: false);
                        SetBrowserPaneExpanded(true);
                        string enc = Uri.EscapeDataString(keyword);
                        if (targetPlat == PlatformNames.YouTube)
                            NavigateOverseasRaw("https://www.youtube.com/results?search_query=" + enc);
                        else if (targetPlat == PlatformNames.Douyin)
                            NavigateDomesticRaw("https://www.douyin.com/search/" + enc);
                        else
                            NavigateDomesticRaw("https://search.bilibili.com/all?keyword=" + enc);

                        SendToUi("toast", new Dictionary<string, object>
                        {
                            ["kind"] = "info",
                            ["message"] = "已在右侧内置浏览器搜索《" + keyword + "》，点开任意合集视频后点击浏览器顶栏「⬇ 提取当前视频」即可直接下载！"
                        });
                    }
                    break;
                }

                case "verify_us_node":
                {
                    SendToUi("us_region_checking", new Dictionary<string, object> { ["message"] = "正在检测并锁定美国 TikTok 节点…" });
                    UsRegionStatus st = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
                    if (st.IsUs)
                    {
                        SendToUi("toast", new Dictionary<string, object>
                        {
                            ["kind"] = "success",
                            ["message"] = st.SummaryLabel + " (IP: " + st.ExitIp + ")"
                        });
                    }
                    else
                    {
                        SendToUi("toast", new Dictionary<string, object>
                        {
                            ["kind"] = "error",
                            ["message"] = st.ErrorMessage
                        });
                    }
                    break;
                }

                case "select_us_node":
                {
                    string nodeName = JsonUtil.GetString(msg, "nodeName") ?? "";
                    _settings.PreferredUsNode = nodeName;
                    _settings.Save();
                    SendToUi("us_region_checking", new Dictionary<string, object> { ["message"] = "正在切换至美区节点…" });
                    UsRegionStatus st = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
                    if (st.IsUs)
                    {
                        SendToUi("toast", new Dictionary<string, object>
                        {
                            ["kind"] = "success",
                            ["message"] = "✓ 已锁定美区节点：" + UsTikTokNodeManager.CleanNodeDisplayName(st.ActiveUsNodeName) + " (" + st.ExitIp + ")"
                        });
                        if (_tiktokBrowserBooted && !_isDownloading)
                        {
                            string cur = (_currentBrowserUrl ?? "").Trim();
                            if (string.IsNullOrEmpty(cur) || cur.StartsWith("about:", StringComparison.OrdinalIgnoreCase))
                                cur = TikTokEngine.SiteOrigin + "/";
                            NavigateTikTokRaw(cur);
                        }
                    }
                    else
                    {
                        SendToUi("toast", new Dictionary<string, object>
                        {
                            ["kind"] = "error",
                            ["message"] = st.ErrorMessage
                        });
                    }
                    break;
                }

                case "get_proxy_toolbox":
                {
                    SendToUi("proxy_toolbox_state", SerializeProxyToolboxState());
                    break;
                }

                case "pick_node_file":
                {
                    using (var ofd = new OpenFileDialog
                    {
                        Title = "选择 Clash 订阅配置文件 (.yaml/.yml) 或节点列表 (.txt)",
                        Filter = "节点与订阅文件 (*.yaml;*.yml;*.txt)|*.yaml;*.yml;*.txt|所有文件 (*.*)|*.*"
                    })
                    {
                        if (ofd.ShowDialog(this) == DialogResult.OK && File.Exists(ofd.FileName))
                        {
                            string content = File.ReadAllText(ofd.FileName, Encoding.UTF8);
                            SendToUi("node_file_picked", new Dictionary<string, object>
                            {
                                ["fileName"] = Path.GetFileName(ofd.FileName),
                                ["content"] = content
                            });
                        }
                    }
                    break;
                }

                case "start_builtin_nodes":
                {
                    string rawInput = (JsonUtil.GetString(msg, "input") ?? "").Trim();
                    SendToUi("builtin_nodes_busy", new Dictionary<string, object> { ["busy"] = true, ["message"] = "正在解析节点并启动内置直连引擎…" });

                    // If user pasted ip:port:user:pass static US proxy, route directly via LocalUsProxyRelay
                    if (LocalUsProxyRelay.TryParseAuthenticatedProxy(rawInput, out _, out _, out _, out _))
                    {
                        ProxyToolboxManager.StopBuiltInEngine();
                        _settings.ProxyUrl = rawInput;
                        _settings.BuiltInNodeInput = rawInput;
                        _settings.BuiltInNodeEnabled = false;
                        _settings.Save();
                        UsRegionStatus st = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
                        SendToUi("proxy_toolbox_state", SerializeProxyToolboxState());
                        SendToUi("settings_saved", new Dictionary<string, object> { ["settings"] = SerializeSettings() });
                        SendToUi("builtin_nodes_busy", new Dictionary<string, object>
                        {
                            ["busy"] = false,
                            ["ok"] = st.IsUs,
                            ["message"] = st.IsUs ? ("✓ 美区专线静态代理已连通：" + st.ExitIp) : st.ErrorMessage
                        });
                        break;
                    }

                    string fallbackPx = ProxyDetector.DetectEffectiveProxy(_settings.ProxyUrl).ProxyUrl;
                    var (ok, resMsg) = await Task.Run(() =>
                        ProxyToolboxManager.StartBuiltInNodeEngineAsync(rawInput, fallbackPx, CancellationToken.None));

                    if (!ok)
                    {
                        SendToUi("proxy_toolbox_state", SerializeProxyToolboxState());
                        SendToUi("builtin_nodes_busy", new Dictionary<string, object> { ["busy"] = false, ["ok"] = false, ["message"] = resMsg });
                        SendToUi("toast", new Dictionary<string, object> { ["kind"] = "error", ["message"] = resMsg });
                        break;
                    }

                    _settings.BuiltInNodeInput = rawInput;
                    _settings.BuiltInNodeEnabled = true;
                    _settings.PreferredUsNode = "";
                    _settings.Save();

                    UsRegionStatus usSt = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
                    SendToUi("proxy_toolbox_state", SerializeProxyToolboxState());
                    SendToUi("builtin_nodes_busy", new Dictionary<string, object>
                    {
                        ["busy"] = false,
                        ["ok"] = usSt.IsUs,
                        ["message"] = usSt.IsUs
                            ? ("🎉 已锁定美区出口：" + UsTikTokNodeManager.CleanNodeDisplayName(usSt.ActiveUsNodeName) + " (IP: " + usSt.ExitIp + ")")
                            : ("节点已导入，但出口为非美国 (" + usSt.CountryCode + ")，请确认订阅内包含美国 US 节点！")
                    });
                    SendToUi("toast", new Dictionary<string, object>
                    {
                        ["kind"] = usSt.IsUs ? "success" : "warning",
                        ["message"] = usSt.IsUs ? ("🎉 内置美区节点已就绪 (" + usSt.ExitIp + ")，可直接登录和极速下载！") : usSt.ErrorMessage
                    });
                    break;
                }

                case "stop_builtin_nodes":
                {
                    ProxyToolboxManager.StopBuiltInEngine();
                    _settings.BuiltInNodeEnabled = false;
                    _settings.Save();
                    await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
                    SendToUi("proxy_toolbox_state", SerializeProxyToolboxState());
                    SendToUi("toast", new Dictionary<string, object> { ["kind"] = "info", ["message"] = "已停用内置导入节点，切回本机默认代理通道。" });
                    break;
                }

                case "install_or_launch_client":
                {
                    string clientId = JsonUtil.GetString(msg, "clientId");
                    var (ok, resMsg) = await Task.Run(() => ProxyToolboxManager.InstallOrLaunchClientAsync(
                        clientId,
                        EffectiveProxyUrl,
                        prog => SendToUi("proxy_client_progress", new Dictionary<string, object> { ["clientId"] = clientId, ["message"] = prog }),
                        CancellationToken.None));

                    SendToUi("proxy_client_progress", new Dictionary<string, object> { ["clientId"] = clientId, ["done"] = true });
                    SendToUi("proxy_toolbox_state", SerializeProxyToolboxState());
                    SendToUi("toast", new Dictionary<string, object> { ["kind"] = ok ? "success" : "error", ["message"] = resMsg });
                    break;
                }

                case "push_node_to_client":
                {
                    string clientId = JsonUtil.GetString(msg, "clientId");
                    string rawInput = (JsonUtil.GetString(msg, "input") ?? "").Trim();
                    if (!string.IsNullOrEmpty(rawInput))
                    {
                        try { Clipboard.SetText(rawInput); } catch { }
                    }
                    var (ok, resMsg) = ProxyToolboxManager.PushNodeToExternalClient(clientId, rawInput);
                    SendToUi("toast", new Dictionary<string, object> { ["kind"] = ok ? "success" : "warning", ["message"] = resMsg });
                    break;
                }

                case "paste_clipboard":
                {
                    string text = "";
                    try { if (Clipboard.ContainsText()) text = Clipboard.GetText(); } catch { }
                    SendToUi("clipboard_text", new Dictionary<string, object> { ["text"] = text ?? "" });
                    break;
                }

                case "copy_text":
                {
                    string text = JsonUtil.GetString(msg, "text");
                    try { if (!string.IsNullOrEmpty(text)) Clipboard.SetText(text); } catch { }
                    break;
                }

                case "pick_folder":
                {
                    string picked = ModernFolderPicker.PickFolder(this, "选择 TikTok 短剧视频保存文件夹", _settings.DownloadRoot);
                    if (!string.IsNullOrWhiteSpace(picked))
                    {
                        _settings.DownloadRoot = picked;
                        _settings.Save();
                        SendToUi("folder_updated", new Dictionary<string, object>
                        {
                            ["downloadRoot"] = _settings.DownloadRoot,
                            ["dramaFolder"] = _currentCatalog != null ? _settings.ResolveDramaFolder(_currentCatalog) : _settings.DownloadRoot,
                            ["downloadedEpisodes"] = GetExistingDownloadedEpisodes(_currentCatalog)
                        });
                    }
                    break;
                }

                case "open_folder":
                {
                    try
                    {
                        string dir = _currentCatalog != null ? _settings.ResolveDramaFolder(_currentCatalog) : _settings.DownloadRoot;
                        if (!Directory.Exists(dir)) dir = _settings.DownloadRoot;
                        Directory.CreateDirectory(dir);
                        Process.Start(new ProcessStartInfo("explorer.exe", "\"" + dir + "\"") { UseShellExecute = true });
                    }
                    catch (Exception ex)
                    {
                        SendToUi("toast", new Dictionary<string, object> { ["kind"] = "error", ["message"] = "打开目录失败：" + ex.Message });
                    }
                    break;
                }

                case "open_episode_file":
                {
                    if (_currentCatalog == null) break;
                    int ep = JsonUtil.GetInt(msg, "episode", 0);
                    string file = Path.Combine(_settings.ResolveDramaFolder(_currentCatalog), _settings.ResolveEpisodeFileName(_currentCatalog, ep));
                    if (File.Exists(file))
                    {
                        try { Process.Start(new ProcessStartInfo("explorer.exe", "/select,\"" + file + "\"") { UseShellExecute = true }); } catch { }
                    }
                    break;
                }

                case "open_extension_dir":
                {
                    try
                    {
                        string baseDir = AppDomain.CurrentDomain.BaseDirectory;
                        string extDir = Path.Combine(baseDir, "browser-extension");
                        if (!Directory.Exists(extDir))
                            extDir = Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "browser-extension"));
                        if (Directory.Exists(extDir))
                        {
                            try { Clipboard.SetText("chrome://extensions"); } catch { }
                            Process.Start(new ProcessStartInfo("explorer.exe", "\"" + extDir + "\"") { UseShellExecute = true });
                        }
                    }
                    catch { }
                    break;
                }

                case "toggle_browser_pane":
                {
                    bool exp = JsonUtil.GetBool(msg, "expanded", _split.Panel2Collapsed);
                    SetBrowserPaneExpanded(exp);
                    break;
                }

                case "browser_nav":
                {
                    string action = JsonUtil.GetString(msg, "action");
                    string targetPlat = JsonUtil.GetString(msg, "platform", _activeSelectedPlatform);
                    if (!string.IsNullOrWhiteSpace(targetPlat) && targetPlat != PlatformNames.Auto)
                    {
                        _activeSelectedPlatform = targetPlat;
                        SwitchRightBrowserChannel(targetPlat, autoNavigateDefaultHome: false);
                    }

                    if (action == "home")
                    {
                        SetBrowserPaneExpanded(true);
                        string homeUrl = GetPlatformDefaultHomeUrl(_activeSelectedPlatform);
                        if (_isDomesticBrowserActive)
                            NavigateDomesticRaw(homeUrl);
                        else if (string.Equals(_activeSelectedPlatform, PlatformNames.YouTube, StringComparison.OrdinalIgnoreCase))
                            NavigateOverseasRaw(homeUrl);
                        else
                            await NavigateTikTokUsGuardedAsync(TikTokEngine.SiteOrigin + "/");
                    }
                    else if (action == "login")
                    {
                        SetBrowserPaneExpanded(true);
                        if (_isDomesticBrowserActive)
                            NavigateDomesticRaw(GetPlatformDefaultHomeUrl(_activeSelectedPlatform));
                        else
                            await NavigateTikTokUsGuardedAsync(TikTokEngine.SiteOrigin + "/login");
                    }
                    else if (action == "clear_cookies")
                    {
                        try
                        {
                            if (_isDomesticBrowserActive)
                            {
                                _domesticWebView?.CoreWebView2?.CookieManager?.DeleteAllCookies();
                                NavigateDomesticRaw(GetPlatformDefaultHomeUrl(_activeSelectedPlatform));
                                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "success", ["message"] = "已清空内置国内直连浏览器缓存并重新加载。" });
                            }
                            else
                            {
                                _tiktokWebView?.CoreWebView2?.CookieManager?.DeleteAllCookies();
                                await RefreshTikTokLoginStateAsync();
                                await NavigateTikTokUsGuardedAsync(TikTokEngine.SiteOrigin + "/login");
                                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "success", ["message"] = "已清空内置浏览器缓存，并以美区节点重新打开登录页。" });
                            }
                        }
                        catch { }
                    }
                    break;
                }

                case "save_settings":
                {
                    string oldProxy = _settings.ProxyUrl ?? "";
                    string oldUsNode = _settings.PreferredUsNode ?? "";
                    _settings.BrowserMode = JsonUtil.GetString(msg, "browserMode", _settings.BrowserMode);
                    _settings.FolderNaming = JsonUtil.GetString(msg, "folderNaming", _settings.FolderNaming);
                    _settings.FileNaming = JsonUtil.GetString(msg, "fileNaming", _settings.FileNaming);
                    _settings.ExportMp3 = JsonUtil.GetBool(msg, "exportMp3", _settings.ExportMp3);
                    _settings.ProxyUrl = (JsonUtil.GetString(msg, "proxyUrl", _settings.ProxyUrl) ?? "").Trim();
                    _settings.PlayerMuted = JsonUtil.GetBool(msg, "playerMuted", _settings.PlayerMuted);
                    _settings.Concurrency = Math.Max(1, Math.Min(8, JsonUtil.GetInt(msg, "concurrency", _settings.Concurrency)));
                    if (msg.ContainsKey("preferredUsNode"))
                        _settings.PreferredUsNode = JsonUtil.GetString(msg, "preferredUsNode") ?? "";
                    if (msg.ContainsKey("restoreNodeOnExit"))
                        _settings.RestoreNodeOnExit = JsonUtil.GetBool(msg, "restoreNodeOnExit", true);
                    if (msg.ContainsKey("videoQuality"))
                    {
                        string vq = JsonUtil.GetString(msg, "videoQuality");
                        if (!string.IsNullOrWhiteSpace(vq)) _settings.VideoQuality = vq;
                    }
                    _settings.Save();

                    _usProxyRelay.RefreshUpstream(_settings.ProxyUrl, forceDetect: true);
                    UpdateMuteButtonState();
                    ApplyWebViewMute();

                    bool proxyChanged = !string.Equals(oldProxy, _settings.ProxyUrl, StringComparison.OrdinalIgnoreCase) ||
                                        !string.Equals(oldUsNode, _settings.PreferredUsNode, StringComparison.Ordinal);

                    SendToUi("settings_saved", new Dictionary<string, object>
                    {
                        ["settings"] = SerializeSettings(),
                        ["dramaFolder"] = _currentCatalog != null ? _settings.ResolveDramaFolder(_currentCatalog) : _settings.DownloadRoot,
                        ["downloadedEpisodes"] = GetExistingDownloadedEpisodes(_currentCatalog),
                        ["proxyChanged"] = proxyChanged
                    });

                    if (proxyChanged)
                    {
                        await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: true);
                    }
                    break;
                }

                case "read_catalog":
                {
                    if (_isDownloading)
                    {
                        SendToUi("toast", new Dictionary<string, object> { ["kind"] = "warning", ["message"] = "下载任务运行中，请先停止或等待完成。" });
                        break;
                    }
                    string link = JsonUtil.GetString(msg, "link");
                    string platformHint = JsonUtil.GetString(msg, "platform", PlatformNames.Auto);
                    await ReadCatalogFlowAsync(link, platformHint);
                    break;
                }

                case "start_batch":
                {
                    if (_isDownloading)
                    {
                        SendToUi("toast", new Dictionary<string, object> { ["kind"] = "warning", ["message"] = "已有下载批次正在运行。" });
                        break;
                    }
                    var episodes = new List<int>();
                    if (msg.TryGetValue("episodes", out object epsObj) && epsObj is System.Collections.IEnumerable arr)
                    {
                        foreach (object item in arr)
                        {
                            if (int.TryParse(Convert.ToString(item), out int n) && n >= 1)
                                episodes.Add(n);
                        }
                    }
                    string browserMode = JsonUtil.GetString(msg, "browserMode", _settings.BrowserMode);
                    bool exportMp3 = JsonUtil.GetBool(msg, "exportMp3", _settings.ExportMp3);
                    int conc = JsonUtil.GetInt(msg, "concurrency", _settings.Concurrency);
                    string vq = JsonUtil.GetString(msg, "videoQuality", _settings.VideoQuality);
                    _settings.BrowserMode = browserMode;
                    _settings.ExportMp3 = exportMp3;
                    _settings.Concurrency = Math.Max(1, Math.Min(8, conc));
                    if (!string.IsNullOrWhiteSpace(vq)) _settings.VideoQuality = vq;
                    _settings.Save();

                    await RunBatchDownloadAsync(episodes);
                    break;
                }

                case "pause_batch":
                {
                    if (_isDownloading)
                    {
                        _isPaused = true;
                        SendToUi("batch_pause_state", new Dictionary<string, object> { ["paused"] = true });
                    }
                    break;
                }

                case "resume_batch":
                {
                    if (_isDownloading)
                    {
                        _isPaused = false;
                        SendToUi("batch_pause_state", new Dictionary<string, object> { ["paused"] = false });
                    }
                    break;
                }

                case "stop_batch":
                {
                    if (_isDownloading)
                    {
                        _isPaused = false;
                        try { _batchCts?.Cancel(); } catch { }
                    }
                    break;
                }
            }
        }

        private async Task<string> FetchTextViaWebViewAsync(string url, string referer, CancellationToken ct)
        {
            if (_tiktokWebView == null || IsDisposed) return null;

            bool hasCore = true;
            string currentSrc = "";
            if (InvokeRequired)
            {
                Invoke(new Action(() =>
                {
                    hasCore = _tiktokWebView.CoreWebView2 != null;
                    if (hasCore) currentSrc = _tiktokWebView.CoreWebView2.Source ?? "";
                }));
            }
            else
            {
                hasCore = _tiktokWebView.CoreWebView2 != null;
                if (hasCore) currentSrc = _tiktokWebView.CoreWebView2.Source ?? "";
            }
            if (!hasCore) return null;

            bool onShortDramaPage = currentSrc.StartsWith("https://www.tiktok.com/shortdrama/", StringComparison.OrdinalIgnoreCase);

            if (!onShortDramaPage)
            {
                NavigateTikTokRaw(referer);
                for (int i = 0; i < 28; i++)
                {
                    await Task.Delay(300, ct);
                    var rs = await EvaluateOnTargetWebViewAsync(
                        _tiktokWebView,
                        "(function(){return {href:location.href,ready:document.readyState,scripts:document.scripts.length};})()",
                        ct);
                    if (rs != null &&
                        JsonUtil.GetString(rs, "href").StartsWith("https://www.tiktok.com/shortdrama/", StringComparison.OrdinalIgnoreCase) &&
                        JsonUtil.GetString(rs, "ready") == "complete" &&
                        JsonUtil.GetInt(rs, "scripts", 0) >= 4)
                    {
                        break;
                    }
                }
            }

            string expr = "(async function(u){" +
                          "let r=await fetch(u,{credentials:'omit',headers:{'Accept':'application/json'}});" +
                          "let t=r.ok?(await r.text()):'';" +
                          "if(!t||t.indexOf('itemList')<0){r=await fetch(u,{credentials:'include',headers:{'Accept':'application/json'}});t=r.ok?(await r.text()):'';}" +
                          "if(!t)return {ok:false,status:r.status};return {ok:true,body:t};})(" + JsonUtil.Serialize(url) + ")";

            for (int attempt = 0; attempt < 4; attempt++)
            {
                var dict = await EvaluateOnTargetWebViewAsync(_tiktokWebView, expr, ct);
                if (dict != null && JsonUtil.GetBool(dict, "ok", false))
                {
                    string body = JsonUtil.GetString(dict, "body");
                    if (!string.IsNullOrWhiteSpace(body) && body.IndexOf("itemList", StringComparison.OrdinalIgnoreCase) >= 0)
                        return body;
                }
                await Task.Delay(450, ct);
            }
            return null;
        }

        /// <summary>
        /// Streams a media URL inside the dedicated background _downloaderWebView (parked permanently on tiktok.com/robots.txt)
        /// via BrowserDirectStreamServer — 100% immune to _tiktokWebView episode navigation!
        /// </summary>
        private async Task<bool> TryDirectEmbeddedBrowserPipeAsync(
            string mediaUrl,
            string referer,
            string targetFile,
            Action<long, long?, double> onBytes,
            CancellationToken ct)
        {
            await EnsureDownloaderOriginParkedAsync(ct).ConfigureAwait(false);
            WebView2 hostView = _downloaderWebViewReady ? _downloaderWebView : _tiktokWebView;
            if (hostView == null || IsDisposed) return false;

            string pipeToken = _directStreamServer.RegisterPipeTarget(targetFile, onBytes);
            string pipeEndpoint = _directStreamServer.BuildPipeEndpoint(pipeToken);
            try
            {
                string script = TikTokEngine.BuildInBrowserDirectPipeScript(mediaUrl, pipeEndpoint);
                var res = await EvaluateOnTargetWebViewAsync(hostView, script, ct).ConfigureAwait(false);
                if (res != null && JsonUtil.GetBool(res, "ok", false))
                {
                    long written = _directStreamServer.CompleteAndClosePipe(pipeToken);
                    return written > 1024;
                }
                _directStreamServer.AbortPipe(pipeToken);
                return false;
            }
            catch
            {
                _directStreamServer.AbortPipe(pipeToken);
                if (ct.IsCancellationRequested) throw;
                return false;
            }
        }

        private void BroadcastCatalogLoaded(DramaCatalog catalog)
        {
            if (catalog == null) return;
            string dramaFolder = _settings.ResolveDramaFolder(catalog);
            List<int> existing = GetExistingDownloadedEpisodes(catalog);

            var epList = new List<Dictionary<string, object>>(catalog.Episodes.Count);
            foreach (var kv in catalog.Episodes)
            {
                epList.Add(new Dictionary<string, object>
                {
                    ["number"] = kv.Value.Number,
                    ["itemId"] = kv.Value.ItemId,
                    ["title"] = kv.Value.Title ?? "",
                    ["pageUrl"] = kv.Value.PageUrl ?? "",
                    ["bvid"] = kv.Value.Bvid ?? "",
                    ["duration"] = Math.Round(kv.Value.Duration, 1),
                    ["isPreview"] = kv.Value.IsPreview,
                    ["isLocked"] = kv.Value.IsLocked,
                    ["lockReason"] = kv.Value.LockReason ?? "",
                    ["coverUrl"] = kv.Value.CoverUrl,
                    ["playCount"] = kv.Value.PlayCount,
                    ["resolutionText"] = kv.Value.ResolutionText ?? ""
                });
            }

            SendToUi("catalog_loaded", new Dictionary<string, object>
            {
                ["platform"] = catalog.Platform,
                ["platformBadge"] = catalog.PlatformBadge ?? "",
                ["isSingleVideo"] = catalog.IsSingleVideo,
                ["noticeMessage"] = catalog.NoticeMessage ?? "",
                ["defaultSelectedEpisodes"] = catalog.DefaultSelectedEpisodes ?? new List<int>(),
                ["dramaId"] = catalog.DramaId,
                ["sourceLink"] = catalog.SourceLink,
                ["title"] = catalog.Title,
                ["description"] = catalog.Description,
                ["coverUrl"] = catalog.CoverUrl,
                ["author"] = string.IsNullOrWhiteSpace(catalog.AuthorUniqueId) ? "" : ("@" + catalog.AuthorUniqueId),
                ["authorNickname"] = catalog.AuthorNickname,
                ["totalEpisodes"] = catalog.TotalEpisodes,
                ["totalDurationSec"] = catalog.TotalDurationSec,
                ["startEpisode"] = catalog.StartEpisode,
                ["dramaFolder"] = dramaFolder,
                ["downloadedEpisodes"] = existing,
                ["episodes"] = epList
            });
        }

        private async Task<DramaCatalog> ReadCatalogFlowAsync(string rawLink, string platformHint = "auto")
        {
            if (_isReadingCatalog) return null;
            _isReadingCatalog = true;
            try
            {
            string targetPlatform = PlatformRouter.DetectPlatform(rawLink, platformHint);
            _activeSelectedPlatform = targetPlatform;
            SwitchRightBrowserChannel(targetPlatform, autoNavigateDefaultHome: false);

            string loadingMsg;
            switch (targetPlatform)
            {
                case PlatformNames.YouTube:
                    loadingMsg = "正在校验海外代理节点并免登录解析 YouTube 高清视频 / 播放列表…";
                    break;
                case PlatformNames.Douyin:
                    loadingMsg = "正在国内网络直连免登录提取抖音无水印 4K/1080P 原画流…";
                    break;
                case PlatformNames.Xiaohongshu:
                    loadingMsg = "正在国内网络直连免登录解析小红书无水印原画视频…";
                    break;
                case PlatformNames.Bilibili:
                    loadingMsg = "正在国内网络直连免登录解析 B站视频 / 分P / 合集…";
                    break;
                case PlatformNames.Hongguo:
                    loadingMsg = "正在国内网络直连免登录解析红果短剧与公开源…";
                    break;
                default:
                    loadingMsg = "正在锁定美区节点并极速读取 TikTok 全剧分集目录…";
                    break;
            }

            SendToUi("catalog_loading", new Dictionary<string, object>
            {
                ["platform"] = targetPlatform,
                ["message"] = loadingMsg
            });

            try
            {
                using (var cts = new CancellationTokenSource(65000))
                {
                    DramaCatalog catalog;

                    if (targetPlatform == PlatformNames.YouTube)
                    {
                        _usProxyRelay.RefreshUpstream(_settings.ProxyUrl, forceDetect: true);
                        UsRegionStatus ovSt = await Task.Run(() => UsTikTokNodeManager.EnsureOverseasYouTubeNodeAsync(
                            EffectiveProxyUrl,
                            _settings.ProxyUrl,
                            cts.Token), cts.Token);
                        if (!string.IsNullOrEmpty(ovSt.ErrorMessage))
                        {
                            throw new InvalidOperationException(ovSt.ErrorMessage);
                        }

                        catalog = await Task.Run(() => YouTubeEngine.ReadCatalogAsync(
                            rawLink,
                            EffectiveProxyUrl,
                            cookiesFilePath: null,
                            ct: cts.Token), cts.Token);
                    }
                    else if (targetPlatform == PlatformNames.Douyin)
                    {
                        catalog = await Task.Run(() => DouyinEngine.ReadCatalogAsync(
                            rawLink,
                            (url, token) => ResolveViaDomesticWebViewAsync(url, PlatformNames.Douyin, token),
                            cts.Token), cts.Token);
                    }
                    else if (targetPlatform == PlatformNames.Xiaohongshu)
                    {
                        catalog = await Task.Run(() => XiaohongshuEngine.ReadCatalogAsync(
                            rawLink,
                            (url, token) => ResolveViaDomesticWebViewAsync(url, PlatformNames.Xiaohongshu, token),
                            cts.Token), cts.Token);
                    }
                    else if (targetPlatform == PlatformNames.Bilibili)
                    {
                        catalog = await Task.Run(() => BilibiliEngine.ReadCatalogAsync(
                            rawLink,
                            cts.Token), cts.Token);
                    }
                    else if (targetPlatform == PlatformNames.Hongguo)
                    {
                        var session = new CookieContainer();
                        var manager = _domesticWebView?.CoreWebView2?.CookieManager;
                        if (manager != null)
                        {
                            foreach (var cookie in await manager.GetCookiesAsync(null))
                            {
                                var host = cookie.Domain.TrimStart('.');
                                if (!new[] { "hongguoduanju.com", "novelquickapp.com" }.Any(domain =>
                                    host.Equals(domain, StringComparison.OrdinalIgnoreCase) ||
                                    host.EndsWith("." + domain, StringComparison.OrdinalIgnoreCase))) continue;
                                try
                                {
                                    var origin = new Uri("https://" + host + "/");
                                    var value = new Cookie(cookie.Name, cookie.Value, cookie.Path) { Secure = true };
                                    if (cookie.Domain.StartsWith(".")) value.Domain = cookie.Domain;
                                    session.Add(origin, value);
                                }
                                catch (CookieException) { /* Skip malformed browser cookies. */ }
                            }
                        }
                        catalog = await Task.Run(() => HongguoEngine.ReadCatalogAsync(
                            rawLink, cts.Token, session), cts.Token);
                    }
                    else
                    {
                        ParsedDramaLink parsed = TikTokEngine.ParseDramaLink(rawLink);
                        UsRegionStatus usSt = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false, ct: cts.Token);
                        if (_settings.StrictUsOnly && !usSt.IsUs)
                        {
                            throw new WorkerFailureException(WorkerFail.Region, usSt.ErrorMessage);
                        }

                        if (string.Equals(_settings.BrowserMode, "embedded", StringComparison.OrdinalIgnoreCase))
                        {
                            ClearCapturedMediaUrls();
                            NavigateTikTokRaw(parsed.NormalizedUrl);
                        }

                        string cookieHeader = await BuildWebViewCookieHeaderAsync();

                        catalog = await Task.Run(() => TikTokEngine.ReadCatalogAsync(
                            parsed.NormalizedUrl,
                            EffectiveProxyUrl,
                            cookieHeader,
                            FetchTextViaWebViewAsync,
                            cts.Token), cts.Token);
                        catalog.Platform = PlatformNames.TikTok;
                        catalog.PlatformBadge = "🇺🇸 TikTok 短剧 · 美区专线极速";
                    }

                    _currentCatalog = catalog;

                    // Sync right-side built-in browser to the resolved drama/video page so expanding or viewing right pane shows the exact page!
                    if (!string.IsNullOrWhiteSpace(catalog.SourceLink) && targetPlatform != PlatformNames.TikTok)
                    {
                        if (PlatformRouter.UsesDomesticDirect(targetPlatform))
                        {
                            _currentDomesticBrowserUrl = catalog.SourceLink;
                            if (!_split.Panel2Collapsed || targetPlatform == PlatformNames.Hongguo)
                            {
                                NavigateDomesticRaw(catalog.SourceLink);
                            }
                            else
                            {
                                SyncBrowserBarState();
                            }
                        }
                        else if (targetPlatform == PlatformNames.YouTube && !_split.Panel2Collapsed)
                        {
                            NavigateOverseasRaw(catalog.SourceLink);
                        }
                    }

                    BroadcastCatalogLoaded(catalog);
                    return catalog;
                }
            }
            catch (Exception ex)
            {
                _lastCatalogError = ex.Message;
                _workerCode = (ex as WorkerFailureException)?.Code ?? "";
                SendToUi("catalog_error", new Dictionary<string, object> { ["error"] = ex.Message });
                return null;
            }
            }
            finally
            {
                _isReadingCatalog = false;
            }
        }

        private async Task WaitWhilePausedAsync(CancellationToken ct)
        {
            while (_isPaused)
            {
                ct.ThrowIfCancellationRequested();
                await Task.Delay(200, ct);
            }
        }

        private async Task<EpisodeMediaSource> ResolveSourceFromEmbeddedWebViewAsync(
            DramaCatalog catalog,
            DramaEpisodeInfo episode,
            bool forceHardNavigation,
            IReadOnlyCollection<string> consumedMediaKeys,
            Action<string> onStage,
            CancellationToken ct)
        {
            if (_tiktokWebView?.CoreWebView2 == null)
                throw new InvalidOperationException("内置引擎未就绪。");

            string expectedPath = TikTokEngine.BuildEpisodePath(catalog.DramaId, episode.Number);
            string targetUrl = TikTokEngine.BuildEpisodeUrl(catalog.DramaId, episode.Number);
            double minDuration = Math.Max(1.0, episode.Duration - Math.Max(3.5, episode.Duration * 0.14));

            var gateTracker = new GateTracker();
            if (_toolboxWorker && _workerLoginChanged)
            {
                // 页面还是换登录之前打开的，必须整页重载
                _workerLoginChanged = false;
                forceHardNavigation = true;
            }

            ClearCapturedMediaUrls();
            onStage?.Invoke("正在切换分集播放源…");

            bool switchedViaSpa = false;
            try
            {
                var spaRes = await EvaluateWebViewObjectAsync(
                    TikTokEngine.BuildSpaSwitchScript(expectedPath, allowSpaClick: !forceHardNavigation),
                    ct);
                switchedViaSpa = !forceHardNavigation && spaRes != null && JsonUtil.GetBool(spaRes, "value", false);
            }
            catch { }

            if (!switchedViaSpa)
            {
                NavigateTikTokRaw(targetUrl);
                await Task.Delay(480, ct);
            }

            var sw = Stopwatch.StartNew();
            long nextHardReloadMs = 11500;
            int hardReloads = 0;
            bool promptedLogin = false;

            while (sw.ElapsedMilliseconds < 40000)
            {
                ct.ThrowIfCancellationRequested();
                await WaitWhilePausedAsync(ct);

                string script = TikTokEngine.BuildWebViewInspectScript(
                    episode.ItemId,
                    expectedPath,
                    episode.Author,
                    episode.Duration,
                    _settings.PlayerMuted,
                    SnapshotCapturedMediaUrls(),
                    consumedMediaKeys);

                Dictionary<string, object> probe = null;
                try
                {
                    probe = await EvaluateWebViewObjectAsync(script, ct);
                }
                catch { }

                if (probe != null)
                {
                    bool loginHint = JsonUtil.GetBool(probe, "loginHint", false);
                    if (loginHint && !promptedLogin && !_toolboxWorker)
                    {
                        await RefreshTikTokLoginStateAsync();
                        if (!_isTikTokLoggedIn)
                        {
                            promptedLogin = true;
                            if (_autoVerify == null)
                            {
                                if (!_settings.BrowserPaneExpanded) SetBrowserPaneExpanded(true);
                                SendToUi("toast", new Dictionary<string, object>
                                {
                                    ["kind"] = "warning",
                                    ["message"] = "内置引擎尚未登录美区 TikTok：已在右侧展开面板（美区节点已就绪，可直接打开登录），或切换为「常用浏览器直下」。"
                                });
                                nextHardReloadMs = 90000;
                            }
                            else
                            {
                                break;
                            }
                        }
                    }

                    string detail = JsonUtil.GetString(probe, "detail");
                    if (!string.IsNullOrWhiteSpace(detail))
                        onStage?.Invoke(detail);

                    double dur = JsonUtil.GetDouble(probe, "duration", 0);
                    var candidates = new List<MediaCandidate>();
                    if (probe.TryGetValue("candidates", out object candObj) && candObj is System.Collections.IEnumerable list)
                    {
                        foreach (object item in list)
                        {
                            if (item is Dictionary<string, object> cd)
                            {
                                string v = JsonUtil.GetString(cd, "video");
                                string a = JsonUtil.GetString(cd, "audio");
                                string ident = TikTokEngine.ExtractMediaIdentityKey(v);
                                if (TikTokEngine.IsAllowedMediaUrl(v) && (string.IsNullOrEmpty(ident) || !consumedMediaKeys.Contains(ident)))
                                    candidates.Add(new MediaCandidate { VideoUrl = v, AudioUrl = a ?? "" });
                            }
                        }
                    }

                    if (candidates.Count > 0 && dur >= minDuration && dur <= 7200)
                    {
                        string cookies = await BuildWebViewCookieHeaderAsync();
                        return new EpisodeMediaSource
                        {
                            Duration = dur,
                            UserAgent = JsonUtil.GetString(probe, "agent", TikTokEngine.DefaultUserAgent),
                            CookieHeader = cookies,
                            Candidates = candidates
                        };
                    }

                    if (_toolboxWorker)
                    {
                        var gate = new PageGate
                        {
                            Login = JsonUtil.GetBool(probe, "loginGate"),
                            Unlock = JsonUtil.GetBool(probe, "unlockGate"),
                            Region = JsonUtil.GetBool(probe, "regionGate"),
                            Unavailable = JsonUtil.GetBool(probe, "unavailable"),
                            Page = JsonUtil.GetDouble(probe, "page"),
                            PageLoggedIn = probe.TryGetValue("pageLoggedIn", out object logged) ? logged as bool? : null
                        };
                        if (gate.Any) await RefreshTikTokLoginStateAsync();
                        GateStep step = gateTracker.Next(gate, sw.ElapsedMilliseconds, _workerSentSession, _workerLoginApplied, _isTikTokLoggedIn);
                        if (step == GateStep.Fail)
                            throw new WorkerFailureException(gateTracker.FailCode, "本集无法播放");
                        if (step == GateStep.Reload)
                        {
                            nextHardReloadMs = sw.ElapsedMilliseconds + 12000;
                            ClearCapturedMediaUrls();
                            NavigateTikTokRaw(targetUrl);
                        }
                    }
                }

                if (!promptedLogin && sw.ElapsedMilliseconds >= nextHardReloadMs && hardReloads < 2)
                {
                    hardReloads++;
                    nextHardReloadMs = sw.ElapsedMilliseconds + 12000;
                    ClearCapturedMediaUrls();
                    onStage?.Invoke(string.Format("自动刷新恢复中 ({0}/2)…", hardReloads));
                    NavigateTikTokRaw(targetUrl);
                }

                await Task.Delay(380, ct);
            }

            if (_toolboxWorker) throw new WorkerFailureException(WorkerFail.Timeout, "等待播放超时");
            throw new TimeoutException(promptedLogin
                ? "内置浏览器未登录美区 TikTok，请先在右侧美区面板登录账号，或切换为「常用浏览器直下」。"
                : "本集播放流响应超时，等待自动补齐重试。");
        }

        /// <summary>
        /// US-Locked Producer-Consumer Pipelined Batch Downloader with:
        /// - Strict US Exit-IP Pre-flight Check
        /// - 4-Layer Anti-Duplicate (防串集) Media Identity & SHA-256 File Uniqueness Verification
        /// - Automatic Multi-Pass Self-Healing Retry Waves (Pass 1 Concurrent SPA -> Pass 2 Hard Reload -> Pass 3 Precision Single)
        /// </summary>
        private async Task<(int SavedCount, int FailedCount)> RunBatchDownloadAsync(List<int> requestedEpisodes)
        {
            if (_currentCatalog == null)
            {
                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "error", ["message"] = "请先粘贴链接并解析剧集目录。" });
                return (0, 0);
            }

            var validNumbers = requestedEpisodes
                .Distinct()
                .Where(n => _currentCatalog.Episodes.ContainsKey(n))
                .OrderBy(n => n)
                .ToList();

            if (validNumbers.Count == 0)
            {
                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "warning", ["message"] = "请至少选择 1 个需要下载的视频或分集。" });
                return (0, 0);
            }

            if (_isDownloading) return (0, 0);

            // Dispatch YouTube / Douyin / Xiaohongshu / Bilibili / Hongguo directly to Login-Free Direct Multi-Platform Executor!
            if (!string.Equals(_currentCatalog.Platform, PlatformNames.TikTok, StringComparison.OrdinalIgnoreCase))
            {
                return await RunDirectMultiPlatformBatchAsync(_currentCatalog, validNumbers);
            }

            // Lock _isDownloading SYNCHRONOUSLY before any await so rapid double-clicks NEVER spawn two concurrent downloads!
            _isDownloading = true;
            _isPaused = false;
            _batchCts = new CancellationTokenSource();
            CancellationToken ct = _batchCts.Token;

            // Hard US-Only Gate before starting TikTok batch download!
            UsRegionStatus usSt = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
            if (_settings.StrictUsOnly && !usSt.IsUs)
            {
                _isDownloading = false;
                try { _batchCts?.Dispose(); } catch { }
                _batchCts = null;
                _workerCode = WorkerFail.Region;
                SendToUi("toast", new Dictionary<string, object> { ["kind"] = "error", ["message"] = usSt.ErrorMessage });
                return (0, validNumbers.Count);
            }

            DramaCatalog catalog = _currentCatalog;
            string dramaFolder = _settings.ResolveDramaFolder(catalog);
            Directory.CreateDirectory(dramaFolder);

            string mode = (_settings.BrowserMode ?? "chrome").Trim().ToLowerInvariant();
            bool useEmbedded = (mode == "embedded");
            int baseConcurrency = Math.Max(1, Math.Min(8, _settings.Concurrency));

            BrowserExtensionBridge extBridge = null;
            int savedCount = 0;
            var savedSet = new HashSet<int>();
            var failedErrors = new ConcurrentDictionary<int, string>();
            var consumedMediaKeys = new HashSet<string>(StringComparer.Ordinal);
            var sha256ToEpisode = new ConcurrentDictionary<string, int>(StringComparer.OrdinalIgnoreCase);
            object stateLock = new object();

            // Pre-index all existing valid non-requested episodes on disk so SHA-256 anti-duplicate covers the whole drama folder
            foreach (int ep in catalog.Episodes.Keys.OrderBy(k => k))
            {
                if (validNumbers.Contains(ep)) continue;
                string fp = Path.Combine(dramaFolder, _settings.ResolveEpisodeFileName(ep));
                if (File.Exists(fp) && new FileInfo(fp).Length > 4096)
                {
                    try
                    {
                        string h = TikTokEngine.ComputeFileSha256(fp);
                        if (sha256ToEpisode.TryAdd(h, ep))
                            savedSet.Add(ep);
                    }
                    catch { }
                }
            }

            SendToUi("batch_started", new Dictionary<string, object>
            {
                ["total"] = validNumbers.Count,
                ["episodes"] = validNumbers,
                ["dramaFolder"] = dramaFolder,
                ["mode"] = mode,
                ["concurrency"] = baseConcurrency
            });

            try
            {
                // Phase 0: Fast-verify & deduplicate already-downloaded episodes in requested list
                var pendingQueue = new List<int>();
                foreach (int epNum in validNumbers)
                {
                    ct.ThrowIfCancellationRequested();
                    string epFileName = _settings.ResolveEpisodeFileName(epNum);
                    string existingPath = Path.Combine(dramaFolder, epFileName);
                    if (File.Exists(existingPath) && new FileInfo(existingPath).Length > 4096)
                    {
                        try
                        {
                            await FfmpegProcessor.VerifyMp4Async(existingPath, catalog.Episodes[epNum].Duration, allowLonger: true, ct);
                            string sha = TikTokEngine.ComputeFileSha256(existingPath);
                            if (sha256ToEpisode.TryGetValue(sha, out int dupEp) && dupEp != epNum)
                            {
                                // Corrupted/duplicate leftover from an older version — delete and re-download cleanly!
                                try { File.Delete(existingPath); } catch { }
                            }
                            else
                            {
                                sha256ToEpisode[sha] = epNum;
                                if (_settings.ExportMp3)
                                {
                                    string mp3 = Path.Combine(dramaFolder, "MP3", Path.GetFileNameWithoutExtension(epFileName) + ".mp3");
                                    if (!File.Exists(mp3)) await FfmpegProcessor.ExtractMp3Async(existingPath, mp3, ct);
                                }
                                Interlocked.Increment(ref savedCount);
                                lock (stateLock) { savedSet.Add(epNum); }
                                SendToUi("episode_saved", new Dictionary<string, object>
                                {
                                    ["episode"] = epNum,
                                    ["fileName"] = epFileName,
                                    ["filePath"] = existingPath,
                                    ["sizeBytes"] = new FileInfo(existingPath).Length,
                                    ["skippedExisting"] = true
                                });
                                continue;
                            }
                        }
                        catch
                        {
                            try { File.Delete(existingPath); } catch { }
                        }
                    }
                    pendingQueue.Add(epNum);
                }

                if (pendingQueue.Count > 0 && !useEmbedded)
                {
                    extBridge = new BrowserExtensionBridge(mode);
                    extBridge.Start();
                    SendToUi("bridge_ready", new Dictionary<string, object>
                    {
                        ["url"] = extBridge.BridgeUrl,
                        ["mode"] = mode
                    });
                }

                // Multi-pass self-healing execution (Pass 1: high-speed concurrent SPA; Pass 2 & 3: clean hard-reload auto-retry)
                const int maxPasses = 3;
                for (int pass = 1; pass <= maxPasses && pendingQueue.Count > 0 && !ct.IsCancellationRequested; pass++)
                {
                    int passConcurrency = pass == 1 ? baseConcurrency : (pass == 2 ? Math.Min(2, baseConcurrency) : 1);
                    bool forceHardNav = pass >= 2;

                    if (pass >= 2)
                    {
                        // Re-verify US node before retry wave
                        await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false, ct: ct);
                        foreach (int retryEp in pendingQueue)
                        {
                            failedErrors.TryRemove(retryEp, out _);
                            SendToUi("episode_retrying", new Dictionary<string, object>
                            {
                                ["episode"] = retryEp,
                                ["pass"] = pass,
                                ["stage"] = string.Format("第 {0} 轮自愈重取…", pass)
                            });
                        }
                    }

                    var activeSpeeds = new ConcurrentDictionary<int, double>();
                    using (var downloadSlots = new SemaphoreSlim(passConcurrency, passConcurrency))
                    {
                        var consumerTasks = new List<Task>();
                        int consecutiveAuthFailures = 0;
                        bool abortAllPasses = false;

                        foreach (int epNum in pendingQueue)
                        {
                            if (ct.IsCancellationRequested) break;
                            await WaitWhilePausedAsync(ct);

                            while (consumerTasks.Count(t => !t.IsCompleted) >= passConcurrency + 2)
                            {
                                ct.ThrowIfCancellationRequested();
                                await Task.Delay(160, ct);
                            }

                            DramaEpisodeInfo epInfo = catalog.Episodes[epNum];
                            SendToUi("episode_progress", new Dictionary<string, object>
                            {
                                ["episode"] = epNum,
                                ["stage"] = pass == 1 ? "浏览器提取流…" : string.Format("自愈刷新提取 ({0}/{1})…", pass, maxPasses)
                            });

                            EpisodeMediaSource resolvedSource = null;

                            try
                            {
                                List<string> consumedSnapshot;
                                lock (stateLock) { consumedSnapshot = consumedMediaKeys.ToList(); }

                                if (epInfo.DirectCandidates != null && epInfo.DirectCandidates.Count > 0 && pass == 1)
                                {
                                    resolvedSource = new EpisodeMediaSource
                                    {
                                        Duration = epInfo.Duration,
                                        UserAgent = TikTokEngine.DefaultUserAgent,
                                        Candidates = new List<MediaCandidate>(epInfo.DirectCandidates)
                                    };
                                }
                                else if (useEmbedded)
                                {
                                    resolvedSource = await ResolveSourceFromEmbeddedWebViewAsync(
                                        catalog,
                                        epInfo,
                                        forceHardNavigation: forceHardNav,
                                        consumedMediaKeys: consumedSnapshot,
                                        onStage: st => SendToUi("episode_progress", new Dictionary<string, object>
                                        {
                                            ["episode"] = epNum,
                                            ["stage"] = st
                                        }),
                                        ct: ct);
                                }
                                else
                                {
                                    resolvedSource = await extBridge.GetSourceAsync(
                                        new BridgeJobRequest
                                        {
                                            DramaId = catalog.DramaId,
                                            EpisodeNumber = epInfo.Number,
                                            ItemId = epInfo.ItemId,
                                            Author = epInfo.Author,
                                            MinimumDuration = Math.Max(1.0, epInfo.Duration - Math.Max(3.5, epInfo.Duration * 0.14)),
                                            ConsumedMediaKeys = consumedSnapshot
                                        },
                                        (statusText, addr, connected) =>
                                        {
                                            SendToUi("episode_progress", new Dictionary<string, object>
                                            {
                                                ["episode"] = epNum,
                                                ["stage"] = statusText
                                            });
                                        },
                                        ct);
                                }

                                consecutiveAuthFailures = 0;

                                // Claim media identity keys immediately so subsequent episodes in the producer loop never pick the same stream!
                                if (resolvedSource?.Candidates != null)
                                {
                                    lock (stateLock)
                                    {
                                        foreach (var cand in resolvedSource.Candidates)
                                        {
                                            string ident = TikTokEngine.ExtractMediaIdentityKey(cand.VideoUrl);
                                            if (!string.IsNullOrEmpty(ident))
                                                consumedMediaKeys.Add(ident);
                                        }
                                    }
                                }
                            }
                            catch (OperationCanceledException)
                            {
                                break;
                            }
                            catch (Exception ex)
                            {
                                failedErrors[epNum] = ex.Message;
                                var workerFailure = ex as WorkerFailureException;
                                _workerCode = workerFailure?.Code ?? "";

                                bool isAuthErr = ex.Message.IndexOf("未登录", StringComparison.Ordinal) >= 0;
                                bool isBridgeConnTimeout = !useEmbedded && ex.Message.IndexOf("连接超时", StringComparison.Ordinal) >= 0;
                                if (isAuthErr) consecutiveAuthFailures++;

                                if (isBridgeConnTimeout && _isTikTokLoggedIn)
                                {
                                    // Auto-heal when user's external Chrome has SwitchyOmega/ZeroOmega blocking 127.0.0.1 bridge:
                                    // seamlessly switch to our US-locked built-in Chromium engine!
                                    useEmbedded = true;
                                    failedErrors.TryRemove(epNum, out _);
                                    SendToUi("toast", new Dictionary<string, object>
                                    {
                                        ["kind"] = "info",
                                        ["message"] = "外部浏览器本地回环被代理插件拦截，已自动为您无缝切入「美区内置引擎」继续极速下载！"
                                    });
                                    resolvedSource = await ResolveSourceFromEmbeddedWebViewAsync(
                                        catalog,
                                        epInfo,
                                        forceHardNavigation: false,
                                        consumedMediaKeys: new List<string>(),
                                        onStage: st => SendToUi("episode_progress", new Dictionary<string, object>
                                        {
                                            ["episode"] = epNum,
                                            ["stage"] = st
                                        }),
                                        ct: ct);
                                    goto SourceResolvedOk;
                                }

                                if (isBridgeConnTimeout || consecutiveAuthFailures >= 2 || (workerFailure != null && workerFailure.IsFinal))
                                {
                                    abortAllPasses = true;
                                    SendToUi("episode_error", new Dictionary<string, object>
                                    {
                                        ["episode"] = epNum,
                                        ["error"] = ex.Message,
                                        ["final"] = true
                                    });
                                    break;
                                }

                                if (pass == maxPasses)
                                {
                                    SendToUi("episode_error", new Dictionary<string, object>
                                    {
                                        ["episode"] = epNum,
                                        ["error"] = ex.Message,
                                        ["final"] = true
                                    });
                                }
                                else
                                {
                                    SendToUi("episode_progress", new Dictionary<string, object>
                                    {
                                        ["episode"] = epNum,
                                        ["stage"] = "待自动补齐重取…"
                                    });
                                }
                                continue;
                            }

                            EpisodeMediaSource capturedSource = resolvedSource;
                            SourceResolvedOk:
                            capturedSource = resolvedSource;
                            int capturedEpNum = epNum;
                            int capturedPass = pass;
                            DramaEpisodeInfo capturedInfo = epInfo;
                            BrowserExtensionBridge capturedBridge = extBridge;

                            Task workerTask = Task.Run(async () =>
                            {
                                await downloadSlots.WaitAsync(ct).ConfigureAwait(false);
                                try
                                {
                                    string epFileName = _settings.ResolveEpisodeFileName(capturedEpNum);

                                    if (string.IsNullOrWhiteSpace(capturedSource.CookieHeader))
                                    {
                                        capturedSource.CookieHeader = await BuildWebViewCookieHeaderAsync().ConfigureAwait(false);
                                    }

                                    BrowserNativeDownloadDelegate browserDirectDl = null;
                                    if (!useEmbedded && capturedBridge != null && capturedBridge.SupportsBrowserPipe)
                                    {
                                        browserDirectDl = (mUrl, refUrl, outPath, progCb, token) =>
                                            capturedBridge.TryDirectBrowserPipeAsync(_directStreamServer, mUrl, refUrl, outPath, progCb, token);
                                    }
                                    else
                                    {
                                        // Use dedicated background same-origin WebView2 pipe (even when external Chrome uses legacy AsrTools v1.4.1!)
                                        browserDirectDl = TryDirectEmbeddedBrowserPipeAsync;
                                    }

                                    string savedPath = await TikTokEngine.DownloadResolvedEpisodeAsync(
                                        catalog,
                                        capturedInfo,
                                        capturedSource,
                                        dramaFolder,
                                        epFileName,
                                        _settings.ExportMp3,
                                        EffectiveProxyUrl,
                                        WaitWhilePausedAsync,
                                        browserDirectDl,
                                        upd =>
                                        {
                                            activeSpeeds[capturedEpNum] = upd.SpeedBytesPerSec;
                                            double globalSpd = activeSpeeds.Values.Sum();
                                            SendToUi("episode_progress", new Dictionary<string, object>
                                            {
                                                ["episode"] = capturedEpNum,
                                                ["stage"] = upd.Stage,
                                                ["bytes"] = upd.BytesReceived,
                                                ["total"] = upd.TotalBytes.HasValue ? (object)upd.TotalBytes.Value : null,
                                                ["speed"] = Math.Round(upd.SpeedBytesPerSec, 0),
                                                ["globalSpeed"] = Math.Round(globalSpd, 0)
                                            });
                                        },
                                        ct).ConfigureAwait(false);

                                    // Layer-4 Anti-Duplicate Guarantee: Verify unique SHA-256 across all episodes of the drama!
                                    string fileSha = TikTokEngine.ComputeFileSha256(savedPath);
                                    if (sha256ToEpisode.TryGetValue(fileSha, out int existingOwner) && existingOwner != capturedEpNum)
                                    {
                                        try { File.Delete(savedPath); } catch { }
                                        throw new InvalidOperationException(string.Format("防串集拦截：媒体流与第 {0:D3} 集重复，将自动刷新页面重取", existingOwner));
                                    }
                                    sha256ToEpisode[fileSha] = capturedEpNum;

                                    activeSpeeds.TryRemove(capturedEpNum, out _);
                                    failedErrors.TryRemove(capturedEpNum, out _);
                                    long fileBytes = File.Exists(savedPath) ? new FileInfo(savedPath).Length : 0;
                                    Interlocked.Increment(ref savedCount);
                                    lock (stateLock)
                                    {
                                        savedSet.Add(capturedEpNum);
                                        TikTokEngine.WriteDramaManifestFiles(catalog, dramaFolder, savedSet, _settings);
                                    }

                                    SendToUi("episode_saved", new Dictionary<string, object>
                                    {
                                        ["episode"] = capturedEpNum,
                                        ["fileName"] = epFileName,
                                        ["filePath"] = savedPath,
                                        ["sizeBytes"] = fileBytes,
                                        ["globalSpeed"] = Math.Round(activeSpeeds.Values.Sum(), 0)
                                    });
                                }
                                catch (OperationCanceledException) { }
                                catch (Exception ex)
                                {
                                    activeSpeeds.TryRemove(capturedEpNum, out _);
                                    // Unclaim media keys if download itself failed (e.g. expired CDN URL) so retry wave can re-extract
                                    if (capturedSource?.Candidates != null && ex.Message.IndexOf("防串集", StringComparison.Ordinal) < 0)
                                    {
                                        lock (stateLock)
                                        {
                                            foreach (var cand in capturedSource.Candidates)
                                            {
                                                string ident = TikTokEngine.ExtractMediaIdentityKey(cand.VideoUrl);
                                                if (!string.IsNullOrEmpty(ident))
                                                    consumedMediaKeys.Remove(ident);
                                            }
                                        }
                                    }
                                    failedErrors[capturedEpNum] = ex.Message;
                                    _workerCode = "";
                                    if (capturedPass == maxPasses)
                                    {
                                        SendToUi("episode_error", new Dictionary<string, object>
                                        {
                                            ["episode"] = capturedEpNum,
                                            ["error"] = ex.Message,
                                            ["final"] = true
                                        });
                                    }
                                    else
                                    {
                                        SendToUi("episode_progress", new Dictionary<string, object>
                                        {
                                            ["episode"] = capturedEpNum,
                                            ["stage"] = "待自动补齐重取…"
                                        });
                                    }
                                }
                                finally
                                {
                                    downloadSlots.Release();
                                }
                            }, ct);

                            consumerTasks.Add(workerTask);
                        }

                        if (consumerTasks.Count > 0)
                        {
                            await Task.WhenAll(consumerTasks).ConfigureAwait(false);
                        }

                        if (abortAllPasses)
                        {
                            // Mark remaining unattempted episodes with the fatal auth/bridge error so UI shows accurate count
                            string fatalReason = failedErrors.Values.FirstOrDefault() ?? "连接中断";
                            foreach (int rem in pendingQueue)
                            {
                                bool isSaved;
                                lock (stateLock) { isSaved = savedSet.Contains(rem); }
                                if (!isSaved && !failedErrors.ContainsKey(rem))
                                {
                                    failedErrors[rem] = fatalReason;
                                    SendToUi("episode_error", new Dictionary<string, object>
                                    {
                                        ["episode"] = rem,
                                        ["error"] = fatalReason,
                                        ["final"] = true
                                    });
                                }
                            }
                            break;
                        }
                    }

                    // Compute remaining episodes for next auto-healing pass
                    lock (stateLock)
                    {
                        pendingQueue = validNumbers.Where(ep => !savedSet.Contains(ep)).OrderBy(ep => ep).ToList();
                    }
                }
            }
            catch (OperationCanceledException) { }
            finally
            {
                if (extBridge != null)
                {
                    try { await extBridge.CloseGracefullyAsync(); } catch { }
                }
                int finalFailedCount;
                List<int> finalSavedList;
                lock (stateLock)
                {
                    TikTokEngine.WriteDramaManifestFiles(catalog, dramaFolder, savedSet, _settings);
                    finalFailedCount = validNumbers.Count(ep => !savedSet.Contains(ep));
                    finalSavedList = savedSet.OrderBy(x => x).ToList();
                }

                // Emit final episode_error for any remaining failed episodes that didn't emit final=true yet
                if (!ct.IsCancellationRequested && finalFailedCount > 0)
                {
                    foreach (int rem in validNumbers.Where(ep => !finalSavedList.Contains(ep)))
                    {
                        string err = failedErrors.TryGetValue(rem, out string msg) ? msg : "未完成下载";
                        SendToUi("episode_error", new Dictionary<string, object>
                        {
                            ["episode"] = rem,
                            ["error"] = err,
                            ["final"] = true
                        });
                    }
                }

                bool wasCancelled = ct.IsCancellationRequested;
                _isDownloading = false;
                _isPaused = false;
                try { _batchCts?.Dispose(); } catch { }
                _batchCts = null;

                SendToUi("batch_finished", new Dictionary<string, object>
                {
                    ["savedCount"] = savedCount,
                    ["failedCount"] = finalFailedCount,
                    ["cancelled"] = wasCancelled,
                    ["dramaFolder"] = dramaFolder,
                    ["downloadedEpisodes"] = finalSavedList
                });
            }

            int totalFailed;
            lock (stateLock) { totalFailed = validNumbers.Count(ep => !savedSet.Contains(ep)); }
            return (savedCount, totalFailed);
        }

        /// <summary>
        /// Login-Free (免登录) Multi-Platform Concurrent Batch Executor for YouTube, Bilibili, and Hongguo Short Drama.
        /// - YouTube routes through active overseas proxy (EffectiveProxyUrl).
        /// - Bilibili & Hongguo route 100% Domestic Direct (bypassing proxy for full domestic broadband speed!).
        /// </summary>
        private async Task<(int SavedCount, int FailedCount)> RunDirectMultiPlatformBatchAsync(DramaCatalog catalog, List<int> validNumbers)
        {
            if (_isDownloading) return (0, 0);

            // Lock _isDownloading SYNCHRONOUSLY before any await so rapid double-clicks NEVER spawn duplicate yt-dlp/download tasks!
            _isDownloading = true;
            _isPaused = false;
            _batchCts = new CancellationTokenSource();
            CancellationToken ct = _batchCts.Token;

            string platform = (catalog.Platform ?? PlatformNames.YouTube).Trim().ToLowerInvariant();
            if (platform == PlatformNames.YouTube)
            {
                _usProxyRelay.RefreshUpstream(_settings.ProxyUrl, forceDetect: true);
                UsRegionStatus ovSt = await Task.Run(() => UsTikTokNodeManager.EnsureOverseasYouTubeNodeAsync(
                    EffectiveProxyUrl,
                    _settings.ProxyUrl,
                    CancellationToken.None));
                if (!string.IsNullOrEmpty(ovSt.ErrorMessage))
                {
                    _isDownloading = false;
                    try { _batchCts?.Dispose(); } catch { }
                    _batchCts = null;
                    SendToUi("toast", new Dictionary<string, object> { ["kind"] = "error", ["message"] = ovSt.ErrorMessage });
                    return (0, validNumbers.Count);
                }
            }

            string dramaFolder = _settings.ResolveDramaFolder(catalog);
            Directory.CreateDirectory(dramaFolder);
            int concurrency = Math.Max(1, Math.Min(6, _settings.Concurrency));

            int savedCount = 0;
            var savedSet = new HashSet<int>();
            var failedErrors = new ConcurrentDictionary<int, string>();
            var activeSpeeds = new ConcurrentDictionary<int, double>();
            object stateLock = new object();

            // Pre-index existing non-requested episodes
            foreach (int ep in catalog.Episodes.Keys)
            {
                if (validNumbers.Contains(ep)) continue;
                string fp = Path.Combine(dramaFolder, _settings.ResolveEpisodeFileName(catalog, ep));
                if (File.Exists(fp) && new FileInfo(fp).Length > 4096)
                    savedSet.Add(ep);
            }

            SendToUi("batch_started", new Dictionary<string, object>
            {
                ["platform"] = platform,
                ["total"] = validNumbers.Count,
                ["episodes"] = validNumbers,
                ["dramaFolder"] = dramaFolder,
                ["mode"] = "direct_login_free",
                ["concurrency"] = Math.Min(concurrency, validNumbers.Count)
            });

            try
            {
                var pending = new List<int>();
                foreach (int epNum in validNumbers)
                {
                    ct.ThrowIfCancellationRequested();
                    string epFileName = _settings.ResolveEpisodeFileName(catalog, epNum);
                    string existingPath = Path.Combine(dramaFolder, epFileName);
                    if (File.Exists(existingPath) && new FileInfo(existingPath).Length > 4096)
                    {
                        try
                        {
                            MediaProbeResult pr = await FfmpegProcessor.ProbeFileAsync(existingPath, ct);
                            if (pr.HasVideo && pr.DurationSec > 0.3)
                            {
                                if (_settings.ExportMp3)
                                {
                                    string mp3 = Path.Combine(dramaFolder, "MP3", Path.GetFileNameWithoutExtension(epFileName) + ".mp3");
                                    if (!File.Exists(mp3)) await FfmpegProcessor.ExtractMp3Async(existingPath, mp3, ct);
                                }
                                Interlocked.Increment(ref savedCount);
                                lock (stateLock) { savedSet.Add(epNum); }
                                SendToUi("episode_saved", new Dictionary<string, object>
                                {
                                    ["episode"] = epNum,
                                    ["fileName"] = epFileName,
                                    ["filePath"] = existingPath,
                                    ["sizeBytes"] = new FileInfo(existingPath).Length,
                                    ["skippedExisting"] = true
                                });
                                continue;
                            }
                        }
                        catch { }
                        try { File.Delete(existingPath); } catch { }
                    }
                    pending.Add(epNum);
                }

                if (pending.Count > 0)
                {
                    using (var slots = new SemaphoreSlim(concurrency, concurrency))
                    {
                        var tasks = new List<Task>(pending.Count);
                        foreach (int epNum in pending)
                        {
                            int capturedEp = epNum;
                            DramaEpisodeInfo epInfo = catalog.Episodes[capturedEp];
                            tasks.Add(Task.Run(async () =>
                            {
                                await slots.WaitAsync(ct).ConfigureAwait(false);
                                try
                                {
                                    await WaitWhilePausedAsync(ct).ConfigureAwait(false);
                                    string fileName = _settings.ResolveEpisodeFileName(catalog, capturedEp);

                                    Action<YtDlpProgressInfo> progCb = p =>
                                    {
                                        if (p.SpeedBytesPerSec > 0)
                                            activeSpeeds[capturedEp] = p.SpeedBytesPerSec;
                                        double globalSpd = activeSpeeds.Values.Sum();
                                        SendToUi("episode_progress", new Dictionary<string, object>
                                        {
                                            ["episode"] = capturedEp,
                                            ["stage"] = p.Stage,
                                            ["trackLabel"] = p.TrackLabel ?? "",
                                            ["resolutionLabel"] = !string.IsNullOrEmpty(p.ResolutionLabel) ? p.ResolutionLabel : QualityTierHelper.GetShortBadge(_settings.VideoQuality),
                                            ["eta"] = p.EtaText ?? "",
                                            ["pct"] = Math.Round(p.Percent, 1),
                                            ["bytes"] = p.BytesReceived,
                                            ["total"] = p.TotalBytes.HasValue ? (object)p.TotalBytes.Value : null,
                                            ["speed"] = Math.Round(p.SpeedBytesPerSec, 0),
                                            ["globalSpeed"] = Math.Round(globalSpd, 0)
                                        });
                                    };

                                    string savedPath;
                                    if (platform == PlatformNames.YouTube)
                                    {
                                        savedPath = await YouTubeEngine.DownloadEpisodeAsync(
                                            catalog,
                                            epInfo,
                                            dramaFolder,
                                            fileName,
                                            _settings.VideoQuality,
                                            _settings.ExportMp3,
                                            EffectiveProxyUrl,
                                            cookiesFilePath: null,
                                            waitPause: WaitWhilePausedAsync,
                                            onProgress: progCb,
                                            ct: ct).ConfigureAwait(false);
                                    }
                                    else if (platform == PlatformNames.Douyin)
                                    {
                                        savedPath = await DouyinEngine.DownloadEpisodeAsync(
                                            catalog,
                                            epInfo,
                                            dramaFolder,
                                            fileName,
                                            _settings.VideoQuality,
                                            _settings.ExportMp3,
                                            resolveViaDomesticWebView: (url, token) => ResolveViaDomesticWebViewAsync(url, PlatformNames.Douyin, token),
                                            waitPause: WaitWhilePausedAsync,
                                            onProgress: progCb,
                                            ct: ct).ConfigureAwait(false);
                                    }
                                    else if (platform == PlatformNames.Xiaohongshu)
                                    {
                                        savedPath = await XiaohongshuEngine.DownloadEpisodeAsync(
                                            catalog,
                                            epInfo,
                                            dramaFolder,
                                            fileName,
                                            _settings.VideoQuality,
                                            _settings.ExportMp3,
                                            resolveViaDomesticWebView: (url, token) => ResolveViaDomesticWebViewAsync(url, PlatformNames.Xiaohongshu, token),
                                            waitPause: WaitWhilePausedAsync,
                                            onProgress: progCb,
                                            ct: ct).ConfigureAwait(false);
                                    }
                                    else if (platform == PlatformNames.Bilibili)
                                    {
                                        savedPath = await BilibiliEngine.DownloadEpisodeAsync(
                                            catalog,
                                            epInfo,
                                            dramaFolder,
                                            fileName,
                                            _settings.VideoQuality,
                                            _settings.ExportMp3,
                                            waitPause: WaitWhilePausedAsync,
                                            onProgress: progCb,
                                            ct: ct).ConfigureAwait(false);
                                    }
                                    else
                                    {
                                        savedPath = await HongguoEngine.DownloadEpisodeAsync(
                                            catalog,
                                            epInfo,
                                            dramaFolder,
                                            fileName,
                                            _settings.ExportMp3,
                                            waitPause: WaitWhilePausedAsync,
                                            onProgress: progCb,
                                            ct: ct).ConfigureAwait(false);
                                    }

                                    string actualRes = "";
                                    string actualCodec = "";
                                    try
                                    {
                                        var finalProbe = await FfmpegProcessor.ProbeFileAsync(savedPath, ct).ConfigureAwait(false);
                                        actualRes = finalProbe.ResolutionLabel;
                                        actualCodec = finalProbe.VideoCodec;
                                    }
                                    catch { }

                                    activeSpeeds.TryRemove(capturedEp, out _);
                                    failedErrors.TryRemove(capturedEp, out _);
                                    long fileBytes = File.Exists(savedPath) ? new FileInfo(savedPath).Length : 0;
                                    Interlocked.Increment(ref savedCount);
                                    lock (stateLock)
                                    {
                                        savedSet.Add(capturedEp);
                                        TikTokEngine.WriteDramaManifestFiles(catalog, dramaFolder, savedSet, _settings);
                                    }

                                    SendToUi("episode_saved", new Dictionary<string, object>
                                    {
                                        ["episode"] = capturedEp,
                                        ["fileName"] = fileName,
                                        ["filePath"] = savedPath,
                                        ["sizeBytes"] = fileBytes,
                                        ["resolution"] = actualRes,
                                        ["videoCodec"] = actualCodec,
                                        ["globalSpeed"] = Math.Round(activeSpeeds.Values.Sum(), 0)
                                    });
                                }
                                catch (OperationCanceledException) { }
                                catch (Exception ex)
                                {
                                    activeSpeeds.TryRemove(capturedEp, out _);
                                    failedErrors[capturedEp] = ex.Message;
                                    SendToUi("episode_error", new Dictionary<string, object>
                                    {
                                        ["episode"] = capturedEp,
                                        ["error"] = ex.Message,
                                        ["final"] = true
                                    });
                                }
                                finally
                                {
                                    slots.Release();
                                }
                            }, ct));
                        }
                        await Task.WhenAll(tasks).ConfigureAwait(false);
                    }
                }
            }
            catch (OperationCanceledException) { }
            finally
            {
                int finalFailed;
                List<int> finalSaved;
                lock (stateLock)
                {
                    TikTokEngine.WriteDramaManifestFiles(catalog, dramaFolder, savedSet, _settings);
                    finalFailed = validNumbers.Count(ep => !savedSet.Contains(ep));
                    finalSaved = savedSet.OrderBy(x => x).ToList();
                }

                bool wasCancelled = ct.IsCancellationRequested;
                _isDownloading = false;
                _isPaused = false;
                try { _batchCts?.Dispose(); } catch { }
                _batchCts = null;

                SendToUi("batch_finished", new Dictionary<string, object>
                {
                    ["platform"] = platform,
                    ["savedCount"] = savedCount,
                    ["failedCount"] = finalFailed,
                    ["cancelled"] = wasCancelled,
                    ["dramaFolder"] = dramaFolder,
                    ["downloadedEpisodes"] = finalSaved
                });
            }

            int totalFailed;
            lock (stateLock) { totalFailed = validNumbers.Count(ep => !savedSet.Contains(ep)); }
            return (savedCount, totalFailed);
        }

        private async Task RunAutomatedFullDramaVerificationAsync(AutoVerifyOptions opts)
        {
            var swTotal = Stopwatch.StartNew();
            string detectedPlatform = PlatformRouter.DetectPlatform(opts.DramaUrl);
            var report = new Dictionary<string, object>
            {
                ["startedAt"] = DateTime.Now.ToString("O"),
                ["platform"] = detectedPlatform,
                ["dramaUrl"] = opts.DramaUrl,
                ["outputRootDir"] = opts.OutputRootDir
            };

            try
            {
                // Wait for WebViews to finish initializing
                for (int i = 0; i < 40 && _uiWebView?.CoreWebView2 == null; i++)
                    await Task.Delay(250);

                bool usGuardOk = true;
                bool loginPageReachable = true;

                if (detectedPlatform == PlatformNames.TikTok)
                {
                    for (int i = 0; i < 40 && _tiktokWebView?.CoreWebView2 == null; i++)
                        await Task.Delay(250);

                    // 1. Verify US Node Lock & Login Page Reachability for TikTok
                    UsRegionStatus usSt = await EnsureUsNodeAndBroadcastAsync(showToastOnSwitch: false);
                    report["usRegion"] = SerializeUsStatus(usSt);
                    if (!usSt.IsUs)
                        throw new InvalidOperationException("US Node Lock failed: " + usSt.ErrorMessage);
                    usGuardOk = usSt.IsUs;

                    await RefreshTikTokLoginStateAsync();
                    report["embeddedLoggedIn"] = _isTikTokLoggedIn;

                    NavigateTikTokRaw(TikTokEngine.SiteOrigin + "/login");
                    loginPageReachable = false;
                    string loginPageTitle = "";
                    for (int i = 0; i < 24; i++)
                    {
                        await Task.Delay(400);
                        var lp = await EvaluateWebViewObjectAsync(
                            "(function(){return {href:location.href,title:document.title||'',len:(document.body?.innerText||'').length,hasForm:!!document.querySelector('#loginContainer,[data-e2e*=\"login\"],form,input')};})()",
                            CancellationToken.None);
                        if (lp != null)
                        {
                            loginPageTitle = JsonUtil.GetString(lp, "title");
                            string href = JsonUtil.GetString(lp, "href");
                            if (JsonUtil.GetBool(lp, "hasForm", false) ||
                                loginPageTitle.IndexOf("Log in", StringComparison.OrdinalIgnoreCase) >= 0 ||
                                (_isTikTokLoggedIn && href.IndexOf("tiktok.com", StringComparison.OrdinalIgnoreCase) >= 0 && JsonUtil.GetInt(lp, "len", 0) > 20))
                            {
                                loginPageReachable = true;
                                break;
                            }
                        }
                    }
                    report["usLoginPageReachable"] = loginPageReachable;
                    report["usLoginPageTitle"] = loginPageTitle;
                }
                else
                {
                    if (detectedPlatform == PlatformNames.Douyin || detectedPlatform == PlatformNames.Xiaohongshu)
                    {
                        for (int i = 0; i < 40 && _domesticExtractorWebView?.CoreWebView2 == null; i++)
                            await Task.Delay(250);
                    }
                    PlatformDecisionResult netDecision = await PlatformNetworkManager.DecideAndVerifyAsync(
                        detectedPlatform,
                        _settings,
                        _usProxyRelay,
                        _isTikTokLoggedIn,
                        CancellationToken.None);
                    report["networkDecision"] = netDecision.ToDictionary();
                    report["loginFreeMode"] = true;
                }

                // 2. Parse Catalog
                DramaCatalog catalog = await ReadCatalogFlowAsync(opts.DramaUrl, detectedPlatform);
                if (catalog == null || catalog.Episodes.Count == 0)
                    throw new InvalidOperationException("Catalog read returned 0 episodes: " + _lastCatalogError);

                report["dramaId"] = catalog.DramaId;
                report["title"] = catalog.Title;
                report["isSingleVideo"] = catalog.IsSingleVideo;
                report["totalEpisodes"] = catalog.TotalEpisodes;
                report["catalogEpisodeCount"] = catalog.Episodes.Count;
                report["unlockedEpisodeCount"] = catalog.Episodes.Values.Count(ep => !ep.IsLocked);
                report["lockedEpisodeCount"] = catalog.Episodes.Values.Count(ep => ep.IsLocked);
                report["sampleCatalogDurations"] = catalog.Episodes.OrderBy(kv => kv.Key).Take(10)
                    .Select(kv => string.Format("EP{0}:{1}s", kv.Key, Math.Round(kv.Value.Duration, 1))).ToList();

                // 3. Download Requested Items (if DefaultSelectedEpisodes is specified on large collections, use it; otherwise all items up to 8 for fast multi-platform E2E or all for TikTok)
                List<int> targetEpisodes = (catalog.DefaultSelectedEpisodes != null && catalog.DefaultSelectedEpisodes.Count > 0)
                    ? catalog.DefaultSelectedEpisodes.OrderBy(k => k).ToList()
                    : catalog.Episodes.Keys.OrderBy(k => k).ToList();

                var (savedCount, failedCount) = await RunBatchDownloadAsync(targetEpisodes);

                string dramaFolder = _settings.ResolveDramaFolder(catalog);
                report["dramaFolder"] = dramaFolder;
                report["savedCount"] = savedCount;
                report["failedCount"] = failedCount;

                // 4. Audit EVERY downloaded MP4 with FFmpeg probe + SHA-256 uniqueness
                var episodeAudits = new List<Dictionary<string, object>>();
                var uniqueHashes = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                int verifiedValidCount = 0;
                int duplicateHashCount = 0;
                long totalBytes = 0;

                foreach (int epNum in targetEpisodes)
                {
                    string fileName = _settings.ResolveEpisodeFileName(catalog, epNum);
                    string filePath = Path.Combine(dramaFolder, fileName);
                    var row = new Dictionary<string, object>
                    {
                        ["episode"] = epNum,
                        ["fileName"] = fileName,
                        ["catalogDuration"] = Math.Round(catalog.Episodes[epNum].Duration, 2),
                        ["exists"] = File.Exists(filePath)
                    };

                    if (File.Exists(filePath))
                    {
                        long len = new FileInfo(filePath).Length;
                        totalBytes += len;
                        string sha = TikTokEngine.ComputeFileSha256(filePath);
                        bool isUnique = uniqueHashes.Add(sha);
                        if (!isUnique) duplicateHashCount++;

                        MediaProbeResult probe = await FfmpegProcessor.ProbeFileAsync(filePath, CancellationToken.None);
                        double expDur = (detectedPlatform == PlatformNames.Hongguo || detectedPlatform == PlatformNames.Douyin || detectedPlatform == PlatformNames.Xiaohongshu)
                            ? 0
                            : catalog.Episodes[epNum].Duration;
                        bool allowSilent = detectedPlatform == PlatformNames.Xiaohongshu;
                        await FfmpegProcessor.VerifyMp4Async(filePath, expDur, allowLonger: true, CancellationToken.None, allowSilentVideo: allowSilent);

                        row["sizeBytes"] = len;
                        row["sha256"] = sha;
                        row["uniqueHash"] = isUnique;
                        row["hasVideo"] = probe.HasVideo;
                        row["hasAudio"] = probe.HasAudio;
                        row["resolution"] = probe.ResolutionLabel;
                        row["videoCodec"] = probe.VideoCodec;
                        row["actualDuration"] = Math.Round(probe.DurationSec, 2);

                        if (probe.HasVideo && (probe.HasAudio || allowSilent) && isUnique && len > 10000)
                            verifiedValidCount++;
                    }
                    episodeAudits.Add(row);
                }

                swTotal.Stop();
                bool allPassed = usGuardOk &&
                                 loginPageReachable &&
                                 failedCount == 0 &&
                                 verifiedValidCount == targetEpisodes.Count &&
                                 duplicateHashCount == 0;

                report["verifiedValidCount"] = verifiedValidCount;
                report["duplicateHashCount"] = duplicateHashCount;
                report["totalBytes"] = totalBytes;
                report["elapsedSeconds"] = Math.Round(swTotal.Elapsed.TotalSeconds, 2);
                report["allPassed"] = allPassed;
                report["episodes"] = episodeAudits;
            }
            catch (Exception ex)
            {
                swTotal.Stop();
                report["allPassed"] = false;
                report["fatalError"] = ex.ToString();
                report["elapsedSeconds"] = Math.Round(swTotal.Elapsed.TotalSeconds, 2);
            }
            finally
            {
                try
                {
                    if (!string.IsNullOrWhiteSpace(opts.ReportJsonPath))
                    {
                        Directory.CreateDirectory(Path.GetDirectoryName(opts.ReportJsonPath));
                        File.WriteAllText(opts.ReportJsonPath, JsonUtil.Serialize(report), new UTF8Encoding(false));
                    }
                }
                catch { }
                Close();
            }
        }

        private async Task RunUiPreviewCaptureAndExitAsync()
        {
            try
            {
                for (int i = 0; i < 40 && _uiWebView?.CoreWebView2 == null; i++)
                    await Task.Delay(200);
                await Task.Delay(1400);

                if (_uiWebView?.CoreWebView2 != null)
                {
                    await _uiWebView.CoreWebView2.ExecuteScriptAsync("(function(){ var b=document.getElementById('btnCloseHomePortal'); if(b) b.click(); var m=document.getElementById('homePortalModal'); if(m) m.hidden=true; })()");
                    await Task.Delay(350);
                }

                if (!string.IsNullOrWhiteSpace(CaptureInputOnly) && _uiWebView?.CoreWebView2 != null)
                {
                    string js = string.Format(
                        "(function(){{ var el=document.getElementById('inputLink'); if(el){{ el.value={0}; el.dispatchEvent(new Event('input')); }} }})()",
                        JsonUtil.Serialize(CaptureInputOnly));
                    await _uiWebView.CoreWebView2.ExecuteScriptAsync(js);
                    await Task.Delay(600);
                }

                if (!string.IsNullOrWhiteSpace(CaptureParseUrl))
                {
                    if (_uiWebView?.CoreWebView2 != null)
                    {
                        string js = string.Format(
                            "(function(){{ var b=document.querySelector('#platformTabs [data-platform=\"hongguo\"]'); if(b && {0}.indexOf('红果')>=0) b.click(); var el=document.getElementById('inputLink'); if(el){{ el.value={0}; el.dispatchEvent(new Event('input')); }} }})()",
                            JsonUtil.Serialize(CaptureParseUrl));
                        await _uiWebView.CoreWebView2.ExecuteScriptAsync(js);
                        await Task.Delay(300);
                    }
                    await ReadCatalogFlowAsync(CaptureParseUrl, _activeSelectedPlatform);
                    await Task.Delay(2600);
                }

                int totalW = Math.Max(300, _split.ClientSize.Width);
                int totalH = Math.Max(300, _split.ClientSize.Height);
                using (var composite = new Bitmap(totalW, totalH))
                using (var g = Graphics.FromImage(composite))
                {
                    g.Clear(Color.FromArgb(9, 11, 16));
                    if (_uiWebView?.CoreWebView2 != null)
                    {
                        using (var ms = new MemoryStream())
                        {
                            await _uiWebView.CoreWebView2.CapturePreviewAsync(CoreWebView2CapturePreviewImageFormat.Png, ms);
                            ms.Position = 0;
                            using (var img = Image.FromStream(ms))
                            {
                                g.DrawImage(img, new Rectangle(0, 0, _split.Panel1.Width, totalH));
                            }
                        }
                    }

                    if (!_split.Panel2Collapsed)
                    {
                        int x2 = _split.SplitterDistance + _split.SplitterWidth;
                        int w2 = Math.Max(100, totalW - x2);
                        int barH = _browserBarWebView != null ? _browserBarWebView.Height : 44;
                        if (_browserBarWebView?.CoreWebView2 != null)
                        {
                            using (var msBar = new MemoryStream())
                            {
                                await _browserBarWebView.CoreWebView2.CapturePreviewAsync(CoreWebView2CapturePreviewImageFormat.Png, msBar);
                                msBar.Position = 0;
                                using (var imgBar = Image.FromStream(msBar))
                                {
                                    g.DrawImage(imgBar, new Rectangle(x2, 0, w2, barH));
                                }
                            }
                        }
                        WebView2 activeWv = (_isDomesticBrowserActive && _domesticWebView != null && _domesticWebView.Visible) ? _domesticWebView : _tiktokWebView;
                        if (activeWv?.CoreWebView2 != null)
                        {
                            using (var msPage = new MemoryStream())
                            {
                                await activeWv.CoreWebView2.CapturePreviewAsync(CoreWebView2CapturePreviewImageFormat.Png, msPage);
                                msPage.Position = 0;
                                using (var imgPage = Image.FromStream(msPage))
                                {
                                    g.DrawImage(imgPage, new Rectangle(x2, barH, w2, Math.Max(60, totalH - barH)));
                                }
                            }
                        }
                    }

                    Directory.CreateDirectory(Path.GetDirectoryName(CaptureUiPngPath));
                    composite.Save(CaptureUiPngPath, System.Drawing.Imaging.ImageFormat.Png);
                }
            }
            catch (Exception ex)
            {
                try { File.WriteAllText(CaptureUiPngPath + ".err.txt", ex.ToString(), Encoding.UTF8); } catch { }
            }
            finally
            {
                Close();
            }
        }
    }
}
