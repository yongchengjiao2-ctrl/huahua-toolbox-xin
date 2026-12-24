using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Collections.Generic;
using System.Web.Script.Serialization;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaCut;

/// <summary>无边框主窗口：界面自绘标题栏，原生能力（文件对话框、拖放路径、窗口控制）通过 postMessage 提供。</summary>
internal sealed class MainForm : Form
{
    [DllImport("user32.dll")] private static extern bool ReleaseCapture();
    [DllImport("user32.dll")] private static extern IntPtr SendMessage(IntPtr h, int msg, IntPtr w, IntPtr l);
    private const int WM_NCLBUTTONDOWN = 0xA1, HTCAPTION = 2, WM_NCHITTEST = 0x84, GRIP = 6;

    private static readonly JavaScriptSerializer Json = new JavaScriptSerializer { MaxJsonLength = int.MaxValue };
    private readonly EngineProcess engine;
    private readonly WebView2 view = new WebView2 { Dock = DockStyle.Fill, DefaultBackgroundColor = Color.FromArgb(8, 7, 13) };

    public MainForm(EngineProcess engine)
    {
        this.engine = engine;
        Text = Program.Title;
        FormBorderStyle = FormBorderStyle.None;
        StartPosition = FormStartPosition.CenterScreen;
        BackColor = Color.FromArgb(24, 20, 36);
        Padding = new Padding(1); // 1px 描边，同时留出边缘给缩放命中
        AutoScaleMode = AutoScaleMode.Dpi;
        MinimumSize = new Size(820, 520);
        Size = InitialSize();
        try { Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath); } catch { }
        Controls.Add(view);
        Opacity = 0;
    }

    /// <summary>主窗口初始大小（开屏窗口用同一个尺寸，两者在屏幕上完全重合）。</summary>
    internal static Size InitialSize()
    {
        var wa = Screen.PrimaryScreen.WorkingArea;
        return new Size(Math.Min(1360, (int)(wa.Width * 0.86)), Math.Min(800, (int)(wa.Height * 0.84)));
    }

    public async Task PrepareAsync()
    {
        var env = await CoreWebView2Environment.CreateAsync(null, Path.Combine(Program.DataDir, "WebView2"));
        // 先把控件挂到隐藏窗口上创建，预热完成时界面已经加载好
        CreateControl();
        await view.EnsureCoreWebView2Async(env);
        var core = view.CoreWebView2;
        core.Settings.IsZoomControlEnabled = false;
        core.Settings.AreDefaultContextMenusEnabled = false;
#if !DEBUG
        core.Settings.AreDevToolsEnabled = false;
#endif
        core.WebMessageReceived += OnMessage;
        core.NewWindowRequested += (_, e) => { e.Handled = true; try { Process.Start(new ProcessStartInfo(e.Uri) { UseShellExecute = true }); } catch { } };
        var loaded = new TaskCompletionSource<bool>();
        core.NavigationCompleted += (_, _) => loaded.TrySetResult(true);
        core.Navigate($"{engine.Url}/?token={Uri.EscapeDataString(engine.Token)}");
        await Task.WhenAny(loaded.Task, Task.Delay(8000));
    }

    public void ShowWithFade()
    {
        Show();
        Activate();
        var t = new Timer { Interval = 15 };
        t.Tick += (_, _) =>
        {
            Opacity = Math.Min(1, Opacity + 0.08);
            if (Opacity < 1) return;
            t.Stop();
            t.Dispose();
            // 淡入结束就不再是分层窗口：WebView2 放在分层窗口里，改变大小后可能不重绘
            AllowTransparency = false;
            Invalidate(true);
        };
        t.Start();
    }

    private void Reply(string id, object payload)
    {
        if (string.IsNullOrEmpty(id) || IsDisposed) return;
        view.CoreWebView2?.PostWebMessageAsJson(Json.Serialize(new { replyTo = id, payload }));
    }

    /// <summary>
    /// 弹系统对话框要等消息回调先返回：在回调里直接弹，对话框自己的消息循环会嵌在 WebView2 的回调里，
    /// 之后界面发来的消息可能不再送达。取消、出错也一定回复，界面不会一直等。
    /// </summary>
    private void ReplyFromDialog<T>(string id, T cancelled, Func<T> show)
    {
        BeginInvoke(new Action(() =>
        {
            T result = cancelled;
            try { result = show(); }
            catch (Exception ex) { Debug.WriteLine(ex); }
            finally { Reply(id, result); }
        }));
    }

    private void OnMessage(object sender, CoreWebView2WebMessageReceivedEventArgs e)
    {
        // 拖放文件：界面用 postMessageWithAdditionalObjects 把 File 交过来，这里换成本机路径
        if (e.AdditionalObjects != null && e.AdditionalObjects.Count > 0)
        {
            var paths = new string[0];
            string meta = null;
            try
            {
                paths = e.AdditionalObjects.OfType<CoreWebView2File>().Select(f => f.Path).Where(p => !string.IsNullOrEmpty(p)).ToArray();
                meta = e.TryGetWebMessageAsString();
            }
            catch (Exception ex) { Debug.WriteLine(ex); } // 读不到路径也往下走，界面会提示
            if (meta != null && meta.StartsWith("{", StringComparison.Ordinal))
            {
                var target = Json.Deserialize<Dictionary<string, object>>(meta);
                if (target != null && target.ContainsKey("type") && Convert.ToString(target["type"]) == "timeline-files")
                {
                    target["paths"] = paths;
                    view.CoreWebView2.PostWebMessageAsJson(Json.Serialize(target));
                    return;
                }
            }
            // 一个路径都没拿到也要告诉界面，不能没有反应
            view.CoreWebView2.PostWebMessageAsJson(Json.Serialize(new { type = "files-dropped", payload = paths }));
            return;
        }
        try
        {
            var root = Json.Deserialize<Dictionary<string, object>>(e.WebMessageAsJson);
            if (root == null) return;
            string type = root.TryGetValue("type", out var t) ? t as string ?? "" : "";
            string id = root.TryGetValue("id", out var i) ? i as string ?? "" : "";
            root.TryGetValue("payload", out var payload);
            switch (type)
            {
                case "window":
                    WindowAction(payload as string ?? "");
                    break;
                case "pick-files":
                    string kind = payload is Dictionary<string, object> pd && pd.TryGetValue("kind", out var k) ? k as string ?? "media" : "media";
                    ReplyFromDialog(id, new string[0], () => PickFiles(kind));
                    break;
                case "reveal":
                    string path = payload as string ?? "";
                    if (File.Exists(path)) Process.Start("explorer.exe", $"/select,\"{path}\"");
                    else if (Directory.Exists(path)) Process.Start("explorer.exe", $"\"{path}\"");
                    break;
                case "pick-folder":
                    ReplyFromDialog(id, "", () => payload is Dictionary<string, object> fd
                        ? PickFolder(fd.TryGetValue("initial", out var fi) ? fi as string ?? "" : "", fd.TryGetValue("title", out var ft) ? ft as string ?? "" : "")
                        : PickFolder(payload as string ?? ""));
                    break;
                case "pick-folders":
                    // 导入素材文件夹：资源管理器样式，可多选
                    string ft2 = payload is Dictionary<string, object> pf && pf.TryGetValue("title", out var t2) ? t2 as string ?? "" : "";
                    ReplyFromDialog(id, new string[0], () => FolderPicker.Pick(this, string.IsNullOrEmpty(ft2) ? "选择素材文件夹（含子文件夹，可多选）" : ft2, "", true));
                    break;
                case "zoom":
                    // 界面缩放（设置 → 通用），整页缩放，坐标计算不受影响
                    double z = payload == null ? 1 : Convert.ToDouble(payload, System.Globalization.CultureInfo.InvariantCulture);
                    if (z >= 0.5 && z <= 2) view.ZoomFactor = z;
                    break;
                case "open-path":
                    string target = payload as string ?? "";
                    if (File.Exists(target) || Directory.Exists(target))
                        Process.Start(new ProcessStartInfo(target) { UseShellExecute = true });
                    break;
            }
        }
        catch { }
    }

    private string[] PickFiles(string kind)
    {
        using var dlg = new OpenFileDialog
        {
            Multiselect = true,
            Title = "导入素材",
            Filter = kind == "audio"
                ? "音频|*.mp3;*.wav;*.m4a;*.aac;*.flac;*.ogg;*.opus;*.wma|全部文件|*.*"
                : "全部素材（视频 / 图片 / 音频）|*.mp4;*.mov;*.m4v;*.mkv;*.webm;*.avi;*.ts;*.mts;*.m2ts;*.flv;*.wmv;*.3gp;*.mpg;*.mpeg;*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.mp3;*.wav;*.m4a;*.aac;*.flac;*.ogg;*.opus;*.wma"
                  + "|视频|*.mp4;*.mov;*.m4v;*.mkv;*.webm;*.avi;*.ts;*.mts;*.m2ts;*.flv;*.wmv;*.3gp;*.mpg;*.mpeg|图片|*.png;*.jpg;*.jpeg;*.webp;*.bmp|音频|*.mp3;*.wav;*.m4a;*.aac;*.flac;*.ogg;*.opus;*.wma|全部文件|*.*",
        };
        return dlg.ShowDialog(this) == DialogResult.OK ? dlg.FileNames : new string[0];
    }

    private string PickFolder(string initial, string title = "")
    {
        if (!Directory.Exists(initial)) initial = Environment.GetFolderPath(Environment.SpecialFolder.MyVideos);
        var r = FolderPicker.Pick(this, string.IsNullOrEmpty(title) ? "导出到" : title, initial, false);
        return r.Length > 0 ? r[0] : "";
    }

    private void WindowAction(string action)
    {
        switch (action)
        {
            case "min": WindowState = FormWindowState.Minimized; break;
            case "max": WindowState = WindowState == FormWindowState.Maximized ? FormWindowState.Normal : FormWindowState.Maximized; break;
            case "close": Close(); break;
            case "drag":
                ReleaseCapture();
                SendMessage(Handle, WM_NCLBUTTONDOWN, (IntPtr)HTCAPTION, IntPtr.Zero);
                break;
        }
    }

    [DllImport("dwmapi.dll")]
    private static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int value, int size);
    protected override void OnHandleCreated(EventArgs e)
    {
        base.OnHandleCreated(e);
        int round = 2;
        DwmSetWindowAttribute(Handle, 33, ref round, sizeof(int));
    }

    protected override void OnResize(EventArgs e)
    {
        base.OnResize(e);
        // 最大化时去掉边距，避免盖住任务栏之外的 1px
        Padding = WindowState == FormWindowState.Maximized ? new Padding(0) : new Padding(GRIP / 3);
    }

    private const int WM_SIZE = 0x5, SIZE_MAXIMIZED = 2, WM_GETMINMAXINFO = 0x24;
    private const uint MONITOR_DEFAULTTONEAREST = 2, SWP_NOZORDER = 0x4, SWP_NOACTIVATE = 0x10;

    [StructLayout(LayoutKind.Sequential)] private struct RECT { public int Left, Top, Right, Bottom; public Rectangle R => Rectangle.FromLTRB(Left, Top, Right, Bottom); }
    [StructLayout(LayoutKind.Sequential)] private struct MONITORINFO { public int Size; public RECT Monitor, Work; public uint Flags; }
    [StructLayout(LayoutKind.Sequential)] private struct POINT { public int X, Y; }
    [StructLayout(LayoutKind.Sequential)] private struct MINMAXINFO { public POINT Reserved, MaxSize, MaxPosition, MinTrackSize, MaxTrackSize; }
    [DllImport("user32.dll")] private static extern IntPtr MonitorFromWindow(IntPtr h, uint flags);
    [DllImport("user32.dll")] private static extern bool GetMonitorInfo(IntPtr monitor, ref MONITORINFO info);
    [DllImport("user32.dll")] private static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] private static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);

    /// <summary>窗口现在所在的显示器：整块屏幕和去掉任务栏的工作区，都是桌面坐标。</summary>
    private static bool TryMonitor(IntPtr h, out Rectangle monitor, out Rectangle work)
    {
        var mi = new MONITORINFO { Size = Marshal.SizeOf(typeof(MONITORINFO)) };
        bool ok = GetMonitorInfo(MonitorFromWindow(h, MONITOR_DEFAULTTONEAREST), ref mi);
        monitor = mi.Monitor.R;
        work = mi.Work.R;
        return ok;
    }

    /// <summary>系统准备最大化时问位置和大小，每次都按当时所在的显示器回答。</summary>
    private static void AnswerMinMax(ref Message m)
    {
        if (!TryMonitor(m.HWnd, out var monitor, out var work)) return;
        var mmi = (MINMAXINFO)Marshal.PtrToStructure(m.LParam, typeof(MINMAXINFO));
        var max = WindowGeometry.Maximized(monitor, work);
        var min = WindowGeometry.MinTrack(new Size(mmi.MinTrackSize.X, mmi.MinTrackSize.Y), work);
        mmi.MaxPosition = new POINT { X = max.X, Y = max.Y };
        mmi.MaxSize = new POINT { X = max.Width, Y = max.Height };
        mmi.MinTrackSize = new POINT { X = min.Width, Y = min.Height };
        mmi.MaxTrackSize = new POINT { X = Math.Max(mmi.MaxTrackSize.X, max.Width), Y = Math.Max(mmi.MaxTrackSize.Y, max.Height) };
        Marshal.StructureToPtr(mmi, m.LParam, false);
    }

    private bool fixingMaximized;

    /// <summary>系统会按主屏换算副屏上的最大化大小，两块屏幕尺寸不同时可能有偏差。最大化以后核对一次，不在工作区就摆正。</summary>
    private void FixMaximized()
    {
        if (fixingMaximized || !TryMonitor(Handle, out _, out var work) || !GetWindowRect(Handle, out var now) || now.R == work) return;
        fixingMaximized = true;
        try { SetWindowPos(Handle, IntPtr.Zero, work.X, work.Y, work.Width, work.Height, SWP_NOZORDER | SWP_NOACTIVATE); }
        finally { fixingMaximized = false; }
    }

    protected override void WndProc(ref Message m)
    {
        base.WndProc(ref m);
        switch (m.Msg)
        {
            case WM_GETMINMAXINFO:
                AnswerMinMax(ref m); // 放在 base 之后：base 写入的最小尺寸要保留
                break;
            case WM_SIZE when m.WParam.ToInt64() == SIZE_MAXIMIZED:
                FixMaximized();
                break;
            case WM_NCHITTEST when WindowState != FormWindowState.Maximized:
                // 无边框窗口：边缘可拖动缩放
                int hit = WindowGeometry.EdgeHit(PointToClient(WindowGeometry.ScreenPoint(m.LParam.ToInt64())), ClientSize, GRIP);
                if (hit != 0) m.Result = (IntPtr)hit;
                break;
        }
    }

    protected override CreateParams CreateParams
    {
        get
        {
            var cp = base.CreateParams;
            cp.Style |= 0x00020000; // WS_MINIMIZEBOX：任务栏点击可最小化
            cp.ClassStyle |= 0x00020000; // CS_DROPSHADOW
            return cp;
        }
    }
}
