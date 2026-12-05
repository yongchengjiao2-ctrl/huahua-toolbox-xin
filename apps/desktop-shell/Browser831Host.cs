using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.IO;
using System.Linq;
using System.Net;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// SHA-256 verified Chrome extension staging helper (strictly rejects symlinks/reparse points),
    /// ported directly from original AssistantExtensionPackage.cs in pure C# 5.
    /// </summary>
    internal static class AssistantExtensionPackage831
    {
        public static string Prepare(string sourceDir, string cacheRoot)
        {
            string root = Path.GetFullPath(sourceDir).TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar;
            string[] files = Directory.GetFiles(sourceDir, "*", SearchOption.AllDirectories)
                .OrderBy(delegate(string p) { return p; }, StringComparer.OrdinalIgnoreCase)
                .ToArray();

            bool hasManifest = false;
            foreach (string f in files)
            {
                if (string.Equals(Path.GetFileName(f), "manifest.json", StringComparison.OrdinalIgnoreCase))
                {
                    hasManifest = true;
                    break;
                }
            }
            if (!hasManifest)
            {
                throw new IOException("831 扩展包缺少 manifest.json。");
            }

            var manifestLines = new List<string>(files.Length);
            foreach (string file in files)
            {
                if ((File.GetAttributes(file) & FileAttributes.ReparsePoint) != 0)
                {
                    throw new IOException("扩展包不能包含符号链接文件：" + file);
                }
                manifestLines.Add(file.Substring(root.Length) + "|" + ComputeFileSha256(file));
            }

            string digest;
            using (var sha = SHA256.Create())
            {
                byte[] bytes = Encoding.UTF8.GetBytes(string.Join("\n", manifestLines.ToArray()));
                digest = BitConverter.ToString(sha.ComputeHash(bytes)).Replace("-", "");
            }

            string target = Path.Combine(cacheRoot, digest);
            foreach (string file in files)
            {
                string relative = file.Substring(root.Length);
                string destination = Path.Combine(target, relative);
                string destDir = Path.GetDirectoryName(destination);
                if (!string.IsNullOrEmpty(destDir)) Directory.CreateDirectory(destDir);
                if (!File.Exists(destination) || ComputeFileSha256(destination) != ComputeFileSha256(file))
                {
                    File.Copy(file, destination, true);
                }
            }
            return target;
        }

        private static string ComputeFileSha256(string filePath)
        {
            using (FileStream stream = File.OpenRead(filePath))
            using (var sha = SHA256.Create())
            {
                return BitConverter.ToString(sha.ComputeHash(stream)).Replace("-", "");
            }
        }
    }

    /// <summary>
    /// Full 831 browser toolbar (Back / Forward / Reload / Home / Address / Fit / Zoom - / 100% / Zoom +),
    /// ported directly from original BrowserToolbar831.cs in pure C# 5.
    /// </summary>
    internal sealed class BrowserToolbar831 : Panel
    {
        public readonly TextBox Address = new TextBox();
        public readonly BrowserToolButton831 Back = new BrowserToolButton831("back", "后退", "");
        public readonly BrowserToolButton831 Forward = new BrowserToolButton831("forward", "前进", "");
        public readonly BrowserToolButton831 Reload = new BrowserToolButton831("reload", "刷新网页", "");
        public readonly BrowserToolButton831 Home = new BrowserToolButton831("home", "831 首页", "");
        public readonly BrowserToolButton831 Go = new BrowserToolButton831("forward", "前往地址", "");
        public readonly BrowserToolButton831 Fit = new BrowserToolButton831("fit", "适应窗口", "适应窗口");
        public readonly BrowserToolButton831 Minus = new BrowserToolButton831("minus", "缩小网页", "");
        public readonly BrowserToolButton831 Reset = new BrowserToolButton831("", "恢复原始大小（100%）", "100%");
        public readonly BrowserToolButton831 Plus = new BrowserToolButton831("plus", "放大网页", "");

        private readonly ToolTip tips = new ToolTip { InitialDelay = 350, ReshowDelay = 100, AutoPopDelay = 6000, ShowAlways = true };
        private readonly Panel addressShell = new Panel();
        private readonly Label addressMark = new Label { Text = "网址", TextAlign = ContentAlignment.MiddleCenter };
        private readonly Label zoomTitle = new Label { Text = "页面缩放", TextAlign = ContentAlignment.MiddleLeft };
        private readonly Label zoomStatus = new Label { TextAlign = ContentAlignment.MiddleLeft, AutoEllipsis = true };

        public event Action<string> NavigateRequested;
        public event Action<double?> ZoomRequested;
        public event Action<int> ZoomStepRequested;

        public BrowserToolbar831()
        {
            Name = "BrowserToolbar831";
            Height = 94;
            Dock = DockStyle.Top;
            BackColor = Color.FromArgb(243, 245, 249);
            ForeColor = Color.FromArgb(60, 64, 67);
            Font = new Font("Microsoft YaHei UI", 9f);
            Padding = Padding.Empty;
            SetStyle(ControlStyles.OptimizedDoubleBuffer | ControlStyles.AllPaintingInWmPaint, true);

            BrowserToolButton831[] buttons = new[] { Back, Forward, Reload, Home, Go, Fit, Minus, Reset, Plus };
            foreach (BrowserToolButton831 button in buttons)
            {
                Controls.Add(button);
                tips.SetToolTip(button, button.AccessibleName);
            }
            Back.Enabled = false;
            Forward.Enabled = false;
            tips.SetToolTip(Fit, "自动缩放网页，完整适应当前窗口");
            tips.SetToolTip(Minus, "缩小网页（每次 10%）");
            tips.SetToolTip(Plus, "放大网页（每次 10%）");
            tips.SetToolTip(Address, "输入网址后按 Enter 打开");
            tips.SetToolTip(addressMark, "当前网页地址");

            Address.Name = "BrowserAddress";
            Address.AccessibleName = "网页地址";
            Address.BorderStyle = BorderStyle.None;
            Address.BackColor = Color.White;
            Address.ForeColor = ForeColor;
            Address.Font = new Font("Segoe UI", 10f);
            Address.Text = "https://w2.831xz.com/";
            Address.KeyDown += delegate(object s, KeyEventArgs e)
            {
                if (e.KeyCode == Keys.Enter)
                {
                    if (NavigateRequested != null) NavigateRequested(Address.Text);
                    e.SuppressKeyPress = true;
                }
            };
            Address.Enter += delegate { addressShell.Invalidate(); };
            Address.Leave += delegate { addressShell.Invalidate(); };

            addressShell.BackColor = BackColor;
            addressMark.BackColor = Color.White;
            addressShell.Controls.Add(addressMark);
            addressShell.Controls.Add(Address);
            addressShell.Paint += delegate(object s, PaintEventArgs e)
            {
                e.Graphics.SmoothingMode = SmoothingMode.AntiAlias;
                using (GraphicsPath path = BrowserToolButton831.Round(new Rectangle(1, 1, addressShell.Width - 3, addressShell.Height - 3), 18))
                using (var fill = new SolidBrush(Color.White))
                using (var border = new Pen(Address.Focused ? Color.FromArgb(26, 115, 232) : Color.FromArgb(218, 223, 230), Address.Focused ? 2 : 1))
                {
                    e.Graphics.FillPath(fill, path);
                    e.Graphics.DrawPath(border, path);
                }
            };

            Controls.Add(addressShell);
            Controls.Add(zoomTitle);
            Controls.Add(zoomStatus);

            Go.Click += delegate { if (NavigateRequested != null) NavigateRequested(Address.Text); };
            Fit.Click += delegate { if (ZoomRequested != null) ZoomRequested(null); };
            Reset.Click += delegate { if (ZoomRequested != null) ZoomRequested(1.0); };
            Minus.Click += delegate { if (ZoomStepRequested != null) ZoomStepRequested(-1); };
            Plus.Click += delegate { if (ZoomStepRequested != null) ZoomStepRequested(1); };

            Resize += delegate { Arrange(); };
            Arrange();
            SetZoom(true, 1.0);
        }

        private void Arrange()
        {
            int x = 10;
            BrowserToolButton831[] navs = new[] { Back, Forward, Reload, Home };
            foreach (BrowserToolButton831 b in navs)
            {
                b.SetBounds(x, 7, 36, 36);
                x += 40;
            }
            Go.SetBounds(Math.Max(210, ClientSize.Width - 46), 7, 36, 36);
            addressShell.SetBounds(174, 6, Math.Max(32, Go.Left - 184), 38);
            addressMark.SetBounds(12, 8, 38, 22);
            Address.SetBounds(54, 10, Math.Max(8, addressShell.Width - 68), 22);
            zoomTitle.SetBounds(14, 56, 66, 28);
            Fit.SetBounds(82, 53, 112, 32);
            Minus.SetBounds(206, 53, 32, 32);
            Reset.SetBounds(240, 53, 64, 32);
            Plus.SetBounds(306, 53, 32, 32);
            zoomStatus.SetBounds(354, 53, Math.Max(0, ClientSize.Width - 368), 32);
            zoomStatus.Visible = ClientSize.Width >= 520;
        }

        public void SetNavigation(bool canBack, bool canForward)
        {
            Back.Enabled = canBack;
            Forward.Enabled = canForward;
        }

        public void SetZoom(bool fit, double zoom)
        {
            Fit.Selected = fit;
            zoomStatus.Text = (fit ? "自动适应 · " : "当前缩放 · ") + Math.Round(zoom * 100) + "%";
            tips.SetToolTip(zoomStatus, zoomStatus.Text + "；超出窗口的内容可横向或纵向滚动");
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing) tips.Dispose();
            base.Dispose(disposing);
        }
    }

    internal sealed class BrowserToolButton831 : Button
    {
        private readonly string icon;
        private bool hovered;
        private bool pressed;
        private bool selected;

        public bool Selected
        {
            get { return selected; }
            set { selected = value; Invalidate(); }
        }

        public BrowserToolButton831(string iconName, string accessibleName, string caption)
        {
            icon = iconName ?? "";
            Name = "Browser_" + (icon.Length == 0 ? "reset" : icon) + "_" + accessibleName;
            Text = caption ?? "";
            AccessibleName = accessibleName;
            AccessibleRole = AccessibleRole.PushButton;
            Size = new Size(36, 36);
            FlatStyle = FlatStyle.Flat;
            FlatAppearance.BorderSize = 0;
            Cursor = Cursors.Hand;
            Margin = Padding.Empty;
            Padding = Padding.Empty;
            Font = new Font("Microsoft YaHei UI", 9f);
            SetStyle(ControlStyles.UserPaint | ControlStyles.AllPaintingInWmPaint | ControlStyles.OptimizedDoubleBuffer, true);
        }

        public static GraphicsPath Round(Rectangle r, int radius)
        {
            int d = Math.Max(1, Math.Min(radius * 2, Math.Min(r.Width, r.Height)));
            var p = new GraphicsPath();
            p.AddArc(r.Left, r.Top, d, d, 180, 90);
            p.AddArc(r.Right - d, r.Top, d, d, 270, 90);
            p.AddArc(r.Right - d, r.Bottom - d, d, d, 0, 90);
            p.AddArc(r.Left, r.Bottom - d, d, d, 90, 90);
            p.CloseFigure();
            return p;
        }

        protected override void OnMouseEnter(EventArgs e) { hovered = true; Invalidate(); base.OnMouseEnter(e); }
        protected override void OnMouseLeave(EventArgs e) { hovered = false; pressed = false; Invalidate(); base.OnMouseLeave(e); }
        protected override void OnMouseDown(MouseEventArgs e) { pressed = true; Invalidate(); base.OnMouseDown(e); }
        protected override void OnMouseUp(MouseEventArgs e) { pressed = false; Invalidate(); base.OnMouseUp(e); }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            g.Clear(Parent != null ? Parent.BackColor : Color.White);
            g.SmoothingMode = SmoothingMode.AntiAlias;
            using (GraphicsPath shape = Round(new Rectangle(1, 1, Width - 3, Height - 3), Text.Length == 0 ? 18 : 8))
            {
                Color color = !Enabled
                    ? Color.FromArgb(172, 177, 184)
                    : selected ? Color.FromArgb(26, 115, 232) : Color.FromArgb(60, 64, 67);
                if (Enabled && (hovered || pressed || selected))
                {
                    Color bg = pressed
                        ? Color.FromArgb(210, 220, 234)
                        : selected ? Color.FromArgb(222, 235, 255) : Color.FromArgb(225, 229, 235);
                    using (var fill = new SolidBrush(bg))
                    {
                        g.FillPath(fill, shape);
                    }
                }
                if (Focused && ShowFocusCues)
                {
                    using (var focus = new Pen(Color.FromArgb(26, 115, 232), 1.5f))
                    {
                        g.DrawPath(focus, shape);
                    }
                }
                if (icon.Length > 0)
                {
                    GraphicsState saved = g.Save();
                    g.TranslateTransform(Text.Length == 0 ? (Width - 20) / 2f : 10f, (Height - 20) / 2f);
                    using (var pen = new Pen(color, 1.8f) { StartCap = LineCap.Round, EndCap = LineCap.Round, LineJoin = LineJoin.Round })
                    {
                        switch (icon)
                        {
                            case "back":
                                g.DrawLine(pen, 16, 10, 4, 10);
                                g.DrawLines(pen, new[] { new Point(9, 4), new Point(3, 10), new Point(9, 16) });
                                break;
                            case "forward":
                                g.DrawLine(pen, 4, 10, 16, 10);
                                g.DrawLines(pen, new[] { new Point(11, 4), new Point(17, 10), new Point(11, 16) });
                                break;
                            case "reload":
                                g.DrawArc(pen, 3, 3, 14, 14, 40, 290);
                                g.DrawLines(pen, new[] { new Point(12, 6), new Point(17, 6), new Point(17, 1) });
                                break;
                            case "home":
                                g.DrawLines(pen, new[] { new Point(2, 9), new Point(10, 2), new Point(18, 9) });
                                g.DrawLines(pen, new[] { new Point(5, 8), new Point(5, 17), new Point(9, 17), new Point(9, 12), new Point(12, 12), new Point(12, 17), new Point(16, 17), new Point(16, 8) });
                                break;
                            case "minus":
                                g.DrawLine(pen, 4, 10, 16, 10);
                                break;
                            case "plus":
                                g.DrawLine(pen, 4, 10, 16, 10);
                                g.DrawLine(pen, 10, 4, 10, 16);
                                break;
                            case "fit":
                                g.DrawRectangle(pen, 2, 4, 16, 12);
                                g.DrawLine(pen, 6, 8, 14, 8);
                                g.DrawLine(pen, 6, 12, 14, 12);
                                break;
                        }
                    }
                    g.Restore(saved);
                }
                if (Text.Length > 0)
                {
                    TextRenderer.DrawText(
                        g, Text, Font,
                        new Rectangle(icon.Length > 0 ? 34 : 0, 0, Width - (icon.Length > 0 ? 38 : 0), Height),
                        color,
                        TextFormatFlags.HorizontalCenter | TextFormatFlags.VerticalCenter | TextFormatFlags.NoPadding);
                }
            }
        }
    }

    /// <summary>
    /// Desktop 1920px viewport scaler for 831 website so fixed toolbars never clip at narrow widths.
    /// Ported from original DesktopWebViewport.cs in pure C# 5.
    /// </summary>
    internal sealed class DesktopWebViewport831 : Panel
    {
        public const int DesktopWidth = 1920;
        public const int DesktopHeight = 900;
        public readonly WebView2 Browser;
        private bool fitToWindow = true;
        private double pageZoom = 1.0;
        private bool arranging;
        private bool browserReady;

        public bool FitToWindow { get { return fitToWindow; } }
        public double PageZoom { get { return pageZoom; } }
        public event Action ViewChanged;

        public DesktopWebViewport831(WebView2 browser)
        {
            Browser = browser;
            Dock = DockStyle.Fill;
            AutoScroll = true;
            BackColor = Color.White;
            browser.Dock = DockStyle.None;
            browser.Anchor = AnchorStyles.Top | AnchorStyles.Left;
            Controls.Add(browser);

            Layout += delegate { ArrangePage(); };
            browser.CoreWebView2InitializationCompleted += delegate(object s, CoreWebView2InitializationCompletedEventArgs args)
            {
                if (!args.IsSuccess) return;
                BeginInvoke(new Action(delegate
                {
                    if (IsDisposed || browser.IsDisposed || browser.CoreWebView2 == null) return;
                    browserReady = true;
                    browser.CoreWebView2.Settings.IsZoomControlEnabled = false;
                    ArrangePage();
                }));
            };
        }

        public void SetPageZoom(double? zoom)
        {
            fitToWindow = !zoom.HasValue;
            if (zoom.HasValue) pageZoom = Math.Max(0.1, Math.Min(2.0, zoom.Value));
            AutoScrollPosition = Point.Empty;
            ArrangePage();
        }

        public void ArrangePage()
        {
            if (arranging || IsDisposed || Browser.IsDisposed || ClientSize.Width < 1 || ClientSize.Height < 1) return;
            arranging = true;
            try
            {
                double dpi = DeviceDpi / 96.0;
                if (dpi <= 0.1) dpi = 1.0;
                if (fitToWindow)
                {
                    pageZoom = Math.Max(0.1, Math.Min(1.0, (Width - SystemInformation.VerticalScrollBarWidth - 1) / (DesktopWidth * dpi)));
                }
                int minWidth = (int)Math.Ceiling(DesktopWidth * dpi * pageZoom);
                int minHeight = (int)Math.Ceiling(DesktopHeight * dpi * pageZoom);
                bool horizontal = minWidth > Width;
                bool vertical = minHeight > Height;
                for (int pass = 0; pass < 2; pass++)
                {
                    horizontal = minWidth > Width - (vertical ? SystemInformation.VerticalScrollBarWidth : 0);
                    vertical = minHeight > Height - (horizontal ? SystemInformation.HorizontalScrollBarHeight : 0);
                }
                var size = new Size(
                    Math.Max(Width - (vertical ? SystemInformation.VerticalScrollBarWidth : 0), minWidth),
                    Math.Max(Height - (horizontal ? SystemInformation.HorizontalScrollBarHeight : 0), minHeight));
                if (browserReady && Browser.CoreWebView2 != null && Math.Abs(Browser.ZoomFactor - pageZoom) > 0.0001)
                {
                    Browser.ZoomFactor = pageZoom;
                }
                if (Browser.Size != size) Browser.Size = size;
                if (AutoScrollMinSize != size) AutoScrollMinSize = size;
                if (ViewChanged != null) ViewChanged();
            }
            finally
            {
                arranging = false;
            }
        }
    }

    /// <summary>
    /// Split-screen 831 built-in WebView2 browser (left) + real loaded Chrome extension popup.html (right).
    /// </summary>
    internal sealed class Browser831WorkspacePanel : UserControl
    {
        public const string Default831Url = "https://w2.831xz.com/";

        private readonly string baseDir;
        private readonly Action onToggleWindowMode;
        private readonly SemaphoreSlim extensionInstallGate = new SemaphoreSlim(1, 1);

        private readonly Panel topHeader;
        private readonly Label headerLabel;
        private readonly Button reloadPluginBtn;
        private readonly Button reinstallExtBtn;
        private readonly Button popoutBtn;

        private readonly SplitContainer split;
        private readonly BrowserToolbar831 toolbar;
        private readonly DesktopWebViewport831 viewport;
        private readonly WebView2 siteWebView;
        private readonly WebView2 assistantWebView;
        private readonly Label loadingLabel;

        private CoreWebView2Environment webEnv831;
        private string loadedExtensionId = "";
        private bool initialized;
        private bool initializing;

        public string LoadedExtensionId { get { return loadedExtensionId; } }

        public Browser831WorkspacePanel(string appBaseDir, Action toggleWindowModeCallback)
        {
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onToggleWindowMode = toggleWindowModeCallback;

            BackColor = Color.FromArgb(243, 245, 249);
            Font = new Font("Microsoft YaHei UI", 9f);

            // Compact top bar for extension controls & standalone window toggle
            topHeader = new Panel
            {
                Dock = DockStyle.Top,
                Height = 36,
                BackColor = Color.FromArgb(236, 245, 239),
                Padding = new Padding(10, 4, 10, 4)
            };
            topHeader.Paint += delegate(object s, PaintEventArgs pe)
            {
                using (var pen = new Pen(Color.FromArgb(204, 224, 212)))
                {
                    pe.Graphics.DrawLine(pen, 0, topHeader.Height - 1, topHeader.Width, topHeader.Height - 1);
                }
            };

            headerLabel = new Label
            {
                Text = "🧩 831 工具助手 · 内置浏览器 + Chrome 扩展插件直出",
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = Color.FromArgb(24, 72, 48),
                Font = new Font("Microsoft YaHei UI", 9.2f, FontStyle.Bold),
                AutoEllipsis = true
            };

            reloadPluginBtn = CreateActionButton("🔄 刷新插件", 92, false);
            reloadPluginBtn.Click += delegate
            {
                if (assistantWebView != null && assistantWebView.CoreWebView2 != null && !string.IsNullOrEmpty(loadedExtensionId))
                {
                    assistantWebView.CoreWebView2.Navigate("chrome-extension://" + loadedExtensionId + "/popup.html?v=" + DateTime.UtcNow.Ticks);
                }
            };

            reinstallExtBtn = CreateActionButton("♻ 重新加载扩展", 118, false);
            reinstallExtBtn.Click += delegate { Task ignored = ReloadExtensionAsync(); };

            popoutBtn = CreateActionButton("🗗 独立大窗", 98, true);
            popoutBtn.Click += delegate
            {
                if (onToggleWindowMode != null) onToggleWindowMode();
            };

            var rightFlow = new FlowLayoutPanel
            {
                Dock = DockStyle.Right,
                AutoSize = true,
                WrapContents = false,
                FlowDirection = FlowDirection.LeftToRight,
                BackColor = Color.Transparent,
                Padding = new Padding(0, 1, 0, 0)
            };
            rightFlow.Controls.Add(reloadPluginBtn);
            rightFlow.Controls.Add(reinstallExtBtn);
            rightFlow.Controls.Add(popoutBtn);

            topHeader.Controls.Add(headerLabel);
            topHeader.Controls.Add(rightFlow);

            split = new SplitContainer
            {
                Dock = DockStyle.Fill,
                FixedPanel = FixedPanel.Panel2,
                SplitterWidth = 5,
                BackColor = Color.FromArgb(216, 226, 220)
            };

            toolbar = new BrowserToolbar831();
            siteWebView = new WebView2 { BackColor = Color.White };
            viewport = new DesktopWebViewport831(siteWebView);

            assistantWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                BackColor = Color.White
            };

            loadingLabel = new Label
            {
                Text = "🧩 正在启动 831 内置工作浏览器并加载 Chrome 扩展插件…",
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleCenter,
                ForeColor = Color.FromArgb(52, 74, 62),
                BackColor = Color.White,
                Font = new Font("Microsoft YaHei UI", 10.5f)
            };

            split.Panel1.Controls.Add(viewport);
            split.Panel1.Controls.Add(toolbar);
            split.Panel1.Controls.Add(loadingLabel);
            loadingLabel.BringToFront();

            split.Panel2.Controls.Add(assistantWebView);

            toolbar.Back.Click += delegate
            {
                if (siteWebView != null && siteWebView.CoreWebView2 != null && siteWebView.CoreWebView2.CanGoBack)
                    siteWebView.CoreWebView2.GoBack();
            };
            toolbar.Forward.Click += delegate
            {
                if (siteWebView != null && siteWebView.CoreWebView2 != null && siteWebView.CoreWebView2.CanGoForward)
                    siteWebView.CoreWebView2.GoForward();
            };
            toolbar.Reload.Click += delegate
            {
                if (siteWebView != null && siteWebView.CoreWebView2 != null)
                    siteWebView.CoreWebView2.Reload();
            };
            toolbar.Home.Click += delegate { NavigateSite(Default831Url); };
            toolbar.NavigateRequested += NavigateSite;
            toolbar.ZoomRequested += delegate(double? zoom) { viewport.SetPageZoom(zoom); };
            toolbar.ZoomStepRequested += delegate(int step) { viewport.SetPageZoom(viewport.PageZoom + step * 0.1); };
            viewport.ViewChanged += delegate { toolbar.SetZoom(viewport.FitToWindow, viewport.PageZoom); };
            toolbar.SetZoom(viewport.FitToWindow, viewport.PageZoom);

            Controls.Add(split);
            Controls.Add(topHeader);

            Resize += delegate { ConfigureSplitter(); };
        }

        private static Button CreateActionButton(string text, int width, bool primary)
        {
            var btn = new Button
            {
                Text = text,
                Width = width,
                Height = 26,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Margin = new Padding(6, 0, 0, 0),
                Font = new Font("Microsoft YaHei UI", 8.6f, primary ? FontStyle.Bold : FontStyle.Regular),
                BackColor = primary ? Color.FromArgb(24, 128, 80) : Color.White,
                ForeColor = primary ? Color.White : Color.FromArgb(30, 76, 52)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(174, 206, 186);
            return btn;
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            popoutBtn.Text = isStandalone ? "⤵ 停靠回工作台" : "🗗 独立大窗";
        }

        public void ConfigureSplitter()
        {
            if (split == null || split.IsDisposed) return;
            int available = Math.Max(0, split.ClientSize.Width - split.SplitterWidth);
            if (available < 80) return;

            int panel1Min = Math.Min(320, available);
            int panel2Min = Math.Min(365, Math.Max(0, available - panel1Min));
            int preferred = available - 420;
            int maximum = available - panel2Min;
            int safeDistance = Math.Max(panel1Min, Math.Min(maximum, preferred));

            split.Panel1MinSize = 0;
            split.Panel2MinSize = 0;
            split.SplitterDistance = Math.Max(0, Math.Min(available, safeDistance));
            split.Panel1MinSize = panel1Min;
            split.Panel2MinSize = panel2Min;
        }

        public async Task EnsureInitializedAsync(string targetUrl)
        {
            string urlToLoad = NormalizeAddress(string.IsNullOrWhiteSpace(targetUrl) ? Default831Url : targetUrl);
            if (initialized)
            {
                ConfigureSplitter();
                if (!string.IsNullOrWhiteSpace(targetUrl) && siteWebView != null && siteWebView.CoreWebView2 != null)
                {
                    string current = siteWebView.Source != null ? siteWebView.Source.ToString() : "";
                    if (!string.Equals(current, urlToLoad, StringComparison.OrdinalIgnoreCase))
                    {
                        siteWebView.CoreWebView2.Navigate(urlToLoad);
                    }
                }
                return;
            }
            if (initializing) return;
            initializing = true;

            try
            {
                ConfigureSplitter();
                if (webEnv831 == null)
                {
                    webEnv831 = await Create831WebEnvironmentAsync();
                }
                if (IsDisposed) return;

                await siteWebView.EnsureCoreWebView2Async(webEnv831);
                await assistantWebView.EnsureCoreWebView2Async(webEnv831);
                if (IsDisposed) return;

                string extDir = RuntimeLinksStore.Resolve831ExtensionDir(baseDir);
                if (!string.IsNullOrEmpty(extDir))
                {
                    string episodeCapturePath = Path.Combine(extDir, "episode-capture.js");
                    if (File.Exists(episodeCapturePath))
                    {
                        try
                        {
                            await siteWebView.CoreWebView2.AddScriptToExecuteOnDocumentCreatedAsync(
                                File.ReadAllText(episodeCapturePath, Encoding.UTF8));
                        }
                        catch { }
                    }
                }

                siteWebView.CoreWebView2.Settings.AreHostObjectsAllowed = false;
                assistantWebView.CoreWebView2.Settings.AreHostObjectsAllowed = false;

                siteWebView.CoreWebView2.SourceChanged += delegate
                {
                    if (!IsDisposed && siteWebView.Source != null)
                    {
                        toolbar.Address.Text = siteWebView.Source.ToString();
                    }
                };
                siteWebView.CoreWebView2.HistoryChanged += delegate
                {
                    if (!IsDisposed && siteWebView.CoreWebView2 != null)
                    {
                        toolbar.SetNavigation(siteWebView.CoreWebView2.CanGoBack, siteWebView.CoreWebView2.CanGoForward);
                    }
                };
                siteWebView.CoreWebView2.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs e)
                {
                    if (e == null || string.IsNullOrWhiteSpace(e.Uri)) return;
                    Uri reqUri;
                    if (!Uri.TryCreate(e.Uri, UriKind.Absolute, out reqUri)) return;
                    if (reqUri.Host.EndsWith("831xz.com", StringComparison.OrdinalIgnoreCase))
                    {
                        e.Handled = true;
                        siteWebView.CoreWebView2.Navigate(reqUri.AbsoluteUri);
                    }
                    else if (string.Equals(reqUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                             string.Equals(reqUri.Scheme, "https", StringComparison.OrdinalIgnoreCase))
                    {
                        e.Handled = true;
                        try { Process.Start(new ProcessStartInfo(reqUri.AbsoluteUri) { UseShellExecute = true }); } catch { }
                    }
                };

                // Install the Chrome extension BEFORE navigating to 831 so content scripts attach immediately.
                await InstallAndShowExtensionAsync(false);

                siteWebView.CoreWebView2.Navigate(urlToLoad);
                loadingLabel.Visible = false;
                initialized = true;
                ConfigureSplitter();
            }
            catch (Exception ex)
            {
                if (!IsDisposed)
                {
                    loadingLabel.Text = "831 内置工作区启动失败\r\n\r\n" + ex.Message;
                    loadingLabel.ForeColor = Color.Firebrick;
                    loadingLabel.Visible = true;
                }
            }
            finally
            {
                initializing = false;
            }
        }

        private async Task ReloadExtensionAsync()
        {
            if (siteWebView == null || siteWebView.CoreWebView2 == null) return;
            await InstallAndShowExtensionAsync(true);
            if (siteWebView.CoreWebView2 != null)
            {
                siteWebView.CoreWebView2.Reload();
            }
        }

        private async Task InstallAndShowExtensionAsync(bool forceReinstall)
        {
            await extensionInstallGate.WaitAsync();
            try
            {
                string extDir = RuntimeLinksStore.Resolve831ExtensionDir(baseDir);
                if (string.IsNullOrEmpty(extDir) || !Directory.Exists(extDir))
                {
                    throw new DirectoryNotFoundException("未找到 831 扩展目录（tools\\831-extension\\manifest.json）。");
                }

                CoreWebView2 core = siteWebView.CoreWebView2;
                IReadOnlyList<CoreWebView2BrowserExtension> all = await core.Profile.GetBrowserExtensionsAsync();
                var installed831 = new List<CoreWebView2BrowserExtension>();
                foreach (CoreWebView2BrowserExtension item in all)
                {
                    if (item != null && !string.IsNullOrEmpty(item.Name) &&
                        item.Name.IndexOf("831", StringComparison.OrdinalIgnoreCase) >= 0)
                    {
                        installed831.Add(item);
                    }
                }

                CoreWebView2BrowserExtension activeExt = null;
                if (!forceReinstall && !string.IsNullOrWhiteSpace(loadedExtensionId))
                {
                    foreach (CoreWebView2BrowserExtension item in installed831)
                    {
                        if (string.Equals(item.Id, loadedExtensionId, StringComparison.Ordinal))
                        {
                            activeExt = item;
                            break;
                        }
                    }
                }

                if (activeExt == null)
                {
                    string cacheRoot = Path.Combine(RuntimeLinksStore.GetDataRoot(), "831ExtensionPackages");
                    string preparedDir = await Task.Run(delegate
                    {
                        return AssistantExtensionPackage831.Prepare(extDir, cacheRoot);
                    });
                    foreach (CoreWebView2BrowserExtension old in installed831)
                    {
                        try { await old.RemoveAsync(); } catch { }
                    }
                    activeExt = await core.Profile.AddBrowserExtensionAsync(preparedDir);
                }

                loadedExtensionId = activeExt.Id;
                headerLabel.Text = "🧩 831 工具助手 · 扩展插件已直出 (" + activeExt.Name + ")";
                assistantWebView.CoreWebView2.Navigate("chrome-extension://" + activeExt.Id + "/popup.html?v=6.0.0");
            }
            catch (Exception ex)
            {
                if (!IsDisposed && assistantWebView != null && assistantWebView.CoreWebView2 != null)
                {
                    assistantWebView.CoreWebView2.NavigateToString(BuildFallbackHtml(ex.Message));
                }
            }
            finally
            {
                extensionInstallGate.Release();
            }
        }

        private static async Task<CoreWebView2Environment> Create831WebEnvironmentAsync()
        {
            string envData = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
            string root = !string.IsNullOrWhiteSpace(envData)
                ? envData.Trim()
                : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolbox");
            Directory.CreateDirectory(root);

            string userData = Path.Combine(root, "WebView2-831-v5.1.20");
            const string args = "--disable-background-timer-throttling --disable-renderer-backgrounding --disable-backgrounding-occluded-windows";
            try
            {
                var opts = new CoreWebView2EnvironmentOptions
                {
                    AreBrowserExtensionsEnabled = true,
                    AdditionalBrowserArguments = args
                };
                return await CoreWebView2Environment.CreateAsync(null, userData, opts);
            }
            catch
            {
                // Fallback outside catch block (C# 5 prohibits await inside catch).
            }

            string safeUserData = Path.Combine(root, "WebView2-831-safe");
            var safeOpts = new CoreWebView2EnvironmentOptions
            {
                AreBrowserExtensionsEnabled = true,
                AdditionalBrowserArguments = args
            };
            return await CoreWebView2Environment.CreateAsync(null, safeUserData, safeOpts);
        }

        private void NavigateSite(string rawInput)
        {
            if (siteWebView == null || siteWebView.CoreWebView2 == null) return;
            string url = NormalizeAddress(rawInput);
            if (!string.IsNullOrEmpty(url))
            {
                toolbar.Address.Text = url;
                siteWebView.CoreWebView2.Navigate(url);
            }
        }

        private static string NormalizeAddress(string raw)
        {
            string text = (raw ?? "").Trim();
            if (string.IsNullOrEmpty(text)) return Default831Url;
            if (text.IndexOf("://", StringComparison.Ordinal) < 0)
            {
                text = "https://" + text;
            }
            Uri parsed;
            if (!Uri.TryCreate(text, UriKind.Absolute, out parsed)) return Default831Url;
            if (!string.Equals(parsed.Scheme, "https", StringComparison.OrdinalIgnoreCase) &&
                !string.Equals(parsed.Scheme, "http", StringComparison.OrdinalIgnoreCase))
            {
                return Default831Url;
            }
            return parsed.AbsoluteUri;
        }

        private static string BuildFallbackHtml(string errorMessage)
        {
            string safe = WebUtility.HtmlEncode(errorMessage ?? "");
            return "<!doctype html><html><head><meta charset=\"utf-8\"><style>" +
                   "body{margin:0;padding:18px;font-family:'Microsoft YaHei UI',sans-serif;background:#fffaf0;color:#432f1f}" +
                   ".card{border:1px solid #f0c46a;border-radius:16px;padding:18px;background:#fff7dc}" +
                   ".title{font-size:18px;font-weight:700;margin:6px 0 10px}.hint{line-height:1.7;color:#7e694e;font-size:13px}" +
                   ".err{margin-top:12px;padding:10px;border-radius:10px;background:#fff0ee;color:#b91c1c;font-size:12px;word-break:break-all}" +
                   "</style></head><body><div class=\"card\"><div class=\"title\">🧩 831 扩展插件加载提示</div>" +
                   "<div class=\"hint\">左侧 831 浏览器已正常启动。右侧扩展插件未能自动挂载，可点击顶部「重新加载扩展」重试。</div>" +
                   "<div class=\"err\">" + safe + "</div></div></body></html>";
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                extensionInstallGate.Dispose();
                if (siteWebView != null) { try { siteWebView.Dispose(); } catch { } }
                if (assistantWebView != null) { try { assistantWebView.Dispose(); } catch { } }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Coordinates the persistent Browser831WorkspacePanel between docked overlay inside StudioShellForm
    /// and a standalone window, preserving cookies, session, and loaded Chrome extension across tab switches.
    /// </summary>
    internal sealed class Browser831HostController : IDisposable
    {
        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private Browser831WorkspacePanel panel;
        private Form standaloneForm;
        private bool isDocked;
        private Rectangle lastDockBounds = Rectangle.Empty;

        public string LoadedExtensionId
        {
            get { return panel != null && !panel.IsDisposed ? panel.LoadedExtensionId : ""; }
        }

        public Browser831HostController(StudioShellForm shell, string appBaseDir)
        {
            ownerShell = shell;
            baseDir = appBaseDir;
        }

        private Browser831WorkspacePanel EnsurePanel()
        {
            if (panel == null || panel.IsDisposed)
            {
                panel = new Browser831WorkspacePanel(baseDir, ToggleDockWindowMode);
            }
            return panel;
        }

        public async Task OpenAsync(string mode, string url, Rectangle dockBounds)
        {
            if (ownerShell.IsDisposed) return;
            Browser831WorkspacePanel p = EnsurePanel();
            bool openWindow = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);

            if (openWindow)
            {
                AttachToStandaloneWindow(p);
            }
            else
            {
                AttachDocked(p, dockBounds);
            }
            await p.EnsureInitializedAsync(url);
        }

        public void UpdateDockBounds(Rectangle dockBounds)
        {
            if (dockBounds.Width <= 0 || dockBounds.Height <= 0) return;
            lastDockBounds = ClampToShellClient(dockBounds);
            if (isDocked && panel != null && !panel.IsDisposed && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Bounds = lastDockBounds;
                panel.ConfigureSplitter();
            }
        }

        public void HideDock()
        {
            if (panel != null && !panel.IsDisposed && isDocked && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Visible = false;
            }
        }

        private void ToggleDockWindowMode()
        {
            if (panel == null || panel.IsDisposed) return;
            if (isDocked)
            {
                AttachToStandaloneWindow(panel);
            }
            else
            {
                Rectangle target = !lastDockBounds.IsEmpty
                    ? lastDockBounds
                    : new Rectangle(240, 56, Math.Max(400, ownerShell.ClientSize.Width - 240), Math.Max(300, ownerShell.ClientSize.Height - 56));
                AttachDocked(panel, target);
            }
        }

        private void AttachDocked(Browser831WorkspacePanel p, Rectangle bounds)
        {
            if (standaloneForm != null && !standaloneForm.IsDisposed)
            {
                if (ReferenceEquals(p.Parent, standaloneForm))
                {
                    standaloneForm.Controls.Remove(p);
                }
                standaloneForm.Hide();
            }

            Rectangle rect = ClampToShellClient(bounds);
            lastDockBounds = rect;
            p.Dock = DockStyle.None;
            p.Bounds = rect;
            p.SetStandaloneMode(false);

            if (!ReferenceEquals(p.Parent, ownerShell))
            {
                ownerShell.Controls.Add(p);
            }
            p.Visible = true;
            p.BringToFront();
            p.ConfigureSplitter();
            isDocked = true;
        }

        private void AttachToStandaloneWindow(Browser831WorkspacePanel p)
        {
            if (ReferenceEquals(p.Parent, ownerShell))
            {
                ownerShell.Controls.Remove(p);
            }
            isDocked = false;

            if (standaloneForm == null || standaloneForm.IsDisposed)
            {
                standaloneForm = new Form
                {
                    Text = "🧩 831 工具助手 · 内置浏览器 + Chrome 扩展（独立大窗）",
                    Size = new Size(1460, 900),
                    MinimumSize = new Size(980, 620),
                    StartPosition = FormStartPosition.CenterScreen,
                    ShowInTaskbar = true,
                    BackColor = Color.White
                };
                if (ownerShell.Icon != null) standaloneForm.Icon = ownerShell.Icon;
                standaloneForm.FormClosing += delegate(object s, FormClosingEventArgs e)
                {
                    if (!ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                    {
                        e.Cancel = true;
                        standaloneForm.Hide();
                    }
                };
            }

            p.Dock = DockStyle.Fill;
            p.SetStandaloneMode(true);
            if (!ReferenceEquals(p.Parent, standaloneForm))
            {
                standaloneForm.Controls.Add(p);
            }
            p.Visible = true;

            if (!standaloneForm.Visible) standaloneForm.Show();
            if (standaloneForm.WindowState == FormWindowState.Minimized) standaloneForm.WindowState = FormWindowState.Normal;
            standaloneForm.BringToFront();
            standaloneForm.Activate();
            p.ConfigureSplitter();
        }

        private Rectangle ClampToShellClient(Rectangle raw)
        {
            int cw = Math.Max(320, ownerShell.ClientSize.Width);
            int ch = Math.Max(240, ownerShell.ClientSize.Height);
            if (raw.Width < 100 || raw.Height < 100)
            {
                return new Rectangle(240, 56, Math.Max(320, cw - 240), Math.Max(240, ch - 56));
            }
            int x = Math.Max(0, Math.Min(cw - 120, raw.X));
            int y = Math.Max(0, Math.Min(ch - 120, raw.Y));
            int w = Math.Max(120, Math.Min(cw - x, raw.Width));
            int h = Math.Max(120, Math.Min(ch - y, raw.Height));
            return new Rectangle(x, y, w, h);
        }

        public void Dispose()
        {
            if (panel != null)
            {
                try { panel.Dispose(); } catch { }
                panel = null;
            }
            if (standaloneForm != null)
            {
                try
                {
                    if (!standaloneForm.IsDisposed) standaloneForm.Close();
                    standaloneForm.Dispose();
                }
                catch { }
                standaloneForm = null;
            }
        }
    }
}
