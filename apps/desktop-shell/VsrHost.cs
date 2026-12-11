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
    /// Diagnostic snapshot of the local AI Video Subtitle Remover (VSR) runtime &amp; models.
    /// </summary>
    internal sealed class VsrProbeInfo
    {
        public bool Available;
        public string LauncherExePath;
        public string ComponentDir;
        public string WorkingExePath;
        public string PythonExePath;
        public string AppRootDir;
        public bool HasPyTorch;
        public bool HasPaddleOCR;
        public bool HasInpaintModels;
        public string Summary;

        public VsrProbeInfo()
        {
            LauncherExePath = "";
            ComponentDir = "";
            WorkingExePath = "";
            PythonExePath = "";
            AppRootDir = "";
            Summary = "";
        }
    }

    /// <summary>
    /// Discovers real 74.4MB vsr-embedded.exe and %LOCALAPPDATA%\HuahuaToolbox\Components\vsr-*
    /// (PyTorch CUDA + PaddleOCR PP-OCRv5 + STTN/ProPainter/LaMa).
    /// Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal static class VsrRuntimeResolver
    {
        public static VsrProbeInfo Probe(string appBaseDir)
        {
            var info = new VsrProbeInfo();
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);

            // 1. Discover launcher exe (74.4MB vsr-embedded.exe)
            var launcherCandidates = new List<string>();
            string linkedVsrHost = RuntimeLinksStore.ReadLink("vsr-host");
            string linkedVsr = RuntimeLinksStore.ReadLink("vsr");
            AddExeCandidates(launcherCandidates, linkedVsrHost);
            AddExeCandidates(launcherCandidates, linkedVsr);

            if (!string.IsNullOrWhiteSpace(appBaseDir))
            {
                launcherCandidates.Add(Path.Combine(appBaseDir, "tools", "vsr-host", "vsr-embedded.exe"));
                try
                {
                    DirectoryInfo d = new DirectoryInfo(appBaseDir);
                    for (int depth = 0; depth < 5 && d != null; depth++, d = d.Parent)
                    {
                        launcherCandidates.Add(Path.Combine(d.FullName, "tools", "vsr-host", "vsr-embedded.exe"));
                    }
                }
                catch { }
            }
            launcherCandidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "vsr-host", "vsr-embedded.exe"));
            launcherCandidates.Add(Path.Combine(RuntimeLinksStore.GetDataRoot(), "tools", "vsr-host", "vsr-embedded.exe"));

            for (int i = 0; i < launcherCandidates.Count; i++)
            {
                string c = launcherCandidates[i];
                try
                {
                    if (!string.IsNullOrWhiteSpace(c) && File.Exists(c))
                    {
                        info.LauncherExePath = Path.GetFullPath(c);
                        break;
                    }
                }
                catch { }
            }

            // 2. Discover AI component runtime directory (vsr-20261013 etc.)
            var compDirCandidates = new List<string>();
            if (!string.IsNullOrWhiteSpace(linkedVsr))
            {
                compDirCandidates.Add(Directory.Exists(linkedVsr) ? linkedVsr : (Path.GetDirectoryName(linkedVsr) ?? ""));
            }
            if (!string.IsNullOrWhiteSpace(linkedVsrHost))
            {
                compDirCandidates.Add(Directory.Exists(linkedVsrHost) ? linkedVsrHost : (Path.GetDirectoryName(linkedVsrHost) ?? ""));
            }

            string compRoot = Path.Combine(localApp, "HuahuaToolbox", "Components");
            if (Directory.Exists(compRoot))
            {
                try
                {
                    string[] dirs = Directory.GetDirectories(compRoot, "vsr-*");
                    Array.Sort(dirs, StringComparer.OrdinalIgnoreCase);
                    Array.Reverse(dirs);
                    for (int i = 0; i < dirs.Length; i++)
                    {
                        compDirCandidates.Add(dirs[i]);
                    }
                }
                catch { }
            }
            compDirCandidates.Add(Path.Combine(RuntimeLinksStore.GetDataRoot(), "runtimes", "vsr"));

            // 2a. Upstream YaoFANGUK/video-subtitle-remover Windows package (gui.py + embedded Python)
            for (int i = 0; i < compDirCandidates.Count && string.IsNullOrEmpty(info.PythonExePath); i++)
            {
                string root = FindQptRoot(compDirCandidates[i], 0);
                if (string.IsNullOrEmpty(root)) continue;
                string py = FindEmbeddedPython(root);
                if (string.IsNullOrEmpty(py)) continue;
                info.AppRootDir = root;
                info.PythonExePath = py;
                info.ComponentDir = root;
                info.HasInpaintModels = Directory.Exists(Path.Combine(root, "backend", "models"));
            }

            for (int i = 0; i < compDirCandidates.Count && string.IsNullOrEmpty(info.PythonExePath); i++)
            {
                string dir = compDirCandidates[i];
                if (string.IsNullOrWhiteSpace(dir) || !Directory.Exists(dir)) continue;
                bool hasBackend = Directory.Exists(Path.Combine(dir, "backend")) ||
                                  Directory.Exists(Path.Combine(dir, "torch")) ||
                                  Directory.Exists(Path.Combine(dir, "paddle"));
                string existingExe = FindWorkingExeInDir(dir);
                if (hasBackend || !string.IsNullOrEmpty(existingExe))
                {
                    info.ComponentDir = Path.GetFullPath(dir);
                    info.WorkingExePath = existingExe;
                    info.HasPyTorch = Directory.Exists(Path.Combine(dir, "torch"));
                    info.HasPaddleOCR = Directory.Exists(Path.Combine(dir, "paddle")) || Directory.Exists(Path.Combine(dir, "paddleocr"));
                    info.HasInpaintModels = Directory.Exists(Path.Combine(dir, "backend", "models")) || Directory.Exists(Path.Combine(dir, "backend"));
                    break;
                }
            }

            // If we found launcher + componentDir, sync/resolve working exe path inside componentDir
            if (string.IsNullOrEmpty(info.WorkingExePath) && !string.IsNullOrEmpty(info.LauncherExePath))
            {
                if (!string.IsNullOrEmpty(info.ComponentDir))
                {
                    info.WorkingExePath = Path.Combine(info.ComponentDir, "vsr-embedded-5.5.38.exe");
                }
                else
                {
                    info.WorkingExePath = info.LauncherExePath;
                }
            }

            info.Available = (!string.IsNullOrEmpty(info.WorkingExePath) &&
                             (File.Exists(info.WorkingExePath) || File.Exists(info.LauncherExePath))) ||
                             !string.IsNullOrEmpty(info.PythonExePath);

            if (info.Available)
            {
                info.Summary = "VSR 已就绪";
            }
            else
            {
                info.Summary = "VSR 未安装";
            }
            return info;
        }

        private static string FindQptRoot(string dir, int depth)
        {
            if (string.IsNullOrWhiteSpace(dir) || depth > 3) return "";
            try
            {
                if (!Directory.Exists(dir)) return "";
                if (File.Exists(Path.Combine(dir, "gui.py"))) return Path.GetFullPath(dir);
                foreach (string sub in Directory.GetDirectories(dir))
                {
                    string name = Path.GetFileName(sub).ToLowerInvariant();
                    if (name == "python" || name == "backend" || name == "_downloads" || name.EndsWith(".partial")) continue;
                    string found = FindQptRoot(sub, depth + 1);
                    if (!string.IsNullOrEmpty(found)) return found;
                }
            }
            catch { }
            return "";
        }

        private static string FindEmbeddedPython(string root)
        {
            string[] names = new string[] { "python.exe", "pythonw.exe" };
            string[] dirs = new string[] { "Python", "python", "" };
            for (int d = 0; d < dirs.Length; d++)
            {
                for (int n = 0; n < names.Length; n++)
                {
                    string p = Path.Combine(Path.Combine(root, dirs[d]), names[n]);
                    if (File.Exists(p)) return Path.GetFullPath(p);
                }
            }
            return "";
        }

        private static void AddExeCandidates(List<string> list, string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return;
            string clean = raw.Trim();
            list.Add(clean);
            list.Add(Path.Combine(clean, "vsr-embedded.exe"));
            list.Add(Path.Combine(clean, "vsr-embedded-5.5.38.exe"));
            list.Add(Path.Combine(clean, "vsr-host", "vsr-embedded.exe"));
            list.Add(Path.Combine(clean, "vsr.exe"));
        }

        private static string FindWorkingExeInDir(string dir)
        {
            string[] preferred = new string[]
            {
                "vsr-embedded-5.5.38.exe",
                "vsr-embedded.exe",
                "vsr.exe"
            };
            for (int i = 0; i < preferred.Length; i++)
            {
                string p = Path.Combine(dir, preferred[i]);
                if (File.Exists(p)) return Path.GetFullPath(p);
            }
            try
            {
                string[] embedded = Directory.GetFiles(dir, "vsr-embedded-*.exe");
                if (embedded.Length > 0)
                {
                    Array.Sort(embedded, StringComparer.OrdinalIgnoreCase);
                    return Path.GetFullPath(embedded[embedded.Length - 1]);
                }
            }
            catch { }
            return "";
        }
    }

    /// <summary>
    /// 1:1 port of original MainForm.SubtitleRemoval.cs native child-HWND VSR embedding host.
    /// Launches real vsr-embedded.exe with HUAHUA_VSR_HOST={host.Handle} so VSR docks seamlessly
    /// inside HuahuaToolbox, or runs in a standalone top-level window without restarting.
    /// Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal sealed class VsrWorkspacePanel : UserControl
    {
        private delegate bool EnumWindowsProc(IntPtr hwnd, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern bool EnumChildWindows(IntPtr hWndParent, EnumWindowsProc lpEnumFunc, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint lpdwProcessId);

        [DllImport("user32.dll")]
        private static extern IntPtr GetParent(IntPtr hWnd);

        [DllImport("user32.dll")]
        private static extern IntPtr SetParent(IntPtr hWndChild, IntPtr hWndNewParent);

        [DllImport("user32.dll")]
        private static extern bool MoveWindow(IntPtr hWnd, int x, int y, int width, int height, bool repaint);

        [DllImport("user32.dll")]
        private static extern bool PostMessage(IntPtr hWnd, uint msg, IntPtr wParam, IntPtr lParam);

        private const uint WM_CLOSE = 0x0010;

        [DllImport("user32.dll")]
        private static extern bool EnumWindows(EnumWindowsProc lpEnumFunc, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern IntPtr GetWindow(IntPtr hWnd, uint uCmd);

        [DllImport("user32.dll")]
        private static extern bool GetWindowRect(IntPtr hWnd, out VsrRect lpRect);

        [DllImport("user32.dll", EntryPoint = "GetWindowLongPtr")]
        private static extern IntPtr GetWindowLongPtr64(IntPtr hWnd, int nIndex);

        [DllImport("user32.dll", EntryPoint = "SetWindowLongPtr")]
        private static extern IntPtr SetWindowLongPtr64(IntPtr hWnd, int nIndex, IntPtr dwNewLong);

        [DllImport("user32.dll")]
        private static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);

        [DllImport("user32.dll", CharSet = CharSet.Unicode)]
        private static extern int GetClassName(IntPtr hWnd, StringBuilder lpClassName, int nMaxCount);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern IntPtr CreateToolhelp32Snapshot(uint dwFlags, uint th32ProcessID);

        [DllImport("kernel32.dll", CharSet = CharSet.Unicode)]
        private static extern bool Process32FirstW(IntPtr hSnapshot, ref VsrProcessEntry lppe);

        [DllImport("kernel32.dll", CharSet = CharSet.Unicode)]
        private static extern bool Process32NextW(IntPtr hSnapshot, ref VsrProcessEntry lppe);

        [DllImport("kernel32.dll")]
        private static extern bool CloseHandle(IntPtr hObject);

        [StructLayout(LayoutKind.Sequential)]
        private struct VsrRect
        {
            public int Left;
            public int Top;
            public int Right;
            public int Bottom;
        }

        [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
        private struct VsrProcessEntry
        {
            public uint dwSize;
            public uint cntUsage;
            public uint th32ProcessID;
            public IntPtr th32DefaultHeapID;
            public uint th32ModuleID;
            public uint cntThreads;
            public uint th32ParentProcessID;
            public int pcPriClassBase;
            public uint dwFlags;
            [MarshalAs(UnmanagedType.ByValTStr, SizeConst = 260)]
            public string szExeFile;
        }

        private const uint TH32CS_SNAPPROCESS = 0x00000002;
        private const int GWL_STYLE = -16;
        private const long WS_CAPTION = 0x00C00000L;
        private const long WS_THICKFRAME = 0x00040000L;
        private const long WS_MINIMIZEBOX = 0x00020000L;
        private const long WS_MAXIMIZEBOX = 0x00010000L;
        private const long WS_POPUP = 0x80000000L;
        private const long WS_CHILD = 0x40000000L;
        private const long WS_VISIBLE = 0x10000000L;
        private const int SW_SHOW = 5;

        private readonly string baseDir;
        private readonly Action onToggleWindowMode;
        private readonly Action<bool, string> onEngineState;

        private readonly Panel headerPanel;
        private readonly Label titleLabel;
        private readonly Label statusLabel;
        private readonly Button btnRetry;
        private readonly Button btnMount;
        private readonly Button btnPopout;

        private readonly Panel embedHostPanel;
        private readonly Panel missingOverlay;
        private readonly Label missingTitle;
        private readonly Label missingDesc;
        private readonly Button missingMountBtn;
        private readonly Button missingOpenCompBtn;

        private readonly System.Windows.Forms.Timer healthTimer;
        private CancellationTokenSource launchCts;
        private Process vsrProcess;
        private IntPtr embeddedWindow = IntPtr.Zero;
        private bool launching;
        private bool standaloneMode;
        private string activeExePath = "";

        public bool IsRunning
        {
            get { return vsrProcess != null && !vsrProcess.HasExited; }
        }

        public string ActiveExePath
        {
            get { return activeExePath; }
        }

        public VsrWorkspacePanel(string appBaseDir, Action toggleWindowModeCallback, Action<bool, string> engineStateCallback)
        {
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onToggleWindowMode = toggleWindowModeCallback;
            onEngineState = engineStateCallback;

            BackColor = Color.FromArgb(248, 250, 248);
            Font = new Font("Microsoft YaHei UI", 9f);

            headerPanel = new Panel
            {
                Dock = DockStyle.Top,
                Height = 62,
                BackColor = Color.FromArgb(242, 247, 244),
                Padding = new Padding(12, 8, 12, 6),
                Visible = false
            };

            titleLabel = new Label
            {
                Text = "原生智能视频去字幕引擎",
                Location = new Point(12, 8),
                AutoSize = true,
                Font = new Font("Microsoft YaHei UI", 11.5f, FontStyle.Bold),
                ForeColor = Color.FromArgb(23, 62, 55)
            };

            statusLabel = new Label
            {
                Text = "正在启动内置去字幕服务…",
                Location = new Point(12, 34),
                Size = new Size(560, 22),
                AutoEllipsis = true,
                ForeColor = Color.FromArgb(88, 114, 104)
            };

            btnRetry = CreateBtn("重新启动", 86, false);
            btnMount = CreateBtn("关联组件目录", 104, false);
            btnPopout = CreateBtn("独立大窗", 86, true);
            btnPopout.Visible = false;

            headerPanel.Controls.Add(titleLabel);
            headerPanel.Controls.Add(statusLabel);
            headerPanel.Controls.Add(btnRetry);
            headerPanel.Controls.Add(btnMount);
            headerPanel.Controls.Add(btnPopout);
            headerPanel.Resize += delegate { LayoutHeader(); };

            embedHostPanel = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.White
            };
            embedHostPanel.Resize += delegate { ResizeEmbeddedWindow(); };

            missingOverlay = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(248, 250, 248),
                Visible = false
            };

            var card = new Panel
            {
                Size = new Size(620, 200),
                BackColor = Color.White,
                BorderStyle = BorderStyle.FixedSingle
            };

            missingTitle = new Label
            {
                Text = "未检测到内置智能视频去字幕服务",
                Font = new Font("Microsoft YaHei UI", 13.5f, FontStyle.Bold),
                ForeColor = Color.FromArgb(23, 62, 55),
                Location = new Point(26, 24),
                Size = new Size(568, 30)
            };

            missingDesc = new Label
            {
                Text = "",
                Font = new Font("Microsoft YaHei UI", 9.5f),
                ForeColor = Color.FromArgb(72, 92, 84),
                Location = new Point(26, 62),
                Size = new Size(568, 50)
            };

            missingMountBtn = CreateBtn("关联已有 VSR 目录", 220, true);
            missingMountBtn.Location = new Point(26, 128);
            missingMountBtn.Height = 38;

            missingOpenCompBtn = CreateBtn("打开默认组件目录", 160, false);
            missingOpenCompBtn.Location = new Point(260, 128);
            missingOpenCompBtn.Height = 38;

            card.Controls.Add(missingTitle);
            card.Controls.Add(missingDesc);
            card.Controls.Add(missingMountBtn);
            card.Controls.Add(missingOpenCompBtn);
            missingOverlay.Controls.Add(card);
            missingOverlay.Resize += delegate
            {
                if (!missingOverlay.IsDisposed)
                {
                    card.Location = new Point(
                        Math.Max(16, (missingOverlay.ClientSize.Width - card.Width) / 2),
                        Math.Max(16, (missingOverlay.ClientSize.Height - card.Height) / 2));
                }
            };

            embedHostPanel.Controls.Add(missingOverlay);
            Controls.Add(embedHostPanel);
            Controls.Add(headerPanel);

            healthTimer = new System.Windows.Forms.Timer();
            healthTimer.Interval = 2000;
            healthTimer.Tick += delegate
            {
                if (vsrProcess != null && vsrProcess.HasExited)
                {
                    embeddedWindow = IntPtr.Zero;
                    healthTimer.Stop();
                    SetStatus("内置去字幕服务已退出，可点击「重新启动」再次拉起。");
                    NotifyEngineState(false, activeExePath);
                }
            };

            btnRetry.Click += delegate
            {
                Task ignored = EnsureStartedAsync(true);
            };
            btnMount.Click += delegate
            {
                BeginInvoke(new Action(delegate { PromptMountVsrFolder(); }));
            };
            missingMountBtn.Click += delegate
            {
                BeginInvoke(new Action(delegate { PromptMountVsrFolder(); }));
            };
            missingOpenCompBtn.Click += delegate
            {
                BeginInvoke(new Action(delegate
                {
                    string compRoot = Path.Combine(
                        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                        "HuahuaToolbox", "Components");
                    try { Directory.CreateDirectory(compRoot); } catch { }
                    NativeFileDialogs.OpenInExplorer(compRoot, false);
                }));
            };
            btnPopout.Click += delegate
            {
                if (onToggleWindowMode != null) onToggleWindowMode();
            };

            LayoutHeader();
        }

        private static Button CreateBtn(string text, int width, bool primary)
        {
            var btn = new Button
            {
                Text = text,
                Width = width,
                Height = 30,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Font = new Font("Microsoft YaHei UI", 8.8f, primary ? FontStyle.Bold : FontStyle.Regular),
                BackColor = primary ? Color.FromArgb(24, 128, 80) : Color.White,
                ForeColor = primary ? Color.White : Color.FromArgb(23, 62, 55)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(180, 204, 190);
            return btn;
        }

        private void LayoutHeader()
        {
            if (headerPanel == null || headerPanel.IsDisposed) return;
            int w = headerPanel.ClientSize.Width;
            int gap = 8;
            int rightX = w - 12;

            if (btnPopout.Visible)
            {
                btnPopout.Location = new Point(Math.Max(12, rightX - btnPopout.Width), 16);
                rightX -= btnPopout.Width + gap;
            }
            btnMount.Location = new Point(Math.Max(12, rightX - btnMount.Width), 16);
            rightX -= btnMount.Width + gap;
            btnRetry.Location = new Point(Math.Max(12, rightX - btnRetry.Width), 16);
            rightX -= btnRetry.Width + gap;

            statusLabel.Width = Math.Max(160, rightX - 16);
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            standaloneMode = isStandalone;
            btnPopout.Visible = false;
            headerPanel.Visible = standaloneMode;
            PerformLayout();
            ResizeEmbeddedWindow();
        }

        public async Task EnsureStartedAsync(bool forceRestart)
        {
            if (IsDisposed || launching) return;
            if (!forceRestart && vsrProcess != null && !vsrProcess.HasExited && embeddedWindow != IntPtr.Zero)
            {
                missingOverlay.Visible = false;
                if (!standaloneMode)
                {
                    headerPanel.Visible = false;
                }
                ResizeEmbeddedWindow();
                return;
            }

            launching = true;
            btnRetry.Enabled = false;
            try
            {
                if (forceRestart)
                {
                    StopProcessSafe();
                }

                VsrProbeInfo probe = await Task.Run(delegate { return VsrRuntimeResolver.Probe(baseDir); });
                if (IsDisposed) return;

                if (!probe.Available)
                {
                    ShowMissingDiagnostics(probe);
                    NotifyEngineState(false, "");
                    return;
                }

                missingOverlay.Visible = false;
                string exeToLaunch = await Task.Run(delegate { return PrepareLaunchExecutable(probe); });
                if (IsDisposed) return;

                activeExePath = exeToLaunch;
                SetStatus("正在启动内置去字幕服务…");

                if (launchCts != null)
                {
                    try { launchCts.Cancel(); launchCts.Dispose(); } catch { }
                }
                launchCts = new CancellationTokenSource();
                CancellationToken token = launchCts.Token;

                bool qpt = !string.IsNullOrEmpty(probe.PythonExePath) && string.Equals(exeToLaunch, probe.PythonExePath, StringComparison.OrdinalIgnoreCase);
                string workDir = qpt ? probe.AppRootDir : (Path.GetDirectoryName(exeToLaunch) ?? baseDir);
                var startInfo = new ProcessStartInfo(exeToLaunch)
                {
                    Arguments = qpt ? "gui.py" : "",
                    WorkingDirectory = workDir,
                    UseShellExecute = false,
                    CreateNoWindow = true,
                    WindowStyle = ProcessWindowStyle.Hidden,
                    RedirectStandardOutput = true,
                    RedirectStandardError = true
                };
                if (qpt)
                {
                    startInfo.EnvironmentVariables["PYTHONIOENCODING"] = "utf-8";
                    startInfo.EnvironmentVariables["PYTHONUTF8"] = "1";
                }
                startInfo.EnvironmentVariables["HUAHUA_VSR_HOST"] = embedHostPanel.Handle.ToInt64().ToString();

                string logDir = Path.Combine(workDir, "log");
                try { Directory.CreateDirectory(logDir); } catch { }
                string logPath = Path.Combine(logDir, "huahua-v6-" + DateTime.Now.ToString("yyyyMMdd-HHmmss") + ".log");
                object logLock = new object();

                DataReceivedEventHandler logHandler = delegate(object s, DataReceivedEventArgs e)
                {
                    if (string.IsNullOrEmpty(e.Data)) return;
                    lock (logLock)
                    {
                        try
                        {
                            if (!File.Exists(logPath) || new FileInfo(logPath).Length < 2 * 1024 * 1024)
                            {
                                File.AppendAllText(logPath, e.Data + Environment.NewLine, Encoding.UTF8);
                            }
                        }
                        catch { }
                    }
                };

                vsrProcess = new Process { StartInfo = startInfo };
                vsrProcess.OutputDataReceived += logHandler;
                vsrProcess.ErrorDataReceived += logHandler;
                embeddedWindow = IntPtr.Zero;

                vsrProcess.Start();
                vsrProcess.BeginOutputReadLine();
                vsrProcess.BeginErrorReadLine();

                for (int i = 0; i < 240; i++)
                {
                    token.ThrowIfCancellationRequested();
                    if (IsDisposed) return;
                    vsrProcess.Refresh();
                    if (vsrProcess.HasExited)
                    {
                        throw new IOException("内置去字幕服务意外退出，退出码：" + vsrProcess.ExitCode);
                    }
                    if (embeddedWindow == IntPtr.Zero)
                    {
                        // PyInstaller 打包的 VSR 真正的界面在子进程里：按整棵进程树查找
                        HashSet<uint> treePids = GetProcessTreeIds((uint)vsrProcess.Id);
                        embeddedWindow = FindChildWindowForPids(embedHostPanel.Handle, treePids);
                        if (embeddedWindow == IntPtr.Zero && i >= 4)
                        {
                            // VSR 没有自己停靠进来：把它的顶层窗口收编进花花面板
                            IntPtr top = FindTopLevelWindowForPids(treePids);
                            if (top != IntPtr.Zero && AdoptTopLevelWindow(top))
                            {
                                embeddedWindow = top;
                            }
                        }
                    }
                    if (embeddedWindow != IntPtr.Zero) break;
                    await Task.Delay(500, token);
                }

                if (embeddedWindow == IntPtr.Zero)
                {
                    SetStatus("内置去字幕服务仍在初始化，请稍候或点击「重新启动」重新连接。");
                    return;
                }

                if (!standaloneMode)
                {
                    headerPanel.Visible = false;
                }
                ResizeEmbeddedWindow();
                healthTimer.Start();
                SetStatus("原生智能视频去字幕引擎已就绪（0 积分）· 框选字幕区域即可高精度无痕擦除并左右对比。");
                NotifyEngineState(true, activeExePath);
            }
            catch (OperationCanceledException)
            {
            }
            catch (Exception ex)
            {
                if (!IsDisposed)
                {
                    SetStatus("启动失败：" + ex.Message);
                    NotifyEngineState(false, activeExePath);
                }
            }
            finally
            {
                launching = false;
                if (!btnRetry.IsDisposed) btnRetry.Enabled = true;
            }
        }

        private static string PrepareLaunchExecutable(VsrProbeInfo probe)
        {
            if (!string.IsNullOrEmpty(probe.PythonExePath) && File.Exists(probe.PythonExePath))
            {
                return probe.PythonExePath;
            }
            if (!string.IsNullOrEmpty(probe.WorkingExePath) && File.Exists(probe.WorkingExePath))
            {
                return probe.WorkingExePath;
            }
            if (!string.IsNullOrEmpty(probe.LauncherExePath) && File.Exists(probe.LauncherExePath))
            {
                if (!string.IsNullOrEmpty(probe.ComponentDir) && Directory.Exists(probe.ComponentDir))
                {
                    string synced = Path.Combine(probe.ComponentDir, "vsr-embedded-5.5.38.exe");
                    if (!File.Exists(synced))
                    {
                        File.Copy(probe.LauncherExePath, synced, true);
                    }
                    return synced;
                }
                return probe.LauncherExePath;
            }
            throw new FileNotFoundException("未找到内置去字幕服务启动程序。");
        }

        private void ShowMissingDiagnostics(VsrProbeInfo probe)
        {
            missingTitle.Text = "VSR 未安装";
            missingDesc.Text = "在页面上点击「一键安装」，或关联已有 VSR 目录。";
            missingOverlay.Visible = true;
            missingOverlay.BringToFront();
            SetStatus(probe.Summary);
        }

        private void PromptMountVsrFolder()
        {
            if (IsDisposed) return;
            Form owner = FindForm();
            NativeDialogResult res = NativeFileDialogs.PickFolder(
                owner,
                "选择本地智能视频去字幕组件目录",
                "");
            if (!res.Ok || string.IsNullOrWhiteSpace(res.Path)) return;

            RuntimeLinksStore.SaveLink("vsr", res.Path.Trim());
            SetStatus("已关联去字幕组件目录：" + res.Path.Trim() + "，正在启动内置去字幕服务…");
            Task ignored = EnsureStartedAsync(true);
        }

        private void ResizeEmbeddedWindow()
        {
            if (embeddedWindow == IntPtr.Zero || embedHostPanel.IsDisposed) return;
            try
            {
                if (GetParent(embeddedWindow) != embedHostPanel.Handle)
                {
                    SetParent(embeddedWindow, embedHostPanel.Handle);
                }
                MoveWindow(embeddedWindow, 0, 0, embedHostPanel.ClientSize.Width, embedHostPanel.ClientSize.Height, true);
            }
            catch { }
        }

        private static HashSet<uint> GetProcessTreeIds(uint rootPid)
        {
            var result = new HashSet<uint>();
            result.Add(rootPid);
            var parentOf = new Dictionary<uint, uint>();
            IntPtr snap = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
            if (snap == IntPtr.Zero || snap == new IntPtr(-1)) return result;
            try
            {
                var entry = new VsrProcessEntry();
                entry.dwSize = (uint)Marshal.SizeOf(typeof(VsrProcessEntry));
                if (Process32FirstW(snap, ref entry))
                {
                    do
                    {
                        parentOf[entry.th32ProcessID] = entry.th32ParentProcessID;
                    } while (Process32NextW(snap, ref entry));
                }
            }
            finally
            {
                CloseHandle(snap);
            }
            bool grew = true;
            while (grew)
            {
                grew = false;
                foreach (KeyValuePair<uint, uint> kv in parentOf)
                {
                    if (!result.Contains(kv.Key) && result.Contains(kv.Value) && kv.Key != kv.Value)
                    {
                        result.Add(kv.Key);
                        grew = true;
                    }
                }
            }
            return result;
        }

        private static IntPtr FindChildWindowForPids(IntPtr hostHandle, HashSet<uint> pids)
        {
            IntPtr found = IntPtr.Zero;
            EnumChildWindows(hostHandle, delegate(IntPtr child, IntPtr unused)
            {
                uint owner;
                GetWindowThreadProcessId(child, out owner);
                if (pids.Contains(owner) && GetParent(child) == hostHandle)
                {
                    found = child;
                    return false;
                }
                return true;
            }, IntPtr.Zero);
            return found;
        }

        private static IntPtr FindTopLevelWindowForPids(HashSet<uint> pids)
        {
            IntPtr best = IntPtr.Zero;
            long bestArea = 0;
            EnumWindows(delegate(IntPtr hWnd, IntPtr unused)
            {
                uint owner;
                GetWindowThreadProcessId(hWnd, out owner);
                if (!pids.Contains(owner)) return true;
                if (GetWindow(hWnd, 4) != IntPtr.Zero) return true; // 有所属窗口（对话框 / 提示）跳过
                var cls = new StringBuilder(128);
                GetClassName(hWnd, cls, cls.Capacity);
                string c = cls.ToString();
                if (c == "ConsoleWindowClass" || c == "IME" || c.StartsWith("MSCTFIME", StringComparison.Ordinal)) return true;
                VsrRect r;
                if (!GetWindowRect(hWnd, out r)) return true;
                long area = (long)Math.Max(0, r.Right - r.Left) * Math.Max(0, r.Bottom - r.Top);
                if (area > bestArea && (r.Right - r.Left) >= 320 && (r.Bottom - r.Top) >= 240)
                {
                    best = hWnd;
                    bestArea = area;
                }
                return true;
            }, IntPtr.Zero);
            return best;
        }

        private bool AdoptTopLevelWindow(IntPtr hwnd)
        {
            if (embedHostPanel.IsDisposed || !embedHostPanel.IsHandleCreated) return false;
            try
            {
                long cur = GetWindowLongPtr64(hwnd, GWL_STYLE).ToInt64();
                long child = (cur & ~(WS_CAPTION | WS_THICKFRAME | WS_MINIMIZEBOX | WS_MAXIMIZEBOX | WS_POPUP)) | WS_CHILD | WS_VISIBLE;
                SetParent(hwnd, embedHostPanel.Handle);
                SetWindowLongPtr64(hwnd, GWL_STYLE, new IntPtr(child));
                ShowWindow(hwnd, SW_SHOW);
                MoveWindow(hwnd, 0, 0, embedHostPanel.ClientSize.Width, embedHostPanel.ClientSize.Height, true);
                return true;
            }
            catch
            {
                return false;
            }
        }

        private static IntPtr FindChildWindowForPid(IntPtr hostHandle, int pid)
        {
            IntPtr found = IntPtr.Zero;
            EnumChildWindows(hostHandle, delegate(IntPtr child, IntPtr unused)
            {
                uint owner;
                GetWindowThreadProcessId(child, out owner);
                if (owner == (uint)pid && GetParent(child) == hostHandle)
                {
                    found = child;
                    return false;
                }
                return true;
            }, IntPtr.Zero);
            return found;
        }

        private void StopProcessSafe()
        {
            healthTimer.Stop();
            if (launchCts != null)
            {
                try { launchCts.Cancel(); launchCts.Dispose(); } catch { }
                launchCts = null;
            }
            try
            {
                if (vsrProcess != null && !vsrProcess.HasExited)
                {
                    if (embeddedWindow != IntPtr.Zero)
                    {
                        PostMessage(embeddedWindow, WM_CLOSE, IntPtr.Zero, IntPtr.Zero);
                    }
                    else
                    {
                        vsrProcess.CloseMainWindow();
                    }
                }
            }
            catch { }
            embeddedWindow = IntPtr.Zero;
            vsrProcess = null;
        }

        private void SetStatus(string text)
        {
            if (statusLabel != null && !statusLabel.IsDisposed)
            {
                statusLabel.Text = text ?? "";
            }
        }

        private void NotifyEngineState(bool running, string exePath)
        {
            if (onEngineState != null)
            {
                try { onEngineState(running, exePath ?? ""); }
                catch { }
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                StopProcessSafe();
                try { healthTimer.Dispose(); } catch { }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Coordinates VsrWorkspacePanel between docked overlay inside StudioShellForm
    /// and a standalone top-level window without restarting the heavy PyTorch VSR process.
    /// Program.cs integration contract:
    /// - Messages handled: open_vsr_host / update_overlay_bounds(target="vsr") / hide_embedded_overlays(target="vsr"|"all").
    /// - Emits native_overlay_state with target="vsr".
    /// Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal sealed class VsrHostController : IDisposable
    {
        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private readonly Action<string, bool, bool, string> onStateChanged;

        private VsrWorkspacePanel panel;
        private Form standaloneForm;
        private bool isDocked;
        private Rectangle lastDockBounds = Rectangle.Empty;

        public VsrHostController(
            StudioShellForm shell,
            string appBaseDir,
            Action<string, bool, bool, string> stateChangedCallback)
        {
            ownerShell = shell;
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onStateChanged = stateChangedCallback;
        }

        public VsrProbeInfo Probe()
        {
            return VsrRuntimeResolver.Probe(baseDir);
        }

        private VsrWorkspacePanel EnsurePanel()
        {
            if (panel == null || panel.IsDisposed)
            {
                panel = new VsrWorkspacePanel(baseDir, ToggleDockWindowMode, delegate(bool running, string exePath)
                {
                    NotifyState(isDocked ? "dock" : "window", true, running, exePath);
                });
            }
            return panel;
        }

        public async Task OpenAsync(string mode, Rectangle dockBounds, bool restart)
        {
            if (ownerShell.IsDisposed) return;
            VsrWorkspacePanel p = EnsurePanel();
            bool openWindow = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);

            if (openWindow)
            {
                AttachToStandaloneWindow(p);
            }
            else
            {
                AttachDocked(p, dockBounds);
            }
            await p.EnsureStartedAsync(restart);
            NotifyState(openWindow ? "window" : "dock", true, p.IsRunning, p.ActiveExePath);
        }

        public void UpdateDockBounds(Rectangle dockBounds)
        {
            if (dockBounds.Width <= 0 || dockBounds.Height <= 0) return;
            lastDockBounds = ClampToShellClient(dockBounds);
            if (isDocked && panel != null && !panel.IsDisposed && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Bounds = lastDockBounds;
            }
        }

        public void HideDock()
        {
            if (panel != null && !panel.IsDisposed && isDocked && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Visible = false;
                NotifyState("dock", false, panel.IsRunning, panel.ActiveExePath);
            }
        }

        private void ToggleDockWindowMode()
        {
            if (panel == null || panel.IsDisposed) return;
            if (isDocked)
            {
                AttachToStandaloneWindow(panel);
                NotifyState("window", true, panel.IsRunning, panel.ActiveExePath);
            }
            else
            {
                Rectangle target = !lastDockBounds.IsEmpty
                    ? lastDockBounds
                    : new Rectangle(240, 120, Math.Max(480, ownerShell.ClientSize.Width - 260), Math.Max(360, ownerShell.ClientSize.Height - 140));
                AttachDocked(panel, target);
                NotifyState("dock", true, panel.IsRunning, panel.ActiveExePath);
            }
        }

        private void AttachDocked(VsrWorkspacePanel p, Rectangle bounds)
        {
            if (standaloneForm != null && !standaloneForm.IsDisposed)
            {
                if (ReferenceEquals(p.Parent, standaloneForm)) standaloneForm.Controls.Remove(p);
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
            isDocked = true;
        }

        private void AttachToStandaloneWindow(VsrWorkspacePanel p)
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
                    Text = "原生智能视频去字幕引擎",
                    Size = new Size(1340, 860),
                    MinimumSize = new Size(900, 600),
                    StartPosition = FormStartPosition.CenterScreen,
                    ShowInTaskbar = true,
                    BackColor = Color.FromArgb(248, 250, 248)
                };
                if (ownerShell.Icon != null) standaloneForm.Icon = ownerShell.Icon;
                standaloneForm.FormClosing += delegate(object s, FormClosingEventArgs e)
                {
                    if (!ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                    {
                        e.Cancel = true;
                        standaloneForm.Hide();
                        NotifyState("window", false, p.IsRunning, p.ActiveExePath);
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
        }

        private Rectangle ClampToShellClient(Rectangle raw)
        {
            int cw = Math.Max(320, ownerShell.ClientSize.Width);
            int ch = Math.Max(240, ownerShell.ClientSize.Height);
            if (raw.Width < 100 || raw.Height < 100)
            {
                return new Rectangle(240, 120, Math.Max(320, cw - 260), Math.Max(240, ch - 140));
            }
            int x = Math.Max(0, Math.Min(cw - 120, raw.X));
            int y = Math.Max(0, Math.Min(ch - 120, raw.Y));
            int w = Math.Max(120, Math.Min(cw - x, raw.Width));
            int h = Math.Max(120, Math.Min(ch - y, raw.Height));
            return new Rectangle(x, y, w, h);
        }

        private void NotifyState(string mode, bool visible, bool detected, string exePath)
        {
            if (onStateChanged != null)
            {
                try { onStateChanged(mode, visible, detected, exePath ?? ""); }
                catch { }
            }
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
