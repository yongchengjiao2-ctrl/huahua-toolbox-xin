using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Drawing.Text;
using System.Globalization;
using System.IO;
using System.Net;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

[assembly: AssemblyTitle("花花工具箱")]
[assembly: AssemblyDescription("花花工具箱 · 本机与云端双模协作桌面终端（Windows 原生免依赖版）")]
[assembly: AssemblyCompany("Huahua Studio")]
[assembly: AssemblyProduct("花花工具箱")]
[assembly: AssemblyCopyright("Copyright © 2026 Huahua Studio")]
[assembly: AssemblyVersion("6.9.25.0")]
[assembly: AssemblyFileVersion("6.9.25.0")]

namespace HuahuaToolboxV6
{
    internal static class JsonHelper
    {
        private static JavaScriptSerializer CreateSerializer()
        {
            var s = new JavaScriptSerializer();
            s.MaxJsonLength = int.MaxValue;
            return s;
        }

        public static string Serialize(object value)
        {
            return CreateSerializer().Serialize(value);
        }

        public static Dictionary<string, object> ParseObject(string rawJson)
        {
            if (string.IsNullOrWhiteSpace(rawJson)) return null;
            var serializer = CreateSerializer();
            object parsed = serializer.DeserializeObject(rawJson);
            string nested = parsed as string;
            if (!string.IsNullOrWhiteSpace(nested))
            {
                parsed = serializer.DeserializeObject(nested);
            }
            return parsed as Dictionary<string, object>;
        }

        public static string GetString(Dictionary<string, object> dict, string key, string fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            string s = Convert.ToString(val, CultureInfo.InvariantCulture);
            return s != null ? s : fallback;
        }

        public static bool GetBool(Dictionary<string, object> dict, string key, bool fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            if (val is bool) return (bool)val;
            bool parsed;
            if (bool.TryParse(Convert.ToString(val, CultureInfo.InvariantCulture), out parsed))
                return parsed;
            return fallback;
        }

        public static int GetInt(Dictionary<string, object> dict, string key, int fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            if (val is int) return (int)val;
            if (val is long) return (int)(long)val;
            if (val is double) return (int)Math.Round((double)val);
            if (val is decimal) return (int)Math.Round((decimal)val);
            int parsed;
            if (int.TryParse(Convert.ToString(val, CultureInfo.InvariantCulture), NumberStyles.Integer, CultureInfo.InvariantCulture, out parsed))
                return parsed;
            return fallback;
        }

        public static double GetDouble(Dictionary<string, object> dict, string key, double fallback)
        {
            if (dict == null || key == null) return fallback;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return fallback;
            if (val is double) return (double)val;
            if (val is float) return (double)(float)val;
            if (val is decimal) return (double)(decimal)val;
            if (val is int) return (double)(int)val;
            if (val is long) return (double)(long)val;
            double parsed;
            if (double.TryParse(Convert.ToString(val, CultureInfo.InvariantCulture), NumberStyles.Float, CultureInfo.InvariantCulture, out parsed))
                return parsed;
            return fallback;
        }

        public static Dictionary<string, object> GetObject(Dictionary<string, object> dict, string key)
        {
            if (dict == null || key == null) return null;
            object val;
            if (!dict.TryGetValue(key, out val) || val == null) return null;
            return val as Dictionary<string, object>;
        }
    }

    internal static class Win32AppUserModelId
    {
        private static readonly Guid IPropertyStoreGuid = new Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99");
        private static readonly Guid AppUserModelIdFmtId = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3");
        private const uint AppUserModelIdPid = 5;
        private const ushort VT_LPWSTR = 31;

        [StructLayout(LayoutKind.Sequential, Pack = 4)]
        private struct PROPERTYKEY
        {
            public Guid fmtid;
            public uint pid;

            public PROPERTYKEY(Guid formatId, uint propertyId)
            {
                fmtid = formatId;
                pid = propertyId;
            }
        }

        [StructLayout(LayoutKind.Sequential)]
        private struct PROPVARIANT
        {
            public ushort vt;
            public ushort wReserved1;
            public ushort wReserved2;
            public ushort wReserved3;
            public IntPtr ptrVal;
            public IntPtr ptrPad;

            public static PROPVARIANT FromUnicodeString(string val)
            {
                PROPVARIANT pv = new PROPVARIANT();
                pv.vt = VT_LPWSTR;
                pv.wReserved1 = 0;
                pv.wReserved2 = 0;
                pv.wReserved3 = 0;
                pv.ptrVal = Marshal.StringToCoTaskMemUni(val ?? "");
                pv.ptrPad = IntPtr.Zero;
                return pv;
            }
        }

        [ComImport]
        [Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99")]
        [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IPropertyStore
        {
            [PreserveSig]
            int GetCount(out uint cProps);

            [PreserveSig]
            int GetAt(uint iProp, out PROPERTYKEY pkey);

            [PreserveSig]
            int GetValue(ref PROPERTYKEY key, out PROPVARIANT pv);

            [PreserveSig]
            int SetValue(ref PROPERTYKEY key, ref PROPVARIANT propvar);

            [PreserveSig]
            int Commit();
        }

        [DllImport("shell32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        private static extern int SetCurrentProcessExplicitAppUserModelID(string AppID);

        [DllImport("shell32.dll", SetLastError = true)]
        private static extern int SHGetPropertyStoreForWindow(
            IntPtr hwnd,
            ref Guid iid,
            [Out, MarshalAs(UnmanagedType.Interface)] out IPropertyStore propertyStore);

        [DllImport("ole32.dll")]
        private static extern int PropVariantClear(ref PROPVARIANT pvar);

        public static void TrySetProcessAppUserModelId(string appId)
        {
            if (string.IsNullOrWhiteSpace(appId)) return;
            try
            {
                SetCurrentProcessExplicitAppUserModelID(appId);
            }
            catch
            {
            }
        }

        public static void TrySetWindowAppUserModelId(IntPtr hwnd, string appId)
        {
            if (hwnd == IntPtr.Zero || string.IsNullOrWhiteSpace(appId)) return;
            try
            {
                Guid iid = IPropertyStoreGuid;
                IPropertyStore store;
                int hr = SHGetPropertyStoreForWindow(hwnd, ref iid, out store);
                if (hr < 0 || store == null) return;

                PROPVARIANT pv = PROPVARIANT.FromUnicodeString(appId);
                try
                {
                    PROPERTYKEY key = new PROPERTYKEY(AppUserModelIdFmtId, AppUserModelIdPid);
                    if (store.SetValue(ref key, ref pv) >= 0)
                    {
                        store.Commit();
                    }
                }
                finally
                {
                    try { PropVariantClear(ref pv); } catch { }
                    try { Marshal.FinalReleaseComObject(store); } catch { }
                }
            }
            catch
            {
            }
        }
    }

    internal static class Program
    {
        [DllImport("user32.dll", SetLastError = true)]
        private static extern bool SetProcessDpiAwarenessContext(IntPtr dpiFlag);

        [DllImport("shcore.dll", SetLastError = true)]
        private static extern int SetProcessDpiAwareness(int awareness);

        [DllImport("user32.dll", SetLastError = true)]
        private static extern bool SetProcessDPIAware();

        private static void EnablePerMonitorDpiAwareness()
        {
            try
            {
                // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
                if (SetProcessDpiAwarenessContext(new IntPtr(-4))) return;
            }
            catch { }
            try
            {
                // PROCESS_PER_MONITOR_DPI_AWARE = 2
                if (SetProcessDpiAwareness(2) == 0) return;
            }
            catch { }
            try
            {
                SetProcessDPIAware();
            }
            catch { }
        }

        [STAThread]
        private static void Main(string[] args)
        {
            try
            {
                // Enable TLS 1.2 (3072) on all Windows 10/11 .NET Framework 4.8 systems for WebView2 bootstrapper downloads
                ServicePointManager.SecurityProtocol |= (SecurityProtocolType)3072;
            }
            catch { }

            // 浏览器里点「打开花花工具箱」（huahua-toolbox://）：已在运行就把窗口带到最前，不再开第二个
            if (AppProtocol.IsProtocolLaunch(args) && AppProtocol.TrySignalRunningInstance())
            {
                return;
            }

            string installDataRoot = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
            if (string.IsNullOrWhiteSpace(installDataRoot))
                installDataRoot = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolboxV6");
            bool huahuaEditOnly = StudioShellForm.IsHuahuaEditStandaloneLaunch(args);
            bool huahuaAdminOnly = !huahuaEditOnly && StudioShellForm.IsHuahuaAdminStandaloneLaunch(args);

            string procAppId = huahuaEditOnly
                ? CodexEditHostController.StandaloneAppUserModelId
                : (huahuaAdminOnly ? "HuahuaToolboxV6.HuahuaAdmin" : "HuahuaToolboxV6.MainStudio");
            Win32AppUserModelId.TrySetProcessAppUserModelId(procAppId);
            EnablePerMonitorDpiAwareness();
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);
            if (!huahuaAdminOnly && !ComponentSetup.Ensure(installDataRoot.Trim())) return;

            if (huahuaEditOnly)
            {
                NativeAppsLauncher.LaunchHuahuaCut(null, AppDomain.CurrentDomain.BaseDirectory);
                return;
            }

            using (var shell = new StudioShellForm(args))
            {
                Application.Run(shell);
            }
        }
    }

    internal sealed class StudioShellForm : Form
    {
        private const string DefaultWindowTitle = "花花工具箱";
        private const string WebView2BootstrapperUrl = "https://go.microsoft.com/fwlink/p/?LinkId=2124703";
        private const uint FLASHW_STOP = 0;
        private const uint FLASHW_TRAY = 0x00000002;
        private const uint FLASHW_TIMERNOFG = 0x0000000C;
        private const int WM_NCLBUTTONDOWN = 0xA1;
        private const int HTCAPTION = 2;

        [StructLayout(LayoutKind.Sequential)]
        private struct FLASHWINFO
        {
            public uint cbSize;
            public IntPtr hwnd;
            public uint dwFlags;
            public uint uCount;
            public uint dwTimeout;
        }

        [DllImport("user32.dll")]
        private static extern bool FlashWindowEx(ref FLASHWINFO pwfi);

        [DllImport("user32.dll")]
        private static extern IntPtr GetForegroundWindow();

        [DllImport("user32.dll")]
        private static extern bool ReleaseCapture();

        [DllImport("user32.dll")]
        private static extern IntPtr SendMessage(IntPtr hWnd, int msg, IntPtr wParam, IntPtr lParam);

        [DllImport("dwmapi.dll", PreserveSig = true)]
        private static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);

        [DllImport("gdi32.dll")]
        private static extern IntPtr CreateRoundRectRgn(int nLeftRect, int nTopRect, int nRightRect, int nBottomRect, int nWidthEllipse, int nHeightEllipse);

        [DllImport("gdi32.dll")]
        private static extern bool DeleteObject(IntPtr hObject);

        [DllImport("user32.dll")]
        private static extern bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags);

        private const int DWMWA_USE_IMMERSIVE_DARK_MODE = 20;
        private const int DWMWA_WINDOW_CORNER_PREFERENCE = 33;
        private const int DWMWA_BORDER_COLOR = 34;
        private const int DWMWA_CAPTION_COLOR = 35;
        private const int DWMWA_TEXT_COLOR = 36;
        private const int DWMWCP_DEFAULT = 0;
        private const int DWMWCP_ROUND = 2;

        // ---- 自绘窗口外框（v8）：主工作台在窗口句柄创建前即预启用无边框圆角外框，避免中途切换 WS_CAPTION 导致 WebView2 白屏
        private const int WS_CAPTION = 0x00C00000;
        private const int WS_SYSMENU = 0x00080000;
        private const int WS_THICKFRAME = 0x00040000;
        private const int WS_MINIMIZEBOX = 0x00020000;
        private const uint SWP_NOSIZE = 0x0001;
        private const uint SWP_NOMOVE = 0x0002;
        private const uint SWP_NOZORDER = 0x0004;
        private const uint SWP_NOACTIVATE = 0x0010;
        private const uint SWP_FRAMECHANGED = 0x0020;
        private const int WM_NCHITTEST = 0x0084;
        private const int HTLEFT = 10;
        private const int HTRIGHT = 11;
        private const int HTTOP = 12;
        private const int HTTOPLEFT = 13;
        private const int HTTOPRIGHT = 14;
        private const int HTBOTTOM = 15;
        private const int HTBOTTOMLEFT = 16;
        private const int HTBOTTOMRIGHT = 17;
        private const int CustomChromeResizeGrip = 2;
        private bool customChromeActive;
        private bool darkAppearanceActive;

        internal bool IsDarkAppearance
        {
            get { return darkAppearanceActive; }
        }
        private bool webNavigationSucceeded;
        private bool webFirstPaintReady;

        private WebView2 webView;
        private Panel fallbackPanel;
        private NotifyIcon trayIcon;
        private readonly WarmBootSplashPanel bootSplash;
        private readonly string[] launchArgs;
        private readonly bool yingceOnlyMode;
        private readonly bool adminOnlyMode;
        private readonly string baseWindowTitle;
        private string currentWindowPreset = "medium";
        private string lastNormalWindowPreset = "medium";
        private bool applyingWindowPreset;
        private Process coreProcess;
        private StreamWriter coreStdin;
        private readonly object coreLogLock = new object();
        private int coreLogLinesWritten;
        private bool taskbarFlashing;
        private bool shellClosing;
        private string coreOrigin = "";
        private string activeTargetUrl = "";
        private string activeDataRoot = "";
        private string runtimeStateFilePath = "";
        private string resolvedNativeMachineId = "";
        private CoreWebView2Environment sharedWebViewEnv;
        private PetSpriteOverlay petOverlay;
        private StandaloneChildWebForm standaloneChatForm;
        private StandaloneChildWebForm standaloneAdminForm;
        private readonly Dictionary<string, StandaloneChildWebForm> detachedToolForms =
            new Dictionary<string, StandaloneChildWebForm>(StringComparer.OrdinalIgnoreCase);
        private ChatToastForm activeChatToast;
        private YingceHostController yingceHost;
        private Browser831HostController browser831Host;
        private string cached831Appearance = "";
        private string cached831Accent = "";
        private string cached831CssVarsJson = "";
        private TtsHostController ttsHost;
        private CodexEditHostController codexEditHost;
        private VsrHostController vsrHost;
        private MangaAssistantHostController mangaHost;
        private DramaDownloaderHostController dramaDownloaderHost;
        private ReviewNativePlayerHostController reviewPlayerHost;
        private NasRemoteHostController nasRemoteHost;
        private LeaveReminderHostController leaveReminderHost;
        private PetAgentHostController petAgentHost;

        public bool IsShellClosing
        {
            get { return shellClosing; }
        }

        internal string CoreOrigin
        {
            get { return coreOrigin; }
        }

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            string winAppId = adminOnlyMode
                ? "HuahuaToolboxV6.HuahuaAdmin"
                : (yingceOnlyMode ? "HuahuaToolboxV6.HuahuaYingce" : "HuahuaToolboxV6.MainStudio");
            Win32AppUserModelId.TrySetWindowAppUserModelId(Handle, winAppId);
        }

        private static void ObserveTask(Task task)
        {
            if (task == null) return;
            task.ContinueWith(
                delegate(Task t) { Exception ignored = t.Exception; if (ignored != null) { } },
                TaskContinuationOptions.OnlyOnFaulted);
        }

        protected override bool ProcessCmdKey(ref Message msg, Keys keyData)
        {
            // 花花剪辑当前处于专项开发中（敬请期待），暂不响应全局 Ctrl+Shift+E 唤起独立窗口
            if (keyData == (Keys.Control | Keys.Shift | Keys.A))
            {
                if (EnsurePetAgentHost().HandleShortcutKey(keyData))
                {
                    return true;
                }
            }
            if (reviewPlayerHost != null && reviewPlayerHost.HandleShortcutKey(keyData))
            {
                return true;
            }
            return base.ProcessCmdKey(ref msg, keyData);
        }

        private double GetEffectiveDpiScale()
        {
            double dpi = 96.0;
            try
            {
                if (DeviceDpi > 0)
                {
                    dpi = DeviceDpi;
                }
                else
                {
                    using (Graphics g = Graphics.FromHwnd(IntPtr.Zero))
                    {
                        if (g.DpiX > 0) dpi = g.DpiX;
                    }
                }
            }
            catch { }
            double scale = dpi / 96.0;
            if (scale < 0.75 || scale > 4.0) scale = 1.0;
            return scale;
        }

        public StudioShellForm(string[] args)
        {
            launchArgs = args != null ? args : new string[0];
            yingceOnlyMode = IsYingceStandaloneLaunch(launchArgs);
            adminOnlyMode = !yingceOnlyMode && IsHuahuaAdminStandaloneLaunch(launchArgs);
            baseWindowTitle = adminOnlyMode ? "花花后台" : (yingceOnlyMode ? "花花画布 · AI 漫剧与影视无限画布" : DefaultWindowTitle);
            Text = baseWindowTitle;

            // Default startup: golden-ratio Medium Studio Window (1220 x 770 logical px scaled by DPI,
            // clamped to 90% of Screen.PrimaryScreen.WorkingArea, FormWindowState.Normal, centered on screen).
            Rectangle primaryWa = Screen.PrimaryScreen != null
                ? Screen.PrimaryScreen.WorkingArea
                : Screen.FromPoint(Cursor.Position).WorkingArea;
            if (primaryWa.Width <= 0 || primaryWa.Height <= 0)
            {
                primaryWa = new Rectangle(0, 0, 1440, 900);
            }

            double dpiScale = GetEffectiveDpiScale();
            int maxInitW = Math.Max(800, (int)Math.Round(primaryWa.Width * 0.90));
            int maxInitH = Math.Max(540, (int)Math.Round(primaryWa.Height * 0.90));
            int initW = Math.Max(860, Math.Min((int)Math.Round(1220 * dpiScale), maxInitW));
            int initH = Math.Max(560, Math.Min((int)Math.Round(770 * dpiScale), maxInitH));
            int minW = Math.Min((int)Math.Round(940 * Math.Min(1.25, dpiScale)), initW);
            int minH = Math.Min((int)Math.Round(600 * Math.Min(1.25, dpiScale)), initH);
            int initX = primaryWa.Left + Math.Max(0, (primaryWa.Width - initW) / 2);
            int initY = primaryWa.Top + Math.Max(0, (primaryWa.Height - initH) / 2);

            StartPosition = FormStartPosition.Manual;
            MinimumSize = new Size(minW, minH);
            Bounds = new Rectangle(initX, initY, initW, initH);
            bool forceMax = HasSwitchArg(launchArgs, "--maximized");
            WindowState = forceMax ? FormWindowState.Maximized : FormWindowState.Normal;
            currentWindowPreset = forceMax ? "maximized" : "medium";
            lastNormalWindowPreset = "medium";
            customChromeActive = !adminOnlyMode && !yingceOnlyMode && string.IsNullOrWhiteSpace(ResolveToolArg(launchArgs));
            BackColor = WarmBootSplashPanel.WarmCream;
            HandleCreated += delegate
            {
                ApplyDwmWindowAppearance(darkAppearanceActive);
                if (customChromeActive) UpdateCustomChromeLayout();
            };
            try
            {
                Icon appIcon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
                if (appIcon != null) Icon = appIcon;
            }
            catch { }

            bootSplash = new WarmBootSplashPanel(AppDomain.CurrentDomain.BaseDirectory)
            {
                Dock = DockStyle.Fill,
                Stardust = customChromeActive,
                StatusText = adminOnlyMode
                    ? "正在唤醒花花后台…"
                    : (yingceOnlyMode ? "正在启动…" : "正在启动…")
            };
            Controls.Add(bootSplash);

            Activated += delegate
            {
                StopTaskbarFlash();
                if (Visible && WindowState != FormWindowState.Minimized && petAgentHost != null)
                {
                    petAgentHost.HidePopup();
                }
            };
            Move += delegate
            {
                if (customChromeActive && WindowState == FormWindowState.Normal) UpdateCustomChromeLayout();
            };
            Resize += delegate
            {
                if (customChromeActive) UpdateCustomChromeLayout();
                if (Visible && WindowState != FormWindowState.Minimized && petAgentHost != null)
                {
                    petAgentHost.HidePopup();
                }
                if (!applyingWindowPreset && !shellClosing && IsHandleCreated)
                {
                    if (WindowState == FormWindowState.Maximized &&
                        !string.Equals(currentWindowPreset, "maximized", StringComparison.OrdinalIgnoreCase))
                    {
                        currentWindowPreset = "maximized";
                        NotifyWindowPresetChanged("", null);
                    }
                    else if (WindowState == FormWindowState.Normal &&
                             string.Equals(currentWindowPreset, "maximized", StringComparison.OrdinalIgnoreCase))
                    {
                        currentWindowPreset = lastNormalWindowPreset;
                        NotifyWindowPresetChanged("", null);
                    }
                }
            };
            VisibleChanged += delegate
            {
                if (Visible && WindowState != FormWindowState.Minimized && petAgentHost != null)
                {
                    petAgentHost.HidePopup();
                }
            };
            Shown += async delegate
            {
                if (!yingceOnlyMode && !adminOnlyMode)
                {
                    EnsureLeaveReminderHost();
                    AppProtocol.RegisterForCurrentUser();
                    AppProtocol.StartActivationListener(this, BringMainWindowToFront);
                }
                // 主窗口一打开就铺满整屏播放星点开屏动画；网页进入工作台后会通知还原窗口。
                if (customChromeActive) SetImmersiveFullscreen(true);
                await BootLocalCoreAndWebViewAsync();
            };
            FormClosing += delegate
            {
                shellClosing = true;
                bootSplash.StopAnimation();
                CleanupRuntimeStateFile();
                DisposeTrayIcon();
                DismissChatToast();
                DisposeNativeHosts();
                DisposeChildWindows();
                DisposeDesktopPet();
                StopTaskbarFlash();
                StopCoreProcess();
            };
        }

        private async Task BootLocalCoreAndWebViewAsync()
        {
            try
            {
                string baseDir = AppDomain.CurrentDomain.BaseDirectory;
                string envDataDir = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
                string dataRoot = !string.IsNullOrWhiteSpace(envDataDir)
                    ? envDataDir.Trim()
                    : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolboxV6");
                Directory.CreateDirectory(dataRoot);
                activeDataRoot = dataRoot;

                string engineExe = ResolveCoreEnginePath(baseDir);
                string webDir = ResolveWebAssetsPath(baseDir);
                string cliMachineId = ResolveMachineIdArg(launchArgs);
                string machineArg = !string.IsNullOrWhiteSpace(cliMachineId)
                    ? string.Format(CultureInfo.InvariantCulture, " --machine-id \"{0}\"", cliMachineId.Trim())
                    : "";

                // Bind 127.0.0.1:0 in explicit local mode with --watch-stdin so core-engine auto-exits if shell closes or crashes
                var psi = new ProcessStartInfo(engineExe)
                {
                    Arguments = string.Format(
                        CultureInfo.InvariantCulture,
                        "--mode local --watch-stdin --addr 127.0.0.1:0 --data-dir \"{0}\" --web-dir \"{1}\"{2}",
                        Path.Combine(dataRoot, "data"),
                        webDir,
                        machineArg),
                    WorkingDirectory = baseDir,
                    UseShellExecute = false,
                    CreateNoWindow = true,
                    RedirectStandardInput = true,
                    RedirectStandardOutput = true,
                    RedirectStandardError = true,
                    StandardOutputEncoding = Encoding.UTF8,
                    StandardErrorEncoding = Encoding.UTF8
                };

                coreProcess = Process.Start(psi);
                if (coreProcess == null)
                    throw new InvalidOperationException("无法启动 core-engine 本机服务进程。");

                coreStdin = coreProcess.StandardInput;
                var errBuf = new StringBuilder();
                coreProcess.ErrorDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (!string.IsNullOrEmpty(e.Data))
                    {
                        lock (errBuf)
                        {
                            if (errBuf.Length < 4096)
                                errBuf.AppendLine(e.Data);
                        }
                        AppendCoreLogLine("STDERR", e.Data);
                    }
                };
                coreProcess.BeginErrorReadLine();

                // P1-08: Capture first handshake line via OutputDataReceived + BeginOutputReadLine
                // and continuously drain all subsequent stdout output so the Windows 4KB pipe never blocks.
                var handshakeTcs = new TaskCompletionSource<string>();
                coreProcess.OutputDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (e.Data == null)
                    {
                        handshakeTcs.TrySetResult(null);
                        return;
                    }
                    if (!handshakeTcs.Task.IsCompleted && !string.IsNullOrWhiteSpace(e.Data))
                    {
                        if (handshakeTcs.TrySetResult(e.Data))
                            return;
                    }
                    AppendCoreLogLine("STDOUT", e.Data);
                };
                coreProcess.BeginOutputReadLine();

                Task<string> lineTask = handshakeTcs.Task;
                Task finished = await Task.WhenAny(lineTask, Task.Delay(15000));
                if (finished != lineTask)
                    throw new TimeoutException("启动超时，请重新打开花花工具箱。");

                string handshakeLine = await lineTask;
                if (string.IsNullOrWhiteSpace(handshakeLine))
                {
                    string errText;
                    lock (errBuf)
                    {
                        errText = errBuf.ToString();
                    }
                    throw new InvalidOperationException("启动失败：" + errText);
                }

                Dictionary<string, object> hs = JsonHelper.ParseObject(handshakeLine);
                string origin = JsonHelper.GetString(hs, "origin", "");
                string nativeMachineId = JsonHelper.GetString(hs, "machineId", "");

                Uri uri;
                if (!Uri.TryCreate(origin, UriKind.Absolute, out uri) ||
                    !string.Equals(uri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                    !string.Equals(uri.Host, "127.0.0.1", StringComparison.OrdinalIgnoreCase) ||
                    uri.IsDefaultPort || uri.Port <= 0)
                {
                    throw new InvalidOperationException("启动失败（地址异常）：" + origin);
                }

                coreOrigin = ExtractNormalizedOrigin(uri);
                resolvedNativeMachineId = nativeMachineId;

                string targetUrl = adminOnlyMode
                    ? (uri.ToString().TrimEnd('/') + "/admin/")
                    : (uri.ToString().TrimEnd('/') + (yingceOnlyMode ? "/canvas/" : "/"));
                string remotePreset = ResolveRemoteUrlArg(launchArgs);
                if (string.IsNullOrWhiteSpace(remotePreset))
                {
                    remotePreset = Environment.GetEnvironmentVariable("HUAHUA_REMOTE_URL");
                }
                MediaSources.Initialize(coreOrigin,remotePreset);
                var queryParts = new List<string>();
                string hashFragment = "";
                if (!adminOnlyMode)
                {
                    if (yingceOnlyMode)
                    {
                        queryParts.Add("standaloneCanvas=1");
                        queryParts.Add("yingceOnly=1");
                    }
                    else
                    {
                        string explicitTool = ResolveToolArg(launchArgs);
                        if (!string.IsNullOrWhiteSpace(explicitTool))
                        {
                            queryParts.Add("tool=" + Uri.EscapeDataString(explicitTool.Trim()));
                            queryParts.Add("detached=1");
                        }
                    }
                }
                if (!string.IsNullOrWhiteSpace(remotePreset))
                {
                    queryParts.Add("remoteServer=" + Uri.EscapeDataString(remotePreset.Trim()));
                }
                queryParts.Add("_hhv=6.9.25");
                if (queryParts.Count > 0)
                {
                    targetUrl = targetUrl + "?" + string.Join("&", queryParts.ToArray());
                }
                if (!string.IsNullOrEmpty(hashFragment))
                {
                    targetUrl = targetUrl + hashFragment;
                }
                activeTargetUrl = targetUrl;

                string wv2Version = DetectWebView2RuntimeVersion(baseDir, launchArgs);
                WriteRuntimeStateFile(dataRoot, wv2Version);

                if (string.IsNullOrEmpty(wv2Version))
                {
                    ShowWebView2FallbackWizard(targetUrl, dataRoot, baseDir, null);
                    return;
                }

                await MountEmbeddedWebViewAsync(targetUrl, dataRoot, baseDir);
            }
            catch (Exception ex)
            {
                bootSplash.SetErrorState("启动遇到问题：" + ex.Message);
            }
        }

        private void WriteRuntimeStateFile(string dataRoot, string wv2Version)
        {
            try
            {
                runtimeStateFilePath = Path.Combine(dataRoot, "shell-runtime.json");
                var stateObj = new Dictionary<string, object>
                {
                    { "shellPid", Process.GetCurrentProcess().Id },
                    { "enginePid", coreProcess != null && !coreProcess.HasExited ? coreProcess.Id : 0 },
                    { "origin", coreOrigin },
                    { "targetUrl", activeTargetUrl },
                    { "machineId", resolvedNativeMachineId },
                    { "webview2Available", !string.IsNullOrEmpty(wv2Version) },
                    { "webview2Version", wv2Version ?? "" },
                    { "clrRuntimeVersion", Environment.Version.ToString() },
                    { "startedAtUtc", DateTime.UtcNow.ToString("o", CultureInfo.InvariantCulture) }
                };
                File.WriteAllText(runtimeStateFilePath, JsonHelper.Serialize(stateObj), new UTF8Encoding(false));
            }
            catch { }
        }

        private void CleanupRuntimeStateFile()
        {
            if (string.IsNullOrEmpty(runtimeStateFilePath)) return;
            try
            {
                if (File.Exists(runtimeStateFilePath))
                    File.Delete(runtimeStateFilePath);
            }
            catch { }
        }

        private static string DetectWebView2RuntimeVersion(string baseDir, string[] args)
        {
            if (HasSwitchArg(args, "--simulate-no-webview2") ||
                string.Equals(Environment.GetEnvironmentVariable("HUAHUA_SIMULATE_NO_WEBVIEW2"), "1", StringComparison.OrdinalIgnoreCase))
            {
                return "";
            }

            string[] loaderDirs = new[]
            {
                baseDir,
                Path.Combine(baseDir, "x64")
            };

            foreach (string dir in loaderDirs)
            {
                if (string.IsNullOrEmpty(dir) || !Directory.Exists(dir)) continue;
                try
                {
                    if (File.Exists(Path.Combine(dir, "WebView2Loader.dll")))
                    {
                        CoreWebView2Environment.SetLoaderDllFolderPath(dir);
                    }
                }
                catch { }

                try
                {
                    string ver = CoreWebView2Environment.GetAvailableBrowserVersionString(null);
                    if (!string.IsNullOrWhiteSpace(ver) && ver != "0.0.0.0")
                    {
                        return ver;
                    }
                }
                catch (WebView2RuntimeNotFoundException)
                {
                    return "";
                }
                catch { }
            }
            return "";
        }

        private void RevealEmbeddedWebViewIfReady()
        {
            if (IsDisposed || webView == null || webView.IsDisposed) return;
            if (!bootSplash.Visible) return;
            webView.Visible = true;
            bootSplash.StopAnimation();
            bootSplash.Visible = false;
            // The two-pixel resize margin belongs to the form. The theme message
            // can arrive while the splash is still covering the WebView.
            ApplyDwmWindowAppearance(darkAppearanceActive);
            webView.BringToFront();
        }

        private async Task MountEmbeddedWebViewAsync(string targetUrl, string dataRoot, string baseDir)
        {
            try
            {
                if (fallbackPanel != null)
                {
                    Controls.Remove(fallbackPanel);
                    fallbackPanel.Dispose();
                    fallbackPanel = null;
                }

                webNavigationSucceeded = false;
                webFirstPaintReady = false;

                if (webView == null)
                {
                    // Keep Visible = true behind bootSplash so Chromium's GPU compositor and requestAnimationFrame
                    // render the first React/WebGL frame in the background with zero white DefaultBackgroundColor flash!
                    webView = new WebView2
                    {
                        Dock = DockStyle.Fill,
                        Visible = true,
                        DefaultBackgroundColor = WarmBootSplashPanel.WarmCream
                    };
                    Controls.Add(webView);
                }

                bootSplash.Visible = true;
                bootSplash.BringToFront();
                bootSplash.StatusText = "正在载入花花创作工作台…";

                string profileDir = Path.Combine(dataRoot, "webview-profile");
                CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, profileDir, null);
                sharedWebViewEnv = env;
                await webView.EnsureCoreWebView2Async(env);
                await ConfigureWebViewBridgeAsync(webView.CoreWebView2);
                int navRetries = 0;
                webView.CoreWebView2.NavigationCompleted += delegate(object sender, CoreWebView2NavigationCompletedEventArgs e)
                {
                    if (IsDisposed) return;
                    if (e.IsSuccess)
                    {
                        webNavigationSucceeded = true;
                        if (webFirstPaintReady)
                        {
                            RevealEmbeddedWebViewIfReady();
                        }
                        else
                        {
                            var handoffTimer = new Timer { Interval = 520 };
                            handoffTimer.Tick += delegate
                            {
                                handoffTimer.Stop();
                                handoffTimer.Dispose();
                                RevealEmbeddedWebViewIfReady();
                            };
                            handoffTimer.Start();
                        }
                    }
                    else if (navRetries < 2)
                    {
                        navRetries++;
                        var retryTimer = new Timer { Interval = 450 };
                        retryTimer.Tick += delegate
                        {
                            retryTimer.Stop();
                            retryTimer.Dispose();
                            try
                            {
                                if (!IsDisposed && webView != null && webView.CoreWebView2 != null)
                                    webView.CoreWebView2.Navigate(targetUrl);
                            }
                            catch { }
                        };
                        retryTimer.Start();
                    }
                    else
                    {
                        bootSplash.SetErrorState("工作台页面载入失败（" + e.WebErrorStatus + "），请重新覆盖安装最新版安装包修复。");
                    }
                };
                webView.CoreWebView2.Navigate(targetUrl);
            }
            catch (Exception ex)
            {
                ShowWebView2FallbackWizard(targetUrl, dataRoot, baseDir, ex.Message);
            }
        }

        private void EnsureTrayGuardian(string targetUrl)
        {
            if (trayIcon != null) return;
            try
            {
                var menu = new ContextMenuStrip();
                menu.Items.Add("🌐 在系统浏览器中打开花花工具箱", null, delegate { OpenUrlInDefaultBrowser(targetUrl); });
                menu.Items.Add("🗔 显示主守护窗口", null, delegate
                {
                    if (!Visible) Show();
                    if (WindowState == FormWindowState.Minimized) WindowState = FormWindowState.Normal;
                    Activate();
                });
                menu.Items.Add(new ToolStripSeparator());
                menu.Items.Add("✕ 退出花花工具箱", null, delegate { Close(); });

                trayIcon = new NotifyIcon
                {
                    Text = "花花工具箱运行中",
                    Icon = Icon != null ? Icon : SystemIcons.Application,
                    ContextMenuStrip = menu,
                    Visible = true
                };
                trayIcon.DoubleClick += delegate
                {
                    if (!Visible) Show();
                    if (WindowState == FormWindowState.Minimized) WindowState = FormWindowState.Normal;
                    Activate();
                };
            }
            catch { }
        }

        private void DisposeTrayIcon()
        {
            var ti = trayIcon;
            trayIcon = null;
            if (ti != null)
            {
                try
                {
                    ti.Visible = false;
                    ti.Dispose();
                }
                catch { }
            }
        }

        private static string ExtractNormalizedOrigin(Uri u)
        {
            if (u == null || !u.IsAbsoluteUri) return "";
            string scheme = (u.Scheme ?? "").ToLowerInvariant();
            string host = (u.Host ?? "").ToLowerInvariant();
            string portPart = u.IsDefaultPort ? "" : (":" + u.Port.ToString(CultureInfo.InvariantCulture));
            return scheme + "://" + host + portPart;
        }

        private bool IsTrustedCoreOriginUrl(string rawUrl)
        {
            if (string.IsNullOrWhiteSpace(coreOrigin) || string.IsNullOrWhiteSpace(rawUrl))
                return false;
            Uri parsed;
            if (!Uri.TryCreate(rawUrl.Trim(), UriKind.Absolute, out parsed))
                return false;
            return string.Equals(ExtractNormalizedOrigin(parsed), coreOrigin, StringComparison.Ordinal);
        }

        private void OpenPlatformLogin(CoreWebView2 sourceCore, string platform, string requestId, string pageUrl, bool renew)
        {
            Action<bool, List<Dictionary<string, object>>, string, string> reply = delegate(bool ok, List<Dictionary<string, object>> cookies, string media, string reason)
            {
                var resp = new Dictionary<string, object>
                {
                    { "type", "platform_login_result" },
                    { "media", media },
                    { "reason", reason },
                    { "requestId", requestId ?? "" },
                    { "platform", platform ?? "" },
                    { "ok", ok },
                    { "cookies", cookies ?? new List<Dictionary<string, object>>() },
                };
                PostMessageToWebView(sourceCore, resp);
            };
            if (sharedWebViewEnv == null || !PlatformLoginForm.IsSupported(platform))
            {
                reply(false, null, "", "unavailable");
                return;
            }
            var form = new PlatformLoginForm(sharedWebViewEnv, platform, Icon, IsDarkAppearance, pageUrl, renew, reply);
            form.Show(this);
        }

        private static void OpenUrlInDefaultBrowser(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return;
            Uri safeUri;
            if (!Uri.TryCreate(url.Trim(), UriKind.Absolute, out safeUri)) return;
            if (!string.Equals(safeUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) &&
                !string.Equals(safeUri.Scheme, "https", StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            try
            {
                Process.Start(new ProcessStartInfo(safeUri.AbsoluteUri) { UseShellExecute = true });
            }
            catch { }
        }

        /// <summary>用本机 Chrome 打开链接；未安装 Chrome 时回退系统默认浏览器。只接受 http/https。</summary>
        private static void OpenUrlInChrome(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return;
            Uri safeUri;
            if (!Uri.TryCreate(url.Trim(), UriKind.Absolute, out safeUri)) return;
            if (!string.Equals(safeUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) &&
                !string.Equals(safeUri.Scheme, "https", StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            string[] roots =
            {
                Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles),
                Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86),
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
            };
            foreach (string root in roots)
            {
                if (string.IsNullOrEmpty(root)) continue;
                string exe = Path.Combine(root, "Google", "Chrome", "Application", "chrome.exe");
                if (!File.Exists(exe)) continue;
                try
                {
                    // AbsoluteUri 已转义空格与引号，可安全放进一对引号里
                    Process.Start(new ProcessStartInfo(exe, "\"" + safeUri.AbsoluteUri + "\"") { UseShellExecute = false });
                    return;
                }
                catch { }
            }
            OpenUrlInDefaultBrowser(safeUri.AbsoluteUri);
        }

        private void ShowWebView2FallbackWizard(string targetUrl, string dataRoot, string baseDir, string initDiagnostic)
        {
            if (IsDisposed) return;
            bootSplash.StopAnimation();
            bootSplash.Visible = false;
            ApplyDwmWindowAppearance(darkAppearanceActive);
            EnsureTrayGuardian(targetUrl);

            if (fallbackPanel != null)
            {
                Controls.Remove(fallbackPanel);
                fallbackPanel.Dispose();
                fallbackPanel = null;
            }

            fallbackPanel = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(236, 246, 238)
            };

            var card = new Panel
            {
                Size = new Size(780, 470),
                BackColor = Color.White,
                BorderStyle = BorderStyle.FixedSingle
            };

            EventHandler centerCard = delegate
            {
                if (fallbackPanel != null && !fallbackPanel.IsDisposed)
                {
                    card.Location = new Point(
                        Math.Max(20, (fallbackPanel.ClientSize.Width - card.Width) / 2),
                        Math.Max(20, (fallbackPanel.ClientSize.Height - card.Height) / 2));
                }
            };
            fallbackPanel.Resize += centerCard;

            var titleLbl = new Label
            {
                Text = "花花工具箱已启动",
                Font = new Font("Microsoft YaHei UI", 16f, FontStyle.Bold),
                ForeColor = Color.FromArgb(24, 108, 70),
                Location = new Point(36, 30),
                Size = new Size(708, 38)
            };

            string machineNote = !string.IsNullOrWhiteSpace(resolvedNativeMachineId)
                ? (" · 本机机器码：" + resolvedNativeMachineId)
                : "";
            var subLbl = new Label
            {
                Text = "本机服务地址：" + targetUrl + machineNote +
                       "\n\n检测到当前系统尚未安装微软 Edge WebView2 内嵌窗口组件（常见于部分精简版系统）。\n" +
                       "请选择打开方式：",
                Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Regular),
                ForeColor = Color.FromArgb(52, 74, 62),
                Location = new Point(36, 78),
                Size = new Size(708, 96)
            };

            var actionFeedbackLbl = new Label
            {
                Text = string.IsNullOrWhiteSpace(initDiagnostic)
                    ? "使用浏览器打开时请不要关闭本窗口。"
                    : ("💡 内嵌组件自检说明：" + initDiagnostic),
                Font = new Font("Microsoft YaHei UI", 9.2f, FontStyle.Regular),
                ForeColor = Color.FromArgb(30, 110, 74),
                Location = new Point(36, 356),
                Size = new Size(708, 52)
            };

            var openBrowserBtn = new Button
            {
                Text = "🌐 立即在系统默认浏览器中打开花花工具箱（无需等待安装，100% 全功能立即可用）",
                Font = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Bold),
                BackColor = Color.FromArgb(26, 126, 82),
                ForeColor = Color.White,
                FlatStyle = FlatStyle.Flat,
                Location = new Point(36, 190),
                Size = new Size(708, 58),
                Cursor = Cursors.Hand
            };
            openBrowserBtn.FlatAppearance.BorderSize = 0;
            openBrowserBtn.Click += delegate
            {
                OpenUrlInDefaultBrowser(targetUrl);
                actionFeedbackLbl.ForeColor = Color.FromArgb(22, 114, 72);
                actionFeedbackLbl.Text = "✓ 已在系统默认浏览器打开 " + targetUrl + " ！请保持本守护窗口运行（可最小化到任务栏/托盘）。";
            };

            var installWv2Btn = new Button
            {
                Text = "⬇ 一键自动下载并静默安装微软官方 WebView2 运行库（约 1.8MB 引导器，装完自动切回内嵌窗口）",
                Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Bold),
                BackColor = Color.FromArgb(240, 248, 243),
                ForeColor = Color.FromArgb(24, 96, 64),
                FlatStyle = FlatStyle.Flat,
                Location = new Point(36, 266),
                Size = new Size(708, 56),
                Cursor = Cursors.Hand
            };
            installWv2Btn.FlatAppearance.BorderColor = Color.FromArgb(148, 198, 170);
            installWv2Btn.FlatAppearance.BorderSize = 1;

            installWv2Btn.Click += async delegate
            {
                installWv2Btn.Enabled = false;
                openBrowserBtn.Enabled = true;
                string tempSetup = Path.Combine(Path.GetTempPath(), "MicrosoftEdgeWebview2Setup_" + Guid.NewGuid().ToString("N").Substring(0, 6) + ".exe");
                try
                {
                    actionFeedbackLbl.ForeColor = Color.FromArgb(36, 98, 168);
                    actionFeedbackLbl.Text = "⏳ 正在从微软官方镜像下载 WebView2 引导安装程序（约 1.8MB）…";

                    using (var wc = new WebClient())
                    {
                        wc.DownloadProgressChanged += delegate(object s, DownloadProgressChangedEventArgs pe)
                        {
                            if (!IsDisposed && !actionFeedbackLbl.IsDisposed)
                            {
                                actionFeedbackLbl.Text = string.Format(
                                    CultureInfo.InvariantCulture,
                                    "⏳ 正在下载微软官方 WebView2 引导器… {0}%",
                                    pe.ProgressPercentage);
                            }
                        };
                        await wc.DownloadFileTaskAsync(new Uri(WebView2BootstrapperUrl), tempSetup);
                    }

                    actionFeedbackLbl.Text = "⚙ 下载完成，正在静默安装微软 WebView2 运行库（通常耗时 15~45 秒，期间您仍可点击上方按钮先用浏览器）…";

                    int exitCode = await Task.Run(delegate
                    {
                        var pSilent = Process.Start(new ProcessStartInfo(tempSetup, "/silent /install")
                        {
                            UseShellExecute = true
                        });
                        if (pSilent != null)
                        {
                            pSilent.WaitForExit();
                            if (pSilent.ExitCode == 0) return 0;
                        }
                        var pInteractive = Process.Start(new ProcessStartInfo(tempSetup, "/install")
                        {
                            UseShellExecute = true
                        });
                        if (pInteractive != null)
                        {
                            pInteractive.WaitForExit();
                            return pInteractive.ExitCode;
                        }
                        return -1;
                    });

                    string newVer = DetectWebView2RuntimeVersion(baseDir, new string[0]);
                    if (!string.IsNullOrEmpty(newVer))
                    {
                        WriteRuntimeStateFile(dataRoot, newVer);
                        actionFeedbackLbl.ForeColor = Color.FromArgb(22, 114, 72);
                        actionFeedbackLbl.Text = "✅ WebView2 v" + newVer + " 安装成功！正在无缝切回内嵌工作台…";
                        await Task.Delay(300);
                        await MountEmbeddedWebViewAsync(targetUrl, dataRoot, baseDir);
                        return;
                    }

                    installWv2Btn.Enabled = true;
                    actionFeedbackLbl.ForeColor = Color.FromArgb(176, 84, 24);
                    actionFeedbackLbl.Text = string.Format(
                        CultureInfo.InvariantCulture,
                        "⚠ 安装程序已退出 (状态码 {0})，暂未检测到运行库生效。您可以直接点击上方绿色按钮在浏览器中 100% 正常使用！",
                        exitCode);
                }
                catch (Exception dlEx)
                {
                    installWv2Btn.Enabled = true;
                    actionFeedbackLbl.ForeColor = Color.FromArgb(180, 52, 46);
                    actionFeedbackLbl.Text = "⚠ 自动下载/安装遇到网络或权限限制：" + dlEx.Message + "。请直接点击上方绿色按钮在默认浏览器中使用！";
                }
                finally
                {
                    try { if (File.Exists(tempSetup)) File.Delete(tempSetup); } catch { }
                }
            };

            var copyUrlLink = new LinkLabel
            {
                Text = "📋 复制本机工作台网址到剪贴板",
                Font = new Font("Microsoft YaHei UI", 9f, FontStyle.Regular),
                Location = new Point(36, 420),
                AutoSize = true
            };
            copyUrlLink.LinkClicked += delegate
            {
                try
                {
                    Clipboard.SetText(targetUrl);
                    actionFeedbackLbl.Text = "✓ 已复制本机工作台地址：" + targetUrl;
                }
                catch { }
            };

            card.Controls.AddRange(new Control[]
            {
                titleLbl, subLbl, openBrowserBtn, installWv2Btn, actionFeedbackLbl, copyUrlLink
            });
            fallbackPanel.Controls.Add(card);
            Controls.Add(fallbackPanel);
            centerCard(this, EventArgs.Empty);
            fallbackPanel.BringToFront();
        }

        private void OnWebMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            if (IsDisposed || !IsHandleCreated) return;
            if (e == null || !IsTrustedCoreOriginUrl(e.Source)) return;
            try
            {
                Dictionary<string, object> root = JsonHelper.ParseObject(e.WebMessageAsJson);
                if (root == null) return;
                string msgType = JsonHelper.GetString(root, "type", "");
                if (string.IsNullOrWhiteSpace(msgType))
                {
                    msgType = JsonHelper.GetString(root, "action", "");
                }
                if (string.IsNullOrWhiteSpace(msgType)) return;

                switch (msgType)
                {
                    case "activate_main_window":
                        BringMainWindowToFront();
                        break;
                    case "chat_attention":
                    {
                        string badge = JsonHelper.GetString(root, "badge", "");
                        TriggerTaskbarFlashIfBackground(badge);
                        break;
                    }
                    case "chat_clear_attention":
                        StopTaskbarFlash();
                        DismissChatToast();
                        break;
                    case "chat_toast":
                    {
                        string title = JsonHelper.GetString(root, "title", "花花聊天新消息");
                        string preview = JsonHelper.GetString(root, "preview", "");
                        string channelId = JsonHelper.GetString(root, "channelId", "group:all");
                        string themeId = JsonHelper.GetString(root, "themeId", "green");
                        ShowNonActivatingChatToast(title, preview, channelId, themeId);
                        break;
                    }
                    case "open_standalone_chat":
                    {
                        string channelId = JsonHelper.GetString(root, "channelId", "group:all");
                        ObserveTask(OpenStandaloneChatAsync(channelId));
                        break;
                    }
                    case "open_detached_tool":
                    {
                        string toolId = JsonHelper.GetString(root, "toolId", "home");
                        string title = JsonHelper.GetString(root, "title", toolId);
                        string subQuery = JsonHelper.GetString(root, "subQuery", "");
                        ObserveTask(OpenDetachedToolAsync(toolId, title, subQuery));
                        break;
                    }
                    case "desktop_pet_update":
                    {
                        bool enabled = JsonHelper.GetBool(root, "enabled", false);
                        string character = JsonHelper.GetString(root, "character", "huahua-kitten");
                        string charName = JsonHelper.GetString(root, "characterName", "");
                        string action = JsonHelper.GetString(root, "action", "idle");
                        int sizePx = JsonHelper.GetInt(root, "sizePx", 205);
                        bool topMost = JsonHelper.GetBool(root, "topMost", true);
                        ApplyDesktopPetUpdate(enabled, character, charName, action, sizePx, topMost);
                        break;
                    }
                    case "desktop_pet_bubble":
                    {
                        string text = JsonHelper.GetString(root, "text", "");
                        string tone = JsonHelper.GetString(root, "tone", "info");
                        int durationMs = JsonHelper.GetInt(root, "durationMs", 5200);
                        if (petOverlay != null && !petOverlay.IsDisposed)
                        {
                            petOverlay.ShowSpeechBubble(text, tone, durationMs);
                        }
                        break;
                    }
                    case "open_pet_agent_popup":
                    {
                        ToggleOrOpenUnifiedPetAgent(true);
                        break;
                    }
                    case "toggle_pet_agent_popup":
                    {
                        ToggleOrOpenUnifiedPetAgent(false);
                        break;
                    }
                    case "hide_pet_agent_popup":
                        if (petAgentHost != null)
                        {
                            petAgentHost.HidePopup();
                        }
                        break;
                    case "start_pet_popup_drag":
                    {
                        IntPtr popupHwnd = petAgentHost != null ? petAgentHost.GetPopupHandle() : IntPtr.Zero;
                        if (popupHwnd != IntPtr.Zero)
                        {
                            ReleaseCapture();
                            SendMessage(popupHwnd, WM_NCLBUTTONDOWN, new IntPtr(HTCAPTION), IntPtr.Zero);
                        }
                        break;
                    }
                    case "restore_and_open_tool":
                    {
                        string toolId = JsonHelper.GetString(root, "toolId", "home");
                        object paramsObj = root.ContainsKey("params") ? root["params"] : null;
                        RestoreMainShellAndOpenTool(toolId, paramsObj);
                        break;
                    }
                    case "open_real_yingce":
                    case "yingceDock":
                    case "yingceOpen":
                    {
                        bool vis = !root.ContainsKey("visible") || JsonHelper.GetBool(root, "visible", true);
                        string mode = JsonHelper.GetString(root, "mode", string.Equals(msgType, "yingceOpen", StringComparison.OrdinalIgnoreCase) ? "window" : "dock");
                        string tok = JsonHelper.GetString(root, "token", "");
                        string uid = JsonHelper.GetString(root, "userId", "");
                        string tid = JsonHelper.GetString(root, "teamId", "");
                        Rectangle bounds = ParseOverlayBounds(root);
                        EnsureYingceHost().SyncSession(coreOrigin, tok, uid, tid);
                        if (!vis)
                        {
                            if (yingceHost != null) yingceHost.HideDock();
                            break;
                        }
                        ObserveTask(HandleOpenRealYingceAsync(mode, bounds));
                        break;
                    }
                    case "sync_yingce_session":
                    {
                        string tok = JsonHelper.GetString(root, "token", "");
                        string uid = JsonHelper.GetString(root, "userId", "");
                        string tid = JsonHelper.GetString(root, "teamId", "");
                        if (yingceHost != null)
                        {
                            yingceHost.SyncSession(coreOrigin, tok, uid, tid);
                        }
                        break;
                    }
                    case "update_overlay_bounds":
                    {
                        string target = JsonHelper.GetString(root, "target", "");
                        Rectangle bounds = ParseOverlayBounds(root);
                        HandleUpdateOverlayBounds(target, bounds);
                        break;
                    }
                    case "hide_embedded_overlays":
                    {
                        string target = JsonHelper.GetString(root, "target", "all");
                        HandleHideEmbeddedOverlays(target);
                        break;
                    }
                    case "open_831_browser":
                    case "browser831Dock":
                    case "browser831Open":
                    {
                        bool vis = !root.ContainsKey("visible") || JsonHelper.GetBool(root, "visible", true);
                        if (!vis)
                        {
                            if (browser831Host != null) browser831Host.HideDock();
                            break;
                        }
                        string mode = JsonHelper.GetString(root, "mode", string.Equals(msgType, "browser831Open", StringComparison.OrdinalIgnoreCase) ? "window" : "dock");
                        string url = JsonHelper.GetString(root, "url", Browser831WorkspacePanel.Default831Url);
                        Rectangle bounds = ParseOverlayBounds(root);
                        ObserveTask(HandleOpen831BrowserAsync(mode, url, bounds));
                        break;
                    }
                    case "831_theme_sync":
                    {
                        string appearance = JsonHelper.GetString(root, "appearance", JsonHelper.GetString(root, "theme", "light"));
                        string accent = JsonHelper.GetString(root, "accent", "");
                        string cssVarsJson = "";
                        Dictionary<string, object> cssVarsObj = JsonHelper.GetObject(root, "cssVars");
                        if (cssVarsObj != null)
                        {
                            cssVarsJson = JsonHelper.Serialize(cssVarsObj);
                        }
                        else
                        {
                            cssVarsJson = JsonHelper.GetString(root, "cssVarsJson", JsonHelper.GetString(root, "cssVars", ""));
                        }
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            cached831Appearance = appearance;
                            cached831Accent = accent;
                            cached831CssVarsJson = cssVarsJson;
                            if (browser831Host != null)
                            {
                                browser831Host.ApplyTheme(appearance, accent, cssVarsJson);
                            }
                        }));
                        break;
                    }
                    case "831_toggle_toolbox":
                    {
                        bool? explicitOpen = null;
                        if (root.ContainsKey("open"))
                        {
                            explicitOpen = JsonHelper.GetBool(root, "open", false);
                        }
                        else if (root.ContainsKey("visible"))
                        {
                            explicitOpen = JsonHelper.GetBool(root, "visible", false);
                        }
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            bool isOpen = EnsureBrowser831Host().ToggleToolbox(explicitOpen);
                            var ev = new Dictionary<string, object>();
                            ev["type"] = "831_toolbox_state";
                            ev["open"] = isOpen;
                            PostMessageToMainWebView(ev);
                        }));
                        break;
                    }
                    case "open_script_viewer":
                    case "open_script_viewer_floating":
                    {
                        string feishuUrl = JsonHelper.GetString(root, "feishuUrl", JsonHelper.GetString(root, "url", ""));
                        int episodeNumber = JsonHelper.GetInt(root, "episodeNumber", JsonHelper.GetInt(root, "episode", 1));
                        string chapterTitle = JsonHelper.GetString(root, "chapterTitle", JsonHelper.GetString(root, "title", ""));
                        string chapterContent = JsonHelper.GetString(root, "chapterContent", JsonHelper.GetString(root, "content", ""));
                        BeginInvoke(new Action(delegate
                        {
                            if (!IsDisposed)
                            {
                                ScriptViewerHostManager.OpenOrActivate(feishuUrl, episodeNumber, chapterTitle, chapterContent);
                            }
                        }));
                        break;
                    }
                    case "open_tts_webview":
                    case "open_tts_engine":
                    {
                        string engine = JsonHelper.GetString(root, "engine", "tts1");
                        string mode = JsonHelper.GetString(root, "mode", "dock");
                        string url = JsonHelper.GetString(root, "url", "");
                        Rectangle bounds = ParseOverlayBounds(root);
                        ObserveTask(HandleOpenTtsWebviewAsync(engine, mode, url, bounds));
                        break;
                    }
                    case "reload_tts_webview":
                    {
                        if (ttsHost != null)
                        {
                            ttsHost.ReloadActive();
                        }
                        break;
                    }
                    case "open_codex_edit":
                    case "codexEditDock":
                    case "codexEditOpen":
                    case "open_huahua_edit":
                    case "huahuaEditOpen":
                    case "huahua-edit":
                    case "codex-edit":
                    {
                        bool vis = !root.ContainsKey("visible") || JsonHelper.GetBool(root, "visible", true);
                        if (!vis)
                        {
                            if (codexEditHost != null)
                            {
                                codexEditHost.HideDock();
                                if (JsonHelper.GetBool(root, "closeWindow", false))
                                {
                                    codexEditHost.HideStandaloneWindow();
                                }
                            }
                            break;
                        }
                        BeginInvoke(new Action(delegate { PostNativeAppLaunch("huahua-cut", NativeAppsLauncher.LaunchHuahuaCut(this, AppDomain.CurrentDomain.BaseDirectory)); }));
                        break;
                    }
                    case "float_codex_edit":
                    case "open_codex_floating":
                    case "float_huahua_edit":
                    case "huahuaEditFloat":
                    {
                        BeginInvoke(new Action(delegate { PostNativeAppLaunch("huahua-cut", NativeAppsLauncher.LaunchHuahuaCut(this, AppDomain.CurrentDomain.BaseDirectory)); }));
                        break;
                    }
                    case "open_weftcut":
                    case "open_huahua_weftcut":
                    {
                        BeginInvoke(new Action(delegate { PostNativeAppLaunch("huahua-cut", NativeAppsLauncher.LaunchHuahuaCut(this, AppDomain.CurrentDomain.BaseDirectory)); }));
                        break;
                    }
                    case "open_vsr_host":
                    {
                        string mode = JsonHelper.GetString(root, "mode", "dock");
                        bool restartVsr = JsonHelper.GetBool(root, "restart", false);
                        Rectangle bounds = ParseOverlayBounds(root);
                        BeginInvoke(new Action(delegate { ObserveTask(HandleOpenVsrHostAsync(mode, bounds, restartVsr)); }));
                        break;
                    }
                    case "open_manga_assistant":
                    {
                        string mode = JsonHelper.GetString(root, "mode", "dock");
                        string site = JsonHelper.GetString(root, "site", "豆包");
                        string prompt = JsonHelper.GetString(root, "prompt", "");
                        Rectangle bounds = ParseOverlayBounds(root);
                        BeginInvoke(new Action(delegate { ObserveTask(HandleOpenMangaAssistantAsync(mode, site, prompt, bounds)); }));
                        break;
                    }
                    case "queue_manga_prompt":
                    {
                        string site = JsonHelper.GetString(root, "site", "");
                        string prompt = JsonHelper.GetString(root, "prompt", "");
                        BeginInvoke(new Action(delegate
                        {
                            if (!IsDisposed) EnsureMangaHost().QueuePrompt(site, prompt);
                        }));
                        break;
                    }
                    case "open_manga_credentials":
                    {
                        string site = JsonHelper.GetString(root, "site", "豆包");
                        EnsureMangaHost().OpenCredentialDialog(site);
                        break;
                    }
                    case "open_review_player":
                    case "review_player_load_folder":
                    case "review_player_seek":
                    case "review_player_capture":
                    case "review_player_dock_jianying":
                    case "hide_review_player":
                    {
                        string reviewAct = msgType;
                        Dictionary<string, object> reviewPayload = root;
                        Rectangle reviewBounds = ParseOverlayBounds(root);
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            if (string.Equals(reviewAct, "open_review_player", StringComparison.OrdinalIgnoreCase))
                            {
                                string rMode = JsonHelper.GetString(reviewPayload, "mode", "window");
                                if (string.Equals(rMode, "dock", StringComparison.OrdinalIgnoreCase))
                                {
                                    HideOtherDockHosts("review");
                                }
                            }
                            EnsureReviewPlayerHost().HandleMessage(reviewAct, reviewPayload, reviewBounds);
                        }));
                        break;
                    }
                    case "open_nas_remote":
                    case "probe_nas_dual_active":
                    {
                        string nasAct = msgType;
                        Dictionary<string, object> nasPayload = root;
                        BeginInvoke(new Action(delegate
                        {
                            if (!IsDisposed) EnsureNasRemoteHost().HandleMessage(nasAct, nasPayload);
                        }));
                        break;
                    }
                    case "leave_reminder_sync":
                    case "leave_reminder_preview":
                    case "leave_reminder_snooze":
                    case "leave_reminder_cancel_shutdown":
                    case "leave_reminder_lock_screen":
                    {
                        string leaveAct = msgType;
                        Dictionary<string, object> leavePayload = root;
                        BeginInvoke(new Action(delegate
                        {
                            if (!IsDisposed) EnsureLeaveReminderHost().HandleMessage(leaveAct, leavePayload);
                        }));
                        break;
                    }
                    case "open_arcade_window":
                    {
                        string entry = JsonHelper.GetString(root, "entry", "index.html");
                        string userName = JsonHelper.GetString(root, "userName", Environment.UserName);
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            NativeLaunchResult res = ArcadeHostManager.OpenArcadeLobby(
                                this,
                                userName,
                                AppDomain.CurrentDomain.BaseDirectory,
                                Icon,
                                entry,
                                delegate(string game, int score)
                                {
                                    var scoreEv = new Dictionary<string, object>();
                                    scoreEv["type"] = "arcade_score_recorded";
                                    scoreEv["game"] = game ?? "";
                                    scoreEv["score"] = score;
                                    PostMessageToMainWebView(scoreEv);
                                });
                            PostNativeAppLaunch("arcade", res);
                        }));
                        break;
                    }
                    case "open_fc_window":
                    {
                        bool twoPlayers = JsonHelper.GetBool(root, "twoPlayers", false);
                        string fcMode = JsonHelper.GetString(root, "mode", "");
                        if (string.Equals(fcMode, "2", StringComparison.OrdinalIgnoreCase))
                        {
                            twoPlayers = true;
                        }
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            NativeLaunchResult res = ArcadeHostManager.OpenFcWindow(
                                this,
                                twoPlayers,
                                AppDomain.CurrentDomain.BaseDirectory,
                                Icon);
                            PostNativeAppLaunch("fc", res);
                        }));
                        break;
                    }
                    case "open_republic_window":
                    {
                        string userName = JsonHelper.GetString(root, "userName", Environment.UserName);
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            NativeLaunchResult res = ArcadeHostManager.OpenRepublicWindow(
                                this,
                                userName,
                                AppDomain.CurrentDomain.BaseDirectory,
                                Icon);
                            PostNativeAppLaunch("republic", res);
                        }));
                        break;
                    }
                    case "boss_key_hide_arcade":
                    {
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            ArcadeHostManager.BossKeyHideAll();
                            if (petOverlay != null && !petOverlay.IsDisposed)
                            {
                                petOverlay.HideForBossKey();
                            }
                        }));
                        break;
                    }
                    case "boss_key_restore_arcade":
                    {
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            ArcadeHostManager.BossKeyRestoreAll();
                            if (petOverlay != null && !petOverlay.IsDisposed)
                            {
                                petOverlay.RestoreFromBossKey();
                            }
                        }));
                        break;
                    }
                    case "boss_key_toggle":
                    {
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            bool hidden = ArcadeHostManager.ToggleBossKey();
                            if (petOverlay != null && !petOverlay.IsDisposed)
                            {
                                if (hidden) petOverlay.HideForBossKey();
                                else petOverlay.RestoreFromBossKey();
                            }
                        }));
                        break;
                    }
                    case "open_huahua_cut":
                    {
                        // 花花剪辑没有自己的登录界面：把工具箱当前登录的账号交给它（读完即删）
                        NativeAppsLauncher.WriteHuahuaCutSession(
                            JsonHelper.GetString(root, "mode", ""),
                            JsonHelper.GetString(root, "apiBase", ""),
                            JsonHelper.GetString(root, "token", ""),
                            JsonHelper.GetString(root, "username", ""),
                            JsonHelper.GetString(root, "displayName", ""));
                        BeginInvoke(new Action(delegate
                        {
                            NativeLaunchResult cutRes = NativeAppsLauncher.LaunchHuahuaCut(this, AppDomain.CurrentDomain.BaseDirectory);
                            PostNativeAppLaunch("huahua-cut", cutRes);
                        }));
                        break;
                    }

                    case "open_huahua_film":
                    {
                        BeginInvoke(new Action(delegate { HandleOpenHuahuaFilm(); }));
                        break;
                    }
                    case "restore_huahua_film":
                    {
                        BeginInvoke(new Action(delegate { HandleRestoreHuahuaFilm(); }));
                        break;
                    }
                    case "open_lx_music":
                    case "lxMusicOpen":
                    case "openLxMusic":
                    {
                        string query = JsonHelper.GetString(root, "query", JsonHelper.GetString(root, "keyword", JsonHelper.GetString(root, "search", "")));
                        string title = JsonHelper.GetString(root, "title", JsonHelper.GetString(root, "name", ""));
                        string artist = JsonHelper.GetString(root, "artist", JsonHelper.GetString(root, "singer", ""));
                        bool autoPlay = !root.ContainsKey("play") || JsonHelper.GetBool(root, "play", true);
                        bool foreground = JsonHelper.GetBool(root, "foreground", false);
                        BeginInvoke(new Action(delegate { HandleOpenLxMusic(query, title, artist, autoPlay, foreground); }));
                        break;
                    }
                    case "lx_music_control":
                    {
                        string lxAction = JsonHelper.GetString(root, "action", "togglePlay");
                        BeginInvoke(new Action(delegate
                        {
                            bool okCtl = NativeAppsLauncher.ControlLxMusic(AppDomain.CurrentDomain.BaseDirectory, lxAction);
                            var ack = new Dictionary<string, object>();
                            ack["type"] = "lx_music_control_result";
                            ack["action"] = lxAction;
                            ack["ok"] = okCtl;
                            PostMessageToMainWebView(ack);
                        }));
                        break;
                    }
                    case "open_lx_music_sources":
                    {
                        BeginInvoke(new Action(delegate { HandleOpenLxMusicSources(); }));
                        break;
                    }
                    case "pick_runtime_folder":
                    {
                        string component = JsonHelper.GetString(root, "component", "");
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate { HandlePickRuntimeFolder(sourceCore, component, requestId); }));
                        break;
                    }
                    case "pick_folder":
                    case "pick_folders":
                    case "pick_file":
                    case "pick_files":
                    case "save_file":
                    case "open_in_explorer":
                    {
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        string title = JsonHelper.GetString(root, "title", "");
                        string initialDir = JsonHelper.GetString(root, "initialDir", "");
                        string defaultFileName = JsonHelper.GetString(root, "defaultFileName", "");
                        string targetPath = JsonHelper.GetString(root, "path", "");
                        bool selectFile = JsonHelper.GetBool(root, "selectFile", true);
                        List<NativeFileFilter> filters = NativeFileDialogs.ParseFiltersFromJson(root, "filters");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        string dialogKind = msgType;
                        // Deadlock rule: ALWAYS exit WebView2 callback stack via BeginInvoke before ShowDialog().
                        BeginInvoke(new Action(delegate
                        {
                            HandleNativeFileDialog(
                                sourceCore,
                                dialogKind,
                                requestId,
                                title,
                                initialDir,
                                defaultFileName,
                                targetPath,
                                selectFile,
                                filters);
                        }));
                        break;
                    }
                    case "apply_self_update":
                    {
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        string installerPath = JsonHelper.GetString(root, "installerPath", "");
                        string expectedSha256 = JsonHelper.GetString(root, "expectedSha256", "");
                        bool showMiniUi = JsonHelper.GetBool(root, "showMiniUi", true);
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate
                        {
                            if (IsDisposed) return;
                            SelfUpdaterHost.ApplyDownloadedUpdate(
                                this,
                                installerPath,
                                expectedSha256,
                                showMiniUi,
                                delegate
                                {
                                    shellClosing = true;
                                    try { CleanupRuntimeStateFile(); } catch { }
                                    try { DisposeTrayIcon(); } catch { }
                                    try { DismissChatToast(); } catch { }
                                    try { DisposeNativeHosts(); } catch { }
                                    try { DisposeChildWindows(); } catch { }
                                    try { DisposeDesktopPet(); } catch { }
                                    try
                                    {
                                        var wv = webView;
                                        webView = null;
                                        if (wv != null && !wv.IsDisposed)
                                        {
                                            Controls.Remove(wv);
                                            wv.Dispose();
                                        }
                                    }
                                    catch { }
                                    try { StopCoreProcess(); } catch { }
                                },
                                delegate(bool ok, string msg)
                                {
                                    var resp = new Dictionary<string, object>();
                                    resp["type"] = "self_update_result";
                                    if (!string.IsNullOrEmpty(requestId)) resp["requestId"] = requestId;
                                    resp["ok"] = ok;
                                    resp["message"] = ok ? (msg ?? "") : "";
                                    resp["error"] = ok ? "" : (msg ?? "自动更新启动失败");
                                    PostMessageToWebView(sourceCore, resp);
                                });
                        }));
                        break;
                    }
                    case "open_tiktok_downloader_dock":
                    case "tiktokDownloaderDock":
                    {
                        string mode = JsonHelper.GetString(root, "mode", "dock");
                        string customPath = JsonHelper.GetString(root, "path", JsonHelper.GetString(root, "customExePath", ""));
                        Rectangle bounds = ParseOverlayBounds(root);
                        BeginInvoke(new Action(delegate
                        {
                            ObserveTask(HandleOpenTiktokDownloaderDockAsync(mode, bounds, customPath));
                        }));
                        break;
                    }
                    case "tiktokDownloaderOpen":
                    case "openTiktokDownloader":
                    case "open_tiktok_downloader":
                    {
                        string customPath = JsonHelper.GetString(root, "path", JsonHelper.GetString(root, "customExePath", ""));
                        bool pickIfMissing = !root.ContainsKey("pickIfMissing") || JsonHelper.GetBool(root, "pickIfMissing", true);
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate
                        {
                            HandleOpenTiktokDownloader(sourceCore, customPath, pickIfMissing, requestId);
                        }));
                        break;
                    }
                    case "tiktokDownloaderPick":
                    case "pickTiktokDownloader":
                    case "pick_tiktok_downloader":
                    {
                        bool launchAfterPick = !root.ContainsKey("launch") || JsonHelper.GetBool(root, "launch", true);
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate
                        {
                            HandlePickTiktokDownloader(sourceCore, launchAfterPick, requestId);
                        }));
                        break;
                    }
                    case "huahuaAdminOpen":
                    case "openHuahuaAdmin":
                    case "open_huahua_admin":
                    {
                        string adminUrl = JsonHelper.GetString(root, "url", "");
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate
                        {
                            ObserveTask(HandleOpenHuahuaAdminAsync(sourceCore, adminUrl, requestId));
                        }));
                        break;
                    }
                    case "huahua_first_paint_ready":
                        BeginInvoke(new Action(delegate
                        {
                            webFirstPaintReady = true;
                            if (webNavigationSucceeded)
                            {
                                RevealEmbeddedWebViewIfReady();
                            }
                        }));
                        break;
                    case "appearance_changed":
                    {
                        string appMode = JsonHelper.GetString(root, "appearance", "light");
                        bool isDark = string.Equals(appMode, "dark", StringComparison.OrdinalIgnoreCase);
                        BeginInvoke(new Action(delegate
                        {
                            ApplyDwmWindowAppearance(isDark);
                            if (dramaDownloaderHost != null) dramaDownloaderHost.ApplySkin(isDark);
                            foreach (Form openForm in Application.OpenForms)
                            {
                                StandaloneChildWebForm childForm = openForm as StandaloneChildWebForm;
                                if (childForm != null) childForm.ApplyCaptionAppearance(isDark);
                            }
                        }));
                        break;
                    }
                    case "window_use_custom_chrome":
                        BeginInvoke(new Action(delegate { SetCustomWindowChrome(true); }));
                        break;
                    case "window_use_native_chrome":
                        BeginInvoke(new Action(delegate { SetCustomWindowChrome(false); }));
                        break;
                    case "window_minimize":
                        BeginInvoke(new Action(delegate { if (!IsDisposed) WindowState = FormWindowState.Minimized; }));
                        break;
                    case "window_toggle_maximize":
                        BeginInvoke(new Action(ToggleCustomChromeMaximize));
                        break;
                    case "window_close":
                        BeginInvoke(new Action(delegate { if (!IsDisposed) Close(); }));
                        break;
                    case "window_immersive":
                    {
                        bool on = JsonHelper.GetBool(root, "on", true);
                        BeginInvoke(new Action(delegate { SetImmersiveFullscreen(on); }));
                        break;
                    }
                    case "window_drag":
                        BeginCustomChromeDrag();
                        break;
                    case "setWindowPreset":
                    case "set_window_preset":
                    {
                        string preset = JsonHelper.GetString(root, "preset", "medium");
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate
                        {
                            ApplyWindowPreset(preset, requestId, sourceCore);
                        }));
                        break;
                    }
                    case "cycleWindowPreset":
                    case "cycle_window_preset":
                    {
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate
                        {
                            CycleWindowPreset(requestId, sourceCore);
                        }));
                        break;
                    }
                    case "getWindowPreset":
                    case "get_window_preset":
                    {
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        BeginInvoke(new Action(delegate
                        {
                            NotifyWindowPresetChanged(requestId, sourceCore);
                        }));
                        break;
                    }
                    case "get_native_capabilities":
                    {
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        PushNativeCapabilities(requestId, sourceCore);
                        break;
                    }
                    case "open_platform_login":
                    {
                        string platform = JsonHelper.GetString(root, "platform", "");
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        string pageUrl = JsonHelper.GetString(root, "pageUrl", "");
                        bool renew = JsonHelper.GetBool(root, "renew", false);
                        BeginInvoke(new Action(delegate { OpenPlatformLogin(sourceCore, platform, requestId, pageUrl, renew); }));
                        break;
                    }
                    case "open_external_url":
                    {
                        string extUrl = JsonHelper.GetString(root, "url", "");
                        if (extUrl.StartsWith("https://", StringComparison.OrdinalIgnoreCase) ||
                            extUrl.StartsWith("http://", StringComparison.OrdinalIgnoreCase))
                        {
                            OpenUrlInDefaultBrowser(extUrl);
                        }
                        break;
                    }
                    case "open_in_chrome":
                    {
                        OpenUrlInChrome(JsonHelper.GetString(root, "url", ""));
                        break;
                    }
                    case "hh_login_store_load":
                    {
                        string requestId = JsonHelper.GetString(root, "requestId", "");
                        CoreWebView2 sourceCore = sender as CoreWebView2;
                        Dictionary<string, object> saved = HuahuaLoginStore.Load();
                        saved["type"] = "hh_login_store";
                        saved["requestId"] = requestId;
                        PostMessageToWebView(sourceCore, saved);
                        break;
                    }
                    case "hh_login_store_save":
                    {
                        HuahuaLoginStore.Save(
                            JsonHelper.GetString(root, "account", ""),
                            JsonHelper.GetString(root, "password", ""),
                            JsonHelper.GetBool(root, "rememberPassword", false));
                        break;
                    }
                }
            }
            catch
            {
                // Ignore malformed client postMessage payloads safely
            }
        }

        private YingceHostController EnsureYingceHost()
        {
            if (yingceHost == null)
            {
                yingceHost = new YingceHostController(
                    this,
                    AppDomain.CurrentDomain.BaseDirectory,
                    delegate(string linkedPath)
                    {
                        var pickedMsg = new Dictionary<string, object>();
                        pickedMsg["type"] = "runtime_folder_picked";
                        pickedMsg["component"] = "yingce";
                        pickedMsg["ok"] = true;
                        pickedMsg["cancelled"] = false;
                        pickedMsg["path"] = linkedPath ?? "";
                        PostMessageToMainWebView(pickedMsg);
                        PushNativeCapabilities("", null);
                    },
                    delegate(string mode, bool visible)
                    {
                        string yingcePath = RuntimeLinksStore.ResolveYingceDir(AppDomain.CurrentDomain.BaseDirectory);
                        var state = new Dictionary<string, object>();
                        state["type"] = "native_overlay_state";
                        state["target"] = "yingce";
                        state["mode"] = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase) ? "window" : "dock";
                        state["visible"] = visible;
                        state["detected"] = !string.IsNullOrEmpty(yingcePath);
                        state["path"] = yingcePath;
                        PostMessageToMainWebView(state);
                    });
                yingceHost.SyncSession(coreOrigin, "", "", "");
            }
            return yingceHost;
        }

        private Browser831HostController EnsureBrowser831Host()
        {
            if (browser831Host == null)
            {
                browser831Host = new Browser831HostController(this, AppDomain.CurrentDomain.BaseDirectory);
                browser831Host.CoreOrigin = coreOrigin;
                browser831Host.OnSessionSynced += delegate(Session831SyncInfo info)
                {
                    if (info == null) return;
                    var syncMsg = new Dictionary<string, object>();
                    syncMsg["type"] = "831_session_synced";
                    syncMsg["baseUrl"] = info.BaseUrl ?? "";
                    syncMsg["hasSession"] = info.HasSession;
                    syncMsg["hasToken"] = !string.IsNullOrEmpty(info.Token);
                    syncMsg["currentCreationId"] = info.CurrentCreationId ?? "";
                    syncMsg["syncedAtUtc"] = info.SyncedAtUtc.ToString("o", CultureInfo.InvariantCulture);
                    PostMessageToMainWebView(syncMsg);
                };
                if (!string.IsNullOrEmpty(cached831Appearance) || !string.IsNullOrEmpty(cached831Accent) || !string.IsNullOrEmpty(cached831CssVarsJson))
                {
                    browser831Host.ApplyTheme(cached831Appearance, cached831Accent, cached831CssVarsJson);
                }
            }
            else if (!string.IsNullOrEmpty(coreOrigin) && !string.Equals(browser831Host.CoreOrigin, coreOrigin, StringComparison.Ordinal))
            {
                browser831Host.CoreOrigin = coreOrigin;
            }
            return browser831Host;
        }

        private TtsHostController EnsureTtsHost()
        {
            if (ttsHost == null)
            {
                ttsHost = new TtsHostController(
                    this,
                    AppDomain.CurrentDomain.BaseDirectory,
                    delegate(string engine, string mode, bool visible)
                    {
                        var state = new Dictionary<string, object>();
                        state["type"] = "native_overlay_state";
                        state["target"] = "tts";
                        state["engine"] = string.Equals(engine, "tts2", StringComparison.OrdinalIgnoreCase) ? "tts2" : "tts1";
                        state["mode"] = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase) ? "window" : "dock";
                        state["visible"] = visible;
                        PostMessageToMainWebView(state);
                    });
            }
            if (!string.IsNullOrEmpty(coreOrigin))
            {
                ttsHost.CoreOrigin = coreOrigin;
            }
            return ttsHost;
        }

        private CodexEditHostController EnsureCodexEditHost()
        {
            if (codexEditHost == null)
            {
                codexEditHost = new CodexEditHostController(this, AppDomain.CurrentDomain.BaseDirectory);
                codexEditHost.OnStateChanged += delegate(string mode, bool visible)
                {
                    var state = new Dictionary<string, object>();
                    state["type"] = "native_overlay_state";
                    state["target"] = "codex";
                    state["mode"] = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase) ? "window" : "dock";
                    state["visible"] = visible;
                    state["detected"] = codexEditHost != null && codexEditHost.IsEngineAvailable;
                    state["path"] = codexEditHost != null ? (codexEditHost.DetectedEnginePath ?? "") : "";
                    PostMessageToMainWebView(state);
                };
            }
            return codexEditHost;
        }

        private VsrHostController EnsureVsrHost()
        {
            if (vsrHost == null)
            {
                vsrHost = new VsrHostController(
                    this,
                    AppDomain.CurrentDomain.BaseDirectory,
                    delegate(string mode, bool visible, bool detected, string exePath)
                    {
                        var state = new Dictionary<string, object>();
                        state["type"] = "native_overlay_state";
                        state["target"] = "vsr";
                        state["mode"] = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase) ? "window" : "dock";
                        state["visible"] = visible;
                        state["detected"] = detected;
                        state["path"] = exePath ?? "";
                        PostMessageToMainWebView(state);
                    });
            }
            return vsrHost;
        }

        private MangaAssistantHostController EnsureMangaHost()
        {
            if (mangaHost == null)
            {
                mangaHost = new MangaAssistantHostController(
                    this,
                    AppDomain.CurrentDomain.BaseDirectory,
                    delegate(string mode, bool visible, bool extDetected, string extPath, string site)
                    {
                        var state = new Dictionary<string, object>();
                        state["type"] = "native_overlay_state";
                        state["target"] = "manga";
                        state["mode"] = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase) ? "window" : "dock";
                        state["visible"] = visible;
                        state["extDetected"] = extDetected;
                        state["path"] = extPath ?? "";
                        state["site"] = site ?? "";
                        PostMessageToMainWebView(state);
                    });
            }
            return mangaHost;
        }

        private ReviewNativePlayerHostController EnsureReviewPlayerHost()
        {
            if (reviewPlayerHost == null)
            {
                reviewPlayerHost = new ReviewNativePlayerHostController(
                    this,
                    AppDomain.CurrentDomain.BaseDirectory,
                    delegate(Dictionary<string, object> msg) { PostMessageToMainWebView(msg); });
            }
            return reviewPlayerHost;
        }

        private NasRemoteHostController EnsureNasRemoteHost()
        {
            if (nasRemoteHost == null)
            {
                nasRemoteHost = new NasRemoteHostController(
                    this,
                    delegate(Dictionary<string, object> msg) { PostMessageToMainWebView(msg); });
            }
            return nasRemoteHost;
        }

        private LeaveReminderHostController EnsureLeaveReminderHost()
        {
            if (leaveReminderHost == null)
            {
                leaveReminderHost = new LeaveReminderHostController(
                    this,
                    delegate(Dictionary<string, object> msg) { PostMessageToMainWebView(msg); });
            }
            return leaveReminderHost;
        }

        private DramaDownloaderHostController EnsureDramaDownloaderHost()
        {
            if (dramaDownloaderHost == null)
            {
                dramaDownloaderHost = new DramaDownloaderHostController(this, AppDomain.CurrentDomain.BaseDirectory);
            }
            return dramaDownloaderHost;
        }

        private void HideOtherDockHosts(string keepTarget)
        {
            if (!string.Equals(keepTarget, "yingce", StringComparison.OrdinalIgnoreCase) && yingceHost != null)
            {
                yingceHost.HideDock();
            }
            if (!string.Equals(keepTarget, "browser831", StringComparison.OrdinalIgnoreCase) && browser831Host != null)
            {
                browser831Host.HideDock();
            }
            if (!string.Equals(keepTarget, "tts", StringComparison.OrdinalIgnoreCase) && ttsHost != null)
            {
                ttsHost.HideDock();
            }
            if (!string.Equals(keepTarget, "codex", StringComparison.OrdinalIgnoreCase) && codexEditHost != null)
            {
                codexEditHost.HideDock();
            }
            if (!string.Equals(keepTarget, "vsr", StringComparison.OrdinalIgnoreCase) && vsrHost != null)
            {
                vsrHost.HideDock();
            }
            if (!string.Equals(keepTarget, "manga", StringComparison.OrdinalIgnoreCase) && mangaHost != null)
            {
                mangaHost.HideDock();
            }
            if (!string.Equals(keepTarget, "tiktok_downloader", StringComparison.OrdinalIgnoreCase) && dramaDownloaderHost != null)
            {
                dramaDownloaderHost.HideDock();
            }
            if (!string.Equals(keepTarget, "review", StringComparison.OrdinalIgnoreCase) && reviewPlayerHost != null)
            {
                reviewPlayerHost.HideDocked();
            }
        }

        private Rectangle ParseOverlayBounds(Dictionary<string, object> root)
        {
            Dictionary<string, object> b = JsonHelper.GetObject(root, "bounds");
            if (b == null) return Rectangle.Empty;

            double x = JsonHelper.GetDouble(b, "x", 0);
            double y = JsonHelper.GetDouble(b, "y", 0);
            double w = JsonHelper.GetDouble(b, "width", 0);
            double h = JsonHelper.GetDouble(b, "height", 0);
            if (w <= 0 || h <= 0) return Rectangle.Empty;

            double dpr = JsonHelper.GetDouble(b, "dpr", 0);
            string unit = JsonHelper.GetString(b, "unit", "");
            bool alreadyPhysical = string.Equals(unit, "physical", StringComparison.OrdinalIgnoreCase) ||
                                   b.ContainsKey("cssWidth") || b.ContainsKey("cssHeight");
            double scale = 1.0;
            if (!alreadyPhysical)
            {
                if (dpr > 0.25 && dpr <= 6.0)
                {
                    scale = dpr;
                }
                else if (string.Equals(unit, "css", StringComparison.OrdinalIgnoreCase))
                {
                    scale = DeviceDpi / 96.0;
                    if (scale <= 0.1) scale = 1.0;
                }
            }

            return new Rectangle(
                (int)Math.Round(x * scale),
                (int)Math.Round(y * scale),
                (int)Math.Round(w * scale),
                (int)Math.Round(h * scale));
        }

        private async Task HandleOpenRealYingceAsync(string mode, Rectangle bounds)
        {
            if (IsDisposed) return;
            bool isWindow = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);

            YingceHostController host = EnsureYingceHost();
            await host.OpenAsync(isWindow ? "window" : "dock", bounds);

            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string yingcePath = RuntimeLinksStore.ResolveYingceDir(baseDir);
            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = "yingce";
            state["mode"] = isWindow ? "window" : "dock";
            state["visible"] = isWindow;
            state["detected"] = !string.IsNullOrEmpty(yingcePath);
            state["path"] = yingcePath;
            PostMessageToMainWebView(state);
        }

        private async Task HandleOpen831BrowserAsync(string mode, string url, Rectangle bounds)
        {
            if (IsDisposed) return;
            bool isDock = !string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (isDock)
            {
                HideOtherDockHosts("browser831");
            }

            Browser831HostController host = EnsureBrowser831Host();
            await host.OpenAsync(mode, url, bounds);

            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string extPath = RuntimeLinksStore.Resolve831ExtensionDir(baseDir);
            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = "browser831";
            state["mode"] = isDock ? "dock" : "window";
            state["visible"] = true;
            state["extDetected"] = !string.IsNullOrEmpty(extPath);
            state["extId"] = host.LoadedExtensionId ?? "";
            PostMessageToMainWebView(state);
        }

        private async Task HandleOpenTtsWebviewAsync(string engine, string mode, string url, Rectangle bounds)
        {
            if (IsDisposed) return;
            bool isDock = !string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (isDock)
            {
                HideOtherDockHosts("tts");
            }

            TtsHostController host = EnsureTtsHost();
            await host.OpenAsync(engine, mode, url, bounds);
        }

        private async Task HandleOpenCodexEditAsync(string mode, Rectangle bounds)
        {
            if (IsDisposed) return;
            CodexEditHostController host = EnsureCodexEditHost();
            await host.OpenAsync("window", bounds);

            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = "codex";
            state["mode"] = "window";
            state["visible"] = true;
            state["detected"] = host.IsEngineAvailable;
            state["path"] = host.DetectedEnginePath ?? "";
            PostMessageToMainWebView(state);
        }

        private async Task HandleFloatCodexEditAsync()
        {
            if (IsDisposed) return;
            CodexEditHostController host = EnsureCodexEditHost();
            await host.ShowFloatingCommandWindowAsync();
        }

        private async Task HandleOpenVsrHostAsync(string mode, Rectangle bounds, bool restart)
        {
            if (IsDisposed) return;
            bool isDock = !string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (isDock)
            {
                HideOtherDockHosts("vsr");
            }
            VsrHostController host = EnsureVsrHost();
            await host.OpenAsync(mode, bounds, restart);
        }

        private async Task HandleOpenMangaAssistantAsync(string mode, string site, string prompt, Rectangle bounds)
        {
            if (IsDisposed) return;
            bool isDock = !string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (isDock)
            {
                HideOtherDockHosts("manga");
            }
            MangaAssistantHostController host = EnsureMangaHost();
            await host.OpenAsync(mode, site, prompt, bounds);
        }

        private void HandleOpenWeftCut()
        {
            NativeLaunchResult res = CodexEditHostController.LaunchWeftCutApp(AppDomain.CurrentDomain.BaseDirectory);
            PostNativeAppLaunch("weftcut", res);
        }

        private void PostNativeAppLaunch(string appName, NativeLaunchResult res)
        {
            var msg = new Dictionary<string, object>();
            msg["type"] = "native_app_launched";
            msg["app"] = appName ?? "";
            msg["ok"] = res != null && res.Ok;
            msg["path"] = res != null ? (res.Path ?? "") : "";
            msg["error"] = res != null ? (res.Error ?? "") : "";
            PostMessageToMainWebView(msg);
        }

        private async Task HandleOpenTiktokDownloaderDockAsync(string mode, Rectangle bounds, string customPath)
        {
            if (IsDisposed) return;
            bool isDock = !string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);
            if (isDock)
            {
                HideOtherDockHosts("tiktok_downloader");
            }
            DramaDownloaderHostController host = EnsureDramaDownloaderHost();
            bool ok = await host.OpenAsync(mode, bounds, customPath);

            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = "tiktok_downloader";
            state["mode"] = isDock ? "dock" : "window";
            state["visible"] = ok && isDock;
            state["detected"] = ok;
            state["path"] = host.ActiveExePath ?? "";
            PostMessageToMainWebView(state);
        }

        private void HandleUpdateOverlayBounds(string target, Rectangle bounds)
        {
            if (IsDisposed || bounds.IsEmpty) return;
            string t = (target ?? "").Trim().ToLowerInvariant();
            if (t == "yingce" && yingceHost != null)
            {
                yingceHost.UpdateDockBounds(bounds);
            }
            else if ((t == "browser831" || t == "831") && browser831Host != null)
            {
                browser831Host.UpdateDockBounds(bounds);
            }
            else if (t == "tts" && ttsHost != null)
            {
                ttsHost.UpdateDockBounds(bounds);
            }
            else if ((t == "codex" || t == "codex-edit") && codexEditHost != null)
            {
                codexEditHost.UpdateDockBounds(bounds);
            }
            else if (t == "vsr" && vsrHost != null)
            {
                vsrHost.UpdateDockBounds(bounds);
            }
            else if (t == "manga" && mangaHost != null)
            {
                mangaHost.UpdateDockBounds(bounds);
            }
            else if ((t == "tiktok_downloader" || t == "tiktokdownloader") && dramaDownloaderHost != null)
            {
                dramaDownloaderHost.UpdateDockBounds(bounds);
            }
            else if (t == "review" && reviewPlayerHost != null)
            {
                reviewPlayerHost.UpdateDockedBounds(bounds);
            }
        }

        private void HandleHideEmbeddedOverlays(string target)
        {
            string t = string.IsNullOrWhiteSpace(target) ? "all" : target.Trim().ToLowerInvariant();
            if (t == "831") t = "browser831";
            if (t == "codex-edit") t = "codex";
            if (t == "tiktokdownloader") t = "tiktok_downloader";

            if (t == "yingce")
            {
                if (yingceHost != null) yingceHost.HideDock();
            }
            else if (t == "browser831")
            {
                if (browser831Host != null) browser831Host.HideDock();
            }
            else if (t == "tts")
            {
                if (ttsHost != null) ttsHost.HideDock();
            }
            else if (t == "codex")
            {
                if (codexEditHost != null) codexEditHost.HideDock();
            }
            else if (t == "vsr")
            {
                if (vsrHost != null) vsrHost.HideDock();
            }
            else if (t == "manga")
            {
                if (mangaHost != null) mangaHost.HideDock();
            }
            else if (t == "tiktok_downloader")
            {
                if (dramaDownloaderHost != null) dramaDownloaderHost.HideDock();
            }
            else if (t == "review")
            {
                if (reviewPlayerHost != null) reviewPlayerHost.HideDocked();
            }
            else
            {
                t = "all";
                if (yingceHost != null) yingceHost.HideDock();
                if (browser831Host != null) browser831Host.HideDock();
                if (ttsHost != null) ttsHost.HideDock();
                if (codexEditHost != null) codexEditHost.HideDock();
                if (vsrHost != null) vsrHost.HideDock();
                if (mangaHost != null) mangaHost.HideDock();
                if (dramaDownloaderHost != null) dramaDownloaderHost.HideDock();
                if (reviewPlayerHost != null) reviewPlayerHost.HideDocked();
            }

            var state = new Dictionary<string, object>();
            state["type"] = "native_overlay_state";
            state["target"] = t;
            state["visible"] = false;
            PostMessageToMainWebView(state);
        }

        private void HandleNativeFileDialog(
            CoreWebView2 targetCore,
            string kind,
            string requestId,
            string title,
            string initialDir,
            string defaultFileName,
            string targetPath,
            bool selectFile,
            List<NativeFileFilter> filters)
        {
            if (IsDisposed) return;

            IWin32Window owner = ResolveDialogOwner(targetCore);
            NativeDialogResult res;
            try
            {
                switch (kind)
                {
                    case "pick_folder":
                        res = NativeFileDialogs.PickFolder(owner, title, initialDir);
                        break;
                    case "pick_folders":
                        res = NativeFileDialogs.PickFolders(owner, title, initialDir);
                        break;
                    case "pick_file":
                        res = NativeFileDialogs.PickFile(owner, title, initialDir, filters);
                        break;
                    case "pick_files":
                        res = NativeFileDialogs.PickFiles(owner, title, initialDir, filters);
                        break;
                    case "save_file":
                        res = NativeFileDialogs.SaveFile(owner, title, initialDir, defaultFileName, filters);
                        break;
                    case "open_in_explorer":
                        res = NativeFileDialogs.OpenInExplorer(targetPath, selectFile);
                        break;
                    default:
                        res = NativeDialogResult.MakeError("不支持的对话框类型：" + kind);
                        break;
                }
            }
            catch (Exception ex)
            {
                res = NativeDialogResult.MakeError(ex.Message);
            }

            var payload = new Dictionary<string, object>();
            payload["type"] = "native_dialog_result";
            if (!string.IsNullOrEmpty(requestId)) payload["requestId"] = requestId;
            payload["ok"] = res.Ok;
            payload["cancelled"] = res.Cancelled;
            payload["path"] = res.Path != null ? res.Path : "";
            payload["paths"] = res.Paths != null ? res.Paths : new string[0];
            payload["error"] = res.Error != null ? res.Error : "";
            PostMessageToWebView(targetCore, payload);
        }

        private IWin32Window ResolveDialogOwner(CoreWebView2 sourceCore)
        {
            if (sourceCore != null)
            {
                if (standaloneChatForm != null && !standaloneChatForm.IsDisposed && standaloneChatForm.OwnsCoreWebView(sourceCore))
                {
                    return standaloneChatForm;
                }
                if (standaloneAdminForm != null && !standaloneAdminForm.IsDisposed && standaloneAdminForm.OwnsCoreWebView(sourceCore))
                {
                    return standaloneAdminForm;
                }
                if (petAgentHost != null)
                {
                    Form petPopup = petAgentHost.GetPopupFormIfOwns(sourceCore);
                    if (petPopup != null)
                    {
                        return petPopup;
                    }
                }
                foreach (StandaloneChildWebForm child in detachedToolForms.Values)
                {
                    if (child != null && !child.IsDisposed && child.OwnsCoreWebView(sourceCore))
                    {
                        return child;
                    }
                }
            }
            return this;
        }

        private void HandleOpenTiktokDownloader(CoreWebView2 sourceCore, string customPath, bool pickIfMissing, string requestId)
        {
            if (IsDisposed) return;
            IWin32Window owner = ResolveDialogOwner(sourceCore);
            Dictionary<string, object> res = NativeAppsLauncher.LaunchTiktokDownloader(
                customPath,
                pickIfMissing,
                owner,
                AppDomain.CurrentDomain.BaseDirectory);
            PostTiktokDownloaderResult(sourceCore, res, requestId);
        }

        private void HandlePickTiktokDownloader(CoreWebView2 sourceCore, bool launchAfterPick, string requestId)
        {
            if (IsDisposed) return;
            IWin32Window owner = ResolveDialogOwner(sourceCore);
            Dictionary<string, object> res = NativeAppsLauncher.PickAndLaunchTiktokDownloader(
                owner,
                launchAfterPick,
                AppDomain.CurrentDomain.BaseDirectory);
            PostTiktokDownloaderResult(sourceCore, res, requestId);
        }

        private void PostTiktokDownloaderResult(CoreWebView2 sourceCore, Dictionary<string, object> result, string requestId)
        {
            var payload = new Dictionary<string, object>();
            payload["type"] = "tiktokDownloaderResult";
            if (!string.IsNullOrEmpty(requestId))
            {
                payload["requestId"] = requestId;
            }
            if (result != null)
            {
                foreach (KeyValuePair<string, object> kv in result)
                {
                    payload[kv.Key] = kv.Value;
                }
            }
            PostMessageToWebView(sourceCore, payload);
            CoreWebView2 mainCore = webView != null && !webView.IsDisposed ? webView.CoreWebView2 : null;
            if (sourceCore != null && mainCore != null && !ReferenceEquals(sourceCore, mainCore))
            {
                PostMessageToMainWebView(payload);
            }
            if (JsonHelper.GetBool(payload, "ok", false))
            {
                PushNativeCapabilities("", sourceCore);
            }
        }

        private static string ResolveHuahuaAdminExePath(string baseDir)
        {
            string root = string.IsNullOrWhiteSpace(baseDir) ? AppDomain.CurrentDomain.BaseDirectory : baseDir;
            string[] candidates = new[]
            {
                Path.Combine(root, "HuahuaAdmin.exe"),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "..", "build", "stage", "app", "HuahuaAdmin.exe")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "..", "build", "bin", "HuahuaAdmin.exe"))
            };
            for (int i = 0; i < candidates.Length; i++)
            {
                try
                {
                    if (File.Exists(candidates[i]))
                    {
                        return Path.GetFullPath(candidates[i]);
                    }
                }
                catch { }
            }
            return "";
        }

        private async Task HandleOpenHuahuaAdminAsync(CoreWebView2 sourceCore, string explicitAdminUrl, string requestId)
        {
            if (IsDisposed) return;

            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string adminExe = ResolveHuahuaAdminExePath(baseDir);
            if (!string.IsNullOrEmpty(adminExe) && File.Exists(adminExe))
            {
                try
                {
                    var psi = new ProcessStartInfo(adminExe)
                    {
                        UseShellExecute = true,
                        WorkingDirectory = Path.GetDirectoryName(adminExe) ?? baseDir
                    };
                    Process.Start(psi);

                    var okPayload = new Dictionary<string, object>();
                    okPayload["type"] = "huahuaAdminResult";
                    if (!string.IsNullOrEmpty(requestId)) okPayload["requestId"] = requestId;
                    okPayload["ok"] = true;
                    okPayload["launched"] = true;
                    okPayload["mode"] = "exe";
                    okPayload["path"] = adminExe;
                    PostMessageToWebView(sourceCore, okPayload);
                    PostNativeAppLaunch("huahua-admin", new NativeLaunchResult { Ok = true, Path = adminExe, Error = "" });
                    return;
                }
                catch { }
            }

            // Fallback: open /admin/ in a standalone warm-white admin window
            string targetAdminUrl = "";
            if (!string.IsNullOrWhiteSpace(explicitAdminUrl))
            {
                string trimmed = explicitAdminUrl.Trim();
                Uri parsedCustom;
                if (Uri.TryCreate(trimmed, UriKind.Absolute, out parsedCustom) &&
                    (string.Equals(parsedCustom.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                     string.Equals(parsedCustom.Scheme, "https", StringComparison.OrdinalIgnoreCase)))
                {
                    targetAdminUrl = parsedCustom.AbsoluteUri;
                }
                else if (trimmed.StartsWith("/", StringComparison.Ordinal) && !string.IsNullOrWhiteSpace(coreOrigin))
                {
                    targetAdminUrl = coreOrigin.TrimEnd('/') + trimmed;
                }
            }
            if (string.IsNullOrEmpty(targetAdminUrl) && !string.IsNullOrWhiteSpace(coreOrigin))
            {
                targetAdminUrl = coreOrigin.TrimEnd('/') + "/admin/";
            }

            if (string.IsNullOrEmpty(targetAdminUrl))
            {
                var errPayload = new Dictionary<string, object>();
                errPayload["type"] = "huahuaAdminResult";
                if (!string.IsNullOrEmpty(requestId)) errPayload["requestId"] = requestId;
                errPayload["ok"] = false;
                errPayload["launched"] = false;
                errPayload["error"] = "本机服务尚未就绪，暂无法打开花花后台";
                PostMessageToWebView(sourceCore, errPayload);
                return;
            }

            if (sharedWebViewEnv == null)
            {
                OpenUrlInDefaultBrowser(targetAdminUrl);
            }
            else if (standaloneAdminForm == null || standaloneAdminForm.IsDisposed)
            {
                double scale = GetEffectiveDpiScale();
                standaloneAdminForm = new StandaloneChildWebForm(
                    this,
                    sharedWebViewEnv,
                    "花花后台",
                    new Size((int)Math.Round(1280 * scale), (int)Math.Round(820 * scale)),
                    new Size(920, 620),
                    true,
                    Icon,
                    "HuahuaToolboxV6.HuahuaAdmin",
                    true);
                standaloneAdminForm.Owner = null;
                standaloneAdminForm.ShowInTaskbar = true;
                await standaloneAdminForm.NavigateOrSwitchChannelAsync(targetAdminUrl, "");
                standaloneAdminForm.Show();
                standaloneAdminForm.BringToFront();
                standaloneAdminForm.Activate();
            }
            else
            {
                standaloneAdminForm.Owner = null;
                standaloneAdminForm.ShowInTaskbar = true;
                standaloneAdminForm.Text = "花花后台";
                if (!standaloneAdminForm.Visible) standaloneAdminForm.Show();
                if (standaloneAdminForm.WindowState == FormWindowState.Minimized)
                {
                    standaloneAdminForm.WindowState = FormWindowState.Normal;
                }
                standaloneAdminForm.BringToFront();
                standaloneAdminForm.Activate();
                if (!string.IsNullOrWhiteSpace(explicitAdminUrl))
                {
                    await standaloneAdminForm.NavigateOrSwitchChannelAsync(targetAdminUrl, "");
                }
            }

            var winPayload = new Dictionary<string, object>();
            winPayload["type"] = "huahuaAdminResult";
            if (!string.IsNullOrEmpty(requestId)) winPayload["requestId"] = requestId;
            winPayload["ok"] = true;
            winPayload["launched"] = true;
            winPayload["mode"] = "window";
            winPayload["url"] = targetAdminUrl;
            PostMessageToWebView(sourceCore, winPayload);
            PostNativeAppLaunch("huahua-admin", new NativeLaunchResult { Ok = true, Path = targetAdminUrl, Error = "" });
        }

        private static string NormalizeWindowPresetName(string rawPreset)
        {
            string p = (rawPreset ?? "").Trim().ToLowerInvariant();
            if (p == "maximized" || p == "max" || p == "fullscreen")
            {
                return "maximized";
            }
            if (p == "large" || p == "big" || p == "wide")
            {
                return "large";
            }
            return "medium";
        }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                if (customChromeActive)
                {
                    cp.Style &= ~(WS_CAPTION | WS_THICKFRAME);
                    cp.ExStyle &= ~(0x00000200 | 0x00000100 | 0x00020000); // client, window and static edge
                    cp.Style |= (WS_MINIMIZEBOX | WS_SYSMENU);
                }
                return cp;
            }
        }

        protected override void WndProc(ref Message m)
        {
            if (customChromeActive && m.Msg == WM_NCHITTEST && WindowState == FormWindowState.Normal)
            {
                base.WndProc(ref m);
                long lp = m.LParam.ToInt64();
                Point pt = PointToClient(new Point(unchecked((short)(lp & 0xFFFF)), unchecked((short)((lp >> 16) & 0xFFFF))));
                int g = CustomChromeResizeGrip;
                bool left = pt.X < g;
                bool right = pt.X >= ClientSize.Width - g;
                bool top = pt.Y < g;
                bool bottom = pt.Y >= ClientSize.Height - g;
                int hit = 0;
                if (top && left) hit = HTTOPLEFT;
                else if (top && right) hit = HTTOPRIGHT;
                else if (bottom && left) hit = HTBOTTOMLEFT;
                else if (bottom && right) hit = HTBOTTOMRIGHT;
                else if (left) hit = HTLEFT;
                else if (right) hit = HTRIGHT;
                else if (top) hit = HTTOP;
                else if (bottom) hit = HTBOTTOM;
                if (hit != 0) m.Result = new IntPtr(hit);
                return;
            }
            base.WndProc(ref m);
        }

        private void ApplyNativeWindowCornerRounding()
        {
            if (IsDisposed || !IsHandleCreated) return;
            bool shouldRound = WindowState == FormWindowState.Normal;
            try
            {
                int cornerPref = shouldRound ? DWMWCP_ROUND : DWMWCP_DEFAULT;
                DwmSetWindowAttribute(Handle, DWMWA_WINDOW_CORNER_PREFERENCE, ref cornerPref, sizeof(int));
            }
            catch { }

            try
            {
                bool isWin11OrNewer = Environment.OSVersion.Version.Major > 10 ||
                                      (Environment.OSVersion.Version.Major == 10 && Environment.OSVersion.Version.Build >= 22000);
                if (!isWin11OrNewer && customChromeActive && shouldRound && Width > 40 && Height > 40)
                {
                    IntPtr hrgn = CreateRoundRectRgn(0, 0, Width + 1, Height + 1, 24, 24);
                    if (hrgn != IntPtr.Zero)
                    {
                        Region prev = Region;
                        Region = Region.FromHrgn(hrgn);
                        DeleteObject(hrgn);
                        if (prev != null) prev.Dispose();
                    }
                }
                else if (Region != null)
                {
                    Region prev = Region;
                    Region = null;
                    prev.Dispose();
                }
            }
            catch { }
        }

        private void ApplyDwmWindowAppearance(bool isDark)
        {
            if (IsDisposed) return;
            darkAppearanceActive = isDark;
            NativeAppsLauncher.LxPreferDark = isDark;
            bool splashStillVisible = bootSplash != null && !bootSplash.IsDisposed && bootSplash.Visible;
            BackColor = splashStillVisible
                ? bootSplash.BackColor
                : (isDark ? Color.FromArgb(255, 13, 14, 19) : Color.FromArgb(255, 255, 252, 246));
            if (!splashStillVisible && webView != null && !webView.IsDisposed)
            {
                try
                {
                    webView.DefaultBackgroundColor = isDark
                        ? Color.FromArgb(255, 13, 14, 19)
                        : Color.FromArgb(255, 250, 247, 242);
                }
                catch { }
            }
            if (!IsHandleCreated) return;
            try
            {
                int darkFlag = isDark ? 1 : 0;
                DwmSetWindowAttribute(Handle, DWMWA_USE_IMMERSIVE_DARK_MODE, ref darkFlag, sizeof(int));
                // COLORREF format: 0x00BBGGRR
                int captionColor = isDark ? 0x001B1311 : 0x00E3F0F7;
                int textColor = isDark ? 0x00EBF2F5 : 0x0017212B;
                // DWMWA_COLOR_NONE suppresses the extra DWM outline on our custom frame.
                int borderColor = customChromeActive ? -2 : (isDark ? 0x00382B26 : 0x00C2DAEA);
                DwmSetWindowAttribute(Handle, DWMWA_CAPTION_COLOR, ref captionColor, sizeof(int));
                DwmSetWindowAttribute(Handle, DWMWA_TEXT_COLOR, ref textColor, sizeof(int));
                DwmSetWindowAttribute(Handle, DWMWA_BORDER_COLOR, ref borderColor, sizeof(int));
            }
            catch { }
            ApplyNativeWindowCornerRounding();
        }

        private void SetCustomWindowChrome(bool enable)
        {
            if (IsDisposed || !IsHandleCreated || customChromeActive == enable) return;
            customChromeActive = enable;
            try
            {
                UpdateStyles();
                SetWindowPos(
                    Handle,
                    IntPtr.Zero,
                    0,
                    0,
                    0,
                    0,
                    SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE | SWP_FRAMECHANGED);
            }
            catch { }
            ApplyDwmWindowAppearance(darkAppearanceActive);
            UpdateCustomChromeLayout();
            if (webView != null && !webView.IsDisposed)
            {
                try
                {
                    webView.PerformLayout();
                    webView.Invalidate(true);
                }
                catch { }
            }
        }

        private void UpdateCustomChromeLayout()
        {
            if (IsDisposed) return;
            ApplyNativeWindowCornerRounding();
            if (!customChromeActive)
            {
                if (Padding != Padding.Empty) Padding = Padding.Empty;
                return;
            }
            try
            {
                Screen scr = Screen.FromHandle(Handle);
                Rectangle wa = scr.WorkingArea;
                Rectangle sb = scr.Bounds;
                MaximizedBounds = immersiveActive
                    ? new Rectangle(0, 0, sb.Width, sb.Height)
                    : new Rectangle(wa.X - sb.X, wa.Y - sb.Y, wa.Width, wa.Height);
            }
            catch { }
            Padding want = WindowState == FormWindowState.Normal ? new Padding(CustomChromeResizeGrip) : Padding.Empty;
            if (Padding != want) Padding = want;
        }

        private bool immersiveActive;
        private bool immersiveWasMaximized;

        /// <summary>
        /// 开屏动画 / 登录 / 验证阶段铺满整块屏幕（盖住任务栏）；进入工作台后还原成之前的窗口大小。
        /// </summary>
        private void SetImmersiveFullscreen(bool on)
        {
            if (IsDisposed || !customChromeActive) return;
            if (on == immersiveActive) return;
            if (on)
            {
                immersiveWasMaximized = WindowState == FormWindowState.Maximized;
                immersiveActive = true;
                if (WindowState == FormWindowState.Maximized) WindowState = FormWindowState.Normal;
                UpdateCustomChromeLayout();
                WindowState = FormWindowState.Maximized;
            }
            else
            {
                immersiveActive = false;
                WindowState = FormWindowState.Normal;
                UpdateCustomChromeLayout();
                if (immersiveWasMaximized) WindowState = FormWindowState.Maximized;
            }
            UpdateCustomChromeLayout();
        }

        private void ToggleCustomChromeMaximize()
        {
            if (immersiveActive) return;
            if (IsDisposed) return;
            if (WindowState == FormWindowState.Maximized)
            {
                ApplyWindowPreset(lastNormalWindowPreset, "", null);
            }
            else
            {
                UpdateCustomChromeLayout();
                ApplyWindowPreset("maximized", "", null);
            }
        }

        private void BeginCustomChromeDrag()
        {
            if (IsDisposed || !IsHandleCreated) return;
            ReleaseCapture();
            SendMessage(Handle, WM_NCLBUTTONDOWN, new IntPtr(HTCAPTION), IntPtr.Zero);
        }

        private void CycleWindowPreset(string requestId, CoreWebView2 replyCore)
        {
            if (IsDisposed) return;
            string effective = WindowState == FormWindowState.Maximized
                ? "maximized"
                : NormalizeWindowPresetName(currentWindowPreset);
            string next;
            if (effective == "medium")
            {
                next = "large";
            }
            else if (effective == "large")
            {
                next = "maximized";
            }
            else
            {
                next = "medium";
            }
            ApplyWindowPreset(next, requestId, replyCore);
        }

        private void ApplyWindowPreset(string requestedPreset, string requestId, CoreWebView2 replyCore)
        {
            if (IsDisposed) return;
            string normalized = NormalizeWindowPresetName(requestedPreset);

            applyingWindowPreset = true;
            try
            {
                Screen currentScreen = Screen.FromControl(this);
                Rectangle wa = currentScreen != null && currentScreen.WorkingArea.Width > 0 && currentScreen.WorkingArea.Height > 0
                    ? currentScreen.WorkingArea
                    : (Screen.PrimaryScreen != null && Screen.PrimaryScreen.WorkingArea.Width > 0
                        ? Screen.PrimaryScreen.WorkingArea
                        : new Rectangle(0, 0, 1440, 900));
                double scale = GetEffectiveDpiScale();

                if (normalized == "maximized")
                {
                    currentWindowPreset = "maximized";
                    if (WindowState != FormWindowState.Maximized)
                    {
                        WindowState = FormWindowState.Maximized;
                    }
                }
                else if (normalized == "large")
                {
                    currentWindowPreset = "large";
                    lastNormalWindowPreset = "large";
                    if (WindowState != FormWindowState.Normal)
                    {
                        WindowState = FormWindowState.Normal;
                    }
                    int targetW = Math.Max(MinimumSize.Width, Math.Min((int)Math.Round(1440 * scale), wa.Width));
                    int targetH = Math.Max(MinimumSize.Height, Math.Min((int)Math.Round(880 * scale), wa.Height));
                    int targetX = wa.Left + Math.Max(0, (wa.Width - targetW) / 2);
                    int targetY = wa.Top + Math.Max(0, (wa.Height - targetH) / 2);
                    Bounds = new Rectangle(targetX, targetY, targetW, targetH);
                }
                else
                {
                    currentWindowPreset = "medium";
                    lastNormalWindowPreset = "medium";
                    if (WindowState != FormWindowState.Normal)
                    {
                        WindowState = FormWindowState.Normal;
                    }
                    int targetW = Math.Max(MinimumSize.Width, Math.Min((int)Math.Round(1200 * scale), wa.Width));
                    int targetH = Math.Max(MinimumSize.Height, Math.Min((int)Math.Round(760 * scale), wa.Height));
                    int targetX = wa.Left + Math.Max(0, (wa.Width - targetW) / 2);
                    int targetY = wa.Top + Math.Max(0, (wa.Height - targetH) / 2);
                    Bounds = new Rectangle(targetX, targetY, targetW, targetH);
                }
            }
            finally
            {
                applyingWindowPreset = false;
            }

            NotifyWindowPresetChanged(requestId, replyCore);
        }

        private void NotifyWindowPresetChanged(string requestId, CoreWebView2 replyCore)
        {
            if (IsDisposed) return;
            string effective = WindowState == FormWindowState.Maximized
                ? "maximized"
                : NormalizeWindowPresetName(currentWindowPreset);

            var msg = new Dictionary<string, object>();
            msg["type"] = "windowPresetChanged";
            msg["preset"] = effective;
            msg["maximized"] = WindowState == FormWindowState.Maximized;
            msg["width"] = Width;
            msg["height"] = Height;
            if (!string.IsNullOrEmpty(requestId))
            {
                msg["requestId"] = requestId;
            }
            PostMessageToMainWebView(msg);
            CoreWebView2 mainCore = webView != null && !webView.IsDisposed ? webView.CoreWebView2 : null;
            if (replyCore != null && (mainCore == null || !ReferenceEquals(replyCore, mainCore)))
            {
                PostMessageToWebView(replyCore, msg);
            }
        }

        private async void HandleOpenHuahuaFilm()
        {
            await Task.WhenAny(Task.Run((Action)MediaSources.Refresh), Task.Delay(1500));
            if (IsDisposed || shellClosing) return;
            NativeLaunchResult res = NativeAppsLauncher.LaunchHuahuaFilm(this, AppDomain.CurrentDomain.BaseDirectory);
            PostNativeAppLaunch("huahua-film", res);
        }

        private void HandleRestoreHuahuaFilm()
        {
            NativeLaunchResult res = NativeAppsLauncher.RestoreHuahuaFilm(this, AppDomain.CurrentDomain.BaseDirectory);
            PostNativeAppLaunch("huahua-film", res);
        }

        private async void HandleOpenLxMusic(string query, string title, string artist, bool autoPlay, bool foreground = false)
        {
            bool restored = foreground && !autoPlay && string.IsNullOrWhiteSpace(query)
                && string.IsNullOrWhiteSpace(title) && NativeAppsLauncher.ShowLxWindowsForeground();
            if (foreground && !restored) await Task.WhenAny(Task.Run((Action)MediaSources.Refresh), Task.Delay(1500));
            if (IsDisposed || shellClosing) return;
            NativeLaunchResult res = restored ? new NativeLaunchResult { Ok = true } : NativeAppsLauncher.LaunchLxMusic(this, AppDomain.CurrentDomain.BaseDirectory, Icon, query, title, artist, autoPlay, foreground);
            if (foreground && !restored && res.Ok)
            {
                for (int attempt = 0; attempt < 40; ++attempt)
                {
                    if (IsDisposed || shellClosing) return;
                    if (NativeAppsLauncher.ShowLxWindowsForeground()) break;
                    if (attempt == 39)
                    {
                        res.Ok = false;
                        res.Error = "洛雪音乐主窗口未能显示，请检查播放器安装位置或退出洛雪后重试";
                        break;
                    }
                    await Task.Delay(250);
                }
            }
            var msg = new Dictionary<string, object>();
            msg["type"] = "native_app_launched";
            msg["app"] = "lx-music";
            msg["ok"] = res.Ok;
            msg["path"] = res.Path ?? "";
            msg["error"] = res.Error ?? "";
            if (!string.IsNullOrWhiteSpace(query) || !string.IsNullOrWhiteSpace(title))
            {
                msg["query"] = !string.IsNullOrWhiteSpace(query) ? query.Trim() : title.Trim();
            }
            msg["play"] = autoPlay;
            PostMessageToMainWebView(msg);
            PushNativeCapabilities("", null);
        }

        private void HandleOpenLxMusicSources()
        {
            NativeAppsLauncher.ShowLxMusicSourceSettingsDialog(this, Icon);
            var msg = new Dictionary<string, object>();
            msg["type"] = "lx_music_sources_closed";
            msg["ok"] = true;
            PostMessageToMainWebView(msg);
        }

        private void HandlePickRuntimeFolder(CoreWebView2 sourceCore, string component, string requestId)
        {
            if (IsDisposed) return;
            IWin32Window owner = ResolveDialogOwner(sourceCore);
            FolderPickResult res = NativeAppsLauncher.PickRuntimeFolder(owner, component);
            var msg = new Dictionary<string, object>();
            msg["type"] = "runtime_folder_picked";
            if (!string.IsNullOrEmpty(requestId)) msg["requestId"] = requestId;
            msg["component"] = res.Component ?? component ?? "";
            msg["ok"] = res.Ok;
            msg["cancelled"] = res.Cancelled;
            msg["path"] = res.Path ?? "";
            msg["error"] = res.Error ?? "";
            PostMessageToWebView(sourceCore, msg);
            if (res.Ok)
            {
                PushNativeCapabilities("", sourceCore);
            }
        }

        private void PushNativeCapabilities(string requestId, CoreWebView2 targetCore)
        {
            Dictionary<string, object> caps = NativeAppsLauncher.CollectNativeCapabilities(
                AppDomain.CurrentDomain.BaseDirectory,
                requestId);
            caps["windowPreset"] = WindowState == FormWindowState.Maximized
                ? "maximized"
                : NormalizeWindowPresetName(currentWindowPreset);
            PostMessageToWebView(targetCore, caps);
        }

        private void PostMessageToWebView(CoreWebView2 targetCore, object payload)
        {
            if (IsDisposed) return;
            CoreWebView2 core = targetCore != null
                ? targetCore
                : (webView != null && !webView.IsDisposed ? webView.CoreWebView2 : null);
            if (core == null) return;
            try
            {
                string raw = JsonHelper.Serialize(payload);
                if (InvokeRequired)
                {
                    BeginInvoke(new Action(delegate
                    {
                        try
                        {
                            if (!IsDisposed && core != null)
                            {
                                core.PostWebMessageAsJson(raw);
                            }
                        }
                        catch { }
                    }));
                }
                else
                {
                    core.PostWebMessageAsJson(raw);
                }
            }
            catch { }
        }

        private void PostMessageToMainWebView(object payload)
        {
            PostMessageToWebView(null, payload);
        }

        private void DisposeNativeHosts()
        {
            ScriptViewerHostManager.CloseIfOpen();
            ArcadeHostManager.DisposeAll();

            YingceHostController yh = yingceHost;
            yingceHost = null;
            if (yh != null)
            {
                try { yh.Dispose(); } catch { }
            }

            Browser831HostController bh = browser831Host;
            browser831Host = null;
            if (bh != null)
            {
                try { bh.Dispose(); } catch { }
            }

            TtsHostController th = ttsHost;
            ttsHost = null;
            if (th != null)
            {
                try { th.Dispose(); } catch { }
            }

            CodexEditHostController ch = codexEditHost;
            codexEditHost = null;
            if (ch != null)
            {
                try { ch.Dispose(); } catch { }
            }

            VsrHostController vh = vsrHost;
            vsrHost = null;
            if (vh != null)
            {
                try { vh.Dispose(); } catch { }
            }

            MangaAssistantHostController mh = mangaHost;
            mangaHost = null;
            if (mh != null)
            {
                try { mh.Dispose(); } catch { }
            }

            DramaDownloaderHostController dh = dramaDownloaderHost;
            dramaDownloaderHost = null;
            if (dh != null)
            {
                try { dh.Dispose(); } catch { }
            }

            ReviewNativePlayerHostController rh = reviewPlayerHost;
            reviewPlayerHost = null;
            if (rh != null)
            {
                try { rh.Dispose(); } catch { }
            }

            NasRemoteHostController nh = nasRemoteHost;
            nasRemoteHost = null;
            if (nh != null)
            {
                try { nh.Dispose(); } catch { }
            }

            LeaveReminderHostController lh = leaveReminderHost;
            leaveReminderHost = null;
            if (lh != null)
            {
                try { lh.Dispose(); } catch { }
            }

            PetAgentHostController pah = petAgentHost;
            petAgentHost = null;
            if (pah != null)
            {
                try { pah.Dispose(); } catch { }
            }
        }

        private PetAgentHostController EnsurePetAgentHost()
        {
            if (petAgentHost == null)
            {
                petAgentHost = new PetAgentHostController(this);
            }
            return petAgentHost;
        }

        private Rectangle GetCurrentPetBounds()
        {
            if (petOverlay != null && !petOverlay.IsDisposed && petOverlay.Visible)
            {
                return petOverlay.Bounds;
            }
            return Rectangle.Empty;
        }

        private void ToggleOrOpenUnifiedPetAgent(bool preferExplicitOpen)
        {
            if (IsDisposed) return;
            if (Visible && WindowState != FormWindowState.Minimized)
            {
                if (petAgentHost != null)
                {
                    petAgentHost.HidePopup();
                }
                BringToFront();
                Activate();
                if (webView != null && webView.CoreWebView2 != null)
                {
                    var payload = new Dictionary<string, object> { { "type", "toggle_pet_agent_hud" } };
                    webView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payload));
                }
                return;
            }

            if (preferExplicitOpen)
            {
                ObserveTask(EnsurePetAgentHost().OpenPopupAsync(sharedWebViewEnv, coreOrigin, Icon, GetCurrentPetBounds(), false));
            }
            else
            {
                ObserveTask(EnsurePetAgentHost().TogglePopupAsync(sharedWebViewEnv, coreOrigin, Icon, GetCurrentPetBounds()));
            }
        }

        internal void TriggerTogglePetAgentFromShortcut()
        {
            ToggleOrOpenUnifiedPetAgent(false);
        }

        private void OnNativePetAgentCommand(string cmd)
        {
            if (IsDisposed) return;
            bool explicitOpen = string.Equals(cmd, "open_popup", StringComparison.OrdinalIgnoreCase);
            ToggleOrOpenUnifiedPetAgent(explicitOpen);
        }

        /// <summary>浏览器完成登录后回到花花工具箱：还原并置顶主窗口。</summary>
        private void BringMainWindowToFront()
        {
            if (IsDisposed) return;
            if (!Visible) Show();
            if (WindowState == FormWindowState.Minimized)
            {
                WindowState = FormWindowState.Normal;
            }
            // 后台程序直接 Activate 会被系统拦下，先短暂置顶再取消
            bool wasTopMost = TopMost;
            TopMost = true;
            BringToFront();
            Activate();
            TopMost = wasTopMost;
            StopTaskbarFlash();
        }

        private void RestoreMainShellAndOpenTool(string toolId, object paramsObj)
        {
            if (IsDisposed) return;
            if (petAgentHost != null)
            {
                petAgentHost.HidePopup();
            }
            if (!Visible) Show();
            if (WindowState == FormWindowState.Minimized)
            {
                WindowState = FormWindowState.Normal;
            }
            BringToFront();
            Activate();
            if (webView != null && webView.CoreWebView2 != null)
            {
                var payload = new Dictionary<string, object>
                {
                    { "type", "pet_agent_open_tool" },
                    { "toolId", string.IsNullOrWhiteSpace(toolId) ? "home" : toolId.Trim() }
                };
                if (paramsObj != null)
                {
                    payload["params"] = paramsObj;
                }
                webView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payload));
            }
        }

        private void ApplyDesktopPetUpdate(bool enabled, string characterId, string characterName, string action, int sizePx, bool topMost)
        {
            if (!enabled)
            {
                if (petOverlay != null && !petOverlay.IsDisposed)
                {
                    petOverlay.Hide();
                }
                return;
            }
            if (petOverlay == null || petOverlay.IsDisposed)
            {
                petOverlay = new PetSpriteOverlay(NotifyPetStateToWeb, AppDomain.CurrentDomain.BaseDirectory);
                petOverlay.SetAgentCommandCallback(OnNativePetAgentCommand);
            }
            petOverlay.ApplyPetState(characterId, characterName, action, sizePx, topMost);
            if (!petOverlay.Visible)
            {
                petOverlay.Show();
            }
        }

        private void NotifyPetStateToWeb(bool enabled, string characterId, string action, int sizePx, bool topMost)
        {
            if (IsDisposed || webView == null || webView.CoreWebView2 == null) return;
            try
            {
                var payloadObj = new Dictionary<string, object>
                {
                    { "type", "desktop_pet_native_sync" },
                    { "enabled", enabled },
                    { "characterId", characterId },
                    { "action", action },
                    { "sizePx", sizePx },
                    { "topMost", topMost }
                };
                webView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payloadObj));
            }
            catch { }
        }

        private void DisposeDesktopPet()
        {
            var pet = petOverlay;
            petOverlay = null;
            if (pet != null)
            {
                try
                {
                    if (!pet.IsDisposed) pet.Close();
                    pet.Dispose();
                }
                catch { }
            }
        }

        internal async Task ConfigureWebViewBridgeAsync(CoreWebView2 coreWv)
        {
            if (!string.IsNullOrWhiteSpace(coreOrigin))
            {
                string jsOrigin = JsonHelper.Serialize(coreOrigin);
                string jsMachineId = JsonHelper.Serialize(resolvedNativeMachineId ?? "");
                string jsPreset = JsonHelper.Serialize(WindowState == FormWindowState.Maximized ? "maximized" : NormalizeWindowPresetName(currentWindowPreset));
                string jsInit = "if (window.location && window.location.origin === " + jsOrigin + ") { " +
                                "window.__HUAHUA_NATIVE_DESKTOP_SHELL__ = true; " +
                                "window.__HUAHUA_WINDOW_PRESET__ = " + jsPreset + "; " +
                                (!string.IsNullOrWhiteSpace(resolvedNativeMachineId)
                                    ? ("window.__HUAHUA_NATIVE_MACHINE_ID__ = " + jsMachineId + "; ")
                                    : "") +
                                "}";
                await coreWv.AddScriptToExecuteOnDocumentCreatedAsync(jsInit);
            }
            bool allowDevTools = HasSwitchArg(launchArgs, "--devtools");
            if (allowDevTools)
            {
                coreWv.Settings.AreDevToolsEnabled = true;
                coreWv.Settings.AreDefaultContextMenusEnabled = true;
                coreWv.Settings.AreBrowserAcceleratorKeysEnabled = true;
            }
            else
            {
                // 防 AI 破解 L3 桌面壳加固：正式运行未传 --devtools 时关闭 DevTools 与默认右键菜单
                coreWv.Settings.AreDevToolsEnabled = false;
                coreWv.Settings.AreDefaultContextMenusEnabled = false;
                coreWv.Settings.AreBrowserAcceleratorKeysEnabled = false;
            }
            coreWv.Settings.IsWebMessageEnabled = true;
            try
            {
                string splashDir = ResolveSplashAssetsPath(AppDomain.CurrentDomain.BaseDirectory);
                if (!string.IsNullOrEmpty(splashDir) && Directory.Exists(splashDir))
                {
                    coreWv.SetVirtualHostNameToFolderMapping(
                        "splash.local",
                        splashDir,
                        CoreWebView2HostResourceAccessKind.Allow);
                }
            }
            catch { }
            coreWv.WebMessageReceived += OnWebMessageReceived;
            coreWv.PermissionRequested += delegate(object s, CoreWebView2PermissionRequestedEventArgs pe)
            {
                if (pe == null || !IsTrustedCoreOriginUrl(pe.Uri))
                {
                    if (pe != null) pe.State = CoreWebView2PermissionState.Deny;
                    return;
                }
                if (pe.PermissionKind == CoreWebView2PermissionKind.Microphone ||
                    pe.PermissionKind == CoreWebView2PermissionKind.Camera)
                {
                    pe.State = CoreWebView2PermissionState.Allow;
                }
            };
            coreWv.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs ne)
            {
                if (ne == null || !IsTrustedCoreOriginUrl(ne.Uri)) return;
                Uri reqUri;
                if (!Uri.TryCreate(ne.Uri, UriKind.Absolute, out reqUri)) return;
                string reqPath = reqUri.AbsolutePath ?? "";
                if (reqPath.StartsWith("/splash/", StringComparison.OrdinalIgnoreCase))
                {
                    ne.Handled = true;
                    OpenUrlInDefaultBrowser(ne.Uri);
                    return;
                }
                string query = reqUri.Query ?? "";
                if (query.IndexOf("standaloneChat=1", StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    ne.Handled = true;
                    string ch = ExtractQueryParam(query, "channelId") ?? "group:all";
                    ObserveTask(OpenStandaloneChatAsync(ch));
                    return;
                }
                if (query.IndexOf("detached=1", StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    ne.Handled = true;
                    string tid = ExtractQueryParam(query, "tool") ?? "home";
                    ObserveTask(OpenDetachedToolAsync(tid, tid));
                }
            };
        }

        private static string ExtractQueryParam(string query, string key)
        {
            string trimmed = (query ?? "").TrimStart('?');
            string[] parts = trimmed.Split(new[] { '&' }, StringSplitOptions.RemoveEmptyEntries);
            foreach (string part in parts)
            {
                int eq = part.IndexOf('=');
                string k = eq >= 0 ? part.Substring(0, eq) : part;
                if (string.Equals(Uri.UnescapeDataString(k), key, StringComparison.OrdinalIgnoreCase))
                {
                    return eq >= 0 ? Uri.UnescapeDataString(part.Substring(eq + 1)) : "";
                }
            }
            return null;
        }

        private bool IsStandaloneChatForeground()
        {
            if (standaloneChatForm == null || standaloneChatForm.IsDisposed || !standaloneChatForm.Visible) return false;
            if (standaloneChatForm.WindowState == FormWindowState.Minimized) return false;
            IntPtr fg = GetForegroundWindow();
            return standaloneChatForm.ContainsFocus || fg == standaloneChatForm.Handle;
        }

        private async Task OpenStandaloneChatAsync(string channelId)
        {
            string safeCh = string.IsNullOrWhiteSpace(channelId) ? "group:all" : channelId.Trim();
            if (IsDisposed || string.IsNullOrWhiteSpace(coreOrigin)) return;

            string url = string.Format(
                CultureInfo.InvariantCulture,
                "{0}/?standaloneChat=1&channelId={1}",
                coreOrigin,
                Uri.EscapeDataString(safeCh));

            if (sharedWebViewEnv == null)
            {
                OpenUrlInDefaultBrowser(url);
                return;
            }

            DismissChatToast();
            StopTaskbarFlash();

            if (standaloneChatForm == null || standaloneChatForm.IsDisposed)
            {
                standaloneChatForm = new StandaloneChildWebForm(
                    this,
                    sharedWebViewEnv,
                    "花花聊天",
                    new Size(1080, 760),
                    new Size(840, 640),
                    true,
                    Icon,
                    "HuahuaToolboxV6.StandaloneChat");
                standaloneChatForm.Owner = null;
                standaloneChatForm.ShowInTaskbar = true;
                await standaloneChatForm.NavigateOrSwitchChannelAsync(url, safeCh);
                standaloneChatForm.Show();
            }
            else
            {
                standaloneChatForm.Owner = null;
                standaloneChatForm.ShowInTaskbar = true;
                standaloneChatForm.Text = "花花聊天";
                if (!standaloneChatForm.Visible) standaloneChatForm.Show();
                if (standaloneChatForm.WindowState == FormWindowState.Minimized)
                {
                    standaloneChatForm.WindowState = FormWindowState.Normal;
                }
                standaloneChatForm.BringToFront();
                standaloneChatForm.Activate();
                await standaloneChatForm.NavigateOrSwitchChannelAsync(url, safeCh);
            }
        }

        private async Task OpenDetachedToolAsync(string toolId, string title, string subQuery = "")
        {
            if (IsDisposed || string.IsNullOrWhiteSpace(coreOrigin)) return;
            string safeTool = string.IsNullOrWhiteSpace(toolId) ? "home" : toolId.Trim();
            if (safeTool == "huahua-edit" || safeTool == "codex-edit" || safeTool == "drama-roughcut")
            {
                PostNativeAppLaunch("huahua-cut", NativeAppsLauncher.LaunchHuahuaCut(this, AppDomain.CurrentDomain.BaseDirectory));
                return;
            }
            bool isStandaloneCanvas =
                string.Equals(safeTool, "yingce-collab-canvas", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(safeTool, "collab-canvas", StringComparison.OrdinalIgnoreCase);

            string winTitle;
            if (isStandaloneCanvas)
            {
                winTitle = string.IsNullOrWhiteSpace(title)
                    ? "花花画布 · AI 漫剧与影视无限画布"
                    : title.Trim();
            }
            else
            {
                winTitle = string.IsNullOrWhiteSpace(title)
                    ? ("花花工具箱 · " + safeTool)
                    : ("花花工具箱 · " + title.Trim());
            }

            string url = isStandaloneCanvas
                ? string.Format(CultureInfo.InvariantCulture, "{0}/canvas/?standaloneCanvas=1", coreOrigin)
                : string.Format(
                    CultureInfo.InvariantCulture,
                    "{0}/?tool={1}&detached=1",
                    coreOrigin,
                    Uri.EscapeDataString(safeTool));
            string cleanSub = (subQuery ?? "").Trim().TrimStart('?', '&');
            if (!string.IsNullOrEmpty(cleanSub))
            {
                url = url + "&" + cleanSub;
            }

            if (sharedWebViewEnv == null)
            {
                OpenUrlInDefaultBrowser(url);
                return;
            }

            StandaloneChildWebForm existing;
            if (detachedToolForms.TryGetValue(safeTool, out existing) && existing != null && !existing.IsDisposed)
            {
                if (!existing.Visible) existing.Show();
                if (existing.WindowState == FormWindowState.Minimized) existing.WindowState = FormWindowState.Normal;
                existing.BringToFront();
                existing.Activate();
                if (!string.IsNullOrEmpty(cleanSub))
                {
                    await existing.NavigateOrSwitchChannelAsync(url, "");
                }
                return;
            }

            Size initialSize = isStandaloneCanvas ? new Size(1440, 900) : new Size(1280, 840);
            var child = new StandaloneChildWebForm(
                this,
                sharedWebViewEnv,
                winTitle,
                initialSize,
                new Size(900, 620),
                false,
                Icon,
                "");
            child.FormClosed += delegate { detachedToolForms.Remove(safeTool); };
            detachedToolForms[safeTool] = child;
            await child.NavigateOrSwitchChannelAsync(url, "");
            child.Show();
        }

        private string lastChatToastKey = "";
        private DateTime lastChatToastAtUtc = DateTime.MinValue;

        private void ShowNonActivatingChatToast(string title, string preview, string channelId, string themeId)
        {
            if (IsDisposed || !IsHandleCreated) return;
            if (IsStandaloneChatForeground()) return;

            // 主窗口与独立聊天窗口会同时上报同一条消息：5 秒内相同内容只弹一次
            string toastKey = (title ?? "") + "\n" + (preview ?? "");
            DateTime nowUtc = DateTime.UtcNow;
            if (string.Equals(toastKey, lastChatToastKey, StringComparison.Ordinal) && (nowUtc - lastChatToastAtUtc).TotalSeconds < 5)
            {
                return;
            }
            lastChatToastKey = toastKey;
            lastChatToastAtUtc = nowUtc;

            DismissChatToast();
            var toast = new ChatToastForm(
                title,
                preview,
                themeId,
                delegate { ObserveTask(OpenStandaloneChatAsync(channelId)); });
            activeChatToast = toast;
            toast.FormClosed += delegate
            {
                if (ReferenceEquals(activeChatToast, toast))
                {
                    activeChatToast = null;
                }
            };
            toast.Show();
        }

        private void DismissChatToast()
        {
            var toast = activeChatToast;
            activeChatToast = null;
            if (toast != null)
            {
                try
                {
                    if (!toast.IsDisposed) toast.Close();
                    toast.Dispose();
                }
                catch { }
            }
        }

        private void DisposeChildWindows()
        {
            var chatWin = standaloneChatForm;
            standaloneChatForm = null;
            if (chatWin != null)
            {
                try
                {
                    if (!chatWin.IsDisposed) chatWin.Close();
                    chatWin.Dispose();
                }
                catch { }
            }

            var adminWin = standaloneAdminForm;
            standaloneAdminForm = null;
            if (adminWin != null)
            {
                try
                {
                    if (!adminWin.IsDisposed) adminWin.Close();
                    adminWin.Dispose();
                }
                catch { }
            }

            var list = new List<StandaloneChildWebForm>(detachedToolForms.Values);
            foreach (StandaloneChildWebForm kv in list)
            {
                try
                {
                    if (kv != null && !kv.IsDisposed) kv.Close();
                    if (kv != null) kv.Dispose();
                }
                catch { }
            }
            detachedToolForms.Clear();
        }

        private bool IsShellWindowForeground()
        {
            if (IsDisposed || !IsHandleCreated) return true;
            if (WindowState == FormWindowState.Minimized) return false;
            IntPtr fg = GetForegroundWindow();
            return ContainsFocus || fg == Handle || (webView != null && webView.IsHandleCreated && fg == webView.Handle);
        }

        private void TriggerTaskbarFlashIfBackground(string badgeText)
        {
            if (IsDisposed || !IsHandleCreated || IsShellWindowForeground()) return;

            string titleBase = string.IsNullOrEmpty(baseWindowTitle) ? DefaultWindowTitle : baseWindowTitle;
            if (!string.IsNullOrWhiteSpace(badgeText))
            {
                Text = "🔔 " + badgeText + " · " + titleBase;
            }
            else if (!Text.StartsWith("🔔", StringComparison.Ordinal))
            {
                Text = "🔔 [新消息] " + titleBase;
            }

            if (taskbarFlashing) return;
            var info = new FLASHWINFO
            {
                cbSize = (uint)Marshal.SizeOf(typeof(FLASHWINFO)),
                hwnd = Handle,
                dwFlags = FLASHW_TRAY | FLASHW_TIMERNOFG,
                uCount = 0,
                dwTimeout = 0
            };
            FlashWindowEx(ref info);
            taskbarFlashing = true;
        }

        private void StopTaskbarFlash()
        {
            string titleBase = string.IsNullOrEmpty(baseWindowTitle) ? DefaultWindowTitle : baseWindowTitle;
            if (Text != titleBase)
            {
                Text = titleBase;
            }
            if (IsDisposed || !IsHandleCreated)
            {
                taskbarFlashing = false;
                return;
            }
            var info = new FLASHWINFO
            {
                cbSize = (uint)Marshal.SizeOf(typeof(FLASHWINFO)),
                hwnd = Handle,
                dwFlags = FLASHW_STOP,
                uCount = 0,
                dwTimeout = 0
            };
            FlashWindowEx(ref info);
            taskbarFlashing = false;
        }

        private static string ResolveCoreEnginePath(string baseDir)
        {
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "core-engine.exe"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "build", "bin", "core-engine.exe"))
            };
            foreach (string c in candidates)
            {
                if (File.Exists(c)) return c;
            }
            throw new FileNotFoundException("未找到 core-engine.exe，请先执行构建脚本。");
        }

        private static string ResolveWebAssetsPath(string baseDir)
        {
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "ui"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "apps", "workspace-web")),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "workspace-web")),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "apps", "workspace-web"))
            };
            foreach (string c in candidates)
            {
                if (File.Exists(Path.Combine(c, "index.html"))) return c;
            }
            throw new DirectoryNotFoundException("未找到前端资源目录 apps/workspace-web 或 ui。");
        }

        private static string ResolveSplashAssetsPath(string baseDir)
        {
            string root = baseDir ?? "";
            string[] candidates = new[]
            {
                Path.Combine(root, "ui", "splash"),
                Path.Combine(root, "splash"),
                Path.GetFullPath(Path.Combine(root, "..", "..", "apps", "workspace-web", "splash")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "apps", "huahua-splash")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "workspace-web", "splash")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "..", "apps", "workspace-web", "splash")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "..", "apps", "huahua-splash"))
            };
            foreach (string c in candidates)
            {
                try
                {
                    if (File.Exists(Path.Combine(c, "dots.html"))) return c;
                }
                catch { }
            }
            return "";
        }

        internal static bool IsHuahuaEditStandaloneLaunch(string[] args)
        {
            if (HasSwitchArg(args, "--huahua-edit-only") || HasSwitchArg(args, "--edit-only"))
            {
                return true;
            }
            string envMode = Environment.GetEnvironmentVariable("HUAHUA_EDIT_ONLY");
            if (string.Equals(envMode, "1", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(envMode, "true", StringComparison.OrdinalIgnoreCase))
            {
                return true;
            }
            try
            {
                string exeName = Path.GetFileNameWithoutExtension(Application.ExecutablePath) ?? "";
                if (string.Equals(exeName, "HuahuaEdit", StringComparison.OrdinalIgnoreCase))
                {
                    return true;
                }
            }
            catch { }
            return false;
        }

        internal static bool IsHuahuaAdminStandaloneLaunch(string[] args)
        {
            if (HasSwitchArg(args, "--huahua-admin-only") || HasSwitchArg(args, "--admin-only"))
            {
                return true;
            }
            string envMode = Environment.GetEnvironmentVariable("HUAHUA_ADMIN_ONLY");
            if (string.Equals(envMode, "1", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(envMode, "true", StringComparison.OrdinalIgnoreCase))
            {
                return true;
            }
            try
            {
                string exeName = Path.GetFileNameWithoutExtension(Application.ExecutablePath) ?? "";
                if (string.Equals(exeName, "HuahuaAdmin", StringComparison.OrdinalIgnoreCase))
                {
                    return true;
                }
            }
            catch { }
            return false;
        }

        private static bool IsYingceStandaloneLaunch(string[] args)
        {
            if (HasSwitchArg(args, "--canvas") ||
                HasSwitchArg(args, "--huahua-canvas") ||
                HasSwitchArg(args, "--yingce-only") ||
                HasSwitchArg(args, "--yingce"))
            {
                return true;
            }
            string envMode = Environment.GetEnvironmentVariable("HUAHUA_CANVAS_ONLY");
            if (string.IsNullOrWhiteSpace(envMode))
            {
                envMode = Environment.GetEnvironmentVariable("HUAHUA_YINGCE_ONLY");
            }
            if (string.Equals(envMode, "1", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(envMode, "true", StringComparison.OrdinalIgnoreCase))
            {
                return true;
            }
            try
            {
                string exeName = Path.GetFileNameWithoutExtension(Application.ExecutablePath) ?? "";
                if (exeName.IndexOf("Canvas", StringComparison.OrdinalIgnoreCase) >= 0 ||
                    exeName.IndexOf("Yingce", StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    return true;
                }
            }
            catch { }
            return false;
        }

        private static string ResolveToolArg(string[] args)
        {
            if (args == null) return null;
            for (int i = 0; i < args.Length - 1; i++)
            {
                if (string.Equals(args[i], "--tool", StringComparison.OrdinalIgnoreCase))
                {
                    return args[i + 1];
                }
            }
            return null;
        }

        private static bool HasSwitchArg(string[] args, string flagName)
        {
            if (args == null) return false;
            for (int i = 0; i < args.Length; i++)
            {
                if (string.Equals(args[i], flagName, StringComparison.OrdinalIgnoreCase))
                    return true;
            }
            return false;
        }

        private static string ResolveRemoteUrlArg(string[] args)
        {
            if (args == null) return null;
            for (int i = 0; i < args.Length - 1; i++)
            {
                if (string.Equals(args[i], "--remote-url", StringComparison.OrdinalIgnoreCase) ||
                    string.Equals(args[i], "--server-url", StringComparison.OrdinalIgnoreCase))
                {
                    return args[i + 1];
                }
            }
            return null;
        }

        private static string ResolveMachineIdArg(string[] args)
        {
            if (args == null) return null;
            for (int i = 0; i < args.Length - 1; i++)
            {
                if (string.Equals(args[i], "--machine-id", StringComparison.OrdinalIgnoreCase))
                {
                    return args[i + 1];
                }
            }
            return null;
        }

        private void AppendCoreLogLine(string streamTag, string line)
        {
            if (string.IsNullOrEmpty(line)) return;
            string dataRoot = activeDataRoot;
            if (string.IsNullOrWhiteSpace(dataRoot)) return;
            try
            {
                lock (coreLogLock)
                {
                    string logPath = Path.Combine(dataRoot, "core-engine.log");
                    coreLogLinesWritten++;
                    if ((coreLogLinesWritten & 63) == 0 && File.Exists(logPath))
                    {
                        var fi = new FileInfo(logPath);
                        if (fi.Length > 2 * 1024 * 1024)
                        {
                            string bakPath = logPath + ".1";
                            if (File.Exists(bakPath)) File.Delete(bakPath);
                            File.Move(logPath, bakPath);
                        }
                    }
                    string entry = string.Format(
                        CultureInfo.InvariantCulture,
                        "[{0}][{1}] {2}{3}",
                        DateTime.UtcNow.ToString("yyyy-MM-dd HH:mm:ss.fff", CultureInfo.InvariantCulture),
                        streamTag,
                        line,
                        Environment.NewLine);
                    File.AppendAllText(logPath, entry, new UTF8Encoding(false));
                }
            }
            catch { }
        }

        private void StopCoreProcess()
        {
            var stdin = coreStdin;
            coreStdin = null;
            if (stdin != null)
            {
                try { stdin.Close(); stdin.Dispose(); } catch { }
            }

            var proc = coreProcess;
            coreProcess = null;
            if (proc == null) return;
            try
            {
                try { proc.CancelOutputRead(); } catch { }
                try { proc.CancelErrorRead(); } catch { }
                if (!proc.HasExited && !proc.WaitForExit(1500))
                {
                    try { proc.Kill(); } catch { }
                }
            }
            catch { }
            finally
            {
                try { proc.Dispose(); } catch { }
            }
        }
    }

    /// <summary>
    /// Standalone taskbar window for "花花聊天", "花花后台" (warm-white fallback),
    /// or any detached workspace tool ("🗗 独立窗口打开").
    /// </summary>
    internal sealed class StandaloneChildWebForm : Form
    {
        private readonly StudioShellForm ownerShell;
        private readonly CoreWebView2Environment webEnv;
        private readonly WebView2 childWebView = new WebView2 { Dock = DockStyle.Fill };
        private readonly bool hideInsteadOfClose;
        private readonly string appUserModelId;
        private bool initialized;

        public StandaloneChildWebForm(
            StudioShellForm owner,
            CoreWebView2Environment env,
            string windowTitle,
            Size initialSize,
            Size minSize,
            bool hideOnUserClose,
            Icon appIcon,
            string explicitAppUserModelId,
            bool warmWhiteBackground = false)
        {
            ownerShell = owner;
            webEnv = env;
            hideInsteadOfClose = hideOnUserClose;
            appUserModelId = explicitAppUserModelId ?? "";

            Rectangle wa = Screen.FromPoint(Cursor.Position).WorkingArea;
            if (wa.Width <= 0 || wa.Height <= 0)
            {
                wa = Screen.PrimaryScreen != null ? Screen.PrimaryScreen.WorkingArea : new Rectangle(0, 0, 1440, 900);
            }
            int clampedW = Math.Max(640, Math.Min(initialSize.Width, wa.Width - 36));
            int clampedH = Math.Max(480, Math.Min(initialSize.Height, wa.Height - 36));
            int clampedMinW = Math.Min(minSize.Width, clampedW);
            int clampedMinH = Math.Min(minSize.Height, clampedH);

            Color surfaceColor = warmWhiteBackground
                ? Color.FromArgb(255, 250, 248, 244)
                : Color.FromArgb(255, 16, 15, 20);

            Owner = null;
            Text = windowTitle;
            StartPosition = FormStartPosition.CenterScreen;
            Size = new Size(clampedW, clampedH);
            MinimumSize = new Size(clampedMinW, clampedMinH);
            ShowInTaskbar = true;
            BackColor = surfaceColor;
            childWebView.DefaultBackgroundColor = surfaceColor;
            if (appIcon != null) Icon = appIcon;

            Controls.Add(childWebView);

            FormClosing += delegate(object s, FormClosingEventArgs e)
            {
                // Closing standalone chat/admin ONLY hides back to main shell and NEVER exits the toolbox!
                if (hideInsteadOfClose && !ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                {
                    e.Cancel = true;
                    Hide();
                }
            };
        }

        [DllImport("dwmapi.dll")]
        private static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            if (!string.IsNullOrEmpty(appUserModelId))
            {
                Win32AppUserModelId.TrySetWindowAppUserModelId(Handle, appUserModelId);
            }
            ApplyCaptionAppearance(ownerShell != null && ownerShell.IsDarkAppearance);
        }

        /// <summary>6.9.6：独立窗口系统标题栏跟随花花外观（浅色暖白 / 深色），不再是刺眼的默认白边。</summary>
        public void ApplyCaptionAppearance(bool isDark)
        {
            if (IsDisposed || !IsHandleCreated) return;
            try
            {
                int darkFlag = isDark ? 1 : 0;
                DwmSetWindowAttribute(Handle, 20, ref darkFlag, sizeof(int));
                int captionColor = isDark ? 0x001B1311 : 0x00F2F8FD;
                int textColor = isDark ? 0x00EBF2F5 : 0x0017212B;
                int borderColor = isDark ? 0x00382B26 : 0x00D6E6F2;
                DwmSetWindowAttribute(Handle, 35, ref captionColor, sizeof(int));
                DwmSetWindowAttribute(Handle, 36, ref textColor, sizeof(int));
                DwmSetWindowAttribute(Handle, 34, ref borderColor, sizeof(int));
            }
            catch { }
        }

        public bool OwnsCoreWebView(CoreWebView2 core)
        {
            return core != null && !IsDisposed && childWebView != null && !childWebView.IsDisposed &&
                   ReferenceEquals(childWebView.CoreWebView2, core);
        }

        public async Task NavigateOrSwitchChannelAsync(string targetUrl, string channelId)
        {
            if (IsDisposed) return;
            if (!initialized)
            {
                await childWebView.EnsureCoreWebView2Async(webEnv);
                await ownerShell.ConfigureWebViewBridgeAsync(childWebView.CoreWebView2);
                initialized = true;
                childWebView.CoreWebView2.Navigate(targetUrl);
                return;
            }
            if (childWebView.CoreWebView2 == null) return;
            if (!string.IsNullOrWhiteSpace(channelId))
            {
                var payloadObj = new Dictionary<string, object>
                {
                    { "type", "switch_chat_channel" },
                    { "channelId", channelId }
                };
                childWebView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payloadObj));
            }
            else
            {
                childWebView.CoreWebView2.Navigate(targetUrl);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                childWebView.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Bottom-right 470x160 non-activating chat notification card (WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW),
    /// 1:1 matching v5.6.12 ChatToastForm without stealing keyboard/canvas focus.
    /// </summary>
    internal sealed class ChatToastForm : Form
    {
        private const int WS_EX_NOACTIVATE = 0x08000000;
        private const int WS_EX_TOOLWINDOW = 0x00000080;

        private readonly string headerTitle;
        private readonly string messagePreview;
        private readonly Action openChatCallback;
        private readonly Timer autoDismissTimer = new Timer { Interval = 18000 };
        private readonly Rectangle closeRect = new Rectangle(430, 14, 26, 26);
        private readonly Rectangle actionPillRect = new Rectangle(322, 114, 128, 30);
        private bool hoverClose;
        private bool hoverAction;

        private Color bgCard;
        private Color borderCol;
        private Color titleCol;
        private Color bodyCol;
        private Color accentBg;
        private Color accentFg;

        public ChatToastForm(string title, string preview, string themeId, Action onOpenChat)
        {
            headerTitle = string.IsNullOrWhiteSpace(title) ? "💬 花花即时聊天" : title.Trim();
            messagePreview = string.IsNullOrWhiteSpace(preview) ? "收到一条新消息，点击查看详情" : preview.Trim();
            openChatCallback = onOpenChat;

            ApplyToastPalette(themeId);

            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            DoubleBuffered = true;
            StartPosition = FormStartPosition.Manual;
            Size = new Size(470, 160);

            Rectangle workArea = Screen.PrimaryScreen != null
                ? Screen.PrimaryScreen.WorkingArea
                : new Rectangle(0, 0, 1440, 900);
            Location = new Point(Math.Max(20, workArea.Right - Width - 22), Math.Max(20, workArea.Bottom - Height - 22));
            ApplyRoundedRegion(20);

            autoDismissTimer.Tick += delegate
            {
                autoDismissTimer.Stop();
                if (!IsDisposed) Close();
            };
            Shown += delegate { autoDismissTimer.Start(); };

            MouseMove += delegate(object s, MouseEventArgs e)
            {
                bool hc = closeRect.Contains(e.Location);
                bool ha = actionPillRect.Contains(e.Location);
                Cursor = (hc || ha) ? Cursors.Hand : Cursors.Default;
                if (hc != hoverClose || ha != hoverAction)
                {
                    hoverClose = hc;
                    hoverAction = ha;
                    Invalidate();
                }
            };
            MouseLeave += delegate
            {
                if (hoverClose || hoverAction)
                {
                    hoverClose = false;
                    hoverAction = false;
                    Invalidate();
                }
            };
            MouseClick += delegate(object s, MouseEventArgs e)
            {
                if (e.Button != MouseButtons.Left) return;
                if (closeRect.Contains(e.Location))
                {
                    Close();
                    return;
                }
                Close();
                if (openChatCallback != null) openChatCallback();
            };
        }

        protected override bool ShowWithoutActivation
        {
            get { return true; }
        }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                cp.ExStyle |= WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW;
                return cp;
            }
        }

        private void ApplyRoundedRegion(int radius)
        {
            Region oldRegion = Region;
            using (GraphicsPath path = CreateRoundedPath(new Rectangle(0, 0, Width, Height), radius))
            {
                Region = new Region(path);
            }
            if (oldRegion != null)
            {
                oldRegion.Dispose();
            }
        }

        private static GraphicsPath CreateRoundedPath(Rectangle rect, int radius)
        {
            var path = new GraphicsPath();
            int d = radius * 2;
            path.AddArc(rect.X, rect.Y, d, d, 180, 90);
            path.AddArc(rect.Right - d, rect.Y, d, d, 270, 90);
            path.AddArc(rect.Right - d, rect.Bottom - d, d, d, 0, 90);
            path.AddArc(rect.X, rect.Bottom - d, d, d, 90, 90);
            path.CloseFigure();
            return path;
        }

        private void ApplyToastPalette(string theme)
        {
            string key = (theme ?? "").Trim().ToLowerInvariant();
            switch (key)
            {
                case "dark":
                    bgCard = Color.FromArgb(26, 31, 41);
                    borderCol = Color.FromArgb(62, 76, 98);
                    titleCol = Color.FromArgb(242, 246, 252);
                    bodyCol = Color.FromArgb(186, 198, 214);
                    accentBg = Color.FromArgb(30, 119, 82);
                    accentFg = Color.White;
                    break;
                case "warm":
                    bgCard = Color.FromArgb(255, 250, 238);
                    borderCol = Color.FromArgb(228, 198, 138);
                    titleCol = Color.FromArgb(58, 42, 18);
                    bodyCol = Color.FromArgb(106, 82, 46);
                    accentBg = Color.FromArgb(196, 122, 28);
                    accentFg = Color.White;
                    break;
                case "slate":
                    bgCard = Color.FromArgb(244, 247, 251);
                    borderCol = Color.FromArgb(196, 208, 222);
                    titleCol = Color.FromArgb(30, 41, 59);
                    bodyCol = Color.FromArgb(71, 85, 105);
                    accentBg = Color.FromArgb(59, 108, 172);
                    accentFg = Color.White;
                    break;
                case "purple":
                    bgCard = Color.FromArgb(250, 246, 255);
                    borderCol = Color.FromArgb(210, 192, 238);
                    titleCol = Color.FromArgb(49, 28, 78);
                    bodyCol = Color.FromArgb(92, 68, 126);
                    accentBg = Color.FromArgb(118, 74, 188);
                    accentFg = Color.White;
                    break;
                default:
                    bgCard = Color.FromArgb(244, 251, 246);
                    borderCol = Color.FromArgb(174, 214, 188);
                    titleCol = Color.FromArgb(20, 44, 30);
                    bodyCol = Color.FromArgb(58, 86, 68);
                    accentBg = Color.FromArgb(30, 119, 82);
                    accentFg = Color.White;
                    break;
            }
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            base.OnPaint(e);
            Graphics g = e.Graphics;
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.TextRenderingHint = TextRenderingHint.ClearTypeGridFit;

            using (var bgBrush = new SolidBrush(bgCard))
            {
                g.FillRectangle(bgBrush, ClientRectangle);
            }
            using (GraphicsPath borderPath = CreateRoundedPath(new Rectangle(1, 1, Width - 3, Height - 3), 19))
            using (var borderPen = new Pen(borderCol, 1.6f))
            {
                g.DrawPath(borderPen, borderPath);
            }

            using (var dotBrush = new SolidBrush(Color.FromArgb(7, 181, 105)))
            {
                g.FillEllipse(dotBrush, 20, 20, 10, 10);
            }
            using (var titleFont = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Bold))
            using (var titleBrush = new SolidBrush(titleCol))
            using (var sfTitle = new StringFormat { Trimming = StringTrimming.EllipsisCharacter, FormatFlags = StringFormatFlags.NoWrap })
            {
                var titleRect = new RectangleF(38, 14, 384, 24);
                g.DrawString(headerTitle, titleFont, titleBrush, titleRect, sfTitle);
            }

            if (hoverClose)
            {
                using (var closeHoverBrush = new SolidBrush(Color.FromArgb(36, 128, 128, 128)))
                {
                    g.FillEllipse(closeHoverBrush, closeRect);
                }
            }
            using (var closeFont = new Font("Segoe UI Symbol", 9.5f, FontStyle.Bold))
            using (var closeBrush = new SolidBrush(bodyCol))
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("✕", closeFont, closeBrush, closeRect, sfCenter);
            }

            using (var bodyFont = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Regular))
            using (var bodyBrush = new SolidBrush(bodyCol))
            using (var sfBody = new StringFormat { Trimming = StringTrimming.EllipsisCharacter })
            {
                var bodyRect = new RectangleF(20, 48, 430, 56);
                g.DrawString(messagePreview, bodyFont, bodyBrush, bodyRect, sfBody);
            }

            using (var subFont = new Font("Microsoft YaHei UI", 8.5f, FontStyle.Regular))
            using (var subBrush = new SolidBrush(Color.FromArgb(165, bodyCol)))
            {
                g.DrawString("不抢焦点静默提醒 · 18秒自动收起", subFont, subBrush, new PointF(20, 121));
            }

            using (GraphicsPath pillPath = CreateRoundedPath(actionPillRect, 15))
            using (var pillBrush = new SolidBrush(hoverAction ? ControlPaint.Light(accentBg, 0.12f) : accentBg))
            {
                g.FillPath(pillBrush, pillPath);
            }
            using (var actFont = new Font("Microsoft YaHei UI", 9f, FontStyle.Bold))
            using (var actBrush = new SolidBrush(accentFg))
            using (var sfPill = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("点击进入聊天  ›", actFont, actBrush, actionPillRect, sfPill);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                autoDismissTimer.Dispose();
                if (Region != null)
                {
                    Region.Dispose();
                    Region = null;
                }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Double-buffered Huahua Stardust Night (#140916) startup pre-warm splash rendered natively
    /// while core-engine and WebView2 initialize in parallel (zero flash handoff into WebGL stardust splash).
    /// </summary>
    internal sealed class WarmBootSplashPanel : Control
    {
        private readonly Timer animTimer;
        private Image catImage;
        private Color lidColor = Color.FromArgb(255, 240, 178, 104);
        private string statusText = "正在启动…";
        private bool isError;
        private int tickCount;

        public string StatusText
        {
            get { return statusText; }
            set
            {
                statusText = value != null ? value : "";
                isError = false;
                Invalidate();
            }
        }

        public WarmBootSplashPanel(string baseDir)
        {
            SetStyle(
                ControlStyles.AllPaintingInWmPaint |
                ControlStyles.UserPaint |
                ControlStyles.OptimizedDoubleBuffer |
                ControlStyles.ResizeRedraw,
                true);
            BackColor = WarmCream;
            catImage = TryLoadStardustCatImage(baseDir);
            lidColor = SampleLidColor(catImage);

            animTimer = new Timer { Interval = 28 };
            animTimer.Tick += delegate
            {
                if (IsDisposed || !Visible) return;
                tickCount++;
                Invalidate();
            };
            VisibleChanged += delegate
            {
                if (Visible && !isError)
                {
                    animTimer.Start();
                }
                else
                {
                    animTimer.Stop();
                }
            };
            animTimer.Start();
        }

        public void SetErrorState(string message)
        {
            isError = true;
            statusText = message != null ? message : "启动遇到问题";
            animTimer.Stop();
            Invalidate();
        }

        public void StopAnimation()
        {
            animTimer.Stop();
        }

        private static Color SampleLidColor(Image img)
        {
            var bmp = img as Bitmap;
            if (bmp == null || bmp.Width < 64 || bmp.Height < 64) return Color.FromArgb(255, 240, 178, 104);
            try
            {
                float sx = bmp.Width / 256f;
                float sy = bmp.Height / 256f;
                Color c = bmp.GetPixel((int)(82 * sx), (int)(100 * sy));
                if (c.A < 200) return Color.FromArgb(255, 240, 178, 104);
                return Color.FromArgb(255, c.R, c.G, c.B);
            }
            catch
            {
                return Color.FromArgb(255, 240, 178, 104);
            }
        }

        private static Image TryLoadStardustCatImage(string baseDir)
        {
            string root = baseDir ?? "";
            string[] candidates = new[]
            {
                Path.Combine(root, "ui", "brand", "huahua-face-cut-256.png"),
                Path.Combine(root, "brand", "huahua-face-cut-256.png"),
                Path.GetFullPath(Path.Combine(root, "..", "..", "apps", "workspace-web", "brand", "huahua-face-cut-256.png")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "workspace-web", "brand", "huahua-face-cut-256.png")),
                Path.Combine(root, "ui", "brand", "huahua-logo-256.png"),
                Path.Combine(root, "brand", "huahua-logo-256.png"),
                Path.GetFullPath(Path.Combine(root, "..", "..", "apps", "workspace-web", "brand", "huahua-logo-256.png")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "workspace-web", "brand", "huahua-logo-256.png")),
                Path.Combine(root, "ui", "splash", "assets", "dots2.jpg"),
                Path.Combine(root, "splash", "assets", "dots2.jpg"),
                Path.GetFullPath(Path.Combine(root, "..", "..", "apps", "workspace-web", "splash", "assets", "dots2.jpg")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "apps", "huahua-splash", "assets", "dots2.jpg")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "apps", "workspace-ui", "public", "splash", "assets", "dots2.jpg")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "workspace-web", "splash", "assets", "dots2.jpg")),
                Path.GetFullPath(Path.Combine(root, "..", "..", "..", "..", "..", "apps", "workspace-web", "splash", "assets", "dots2.jpg"))
            };
            foreach (string path in candidates)
            {
                try
                {
                    if (!File.Exists(path)) continue;
                    byte[] bytes = File.ReadAllBytes(path);
                    using (var ms = new MemoryStream(bytes))
                    using (Image raw = Image.FromStream(ms))
                    {
                        return new Bitmap(raw);
                    }
                }
                catch { }
            }
            return null;
        }

        // 暖白首屏（v6.9.5）：奶油暖白底 + 柔和金橙光晕 + 花花品牌徽标 + 金色进度条，与工作台浅色外观完全一致，首次打开不再出现深色闪屏。
        internal static readonly Color WarmCream = Color.FromArgb(255, 255, 252, 246);

        // 星点夜空底色：与网页里的花花星点开屏动画同色，网页接管时不闪屏。
        internal static readonly Color StardustNight = Color.FromArgb(255, 20, 9, 22);
        private bool stardust;
        private float[] starX, starY, starR, starPhase;

        /// <summary>主窗口用星点夜空启动页（随后无缝衔接网页里的星点开屏动画）。</summary>
        public bool Stardust
        {
            get { return stardust; }
            set
            {
                stardust = value;
                BackColor = value ? StardustNight : WarmCream;
                Invalidate();
            }
        }

        private void EnsureStars()
        {
            if (starX != null) return;
            var rnd = new Random(20260512);
            int n = 320;
            starX = new float[n]; starY = new float[n]; starR = new float[n]; starPhase = new float[n];
            for (int i = 0; i < n; i++)
            {
                starX[i] = (float)rnd.NextDouble();
                starY[i] = (float)rnd.NextDouble();
                starR[i] = 0.6f + (float)(rnd.NextDouble() * rnd.NextDouble()) * 2.2f;
                starPhase[i] = (float)(rnd.NextDouble() * Math.PI * 2);
            }
        }

        private void PaintStardust(Graphics g, int w, int h)
        {
            g.Clear(StardustNight);
            if (w <= 0 || h <= 0) return;
            EnsureStars();
            DrawSoftGlow(g, w * 0.5f, h * 0.46f, Math.Max(w, h) * 0.42f, Color.FromArgb(40, 255, 170, 90));
            float t = tickCount * 0.028f;
            float fadeIn = (float)Math.Min(1.0, t / 0.8);
            for (int i = 0; i < starX.Length; i++)
            {
                double tw = 0.55 + 0.45 * Math.Sin(t * 2.2 + starPhase[i]);
                int a = (int)(235 * tw * fadeIn);
                if (a <= 4) continue;
                float r = starR[i];
                using (var b = new SolidBrush(Color.FromArgb(a, 255, 214, 160)))
                {
                    g.FillEllipse(b, starX[i] * w - r, starY[i] * h - r, r * 2f, r * 2f);
                }
            }
            if (isError || !string.IsNullOrEmpty(statusText))
            {
                using (var f = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Regular))
                using (var br = new SolidBrush(isError ? Color.FromArgb(255, 255, 150, 140) : Color.FromArgb(150, 255, 226, 190)))
                using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                {
                    g.DrawString(statusText, f, br, new RectangleF(24f, h - 70f, w - 48f, 24f), sf);
                }
            }
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.InterpolationMode = InterpolationMode.HighQualityBicubic;
            g.TextRenderingHint = TextRenderingHint.ClearTypeGridFit;

            int w = ClientSize.Width;
            int h = ClientSize.Height;
            if (stardust)
            {
                PaintStardust(g, w, h);
                return;
            }
            g.Clear(WarmCream);
            if (w <= 0 || h <= 0) return;

            float cx = w * 0.5f;
            float cy = h * 0.5f - 28f;

            // 柔和暖金环境光（左上 + 右下两团，呼应工作台背景）
            DrawSoftGlow(g, w * 0.32f, h * 0.18f, Math.Max(w, h) * 0.46f, Color.FromArgb(70, 255, 214, 150));
            DrawSoftGlow(g, w * 0.86f, h * 0.92f, Math.Max(w, h) * 0.34f, Color.FromArgb(46, 255, 190, 140));

            // 小猫头开机动画：弹入 → 周期小跳（挤压拉伸）→ 歪头 → 眨眼
            float t = tickCount * 0.028f; // 秒
            float headSize = 150f;
            float baseY = cy - 34f;

            float popIn = isError ? 1f : (float)Math.Min(1.0, t / 0.55);
            float popScale = isError ? 1f : (float)EaseOutBack(popIn);
            float hopY = 0f, squashX = 1f, squashY = 1f;
            if (!isError && t > 0.6f)
            {
                float cycle = (t - 0.6f) % 1.6f;
                if (cycle < 0.12f)
                {
                    float k = cycle / 0.12f; // 起跳前蹲
                    squashX = 1f + 0.08f * (float)Math.Sin(k * Math.PI);
                    squashY = 1f - 0.08f * (float)Math.Sin(k * Math.PI);
                }
                else if (cycle < 0.56f)
                {
                    float k = (cycle - 0.12f) / 0.44f; // 腾空
                    hopY = -22f * (float)Math.Sin(k * Math.PI);
                    squashX = 1f - 0.04f * (float)Math.Sin(k * Math.PI);
                    squashY = 1f + 0.05f * (float)Math.Sin(k * Math.PI);
                }
                else if (cycle < 0.68f)
                {
                    float k = (cycle - 0.56f) / 0.12f; // 落地回弹
                    squashX = 1f + 0.06f * (float)Math.Sin(k * Math.PI);
                    squashY = 1f - 0.06f * (float)Math.Sin(k * Math.PI);
                }
            }
            float tilt = isError ? 0f : (float)(Math.Sin(t * 1.9) * 5.0);

            // 地面阴影：跳得越高越小越淡
            float shadowK = 1f + hopY / 60f;
            float shW = headSize * 0.62f * shadowK * popScale;
            float shH = 12f * shadowK * popScale;
            using (var shBrush = new SolidBrush(Color.FromArgb((int)(46 * shadowK), 150, 96, 30)))
            {
                g.FillEllipse(shBrush, cx - shW * 0.5f, baseY + headSize * 0.5f + 6f - shH * 0.5f, shW, shH);
            }

            if (catImage != null)
            {
                float drawW = headSize * squashX * popScale;
                float drawH = headSize * squashY * popScale;
                var state = g.Save();
                // 以下巴为支点做挤压与歪头，像小猫在原地蹦
                g.TranslateTransform(cx, baseY + headSize * 0.5f + hopY);
                g.RotateTransform(tilt);
                RectangleF headRect = new RectangleF(-drawW * 0.5f, -drawH, drawW, drawH);
                g.DrawImage(catImage, headRect);

                // 眨眼：每 3.2 秒眨一次，用眼睛上方的毛色画眼皮
                if (!isError && t > 0.8f)
                {
                    float blinkCycle = (t - 0.8f) % 3.2f;
                    float lid = 0f;
                    if (blinkCycle < 0.09f) lid = blinkCycle / 0.09f;
                    else if (blinkCycle < 0.18f) lid = 1f - (blinkCycle - 0.09f) / 0.09f;
                    if (lid > 0.02f)
                    {
                        float sx = drawW / 256f;
                        float sy = drawH / 256f;
                        using (var lidBrush = new SolidBrush(lidColor))
                        using (var lashPen = new Pen(Color.FromArgb(200, 92, 58, 28), Math.Max(1.2f, 2.2f * sx)))
                        {
                            foreach (float ex in new float[] { 82f, 173f })
                            {
                                float eyeW = 46f * sx;
                                float eyeH = 34f * sy;
                                float ecx = -drawW * 0.5f + ex * sx;
                                float ecy = -drawH + 121f * sy;
                                float lidH = eyeH * lid;
                                g.FillEllipse(lidBrush, ecx - eyeW * 0.5f, ecy - eyeH * 0.5f - 2f * sy, eyeW, lidH + 4f * sy);
                                if (lid > 0.85f)
                                {
                                    g.DrawArc(lashPen, ecx - eyeW * 0.42f, ecy - eyeH * 0.2f, eyeW * 0.84f, eyeH * 0.5f, 20f, 140f);
                                }
                            }
                        }
                    }
                }
                g.Restore(state);
            }

            // 跳起时头顶冒出的小爱心
            if (!isError && t > 0.6f)
            {
                float cycle = (t - 0.6f) % 3.2f;
                if (cycle > 0.2f && cycle < 1.4f)
                {
                    float k = (cycle - 0.2f) / 1.2f;
                    int a = (int)(220 * (1f - k));
                    float hx = cx + headSize * 0.42f;
                    float hy = baseY - headSize * 0.5f - 6f - k * 26f;
                    DrawHeart(g, hx, hy, 9f + k * 3f, Color.FromArgb(Math.Max(0, a), 255, 128, 96));
                }
            }

            float cyText = cy + 10f;
            using (var titleFont = new Font("Microsoft YaHei UI", 19f, FontStyle.Bold))
            using (var titleBrush = new SolidBrush(Color.FromArgb(43, 33, 23)))
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("花花工具箱", titleFont, titleBrush, new RectangleF(24f, cyText + 38f, w - 48f, 34f), sfCenter);
            }
            using (var tagFont = new Font("Microsoft YaHei UI", 9f, FontStyle.Regular))
            using (var tagBrush = new SolidBrush(Color.FromArgb(163, 146, 126)))
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("短剧与 AI 漫剧创作工作台", tagFont, tagBrush, new RectangleF(24f, cyText + 70f, w - 48f, 22f), sfCenter);
            }

            using (var subFont = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Regular))
            using (var subBrush = new SolidBrush(isError ? Color.FromArgb(193, 61, 61) : Color.FromArgb(106, 90, 72)))
            using (var sfSub = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Near })
            {
                g.DrawString(statusText, subFont, subBrush, new RectangleF(Math.Max(24f, cx - 320f), cyText + 134f, Math.Min(w - 48f, 640f), 64f), sfSub);
            }

            if (!isError)
            {
                float barW = 200f;
                float barH = 4f;
                float barX = cx - barW * 0.5f;
                float barY = cyText + 114f;
                using (var trackPath = CreateCapsulePath(barX, barY, barW, barH))
                using (var trackBrush = new SolidBrush(Color.FromArgb(255, 255, 239, 217)))
                {
                    g.FillPath(trackBrush, trackPath);
                    g.SetClip(trackPath);
                    float segW = 80f;
                    float travel = barW + segW;
                    float progress = ((tickCount * 4f) % travel) - segW;
                    RectangleF segRect = new RectangleF(barX + progress, barY, segW, barH);
                    using (var grad = new LinearGradientBrush(segRect, Color.FromArgb(0, 250, 154, 31), Color.FromArgb(255, 255, 123, 61), LinearGradientMode.Horizontal))
                    {
                        grad.InterpolationColors = new ColorBlend
                        {
                            Colors = new Color[]
                            {
                                Color.FromArgb(0, 255, 200, 74),
                                Color.FromArgb(255, 255, 176, 56),
                                Color.FromArgb(255, 255, 123, 61),
                                Color.FromArgb(0, 255, 123, 61)
                            },
                            Positions = new float[] { 0f, 0.35f, 0.72f, 1f }
                        };
                        g.FillRectangle(grad, segRect);
                    }
                    g.ResetClip();
                }
            }
        }

        private static double EaseOutBack(double x)
        {
            const double c1 = 1.70158;
            const double c3 = c1 + 1;
            return 1 + c3 * Math.Pow(x - 1, 3) + c1 * Math.Pow(x - 1, 2);
        }

        private static void DrawHeart(Graphics g, float cx, float cy, float size, Color color)
        {
            using (var path = new GraphicsPath())
            {
                float r = size * 0.5f;
                path.AddArc(cx - size, cy - r, size, size, 135f, 225f);
                path.AddArc(cx, cy - r, size, size, 180f, 225f);
                path.AddLine(cx + size * 0.85f, cy + r * 0.6f, cx, cy + size * 1.25f);
                path.CloseFigure();
                using (var b = new SolidBrush(color))
                {
                    g.FillPath(b, path);
                }
            }
        }

        private static void DrawSoftGlow(Graphics g, float x, float y, float r, Color center)
        {
            if (r < 40f) r = 40f;
            using (var path = new GraphicsPath())
            {
                path.AddEllipse(x - r, y - r, r * 2f, r * 2f);
                using (var brush = new PathGradientBrush(path))
                {
                    brush.CenterColor = center;
                    brush.SurroundColors = new Color[] { Color.FromArgb(0, center.R, center.G, center.B) };
                    g.FillEllipse(brush, x - r, y - r, r * 2f, r * 2f);
                }
            }
        }

        private static GraphicsPath CreateRoundedRectPath(float x, float y, float w, float h, float radius)
        {
            var path = new GraphicsPath();
            float d = Math.Min(Math.Min(w, h), radius * 2f);
            path.AddArc(x, y, d, d, 180, 90);
            path.AddArc(x + w - d, y, d, d, 270, 90);
            path.AddArc(x + w - d, y + h - d, d, d, 0, 90);
            path.AddArc(x, y + h - d, d, d, 90, 90);
            path.CloseFigure();
            return path;
        }

        private static GraphicsPath CreateCapsulePath(float x, float y, float w, float h)
        {
            var path = new GraphicsPath();
            float r = h;
            path.AddArc(x, y, r, r, 90, 180);
            path.AddArc(x + w - r, y, r, r, 270, 180);
            path.CloseFigure();
            return path;
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                animTimer.Stop();
                animTimer.Dispose();
                if (catImage != null)
                {
                    catImage.Dispose();
                    catImage = null;
                }
            }
            base.Dispose(disposing);
        }
    }
}
