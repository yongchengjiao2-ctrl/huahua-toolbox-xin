using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Net;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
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
    /// Sleek 38px single-row 831 browser toolbar:
    /// Left: [←] [→] + clean URL/status display
    /// Right: [831 工具箱] [独立窗口] [大窗] [浏览器打开]
    /// </summary>
    internal sealed class BrowserToolbar831 : Panel
    {
        public readonly TextBox Address = new TextBox();
        public readonly BrowserToolButton831 Back = new BrowserToolButton831("back", "后退", "");
        public readonly BrowserToolButton831 Forward = new BrowserToolButton831("forward", "前进", "");
        public readonly BrowserToolButton831 Reload = new BrowserToolButton831("reload", "刷新网页", "刷新");
        public readonly BrowserToolButton831 Home = new BrowserToolButton831("home", "831 首页", "");
        public readonly BrowserToolButton831 Go = new BrowserToolButton831("forward", "前往地址", "");
        public readonly BrowserToolButton831 Fit = new BrowserToolButton831("fit", "适应窗口", "适应窗口");
        public readonly BrowserToolButton831 Minus = new BrowserToolButton831("minus", "缩小网页", "");
        public readonly BrowserToolButton831 Reset = new BrowserToolButton831("", "恢复原始大小（100%）", "100%");
        public readonly BrowserToolButton831 Plus = new BrowserToolButton831("plus", "放大网页", "");
        public readonly BrowserToolButton831 RouteW2 = new BrowserToolButton831("", "831 官网 w2.831xz.com", "w2");
        public readonly BrowserToolButton831 DirectBypass = new BrowserToolButton831("", "物理网卡直连桥", "直连");
        public readonly BrowserToolButton831 ToolboxToggle = new BrowserToolButton831("", "展开或收起右侧 831 工具箱扩展面板", "831 工具箱");
        public readonly BrowserToolButton831 StandaloneWindow = new BrowserToolButton831("", "弹出独立窗口或停靠回工作台", "独立窗口");
        public readonly BrowserToolButton831 Popout = new BrowserToolButton831("", "大窗全屏显示或还原窗口大小", "大窗");
        public readonly BrowserToolButton831 OpenExternal = new BrowserToolButton831("", "在系统默认浏览器直接打开 w2.831xz.com", "浏览器打开");

        private readonly ToolTip tips = new ToolTip { InitialDelay = 350, ReshowDelay = 100, AutoPopDelay = 6000, ShowAlways = true };
        private readonly Panel addressShell = new Panel();
        private readonly Label addressMark = new Label { Text = "网址", TextAlign = ContentAlignment.MiddleCenter, Visible = false };
        private readonly Label zoomTitle = new Label { Text = "缩放", TextAlign = ContentAlignment.MiddleLeft, Visible = false };
        private readonly Label zoomStatus = new Label { TextAlign = ContentAlignment.MiddleLeft, AutoEllipsis = true, Visible = false };

        private Color inputBgColor = Color.White;
        private Color borderColor = Color.FromArgb(218, 223, 230);
        private Color accentColor = Color.FromArgb(232, 148, 46);

        public event Action<string> NavigateRequested;
        public event Action<double?> ZoomRequested;
        public event Action<int> ZoomStepRequested;
        public event Action<string> RouteSwitchRequested;
        public event Action DirectBypassToggleRequested;
        public event Action OpenExternalRequested;
        public event Action ToolboxToggleRequested;
        public event Action StandaloneToggleRequested;
        public event Action PopoutRequested;

        public BrowserToolbar831()
        {
            Name = "BrowserToolbar831";
            Height = 38;
            Dock = DockStyle.Top;
            BackColor = Color.FromArgb(250, 247, 242);
            ForeColor = Color.FromArgb(60, 64, 67);
            Font = new Font("Microsoft YaHei UI", 8.8f);
            Padding = Padding.Empty;
            SetStyle(ControlStyles.OptimizedDoubleBuffer | ControlStyles.AllPaintingInWmPaint | ControlStyles.ResizeRedraw, true);

            BrowserToolButton831[] buttons = new[]
            {
                Back, Forward, Reload, Home, Go, Fit, Minus, Reset, Plus,
                RouteW2, DirectBypass, ToolboxToggle, StandaloneWindow, Popout, OpenExternal
            };
            foreach (BrowserToolButton831 button in buttons)
            {
                Controls.Add(button);
                tips.SetToolTip(button, button.AccessibleName);
            }

            // Ultra-clean single bar: hide Reload, RouteW2, DirectBypass, and legacy zoom controls
            Reload.Visible = false;
            Home.Visible = false;
            Go.Visible = false;
            Fit.Visible = false;
            Minus.Visible = false;
            Reset.Visible = false;
            Plus.Visible = false;
            RouteW2.Visible = false;
            DirectBypass.Visible = false;

            ToolboxToggle.Visible = true;
            StandaloneWindow.Visible = true;
            Popout.Visible = true;
            OpenExternal.Visible = true;

            Back.Enabled = false;
            Forward.Enabled = false;
            tips.SetToolTip(Address, "当前连接：https://w2.831xz.com/（按 Enter 可跳转）");
            tips.SetToolTip(ToolboxToggle, "展开或收起右侧 831 工具箱扩展面板");
            tips.SetToolTip(StandaloneWindow, "弹出独立窗口或停靠回工作台");
            tips.SetToolTip(Popout, "最大化大窗浏览或还原窗口");
            tips.SetToolTip(OpenExternal, "在系统默认浏览器直接打开 w2.831xz.com");

            Address.Name = "BrowserAddress";
            Address.AccessibleName = "网页地址";
            Address.BorderStyle = BorderStyle.None;
            Address.BackColor = inputBgColor;
            Address.ForeColor = ForeColor;
            Address.Font = new Font("Segoe UI", 9.2f);
            Address.Text = Browser831WorkspacePanel.Default831Url;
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
            addressShell.Controls.Add(addressMark);
            addressShell.Controls.Add(Address);
            addressShell.Paint += delegate(object s, PaintEventArgs e)
            {
                e.Graphics.SmoothingMode = SmoothingMode.AntiAlias;
                using (GraphicsPath path = BrowserToolButton831.Round(new Rectangle(1, 1, addressShell.Width - 3, addressShell.Height - 3), 13))
                using (var fill = new SolidBrush(inputBgColor))
                using (var border = new Pen(Address.Focused ? accentColor : borderColor, Address.Focused ? 1.5f : 1f))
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
            RouteW2.Click += delegate { if (RouteSwitchRequested != null) RouteSwitchRequested(Browser831WorkspacePanel.Primary831Url); };
            DirectBypass.Click += delegate { if (DirectBypassToggleRequested != null) DirectBypassToggleRequested(); };
            OpenExternal.Click += delegate { if (OpenExternalRequested != null) OpenExternalRequested(); };
            ToolboxToggle.Click += delegate { if (ToolboxToggleRequested != null) ToolboxToggleRequested(); };
            StandaloneWindow.Click += delegate { if (StandaloneToggleRequested != null) StandaloneToggleRequested(); };
            Popout.Click += delegate { if (PopoutRequested != null) PopoutRequested(); };

            Resize += delegate { Arrange(); };
            Arrange();
            SetZoom(true, 1.0);
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            base.OnPaint(e);
            using (var pen = new Pen(borderColor, 1f))
            {
                e.Graphics.DrawLine(pen, 0, Height - 1, Width, Height - 1);
            }
        }

        public void ApplyThemeColors(bool isDark, Color barBg, Color inputBg, Color fg, Color mutedFg, Color bdrColor, Color accColor)
        {
            BackColor = barBg;
            ForeColor = fg;
            inputBgColor = inputBg;
            borderColor = bdrColor;
            accentColor = accColor;

            addressShell.BackColor = barBg;
            Address.BackColor = inputBg;
            Address.ForeColor = fg;

            Color hoverBg = isDark
                ? Color.FromArgb(Math.Min(255, barBg.R + 18), Math.Min(255, barBg.G + 18), Math.Min(255, barBg.B + 22))
                : Color.FromArgb(Math.Max(0, barBg.R - 14), Math.Max(0, barBg.G - 14), Math.Max(0, barBg.B - 12));
            Color selectedBg = isDark
                ? Color.FromArgb(
                    Math.Min(255, (barBg.R * 3 + accColor.R) / 4),
                    Math.Min(255, (barBg.G * 3 + accColor.G) / 4),
                    Math.Min(255, (barBg.B * 3 + accColor.B) / 4))
                : Color.FromArgb(
                    Math.Min(255, (255 * 4 + accColor.R) / 5),
                    Math.Min(255, (255 * 4 + accColor.G) / 5),
                    Math.Min(255, (255 * 4 + accColor.B) / 5));

            BrowserToolButton831[] buttons = new[]
            {
                Back, Forward, ToolboxToggle, StandaloneWindow, Popout, OpenExternal
            };
            for (int i = 0; i < buttons.Length; i++)
            {
                buttons[i].ApplyTheme(isDark, fg, mutedFg, hoverBg, selectedBg, accColor);
            }
            addressShell.Invalidate();
            Invalidate();
        }

        public void SetToolboxOpen(bool open)
        {
            ToolboxToggle.Selected = open;
            ToolboxToggle.Text = open ? "收起工具箱" : "831 工具箱";
            Arrange();
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            StandaloneWindow.Selected = isStandalone;
            StandaloneWindow.Text = isStandalone ? "回工作台" : "独立窗口";
            Arrange();
        }

        public void SetMaximizedState(bool isMaximized)
        {
            Popout.Selected = isMaximized;
            Popout.Text = isMaximized ? "还原" : "大窗";
            Arrange();
        }

        private void Arrange()
        {
            if (Height != 38) Height = 38;
            int w = ClientSize.Width;
            int y = 5;
            int h = 28;
            int x = 8;

            Back.SetBounds(x, y, 28, h); x += 30;
            Forward.SetBounds(x, y, 28, h); x += 34;

            // Right group (left-to-right visual order): [831 工具箱] [独立窗口] [大窗] [浏览器打开]
            int rx = w - 8;
            int extW = 84;
            OpenExternal.SetBounds(Math.Max(x + 4, rx - extW), y, extW, h);
            rx = OpenExternal.Left - 5;

            int popW = 50;
            Popout.SetBounds(Math.Max(x + 4, rx - popW), y, popW, h);
            rx = Popout.Left - 5;

            int standaloneW = 72;
            StandaloneWindow.SetBounds(Math.Max(x + 4, rx - standaloneW), y, standaloneW, h);
            rx = StandaloneWindow.Left - 5;

            int tbW = ToolboxToggle.Selected ? 88 : 84;
            ToolboxToggle.SetBounds(Math.Max(x + 4, rx - tbW), y, tbW, h);
            rx = ToolboxToggle.Left - 8;

            int addrW = rx - x;
            if (addrW >= 100)
            {
                addressShell.Visible = true;
                addressShell.SetBounds(x, 6, addrW, 26);
                Address.SetBounds(11, 5, Math.Max(8, addressShell.Width - 22), 17);
            }
            else
            {
                addressShell.Visible = false;
            }
        }

        public void SetNavigation(bool canBack, bool canForward)
        {
            Back.Enabled = canBack;
            Forward.Enabled = canForward;
        }

        public void SetActiveRoute(string host)
        {
            string h = (host ?? "").Trim().ToLowerInvariant();
            RouteW2.Selected = h == "w2.831xz.com" || h == "831xz.com";
        }

        public void SetDirectBypass(bool enabled, string physicalLanIp)
        {
            DirectBypass.Selected = enabled;
            DirectBypass.GreenHighlight = enabled;
        }

        public void SetZoom(bool fit, double zoom)
        {
            Fit.Selected = fit;
            zoomStatus.Text = (fit ? "自动适应 · " : "当前缩放 · ") + Math.Round(zoom * 100) + "%";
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
        private bool greenHighlight;

        private bool themeDark;
        private Color themeFg = Color.FromArgb(60, 64, 67);
        private Color themeDisabledFg = Color.FromArgb(172, 177, 184);
        private Color themeHoverBg = Color.FromArgb(225, 229, 235);
        private Color themeSelectedBg = Color.FromArgb(222, 235, 255);
        private Color themeAccent = Color.FromArgb(26, 115, 232);

        public bool Selected
        {
            get { return selected; }
            set { selected = value; Invalidate(); }
        }

        public bool GreenHighlight
        {
            get { return greenHighlight; }
            set { greenHighlight = value; Invalidate(); }
        }

        public BrowserToolButton831(string iconName, string accessibleName, string caption)
        {
            icon = iconName ?? "";
            Name = "Browser_" + (icon.Length == 0 ? "reset" : icon) + "_" + accessibleName;
            Text = caption ?? "";
            AccessibleName = accessibleName;
            AccessibleRole = AccessibleRole.PushButton;
            Size = new Size(28, 28);
            FlatStyle = FlatStyle.Flat;
            FlatAppearance.BorderSize = 0;
            Cursor = Cursors.Hand;
            Margin = Padding.Empty;
            Padding = Padding.Empty;
            Font = new Font("Microsoft YaHei UI", 8.5f);
            SetStyle(ControlStyles.UserPaint | ControlStyles.AllPaintingInWmPaint | ControlStyles.OptimizedDoubleBuffer, true);
        }

        public void ApplyTheme(bool isDark, Color fg, Color disabledFg, Color hoverBg, Color selectedBg, Color accentColor)
        {
            themeDark = isDark;
            themeFg = fg;
            themeDisabledFg = disabledFg;
            themeHoverBg = hoverBg;
            themeSelectedBg = selectedBg;
            themeAccent = accentColor;
            Invalidate();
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
            using (GraphicsPath shape = Round(new Rectangle(1, 1, Width - 3, Height - 3), Text.Length == 0 ? 14 : 7))
            {
                Color color = !Enabled
                    ? themeDisabledFg
                    : selected ? themeAccent : themeFg;
                if (Enabled && (hovered || pressed || selected))
                {
                    Color bg = (pressed || selected) ? themeSelectedBg : themeHoverBg;
                    using (var fill = new SolidBrush(bg))
                    {
                        g.FillPath(fill, shape);
                    }
                }
                if (Focused && ShowFocusCues)
                {
                    using (var focus = new Pen(themeAccent, 1.4f))
                    {
                        g.DrawPath(focus, shape);
                    }
                }
                if (icon.Length > 0)
                {
                    GraphicsState saved = g.Save();
                    float iconX = Text.Length == 0 ? (Width - 16) / 2f : 6f;
                    float iconY = (Height - 16) / 2f;
                    g.TranslateTransform(iconX, iconY);
                    g.ScaleTransform(0.8f, 0.8f);
                    using (var pen = new Pen(color, 1.9f) { StartCap = LineCap.Round, EndCap = LineCap.Round, LineJoin = LineJoin.Round })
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
                    int textOffset = icon.Length > 0 ? 22 : 0;
                    TextRenderer.DrawText(
                        g, Text, Font,
                        new Rectangle(textOffset, 0, Width - textOffset - (icon.Length > 0 ? 4 : 0), Height),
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
        private WebView2 browser;
        private bool fitToWindow = true;
        private double pageZoom = 1.0;
        private bool arranging;
        private bool browserReady;

        public WebView2 Browser { get { return browser; } }
        public bool FitToWindow { get { return fitToWindow; } }
        public double PageZoom { get { return pageZoom; } }
        public event Action ViewChanged;

        public DesktopWebViewport831(WebView2 initialBrowser)
        {
            Dock = DockStyle.Fill;
            AutoScroll = true;
            BackColor = Color.White;
            Layout += delegate { ArrangePage(); };
            AttachBrowser(initialBrowser);
        }

        public void ReplaceBrowser(WebView2 nextBrowser)
        {
            if (browser != null)
            {
                try { Controls.Remove(browser); } catch { }
            }
            AttachBrowser(nextBrowser);
            ArrangePage();
        }

        private void AttachBrowser(WebView2 target)
        {
            browser = target;
            browserReady = false;
            if (browser == null) return;
            browser.Dock = DockStyle.None;
            browser.Anchor = AnchorStyles.Top | AnchorStyles.Left;
            Controls.Add(browser);

            WebView2 captured = browser;
            captured.CoreWebView2InitializationCompleted += delegate(object s, CoreWebView2InitializationCompletedEventArgs args)
            {
                if (!args.IsSuccess) return;
                if (IsDisposed || !IsHandleCreated) return;
                BeginInvoke(new Action(delegate
                {
                    if (IsDisposed || captured.IsDisposed || !ReferenceEquals(captured, browser) || captured.CoreWebView2 == null) return;
                    browserReady = true;
                    captured.CoreWebView2.Settings.IsZoomControlEnabled = false;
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
            if (arranging || IsDisposed || browser == null || browser.IsDisposed || ClientSize.Width < 1 || ClientSize.Height < 1) return;
            arranging = true;
            try
            {
                double dpi = DeviceDpi / 96.0;
                if (dpi <= 0.1) dpi = 1.0;
                if (fitToWindow)
                {
                    pageZoom = Math.Max(0.1, Math.Min(1.0, (ClientSize.Width - 1) / (DesktopWidth * dpi)));
                }
                int minWidth = (int)Math.Ceiling(DesktopWidth * dpi * pageZoom);
                // 6.9.6：高度始终等于可见区域，不再强制 900px 桌面高度；否则窗口缩放后 831 网页底部固定输入框会被挤出可见区或上下跳动
                int minHeight = 0;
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
                if (browserReady && browser.CoreWebView2 != null && Math.Abs(browser.ZoomFactor - pageZoom) > 0.0001)
                {
                    browser.ZoomFactor = pageZoom;
                }
                if (browser.Size != size) browser.Size = size;
                if (AutoScrollMinSize != size) AutoScrollMinSize = size;
                if (ViewChanged != null) ViewChanged();
            }
            finally
            {
                arranging = false;
            }
        }
    }

    internal sealed class Session831SyncInfo
    {
        public string BaseUrl { get; set; }
        public string Token { get; set; }
        public string Cookie { get; set; }
        public string CurrentCreationId { get; set; }
        public bool HasSession { get; set; }
        public DateTime SyncedAtUtc { get; set; }

        public Session831SyncInfo()
        {
            BaseUrl = Browser831WorkspacePanel.Default831Url;
            Token = "";
            Cookie = "";
            CurrentCreationId = "";
            SyncedAtUtc = DateTime.UtcNow;
        }
    }

    /// <summary>
    /// Dialogue extractor & shot prompt matcher implementing the exact contract consumed by dialogue-check.js
    /// (HUHUA_DIALOGUE_COMPARE -> HUHUA_DIALOGUE_COMPARE_RESULT { total, missing, speechLocations }).
    /// </summary>
    internal static class DialogueCompareBridge831
    {
        private static readonly Regex DialogueColonRegex = new Regex(
            @"^\s*(?:[【\[（(][^】\]）)]{1,16}[】\]）)]\s*)?([\u4e00-\u9fa5A-Za-z0-9_·]{1,14})(?:\s*[（(][^）)]{0,24}[）)])?\s*[：:]\s*(.+)$",
            RegexOptions.Compiled);

        private static readonly Regex NonDialogueSpeakerRegex = new Regex(
            @"^(?:场次|場次|场景|場景|时间|時間|地点|地點|人物|角色|备注|備註|旁注|镜头|鏡頭|分镜|分鏡|运镜|運鏡|画面|畫面|景别|景別|音效|配乐|配樂|音乐|音樂|字幕|时长|時長|总时长|總時長|提示词|提示詞|参考图|參考圖|动作|動作|表情|服装|服裝|道具|特效|转场|轉場|灯光|燈光|bgm|sfx|os说明|画外音说明)$",
            RegexOptions.IgnoreCase | RegexOptions.Compiled);

        private static readonly Regex StripPunctRegex = new Regex(@"[\p{P}\p{S}\s]+", RegexOptions.Compiled);
        private static readonly Regex QuoteStripRegex = new Regex(@"^[「『“""‘'\s]+|[」』”""’'\s]+$", RegexOptions.Compiled);

        private static string NormalizeKey(string text)
        {
            if (string.IsNullOrEmpty(text)) return "";
            string nfkc = text.Normalize(NormalizationForm.FormKC);
            return StripPunctRegex.Replace(nfkc, "").ToLowerInvariant();
        }

        public static Dictionary<string, object> Compare(string original, List<string> shots)
        {
            string src = (original ?? "").Replace("\r\n", "\n").Replace("\r", "\n");
            string[] lines = src.Split('\n');
            var dialogues = new List<string>();
            var locations = new List<Dictionary<string, object>>();

            for (int i = 0; i < lines.Length; i++)
            {
                string raw = lines[i] ?? "";
                string trimmed = raw.Trim();
                if (string.IsNullOrEmpty(trimmed)) continue;
                Match m = DialogueColonRegex.Match(trimmed);
                if (!m.Success) continue;

                string speaker = m.Groups[1].Value.Trim();
                string speech = m.Groups[2].Value.Trim();
                if (string.IsNullOrEmpty(speaker) || string.IsNullOrEmpty(speech)) continue;
                if (NonDialogueSpeakerRegex.IsMatch(speaker)) continue;
                if (speaker.IndexOf("秒", StringComparison.Ordinal) >= 0) continue;

                string cleanSpeech = QuoteStripRegex.Replace(speech, "").Trim();
                if (string.IsNullOrEmpty(cleanSpeech)) continue;
                if (cleanSpeech == "无" || cleanSpeech == "暂无" || cleanSpeech == "无台词" || cleanSpeech == "无对白") continue;

                string lineStr = speaker + "：" + cleanSpeech;
                dialogues.Add(lineStr);

                var loc = new Dictionary<string, object>();
                loc["line"] = lineStr;
                loc["sourceLine"] = i + 1;
                loc["sourceText"] = raw;
                locations.Add(loc);
            }

            var shotKeys = new List<string>();
            if (shots != null)
            {
                for (int i = 0; i < shots.Count; i++)
                {
                    shotKeys.Add(NormalizeKey(shots[i] ?? ""));
                }
            }
            string allShotsKey = string.Join(" ", shotKeys.ToArray());

            var missing = new List<string>();
            for (int i = 0; i < dialogues.Count; i++)
            {
                string dLine = dialogues[i];
                int sep = dLine.IndexOf('：');
                string speechOnly = sep >= 0 ? dLine.Substring(sep + 1) : dLine;
                string key = NormalizeKey(speechOnly);
                if (shotKeys.Count == 0)
                {
                    missing.Add(dLine);
                }
                else if (string.IsNullOrEmpty(key) || allShotsKey.IndexOf(key, StringComparison.Ordinal) < 0)
                {
                    missing.Add(dLine);
                }
            }

            var result = new Dictionary<string, object>();
            result["total"] = dialogues.Count;
            result["missing"] = missing.ToArray();
            result["dialogues"] = dialogues.ToArray();
            result["speechLocations"] = locations.ToArray();
            return result;
        }
    }

    /// <summary>
    /// Off-screen 1600x1000 background WebView2 worker form for 831 episode download capture,
    /// with CDP Emulation.setFocusEmulationEnabled so Chromium never throttles background rendering.
    /// </summary>
    internal sealed class EpisodeWorkerHost831 : IDisposable
    {
        private readonly Form hiddenForm;
        private readonly WebView2 webView;
        private bool disposed;

        public string TargetUrl { get; private set; }

        public EpisodeWorkerHost831(string url)
        {
            TargetUrl = url ?? "";
            hiddenForm = new Form
            {
                Text = "Huahua831EpisodeWorker",
                FormBorderStyle = FormBorderStyle.None,
                ShowInTaskbar = false,
                StartPosition = FormStartPosition.Manual,
                Location = new Point(-32000, -32000),
                Size = new Size(1600, 1000),
                Opacity = 0.0
            };
            webView = new WebView2
            {
                Dock = DockStyle.Fill,
                BackColor = Color.White
            };
            hiddenForm.Controls.Add(webView);
        }

        public async Task InitializeAndNavigateAsync(CoreWebView2Environment env, string episodeCaptureScript)
        {
            if (disposed) return;
            hiddenForm.Show();
            hiddenForm.Location = new Point(-32000, -32000);
            hiddenForm.Size = new Size(1600, 1000);

            await webView.EnsureCoreWebView2Async(env);
            if (disposed || webView.IsDisposed || webView.CoreWebView2 == null) return;

            webView.CoreWebView2.Settings.AreHostObjectsAllowed = false;
            webView.CoreWebView2.IsMuted = true;

            if (!string.IsNullOrEmpty(episodeCaptureScript))
            {
                try
                {
                    await webView.CoreWebView2.AddScriptToExecuteOnDocumentCreatedAsync(episodeCaptureScript);
                }
                catch { }
            }

            try
            {
                await webView.CoreWebView2.CallDevToolsProtocolMethodAsync(
                    "Emulation.setFocusEmulationEnabled",
                    "{\"enabled\":true}");
            }
            catch { }

            webView.CoreWebView2.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs e)
            {
                if (e != null) e.Handled = true;
            };

            if (!string.IsNullOrWhiteSpace(TargetUrl))
            {
                webView.CoreWebView2.Navigate(TargetUrl);
            }
        }

        public void Dispose()
        {
            if (disposed) return;
            disposed = true;
            try
            {
                if (webView != null && !webView.IsDisposed) webView.Dispose();
            }
            catch { }
            try
            {
                if (hiddenForm != null && !hiddenForm.IsDisposed)
                {
                    hiddenForm.Close();
                    hiddenForm.Dispose();
                }
            }
            catch { }
        }
    }

    /// <summary>
    /// Split-screen 831 built-in WebView2 browser (left) + real loaded Chrome extension popup.html (right),
    /// with full original 5-group WebMessageReceived bridges, DPAPI login remember, isolated child popups,
    /// and automatic 831 session synchronization to core-engine.
    /// </summary>
    internal sealed class Browser831WorkspacePanel : UserControl
    {
        public const string Default831Url = "https://w2.831xz.com/";
        public const string Primary831Url = "https://w2.831xz.com/";
        public const string Fallback831Url = "https://w2.831xz.com/";
        public const string Apex831Url = "https://w2.831xz.com/";

        private readonly string baseDir;
        private readonly Action onToggleWindowMode;
        private readonly Action onMaximizeWindowMode;
        private readonly SemaphoreSlim extensionInstallGate = new SemaphoreSlim(1, 1);
        private readonly Dictionary<string, EpisodeWorkerHost831> episodeWorkers = new Dictionary<string, EpisodeWorkerHost831>(StringComparer.OrdinalIgnoreCase);
        private readonly List<Form> isolatedPopups = new List<Form>();
        private readonly System.Windows.Forms.Timer sessionSyncTimer;

        private readonly Panel topHeader;
        private readonly Label headerLabel;
        private readonly Label syncStatusBadge;
        private readonly Button scriptViewerBtn;
        private readonly Button reloadPluginBtn;
        private readonly Button reinstallExtBtn;
        private readonly Button popoutBtn;

        private readonly SplitContainer split;
        private readonly BrowserToolbar831 toolbar;
        private readonly DesktopWebViewport831 viewport;
        private WebView2 siteWebView;
        private WebView2 assistantWebView;
        private readonly Label loadingLabel;

        private CoreWebView2Environment webEnv831;
        private string loadedExtensionId = "";
        private string episodeCaptureScriptCache = "";
        private string lastSyncedFingerprint = "";
        private string coreOriginOverride = "";
        private string lastRequested831Url = Default831Url;
        private bool assistantCollapsed = true;
        private int expandedAssistantWidth = 420;
        private bool selectingOutputFolder;
        private string lastOutputFolder;
        private string themeAppearance = "light";
        private string themeAccent = "";
        private string themeCssVarsJson = "";
        private bool initialized;
        private bool initializing;
        private bool rebuilding;
        private bool syncingSession;
        private Direct831LanBridge lanDirectBridge;
        private bool autoProbeCompleted;
        private bool directBypassProxy;
        private bool useRepairedProfileDir;
        private bool profileRepairAttempted;
        private bool autoFailoverUsed;
        private bool showingRecoveryPage;
        private int activeNavToken;

        public string LoadedExtensionId { get { return loadedExtensionId; } }
        public bool IsToolboxOpen { get { return !assistantCollapsed; } }
        public string CoreOrigin
        {
            get { return coreOriginOverride; }
            set { coreOriginOverride = value ?? ""; }
        }

        public event Action<Session831SyncInfo> OnSessionSynced;

        public Browser831WorkspacePanel(string appBaseDir, Action toggleWindowModeCallback, Action maximizeWindowModeCallback)
        {
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onToggleWindowMode = toggleWindowModeCallback;
            onMaximizeWindowMode = maximizeWindowModeCallback;

            BackColor = Color.FromArgb(250, 247, 242);
            Font = new Font("Microsoft YaHei UI", 9f);

            // Hidden legacy header retained only for background status text bindings; single sleek 38px toolbar replaces duplicate headers.
            topHeader = new Panel
            {
                Dock = DockStyle.Top,
                Height = 0,
                Visible = false,
                BackColor = Color.FromArgb(250, 247, 242),
                Padding = Padding.Empty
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

            syncStatusBadge = new Label
            {
                Text = "⚪ 等待 831 登录同步",
                AutoSize = true,
                TextAlign = ContentAlignment.MiddleCenter,
                ForeColor = Color.FromArgb(88, 106, 96),
                Font = new Font("Microsoft YaHei UI", 8.3f),
                Margin = new Padding(4, 5, 6, 0),
                Cursor = Cursors.Hand
            };
            syncStatusBadge.Click += delegate { Task ignored = Sync831SessionAsync(true); };

            scriptViewerBtn = CreateActionButton("📜 悬浮提词窗", 98, false);
            scriptViewerBtn.Click += delegate
            {
                ScriptViewerHostManager.OpenOrActivate("", 1, "", "");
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

            popoutBtn = CreateActionButton("🗗 独立窗口", 98, true);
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
            rightFlow.Controls.Add(syncStatusBadge);
            rightFlow.Controls.Add(scriptViewerBtn);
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
                BackColor = Color.FromArgb(228, 222, 212),
                Panel2Collapsed = true
            };

            toolbar = new BrowserToolbar831();
            siteWebView = new WebView2
            {
                BackColor = Color.FromArgb(250, 247, 242),
                DefaultBackgroundColor = Color.FromArgb(255, 250, 247, 242)
            };
            viewport = new DesktopWebViewport831(siteWebView);

            assistantWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(250, 247, 242),
                DefaultBackgroundColor = Color.FromArgb(255, 250, 247, 242)
            };

            loadingLabel = new Label
            {
                Text = "🧩 正在直连 https://w2.831xz.com/ 并加载 831 工具箱扩展…",
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleCenter,
                ForeColor = Color.FromArgb(52, 74, 62),
                BackColor = Color.FromArgb(250, 247, 242),
                Font = new Font("Microsoft YaHei UI", 10.5f)
            };

            split.Panel1.Controls.Add(viewport);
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
                RetryCurrent831Url();
            };
            toolbar.Home.Click += delegate { SwitchRoute(Default831Url); };
            toolbar.NavigateRequested += NavigateSite;
            toolbar.RouteSwitchRequested += delegate(string routeUrl) { SwitchRoute(routeUrl); };
            toolbar.DirectBypassToggleRequested += delegate
            {
                Task ignored = ToggleDirectBypassAsync(!directBypassProxy, GetCurrentOrLast831Url());
            };
            toolbar.OpenExternalRequested += delegate
            {
                OpenInSystemBrowser(Default831Url);
            };
            toolbar.ToolboxToggleRequested += delegate
            {
                ToggleToolbox(null);
            };
            toolbar.StandaloneToggleRequested += delegate
            {
                if (onToggleWindowMode != null) onToggleWindowMode();
            };
            toolbar.PopoutRequested += delegate
            {
                if (onMaximizeWindowMode != null) onMaximizeWindowMode();
                else if (onToggleWindowMode != null) onToggleWindowMode();
            };
            toolbar.ZoomRequested += delegate(double? zoom) { viewport.SetPageZoom(zoom); };
            toolbar.ZoomStepRequested += delegate(int step) { viewport.SetPageZoom(viewport.PageZoom + step * 0.1); };
            viewport.ViewChanged += delegate { toolbar.SetZoom(viewport.FitToWindow, viewport.PageZoom); };
            toolbar.SetZoom(viewport.FitToWindow, viewport.PageZoom);
            toolbar.SetToolboxOpen(false);

            // Dock ONE sleek 38px toolbar at top; split fills ~100% viewport below it.
            Controls.Add(split);
            Controls.Add(toolbar);
            Controls.Add(topHeader);

            sessionSyncTimer = new System.Windows.Forms.Timer { Interval = 8000 };
            sessionSyncTimer.Tick += delegate
            {
                if (!IsDisposed && initialized)
                {
                    Task ignored = Sync831SessionAsync(false);
                }
            };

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
                BackColor = primary ? Color.FromArgb(240, 138, 18) : Color.White,
                ForeColor = primary ? Color.White : Color.FromArgb(43, 33, 23)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(232, 214, 190);
            return btn;
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            popoutBtn.Text = isStandalone ? "⤵ 回工作台" : "🗗 独立窗口";
            toolbar.SetStandaloneMode(isStandalone);
        }

        public void SetMaximizedState(bool isMaximized)
        {
            toolbar.SetMaximizedState(isMaximized);
        }

        public bool ToggleToolbox(bool? explicitOpen)
        {
            bool nextOpen = explicitOpen.HasValue ? explicitOpen.Value : assistantCollapsed;
            ApplyAssistantCollapse(!nextOpen);
            return !assistantCollapsed;
        }

        public void ApplyTheme(string appearance, string accent, string cssVarsJson)
        {
            themeAppearance = string.Equals(appearance, "dark", StringComparison.OrdinalIgnoreCase) ? "dark" : "light";
            themeAccent = accent ?? "";
            themeCssVarsJson = cssVarsJson ?? "";

            bool isDark = string.Equals(themeAppearance, "dark", StringComparison.OrdinalIgnoreCase);
            Dictionary<string, object> vars = null;
            if (!string.IsNullOrWhiteSpace(themeCssVarsJson))
            {
                try { vars = JsonHelper.ParseObject(themeCssVarsJson); } catch { vars = null; }
            }

            Color barBg = isDark ? Color.FromArgb(23, 26, 34) : Color.FromArgb(255, 252, 247);
            Color inputBg = isDark ? Color.FromArgb(13, 14, 19) : Color.White;
            Color fg = isDark ? Color.FromArgb(245, 242, 235) : Color.FromArgb(43, 33, 23);
            Color mutedFg = isDark ? Color.FromArgb(125, 131, 150) : Color.FromArgb(163, 146, 126);
            Color bdr = isDark ? Color.FromArgb(52, 54, 64) : Color.FromArgb(236, 224, 206);
            Color acc = isDark ? Color.FromArgb(255, 176, 74) : Color.FromArgb(240, 138, 18);

            Color parsed;
            if (vars != null)
            {
                if (TryParseCssHexColor(JsonHelper.GetString(vars, "--surface", ""), out parsed)) barBg = parsed;
                if (TryParseCssHexColor(JsonHelper.GetString(vars, "--surface-2", ""), out parsed)) inputBg = parsed;
                if (TryParseCssHexColor(JsonHelper.GetString(vars, "--text", ""), out parsed)) fg = parsed;
                if (TryParseCssHexColor(JsonHelper.GetString(vars, "--text-3", ""), out parsed)) mutedFg = parsed;
                if (TryParseCssHexColor(JsonHelper.GetString(vars, "--border", ""), out parsed)) bdr = parsed;
                if (TryParseCssHexColor(JsonHelper.GetString(vars, "--accent", ""), out parsed)) acc = parsed;
            }
            if (TryParseCssHexColor(themeAccent, out parsed))
            {
                acc = parsed;
            }
            else if (!string.IsNullOrWhiteSpace(themeAccent))
            {
                string a = themeAccent.Trim().ToLowerInvariant();
                if (a == "emerald" || a == "jade" || a == "green") acc = isDark ? Color.FromArgb(52, 211, 153) : Color.FromArgb(16, 148, 96);
                else if (a == "ocean" || a == "blue" || a == "cobalt") acc = isDark ? Color.FromArgb(96, 165, 250) : Color.FromArgb(37, 99, 235);
                else if (a == "violet" || a == "purple" || a == "plum") acc = isDark ? Color.FromArgb(167, 139, 250) : Color.FromArgb(124, 58, 237);
                else if (a == "rose" || a == "coral" || a == "berry") acc = isDark ? Color.FromArgb(251, 113, 133) : Color.FromArgb(225, 29, 72);
            }

            BackColor = barBg;
            split.BackColor = bdr;
            loadingLabel.BackColor = inputBg;
            loadingLabel.ForeColor = fg;
            toolbar.ApplyThemeColors(isDark, barBg, inputBg, fg, mutedFg, bdr, acc);
            InjectThemeIntoAssistant();
        }

        private void InjectThemeIntoAssistant()
        {
            if (IsDisposed || assistantWebView == null || assistantWebView.IsDisposed || assistantWebView.CoreWebView2 == null)
            {
                return;
            }
            try
            {
                string appJs = JsonHelper.Serialize(themeAppearance ?? "light");
                string accJs = JsonHelper.Serialize(themeAccent ?? "");
                string varsArg = string.IsNullOrWhiteSpace(themeCssVarsJson) ? "{}" : themeCssVarsJson;
                // Validate varsArg is JSON object before embedding; otherwise pass JSON string safely
                Dictionary<string, object> parsedObj = null;
                try { parsedObj = JsonHelper.ParseObject(varsArg); } catch { parsedObj = null; }
                string safeVarsJs = parsedObj != null ? JsonHelper.Serialize(parsedObj) : "{}";

                string script =
                    "(function(appearance, accent, cssVars){try{" +
                    "if(typeof window.__huahuaApplyTheme==='function'){window.__huahuaApplyTheme(appearance, accent, cssVars);}" +
                    "document.documentElement.setAttribute('data-theme', appearance);" +
                    "document.documentElement.setAttribute('data-appearance', appearance);" +
                    "if(accent){document.documentElement.setAttribute('data-accent', accent);}" +
                    "if(cssVars && typeof cssVars==='object'){var ks=Object.keys(cssVars);for(var i=0;i<ks.length;i++){var k=ks[i];if(k&&k.indexOf('--')===0){document.documentElement.style.setProperty(k, String(cssVars[k]));}}}" +
                    "}catch(e){}})(" + appJs + "," + accJs + "," + safeVarsJs + ");";

                Task ignored = assistantWebView.CoreWebView2.ExecuteScriptAsync(script);
            }
            catch
            {
            }
        }

        private static bool TryParseCssHexColor(string raw, out Color color)
        {
            color = Color.Empty;
            if (string.IsNullOrWhiteSpace(raw)) return false;
            string s = raw.Trim();
            if (!s.StartsWith("#", StringComparison.Ordinal)) return false;
            string hex = s.Substring(1);
            try
            {
                if (hex.Length == 3)
                {
                    int r = Convert.ToInt32(new string(hex[0], 2), 16);
                    int g = Convert.ToInt32(new string(hex[1], 2), 16);
                    int b = Convert.ToInt32(new string(hex[2], 2), 16);
                    color = Color.FromArgb(r, g, b);
                    return true;
                }
                if (hex.Length == 6)
                {
                    int r = Convert.ToInt32(hex.Substring(0, 2), 16);
                    int g = Convert.ToInt32(hex.Substring(2, 2), 16);
                    int b = Convert.ToInt32(hex.Substring(4, 2), 16);
                    color = Color.FromArgb(r, g, b);
                    return true;
                }
            }
            catch
            {
            }
            return false;
        }

        public void ConfigureSplitter()
        {
            if (split == null || split.IsDisposed) return;
            if (assistantCollapsed)
            {
                if (!split.Panel2Collapsed) split.Panel2Collapsed = true;
                return;
            }
            if (split.Panel2Collapsed) split.Panel2Collapsed = false;

            int available = Math.Max(0, split.ClientSize.Width - split.SplitterWidth);
            if (available < 80) return;

            int desiredRight = Math.Max(365, Math.Min(560, expandedAssistantWidth));
            int panel1Min = Math.Min(320, available);
            int panel2Min = Math.Min(365, Math.Max(0, available - panel1Min));
            int preferred = available - desiredRight;
            int maximum = available - panel2Min;
            int safeDistance = Math.Max(panel1Min, Math.Min(maximum, preferred));

            split.Panel1MinSize = 0;
            split.Panel2MinSize = 0;
            split.SplitterDistance = Math.Max(0, Math.Min(available, safeDistance));
            split.Panel1MinSize = panel1Min;
            split.Panel2MinSize = panel2Min;
        }

        private string EnsureLanDirectBridgeStarted()
        {
            if (lanDirectBridge != null && lanDirectBridge.IsRunning)
            {
                return lanDirectBridge.ProxyUrl;
            }
            StopLanDirectBridge();
            try
            {
                var bridge = new Direct831LanBridge();
                bridge.Start();
                lanDirectBridge = bridge;
                return bridge.ProxyUrl;
            }
            catch
            {
                return "";
            }
        }

        private void StopLanDirectBridge()
        {
            Direct831LanBridge existing = lanDirectBridge;
            lanDirectBridge = null;
            if (existing != null)
            {
                try { existing.Dispose(); } catch { }
            }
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
                    if (showingRecoveryPage || !string.Equals(current, urlToLoad, StringComparison.OrdinalIgnoreCase))
                    {
                        autoFailoverUsed = false;
                        showingRecoveryPage = false;
                        lastRequested831Url = urlToLoad;
                        toolbar.Address.Text = urlToLoad;
                        siteWebView.CoreWebView2.Navigate(urlToLoad);
                    }
                }
                Task ignoredSync = Sync831SessionAsync(false);
                return;
            }
            if (initializing) return;
            initializing = true;

            bool triggerInitRepair = false;
            try
            {
                ConfigureSplitter();
                lastRequested831Url = urlToLoad;
                autoFailoverUsed = false;
                showingRecoveryPage = false;
                autoProbeCompleted = true;

                // Use clean default Microsoft Edge WebView2 networking by default (no forced proxy hijack!).
                string activeLanProxyUrl = "";
                if (directBypassProxy)
                {
                    activeLanProxyUrl = EnsureLanDirectBridgeStarted();
                    string lanIp = lanDirectBridge != null ? lanDirectBridge.PhysicalLanIpText : "";
                    toolbar.SetDirectBypass(true, lanIp);
                    syncStatusBadge.Text = "🟢 物理网卡直连";
                    syncStatusBadge.ForeColor = Color.FromArgb(18, 122, 68);
                }

                if (webEnv831 == null)
                {
                    webEnv831 = await Create831WebEnvironmentAsync(directBypassProxy, useRepairedProfileDir, activeLanProxyUrl);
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
                            episodeCaptureScriptCache = File.ReadAllText(episodeCapturePath, Encoding.UTF8);
                            await siteWebView.CoreWebView2.AddScriptToExecuteOnDocumentCreatedAsync(episodeCaptureScriptCache);
                        }
                        catch { }
                    }

                    string dialogueCheckPath = Path.Combine(extDir, "dialogue-check.js");
                    if (File.Exists(dialogueCheckPath))
                    {
                        try
                        {
                            await siteWebView.CoreWebView2.AddScriptToExecuteOnDocumentCreatedAsync(
                                File.ReadAllText(dialogueCheckPath, Encoding.UTF8));
                        }
                        catch { }
                    }
                }

                // Inject DPAPI local auto-save & seamless auto-login bridge into w2.831xz.com
                try
                {
                    string loginScript = LoginRememberStore831.BuildAutoFillBootstrapScript(LoginRememberStore831.Load());
                    await siteWebView.CoreWebView2.AddScriptToExecuteOnDocumentCreatedAsync(loginScript);
                }
                catch { }

                siteWebView.CoreWebView2.Settings.AreHostObjectsAllowed = false;
                assistantWebView.CoreWebView2.Settings.AreHostObjectsAllowed = false;

                // Wire full 5-group WebMessageReceived host bridges on BOTH WebViews
                assistantWebView.CoreWebView2.WebMessageReceived += OnAssistantWebMessageReceived;
                assistantWebView.CoreWebView2.NavigationCompleted += delegate
                {
                    InjectThemeIntoAssistant();
                    if (IsAssistantPopup(assistantWebView.CoreWebView2.Source))
                        assistantWebView.CoreWebView2.ExecuteScriptAsync("window.__huahuaFolderPicker=true");
                };
                siteWebView.CoreWebView2.WebMessageReceived += OnSiteWebMessageReceived;

                siteWebView.CoreWebView2.NavigationStarting += delegate(object s, CoreWebView2NavigationStartingEventArgs navArgs)
                {
                    if (IsDisposed || navArgs == null || string.IsNullOrWhiteSpace(navArgs.Uri)) return;
                    Uri navUri;
                    if (Uri.TryCreate(navArgs.Uri, UriKind.Absolute, out navUri) &&
                        (string.Equals(navUri.Scheme, "https", StringComparison.OrdinalIgnoreCase) ||
                         string.Equals(navUri.Scheme, "http", StringComparison.OrdinalIgnoreCase)))
                    {
                        activeNavToken++;
                        showingRecoveryPage = false;
                        if (Is831Host(navUri.Host))
                        {
                            lastRequested831Url = NormalizeAddress(navUri.AbsoluteUri);
                            toolbar.SetActiveRoute(navUri.Host);
                        }
                    }
                };
                siteWebView.CoreWebView2.SourceChanged += delegate
                {
                    if (!IsDisposed && siteWebView != null && siteWebView.Source != null)
                    {
                        string srcStr = siteWebView.Source.ToString();
                        if (!string.Equals(srcStr, "about:blank", StringComparison.OrdinalIgnoreCase))
                        {
                            toolbar.Address.Text = srcStr;
                            toolbar.SetActiveRoute(siteWebView.Source.Host);
                        }
                        Task ignored = Sync831SessionAsync(false);
                    }
                };
                siteWebView.CoreWebView2.NavigationCompleted += OnSiteNavigationCompleted;
                siteWebView.CoreWebView2.HistoryChanged += delegate
                {
                    if (!IsDisposed && siteWebView != null && siteWebView.CoreWebView2 != null)
                    {
                        toolbar.SetNavigation(siteWebView.CoreWebView2.CanGoBack, siteWebView.CoreWebView2.CanGoForward);
                    }
                };
                siteWebView.CoreWebView2.NewWindowRequested += OnSiteNewWindowRequested;

                // Install the Chrome extension BEFORE navigating to 831 so content scripts attach immediately.
                await InstallAndShowExtensionAsync(false);

                toolbar.Address.Text = urlToLoad;
                Uri initUri;
                if (Uri.TryCreate(urlToLoad, UriKind.Absolute, out initUri))
                {
                    toolbar.SetActiveRoute(initUri.Host);
                }
                siteWebView.CoreWebView2.Navigate(urlToLoad);
                loadingLabel.Visible = false;
                initialized = true;
                sessionSyncTimer.Start();
                ConfigureSplitter();
            }
            catch (Exception ex)
            {
                if (!IsDisposed)
                {
                    if (!profileRepairAttempted && !useRepairedProfileDir)
                    {
                        profileRepairAttempted = true;
                        triggerInitRepair = true;
                    }
                    else
                    {
                        loadingLabel.Text = "831 内置工作区启动失败\r\n\r\n" + ex.Message;
                        loadingLabel.ForeColor = Color.Firebrick;
                        loadingLabel.Visible = true;
                    }
                }
            }
            finally
            {
                initializing = false;
            }

            if (triggerInitRepair && !IsDisposed)
            {
                await RebuildWebViewsAsync(
                    directBypassProxy,
                    true,
                    urlToLoad,
                    "831 浏览器缓存初始化异常，正在自动切换至洁净修复环境重试…");
            }
        }

        private static bool IsNonFatalNavigationStatus(CoreWebView2WebErrorStatus status)
        {
            return status == CoreWebView2WebErrorStatus.Unknown ||
                   status == CoreWebView2WebErrorStatus.OperationCanceled ||
                   status == CoreWebView2WebErrorStatus.ConnectionAborted ||
                   status == CoreWebView2WebErrorStatus.UnexpectedError ||
                   status == CoreWebView2WebErrorStatus.RedirectFailed;
        }

        private void OnSiteNavigationCompleted(object sender, CoreWebView2NavigationCompletedEventArgs args)
        {
            if (IsDisposed || args == null || siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null)
            {
                return;
            }

            if (!args.IsSuccess)
            {
                // Never overwrite w2.831xz.com with an offline card on Unknown / OperationCanceled / ConnectionAborted / Redirects!
                if (IsNonFatalNavigationStatus(args.WebErrorStatus))
                {
                    return;
                }

                string failedUrl = string.IsNullOrWhiteSpace(lastRequested831Url) ? Default831Url : NormalizeAddress(lastRequested831Url);
                showingRecoveryPage = true;
                syncStatusBadge.Text = "⚠ w2.831xz.com 暂无法连通（支持一键用系统默认浏览器打开）";
                syncStatusBadge.ForeColor = Color.Firebrick;

                string capturedUrl = failedUrl;
                CoreWebView2WebErrorStatus capturedStatus = args.WebErrorStatus;
                bool capturedDirect = directBypassProxy;
                if (!IsDisposed && IsHandleCreated)
                {
                    BeginInvoke(new Action(delegate
                    {
                        if (IsDisposed || siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null) return;
                        siteWebView.CoreWebView2.NavigateToString(BuildRecoveryHtml(capturedUrl, capturedStatus, capturedDirect));
                    }));
                }
                return;
            }

            Uri src = siteWebView.Source;
            if (src != null && string.Equals(src.AbsoluteUri, "about:blank", StringComparison.OrdinalIgnoreCase))
            {
                return;
            }

            showingRecoveryPage = false;
            autoFailoverUsed = false;
            if (src != null && Is831Host(src.Host))
            {
                lastRequested831Url = src.AbsoluteUri;
                toolbar.SetActiveRoute(src.Host);
                Task ignoredSync = Sync831SessionAsync(false);
                if (!profileRepairAttempted && !useRepairedProfileDir)
                {
                    int navSnapshot = activeNavToken;
                    Task ignoredRepair = Repair831ProfileIfStuckAsync(navSnapshot);
                }
            }
        }

        /// <summary>
        /// Ported from original MainForm.cs:1172-1199: detects when 831 gets stuck on a white screen
        /// or infinite skeleton due to corrupted WebView2 cache/profile, and automatically rebuilds
        /// on a clean WebView2-831-repaired profile directory.
        /// </summary>
        private async Task Repair831ProfileIfStuckAsync(int navTokenSnapshot)
        {
            if (profileRepairAttempted || useRepairedProfileDir || rebuilding || showingRecoveryPage) return;
            try
            {
                await Task.Delay(2600);
                if (IsDisposed || rebuilding || showingRecoveryPage || profileRepairAttempted || useRepairedProfileDir) return;
                if (navTokenSnapshot != activeNavToken) return;
                if (siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null) return;

                string probe = await Probe831PageStuckStateAsync();
                if (probe == "ok" || probe == "not831") return;

                // Wait another 4s to ensure slow networks are not interrupted prematurely.
                await Task.Delay(4000);
                if (IsDisposed || rebuilding || showingRecoveryPage || profileRepairAttempted || useRepairedProfileDir) return;
                if (navTokenSnapshot != activeNavToken) return;
                if (siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null) return;

                string probe2 = await Probe831PageStuckStateAsync();
                if (probe2 != "blank" && probe2 != "skeleton") return;

                profileRepairAttempted = true;
                string urlToReload = GetCurrentOrLast831Url();
                await RebuildWebViewsAsync(
                    directBypassProxy,
                    true,
                    urlToReload,
                    "检测到 831 页面白屏/卡骨架屏，正在自动切换至洁净修复缓存（WebView2-831-repaired）并重载…");
            }
            catch
            {
            }
        }

        private async Task<string> Probe831PageStuckStateAsync()
        {
            if (IsDisposed || siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null)
            {
                return "ok";
            }
            try
            {
                const string script =
                    "(function(){" +
                    "  try {" +
                    "    var h = (location.hostname || '').toLowerCase();" +
                    "    if (h !== '831xz.com' && h.slice(-10) !== '.831xz.com') return 'not831';" +
                    "    var txt = ((document.body && document.body.innerText) || '').replace(/\\s+/g, '');" +
                    "    var hasCtrl = !!document.querySelector('input,button,a[href],video,canvas,img');" +
                    "    var root = document.querySelector('#app,#root,main');" +
                    "    var rootLen = root ? (root.innerHTML || '').length : ((document.body && document.body.innerHTML) || '').length;" +
                    "    var hasSkeleton = !!document.querySelector('.el-skeleton,.ant-skeleton,[class*=\"skeleton\"],[class*=\"loading-mask\"]');" +
                    "    if (txt.length === 0 && !hasCtrl && rootLen < 400) return 'blank';" +
                    "    if (hasSkeleton && txt.length < 12 && !hasCtrl) return 'skeleton';" +
                    "    return 'ok';" +
                    "  } catch(e) { return 'ok'; }" +
                    "})();";
                string raw = await siteWebView.CoreWebView2.ExecuteScriptAsync(script);
                string cleaned = (raw ?? "").Trim().Trim('"').ToLowerInvariant();
                if (cleaned == "blank" || cleaned == "skeleton" || cleaned == "not831") return cleaned;
                return "ok";
            }
            catch
            {
                return "ok";
            }
        }

        private Task ToggleDirectBypassAsync(bool enableBypass, string targetUrl)
        {
            autoProbeCompleted = true;
            string msg = enableBypass
                ? "🟢 正在启动物理网卡直连桥（绕过本机 TUN/代理）并重载 831 主站…"
                : "🌐 正在关闭物理网卡直连桥，切回系统默认路由并重载 831 官网…";
            return RebuildWebViewsAsync(enableBypass, useRepairedProfileDir, targetUrl, msg);
        }

        private async Task RebuildWebViewsAsync(bool bypassProxy, bool repairedProfile, string targetUrl, string statusText)
        {
            if (IsDisposed || rebuilding) return;
            rebuilding = true;
            try
            {
                sessionSyncTimer.Stop();
                HandleEpisodeWorkerClose("");
                foreach (Form popup in isolatedPopups.ToArray())
                {
                    try { if (!popup.IsDisposed) { popup.Close(); popup.Dispose(); } } catch { }
                }
                isolatedPopups.Clear();

                autoProbeCompleted = true;
                directBypassProxy = bypassProxy;
                useRepairedProfileDir = repairedProfile;
                if (!directBypassProxy)
                {
                    StopLanDirectBridge();
                    toolbar.SetDirectBypass(false, "");
                }
                else
                {
                    EnsureLanDirectBridgeStarted();
                    toolbar.SetDirectBypass(true, lanDirectBridge != null ? lanDirectBridge.PhysicalLanIpText : "");
                }

                loadingLabel.ForeColor = Color.FromArgb(52, 74, 62);
                loadingLabel.Text = string.IsNullOrWhiteSpace(statusText)
                    ? "🧩 正在重新初始化 831 内置工作浏览器…"
                    : statusText;
                loadingLabel.Visible = true;
                loadingLabel.BringToFront();

                WebView2 oldSite = siteWebView;
                WebView2 oldAssist = assistantWebView;

                siteWebView = new WebView2 { BackColor = Color.White };
                viewport.ReplaceBrowser(siteWebView);

                assistantWebView = new WebView2
                {
                    Dock = DockStyle.Fill,
                    BackColor = Color.White
                };
                split.Panel2.Controls.Clear();
                split.Panel2.Controls.Add(assistantWebView);

                if (oldSite != null) { try { oldSite.Dispose(); } catch { } }
                if (oldAssist != null) { try { oldAssist.Dispose(); } catch { } }

                initialized = false;
                initializing = false;
                webEnv831 = null;
                loadedExtensionId = "";
                lastSyncedFingerprint = "";
                autoFailoverUsed = false;
                showingRecoveryPage = false;

                await Task.Delay(120);
                if (IsDisposed) return;
                await EnsureInitializedAsync(string.IsNullOrWhiteSpace(targetUrl) ? Default831Url : targetUrl);

                if (!IsDisposed && initialized)
                {
                    if (directBypassProxy)
                    {
                        syncStatusBadge.Text = "🟢 物理网卡直连";
                        syncStatusBadge.ForeColor = Color.FromArgb(18, 122, 68);
                    }
                    else if (useRepairedProfileDir)
                    {
                        syncStatusBadge.Text = "🔧 已自动切换洁净缓存环境";
                        syncStatusBadge.ForeColor = Color.FromArgb(18, 122, 68);
                    }
                    else
                    {
                        syncStatusBadge.Text = "⚪ 等待 831 登录同步";
                        syncStatusBadge.ForeColor = Color.FromArgb(88, 106, 96);
                    }
                }
            }
            catch (Exception ex)
            {
                if (!IsDisposed)
                {
                    loadingLabel.Text = "重建 831 浏览器环境失败\r\n\r\n" + ex.Message;
                    loadingLabel.ForeColor = Color.Firebrick;
                    loadingLabel.Visible = true;
                }
            }
            finally
            {
                rebuilding = false;
            }
        }

        private string GetCurrentOrLast831Url()
        {
            if (siteWebView != null && !siteWebView.IsDisposed && siteWebView.Source != null && Is831Host(siteWebView.Source.Host))
            {
                return siteWebView.Source.AbsoluteUri;
            }
            if (!string.IsNullOrWhiteSpace(lastRequested831Url))
            {
                return lastRequested831Url;
            }
            return Default831Url;
        }

        private void SwitchRoute(string routeUrl)
        {
            string url = NormalizeAddress(routeUrl);
            autoFailoverUsed = false;
            showingRecoveryPage = false;
            lastRequested831Url = url;
            toolbar.Address.Text = url;
            Uri parsed;
            if (Uri.TryCreate(url, UriKind.Absolute, out parsed))
            {
                toolbar.SetActiveRoute(parsed.Host);
            }
            if (siteWebView != null && !siteWebView.IsDisposed && siteWebView.CoreWebView2 != null)
            {
                siteWebView.CoreWebView2.Navigate(url);
            }
        }

        private void RetryCurrent831Url()
        {
            string target = GetCurrentOrLast831Url();
            autoFailoverUsed = false;
            showingRecoveryPage = false;
            if (siteWebView != null && !siteWebView.IsDisposed && siteWebView.CoreWebView2 != null)
            {
                toolbar.Address.Text = target;
                siteWebView.CoreWebView2.Navigate(target);
            }
        }

        private static void OpenInSystemBrowser(string url)
        {
            string target = NormalizeAddress(url);
            try
            {
                Process.Start(new ProcessStartInfo(target) { UseShellExecute = true });
            }
            catch { }
        }

        /// <summary>
        /// Isolates secondary 831 popups / background task tabs into a dedicated child WebView2 window
        /// sharing the same authenticated webEnv831 profile so the primary workspace page is NEVER clobbered.
        /// </summary>
        private void OnSiteNewWindowRequested(object sender, CoreWebView2NewWindowRequestedEventArgs e)
        {
            if (e == null || string.IsNullOrWhiteSpace(e.Uri)) return;
            Uri reqUri;
            if (!Uri.TryCreate(e.Uri, UriKind.Absolute, out reqUri)) return;

            if (Is831Host(reqUri.Host))
            {
                CoreWebView2Deferral deferral = e.GetDeferral();
                Task ignored = OpenIsolated831PopupAsync(e, deferral, reqUri.AbsoluteUri);
                return;
            }
            if (string.Equals(reqUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(reqUri.Scheme, "https", StringComparison.OrdinalIgnoreCase))
            {
                e.Handled = true;
                try { Process.Start(new ProcessStartInfo(reqUri.AbsoluteUri) { UseShellExecute = true }); } catch { }
            }
        }

        private async Task OpenIsolated831PopupAsync(CoreWebView2NewWindowRequestedEventArgs e, CoreWebView2Deferral deferral, string url)
        {
            try
            {
                if (IsDisposed || webEnv831 == null)
                {
                    e.Handled = true;
                    return;
                }
                var popupForm = new Form
                {
                    Text = "831 任务子窗口 · " + url,
                    Size = new Size(1240, 820),
                    StartPosition = FormStartPosition.CenterScreen,
                    ShowInTaskbar = true,
                    BackColor = Color.White
                };
                var popupWv = new WebView2 { Dock = DockStyle.Fill, BackColor = Color.White };
                popupForm.Controls.Add(popupWv);
                popupForm.FormClosed += delegate
                {
                    isolatedPopups.Remove(popupForm);
                    try { popupWv.Dispose(); } catch { }
                };
                isolatedPopups.Add(popupForm);
                popupForm.Show();

                await popupWv.EnsureCoreWebView2Async(webEnv831);
                if (!popupForm.IsDisposed && popupWv.CoreWebView2 != null)
                {
                    popupWv.CoreWebView2.Settings.AreHostObjectsAllowed = false;
                    popupWv.CoreWebView2.WindowCloseRequested += delegate
                    {
                        if (!popupForm.IsDisposed) popupForm.Close();
                    };
                    e.NewWindow = popupWv.CoreWebView2;
                    e.Handled = true;
                }
                else
                {
                    e.Handled = true;
                }
            }
            catch
            {
                try { e.Handled = true; } catch { }
            }
            finally
            {
                try { deferral.Complete(); } catch { }
            }
        }

        private bool IsAssistantPopup(string url)
        {
            Uri uri;
            return !string.IsNullOrEmpty(loadedExtensionId) && Uri.TryCreate(url, UriKind.Absolute, out uri)
                && uri.Scheme == "chrome-extension" && uri.Host == loadedExtensionId && uri.AbsolutePath == "/popup.html";
        }

        private void PickOutputFolder(CoreWebView2 source, string id)
        {
            if (IsDisposed || source == null || !IsAssistantPopup(source.Source)) return;
            var reply = new Dictionary<string, object> { { "type", "HUHUA_OUTPUT_FOLDER_RESULT" }, { "id", id } };
            try
            {
                using (var picker = new FolderBrowserDialog())
                {
                    picker.Description = "选择 831 剧集下载位置。确认后，831 助手可在该文件夹中读写文件。";
                    picker.ShowNewFolderButton = true;
                    if (Directory.Exists(lastOutputFolder)) picker.SelectedPath = lastOutputFolder;
                    if (picker.ShowDialog(FindForm()) == DialogResult.OK)
                    {
                        // Send only the folder explicitly selected in native UI, never a path supplied by JS.
                        if (IsDisposed || source != assistantWebView.CoreWebView2 || !IsAssistantPopup(source.Source)) return;
                        var directory = source.Environment.CreateWebFileSystemDirectoryHandle(
                            picker.SelectedPath, CoreWebView2FileSystemHandlePermission.ReadWrite);
                        source.PostWebMessageAsJson(JsonHelper.Serialize(reply), new List<object> { directory });
                        lastOutputFolder = picker.SelectedPath;
                        return;
                    }
                    reply["cancelled"] = true;
                }
            }
            catch (Exception ex) { reply["error"] = ex.Message; }
            if (!IsDisposed && source == assistantWebView.CoreWebView2 && IsAssistantPopup(source.Source))
                PostJsonToWebView(assistantWebView, reply);
        }

        private void OnAssistantWebMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            if (e == null || IsDisposed) return;
            Dictionary<string, object> msg = ParseWebMessage(e);
            if (msg == null) return;
            string type = JsonHelper.GetString(msg, "type", "");
            if (string.IsNullOrEmpty(type)) return;

            switch (type)
            {
                case "HUHUA_PICK_OUTPUT_FOLDER":
                    if (!selectingOutputFolder && IsAssistantPopup(e.Source) && IsHandleCreated)
                    {
                        selectingOutputFolder = true;
                        var source = assistantWebView.CoreWebView2;
                        string id = JsonHelper.GetString(msg, "id", "");
                        BeginInvoke(new Action(delegate
                        {
                            try { PickOutputFolder(source, id); }
                            finally { selectingOutputFolder = false; }
                        }));
                    }
                    break;
                case "HUHUA_EPISODE_WORKER_OPEN":
                {
                    string requestId = JsonHelper.GetString(msg, "requestId", "");
                    string url = JsonHelper.GetString(msg, "url", "");
                    Task ignored = HandleEpisodeWorkerOpenAsync(requestId, url);
                    break;
                }
                case "HUHUA_EPISODE_WORKER_CLOSE":
                {
                    string url = JsonHelper.GetString(msg, "url", "");
                    HandleEpisodeWorkerClose(url);
                    break;
                }
                case "HUHUA_SCRIPT_EXPORT":
                {
                    if (!IsDisposed && IsHandleCreated)
                    {
                        Dictionary<string, object> exportMsg = msg;
                        // Deadlock rule: exit WebView2 COM callback stack via BeginInvoke before SaveFileDialog.ShowDialog().
                        BeginInvoke(new Action(delegate
                        {
                            if (!IsDisposed)
                            {
                                HandleScriptExport(exportMsg, assistantWebView);
                            }
                        }));
                    }
                    break;
                }
                case "HUHUA_ASSISTANT_COLLAPSE":
                {
                    bool collapsed = JsonHelper.GetBool(msg, "collapsed", false);
                    ApplyAssistantCollapse(collapsed);
                    break;
                }
                case "HUHUA_DIALOGUE_COMPARE":
                {
                    HandleDialogueCompare(msg, assistantWebView);
                    break;
                }
            }
        }

        private void OnSiteWebMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            if (e == null || IsDisposed) return;

            // Allow host-rendered recovery page (about:blank via NavigateToString) to trigger safe recovery actions via BeginInvoke.
            if (showingRecoveryPage && string.Equals(e.Source ?? "", "about:blank", StringComparison.OrdinalIgnoreCase))
            {
                Dictionary<string, object> recMsg = ParseWebMessage(e);
                if (recMsg != null && string.Equals(JsonHelper.GetString(recMsg, "type", ""), "HUHUA_831_RECOVERY_ACTION", StringComparison.Ordinal))
                {
                    string action = JsonHelper.GetString(recMsg, "action", "").Trim().ToLowerInvariant();
                    if (!IsDisposed && IsHandleCreated)
                    {
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            HandleRecoveryAction(action);
                        }));
                    }
                }
                return;
            }

            if (!IsTrusted831Source(e.Source)) return;
            Dictionary<string, object> msg = ParseWebMessage(e);
            if (msg == null) return;
            string type = JsonHelper.GetString(msg, "type", "");
            if (string.IsNullOrEmpty(type)) return;

            switch (type)
            {
                case "HUHUA_DIALOGUE_COMPARE":
                {
                    HandleDialogueCompare(msg, siteWebView);
                    break;
                }
                case "HUHUA_SCRIPT_EXPORT":
                {
                    if (!IsDisposed && IsHandleCreated)
                    {
                        Dictionary<string, object> exportMsg = msg;
                        // Deadlock rule: exit WebView2 COM callback stack via BeginInvoke before SaveFileDialog.ShowDialog().
                        BeginInvoke(new Action(delegate
                        {
                            if (!IsDisposed)
                            {
                                HandleScriptExport(exportMsg, siteWebView);
                            }
                        }));
                    }
                    break;
                }
                case "SAVE_831_LOGIN":
                {
                    string account = JsonHelper.GetString(msg, "account", "");
                    string password = JsonHelper.GetString(msg, "password", "");
                    bool remember = JsonHelper.GetBool(msg, "remember", true);
                    LoginRememberStore831.SaveLogin(account, password, remember);
                    break;
                }
                case "SAVE_831_ACCOUNT":
                {
                    string account = JsonHelper.GetString(msg, "account", "");
                    LoginRememberStore831.SaveAccount(account);
                    break;
                }
                case "CLEAR_831_LOGIN":
                {
                    LoginRememberStore831.Clear();
                    break;
                }
            }
        }

        private void HandleRecoveryAction(string action)
        {
            switch (action)
            {
                case "direct_bypass":
                {
                    Task ignored = ToggleDirectBypassAsync(true, GetCurrentOrLast831Url());
                    break;
                }
                case "switch_w2":
                {
                    SwitchRoute(Primary831Url);
                    break;
                }
                case "switch_www":
                {
                    SwitchRoute(Fallback831Url);
                    break;
                }
                case "open_external":
                {
                    OpenInSystemBrowser(GetCurrentOrLast831Url());
                    break;
                }
                case "retry":
                {
                    RetryCurrent831Url();
                    break;
                }
                case "repair_profile":
                {
                    profileRepairAttempted = true;
                    Task ignored = RebuildWebViewsAsync(
                        directBypassProxy,
                        true,
                        GetCurrentOrLast831Url(),
                        "🔧 正在重建洁净 831 缓存目录（WebView2-831-repaired）并重新打开…");
                    break;
                }
            }
        }

        private static Dictionary<string, object> ParseWebMessage(CoreWebView2WebMessageReceivedEventArgs e)
        {
            try
            {
                string raw = e.WebMessageAsJson;
                if (string.IsNullOrWhiteSpace(raw)) return null;
                return JsonHelper.ParseObject(raw);
            }
            catch
            {
                return null;
            }
        }

        private static void PostJsonToWebView(WebView2 target, Dictionary<string, object> payload)
        {
            if (target == null || target.IsDisposed || target.CoreWebView2 == null || payload == null) return;
            try
            {
                target.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payload));
            }
            catch { }
        }

        private async Task HandleEpisodeWorkerOpenAsync(string requestId, string url)
        {
            var reply = new Dictionary<string, object>();
            reply["type"] = "HUHUA_EPISODE_WORKER_OPENED";
            reply["requestId"] = requestId ?? "";
            reply["url"] = url ?? "";

            try
            {
                Uri parsed;
                if (string.IsNullOrWhiteSpace(url) || !Uri.TryCreate(url, UriKind.Absolute, out parsed) || !Is831Host(parsed.Host))
                {
                    throw new InvalidOperationException("后台抓取地址必须是有效的 831xz.com 网址。");
                }
                if (webEnv831 == null)
                {
                    throw new InvalidOperationException("831 WebView2 环境尚未初始化。");
                }

                string key = parsed.AbsoluteUri;
                EpisodeWorkerHost831 existing;
                if (episodeWorkers.TryGetValue(key, out existing))
                {
                    episodeWorkers.Remove(key);
                    existing.Dispose();
                }

                var worker = new EpisodeWorkerHost831(key);
                episodeWorkers[key] = worker;
                await worker.InitializeAndNavigateAsync(webEnv831, episodeCaptureScriptCache);

                reply["ok"] = true;
            }
            catch (Exception ex)
            {
                reply["ok"] = false;
                reply["error"] = ex.Message;
            }

            PostJsonToWebView(assistantWebView, reply);
        }

        private void HandleEpisodeWorkerClose(string url)
        {
            if (string.IsNullOrWhiteSpace(url))
            {
                foreach (EpisodeWorkerHost831 w in episodeWorkers.Values)
                {
                    try { w.Dispose(); } catch { }
                }
                episodeWorkers.Clear();
                return;
            }
            EpisodeWorkerHost831 target;
            if (episodeWorkers.TryGetValue(url.Trim(), out target))
            {
                episodeWorkers.Remove(url.Trim());
                try { target.Dispose(); } catch { }
            }
        }

        private void HandleScriptExport(Dictionary<string, object> msg, WebView2 replyTarget)
        {
            string id = JsonHelper.GetString(msg, "id", "");
            string rawName = JsonHelper.GetString(msg, "name", "831导出.txt");
            string b64Data = JsonHelper.GetString(msg, "data", "");
            bool isGenerationRecord = JsonHelper.GetBool(msg, "generationRecord", false);
            bool isGenerationReport = JsonHelper.GetBool(msg, "generationReport", false);

            var reply = new Dictionary<string, object>();
            reply["type"] = "HUHUA_SCRIPT_EXPORT_RESULT";
            reply["id"] = id;

            try
            {
                byte[] bytes = Convert.FromBase64String(b64Data ?? "");
                string safeName = SanitizeExportFileName(rawName);
                string savedPath = "";

                if (isGenerationRecord)
                {
                    string dir = Path.Combine(
                        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                        "HuahuaToolbox",
                        "831GenerationRecords");
                    Directory.CreateDirectory(dir);
                    savedPath = Path.Combine(dir, safeName);
                    File.WriteAllBytes(savedPath, bytes);
                    reply["ok"] = true;
                    reply["cancelled"] = false;
                    reply["path"] = savedPath;
                }
                else if (isGenerationReport)
                {
                    string desktop = Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory);
                    if (string.IsNullOrEmpty(desktop) || !Directory.Exists(desktop))
                    {
                        desktop = RuntimeLinksStore.GetDataRoot();
                    }
                    Directory.CreateDirectory(desktop);
                    savedPath = Path.Combine(desktop, safeName);
                    File.WriteAllBytes(savedPath, bytes);
                    reply["ok"] = true;
                    reply["cancelled"] = false;
                    reply["path"] = savedPath;
                }
                else
                {
                    using (var dlg = new SaveFileDialog())
                    {
                        dlg.FileName = safeName;
                        dlg.Title = "保存 831 导出文件";
                        string ext = Path.GetExtension(safeName).ToLowerInvariant();
                        if (ext == ".png") dlg.Filter = "PNG 图片 (*.png)|*.png|所有文件 (*.*)|*.*";
                        else if (ext == ".html") dlg.Filter = "HTML 报告 (*.html)|*.html|所有文件 (*.*)|*.*";
                        else if (ext == ".json") dlg.Filter = "JSON 文件 (*.json)|*.json|所有文件 (*.*)|*.*";
                        else dlg.Filter = "文本清单 (*.txt)|*.txt|所有文件 (*.*)|*.*";

                        if (dlg.ShowDialog(FindForm()) == DialogResult.OK && !string.IsNullOrWhiteSpace(dlg.FileName))
                        {
                            File.WriteAllBytes(dlg.FileName, bytes);
                            reply["ok"] = true;
                            reply["cancelled"] = false;
                            reply["path"] = dlg.FileName;
                        }
                        else
                        {
                            reply["ok"] = true;
                            reply["cancelled"] = true;
                        }
                    }
                }
            }
            catch (Exception ex)
            {
                reply["ok"] = false;
                reply["error"] = ex.Message;
            }

            PostJsonToWebView(replyTarget, reply);
        }

        private void ApplyAssistantCollapse(bool collapsed)
        {
            if (IsDisposed || split == null || split.IsDisposed) return;
            if (!assistantCollapsed && collapsed && !split.Panel2Collapsed)
            {
                int currentRight = split.ClientSize.Width - split.SplitterDistance - split.SplitterWidth;
                if (currentRight >= 300 && currentRight <= 700)
                {
                    expandedAssistantWidth = currentRight;
                }
            }
            assistantCollapsed = collapsed;
            toolbar.SetToolboxOpen(!assistantCollapsed);
            ConfigureSplitter();
            if (!assistantCollapsed)
            {
                InjectThemeIntoAssistant();
            }
        }

        private void HandleDialogueCompare(Dictionary<string, object> msg, WebView2 replyTarget)
        {
            string requestId = JsonHelper.GetString(msg, "requestId", "");
            string original = JsonHelper.GetString(msg, "original", "");

            var shots = new List<string>();
            object shotsObj;
            if (msg.TryGetValue("shots", out shotsObj) && shotsObj != null)
            {
                object[] arr = shotsObj as object[];
                if (arr != null)
                {
                    for (int i = 0; i < arr.Length; i++)
                    {
                        shots.Add(arr[i] != null ? Convert.ToString(arr[i], CultureInfo.InvariantCulture) : "");
                    }
                }
                else
                {
                    var listObj = shotsObj as System.Collections.ArrayList;
                    if (listObj != null)
                    {
                        for (int i = 0; i < listObj.Count; i++)
                        {
                            shots.Add(listObj[i] != null ? Convert.ToString(listObj[i], CultureInfo.InvariantCulture) : "");
                        }
                    }
                }
            }

            var reply = new Dictionary<string, object>();
            reply["type"] = "HUHUA_DIALOGUE_COMPARE_RESULT";
            reply["requestId"] = requestId;
            try
            {
                reply["result"] = DialogueCompareBridge831.Compare(original, shots);
            }
            catch (Exception ex)
            {
                reply["error"] = ex.Message;
            }
            PostJsonToWebView(replyTarget, reply);
        }

        /// <summary>
        /// Reads localStorage token + WebView2 CookieManager cookies from BOTH www.831xz.com and w2.831xz.com
        /// (in-memory only, never written to disk), notifies OnSessionSynced listeners, and pushes to loopback
        /// core-engine POST /api/v1/831/session/sync.
        /// </summary>
        public async Task Sync831SessionAsync(bool force)
        {
            if (syncingSession || IsDisposed || siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null)
            {
                return;
            }
            Uri src = siteWebView.Source;
            if (src == null || !Is831Host(src.Host))
            {
                return;
            }

            syncingSession = true;
            try
            {
                string js =
                    "(function(){" +
                    "  try {" +
                    "    var t = localStorage.getItem('token') || '';" +
                    "    if (t && t.charAt(0) === '\"') { try { t = JSON.parse(t); } catch(_) {} }" +
                    "    if (!t) {" +
                    "      try { var u = JSON.parse(localStorage.getItem('user') || '{}'); t = u.token || (u.value && u.value.token) || (u.state && u.state.token) || ''; } catch(_) {}" +
                    "    }" +
                    "    var m = location.pathname.match(/^\\/video-generation\\/(\\d+)\\//);" +
                    "    var q = new URLSearchParams(location.search);" +
                    "    var cid = (m && m[1]) || (location.pathname === '/section' ? (q.get('id') || '') : '');" +
                    "    return JSON.stringify({ origin: location.origin, token: String(t || ''), creationId: String(cid || '') });" +
                    "  } catch(e) { return JSON.stringify({ origin: '', token: '', creationId: '' }); }" +
                    "})();";

                string rawJs = await siteWebView.CoreWebView2.ExecuteScriptAsync(js);
                Dictionary<string, object> jsObj = JsonHelper.ParseObject(rawJs);
                string token = JsonHelper.GetString(jsObj, "token", "").Trim();
                string creationId = JsonHelper.GetString(jsObj, "creationId", "").Trim();
                string pageOrigin = JsonHelper.GetString(jsObj, "origin", "").Trim();
                if (string.IsNullOrEmpty(pageOrigin))
                {
                    pageOrigin = src.GetLeftPart(UriPartial.Authority);
                }
                string baseOrigin = string.IsNullOrEmpty(pageOrigin) ? Primary831Url.TrimEnd('/') : pageOrigin.TrimEnd('/');

                var cookieMap = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
                var cookieOrder = new List<string>();
                string[] cookieDomains = string.Equals(baseOrigin, "https://www.831xz.com", StringComparison.OrdinalIgnoreCase)
                    ? new[] { "https://www.831xz.com", "https://w2.831xz.com", "https://831xz.com" }
                    : new[] { "https://w2.831xz.com", "https://www.831xz.com", "https://831xz.com" };

                foreach (string domainUrl in cookieDomains)
                {
                    try
                    {
                        IReadOnlyList<CoreWebView2Cookie> cookies = await siteWebView.CoreWebView2.CookieManager.GetCookiesAsync(domainUrl);
                        if (cookies != null)
                        {
                            foreach (CoreWebView2Cookie ck in cookies)
                            {
                                if (ck != null && !string.IsNullOrEmpty(ck.Name) && !cookieMap.ContainsKey(ck.Name))
                                {
                                    cookieMap[ck.Name] = ck.Value ?? "";
                                    cookieOrder.Add(ck.Name);
                                }
                            }
                        }
                    }
                    catch { }
                }

                var cookiePairs = new List<string>(cookieOrder.Count);
                foreach (string k in cookieOrder)
                {
                    cookiePairs.Add(k + "=" + cookieMap[k]);
                }
                string cookieHeader = string.Join("; ", cookiePairs.ToArray());

                bool hasSession = !string.IsNullOrEmpty(token) || !string.IsNullOrEmpty(cookieHeader);
                string fp = ComputeSha256Text(baseOrigin + "|" + token + "|" + cookieHeader + "|" + creationId);
                if (!force && string.Equals(fp, lastSyncedFingerprint, StringComparison.Ordinal))
                {
                    return;
                }
                lastSyncedFingerprint = fp;

                var info = new Session831SyncInfo
                {
                    BaseUrl = baseOrigin,
                    Token = token,
                    Cookie = cookieHeader,
                    CurrentCreationId = creationId,
                    HasSession = hasSession,
                    SyncedAtUtc = DateTime.UtcNow
                };

                if (!IsDisposed)
                {
                    string hostTag = src.Host ?? "w2.831xz.com";
                    if (directBypassProxy)
                    {
                        syncStatusBadge.Text = !string.IsNullOrEmpty(token)
                            ? "🟢 物理网卡直连 · 已同步 (" + hostTag + ")"
                            : "🟢 物理网卡直连 (" + hostTag + ")";
                        syncStatusBadge.ForeColor = Color.FromArgb(18, 122, 68);
                    }
                    else
                    {
                        syncStatusBadge.Text = !string.IsNullOrEmpty(token)
                            ? "🟢 831 登录态已同步 (" + hostTag + ")"
                            : (hasSession ? "🟡 831 已连上（请登录账号）" : "⚪ 未登录 831");
                        syncStatusBadge.ForeColor = !string.IsNullOrEmpty(token)
                            ? Color.FromArgb(18, 122, 68)
                            : Color.FromArgb(110, 118, 114);
                    }
                }

                if (OnSessionSynced != null)
                {
                    try { OnSessionSynced(info); } catch { }
                }

                if (hasSession)
                {
                    string origin = ResolveCoreLoopbackOrigin();
                    if (!string.IsNullOrEmpty(origin))
                    {
                        await PostSessionToCoreEngineAsync(origin, info);
                    }
                }
            }
            catch
            {
            }
            finally
            {
                syncingSession = false;
            }
        }

        private string ResolveCoreLoopbackOrigin()
        {
            string candidate = !string.IsNullOrWhiteSpace(coreOriginOverride) ? coreOriginOverride.Trim() : "";
            if (string.IsNullOrEmpty(candidate))
            {
                try
                {
                    string statePath = Path.Combine(RuntimeLinksStore.GetDataRoot(), "shell-runtime.json");
                    if (File.Exists(statePath))
                    {
                        Dictionary<string, object> dict = JsonHelper.ParseObject(File.ReadAllText(statePath, Encoding.UTF8));
                        candidate = JsonHelper.GetString(dict, "origin", "").Trim();
                    }
                }
                catch { }
            }
            if (string.IsNullOrEmpty(candidate)) return "";
            Uri u;
            if (!Uri.TryCreate(candidate, UriKind.Absolute, out u)) return "";
            if (!string.Equals(u.Scheme, "http", StringComparison.OrdinalIgnoreCase)) return "";
            if (!string.Equals(u.Host, "127.0.0.1", StringComparison.OrdinalIgnoreCase) &&
                !string.Equals(u.Host, "localhost", StringComparison.OrdinalIgnoreCase))
            {
                return "";
            }
            return u.GetLeftPart(UriPartial.Authority).TrimEnd('/');
        }

        private static Task PostSessionToCoreEngineAsync(string loopbackOrigin, Session831SyncInfo info)
        {
            return Task.Run(delegate
            {
                try
                {
                    var payload = new Dictionary<string, object>();
                    payload["baseUrl"] = info.BaseUrl;
                    payload["token"] = info.Token;
                    payload["cookie"] = info.Cookie;
                    payload["currentCreationId"] = info.CurrentCreationId;
                    payload["source"] = "webview2_auto";

                    byte[] body = Encoding.UTF8.GetBytes(JsonHelper.Serialize(payload));
                    var req = (HttpWebRequest)WebRequest.Create(loopbackOrigin + "/api/v1/831/session/sync");
                    req.Method = "POST";
                    req.ContentType = "application/json; charset=utf-8";
                    req.Timeout = 5000;
                    req.ReadWriteTimeout = 5000;
                    req.Proxy = null;
                    req.ContentLength = body.Length;

                    using (Stream s = req.GetRequestStream())
                    {
                        s.Write(body, 0, body.Length);
                    }
                    using (WebResponse resp = req.GetResponse())
                    {
                        // Consumed and disposed cleanly
                    }
                }
                catch
                {
                    // Silent best-effort loopback sync (core-engine may still be starting or route not mounted yet)
                }
            });
        }

        private static string ComputeSha256Text(string raw)
        {
            using (var sha = SHA256.Create())
            {
                byte[] bytes = Encoding.UTF8.GetBytes(raw ?? "");
                return BitConverter.ToString(sha.ComputeHash(bytes)).Replace("-", "");
            }
        }

        private static bool Is831Host(string host)
        {
            if (string.IsNullOrWhiteSpace(host)) return false;
            string h = host.Trim().ToLowerInvariant();
            return h == "831xz.com" || h.EndsWith(".831xz.com", StringComparison.Ordinal);
        }

        private static bool IsTrusted831Source(string source)
        {
            if (string.IsNullOrWhiteSpace(source)) return false;
            Uri u;
            if (!Uri.TryCreate(source, UriKind.Absolute, out u)) return false;
            return string.Equals(u.Scheme, "https", StringComparison.OrdinalIgnoreCase) && Is831Host(u.Host);
        }

        private static string SanitizeExportFileName(string raw)
        {
            string name = Path.GetFileName((raw ?? "").Trim());
            if (string.IsNullOrEmpty(name)) name = "831_export.txt";
            foreach (char invalid in Path.GetInvalidFileNameChars())
            {
                name = name.Replace(invalid, '_');
            }
            if (name.Length > 120) name = name.Substring(0, 120);
            return name;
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

        private static async Task<CoreWebView2Environment> Create831WebEnvironmentAsync(bool bypassProxy, bool repairedProfile, string lanProxyUrl)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string legacyRoot = Path.Combine(localApp, "HuahuaToolbox");
            string envData = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
            string root = legacyRoot;
            if (!string.IsNullOrWhiteSpace(envData))
            {
                // Inherit legacy %LocalAppData%\HuahuaToolbox\WebView2-831-v5.1.20 if present so returning users stay logged in
                string legacyProfile = Path.Combine(legacyRoot, "WebView2-831-v5.1.20");
                if (!Directory.Exists(legacyProfile))
                {
                    root = envData.Trim();
                }
            }
            Directory.CreateDirectory(root);

            bool hasLanBridge = bypassProxy && !string.IsNullOrWhiteSpace(lanProxyUrl);
            string folderName;
            if (hasLanBridge)
            {
                folderName = repairedProfile ? "WebView2-831-lan-direct-repaired" : "WebView2-831-lan-direct";
            }
            else if (repairedProfile)
            {
                folderName = bypassProxy ? "WebView2-831-repaired-direct" : "WebView2-831-repaired";
            }
            else
            {
                folderName = bypassProxy ? "WebView2-831-direct" : "WebView2-831-v5.1.20";
            }
            string userData = Path.Combine(root, folderName);

            const string baseArgs = "--disable-background-timer-throttling --disable-renderer-backgrounding --disable-backgrounding-occluded-windows --ignore-certificate-errors";
            string browserArgs;
            if (hasLanBridge)
            {
                browserArgs = baseArgs + " --proxy-server=\"" + lanProxyUrl.Trim() + "\" --proxy-bypass-list=127.0.0.1;localhost";
            }
            else if (bypassProxy)
            {
                browserArgs = baseArgs + " --no-proxy-server --proxy-bypass-list=*.831xz.com;831xz.com";
            }
            else
            {
                browserArgs = baseArgs;
            }

            try
            {
                var opts = new CoreWebView2EnvironmentOptions
                {
                    AreBrowserExtensionsEnabled = true,
                    AdditionalBrowserArguments = browserArgs
                };
                return await CoreWebView2Environment.CreateAsync(null, userData, opts);
            }
            catch
            {
                // Fallback outside catch block (C# 5 prohibits await inside catch) to guarantee zero 0x8007139F collision.
            }

            string safeFolder = hasLanBridge
                ? "WebView2-831-lan-direct-" + DateTime.UtcNow.Ticks
                : (bypassProxy ? "WebView2-831-safe-direct" : "WebView2-831-safe");
            string safeUserData = Path.Combine(root, safeFolder);
            var safeOpts = new CoreWebView2EnvironmentOptions
            {
                AreBrowserExtensionsEnabled = true,
                AdditionalBrowserArguments = browserArgs
            };
            return await CoreWebView2Environment.CreateAsync(null, safeUserData, safeOpts);
        }

        private void NavigateSite(string rawInput)
        {
            if (siteWebView == null || siteWebView.CoreWebView2 == null) return;
            string url = NormalizeAddress(rawInput);
            if (!string.IsNullOrEmpty(url))
            {
                autoFailoverUsed = false;
                showingRecoveryPage = false;
                lastRequested831Url = url;
                toolbar.Address.Text = url;
                Uri parsed;
                if (Uri.TryCreate(url, UriKind.Absolute, out parsed))
                {
                    toolbar.SetActiveRoute(parsed.Host);
                }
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
            string hostLower = (parsed.Host ?? "").Trim().ToLowerInvariant();
            if (hostLower == "www.831xz.com" || hostLower == "831xz.com")
            {
                string pq = string.IsNullOrEmpty(parsed.PathAndQuery) ? "/" : parsed.PathAndQuery;
                return "https://w2.831xz.com" + pq + parsed.Fragment;
            }
            return parsed.AbsoluteUri;
        }

        private static string DescribeWebErrorChinese(CoreWebView2WebErrorStatus status)
        {
            switch (status)
            {
                case CoreWebView2WebErrorStatus.ConnectionReset:
                case CoreWebView2WebErrorStatus.ConnectionAborted:
                case CoreWebView2WebErrorStatus.CannotConnect:
                case CoreWebView2WebErrorStatus.ServerUnreachable:
                    return "连接被重置或无法建立安全连接（常见原因：本机代理 / TUN 虚拟网卡拦截了 w2.831xz.com）";
                case CoreWebView2WebErrorStatus.CertificateIsInvalid:
                case CoreWebView2WebErrorStatus.CertificateCommonNameIsIncorrect:
                case CoreWebView2WebErrorStatus.CertificateExpired:
                case CoreWebView2WebErrorStatus.CertificateRevoked:
                    return "HTTPS 安全证书握手异常（请检查本机代理或系统时间）";
                case CoreWebView2WebErrorStatus.HostNameNotResolved:
                    return "域名解析失败（请检查网络连接或 DNS 设置）";
                case CoreWebView2WebErrorStatus.Timeout:
                    return "连接超时（网站响应较慢或网络节点不通）";
                case CoreWebView2WebErrorStatus.Disconnected:
                    return "本机网络已断开，请检查联网状态";
                case CoreWebView2WebErrorStatus.ValidProxyAuthenticationRequired:
                    return "本机代理需要鉴权，建议直接点击下方按钮在系统默认浏览器打开或尝试物理网卡直连";
                default:
                    return "当前网络环境暂时无法连通 w2.831xz.com";
            }
        }

        private static string BuildRecoveryHtml(string failedUrl, CoreWebView2WebErrorStatus errorStatus, bool isDirectBypass)
        {
            string safeUrl = WebUtility.HtmlEncode(string.IsNullOrWhiteSpace(failedUrl) ? Default831Url : NormalizeAddress(failedUrl));
            string safeCode = WebUtility.HtmlEncode(errorStatus.ToString());
            string safeReason = WebUtility.HtmlEncode(DescribeWebErrorChinese(errorStatus));
            string modeNote = isDirectBypass
                ? "当前已开启物理网卡直连模式；若仍无法连通，可直接点击下方首按钮在系统默认浏览器打开 w2.831xz.com。"
                : "您可直接点击下方按钮在系统默认浏览器打开 <code>w2.831xz.com</code>，或开启物理网卡直连绕过本机 TUN 代理重试。";

            return "<!doctype html><html><head><meta charset=\"utf-8\"><style>" +
                   "*{box-sizing:border-box}body{margin:0;padding:28px 20px;font-family:'Microsoft YaHei UI',sans-serif;background:#faf7f2;color:#3d2b1a;display:flex;justify-content:center;align-items:flex-start;min-height:100vh}" +
                   ".wrap{max-width:660px;width:100%;background:#ffffff;border:1px solid #eadcc8;border-radius:18px;padding:26px 28px;box-shadow:0 10px 30px rgba(133,89,22,0.07)}" +
                   ".badge{display:inline-block;padding:4px 12px;border-radius:999px;background:#fff1d6;color:#9a5800;font-size:12px;font-weight:700;margin-bottom:10px}" +
                   "h1{margin:0 0 8px;font-size:20px;color:#2e1f12}.desc{margin:0 0 14px;font-size:14px;line-height:1.7;color:#5c4734}" +
                   ".tip{background:#fff8e8;border:1px solid #f4d38c;border-radius:12px;padding:12px 14px;font-size:13px;line-height:1.7;color:#664415;margin-bottom:16px}" +
                   ".tip code{background:#f7e5bc;padding:1px 6px;border-radius:5px;font-family:Consolas,monospace}" +
                   ".meta{background:#f8f9fb;border:1px solid #e6eaf0;border-radius:10px;padding:10px 14px;font-size:12px;color:#5a6573;line-height:1.7;margin-bottom:18px;word-break:break-all}" +
                   ".grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin-bottom:14px}" +
                   ".btn{appearance:none;border:1px solid #e2d4bc;background:#ffffff;color:#3a2a1a;border-radius:12px;padding:12px 16px;font-size:13.5px;font-weight:700;cursor:pointer;text-align:center;transition:all .15s}" +
                   ".btn:hover{background:#fff6e3;border-color:#e4a938}" +
                   ".btn-primary{grid-column:1 / -1;background:linear-gradient(135deg,#f5b23b,#e88d1d);color:#ffffff;border:none;font-size:15px;padding:14px 18px;box-shadow:0 4px 14px rgba(232,141,29,0.26)}" +
                   ".btn-primary:hover{filter:brightness(1.04)}" +
                   ".foot{display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;padding-top:10px;border-top:1px dashed #eadcc2;font-size:12px;color:#8a745b}" +
                   ".linkbtn{background:none;border:none;color:#b4690e;font-size:12px;font-weight:600;cursor:pointer;text-decoration:underline;padding:4px 0}" +
                   "</style></head><body><div class=\"wrap\">" +
                   "<div class=\"badge\">831 工作台连通助手</div>" +
                   "<h1>网络暂时无法直达 w2.831xz.com</h1>" +
                   "<p class=\"desc\">" + safeReason + "</p>" +
                   "<div class=\"tip\">💡 " + modeNote + "</div>" +
                   "<div class=\"meta\">访问地址：" + safeUrl + "<br>网络状态码：<strong>" + safeCode + "</strong></div>" +
                   "<div class=\"grid\">" +
                   "<button class=\"btn btn-primary\" onclick=\"send('open_external')\">🧭 在系统默认浏览器直接打开 w2.831xz.com</button>" +
                   "<button class=\"btn\" onclick=\"send('retry')\">🔄 重新加载 w2.831xz.com</button>" +
                   "<button class=\"btn\" onclick=\"send('direct_bypass')\">⚡ 尝试物理网卡直连 (绕过 TUN)</button>" +
                   "</div>" +
                   "<div class=\"foot\"><span>账号密码支持本机自动加密记忆与自动登录</span>" +
                   "<button class=\"linkbtn\" onclick=\"send('repair_profile')\">🔧 重建洁净浏览器缓存</button></div>" +
                   "</div><script>" +
                   "function send(act){try{if(window.chrome&&window.chrome.webview){window.chrome.webview.postMessage({type:'HUHUA_831_RECOVERY_ACTION',action:act});}}catch(e){}}" +
                   "</script></body></html>";
        }

        private static string BuildFallbackHtml(string errorMessage)
        {
            string safe = WebUtility.HtmlEncode(errorMessage ?? "");
            return "<!doctype html><html><head><meta charset=\"utf-8\"><style>" +
                   "body{margin:0;padding:18px;font-family:'Microsoft YaHei UI',sans-serif;background:#faf7f2;color:#432f1f}" +
                   ".card{border:1px solid #f0c46a;border-radius:16px;padding:18px;background:#fff7dc}" +
                   ".title{font-size:18px;font-weight:700;margin:6px 0 10px}.hint{line-height:1.7;color:#7e694e;font-size:13px}" +
                   ".err{margin-top:12px;padding:10px;border-radius:10px;background:#fff0ee;color:#b91c1c;font-size:12px;word-break:break-all}" +
                   "</style></head><body><div class=\"card\"><div class=\"title\">🧩 831 扩展插件加载提示</div>" +
                   "<div class=\"hint\">左侧 w2.831xz.com 已正常启动。右侧扩展插件未能自动挂载，请确认 831 扩展目录已就绪。</div>" +
                   "<div class=\"err\">" + safe + "</div></div></body></html>";
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                if (sessionSyncTimer != null)
                {
                    try { sessionSyncTimer.Stop(); sessionSyncTimer.Dispose(); } catch { }
                }
                HandleEpisodeWorkerClose("");
                foreach (Form popup in isolatedPopups.ToArray())
                {
                    try { if (!popup.IsDisposed) { popup.Close(); popup.Dispose(); } } catch { }
                }
                isolatedPopups.Clear();
                extensionInstallGate.Dispose();
                if (siteWebView != null) { try { siteWebView.Dispose(); } catch { } }
                if (assistantWebView != null) { try { assistantWebView.Dispose(); } catch { } }
                StopLanDirectBridge();
                if (autoProbeCompleted || autoFailoverUsed) { }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Coordinates the persistent Browser831WorkspacePanel between docked overlay inside StudioShellForm
    /// (clamped >= 228px left so the sidebar is NEVER occluded) and a standalone window,
    /// preserving cookies, session, and loaded Chrome extension across tab switches.
    /// </summary>
    internal sealed class Browser831HostController : IDisposable
    {
        private const int MinDockedSidebarWidth = 56;
        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private Browser831WorkspacePanel panel;
        private Form standaloneForm;
        private bool isDocked;
        private Rectangle lastDockBounds = Rectangle.Empty;
        private string coreOrigin = "";
        private string lastAppearance = "";
        private string lastAccent = "";
        private string lastCssVarsJson = "";

        public string LoadedExtensionId
        {
            get { return panel != null && !panel.IsDisposed ? panel.LoadedExtensionId : ""; }
        }

        public string CoreOrigin
        {
            get { return coreOrigin; }
            set
            {
                coreOrigin = value ?? "";
                if (panel != null && !panel.IsDisposed) panel.CoreOrigin = coreOrigin;
            }
        }

        public event Action<Session831SyncInfo> OnSessionSynced;

        public Browser831HostController(StudioShellForm shell, string appBaseDir)
        {
            ownerShell = shell;
            baseDir = appBaseDir;
        }

        private Browser831WorkspacePanel EnsurePanel()
        {
            if (panel == null || panel.IsDisposed)
            {
                panel = new Browser831WorkspacePanel(baseDir, ToggleDockWindowMode, ToggleMaximizeWindowMode);
                panel.CoreOrigin = coreOrigin;
                panel.OnSessionSynced += delegate(Session831SyncInfo info)
                {
                    if (OnSessionSynced != null) OnSessionSynced(info);
                };
                if (!string.IsNullOrEmpty(lastAppearance) || !string.IsNullOrEmpty(lastAccent) || !string.IsNullOrEmpty(lastCssVarsJson))
                {
                    panel.ApplyTheme(lastAppearance, lastAccent, lastCssVarsJson);
                }
            }
            return panel;
        }

        public void ApplyTheme(string appearance, string accent, string cssVarsJson)
        {
            lastAppearance = appearance ?? "";
            lastAccent = accent ?? "";
            lastCssVarsJson = cssVarsJson ?? "";
            if (panel != null && !panel.IsDisposed)
            {
                panel.ApplyTheme(lastAppearance, lastAccent, lastCssVarsJson);
            }
        }

        public bool ToggleToolbox(bool? explicitOpen)
        {
            Browser831WorkspacePanel p = EnsurePanel();
            return p.ToggleToolbox(explicitOpen);
        }

        public Task ForceSyncSessionAsync()
        {
            if (panel != null && !panel.IsDisposed)
            {
                return panel.Sync831SessionAsync(true);
            }
            return Task.FromResult(0);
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
                    : new Rectangle(MinDockedSidebarWidth, 56, Math.Max(400, ownerShell.ClientSize.Width - MinDockedSidebarWidth), Math.Max(300, ownerShell.ClientSize.Height - 56));
                AttachDocked(panel, target);
            }
        }

        private void ToggleMaximizeWindowMode()
        {
            if (panel == null || panel.IsDisposed) return;
            if (isDocked)
            {
                AttachToStandaloneWindow(panel);
                if (standaloneForm != null && !standaloneForm.IsDisposed)
                {
                    standaloneForm.WindowState = FormWindowState.Maximized;
                    panel.SetMaximizedState(true);
                }
                return;
            }
            if (standaloneForm != null && !standaloneForm.IsDisposed)
            {
                bool nextMax = standaloneForm.WindowState != FormWindowState.Maximized;
                standaloneForm.WindowState = nextMax ? FormWindowState.Maximized : FormWindowState.Normal;
                panel.SetMaximizedState(nextMax);
                standaloneForm.BringToFront();
                standaloneForm.Activate();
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
            p.SetMaximizedState(false);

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
                    Text = "🧩 831 工具箱 — w2.831xz.com 独立窗口",
                    Size = new Size(1460, 900),
                    MinimumSize = new Size(980, 620),
                    StartPosition = FormStartPosition.CenterScreen,
                    ShowInTaskbar = true,
                    BackColor = Color.FromArgb(250, 247, 242)
                };
                if (ownerShell.Icon != null) standaloneForm.Icon = ownerShell.Icon;
                standaloneForm.Resize += delegate
                {
                    if (panel != null && !panel.IsDisposed && standaloneForm != null && !standaloneForm.IsDisposed)
                    {
                        panel.SetMaximizedState(standaloneForm.WindowState == FormWindowState.Maximized);
                    }
                };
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
            p.SetMaximizedState(standaloneForm.WindowState == FormWindowState.Maximized);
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
                int defLeft = cw >= 520 ? MinDockedSidebarWidth : 0;
                return new Rectangle(defLeft, 56, Math.Max(200, cw - defLeft), Math.Max(200, ch - 56));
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
