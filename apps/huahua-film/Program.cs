using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Runtime.InteropServices;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace MeowToolbox;

internal static class Program
{
    internal const bool IsDesignV3 = false;

    [DllImport("user32.dll", SetLastError = true)]
    private static extern bool SetProcessDpiAwarenessContext(IntPtr dpiFlag);

    [DllImport("shcore.dll", SetLastError = true)]
    private static extern int SetProcessDpiAwareness(int awareness);

    [DllImport("user32.dll", SetLastError = true)]
    private static extern bool SetProcessDPIAware();

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    private static extern IntPtr FindWindow(string lpClassName, string lpWindowName);

    [DllImport("user32.dll")]
    private static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);

    [DllImport("user32.dll")]
    private static extern bool SetForegroundWindow(IntPtr hWnd);

    private static void EnablePerMonitorDpiAwareness()
    {
        try { if (SetProcessDpiAwarenessContext(new IntPtr(-4))) return; } catch { }
        try { if (SetProcessDpiAwareness(2) == 0) return; } catch { }
        try { SetProcessDPIAware(); } catch { }
    }

    [STAThread]
    private static void Main(string[] args)
    {
        // Keep the entry point free of player/WebView types so a missing
        // assembly during JIT compilation of Run can still be reported.
        try { Run(args); }
        catch (Exception ex)
        {
            Environment.ExitCode = 1;
            MessageBox.Show("花花影视启动失败。请检查客户端文件是否完整。\n" +
                ex.GetBaseException().Message, "花花影视", MessageBoxButtons.OK, MessageBoxIcon.Error);
        }
    }

    [System.Runtime.CompilerServices.MethodImpl(System.Runtime.CompilerServices.MethodImplOptions.NoInlining)]
    private static void Run(string[] args)
    {
        try
        {
            ServicePointManager.SecurityProtocol |= (SecurityProtocolType)3072;
        }
        catch { }

        EnablePerMonitorDpiAwareness();
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        FilmRuntimePaths.EnsureWebView2Loader();

        // Direct local video playback if a local file path is passed on CLI.
        if (args != null && args.Length > 0 && !string.IsNullOrWhiteSpace(args[0]) && File.Exists(args[0]))
        {
            var localPlayer = FilmLocalPlayback.Create(args[0], Path.GetFileNameWithoutExtension(args[0]));
            Application.Run(localPlayer);
            return;
        }

        // Single-instance bring-to-front for standalone HuahuaFilm window.
        bool createdNew;
        using var instanceMutex = new Mutex(true, "Local\\HuahuaFilmStandalone_v6", out createdNew);
        if (!createdNew)
        {
            try
            {
                IntPtr existing = FindWindow(null, "花花影视");
                if (existing != IntPtr.Zero)
                {
                    ShowWindow(existing, 9); // SW_RESTORE
                    SetForegroundWindow(existing);
                }
            }
            catch { }
            return;
        }

        string profileDir = Path.Combine(FilmRuntimePaths.DataRoot, "Film");
        Directory.CreateDirectory(profileDir);

        string filmDir = FilmRuntimePaths.ResolveFilmAssetsDirectory();
        foreach (string asset in new[] { "index.html", "film.js", "film-ui.js", "film.css" })
        {
            string path = Path.Combine(filmDir, asset);
            if (!File.Exists(path)) throw new FileNotFoundException("缺少影视页面文件 " + path);
        }
        string bundledSources = Path.Combine(filmDir, "sources.json");
        string userSourcesPath = Path.Combine(profileDir, "user-sources.json");
        if (!File.Exists(userSourcesPath) && File.Exists(bundledSources))
        {
            try { File.Copy(bundledSources, userSourcesPath, false); } catch { }
        }

        FilmWindow mainWindow = null;
        mainWindow = new FilmWindow(
            File.Exists(userSourcesPath) ? userSourcesPath : bundledSources,
            () => true,
            () => ShowFilmSourceSettings(mainWindow, userSourcesPath, bundledSources),
            profileDir);

        Application.Run(mainWindow);
    }

    private static void ShowFilmSourceSettings(FilmWindow owner, string targetSourcePath, string fallbackBundledPath)
    {
        if (owner == null || owner.IsDisposed) return;
        using var dialog = new Form
        {
            Text = "花花影视 · 片源管理",
            ClientSize = new Size(600, 355),
            StartPosition = FormStartPosition.CenterParent,
            MaximizeBox = false,
            MinimizeBox = false,
            Font = new Font("Microsoft YaHei UI", 9.5f)
        };
        BrandAssets.ApplyWindowIcon(dialog);

        var info = new Label
        {
            Text = "首页、热门推荐、影片搜索与选集播放使用兼容的影视库接口。\n可在此更新或导入自定义片源（保存于本机个人目录）。\n保存后立即自动刷新片源列表。",
            Bounds = new Rectangle(22, 20, 540, 72)
        };
        var update = new Button { Text = "更新 UZ 订阅片源", Bounds = new Rectangle(22, 105, 495, 42) };
        var import = new Button { Text = "导入片源（UZ 订阅 ZIP / 站点 JSON）", Bounds = new Rectangle(22, 160, 495, 42) };
        var status = new Label { Text = "JSON 格式：[{\"Name\":\"站点名\",\"Url\":\"https://…\"}]", Bounds = new Rectangle(22, 218, 540, 26) };
        dialog.Controls.AddRange(new Control[] { info, update, import, status });

        var subscription = new TextBox { Text = FilmSourceCatalog.WexUrl, Bounds = new Rectangle(22, 260, 355, 28) };
        var refresh = new Button { Text = "刷新 / 添加接口", Bounds = new Rectangle(384, 258, 132, 32) };
        dialog.Controls.Add(subscription);
        dialog.Controls.Add(refresh);
        dialog.Controls.Add(new Label { Text = "TVBox：可播放 CMS 接口；不支持影视仓的 Android / csp 插件。", Bounds = new Rectangle(22, 306, 558, 34) });

        async Task Save(Func<Task<List<FilmSource>>> load)
        {
            update.Enabled = import.Enabled = refresh.Enabled = false;
            status.Text = "正在读取并校验，完成前保留原片源…";
            try
            {
                var sources = await load();
                if (!sources.Any(x => x.IsCatalog))
                    throw new InvalidDataException("未找到兼容的影视库接口，请导入包含 CMS 片源的订阅或 JSON。");
                await Task.Run(() => FilmSourceCatalog.Save(targetSourcePath, sources, () => true));
                status.Text = "片源已更新：" + sources.Count(x => x.IsCatalog) + " 个可播放接口；" +
                              sources.Where(x => x.Kind == "tvbox").Sum(x => x.PluginCount) + " 个插件不兼容。";
                if (!owner.IsDisposed) await owner.ReloadSourcesAsync();
            }
            catch (Exception ex)
            {
                status.Text = "未保存，原片源保持不变。";
                MessageBox.Show(dialog, ex.Message, "片源更新失败");
            }
            finally
            {
                update.Enabled = import.Enabled = refresh.Enabled = true;
            }
        }

        refresh.Click += async delegate
        {
            string url = subscription.Text.Trim();
            await Save(async () =>
            {
                if (!FilmSourceCatalog.IsWebUrl(url)) throw new InvalidDataException("请输入有效的 HTTP/HTTPS 订阅地址。");
                using var http = new HttpClient { Timeout = TimeSpan.FromSeconds(30), MaxResponseContentBufferSize = FilmSourceCatalog.MaxBytes };
                var incoming = FilmSourceCatalog.FromJsonSubscription(await http.GetStringAsync(url), url);
                string readPath = File.Exists(targetSourcePath) ? targetSourcePath : fallbackBundledPath;
                var existing = File.Exists(readPath)
                    ? await Task.Run(() => FilmSourceCatalog.Parse(File.ReadAllText(readPath)))
                    : FilmSourceCatalog.BuiltInPlaybackSources();
                return incoming.Concat(existing.Where(x => !incoming.Any(n => n.Url == x.Url))).ToList();
            });
        };

        update.Click += async delegate
        {
            await Save(async () =>
            {
                using var http = new HttpClient { Timeout = TimeSpan.FromSeconds(45), MaxResponseContentBufferSize = FilmSourceCatalog.MaxBytes };
                return FilmSourceCatalog.FromSubscription(await http.GetByteArrayAsync(FilmSourceCatalog.SubscriptionUrl));
            });
        };

        import.Click += async delegate
        {
            using var picker = new OpenFileDialog { Filter = "影视源 (*.zip;*.json)|*.zip;*.json", Title = "导入影视源" };
            if (picker.ShowDialog(dialog) != DialogResult.OK) return;
            await Save(() => Task.Run(() =>
            {
                if (new FileInfo(picker.FileName).Length > FilmSourceCatalog.MaxBytes) throw new InvalidDataException("文件不能超过 16MB。");
                return Path.GetExtension(picker.FileName).Equals(".zip", StringComparison.OrdinalIgnoreCase)
                    ? FilmSourceCatalog.FromSubscription(File.ReadAllBytes(picker.FileName))
                    : FilmSourceCatalog.Parse(File.ReadAllText(picker.FileName));
            }));
        };

        dialog.FormClosing += (s, e) => { if (!update.Enabled) e.Cancel = true; };
        dialog.ShowDialog(owner);
    }
}
