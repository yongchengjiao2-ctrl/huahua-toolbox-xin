using System;
using System.Collections.Generic;
using System.Drawing;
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

        private readonly CoreWebView2Environment env;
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
            Action<bool, List<Dictionary<string, object>>, string, string> done)
        {
            env = environment;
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
            bar.Controls.Add(doneBtn);

            Controls.Add(view);
            Controls.Add(bar);

            Shown += delegate { ObserveTask(InitAsync()); };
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

        private async Task InitAsync()
        {
            await view.EnsureCoreWebView2Async(env);
            view.CoreWebView2.Settings.AreDevToolsEnabled = false;
            view.CoreWebView2.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs e)
            {
                // 第三方登录弹窗留在本窗口里完成
                e.Handled = true;
                try { view.CoreWebView2.Navigate(e.Uri); } catch { }
            };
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
            view.CoreWebView2.Navigate(pageUrl ?? info.LoginUrl);
        }

        /// <summary>登录凭证换新并稳定下来后自动完成，不用用户判断什么时候算登录好了。</summary>
        private async Task WatchLoginAsync()
        {
            if (finished || collecting) return;
            List<Dictionary<string, object>> cookies = await CollectCookiesAsync();
            string login = PlatformLoginRules.Fingerprint(platformKey, cookies);
            bool fresh = login.Length > 0 && login != knownLogin && LoginState(cookies) == PlatformLoginRules.Valid;
            if (fresh && login == seenLogin) await FinishAsync(true, false);
            seenLogin = fresh ? login : "";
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
                    tip.Text = "正在确认登录…";
                    for (int i = 0; i < 8 && state != PlatformLoginRules.Valid && !closeAsked; i++)
                    {
                        await Task.Delay(600);
                        cookies = await CollectCookiesAsync();
                        state = LoginState(cookies);
                    }
                    doneBtn.Enabled = true;
                    if (state != PlatformLoginRules.Valid && !closeAsked)
                    {
                        tip.Text = "还没有检测到登录。请在下方登录 " + info.Label + " 账号，看到自己的头像后再点「完成登录」";
                        tip.ForeColor = Color.FromArgb(255, 107, 87);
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
                watch.Dispose();
                view.Dispose();
            }
            base.Dispose(disposing);
        }
    }
}
