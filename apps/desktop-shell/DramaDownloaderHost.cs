using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Hosts the latest 全能短剧视频下载器 / tiktok-drama-downloader executable
    /// (prioritizing D:\花花工具箱重构\build\tiktok-drama-downloader\dist) directly
    /// inside the 前期选片 workspace viewport via Win32 SetParent, or pops it out
    /// into a standalone desktop window on demand. Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal sealed class DramaDownloaderHostController : IDisposable
    {
        private delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern bool EnumWindows(EnumWindowsProc lpEnumFunc, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint lpdwProcessId);

        [DllImport("user32.dll")]
        private static extern bool IsWindow(IntPtr hWnd);

        [DllImport("user32.dll")]
        private static extern bool IsWindowVisible(IntPtr hWnd);

        [DllImport("user32.dll")]
        private static extern IntPtr GetWindow(IntPtr hWnd, uint uCmd);

        [DllImport("user32.dll")]
        private static extern IntPtr SetParent(IntPtr hWndChild, IntPtr hWndNewParent);

        [DllImport("user32.dll")]
        private static extern IntPtr GetParent(IntPtr hWnd);

        [DllImport("user32.dll", EntryPoint = "GetWindowLongPtr", SetLastError = true)]
        private static extern IntPtr GetWindowLongPtr64(IntPtr hWnd, int nIndex);

        [DllImport("user32.dll", EntryPoint = "SetWindowLongPtr", SetLastError = true)]
        private static extern IntPtr SetWindowLongPtr64(IntPtr hWnd, int nIndex, IntPtr dwNewLong);

        [DllImport("user32.dll")]
        private static extern bool MoveWindow(IntPtr hWnd, int X, int Y, int nWidth, int nHeight, bool bRepaint);

        [DllImport("user32.dll")]
        private static extern bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags);

        [DllImport("user32.dll")]
        private static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);

        [DllImport("user32.dll")]
        private static extern bool SetForegroundWindow(IntPtr hWnd);

        [DllImport("user32.dll", CharSet = CharSet.Unicode)]
        private static extern int GetWindowTextLength(IntPtr hWnd);

        [DllImport("user32.dll")]
        private static extern bool GetWindowRect(IntPtr hWnd, out RECT lpRect);

        [StructLayout(LayoutKind.Sequential)]
        private struct RECT
        {
            public int Left;
            public int Top;
            public int Right;
            public int Bottom;
        }

        private const int GWL_STYLE = -16;
        private const long WS_CAPTION = 0x00C00000L;
        private const long WS_THICKFRAME = 0x00040000L;
        private const long WS_MINIMIZEBOX = 0x00020000L;
        private const long WS_MAXIMIZEBOX = 0x00010000L;
        private const long WS_POPUP = 0x80000000L;
        private const long WS_CHILD = 0x40000000L;
        private const long WS_VISIBLE = 0x10000000L;
        private const long WS_CLIPCHILDREN = 0x02000000L;
        private const long WS_CLIPSIBLINGS = 0x04000000L;
        private const uint GW_OWNER = 4;
        private const uint SWP_FRAMECHANGED = 0x0020;
        private const uint SWP_NOMOVE = 0x0002;
        private const uint SWP_NOSIZE = 0x0001;
        private const uint SWP_NOZORDER = 0x0004;
        private const uint SWP_SHOWWINDOW = 0x0040;
        private const int SW_RESTORE = 9;
        private const int SW_SHOW = 5;

        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private Panel dockPanel;
        private Label statusLabel;
        private System.Windows.Forms.Timer syncTimer;
        private Process appProcess;
        private IntPtr embeddedHwnd = IntPtr.Zero;
        private long savedOriginalStyle;
        private string activeExePath = "";
        private bool isDocked;
        private bool launching;
        private Rectangle lastDockBounds = Rectangle.Empty;
        private int skinDebugPort;

        public string ActiveExePath
        {
            get { return activeExePath; }
        }

        public bool IsEmbeddedReady
        {
            get { return embeddedHwnd != IntPtr.Zero && IsWindow(embeddedHwnd); }
        }

        /// <summary>按花花工具箱当前外观给下载器换肤（浅色 = 暖白，深色 = 原样）。</summary>
        public void ApplySkin(bool dark)
        {
            if (skinDebugPort <= 0) return;
            ElectronSkinInjector.ApplyAsync(skinDebugPort, dark);
        }

        public DramaDownloaderHostController(StudioShellForm shell, string appBaseDir)
        {
            ownerShell = shell;
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
        }

        private Panel EnsureDockPanel()
        {
            if (dockPanel == null || dockPanel.IsDisposed)
            {
                dockPanel = new Panel
                {
                    BackColor = Color.FromArgb(250, 247, 242),
                    Visible = false,
                    Margin = Padding.Empty,
                    Padding = Padding.Empty
                };
                statusLabel = new Label
                {
                    Dock = DockStyle.Fill,
                    TextAlign = ContentAlignment.MiddleCenter,
                    Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Regular),
                    ForeColor = Color.FromArgb(124, 111, 96),
                    Text = "正在加载全能短剧视频下载客户端…"
                };
                dockPanel.Controls.Add(statusLabel);
                dockPanel.Resize += delegate { SyncEmbeddedChildSize(); };

                syncTimer = new System.Windows.Forms.Timer { Interval = 650 };
                syncTimer.Tick += delegate
                {
                    if (!isDocked || dockPanel == null || dockPanel.IsDisposed || !dockPanel.Visible) return;
                    if (embeddedHwnd != IntPtr.Zero && !IsWindow(embeddedHwnd))
                    {
                        embeddedHwnd = IntPtr.Zero;
                        if (statusLabel != null && !statusLabel.IsDisposed)
                        {
                            statusLabel.Text = "下载器窗口已关闭，切换或点击重新连接即可再次唤醒";
                            statusLabel.Visible = true;
                        }
                        return;
                    }
                    if (embeddedHwnd == IntPtr.Zero)
                    {
                        TryCaptureAndEmbedWindow();
                    }
                    else
                    {
                        SyncEmbeddedChildSize();
                    }
                };
            }
            return dockPanel;
        }

        public async Task<bool> OpenAsync(string mode, Rectangle dockBounds, string customExePath)
        {
            if (ownerShell == null || ownerShell.IsDisposed) return false;

            string resolved = await ResolveRunnableExecutableAsync(customExePath);
            if (string.IsNullOrEmpty(resolved) || !File.Exists(resolved))
            {
                HideDock();
                return false;
            }
            activeExePath = resolved;

            bool openStandalone = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (openStandalone)
            {
                DetachToStandaloneWindow();
                return true;
            }

            Panel host = EnsureDockPanel();
            isDocked = true;
            if (!dockBounds.IsEmpty && dockBounds.Width >= 80 && dockBounds.Height >= 80)
            {
                lastDockBounds = ClampBounds(dockBounds);
            }
            else if (lastDockBounds.IsEmpty)
            {
                lastDockBounds = ClampBounds(new Rectangle(72, 56, Math.Max(400, ownerShell.ClientSize.Width - 72), Math.Max(300, ownerShell.ClientSize.Height - 56)));
            }

            if (!ReferenceEquals(host.Parent, ownerShell))
            {
                ownerShell.Controls.Add(host);
            }
            host.Bounds = lastDockBounds;
            host.Visible = true;
            host.BringToFront();

            await EnsureProcessAndEmbedAsync(resolved);
            if (syncTimer != null) syncTimer.Start();
            return true;
        }

        public void UpdateDockBounds(Rectangle dockBounds)
        {
            if (dockBounds.Width < 40 || dockBounds.Height < 40) return;
            lastDockBounds = ClampBounds(dockBounds);
            if (isDocked && dockPanel != null && !dockPanel.IsDisposed && ReferenceEquals(dockPanel.Parent, ownerShell))
            {
                if (dockPanel.Bounds != lastDockBounds)
                {
                    dockPanel.Bounds = lastDockBounds;
                }
                SyncEmbeddedChildSize();
            }
        }

        public void HideDock()
        {
            isDocked = false;
            if (syncTimer != null) syncTimer.Stop();
            if (dockPanel != null && !dockPanel.IsDisposed)
            {
                dockPanel.Visible = false;
            }
        }

        private Rectangle ClampBounds(Rectangle raw)
        {
            int cw = Math.Max(320, ownerShell.ClientSize.Width);
            int ch = Math.Max(240, ownerShell.ClientSize.Height);
            int x = Math.Max(0, Math.Min(cw - 120, raw.X));
            int y = Math.Max(0, Math.Min(ch - 120, raw.Y));
            int w = Math.Max(120, Math.Min(cw - x, raw.Width));
            int h = Math.Max(120, Math.Min(ch - y, raw.Height));
            return new Rectangle(x, y, w, h);
        }

        private async Task<string> ResolveRunnableExecutableAsync(string customExePath)
        {
            string candidate = NativeAppsLauncher.ResolveTiktokDownloaderExe(customExePath, baseDir);
            if (string.IsNullOrEmpty(candidate) || !File.Exists(candidate)) return "";

            string fn = Path.GetFileName(candidate) ?? "";
            bool isSetup = fn.IndexOf("Setup", StringComparison.OrdinalIgnoreCase) >= 0;
            if (!isSetup)
            {
                return candidate;
            }

            // If dist contains an NSIS Setup installer and win-unpacked is absent, silently install (/S) once
            // so the user directly enters the new client without any intermediate setup wizard.
            Panel host = EnsureDockPanel();
            if (statusLabel != null && !statusLabel.IsDisposed)
            {
                statusLabel.Text = "检测到新版全能短剧下载安装包，正在静默部署最新客户端…";
                statusLabel.Visible = true;
            }
            string installedAfter = await Task.Run(delegate
            {
                try
                {
                    var psi = new ProcessStartInfo(candidate)
                    {
                        Arguments = "/S",
                        UseShellExecute = false,
                        CreateNoWindow = true,
                        WorkingDirectory = Path.GetDirectoryName(candidate) ?? ""
                    };
                    using (Process p = Process.Start(psi))
                    {
                        if (p != null)
                        {
                            p.WaitForExit(45000);
                        }
                    }
                }
                catch { }
                return NativeAppsLauncher.ResolveInstalledTiktokDownloaderOnly(baseDir);
            });

            if (!string.IsNullOrEmpty(installedAfter) && File.Exists(installedAfter))
            {
                NativeAppsLauncher.SaveTiktokDownloaderPath(installedAfter);
                return installedAfter;
            }
            return candidate;
        }

        private async Task EnsureProcessAndEmbedAsync(string exePath)
        {
            if (embeddedHwnd != IntPtr.Zero && IsWindow(embeddedHwnd))
            {
                AttachHwndToDock(embeddedHwnd);
                return;
            }

            if (launching) return;
            launching = true;
            try
            {
                // First check if a matching downloader process is already running
                Process existing = FindRunningDownloaderProcess(exePath);
                if (existing != null)
                {
                    appProcess = existing;
                }
                else if (appProcess == null || SafeHasExited(appProcess))
                {
                    if (statusLabel != null && !statusLabel.IsDisposed)
                    {
                        statusLabel.Text = "正在启动最新版全能短剧视频下载客户端…";
                        statusLabel.Visible = true;
                    }
                    try { skinDebugPort = ElectronSkinInjector.PickFreePort(); } catch { skinDebugPort = 0; }
                    var psi = new ProcessStartInfo(exePath)
                    {
                        UseShellExecute = false,
                        WorkingDirectory = Path.GetDirectoryName(exePath) ?? "",
                        Arguments = skinDebugPort > 0 ? ElectronSkinInjector.DebugArguments(skinDebugPort) : ""
                    };
                    appProcess = Process.Start(psi);
                }

                for (int attempt = 0; attempt < 45; attempt++)
                {
                    if (ownerShell.IsDisposed || !isDocked) return;
                    if (TryCaptureAndEmbedWindow())
                    {
                        return;
                    }
                    await Task.Delay(160);
                }
            }
            catch (Exception ex)
            {
                if (statusLabel != null && !statusLabel.IsDisposed)
                {
                    statusLabel.Text = "加载下载客户端遇到问题：" + ex.Message;
                    statusLabel.Visible = true;
                }
            }
            finally
            {
                launching = false;
            }
        }

        private static bool SafeHasExited(Process p)
        {
            if (p == null) return true;
            try { return p.HasExited; } catch { return true; }
        }

        private static Process FindRunningDownloaderProcess(string exePath)
        {
            string stem = Path.GetFileNameWithoutExtension(exePath) ?? "";
            string[] names = new[] { stem, "全能短剧视频下载器", "TikTokDramaDownloader", "tiktok-drama-downloader", "TikTok短剧下载器" };
            for (int n = 0; n < names.Length; n++)
            {
                string name = (names[n] ?? "").Trim();
                if (string.IsNullOrEmpty(name)) continue;
                try
                {
                    Process[] procs = Process.GetProcessesByName(name);
                    if (procs != null && procs.Length > 0)
                    {
                        Process pick = procs[0];
                        for (int i = 1; i < procs.Length; i++)
                        {
                            try { procs[i].Dispose(); } catch { }
                        }
                        return pick;
                    }
                }
                catch { }
            }
            return null;
        }

        private bool TryCaptureAndEmbedWindow()
        {
            if (dockPanel == null || dockPanel.IsDisposed || !dockPanel.IsHandleCreated) return false;

            var targetPids = new HashSet<uint>();
            if (appProcess != null && !SafeHasExited(appProcess))
            {
                try { targetPids.Add((uint)appProcess.Id); } catch { }
            }

            string stem = Path.GetFileNameWithoutExtension(activeExePath) ?? "";
            string[] names = new[] { stem, "全能短剧视频下载器", "TikTokDramaDownloader", "tiktok-drama-downloader", "TikTok短剧下载器" };
            for (int n = 0; n < names.Length; n++)
            {
                string nm = (names[n] ?? "").Trim();
                if (string.IsNullOrEmpty(nm)) continue;
                try
                {
                    Process[] list = Process.GetProcessesByName(nm);
                    for (int i = 0; i < list.Length; i++)
                    {
                        try { targetPids.Add((uint)list[i].Id); } catch { }
                        try { list[i].Dispose(); } catch { }
                    }
                }
                catch { }
            }

            if (targetPids.Count == 0) return false;

            IntPtr bestHwnd = IntPtr.Zero;
            int bestArea = 0;

            EnumWindows(delegate(IntPtr hWnd, IntPtr lParam)
            {
                uint pid;
                GetWindowThreadProcessId(hWnd, out pid);
                if (!targetPids.Contains(pid)) return true;
                if (!IsWindowVisible(hWnd)) return true;
                if (GetWindow(hWnd, GW_OWNER) != IntPtr.Zero) return true;

                RECT rc;
                if (!GetWindowRect(hWnd, out rc)) return true;
                int w = rc.Right - rc.Left;
                int h = rc.Bottom - rc.Top;
                if (w < 240 || h < 180) return true;

                int area = w * h + (GetWindowTextLength(hWnd) > 0 ? 50000 : 0);
                if (area > bestArea)
                {
                    bestArea = area;
                    bestHwnd = hWnd;
                }
                return true;
            }, IntPtr.Zero);

            if (bestHwnd == IntPtr.Zero) return false;

            embeddedHwnd = bestHwnd;
            AttachHwndToDock(bestHwnd);
            return true;
        }

        private void AttachHwndToDock(IntPtr hwnd)
        {
            if (hwnd == IntPtr.Zero || dockPanel == null || dockPanel.IsDisposed || !dockPanel.IsHandleCreated) return;
            try
            {
                ShowWindow(hwnd, SW_RESTORE);
                long curStyle = GetWindowLongPtr64(hwnd, GWL_STYLE).ToInt64();
                if (savedOriginalStyle == 0)
                {
                    savedOriginalStyle = curStyle;
                }
                long childStyle = (curStyle & ~(WS_CAPTION | WS_THICKFRAME | WS_MINIMIZEBOX | WS_MAXIMIZEBOX | WS_POPUP))
                                  | WS_CHILD | WS_VISIBLE | WS_CLIPCHILDREN | WS_CLIPSIBLINGS;
                SetParent(hwnd, dockPanel.Handle);
                SetWindowLongPtr64(hwnd, GWL_STYLE, new IntPtr(childStyle));
                SetWindowPos(hwnd, IntPtr.Zero, 0, 0, dockPanel.ClientSize.Width, dockPanel.ClientSize.Height,
                    SWP_FRAMECHANGED | SWP_NOZORDER | SWP_SHOWWINDOW);
                ApplySkin(ownerShell.IsDarkAppearance);
                if (statusLabel != null && !statusLabel.IsDisposed)
                {
                    statusLabel.Visible = false;
                }
            }
            catch { }
        }

        private void SyncEmbeddedChildSize()
        {
            if (embeddedHwnd == IntPtr.Zero || !IsWindow(embeddedHwnd)) return;
            if (dockPanel == null || dockPanel.IsDisposed || !dockPanel.IsHandleCreated) return;
            try
            {
                if (GetParent(embeddedHwnd) != dockPanel.Handle)
                {
                    SetParent(embeddedHwnd, dockPanel.Handle);
                }
                MoveWindow(embeddedHwnd, 0, 0, Math.Max(100, dockPanel.ClientSize.Width), Math.Max(100, dockPanel.ClientSize.Height), true);
            }
            catch { }
        }

        public void DetachToStandaloneWindow()
        {
            HideDock();
            if (embeddedHwnd != IntPtr.Zero && IsWindow(embeddedHwnd))
            {
                try
                {
                    SetParent(embeddedHwnd, IntPtr.Zero);
                    long restoreStyle = savedOriginalStyle != 0
                        ? savedOriginalStyle
                        : (WS_CAPTION | WS_THICKFRAME | WS_MINIMIZEBOX | WS_MAXIMIZEBOX | WS_VISIBLE);
                    restoreStyle = (restoreStyle & ~WS_CHILD) | WS_VISIBLE;
                    SetWindowLongPtr64(embeddedHwnd, GWL_STYLE, new IntPtr(restoreStyle));
                    Screen scr = Screen.FromControl(ownerShell);
                    Rectangle wa = scr != null ? scr.WorkingArea : new Rectangle(100, 100, 1280, 820);
                    int w = Math.Min(1220, Math.Max(900, (int)(wa.Width * 0.78)));
                    int h = Math.Min(820, Math.Max(620, (int)(wa.Height * 0.80)));
                    int x = wa.Left + (wa.Width - w) / 2;
                    int y = wa.Top + (wa.Height - h) / 2;
                    SetWindowPos(embeddedHwnd, IntPtr.Zero, x, y, w, h, SWP_FRAMECHANGED | SWP_SHOWWINDOW);
                    ShowWindow(embeddedHwnd, SW_SHOW);
                    SetForegroundWindow(embeddedHwnd);
                }
                catch { }
                embeddedHwnd = IntPtr.Zero;
                return;
            }

            if (!string.IsNullOrEmpty(activeExePath) && File.Exists(activeExePath))
            {
                NativeAppsLauncher.LaunchTiktokDownloader(activeExePath);
            }
            else
            {
                NativeAppsLauncher.LaunchTiktokDownloader(null);
            }
        }

        public void Dispose()
        {
            if (syncTimer != null)
            {
                try { syncTimer.Stop(); syncTimer.Dispose(); } catch { }
                syncTimer = null;
            }
            if (embeddedHwnd != IntPtr.Zero && IsWindow(embeddedHwnd))
            {
                try
                {
                    SetParent(embeddedHwnd, IntPtr.Zero);
                }
                catch { }
                embeddedHwnd = IntPtr.Zero;
            }
            if (appProcess != null)
            {
                try
                {
                    if (!appProcess.HasExited)
                    {
                        appProcess.CloseMainWindow();
                    }
                    appProcess.Dispose();
                }
                catch { }
                appProcess = null;
            }
            if (dockPanel != null)
            {
                try { dockPanel.Dispose(); } catch { }
                dockPanel = null;
            }
        }
    }
}
