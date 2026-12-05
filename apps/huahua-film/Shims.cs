using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.IO;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace MeowToolbox;

internal static class BrandAssets
{
    internal static void ApplyWindowIcon(Form form)
    {
        if (form == null) return;
        try
        {
            var icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
            if (icon != null) form.Icon = icon;
        }
        catch
        {
        }
    }
}

internal static class MemoKnowledgePanel
{
    internal static void EnsureUiContext()
    {
        if (SynchronizationContext.Current == null ||
            SynchronizationContext.Current.GetType() == typeof(SynchronizationContext))
        {
            SynchronizationContext.SetSynchronizationContext(new WindowsFormsSynchronizationContext());
        }
    }
}

internal sealed class ChatTaskbarWindow : Form
{
    internal void PreparePresentation() { }
}

internal class RoundedButton : Button
{
    private bool hovered;
    private bool pressed;
    private int radius = 10;

    internal int Radius
    {
        get => radius;
        set { radius = Math.Max(0, value); Invalidate(); }
    }

    public RoundedButton()
    {
        DoubleBuffered = true;
        SetStyle(ControlStyles.UserPaint | ControlStyles.AllPaintingInWmPaint |
                 ControlStyles.OptimizedDoubleBuffer | ControlStyles.ResizeRedraw, true);
        FlatStyle = FlatStyle.Flat;
        FlatAppearance.BorderSize = 0;
    }

    protected override void OnMouseEnter(EventArgs e) { hovered = true; base.OnMouseEnter(e); Invalidate(); }
    protected override void OnMouseLeave(EventArgs e) { hovered = false; pressed = false; base.OnMouseLeave(e); Invalidate(); }
    protected override void OnMouseDown(MouseEventArgs e) { pressed = e.Button == MouseButtons.Left; base.OnMouseDown(e); Invalidate(); }
    protected override void OnMouseUp(MouseEventArgs e) { pressed = false; base.OnMouseUp(e); Invalidate(); }
    protected override void OnEnabledChanged(EventArgs e) { base.OnEnabledChanged(e); Invalidate(); }

    protected override void OnPaintBackground(PaintEventArgs e)
    {
        Color backdrop = Parent != null ? Parent.BackColor : BackColor;
        if (backdrop.A == 0) backdrop = BackColor;
        e.Graphics.Clear(backdrop);
    }

    protected override void OnPaint(PaintEventArgs pevent)
    {
        if (Width < 2 || Height < 2) return;
        var g = pevent.Graphics;
        g.SmoothingMode = SmoothingMode.AntiAlias;
        OnPaintBackground(pevent);

        var rect = new Rectangle(0, 0, Width - 1, Height - 1);
        using var path = BuildRoundPath(rect, radius);
        Color fill = Enabled && hovered && !FlatAppearance.MouseOverBackColor.IsEmpty
            ? FlatAppearance.MouseOverBackColor
            : BackColor;
        if (Enabled && pressed) fill = ControlPaint.Dark(fill, 0.08f);
        if (!Enabled) fill = Color.FromArgb(44, 48, 54);

        using (var brush = new SolidBrush(fill))
        {
            g.FillPath(brush, path);
        }

        var textRect = new Rectangle(rect.X + 6, rect.Y, Math.Max(1, rect.Width - 12), rect.Height);
        TextFormatFlags flags = TextFormatFlags.HorizontalCenter | TextFormatFlags.VerticalCenter |
                                TextFormatFlags.EndEllipsis | TextFormatFlags.SingleLine | TextFormatFlags.NoPrefix;
        TextRenderer.DrawText(g, Text, Font, textRect, Enabled ? ForeColor : Color.Gray, flags);
    }

    private static GraphicsPath BuildRoundPath(Rectangle r, int rad)
    {
        var path = new GraphicsPath();
        if (rad <= 0)
        {
            path.AddRectangle(r);
            return path;
        }
        int d = Math.Max(1, Math.Min(rad * 2, Math.Min(r.Width, r.Height)));
        path.AddArc(r.X, r.Y, d, d, 180, 90);
        path.AddArc(r.Right - d, r.Y, d, d, 270, 90);
        path.AddArc(r.Right - d, r.Bottom - d, d, d, 0, 90);
        path.AddArc(r.X, r.Bottom - d, d, d, 90, 90);
        path.CloseFigure();
        return path;
    }
}

internal static class FilmRuntimePaths
{
    private static readonly JavaScriptSerializer Json = new JavaScriptSerializer { MaxJsonLength = 4 * 1024 * 1024 };

    internal static string DataRoot
    {
        get
        {
            string env = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
            if (!string.IsNullOrWhiteSpace(env)) return env.Trim();
            return Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolboxV6");
        }
    }

    internal static string RuntimeLinksFile => Path.Combine(DataRoot, "runtime-links.json");

    internal static void EnsureWebView2Loader()
    {
        string exeDir = AppDomain.CurrentDomain.BaseDirectory;
        foreach (string dir in new[] { exeDir, Path.Combine(exeDir, "x64") })
        {
            try
            {
                if (File.Exists(Path.Combine(dir, "WebView2Loader.dll")))
                {
                    CoreWebView2Environment.SetLoaderDllFolderPath(dir);
                    return;
                }
            }
            catch { }
        }
    }

    internal static string ResolveFilmAssetsDirectory()
    {
        string exeDir = Path.GetDirectoryName(typeof(FilmWindow).Assembly.Location) ?? AppDomain.CurrentDomain.BaseDirectory;
        string direct = Path.Combine(exeDir, "tools", "huahua-film");
        if (File.Exists(Path.Combine(direct, "index.html"))) return direct;

        // Walk up parent directories (e.g. during dev builds under apps/huahua-film/bin/Release/net48)
        string cur = exeDir;
        for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
        {
            string candidate = Path.Combine(cur, "tools", "huahua-film");
            if (File.Exists(Path.Combine(candidate, "index.html"))) return candidate;
            cur = Path.GetDirectoryName(cur);
        }

        string legacy = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "花花的工具箱", "tools", "huahua-film");
        if (File.Exists(Path.Combine(legacy, "index.html"))) return legacy;

        return direct;
    }

    internal static string ReadLinkedPath(string component)
    {
        foreach (string file in new[]
        {
            RuntimeLinksFile,
            Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolboxV6", "runtime-links.json"),
            Path.Combine(DataRoot, "data", "runtimehub", "linkedPaths.json")
        })
        {
            try
            {
                if (!File.Exists(file)) continue;
                var obj = Json.DeserializeObject(File.ReadAllText(file, Encoding.UTF8)) as Dictionary<string, object>;
                if (obj == null) continue;

                // Flat format: runtime-links.json
                if (obj.TryGetValue(component, out object direct) && direct is string s && !string.IsNullOrWhiteSpace(s))
                {
                    return s.Trim();
                }

                // Nested format: linkedPaths.json
                if (obj.TryGetValue("linkedPaths", out object nested) && nested is Dictionary<string, object> links &&
                    links.TryGetValue(component, out object recObj) && recObj is Dictionary<string, object> rec &&
                    rec.TryGetValue("path", out object pObj) && pObj is string pStr && !string.IsNullOrWhiteSpace(pStr))
                {
                    return pStr.Trim();
                }
            }
            catch { }
        }
        return null;
    }

    internal static void SaveLinkedPath(string component, string targetPath)
    {
        if (string.IsNullOrWhiteSpace(component) || string.IsNullOrWhiteSpace(targetPath)) return;
        try
        {
            string file = RuntimeLinksFile;
            Directory.CreateDirectory(Path.GetDirectoryName(file));
            var map = new Dictionary<string, object>(StringComparer.OrdinalIgnoreCase);
            if (File.Exists(file))
            {
                try
                {
                    var existing = Json.DeserializeObject(File.ReadAllText(file, Encoding.UTF8)) as Dictionary<string, object>;
                    if (existing != null)
                    {
                        foreach (var kv in existing) map[kv.Key] = kv.Value;
                    }
                }
                catch { }
            }
            map[component] = targetPath.Trim();
            map["updatedAt"] = DateTime.UtcNow.ToString("o");
            string temp = file + "." + Guid.NewGuid().ToString("N").Substring(0, 6) + ".tmp";
            File.WriteAllText(temp, Json.Serialize(map), new UTF8Encoding(false));
            if (File.Exists(file)) File.Replace(temp, file, null);
            else File.Move(temp, file);
        }
        catch { }
    }

    internal static string NormalizeLibVlcDirectory(string candidate)
    {
        if (string.IsNullOrWhiteSpace(candidate)) return null;
        string clean = candidate.Trim();
        try
        {
            if (File.Exists(clean) && string.Equals(Path.GetFileName(clean), "libvlc.dll", StringComparison.OrdinalIgnoreCase))
                return Path.GetDirectoryName(clean);
            if (!Directory.Exists(clean)) return null;

            foreach (string dir in new[]
            {
                clean,
                Path.Combine(clean, "win-x64"),
                Path.Combine(clean, "libvlc", "win-x64"),
                Path.Combine(clean, "libvlc")
            })
            {
                if (File.Exists(Path.Combine(dir, "libvlc.dll"))) return dir;
            }
        }
        catch { }
        return null;
    }

    internal static string ResolveLibVlcDirectory()
    {
        string exeDir = Path.GetDirectoryName(typeof(FilmPlayerWindow).Assembly.Location) ?? AppDomain.CurrentDomain.BaseDirectory;
        string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
        string progFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
        string progFiles86 = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86);

        var candidates = new List<string>
        {
            Path.Combine(exeDir, "libvlc", "win-x64"),
            Environment.GetEnvironmentVariable("HUAHUA_LIBVLC_DIR"),
            ReadLinkedPath("libvlc"),
            Path.Combine(DataRoot, "runtimes", "libvlc", "win-x64"),
            Path.Combine(localApp, "花花的工具箱", "libvlc", "win-x64"),
            Path.Combine(localApp, "HuahuaToolboxV6", "libvlc", "win-x64"),
            Path.Combine(progFiles, "VideoLAN", "VLC"),
            @"C:\Program Files\VideoLAN\VLC",
            Path.Combine(progFiles86, "VideoLAN", "VLC")
        };

        foreach (string c in candidates)
        {
            string resolved = NormalizeLibVlcDirectory(c);
            if (!string.IsNullOrEmpty(resolved)) return resolved;
        }
        return null;
    }

    internal static string ResolveFfmpegExecutable()
    {
        string exeDir = Path.GetDirectoryName(typeof(FilmTimelinePreview).Assembly.Location) ?? AppDomain.CurrentDomain.BaseDirectory;
        string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
        string linked = ReadLinkedPath("ffmpeg");
        var candidates = new List<string>
        {
            Path.Combine(exeDir, "tools", "ffmpeg", "bin", "ffmpeg.exe"),
            Environment.GetEnvironmentVariable("HUAHUA_FFMPEG_DIR"),
            linked,
            Path.Combine(DataRoot, "runtimes", "ffmpeg", "bin", "ffmpeg.exe"),
            Path.Combine(localApp, "花花的工具箱", "tools", "ffmpeg", "bin", "ffmpeg.exe"),
            @"D:\ffmpeg\bin\ffmpeg.exe",
            @"C:\ffmpeg\bin\ffmpeg.exe"
        };

        foreach (string c in candidates)
        {
            if (string.IsNullOrWhiteSpace(c)) continue;
            string clean = c.Trim();
            if (File.Exists(clean) && clean.EndsWith("ffmpeg.exe", StringComparison.OrdinalIgnoreCase)) return clean;
            if (Directory.Exists(clean))
            {
                string direct = Path.Combine(clean, "ffmpeg.exe");
                if (File.Exists(direct)) return direct;
                string bin = Path.Combine(clean, "bin", "ffmpeg.exe");
                if (File.Exists(bin)) return bin;
            }
        }
        return null;
    }

    internal static bool ShowLibVlcMissingDialog(IWin32Window owner, string streamUrl, string filmTitle, out string pickedLibVlcDir)
    {
        pickedLibVlcDir = null;
        string chosenDir = null;
        bool openWebFallback = false;

        using var dlg = new Form
        {
            Text = "花花影视 · 缺少 LibVLC 视频解码组件",
            Size = new Size(560, 290),
            FormBorderStyle = FormBorderStyle.FixedDialog,
            StartPosition = FormStartPosition.CenterParent,
            MaximizeBox = false,
            MinimizeBox = false,
            BackColor = Color.FromArgb(24, 27, 32),
            ForeColor = Color.White,
            Font = new Font("Microsoft YaHei UI", 9.5f)
        };
        BrandAssets.ApplyWindowIcon(dlg);

        var titleLbl = new Label
        {
            Text = "当前电脑尚未检测到 LibVLC 视频解码内核（libvlc.dll）",
            Font = new Font("Microsoft YaHei UI", 11.5f, FontStyle.Bold),
            ForeColor = Color.FromArgb(0, 214, 106),
            Bounds = new Rectangle(24, 20, 500, 28)
        };
        var descLbl = new Label
        {
            Text = "花花影视独立客户端体积精简，不包含 279MB 原生 VLC 解码包。\n" +
                   "您可以：① 指定本机已有的 libvlc / VLC 安装目录（自动记住，后续永久生效）；\n" +
                   "② 或直接使用内置/系统浏览器播放当前视频链接。",
            ForeColor = Color.FromArgb(204, 210, 218),
            Bounds = new Rectangle(24, 56, 500, 74)
        };

        var pickBtn = new RoundedButton
        {
            Text = "📁 指定本地 libvlc / VLC 目录（推荐）",
            BackColor = Color.FromArgb(0, 214, 106),
            ForeColor = Color.FromArgb(10, 26, 18),
            Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold),
            Radius = 8,
            Cursor = Cursors.Hand,
            Bounds = new Rectangle(24, 144, 250, 42)
        };
        var browserBtn = new RoundedButton
        {
            Text = "🌐 用浏览器播放当前链接",
            BackColor = Color.FromArgb(42, 48, 56),
            ForeColor = Color.White,
            Radius = 8,
            Cursor = Cursors.Hand,
            Bounds = new Rectangle(286, 144, 236, 42)
        };
        var cancelBtn = new RoundedButton
        {
            Text = "暂不播放，返回片库",
            BackColor = Color.FromArgb(32, 36, 42),
            ForeColor = Color.FromArgb(170, 178, 188),
            Radius = 8,
            Cursor = Cursors.Hand,
            Bounds = new Rectangle(24, 198, 498, 36)
        };

        pickBtn.Click += delegate
        {
            using var folder = new FolderBrowserDialog
            {
                Description = "请选择包含 libvlc.dll 的目录（例如 VLC 安装目录或 libvlc\\win-x64）",
                ShowNewFolderButton = false
            };
            if (folder.ShowDialog(dlg) != DialogResult.OK) return;
            string valid = NormalizeLibVlcDirectory(folder.SelectedPath);
            if (string.IsNullOrEmpty(valid))
            {
                MessageBox.Show(dlg, "所选目录及其 win-x64 子目录中未找到 libvlc.dll，请重新选择。", "目录校验未通过", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                return;
            }
            SaveLinkedPath("libvlc", valid);
            chosenDir = valid;
            dlg.DialogResult = DialogResult.OK;
            dlg.Close();
        };

        browserBtn.Click += delegate
        {
            openWebFallback = true;
            dlg.DialogResult = DialogResult.Ignore;
            dlg.Close();
        };

        cancelBtn.Click += delegate
        {
            dlg.DialogResult = DialogResult.Cancel;
            dlg.Close();
        };

        dlg.Controls.AddRange(new Control[] { titleLbl, descLbl, pickBtn, browserBtn, cancelBtn });
        dlg.ShowDialog(owner);

        if (!string.IsNullOrEmpty(chosenDir))
        {
            pickedLibVlcDir = chosenDir;
            return true;
        }

        if (openWebFallback && !string.IsNullOrWhiteSpace(streamUrl))
        {
            OpenFallbackBrowserPlayer(streamUrl, filmTitle);
        }
        return false;
    }

    private static void OpenFallbackBrowserPlayer(string streamUrl, string filmTitle)
    {
        if (Uri.TryCreate(streamUrl, UriKind.Absolute, out var uri) &&
            (uri.Scheme == "http" || uri.Scheme == "https"))
        {
            try
            {
                Process.Start(new ProcessStartInfo(uri.AbsoluteUri) { UseShellExecute = true });
                return;
            }
            catch { }
        }
        try
        {
            var win = new Form
            {
                Text = "花花影视 · 浏览器播放 · " + (filmTitle ?? ""),
                Size = new Size(1060, 660),
                StartPosition = FormStartPosition.CenterScreen,
                BackColor = Color.Black
            };
            BrandAssets.ApplyWindowIcon(win);
            var wv = new WebView2 { Dock = DockStyle.Fill };
            win.Controls.Add(wv);
            win.Shown += async delegate
            {
                try
                {
                    EnsureWebView2Loader();
                    var env = await CoreWebView2Environment.CreateAsync(null, Path.Combine(DataRoot, "Film", "FallbackPlayerProfile"));
                    await wv.EnsureCoreWebView2Async(env);
                    wv.CoreWebView2.Navigate(streamUrl);
                }
                catch { }
            };
            win.Show();
        }
        catch { }
    }
}
