using System;
using System.Diagnostics;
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
/// 无边框圆角开屏窗口。动画在 splash.html 里，进度由这里按真实预热步骤推进：
/// 启动引擎 → 检查 FFmpeg → 预热界面 → 读取草稿 → AI 服务。
/// </summary>
internal sealed class SplashForm : Form
{
    [DllImport("gdi32.dll")] private static extern IntPtr CreateRoundRectRgn(int l, int t, int r, int b, int w, int h);

    public event Action<MainForm> Ready;
    public event Action<string> Failed;

    private static readonly JavaScriptSerializer Json = new JavaScriptSerializer();
    private readonly EngineProcess engine;
    private readonly WebView2 view = new WebView2 { Dock = DockStyle.Fill, DefaultBackgroundColor = Color.FromArgb(7, 6, 12) };
    private readonly Stopwatch clock = Stopwatch.StartNew();
    private MainForm main;
    private bool started;

    public SplashForm(EngineProcess engine)
    {
        this.engine = engine;
        Text = Program.Title;
        FormBorderStyle = FormBorderStyle.None;
        StartPosition = FormStartPosition.CenterScreen;
        ShowInTaskbar = true;
        BackColor = Color.FromArgb(7, 6, 12);
        AutoScaleMode = AutoScaleMode.Dpi;
        ClientSize = new Size(720, 440);
        try { Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath); } catch { }
        Controls.Add(view);
        Load += async (_, _) => await InitAsync();
        Resize += (_, _) => Region = Region.FromHrgn(CreateRoundRectRgn(0, 0, Width + 1, Height + 1, 30, 30));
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
            core.Navigate("https://cut.huahua.local/splash.html");
            // 页面万一没回 ready，2 秒后也照常预热
            _ = Task.Delay(2000).ContinueWith(_ => BeginInvoke(new Action(() => _ = WarmUpAsync())));
        }
        catch (Exception ex)
        {
            // 没有 WebView2 运行时等情况：不显示动画，直接预热
            Failed?.Invoke("需要 Microsoft Edge WebView2 运行时：" + ex.Message);
        }
    }

    private void OnMessage(object sender, CoreWebView2WebMessageReceivedEventArgs e)
    {
        try
        {
            var msg = Json.Deserialize<Dictionary<string, object>>(e.WebMessageAsJson);
            string action = msg != null && msg.TryGetValue("action", out var a) ? a as string ?? "" : "";
            if (action == "ready") _ = WarmUpAsync();
            else if (action == "done" && main != null) Ready?.Invoke(main);
            else if (action == "safe") Failed?.Invoke("已进入安全模式：请检查杀毒软件是否拦截了 cut-engine.exe。");
        }
        catch { }
    }

    private void Progress(string label, int pct)
    {
        try { view.CoreWebView2?.ExecuteScriptAsync($"window.splash&&window.splash.progress({Json.Serialize(label)},{pct})"); } catch { }
    }

    private async Task WarmUpAsync()
    {
        if (started) return;
        started = true;
        try
        {
            view.CoreWebView2?.ExecuteScriptAsync($"window.splash&&window.splash.version('{Application.ProductVersion}')");
            Progress("启动引擎", 8);
            await engine.StartAsync();
            Progress("检查 FFmpeg", 30);
            using var http = new HttpClient { BaseAddress = new Uri(engine.Url), Timeout = TimeSpan.FromSeconds(15) };
            http.DefaultRequestHeaders.Add("X-Cut-Token", engine.Token);
            await http.GetStringAsync("/api/cut/info");
            Progress("预热界面", 48);
            main = new MainForm(engine);
            await main.PrepareAsync();
            Progress("读取草稿", 70);
            await http.GetStringAsync("/api/cut/projects");
            Progress("AI 服务", 88);
            try { await http.GetStringAsync("/api/cut/ai/catalog?refresh=1"); } catch { }

            // 最短展示时长：首次 2.5 秒，之后 1.2 秒
            string flag = Path.Combine(Program.DataDir, "launched.flag");
            int minMs = File.Exists(flag) ? 1200 : 2500;
            try { File.WriteAllText(flag, DateTime.Now.ToString("O")); } catch { }
            int wait = minMs - (int)clock.ElapsedMilliseconds;
            if (wait > 0) await Task.Delay(wait);
            await view.CoreWebView2.ExecuteScriptAsync("window.splash&&window.splash.finish()");
            // 页面播放迸发后会回 done；保险起见 1.5 秒后强制切换
            _ = Task.Delay(1500).ContinueWith(_ => BeginInvoke(new Action(() => { if (!IsDisposed && Visible) Ready?.Invoke(main); })));
        }
        catch (Exception ex)
        {
            Failed?.Invoke(ex.Message);
        }
    }
}
