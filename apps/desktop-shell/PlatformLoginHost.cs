using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Web.Script.Serialization;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// 主流视频下载：在客户端里登录视频平台，登录完成后把该平台的登录信息交给下载器使用。
    /// 只认白名单里的平台与域名，登录信息只回传给发起请求的页面。
    /// </summary>
    internal sealed class PlatformLoginForm : Form
    {
        private sealed class PlatformInfo
        {
            public string Label;
            public string LoginUrl;
            public string[] CookieUrls;
        }

        private static readonly Dictionary<string, PlatformInfo> Platforms = new Dictionary<string, PlatformInfo>(StringComparer.OrdinalIgnoreCase)
        {
            { "tiktok", new PlatformInfo { Label = "TikTok", LoginUrl = "https://www.tiktok.com/login", CookieUrls = new[] { "https://www.tiktok.com", "https://tiktok.com" } } },
            { "bilibili", new PlatformInfo { Label = "哔哩哔哩", LoginUrl = "https://www.bilibili.com/", CookieUrls = new[] { "https://www.bilibili.com", "https://api.bilibili.com", "https://b23.tv" } } },
            { "hongguo", new PlatformInfo { Label = "红果短剧", LoginUrl = "https://www.hongguoduanju.com/", CookieUrls = new[] { "https://www.hongguoduanju.com", "https://novelquickapp.com" } } },
            { "xiaohongshu", new PlatformInfo { Label = "小红书", LoginUrl = "https://www.xiaohongshu.com/", CookieUrls = new[] { "https://www.xiaohongshu.com", "https://xhslink.com" } } },
            { "douyin", new PlatformInfo { Label = "抖音", LoginUrl = "https://www.douyin.com/", CookieUrls = new[] { "https://www.douyin.com", "https://douyin.com" } } },
        };

        public static bool IsSupported(string platform)
        {
            return !string.IsNullOrEmpty(platform) && Platforms.ContainsKey(platform);
        }

        private CoreWebView2Environment env;
        private readonly string dataRoot;
        private readonly Button retryBtn;
        private readonly Button networkBtn;
        private int proxyPort;
        private readonly Panel browserArea = new Panel { Dock = DockStyle.Fill };
        private readonly Color normalText;
        private readonly string defaultTip;
        private WebView2 popup;
        private bool checking;
        private bool loading;
        private bool navigationFailed;
        private int navigationSerial;
        private int emptyChecks;
        private bool retriedBlank;
        private DateTime loadStarted;
        private string routeName = "系统网络";
        private bool IsTikTokLogin { get { return platformKey == "tiktok" && pageUrl == null; } }
        private WebView2 ActiveView { get { return popup ?? view; } }
        private readonly PlatformInfo info;
        private readonly string platformKey;
        private readonly Action<bool, List<Dictionary<string, object>>, string, string> onDone;
        private readonly bool renew;
        private readonly Label tip;
        private readonly Button doneBtn;
        private readonly Timer watch = new Timer { Interval = 1500 };
        private string knownLogin = "";
        private string seenLogin = "";
        private readonly WebView2 view = new WebView2 { Dock = DockStyle.Fill };
        private readonly string pageUrl;
        private bool finished;

        private bool IsPlatformPage(string raw)
        {
            Uri uri;
            if (!Uri.TryCreate(raw, UriKind.Absolute, out uri) || uri.Scheme != "https" || !uri.IsDefaultPort || uri.UserInfo.Length != 0) return false;
            foreach (string allowed in info.CookieUrls)
            {
                string host = new Uri(allowed).Host;
                if (host.StartsWith("www.")) host = host.Substring(4);
                if (uri.Host == host || uri.Host.EndsWith("." + host, StringComparison.OrdinalIgnoreCase)) return true;
            }
            return false;
        }
        private bool collecting;
        private bool closeAsked;

        /// <param name="renewLogin">原来的登录已失效：先清掉旧凭证，让用户真正重新登录</param>
        /// <param name="done">成功与否、cookie、网页识别到的视频、没成功的原因</param>
        public PlatformLoginForm(CoreWebView2Environment environment, string platform, Icon icon, bool dark, string link, bool renewLogin,
            Action<bool, List<Dictionary<string, object>>, string, string> done, string localDataRoot = null)
        {
            env = environment;
            dataRoot = localDataRoot;
            platformKey = platform.ToLowerInvariant();
            info = Platforms[platformKey];
            onDone = done;
            renew = renewLogin;
            pageUrl = IsPlatformPage(link) ? link : null;

            Color bg = dark ? Color.FromArgb(20, 18, 24) : Color.FromArgb(250, 248, 244);
            Color fg = dark ? Color.FromArgb(235, 230, 225) : Color.FromArgb(40, 34, 30);
            Text = (pageUrl == null ? "登录 " : "网页识别 · ") + info.Label;
            StartPosition = FormStartPosition.CenterScreen;
            Size = new Size(1040, 760);
            MinimumSize = new Size(720, 560);
            BackColor = bg;
            if (icon != null) Icon = icon;

            var bar = new Panel { Dock = DockStyle.Top, Height = 52, BackColor = bg, Padding = new Padding(16, 10, 16, 10) };
            tip = new Label
            {
                Text = pageUrl != null ? "播放目标视频后点击识别。分段播放时将使用本机登录状态重新扫描。" : "在下方登录你的 " + info.Label + " 账号，登录成功后点右侧「完成登录」",
                AutoSize = false,
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = fg,
                Font = new Font("Microsoft YaHei UI", 10f),
            };
            defaultTip = tip.Text;
            normalText = fg;
            retryBtn = new Button
            {
                Text = "重新加载", Dock = DockStyle.Right, Width = 100,
                FlatStyle = FlatStyle.Flat, BackColor = bg, ForeColor = fg,
                Font = new Font("Microsoft YaHei UI", 9.5f), Cursor = Cursors.Hand,
                Visible = IsTikTokLogin, Enabled = false,
            };
            retryBtn.FlatAppearance.BorderSize = 0;
            retryBtn.Click += delegate
            {
                if (popup != null) { ClosePopup(); return; }
                retriedBlank = false;
                RestartLogin();
            };
            networkBtn = new Button
            {
                Text = "代理设置", Dock = DockStyle.Right, Width = 90, Visible = false,
                FlatStyle = FlatStyle.Flat, BackColor = bg, ForeColor = fg,
                Font = new Font("Microsoft YaHei UI", 9.5f), Cursor = Cursors.Hand,
            };
            networkBtn.FlatAppearance.BorderSize = 0;
            networkBtn.Click += delegate
            {
                if (finished || collecting) return;
                finished = true;
                watch.Stop();
                try { onDone(false, new List<Dictionary<string, object>>(), "", "tiktok_network"); } catch { }
                Close();
            };
            doneBtn = new Button
            {
                Text = pageUrl == null ? "完成登录" : "识别当前视频",
                Dock = DockStyle.Right,
                Width = 120,
                FlatStyle = FlatStyle.Flat,
                BackColor = Color.FromArgb(255, 140, 66),
                ForeColor = Color.White,
                Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Bold),
                Cursor = Cursors.Hand,
            };
            doneBtn.FlatAppearance.BorderSize = 0;
            doneBtn.Click += delegate { ObserveTask(FinishAsync(true, false)); };
            bar.Controls.Add(tip);
            bar.Controls.Add(networkBtn);
            bar.Controls.Add(retryBtn);
            bar.Controls.Add(doneBtn);

            browserArea.Controls.Add(view);
            Controls.Add(browserArea);
            Controls.Add(bar);

            doneBtn.Enabled = false;
            Shown += async delegate
            {
                try { await InitAsync(); }
                catch
                {
                    if (!finished && !IsDisposed)
                        ShowTip(IsTikTokLogin ? "登录窗口启动失败，请检查 TikTok 代理设置并重新打开窗口。" : "登录窗口启动失败，请关闭后重试。", true);
                }
            };
            FormClosing += delegate(object s, FormClosingEventArgs e)
            {
                if (finished) return;
                // 直接关窗也尝试带走登录信息（用户常常登录完就关掉）
                e.Cancel = true;
                closeAsked = true;
                ObserveTask(FinishAsync(pageUrl == null, true));
            };
        }

        private static void ObserveTask(Task t)
        {
            t.ContinueWith(x => { var ignored = x.Exception; }, TaskContinuationOptions.OnlyOnFaulted);
        }

        private void ShowTip(string text, bool error = false)
        {
            if (finished || IsDisposed) return;
            networkBtn.Visible = IsTikTokLogin && error;
            tip.Text = text;
            tip.ForeColor = error ? Color.FromArgb(219, 83, 49) : normalText;
        }

        private async Task UseTikTokProxyAsync()
        {
            if (platformKey != "tiktok" || string.IsNullOrEmpty(dataRoot)) return;
            string path = Path.Combine(dataRoot, "data", "tiktok-proxy.json");
            if (!File.Exists(path)) return;
            if (new FileInfo(path).Length > 4096) throw new InvalidDataException();
            var settings = new JavaScriptSerializer().Deserialize<Dictionary<string, object>>(File.ReadAllText(path));
            object raw;
            string proxy;
            if (settings == null || !settings.TryGetValue("address", out raw) || !(raw is string) ||
                !PlatformLoginRules.TryProxyAddress((string)raw, out proxy)) throw new InvalidDataException();
            if (proxy.Length == 0) return;

            // 不改变工具箱、其他登录平台或系统代理。不同代理不能共用已启动的 WebView2 浏览器进程。
            string folder;
            using (var sha = System.Security.Cryptography.SHA256.Create())
            {
                folder = BitConverter.ToString(sha.ComputeHash(System.Text.Encoding.UTF8.GetBytes(proxy))).Replace("-", "").Substring(0, 20);
            }
            var options = new CoreWebView2EnvironmentOptions { AdditionalBrowserArguments = "--proxy-server=" + proxy };
            env = await CoreWebView2Environment.CreateAsync(null, Path.Combine(dataRoot, "webview-tiktok", folder), options);
            proxyPort = new Uri(proxy).Port;
            routeName = "TikTok 代理（端口 " + proxyPort + "）";
        }

        private async Task InitAsync()
        {
            await UseTikTokProxyAsync();
            if (finished || IsDisposed) return;
            await view.EnsureCoreWebView2Async(env);
            if (finished || IsDisposed) return;
            ConfigureBrowser(view);
            if (pageUrl == null)
            {
                if (renew)
                {
                    string[] names = PlatformLoginRules.RenewCookies(platformKey);
                    foreach (string u in info.CookieUrls)
                        foreach (CoreWebView2Cookie c in await view.CoreWebView2.CookieManager.GetCookiesAsync(u))
                            if (Array.IndexOf(names, c.Name) >= 0) view.CoreWebView2.CookieManager.DeleteCookie(c);
                }
                if (PlatformLoginRules.CanAutoFinish(platformKey))
                {
                    knownLogin = PlatformLoginRules.Fingerprint(platformKey, await CollectCookiesAsync());
                    watch.Tick += delegate { ObserveTask(WatchLoginAsync()); };
                    watch.Start();
                }
            }
            if (finished || IsDisposed) return;
            doneBtn.Enabled = true;
            retryBtn.Enabled = true;
            view.CoreWebView2.Navigate(pageUrl ?? info.LoginUrl);
        }

        private void ConfigureBrowser(WebView2 browser)
        {
            var core = browser.CoreWebView2;
            core.Settings.AreDevToolsEnabled = false;
            if (!IsTikTokLogin)
            {
                core.NewWindowRequested += delegate(object sender, CoreWebView2NewWindowRequestedEventArgs e)
                {
                    e.Handled = true;
                    if (PlatformLoginRules.AllowLoginNavigation(e.Uri) && e.Uri != "about:blank")
                        try { core.Navigate(e.Uri); } catch { }
                };
                return;
            }
            core.NewWindowRequested += OpenLoginPopup;
            core.WindowCloseRequested += delegate
            {
                if (browser == popup && !IsDisposed && !finished) BeginInvoke(new Action(ClosePopup));
            };
            ulong current = 0;
            core.NavigationStarting += delegate(object sender, CoreWebView2NavigationStartingEventArgs e)
            {
                if (!PlatformLoginRules.AllowLoginNavigation(e.Uri))
                {
                    e.Cancel = true;
                    if (browser == ActiveView) ShowTip("登录页请求了不支持的地址，请返回 TikTok 登录。", true);
                    return;
                }
                if (browser != ActiveView || finished) return;
                current = e.NavigationId;
                BeginNavigation();
                if (!collecting) ShowTip("正在加载登录页 · " + routeName);
            };
            core.NavigationCompleted += delegate(object sender, CoreWebView2NavigationCompletedEventArgs e)
            {
                if (browser != ActiveView || current != e.NavigationId || finished) return;
                loading = false;
                if (!e.IsSuccess && e.WebErrorStatus == CoreWebView2WebErrorStatus.OperationCanceled) return;
                if (!e.IsSuccess || e.HttpStatusCode >= 400)
                {
                    navigationFailed = true;
                    var code = e.HttpStatusCode >= 400 ? "HTTP " + e.HttpStatusCode : e.WebErrorStatus.ToString();
                    if (proxyPort > 0 && e.HttpStatusCode == 0)
                        ShowTip("无法连接，请检查代理端口 " + proxyPort + " 是否可用（" + code + "）。", true);
                    else
                        ShowTip("加载失败（" + code + "），请检查" + routeName + "。", true);
                    return;
                }
                if (collecting) return;
                Uri uri;
                if (!IsPlatformPage(core.Source) && Uri.TryCreate(core.Source, UriKind.Absolute, out uri) && uri.Scheme == "https")
                    ShowTip("正在 " + uri.Host + " 验证，请确认网址后继续。");
                else ShowTip(defaultTip);
            };
            core.ProcessFailed += delegate(object sender, CoreWebView2ProcessFailedEventArgs e)
            {
                if (browser != ActiveView || finished) return;
                if (e.ProcessFailedKind == CoreWebView2ProcessFailedKind.BrowserProcessExited)
                {
                    navigationFailed = true;
                    retryBtn.Enabled = false;
                    ShowTip("登录浏览器已退出，请关闭本窗口后重新打开。", true);
                }
                if (e.ProcessFailedKind == CoreWebView2ProcessFailedKind.RenderProcessExited ||
                    e.ProcessFailedKind == CoreWebView2ProcessFailedKind.RenderProcessUnresponsive)
                {
                    navigationFailed = true;
                    ShowTip("登录页没有响应，请重新加载或返回登录。", true);
                }
            };
        }

        private void BeginNavigation()
        {
            navigationSerial++;
            loading = true;
            loadStarted = DateTime.UtcNow;
            navigationFailed = false;
            emptyChecks = 0;
        }

        // 不能把 about:blank 直接导航到主页面。第三方验证在原窗口和弹窗间依赖 opener、postMessage 与 close。
        private async void OpenLoginPopup(object sender, CoreWebView2NewWindowRequestedEventArgs e)
        {
            if (popup != null || finished || (!string.IsNullOrEmpty(e.Uri) && !PlatformLoginRules.AllowLoginNavigation(e.Uri)))
            {
                e.Handled = true;
                return;
            }
            var deferral = e.GetDeferral();
            var next = new WebView2 { Dock = DockStyle.Fill };
            try
            {
                popup = next;
                BeginNavigation();
                retryBtn.Text = "返回登录";
                browserArea.Controls.Add(next);
                next.BringToFront();
                await next.EnsureCoreWebView2Async(env);
                if (finished || next != popup || next.IsDisposed) { e.Handled = true; return; }
                ConfigureBrowser(next);
                e.NewWindow = next.CoreWebView2;
            }
            catch
            {
                if (!IsDisposed && !finished && popup == next)
                {
                    ClosePopup();
                    ShowTip("验证页打开失败，请再试一次。", true);
                }
                try { e.Handled = true; } catch { }
            }
            finally { try { deferral.Complete(); } catch { } }
        }

        private void ClosePopup()
        {
            if (popup == null || finished || IsDisposed) return;
            var old = popup;
            popup = null;
            navigationSerial++;
            loading = navigationFailed = false;
            emptyChecks = 0;
            browserArea.Controls.Remove(old);
            old.Dispose();
            retryBtn.Text = "重新加载";
            view.BringToFront();
            view.Focus();
            ShowTip(defaultTip);
        }

        private void RestartLogin()
        {
            if (finished || IsDisposed || popup != null) return;
            try
            {
                // 只请求已知的登录入口，不刷新或重发密码表单，不清 Cookie。
                view.CoreWebView2.Navigate(info.LoginUrl);
            }
            catch { ShowTip("登录页无法加载，请关闭本窗口后重试。", true); }
        }

        // 只返回页面是否为空，不读取输入框内容、验证信息或重定向参数。
        private const string EmptyPageScript = @"(() => {
            const b = document.body;
            if (!b || document.readyState === 'loading') return false;
            if (b.innerText.trim()) return false;
            return ![...b.querySelectorAll('input,button,iframe,video,canvas,img,svg,form,[role=dialog],[role=button]')].some(el => {
                const box = el.getBoundingClientRect();
                return box.width > 4 && box.height > 4 && getComputedStyle(el).visibility !== 'hidden';
            });
        })()";

        private async Task CheckEmptyPageAsync(bool loggedIn)
        {
            if (loading)
            {
                if ((DateTime.UtcNow - loadStarted).TotalSeconds >= 20)
                    ShowTip("登录页响应较慢，请检查" + routeName + "，或返回登录。", true);
                return;
            }
            if (navigationFailed) return;
            var browser = ActiveView;
            var core = browser.CoreWebView2;
            if (core == null || (browser == view && !IsPlatformPage(core.Source) && core.Source != "about:blank")) return;
            int serial = navigationSerial;
            var check = core.ExecuteScriptAsync(EmptyPageScript);
            if (await Task.WhenAny(check, Task.Delay(2000)) != check)
            {
                ObserveTask(check);
                if (serial == navigationSerial) ShowTip("登录页暂时没有响应，请稍候或重新加载。", true);
                return;
            }
            var empty = await check;
            if (finished || collecting || serial != navigationSerial || browser != ActiveView) return;
            if (empty != "true") { emptyChecks = 0; return; }
            if (++emptyChecks < 5) return;
            if (loggedIn) { ShowTip("已检测到登录，可以点击「完成登录」。"); return; }
            if (popup != null) { ShowTip("验证页未显示，等待验证或点击「返回登录」。", true); return; }
            if (!retriedBlank)
            {
                retriedBlank = true;
                RestartLogin();
                return;
            }
            ShowTip("登录页仍为空白，请检查" + routeName + "后点击「重新加载」。", true);
        }

        private async Task WatchLoginAsync()
        {
            if (finished || collecting || checking) return;
            checking = true;
            try
            {
                var cookies = await CollectCookiesAsync();
                if (finished || collecting || IsDisposed) return;
                string login = PlatformLoginRules.Fingerprint(platformKey, cookies);
                bool valid = login.Length > 0 && LoginState(cookies) == PlatformLoginRules.Valid;
                bool fresh = valid && login != knownLogin;
                if (fresh && login == seenLogin) { await FinishAsync(true, false); return; }
                seenLogin = fresh ? login : "";
                if (IsTikTokLogin && !fresh) await CheckEmptyPageAsync(valid);
            }
            finally { checking = false; }
        }

        private string LoginState(List<Dictionary<string, object>> cookies)
        {
            double now = (DateTime.UtcNow - new DateTime(1970, 1, 1, 0, 0, 0, DateTimeKind.Utc)).TotalSeconds;
            return PlatformLoginRules.State(platformKey, cookies, now);
        }

        private async Task<List<Dictionary<string, object>>> CollectCookiesAsync()
        {
            var cookies = new List<Dictionary<string, object>>();
            var seen = new HashSet<string>();
            foreach (string u in info.CookieUrls)
            {
                List<CoreWebView2Cookie> list;
                try { list = await view.CoreWebView2.CookieManager.GetCookiesAsync(u); }
                catch { continue; }
                foreach (CoreWebView2Cookie c in list)
                {
                    if (!seen.Add(c.Domain + "|" + c.Path + "|" + c.Name)) continue;
                    double expires = 0;
                    if (!c.IsSession)
                    {
                        expires = (c.Expires.ToUniversalTime() - new DateTime(1970, 1, 1, 0, 0, 0, DateTimeKind.Utc)).TotalSeconds;
                    }
                    cookies.Add(new Dictionary<string, object>
                    {
                        { "name", c.Name },
                        { "value", c.Value },
                        { "domain", c.Domain },
                        { "path", c.Path },
                        { "expires", expires },
                        { "secure", c.IsSecure },
                        { "httpOnly", c.IsHttpOnly },
                    });
                }
            }
            return cookies;
        }

        private async Task FinishAsync(bool collect, bool closing)
        {
            if (finished || collecting) return;
            collecting = true;
            try { await FinishCoreAsync(collect, closing); }
            finally { collecting = false; }
        }

        private async Task FinishCoreAsync(bool collect, bool closing)
        {
            string media = "";
            if (collect && pageUrl != null && view.CoreWebView2 != null && IsPlatformPage(view.CoreWebView2.Source))
            {
                try
                {
                    string raw = await view.CoreWebView2.ExecuteScriptAsync(
                        @"(() => { const videos = [...document.querySelectorAll('video')].filter(v => v.readyState >= 2 && v.offsetWidth > 0);
                        const v = videos.find(v => !v.paused) || videos.find(v => v.currentTime > 0);
                        return v ? v.currentSrc : ''; })()");
                    string result = new System.Web.Script.Serialization.JavaScriptSerializer().Deserialize<string>(raw);
                    Uri uri;
                    if (Uri.TryCreate(result, UriKind.Absolute, out uri) && uri.Scheme == "https" && uri.UserInfo.Length == 0)
                        media = result;
                }
                catch { } // A blob player needs the platform extractor.
            }
            var cookies = new List<Dictionary<string, object>>();
            bool ready = collect && view.CoreWebView2 != null;
            if (ready) cookies = await CollectCookiesAsync();
            bool ok = cookies.Count > 0 || media.Length > 0;
            string reason = "";
            if (pageUrl == null && PlatformLoginRules.SessionRequired(platformKey))
            {
                string state = LoginState(cookies);
                if (ready && !closing && state != PlatformLoginRules.Valid)
                {
                    // 刚点完登录时凭证可能还没写进来，等几秒再下结论
                    doneBtn.Enabled = false;
                    if (!navigationFailed) ShowTip("正在确认登录…");
                    for (int i = 0; i < 8 && state != PlatformLoginRules.Valid && !closeAsked; i++)
                    {
                        await Task.Delay(600);
                        cookies = await CollectCookiesAsync();
                        state = LoginState(cookies);
                    }
                    doneBtn.Enabled = true;
                    if (state != PlatformLoginRules.Valid && !closeAsked)
                    {
                        if (!navigationFailed)
                            ShowTip(IsTikTokLogin ? "还未检测到登录，请完成验证。如果页面空白，可点击「重新加载」。"
                                : "还没有检测到登录。请在下方登录 " + info.Label + " 账号，看到自己的头像后再点「完成登录」", true);
                        return;
                    }
                }
                ok = state == PlatformLoginRules.Valid;
                if (!ok)
                {
                    reason = state;
                    cookies.Clear();
                }
            }
            finished = true;
            watch.Stop();
            try { onDone(ok, cookies, media, reason); } catch { }
            Close();
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                finished = true;
                watch.Dispose();
                view.Dispose();
            }
            base.Dispose(disposing);
        }
    }
}
