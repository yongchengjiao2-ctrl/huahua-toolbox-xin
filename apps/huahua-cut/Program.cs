using System;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;

namespace HuahuaCut;

/// <summary>
/// 花花剪辑独立程序入口：独立进程、独立任务栏分组（AppUserModelID）、单实例。
/// 启动顺序：开屏窗口立即出现 → 后台拉起 cut-engine 并预热 → 开屏迸发淡出 → 主窗口淡入。
/// </summary>
internal static class Program
{
    internal const string AppId = "HuahuaStudio.HuahuaCut";
    internal static readonly bool Preview = Environment.GetEnvironmentVariable("HUAHUA_CUT_PREVIEW") == "1";
    internal static readonly string Title = Preview ? "花花剪辑 · 模拟积分联调" : "花花剪辑";

    [DllImport("shell32.dll", SetLastError = true)]
    private static extern int SetCurrentProcessExplicitAppUserModelID([MarshalAs(UnmanagedType.LPWStr)] string appId);
    [DllImport("user32.dll")] private static extern bool SetProcessDpiAwarenessContext(IntPtr v);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] private static extern IntPtr FindWindow(string cls, string title);
    [DllImport("user32.dll")] private static extern bool ShowWindow(IntPtr h, int cmd);
    [DllImport("user32.dll")] private static extern bool IsIconic(IntPtr h);
    [DllImport("user32.dll")] private static extern bool SetForegroundWindow(IntPtr h);

    [STAThread]
    private static void Main(string[] args)
    {
        try { SetCurrentProcessExplicitAppUserModelID(AppId); } catch { }
        try { SetProcessDpiAwarenessContext(new IntPtr(-4)); } catch { }

        using var mutex = new Mutex(true, "Local\\HuahuaCut_SingleInstance" + (Preview ? "_Preview" : ""), out bool first);
        if (!first)
        {
            IntPtr h = FindWindow(null, Title);
            if (h != IntPtr.Zero) { if (IsIconic(h)) ShowWindow(h, 9); SetForegroundWindow(h); } // 只有最小化时才还原，最大化的窗口保持不变
            return;
        }

        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        EnsureWebView2Loader();
        Application.Run(new CutAppContext(args));
    }

    internal static string ExeDir => AppDomain.CurrentDomain.BaseDirectory;

    internal static string DataDir
    {
        get
        {
            // HUAHUA_CUT_DATA_DIR：测试时用单独的数据目录（例如连本地模拟云端），不碰正式数据
            string d = Environment.GetEnvironmentVariable("HUAHUA_CUT_DATA_DIR");
            if (string.IsNullOrWhiteSpace(d)) d = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaCut");
            Directory.CreateDirectory(d);
            return d;
        }
    }

    /// <summary>界面目录：安装版为 cut-ui，开发时回退到仓库里的 apps/huahua-cut-ui/dist。</summary>
    internal static string ResolveUiDir()
    {
        string direct = Path.Combine(ExeDir, "cut-ui");
        if (File.Exists(Path.Combine(direct, "index.html"))) return direct;
        string cur = ExeDir;
        for (int i = 0; i < 7 && !string.IsNullOrEmpty(cur); i++)
        {
            string dev = Path.Combine(cur, "apps", "huahua-cut-ui", "dist");
            if (File.Exists(Path.Combine(dev, "index.html"))) return dev;
            cur = Path.GetDirectoryName(cur);
        }
        return direct;
    }

    internal static string ResolveEngineExe()
    {
        foreach (string p in new[] { Path.Combine(ExeDir, "cut-engine.exe"), Path.Combine(ExeDir, "bin", "cut-engine.exe") })
            if (File.Exists(p)) return p;
        string cur = ExeDir;
        for (int i = 0; i < 7 && !string.IsNullOrEmpty(cur); i++)
        {
            string dev = Path.Combine(cur, "build", "bin", "cut-engine.exe");
            if (File.Exists(dev)) return dev;
            cur = Path.GetDirectoryName(cur);
        }
        return Path.Combine(ExeDir, "cut-engine.exe");
    }

    private static void EnsureWebView2Loader()
    {
        foreach (string dir in new[] { ExeDir, Path.Combine(ExeDir, "x64") })
        {
            try
            {
                if (File.Exists(Path.Combine(dir, "WebView2Loader.dll"))) { CoreWebView2Environment.SetLoaderDllFolderPath(dir); return; }
            }
            catch { }
        }
    }
}

/// <summary>开屏窗口与主窗口之间切换，进程跟随主窗口退出。</summary>
internal sealed class CutAppContext : ApplicationContext
{
    private readonly EngineProcess engine = new EngineProcess();

    public CutAppContext(string[] args)
    {
        var splash = new SplashForm(engine);
        splash.Ready += main =>
        {
            main.FormClosed += (_, _) => { engine.Dispose(); ExitThread(); };
            MainForm = main;
            main.ShowWithFade();
            splash.Close();
        };
        splash.Failed += msg =>
        {
            MessageBox.Show(msg, Program.Title, MessageBoxButtons.OK, MessageBoxIcon.Error);
            engine.Dispose();
            ExitThread();
        };
        splash.Show();
    }
}
