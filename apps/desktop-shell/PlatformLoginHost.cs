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
        private readonly Action<bool, List<Dictionary<string, object>>, string> onDone;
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

        public PlatformLoginForm(CoreWebView2Environment environment, string platform, Icon icon, bool dark, string link,
            Action<bool, List<Dictionary<string, object>>, string> done)
        {
            env = environment;
            platformKey = platform.ToLowerInvariant();
            info = Platforms[platformKey];
            onDone = done;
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
            var tip = new Label
            {
                Text = pageUrl != null ? "播放目标视频后点击识别。分段播放时将使用本机登录状态重新扫描。" : "在下方登录你的 " + info.Label + " 账号，登录成功后点右侧「完成登录」",
                AutoSize = false,
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = fg,
                Font = new Font("Microsoft YaHei UI", 10f),
            };
            var doneBtn = new Button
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
            doneBtn.Click += delegate { ObserveTask(FinishAsync(true)); };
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
                ObserveTask(FinishAsync(pageUrl == null));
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
            view.CoreWebView2.Navigate(pageUrl ?? info.LoginUrl);
        }

        private async Task FinishAsync(bool collect)
        {
            if (finished || collecting) return;
            collecting = true;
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
            if (collect && view.CoreWebView2 != null)
            {
                var seen = new HashSet<string>();
                foreach (string u in info.CookieUrls)
                {
                    List<CoreWebView2Cookie> list;
                    try { list = await view.CoreWebView2.CookieManager.GetCookiesAsync(u); }
                    catch { continue; }
                    foreach (CoreWebView2Cookie c in list)
                    {
                        string key = c.Domain + "|" + c.Path + "|" + c.Name;
                        if (!seen.Add(key)) continue;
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
            }
            finished = true;
            try { onDone(cookies.Count > 0 || media.Length > 0, cookies, media); } catch { }
            Close();
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing) view.Dispose();
            base.Dispose(disposing);
        }
    }
}
