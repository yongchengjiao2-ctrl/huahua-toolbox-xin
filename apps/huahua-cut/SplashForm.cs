using System;
using System.Drawing;
using System.IO;
using System.Net.Http;
using System.Collections.Generic;
using System.Web.Script.Serialization;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaCut;

/// <summary>
/// 无边框开屏窗口，大小和位置与主窗口完全一致（开屏结束后主窗口在同一处淡入）。
/// 动画是花花工具箱的星点开屏，只播到品牌亮相（splash/cut.html 包装 dots.html，不播登录卡和之后的内容），
/// 同时在后台预热：启动引擎 → 检查接口 → 预热界面 → 读取草稿 → AI 服务。
/// 动画播完（或按 ESC / 点「跳过」）且预热完成后进入主窗口；设置里关了开机动画则预热完立即进入。
/// </summary>
internal sealed class SplashForm : Form
{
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
        Size = MainForm.InitialSize(); // 与主窗口同大，动画舞台在里面按 16:9 居中
        try { Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath); } catch { }
        Controls.Add(view);
        Load += async (_, _) => await InitAsync();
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
            // 开屏页加载失败，或一直没收到「播完」（约 7.6 秒），都不能把人卡在开屏：失败立刻进，最多等 16 秒
            core.NavigationCompleted += (_, a) => { if (!a.IsSuccess) { pageDone = true; TryEnter(); } };
            var safety = new Timer { Interval = 16000 };
            safety.Tick += (_, _) => { safety.Stop(); safety.Dispose(); pageDone = true; TryEnter(); };
            safety.Start();
            core.Navigate("https://cut.huahua.local/splash/cut.html");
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
            // 页面万一没回 splash_finished（显卡 / 脚本异常），最多再等 9 秒（开屏约 7.6 秒）
            _ = Task.Delay(9000).ContinueWith(_ => { if (!IsDisposed) BeginInvoke(new Action(() => { pageDone = true; TryEnter(); })); });
        }
        catch (Exception ex)
        {
            Failed?.Invoke(ex.Message);
        }
    }
}
