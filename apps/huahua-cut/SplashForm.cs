using System;
using System.Drawing;
using System.IO;
using System.Net.Http;
using System.Runtime.InteropServices;
using System.Collections.Generic;
using System.Web.Script.Serialization;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaCut;

/// <summary>
/// 无边框圆角开屏窗口。动画直接用花花工具箱的星点开屏（apps/huahua-splash/dots.html，app 模式），
/// 同时在后台预热：启动引擎 → 检查接口 → 预热界面 → 读取草稿 → AI 服务。
/// 动画播完（或按 ESC / 点「跳过」）且预热完成后进入主窗口；设置里关了开机动画则预热完立即进入。
/// </summary>
internal sealed class SplashForm : Form
{
    [DllImport("gdi32.dll")] private static extern IntPtr CreateRoundRectRgn(int l, int t, int r, int b, int w, int h);

    public event Action<MainForm> Ready;
    public event Action<string> Failed;

    private static readonly JavaScriptSerializer Json = new JavaScriptSerializer();
    private static readonly Color Night = Color.FromArgb(20, 9, 22);
    private readonly EngineProcess engine;
    private readonly WebView2 view = new WebView2 { Dock = DockStyle.Fill, DefaultBackgroundColor = Night };
    private MainForm main;
    private bool started, pageDone, entered;

    public SplashForm(EngineProcess engine)
    {
        this.engine = engine;
        Text = Program.Title;
        FormBorderStyle = FormBorderStyle.None;
        StartPosition = FormStartPosition.CenterScreen;
        ShowInTaskbar = true;
        BackColor = Night;
        AutoScaleMode = AutoScaleMode.Dpi;
        ClientSize = new Size(896, 504); // 16:9，和动画舞台一致
        try { Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath); } catch { }
        Controls.Add(view);
        Load += async (_, _) => await InitAsync();
        Resize += (_, _) => Region = Region.FromHrgn(CreateRoundRectRgn(0, 0, Width + 1, Height + 1, 24, 24));
    }

    private async Task InitAsync()
    {
        try
        {
            var env = await CoreWebView2Environment.CreateAsync(null, Path.Combine(Program.DataDir, "WebView2"));
            await view.EnsureCoreWebView2Async(env);
            var core = view.CoreWebView2;
            core.Settings.AreDefaultContextMenusEnabled = false;
            core.Settings.IsZoomControlEnabled = false;
            core.SetVirtualHostNameToFolderMapping("cut.huahua.local", Program.ResolveUiDir(), CoreWebView2HostResourceAccessKind.Allow);
            core.WebMessageReceived += OnMessage;
            // 开屏页加载失败，或一直没收到「播完」（约 15.4 秒），都不能把人卡在开屏：失败立刻进，最多等 25 秒
            core.NavigationCompleted += (_, a) => { if (!a.IsSuccess) { pageDone = true; TryEnter(); } };
            var safety = new Timer { Interval = 25000 };
            safety.Tick += (_, _) => { safety.Stop(); safety.Dispose(); pageDone = true; TryEnter(); };
            safety.Start();
            string account = CloudAccount();
            core.Navigate("https://cut.huahua.local/splash/dots.html?mode=app" + (account == "" ? "" : "&account=" + Uri.EscapeDataString(account)));
            _ = WarmUpAsync();
        }
        catch (Exception ex)
        {
            Failed?.Invoke("需要 Microsoft Edge WebView2 运行时：" + ex.Message);
        }
    }

    private void OnMessage(object sender, CoreWebView2WebMessageReceivedEventArgs e)
    {
        try
        {
            var msg = Json.Deserialize<Dictionary<string, object>>(e.WebMessageAsJson);
            string type = msg != null && msg.TryGetValue("type", out var t) ? t as string ?? "" : "";
            if (type == "splash_finished") { pageDone = true; TryEnter(); }
        }
        catch { }
    }

    private void TryEnter()
    {
        if (entered || main == null || !pageDone) return;
        entered = true;
        Ready?.Invoke(main);
    }

    /// <summary>已登录花花账号时，开屏登录卡上显示自己的账号名。</summary>
    private static string CloudAccount()
    {
        try
        {
            string f = Path.Combine(Program.DataDir, "cloud-session.json");
            if (!File.Exists(f)) return "";
            var d = Json.Deserialize<Dictionary<string, object>>(File.ReadAllText(f));
            if (d != null && d.TryGetValue("user", out var u) && u is Dictionary<string, object> user && user.TryGetValue("username", out var n))
                return n as string ?? "";
        }
        catch { }
        return "";
    }

    private static bool SplashOff()
    {
        try
        {
            string f = Path.Combine(Program.DataDir, "settings.json");
            if (!File.Exists(f)) return false;
            var d = Json.Deserialize<Dictionary<string, object>>(File.ReadAllText(f));
            return d != null && d.TryGetValue("splashOff", out var v) && v is bool b && b;
        }
        catch { return false; }
    }

    private async Task WarmUpAsync()
    {
        if (started) return;
        started = true;
        try
        {
            await engine.StartAsync();
            using var http = new HttpClient { BaseAddress = new Uri(engine.Url), Timeout = TimeSpan.FromSeconds(15) };
            http.DefaultRequestHeaders.Add("X-Cut-Token", engine.Token);
            await http.GetStringAsync("/api/cut/info");
            var m = new MainForm(engine);
            await m.PrepareAsync();
            await http.GetStringAsync("/api/cut/projects");
            try { await http.GetStringAsync("/api/cut/ai/catalog?refresh=1"); } catch { }
            main = m;
            if (SplashOff()) pageDone = true;
            TryEnter();
            // 页面万一没回 splash_finished（显卡 / 脚本异常），最多再等 16 秒（整段动画 15.4 秒）
            _ = Task.Delay(16000).ContinueWith(_ => { if (!IsDisposed) BeginInvoke(new Action(() => { pageDone = true; TryEnter(); })); });
        }
        catch (Exception ex)
        {
            Failed?.Invoke(ex.Message);
        }
    }
}
