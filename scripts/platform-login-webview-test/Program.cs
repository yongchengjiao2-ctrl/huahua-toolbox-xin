// Windows 回归测试。每次使用全新临时目录。默认拦截全部页面请求，不接触实际平台或个人登录状态。
using System;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Threading.Tasks;
using System.Windows.Forms;
using HuahuaToolboxV6;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

static class Program
{
    private static int result = 1;
    [STAThread]
    private static int Main(string[] args)
    {
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        EventHandler run = null;
        run = async (s, e) =>
        {
            Application.Idle -= run;
            try { await Run(args); result = 0; }
            catch (Exception ex) { Console.WriteLine("FAIL " + ex.GetType().Name + " " + (ex is TimeoutException ? ex.Message : ex.StackTrace)); }
            finally { Application.ExitThread(); }
        };
        Application.Idle += run;
        Application.Run();
        return result;
    }

    private static T Field<T>(Form f, string name) => (T)f.GetType().GetField(name, BindingFlags.NonPublic | BindingFlags.Instance).GetValue(f);

    private static async Task Until(Func<bool> condition, string label, int seconds = 12)
    {
        var clock = Stopwatch.StartNew();
        while (!condition())
        {
            if (clock.Elapsed.TotalSeconds > seconds) throw new TimeoutException(label);
            await Task.Delay(100);
        }
        Console.WriteLine("PASS " + label);
    }

    private static async Task Run(string[] args)
    {
        string data = Path.Combine(Path.GetTempPath(), "hh-login-test-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(data);
        var env = await CoreWebView2Environment.CreateAsync(null, Path.Combine(data, "test"), null);
        var live = args.Length > 0 && args[0] == "--public-login";
        var offline = args.Length > 0 && args[0] == "--offline-proxy";
        if (offline)
        {
            var server = new System.Net.Sockets.TcpListener(System.Net.IPAddress.Loopback, 0);
            server.Start();
            int port = ((System.Net.IPEndPoint)server.LocalEndpoint).Port;
            server.Stop();
            args = new[] { "--offline-proxy", "http://127.0.0.1:" + port };
        }
        if ((live || offline) && args.Length == 2)
        {
            string proxy;
            if (!PlatformLoginRules.TryProxyAddress(args[1], out proxy) || !new Uri(proxy).IsLoopback) throw new ArgumentException();
            Directory.CreateDirectory(Path.Combine(data, "data"));
            File.WriteAllText(Path.Combine(data, "data", "tiktok-proxy.json"), "{\"address\":\"" + proxy + "\"}");
        }
        string callbackReason = "";
        bool accepted = false;
        int logins = 0;
        bool complete = false;
        int code = 0;
        using (var f = new PlatformLoginForm(env, "tiktok", null, false, null, false,
            (ok, cookies, media, reason) => { accepted = ok; callbackReason = reason; }, data))
        {
            f.Opacity = 0;
            f.ShowInTaskbar = false;
            f.StartPosition = FormStartPosition.Manual;
            f.Location = new System.Drawing.Point(-20000, -20000);
            var view = Field<WebView2>(f, "view");
            var retry = Field<Button>(f, "retryBtn");
            var tip = Field<Label>(f, "tip");
            view.CoreWebView2InitializationCompleted += (sender, init) =>
            {
                if (!init.IsSuccess) return;
                var browser = view.CoreWebView2;
                browser.NavigationCompleted += (s, e) => { code = e.HttpStatusCode; complete = true; };
                if (live || offline) return;
                browser.AddWebResourceRequestedFilter("*", CoreWebView2WebResourceContext.All);
                browser.WebResourceRequested += (s, e) =>
                {
                    var path = new Uri(e.Request.Uri).AbsolutePath;
                    int status = path == "/error" ? 502 : 200;
                    var body = "<body><button>Sign in</button></body>";
                    if (path == "/login") logins++;
                    if (path == "/empty") body = "<body></body>";
                    if (path == "/verify") body = "<body><iframe src='about:blank'></iframe></body>";
                    if (path == "/redirect") body = "<body><script>location.replace('/empty')</script></body>";
                    e.Response = env.CreateWebResourceResponse(new MemoryStream(System.Text.Encoding.UTF8.GetBytes(body)), status,
                        status == 200 ? "OK" : "Bad Gateway", "Content-Type: text/html\r\nCache-Control: no-store");
                };
            };
            f.Show();
            await Until(() => complete, "initial navigation", 30);
            var core = view.CoreWebView2;
            if (offline)
            {
                var settings = Field<Button>(f,"networkBtn");
                await Until(() => settings.Visible && tip.Text.Contains("端口"), "unreachable proxy diagnostic");
                settings.PerformClick();
                await Until(() => !accepted && callbackReason == "tiktok_network","back to proxy settings");
                return;
            }
            if (live)
            {
                await Task.Delay(10000);
                string visible = await core.ExecuteScriptAsync("!!(document.body && document.body.innerText.trim().length > 10 && document.querySelector('button,input,iframe,[role=button],a'))");
                Console.WriteLine("Anonymous login HTTP " + code + " visibleControls=" + visible);
                if (visible != "true" || code != 200) throw new TimeoutException("public page controls");
                return;
            }
            Func<string, Task> open = async path =>
            {
                complete = false;
                core.Navigate("https://www.tiktok.com/" + path);
                await Until(() => complete, "navigation " + path);
            };
            await open("error");
            await Until(() => tip.Text.Contains("502"), "HTTP status");
            retry.PerformClick();
            await Until(() => logins == 2 && code == 200, "manual GET retry");
            await core.ExecuteScriptAsync("window.verified=false;window.addEventListener('message',e=>{if(e.data==='ok')window.verified=true});window.open('about:blank','verify');void 0");
            await Until(() => Field<WebView2>(f, "popup")?.CoreWebView2 != null, "separate verification popup");
            await Task.Delay(400);
            var popup = Field<WebView2>(f, "popup");
            await popup.CoreWebView2.ExecuteScriptAsync("window.opener.postMessage('ok','https://www.tiktok.com');setTimeout(()=>window.close(),150)");
            await Until(() => Field<WebView2>(f, "popup") == null, "popup closed");
            if (await core.ExecuteScriptAsync("window.verified===true && location.pathname==='/login'") != "true")
                throw new TimeoutException("opener callback");
            Console.WriteLine("PASS opener preserved");
            await open("verify");
            await Task.Delay(9000);
            if (logins != 2) throw new TimeoutException("challenge interrupted");
            Console.WriteLine("PASS challenge retained");
            await open("redirect");
            await Until(() => logins == 3, "blank page recovery", 15);
            await open("empty");
            await Until(() => tip.Text.Contains("仍为空白"), "one auto retry per session", 15);
            if (logins != 3) throw new TimeoutException("login loop");
            var manager = core.CookieManager;
            manager.AddOrUpdateCookie(manager.CreateCookie("sessionid", "only-a-local-test", "www.tiktok.com", "/"));
            await Until(() => accepted, "successful session on blank page");
        }
    }
}
