using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.IO;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Runtime reflection bridge over vendor/libvlc/LibVLCSharp.dll + LibVLCSharp.WinForms.dll
    /// and auto-discovered native libvlc\win-x64 binaries. Zero compile-time LibVLCSharp reference
    /// required, keeping 100% compatibility with build-installer.ps1 and HuahuaToolboxV6.csproj.
    /// Strict C# 5.0 (.NET Framework 4.8) compatible.
    /// </summary>
    internal sealed class LibVlcReflectionEngine : IDisposable
    {
        private static readonly object AssemblyLock = new object();
        private static Assembly libVlcSharedAsm;
        private static Assembly libVlcWinFormsAsm;
        private static bool coreInitialized;
        private static string initializedNativeDir = "";

        private object libVlc;
        private object mediaPlayer;
        private object currentMedia;
        private Control videoView;
        private bool disposed;

        public event Action<string> StatusChanged;
        public event Action<bool> PlaybackStateChanged;
        public event Action EndReached;

        public string ResolvedNativeDir { get { return initializedNativeDir; } }
        public Control VideoViewControl { get { return videoView; } }
        public bool IsReady { get { return !disposed && mediaPlayer != null && videoView != null && !videoView.IsDisposed; } }

        public static string ResolveNativeLibVlcDir(string appBaseDir)
        {
            string baseDir = string.IsNullOrWhiteSpace(appBaseDir)
                ? AppDomain.CurrentDomain.BaseDirectory
                : appBaseDir.Trim();
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string linked = RuntimeLinksStore.ReadLink("libvlc");

            var candidates = new List<string>();
            if (!string.IsNullOrWhiteSpace(baseDir))
            {
                candidates.Add(Path.Combine(baseDir, "tools", "libvlc", "win-x64"));
                candidates.Add(Path.Combine(baseDir, "libvlc", "win-x64"));
            }
            if (!string.IsNullOrWhiteSpace(linked))
            {
                candidates.Add(linked);
                candidates.Add(Path.Combine(linked, "win-x64"));
                candidates.Add(Path.Combine(linked, "libvlc", "win-x64"));
            }
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "libvlc", "win-x64"));
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "libvlc", "win-x64"));
            candidates.Add(Path.Combine(RuntimeLinksStore.GetDataRoot(), "runtimes", "libvlc", "win-x64"));

            string fromStore = RuntimeLinksStore.ResolveLibVlcDir(baseDir);
            if (!string.IsNullOrWhiteSpace(fromStore))
            {
                candidates.Add(fromStore);
            }

            for (int i = 0; i < candidates.Count; i++)
            {
                string dir = candidates[i];
                if (string.IsNullOrWhiteSpace(dir)) continue;
                try
                {
                    string clean = Path.GetFullPath(dir.Trim());
                    if (File.Exists(Path.Combine(clean, "libvlc.dll")) &&
                        File.Exists(Path.Combine(clean, "libvlccore.dll")))
                    {
                        return clean;
                    }
                }
                catch { }
            }
            return "";
        }

        public static bool ResolveManagedDlls(string appBaseDir, out string sharedDll, out string winFormsDll)
        {
            sharedDll = "";
            winFormsDll = "";
            string baseDir = string.IsNullOrWhiteSpace(appBaseDir)
                ? AppDomain.CurrentDomain.BaseDirectory
                : appBaseDir.Trim();
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);

            var searchDirs = new List<string>();
            if (!string.IsNullOrWhiteSpace(baseDir))
            {
                searchDirs.Add(baseDir);
                searchDirs.Add(Path.Combine(baseDir, "vendor", "libvlc"));
                string cur = baseDir;
                for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
                {
                    searchDirs.Add(Path.Combine(cur, "vendor", "libvlc"));
                    cur = Path.GetDirectoryName(cur);
                }
            }
            searchDirs.Add(Path.Combine(localApp, "花花的工具箱"));
            searchDirs.Add(Path.Combine(localApp, "HuahuaToolboxV6"));

            for (int i = 0; i < searchDirs.Count; i++)
            {
                string d = searchDirs[i];
                if (string.IsNullOrWhiteSpace(d)) continue;
                try
                {
                    string s = Path.Combine(d, "LibVLCSharp.dll");
                    string w = Path.Combine(d, "LibVLCSharp.WinForms.dll");
                    if (File.Exists(s) && File.Exists(w))
                    {
                        sharedDll = Path.GetFullPath(s);
                        winFormsDll = Path.GetFullPath(w);
                        return true;
                    }
                }
                catch { }
            }
            return false;
        }

        private static void EnsureAssembliesLoaded(string appBaseDir)
        {
            lock (AssemblyLock)
            {
                string nativeDir = ResolveNativeLibVlcDir(appBaseDir);
                if (string.IsNullOrEmpty(nativeDir))
                {
                    throw new FileNotFoundException("未检测到本机 libvlc\\win-x64 原生运行库，请在「运行库管理中心」挂载 libvlc 目录。");
                }

                if (libVlcSharedAsm == null || libVlcWinFormsAsm == null)
                {
                    string sharedPath;
                    string winFormsPath;
                    if (!ResolveManagedDlls(appBaseDir, out sharedPath, out winFormsPath))
                    {
                        throw new FileNotFoundException("缺少 LibVLCSharp.dll / LibVLCSharp.WinForms.dll 托管绑定。");
                    }
                    libVlcSharedAsm = Assembly.LoadFrom(sharedPath);
                    libVlcWinFormsAsm = Assembly.LoadFrom(winFormsPath);
                }

                if (!coreInitialized || !string.Equals(initializedNativeDir, nativeDir, StringComparison.OrdinalIgnoreCase))
                {
                    Type coreType = libVlcSharedAsm.GetType("LibVLCSharp.Shared.Core");
                    if (coreType == null)
                    {
                        throw new InvalidOperationException("LibVLCSharp.Shared.Core 类型加载失败。");
                    }
                    MethodInfo initMethod = coreType.GetMethod("Initialize", new Type[] { typeof(string) });
                    if (initMethod != null)
                    {
                        initMethod.Invoke(null, new object[] { nativeDir });
                    }
                    else
                    {
                        MethodInfo initNoArgs = coreType.GetMethod("Initialize", Type.EmptyTypes);
                        if (initNoArgs != null)
                        {
                            initNoArgs.Invoke(null, null);
                        }
                    }
                    initializedNativeDir = nativeDir;
                    coreInitialized = true;
                }
            }
        }

        public void Initialize(string appBaseDir)
        {
            if (IsReady) return;
            EnsureAssembliesLoaded(appBaseDir);

            Type libVlcType = libVlcSharedAsm.GetType("LibVLCSharp.Shared.LibVLC");
            Type mpType = libVlcSharedAsm.GetType("LibVLCSharp.Shared.MediaPlayer");
            Type viewType = libVlcWinFormsAsm.GetType("LibVLCSharp.WinForms.VideoView");
            if (libVlcType == null || mpType == null || viewType == null)
            {
                throw new InvalidOperationException("LibVLCSharp 核心类型缺失，请检查 DLL 版本。");
            }

            // Original Huahua anti-green-screen software decoding options (MainForm.ReviewNativePlayer.cs)
            string[] vlcArgs = new string[]
            {
                "--quiet",
                "--no-video-title-show",
                "--avcodec-hw=none",
                "--no-drop-late-frames",
                "--no-skip-frames",
                "--file-caching=1000",
                "--no-snapshot-preview"
            };
            libVlc = Activator.CreateInstance(libVlcType, new object[] { vlcArgs });
            mediaPlayer = Activator.CreateInstance(mpType, new object[] { libVlc });
            videoView = (Control)Activator.CreateInstance(viewType);
            videoView.Dock = DockStyle.Fill;
            videoView.BackColor = Color.Black;
            videoView.TabStop = false;

            AttachMediaPlayerToView(videoView, mediaPlayer);
            HookEvent(mediaPlayer, "Playing", "OnVlcPlaying");
            HookEvent(mediaPlayer, "Paused", "OnVlcPaused");
            HookEvent(mediaPlayer, "Stopped", "OnVlcStopped");
            HookEvent(mediaPlayer, "EndReached", "OnVlcEndReached");
            HookEvent(mediaPlayer, "EncounteredError", "OnVlcError");
        }

        private static void AttachMediaPlayerToView(object view, object player)
        {
            if (view == null) return;
            PropertyInfo prop = view.GetType().GetProperty("MediaPlayer", BindingFlags.Public | BindingFlags.Instance);
            if (prop == null || !prop.CanWrite)
            {
                throw new InvalidOperationException("VideoView.MediaPlayer 属性不可写，LibVLCSharp 版本不匹配。");
            }
            prop.SetValue(view, player, null);
        }

        private void HookEvent(object target, string eventName, string handlerMethodName)
        {
            if (target == null) return;
            try
            {
                EventInfo ev = target.GetType().GetEvent(eventName);
                if (ev == null) return;
                MethodInfo mi = typeof(LibVlcReflectionEngine).GetMethod(handlerMethodName, BindingFlags.Instance | BindingFlags.NonPublic);
                if (mi == null) return;
                Delegate d = Delegate.CreateDelegate(ev.EventHandlerType, this, mi, false);
                if (d != null)
                {
                    ev.AddEventHandler(target, d);
                }
            }
            catch { }
        }

        private void OnVlcPlaying(object sender, EventArgs e)
        {
            Action<bool> cb = PlaybackStateChanged;
            if (cb != null) cb(true);
        }

        private void OnVlcPaused(object sender, EventArgs e)
        {
            Action<bool> cb = PlaybackStateChanged;
            if (cb != null) cb(false);
        }

        private void OnVlcStopped(object sender, EventArgs e)
        {
            Action<bool> cb = PlaybackStateChanged;
            if (cb != null) cb(false);
        }

        private void OnVlcEndReached(object sender, EventArgs e)
        {
            Action<bool> st = PlaybackStateChanged;
            if (st != null) st(false);
            Action end = EndReached;
            if (end != null) end();
        }

        private void OnVlcError(object sender, EventArgs e)
        {
            Action<string> cb = StatusChanged;
            if (cb != null) cb("LibVLC 软解内核无法解码当前视频文件。");
        }

        public bool PlayLocalFile(string localPath, float rate)
        {
            if (!IsReady || string.IsNullOrWhiteSpace(localPath) || !File.Exists(localPath)) return false;
            StopAndReleaseMedia();

            Type mediaType = libVlcSharedAsm.GetType("LibVLCSharp.Shared.Media");
            Type fromTypeEnum = libVlcSharedAsm.GetType("LibVLCSharp.Shared.FromType");
            if (mediaType == null || fromTypeEnum == null) return false;

            object fromPath = Enum.Parse(fromTypeEnum, "FromPath");
            object emptyOptions = new string[0];
            ConstructorInfo ctor = mediaType.GetConstructor(new Type[] { libVlc.GetType(), typeof(string), fromTypeEnum, typeof(string[]) });
            if (ctor != null)
            {
                currentMedia = ctor.Invoke(new object[] { libVlc, localPath, fromPath, emptyOptions });
            }
            else
            {
                currentMedia = Activator.CreateInstance(mediaType, new object[] { libVlc, localPath, fromPath });
            }

            MethodInfo addOption = mediaType.GetMethod("AddOption", new Type[] { typeof(string) });
            if (addOption != null)
            {
                addOption.Invoke(currentMedia, new object[] { ":file-caching=1000" });
            }

            MethodInfo playWithMedia = mediaPlayer.GetType().GetMethod("Play", new Type[] { mediaType });
            bool ok = false;
            if (playWithMedia != null)
            {
                object res = playWithMedia.Invoke(mediaPlayer, new object[] { currentMedia });
                ok = res is bool ? (bool)res : true;
            }
            if (ok && rate > 0f)
            {
                SetRate(rate);
            }
            return ok;
        }

        public bool IsPlaying
        {
            get
            {
                if (!IsReady) return false;
                try
                {
                    PropertyInfo p = mediaPlayer.GetType().GetProperty("IsPlaying");
                    object v = p != null ? p.GetValue(mediaPlayer, null) : null;
                    return v is bool && (bool)v;
                }
                catch { return false; }
            }
        }

        public long TimeMs
        {
            get
            {
                if (!IsReady) return 0;
                try
                {
                    PropertyInfo p = mediaPlayer.GetType().GetProperty("Time");
                    object v = p != null ? p.GetValue(mediaPlayer, null) : null;
                    return v is long ? Math.Max(0L, (long)v) : 0L;
                }
                catch { return 0; }
            }
            set
            {
                if (!IsReady) return;
                try
                {
                    PropertyInfo p = mediaPlayer.GetType().GetProperty("Time");
                    if (p != null && p.CanWrite)
                    {
                        p.SetValue(mediaPlayer, Math.Max(0L, value), null);
                    }
                }
                catch { }
            }
        }

        public long LengthMs
        {
            get
            {
                if (!IsReady) return 0;
                try
                {
                    PropertyInfo p = mediaPlayer.GetType().GetProperty("Length");
                    object v = p != null ? p.GetValue(mediaPlayer, null) : null;
                    return v is long ? Math.Max(0L, (long)v) : 0L;
                }
                catch { return 0; }
            }
        }

        public float Fps
        {
            get
            {
                if (!IsReady) return 25f;
                try
                {
                    PropertyInfo p = mediaPlayer.GetType().GetProperty("Fps");
                    object v = p != null ? p.GetValue(mediaPlayer, null) : null;
                    float fps = v is float ? (float)v : 25f;
                    return (fps >= 1f && fps <= 240f) ? fps : 25f;
                }
                catch { return 25f; }
            }
        }

        public void SetPause(bool pause)
        {
            if (!IsReady) return;
            try
            {
                MethodInfo m = mediaPlayer.GetType().GetMethod("SetPause", new Type[] { typeof(bool) });
                if (m != null) m.Invoke(mediaPlayer, new object[] { pause });
                if (!pause && !IsPlaying)
                {
                    MethodInfo play0 = mediaPlayer.GetType().GetMethod("Play", Type.EmptyTypes);
                    if (play0 != null) play0.Invoke(mediaPlayer, null);
                }
            }
            catch { }
        }

        public bool SetRate(float rate)
        {
            if (!IsReady) return false;
            try
            {
                MethodInfo m = mediaPlayer.GetType().GetMethod("SetRate", new Type[] { typeof(float) });
                if (m == null) return false;
                object res = m.Invoke(mediaPlayer, new object[] { rate });
                return res is int && (int)res == 0;
            }
            catch { return false; }
        }

        public void StopAndReleaseMedia()
        {
            try
            {
                if (mediaPlayer != null)
                {
                    MethodInfo stop = mediaPlayer.GetType().GetMethod("Stop", Type.EmptyTypes);
                    if (stop != null) stop.Invoke(mediaPlayer, null);
                }
            }
            catch { }
            try
            {
                IDisposable d = currentMedia as IDisposable;
                if (d != null) d.Dispose();
            }
            catch { }
            currentMedia = null;
        }

        public void Dispose()
        {
            if (disposed) return;
            disposed = true;
            StopAndReleaseMedia();
            try { AttachMediaPlayerToView(videoView, null); } catch { }
            try { IDisposable d = mediaPlayer as IDisposable; if (d != null) d.Dispose(); } catch { }
            try { if (videoView != null && !videoView.IsDisposed) videoView.Dispose(); } catch { }
            try { IDisposable d = libVlc as IDisposable; if (d != null) d.Dispose(); } catch { }
            mediaPlayer = null;
            videoView = null;
            libVlc = null;
        }
    }

    internal sealed class ReviewNativeSeekBar : Control
    {
        private double fraction;
        private bool dragging;

        public event EventHandler SeekStarted;
        public event EventHandler SeekChanged;
        public event EventHandler SeekCompleted;

        public double Fraction { get { return fraction; } }

        public ReviewNativeSeekBar()
        {
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.OptimizedDoubleBuffer | ControlStyles.ResizeRedraw | ControlStyles.UserPaint, true);
            BackColor = Color.FromArgb(31, 31, 33);
            Cursor = Cursors.Hand;
            MinimumSize = new Size(80, 24);
        }

        public void SetFraction(double value)
        {
            double clamped = Math.Max(0d, Math.Min(1d, value));
            if (Math.Abs(clamped - fraction) < 0.0001d) return;
            fraction = clamped;
            Invalidate();
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            base.OnPaint(e);
            e.Graphics.SmoothingMode = SmoothingMode.AntiAlias;
            int pad = 9;
            int trackW = Math.Max(1, ClientSize.Width - pad * 2);
            int cy = ClientSize.Height / 2;
            Rectangle track = new Rectangle(pad, cy - 3, trackW, 6);
            using (SolidBrush bg = new SolidBrush(Color.FromArgb(78, 79, 82)))
            {
                e.Graphics.FillRectangle(bg, track);
            }
            int filledW = Math.Max(0, Math.Min(trackW, (int)Math.Round(trackW * fraction)));
            if (filledW > 0)
            {
                using (SolidBrush fg = new SolidBrush(Color.FromArgb(245, 166, 35)))
                {
                    e.Graphics.FillRectangle(fg, track.Left, track.Top, filledW, track.Height);
                }
            }
            int knobX = track.Left + filledW;
            int r = dragging ? 8 : 6;
            using (SolidBrush knob = new SolidBrush(Color.FromArgb(255, 212, 118)))
            {
                e.Graphics.FillEllipse(knob, knobX - r, cy - r, r * 2, r * 2);
            }
        }

        protected override void OnMouseDown(MouseEventArgs e)
        {
            base.OnMouseDown(e);
            if (e.Button != MouseButtons.Left) return;
            dragging = true;
            EventHandler h = SeekStarted;
            if (h != null) h(this, EventArgs.Empty);
            UpdateFromMouse(e.X);
        }

        protected override void OnMouseMove(MouseEventArgs e)
        {
            base.OnMouseMove(e);
            if (dragging) UpdateFromMouse(e.X);
        }

        protected override void OnMouseUp(MouseEventArgs e)
        {
            base.OnMouseUp(e);
            if (!dragging || e.Button != MouseButtons.Left) return;
            UpdateFromMouse(e.X);
            dragging = false;
            Invalidate();
            EventHandler h = SeekCompleted;
            if (h != null) h(this, EventArgs.Empty);
        }

        private void UpdateFromMouse(int x)
        {
            int pad = 9;
            int w = Math.Max(1, ClientSize.Width - pad * 2);
            SetFraction((x - pad) / (double)w);
            EventHandler h = SeekChanged;
            if (h != null) h(this, EventArgs.Empty);
        }
    }

    internal sealed class ReviewNativeEpisodeEntry
    {
        public string Root;
        public string FullPath;
        public string DisplayName;

        public override string ToString()
        {
            return DisplayName ?? Path.GetFileName(FullPath ?? "");
        }
    }

    /// <summary>
    /// Standalone / Dockable Native LibVLC Review Player Panel with:
    /// - Non-C drive 4MB sequential pre-caching (original MainForm.ReviewNativePlayer.cs)
    /// - Software decoding (--avcodec-hw=none) to eliminate D3D/WebView2 green-screen artifacts
    /// - Native folder batch video selection (BeginInvoke safe)
    /// - Ctrl+1 frame capture with burnt-in filename + millisecond timecode watermark -> Clipboard + disk
    /// - Side-by-side Jianying window docking linkage
    /// </summary>
    internal sealed class ReviewNativePlayerPanel : UserControl
    {
        private static readonly HashSet<string> SupportedVideoExts = new HashSet<string>(StringComparer.OrdinalIgnoreCase)
        {
            ".mp4", ".mov", ".mkv", ".avi", ".wmv", ".m4v", ".webm", ".ts", ".m2ts", ".flv"
        };

        [DllImport("user32.dll", SetLastError = true)]
        private static extern bool MoveWindow(IntPtr hWnd, int x, int y, int width, int height, bool repaint);

        [DllImport("user32.dll")]
        private static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);

        [DllImport("user32.dll")]
        private static extern bool SetForegroundWindow(IntPtr hWnd);

        private const int SW_RESTORE = 9;

        private readonly string appBaseDir;
        private readonly Action<Dictionary<string, object>> emitToWeb;
        private readonly LibVlcReflectionEngine engine = new LibVlcReflectionEngine();
        private readonly Panel videoHost;
        private readonly ComboBox episodeCombo;
        private readonly ComboBox rateCombo;
        private readonly Button playPauseBtn;
        private readonly ReviewNativeSeekBar seekBar;
        private readonly Label timeLabel;
        private readonly Label statusLabel;
        private readonly System.Windows.Forms.Timer uiTimer;

        private string dramaName = "未命名剧集";
        private string currentFolder = "";
        private string currentVideoPath = "";
        private string cachedSourcePath = "";
        private string cachedLocalPath = "";
        private string cacheSessionDir = "";
        private float playbackRate = 1.0f;
        private bool seekDragging;
        private bool resumeAfterSeek;
        private long frameStepCursor = -1;
        private int cacheGeneration;
        private CancellationTokenSource cacheCts;

        public ReviewNativePlayerPanel(string baseDir, Action<Dictionary<string, object>> webEmitter)
        {
            appBaseDir = baseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            emitToWeb = webEmitter;

            Dock = DockStyle.Fill;
            BackColor = Color.FromArgb(24, 24, 26);
            ForeColor = Color.White;
            Font = new Font("Microsoft YaHei UI", 9f);

            var root = new TableLayoutPanel
            {
                Dock = DockStyle.Fill,
                ColumnCount = 1,
                RowCount = 4,
                BackColor = Color.FromArgb(24, 24, 26),
                Margin = Padding.Empty,
                Padding = Padding.Empty
            };
            root.RowStyles.Add(new RowStyle(SizeType.Absolute, 44));
            root.RowStyles.Add(new RowStyle(SizeType.Percent, 100));
            root.RowStyles.Add(new RowStyle(SizeType.Absolute, 42));
            root.RowStyles.Add(new RowStyle(SizeType.Absolute, 38));
            Controls.Add(root);

            // Row 0: Top toolbar
            var topBar = new FlowLayoutPanel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(40, 38, 35),
                Padding = new Padding(8, 6, 8, 4),
                WrapContents = false
            };
            root.Controls.Add(topBar, 0, 0);

            Button btnFolder = MakeToolButton("选文件夹", delegate { BeginPickFolderAsync(); });
            Button btnCapture = MakeToolButton("截图 Ctrl+1", delegate { CaptureCurrentFrameWithWatermark(); });
            Button btnDockJy = MakeToolButton("停靠剪映联动", delegate { DockSideBySideWithJianying(); });
            topBar.Controls.Add(btnFolder);
            topBar.Controls.Add(btnCapture);
            topBar.Controls.Add(btnDockJy);

            statusLabel = new Label
            {
                AutoSize = false,
                Width = 420,
                Height = 28,
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = Color.FromArgb(230, 214, 185),
                Text = "原生 LibVLC 软解播放器就绪（防绿屏 · 4MB 非 C 盘预缓存）",
                AutoEllipsis = true,
                Margin = new Padding(8, 0, 0, 0)
            };
            topBar.Controls.Add(statusLabel);

            // Row 1: Video canvas
            videoHost = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.Black
            };
            root.Controls.Add(videoHost, 0, 1);

            // Row 2: Playback & frame-step controls
            var ctrlTable = new TableLayoutPanel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(31, 31, 33),
                ColumnCount = 6,
                RowCount = 1,
                Padding = new Padding(8, 4, 8, 4)
            };
            ctrlTable.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute, 62));
            ctrlTable.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute, 66));
            ctrlTable.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute, 62));
            ctrlTable.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute, 76));
            ctrlTable.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
            ctrlTable.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute, 182));
            root.Controls.Add(ctrlTable, 0, 2);

            Button prevBtn = MakeToolButton("◀ 1帧", delegate { StepFrame(-1); });
            prevBtn.Dock = DockStyle.Fill;
            playPauseBtn = MakeToolButton("播放", delegate { TogglePlayPause(); });
            playPauseBtn.Dock = DockStyle.Fill;
            Button nextBtn = MakeToolButton("1帧 ▶", delegate { StepFrame(1); });
            nextBtn.Dock = DockStyle.Fill;

            rateCombo = new ComboBox
            {
                Dock = DockStyle.Fill,
                DropDownStyle = ComboBoxStyle.DropDownList,
                FlatStyle = FlatStyle.Flat,
                BackColor = Color.FromArgb(49, 49, 51),
                ForeColor = Color.White
            };
            rateCombo.Items.AddRange(new object[] { "0.75x", "1.0x", "1.5x", "2.0x", "3.0x" });
            rateCombo.SelectedIndex = 1;
            rateCombo.SelectedIndexChanged += delegate
            {
                float[] rates = new float[] { 0.75f, 1.0f, 1.5f, 2.0f, 3.0f };
                int idx = rateCombo.SelectedIndex;
                if (idx >= 0 && idx < rates.Length)
                {
                    playbackRate = rates[idx];
                    engine.SetRate(playbackRate);
                    SetStatus("播放倍速已调整为 " + rates[idx].ToString("0.##") + "x");
                }
            };

            seekBar = new ReviewNativeSeekBar { Dock = DockStyle.Fill };
            seekBar.SeekStarted += delegate
            {
                seekDragging = true;
                resumeAfterSeek = engine.IsPlaying;
                engine.SetPause(true);
            };
            seekBar.SeekChanged += delegate
            {
                if (seekDragging) RefreshTimeUi(true);
            };
            seekBar.SeekCompleted += delegate
            {
                long len = engine.LengthMs;
                if (len > 0)
                {
                    long target = (long)Math.Round(seekBar.Fraction * len);
                    engine.TimeMs = target;
                    frameStepCursor = target;
                }
                seekDragging = false;
                if (resumeAfterSeek) engine.SetPause(false);
                resumeAfterSeek = false;
                RefreshTimeUi(false);
            };

            timeLabel = new Label
            {
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleRight,
                ForeColor = Color.White,
                Font = new Font("Consolas", 8.5f),
                Text = "00:00:00.000 / 00:00:00.000"
            };

            ctrlTable.Controls.Add(prevBtn, 0, 0);
            ctrlTable.Controls.Add(playPauseBtn, 1, 0);
            ctrlTable.Controls.Add(nextBtn, 2, 0);
            ctrlTable.Controls.Add(rateCombo, 3, 0);
            ctrlTable.Controls.Add(seekBar, 4, 0);
            ctrlTable.Controls.Add(timeLabel, 5, 0);

            // Row 3: Episode selector
            var epRow = new TableLayoutPanel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(35, 34, 33),
                ColumnCount = 2,
                RowCount = 1,
                Padding = new Padding(8, 5, 8, 5)
            };
            epRow.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute, 76));
            epRow.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
            root.Controls.Add(epRow, 0, 3);

            epRow.Controls.Add(new Label
            {
                Dock = DockStyle.Fill,
                Text = "当前剧集",
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = Color.FromArgb(228, 218, 200)
            }, 0, 0);

            episodeCombo = new ComboBox
            {
                Dock = DockStyle.Fill,
                DropDownStyle = ComboBoxStyle.DropDownList,
                FlatStyle = FlatStyle.Flat,
                BackColor = Color.FromArgb(49, 49, 51),
                ForeColor = Color.White
            };
            episodeCombo.SelectedIndexChanged += delegate
            {
                ReviewNativeEpisodeEntry entry = episodeCombo.SelectedItem as ReviewNativeEpisodeEntry;
                if (entry != null && !string.Equals(entry.FullPath, currentVideoPath, StringComparison.OrdinalIgnoreCase))
                {
                    OpenVideoFile(entry.FullPath, dramaName);
                }
            };
            epRow.Controls.Add(episodeCombo, 1, 0);

            engine.StatusChanged += delegate(string msg)
            {
                SafeUi(delegate { SetStatus(msg); });
            };
            engine.PlaybackStateChanged += delegate(bool playing)
            {
                SafeUi(delegate { playPauseBtn.Text = playing ? "暂停" : "播放"; });
            };
            engine.EndReached += delegate
            {
                SafeUi(delegate
                {
                    playPauseBtn.Text = "播放";
                    SetStatus("当前集播放完毕，正在清理非 C 盘预缓存…");
                    CleanupCurrentCachedFileAsync();
                });
            };

            uiTimer = new System.Windows.Forms.Timer { Interval = 200 };
            uiTimer.Tick += delegate { RefreshTimeUi(false); };
            uiTimer.Start();
        }

        private static Button MakeToolButton(string text, Action onClick)
        {
            Button b = new Button
            {
                Text = text,
                AutoSize = true,
                Height = 28,
                FlatStyle = FlatStyle.Flat,
                BackColor = Color.FromArgb(56, 53, 49),
                ForeColor = Color.FromArgb(245, 236, 220),
                Cursor = Cursors.Hand,
                Margin = new Padding(0, 0, 6, 0)
            };
            b.FlatAppearance.BorderColor = Color.FromArgb(95, 86, 74);
            b.Click += delegate { if (onClick != null) onClick(); };
            return b;
        }

        private void SafeUi(Action action)
        {
            if (IsDisposed || !IsHandleCreated) return;
            try { BeginInvoke(action); } catch { }
        }

        private void SetStatus(string msg)
        {
            if (!IsDisposed && statusLabel != null)
            {
                statusLabel.Text = msg ?? "";
            }
            EmitEvent("review_player_state", new Dictionary<string, object>
            {
                { "status", msg ?? "" },
                { "videoPath", currentVideoPath },
                { "folderPath", currentFolder },
                { "timestampMs", engine.TimeMs },
                { "playing", engine.IsPlaying }
            });
        }

        private void EmitEvent(string type, Dictionary<string, object> payload)
        {
            if (emitToWeb == null) return;
            payload["type"] = type;
            try { emitToWeb(payload); } catch { }
        }

        private void EnsureEngineMounted()
        {
            if (engine.IsReady) return;
            engine.Initialize(appBaseDir);
            videoHost.Controls.Clear();
            videoHost.Controls.Add(engine.VideoViewControl);
            engine.VideoViewControl.BringToFront();
        }

        public void BeginPickFolderAsync()
        {
            // Strict anti-deadlock rule: always dispatch modal dialogs via BeginInvoke!
            SafeUi(delegate
            {
                Form owner = FindForm();
                NativeDialogResult res = NativeFileDialogs.PickFolder(owner, "选择审片成片文件夹（支持 .mp4/.mkv/.mov/.avi/.flv 等全格式）", currentFolder);
                if (res != null && res.Ok && !string.IsNullOrWhiteSpace(res.Path))
                {
                    LoadFolder(res.Path, dramaName);
                }
            });
        }

        public void LoadFolder(string folderPath, string title)
        {
            if (!string.IsNullOrWhiteSpace(title)) dramaName = title.Trim();
            if (string.IsNullOrWhiteSpace(folderPath)) return;

            string resolved = NasDualActiveResolver.ResolveDirectory(folderPath.Trim());
            if (string.IsNullOrEmpty(resolved)) resolved = folderPath.Trim();
            if (!Directory.Exists(resolved))
            {
                SetStatus("目录不存在或无法访问：" + resolved);
                return;
            }
            currentFolder = resolved;
            var found = new List<string>();
            CollectVideos(resolved, 0, found);
            found.Sort(delegate(string a, string b)
            {
                return string.Compare(NaturalKey(a), NaturalKey(b), StringComparison.CurrentCultureIgnoreCase);
            });

            episodeCombo.BeginUpdate();
            episodeCombo.Items.Clear();
            for (int i = 0; i < found.Count; i++)
            {
                string f = found[i];
                episodeCombo.Items.Add(new ReviewNativeEpisodeEntry
                {
                    Root = resolved,
                    FullPath = f,
                    DisplayName = RelativeLabel(resolved, f)
                });
            }
            episodeCombo.EndUpdate();

            SetStatus(found.Count > 0
                ? "已批量载入 " + found.Count + " 个全格式成片，自动预缓存首集…"
                : "所选文件夹中未找到支持的视频文件。");

            if (found.Count > 0)
            {
                episodeCombo.SelectedIndex = 0;
                OpenVideoFile(found[0], dramaName);
            }
        }

        private static void CollectVideos(string dir, int depth, List<string> acc)
        {
            if (acc.Count >= 2000) return;
            try
            {
                string[] files = Directory.GetFiles(dir);
                for (int i = 0; i < files.Length && acc.Count < 2000; i++)
                {
                    if (SupportedVideoExts.Contains(Path.GetExtension(files[i])))
                    {
                        acc.Add(files[i]);
                    }
                }
                if (depth < 2)
                {
                    string[] subDirs = Directory.GetDirectories(dir);
                    for (int i = 0; i < subDirs.Length && acc.Count < 2000; i++)
                    {
                        CollectVideos(subDirs[i], depth + 1, acc);
                    }
                }
            }
            catch { }
        }

        private static string NaturalKey(string s)
        {
            return Regex.Replace(s ?? "", @"\d+", delegate(Match m) { return m.Value.PadLeft(12, '0'); });
        }

        private static string RelativeLabel(string root, string full)
        {
            string prefix = (root ?? "").TrimEnd('\\', '/') + Path.DirectorySeparatorChar;
            if ((full ?? "").StartsWith(prefix, StringComparison.OrdinalIgnoreCase))
            {
                return full.Substring(prefix.Length);
            }
            return Path.GetFileName(full ?? "");
        }

        public void OpenVideoFile(string videoPath, string title)
        {
            if (!string.IsNullOrWhiteSpace(title)) dramaName = title.Trim();
            if (string.IsNullOrWhiteSpace(videoPath)) return;

            string resolved = NasDualActiveResolver.ResolveFile(videoPath.Trim());
            if (string.IsNullOrEmpty(resolved)) resolved = videoPath.Trim();
            if (!File.Exists(resolved))
            {
                SetStatus("视频文件不存在：" + resolved);
                return;
            }
            currentVideoPath = resolved;
            if (string.Equals(cachedSourcePath, resolved, StringComparison.OrdinalIgnoreCase) && File.Exists(cachedLocalPath))
            {
                StartLocalPlayback(cachedLocalPath);
                return;
            }

            if (cacheCts != null)
            {
                try { cacheCts.Cancel(); } catch { }
            }
            int gen = ++cacheGeneration;
            CancellationTokenSource cts = new CancellationTokenSource();
            cacheCts = cts;
            engine.StopAndReleaseMedia();
            CleanupCurrentCachedFileAsync();
            PrepareCacheAndPlayAsync(resolved, gen, cts);
        }

        private async void PrepareCacheAndPlayAsync(string sourceVideo, int gen, CancellationTokenSource cts)
        {
            string partialPath = "";
            string finalPath = "";
            try
            {
                long length = new FileInfo(sourceVideo).Length;
                string cacheDir = TryEnsureNonCDriveCacheDir(length);
                if (string.IsNullOrEmpty(cacheDir))
                {
                    // Machine has only C: drive or low space -> play directly without creating C: temp bloat
                    SafeUi(delegate
                    {
                        if (gen == cacheGeneration)
                        {
                            SetStatus("未发现可用非 C 盘，直接软解播放：" + Path.GetFileName(sourceVideo));
                            StartLocalPlayback(sourceVideo);
                        }
                    });
                    return;
                }

                string ext = Path.GetExtension(sourceVideo);
                if (string.IsNullOrWhiteSpace(ext) || ext.Length > 12) ext = ".video";
                finalPath = Path.Combine(cacheDir, Guid.NewGuid().ToString("N") + ext);
                partialPath = finalPath + ".partial";

                SetStatus("正在 4MB 流式预缓存到非 C 盘：" + Path.GetFileName(sourceVideo) + " 0%");
                await Task.Run(delegate
                {
                    CopyWith4MBBuffer(sourceVideo, partialPath, finalPath, cts.Token);
                });

                cts.Token.ThrowIfCancellationRequested();
                if (gen != cacheGeneration || !string.Equals(sourceVideo, currentVideoPath, StringComparison.OrdinalIgnoreCase))
                {
                    DeleteFileQuietly(finalPath);
                    return;
                }
                cachedSourcePath = sourceVideo;
                cachedLocalPath = finalPath;
                SafeUi(delegate { StartLocalPlayback(finalPath); });
            }
            catch (OperationCanceledException)
            {
                DeleteFileQuietly(partialPath);
                DeleteFileQuietly(finalPath);
            }
            catch (Exception ex)
            {
                DeleteFileQuietly(partialPath);
                DeleteFileQuietly(finalPath);
                if (gen == cacheGeneration)
                {
                    SafeUi(delegate
                    {
                        SetStatus("预缓存回退直播（" + ex.Message + "）");
                        StartLocalPlayback(sourceVideo);
                    });
                }
            }
            finally
            {
                try { cts.Dispose(); } catch { }
                if (ReferenceEquals(cacheCts, cts)) cacheCts = null;
            }
        }

        private void CopyWith4MBBuffer(string src, string partialDst, string finalDst, CancellationToken token)
        {
            const int bufferSize = 4 * 1024 * 1024; // 4MB sequential pre-cache buffer
            long total = new FileInfo(src).Length;
            long copied = 0;
            int lastPct = -1;

            using (var input = new FileStream(src, FileMode.Open, FileAccess.Read, FileShare.ReadWrite | FileShare.Delete, bufferSize, FileOptions.SequentialScan))
            using (var output = new FileStream(partialDst, FileMode.CreateNew, FileAccess.Write, FileShare.None, bufferSize, FileOptions.SequentialScan))
            {
                byte[] buf = new byte[bufferSize];
                while (true)
                {
                    token.ThrowIfCancellationRequested();
                    int read = input.Read(buf, 0, buf.Length);
                    if (read <= 0) break;
                    output.Write(buf, 0, read);
                    copied += read;
                    int pct = total <= 0 ? 0 : (int)Math.Min(99L, copied * 100L / total);
                    if (pct >= lastPct + 5)
                    {
                        lastPct = pct;
                        int capturedPct = pct;
                        SafeUi(delegate
                        {
                            if (!token.IsCancellationRequested)
                            {
                                SetStatus("正在 4MB 预缓存到非 C 盘：" + Path.GetFileName(src) + " " + capturedPct + "%");
                            }
                        });
                    }
                }
                output.Flush(true);
            }
            token.ThrowIfCancellationRequested();
            File.Move(partialDst, finalDst);
        }

        private string TryEnsureNonCDriveCacheDir(long requiredBytes)
        {
            if (!string.IsNullOrEmpty(cacheSessionDir) && Directory.Exists(cacheSessionDir))
            {
                return cacheSessionDir;
            }
            string sysRoot = (Path.GetPathRoot(Environment.SystemDirectory) ?? "C:\\").TrimEnd('\\');
            DriveInfo best = null;
            long bestFree = -1;
            DriveInfo[] drives = DriveInfo.GetDrives();
            for (int i = 0; i < drives.Length; i++)
            {
                DriveInfo d = drives[i];
                try
                {
                    if (!d.IsReady || d.DriveType != DriveType.Fixed) continue;
                    string root = d.RootDirectory.FullName.TrimEnd('\\');
                    if (string.Equals(root, "C:", StringComparison.OrdinalIgnoreCase) ||
                        string.Equals(root, sysRoot, StringComparison.OrdinalIgnoreCase))
                    {
                        continue;
                    }
                    if (d.AvailableFreeSpace < requiredBytes + 256L * 1024 * 1024) continue;
                    if (d.AvailableFreeSpace > bestFree)
                    {
                        bestFree = d.AvailableFreeSpace;
                        best = d;
                    }
                }
                catch { }
            }
            if (best == null) return "";

            string cacheRoot = Path.Combine(best.RootDirectory.FullName, "HuahuaToolboxReviewCache");
            Directory.CreateDirectory(cacheRoot);
            CleanupAbandonedSessions(cacheRoot);
            cacheSessionDir = Path.Combine(cacheRoot, "session-" + Process.GetCurrentProcess().Id + "-" + Guid.NewGuid().ToString("N"));
            Directory.CreateDirectory(cacheSessionDir);
            return cacheSessionDir;
        }

        private static void CleanupAbandonedSessions(string cacheRoot)
        {
            try
            {
                string[] dirs = Directory.GetDirectories(cacheRoot, "session-*", SearchOption.TopDirectoryOnly);
                for (int i = 0; i < dirs.Length; i++)
                {
                    string d = dirs[i];
                    bool active = false;
                    string[] parts = Path.GetFileName(d).Split('-');
                    int pid;
                    if (parts.Length >= 3 && int.TryParse(parts[1], out pid))
                    {
                        try
                        {
                            using (Process p = Process.GetProcessById(pid))
                            {
                                active = !p.HasExited;
                            }
                        }
                        catch { active = false; }
                    }
                    if (!active || Directory.GetLastWriteTimeUtc(d) < DateTime.UtcNow.AddHours(-24))
                    {
                        try { Directory.Delete(d, true); } catch { }
                    }
                }
            }
            catch { }
        }

        private void StartLocalPlayback(string localPath)
        {
            try
            {
                EnsureEngineMounted();
                bool ok = engine.PlayLocalFile(localPath, playbackRate);
                if (!ok)
                {
                    SetStatus("LibVLC 播放器未接受当前视频文件：" + Path.GetFileName(localPath));
                    return;
                }
                frameStepCursor = -1;
                playPauseBtn.Text = "暂停";
                SetStatus("正在软解播放（--avcodec-hw=none）：" + Path.GetFileName(currentVideoPath));
            }
            catch (Exception ex)
            {
                SetStatus("原生播放器启动失败：" + ex.Message);
            }
        }

        public void TogglePlayPause()
        {
            if (!engine.IsReady) return;
            bool playing = engine.IsPlaying;
            engine.SetPause(playing);
            playPauseBtn.Text = playing ? "播放" : "暂停";
            SetStatus(playing ? "已暂停，可按 Ctrl+1 截屏或逐帧步进" : "继续播放");
        }

        public void SeekToMs(long ms)
        {
            if (!engine.IsReady) return;
            long clamped = Math.Max(0L, ms);
            engine.TimeMs = clamped;
            frameStepCursor = clamped;
            RefreshTimeUi(false);
        }

        public void StepFrame(int delta)
        {
            if (!engine.IsReady || string.IsNullOrEmpty(currentVideoPath)) return;
            engine.SetPause(true);
            playPauseBtn.Text = "播放";
            float fps = engine.Fps;
            long frameMs = Math.Max(1L, (long)Math.Round(1000d / fps));
            long len = engine.LengthMs;
            long cur = frameStepCursor >= 0 ? frameStepCursor : engine.TimeMs;
            long target = Math.Max(0L, cur + (delta * frameMs));
            if (len > 0 && target >= len) target = len - 1;
            engine.TimeMs = target;
            frameStepCursor = target;
            RefreshTimeUi(false);
            SetStatus(delta > 0 ? "已前进 1 帧" : "已后退 1 帧");
        }

        /// <summary>
        /// Captures the active video frame with burnt-in filename + millisecond timecode watermark,
        /// writes it directly to the Windows system clipboard, saves a PNG under MyPictures\花花审片截图,
        /// and posts the result back to WebView2 UI.
        /// </summary>
        public void CaptureCurrentFrameWithWatermark()
        {
            SafeUi(delegate
            {
                try
                {
                    if (videoHost == null || videoHost.IsDisposed || videoHost.ClientSize.Width < 8 || videoHost.ClientSize.Height < 8)
                    {
                        SetStatus("视频画面尚未就绪，无法截屏。");
                        return;
                    }
                    long ms = engine.TimeMs;
                    string tc = FormatTimecode(ms);
                    Point screenOrigin = videoHost.PointToScreen(Point.Empty);
                    using (Bitmap bmp = new Bitmap(videoHost.ClientSize.Width, videoHost.ClientSize.Height, PixelFormat.Format32bppArgb))
                    {
                        using (Graphics g = Graphics.FromImage(bmp))
                        {
                            g.CopyFromScreen(screenOrigin, Point.Empty, bmp.Size);
                            int barH = Math.Max(42, bmp.Height / 12);
                            using (SolidBrush barBrush = new SolidBrush(Color.FromArgb(190, 14, 14, 16)))
                            {
                                g.FillRectangle(barBrush, 0, bmp.Height - barH, bmp.Width, barH);
                            }
                            string epName = string.IsNullOrEmpty(currentVideoPath) ? dramaName : Path.GetFileName(currentVideoPath);
                            string label = epName + "    " + tc;
                            float fontSize = Math.Max(12f, bmp.Width / 62f);
                            using (Font font = new Font("Microsoft YaHei UI", fontSize, FontStyle.Bold))
                            using (SolidBrush textBrush = new SolidBrush(Color.White))
                            {
                                int ty = bmp.Height - barH + Math.Max(4, (barH - font.Height) / 2);
                                g.DrawString(label, font, textBrush, 14, ty);
                            }
                        }

                        // Pause right after capturing so reviewer can immediately paste & annotate
                        if (engine.IsPlaying)
                        {
                            engine.SetPause(true);
                            playPauseBtn.Text = "播放";
                        }

                        string saveDir = Path.Combine(
                            Environment.GetFolderPath(Environment.SpecialFolder.MyPictures),
                            "花花审片截图",
                            SafeFileName(dramaName),
                            DateTime.Today.ToString("yyyy-MM-dd"));
                        Directory.CreateDirectory(saveDir);
                        string stem = SafeFileName(Path.GetFileNameWithoutExtension(string.IsNullOrEmpty(currentVideoPath) ? "frame" : currentVideoPath));
                        string savePath = Path.Combine(saveDir, DateTime.Now.ToString("HH-mm-ss-fff") + "_" + stem + ".png");
                        bmp.Save(savePath, ImageFormat.Png);
                        Clipboard.SetImage(bmp);

                        SetStatus("截图已复制剪贴板并保存：" + savePath);
                        EmitEvent("review_player_capture", new Dictionary<string, object>
                        {
                            { "ok", true },
                            { "capturePath", savePath },
                            { "timestampMs", ms },
                            { "timecode", tc },
                            { "videoPath", currentVideoPath },
                            { "copiedToClipboard", true }
                        });
                    }
                }
                catch (Exception ex)
                {
                    SetStatus("带水印截屏失败：" + ex.Message);
                }
            });
        }

        public void DockSideBySideWithJianying()
        {
            SafeUi(delegate
            {
                try
                {
                    IntPtr jyHwnd = FindJianyingMainWindow();
                    if (jyHwnd == IntPtr.Zero)
                    {
                        string jyExe = CodexEditRuntimeResolver.ResolveJianyingExe();
                        if (!string.IsNullOrEmpty(jyExe) && File.Exists(jyExe))
                        {
                            Process.Start(new ProcessStartInfo(jyExe) { UseShellExecute = true });
                            SetStatus("正在启动剪映专业版，请等待窗口出现后再次点击「停靠剪映联动」。");
                            return;
                        }
                        SetStatus("未检测到运行中的剪映窗口，也未找到本机剪映安装目录。");
                        return;
                    }

                    Form hostForm = FindForm();
                    Screen scr = hostForm != null ? Screen.FromControl(hostForm) : Screen.PrimaryScreen;
                    Rectangle wa = scr.WorkingArea;
                    int leftW = (int)Math.Round(wa.Width * 0.45);
                    int rightW = wa.Width - leftW;

                    if (hostForm != null)
                    {
                        hostForm.WindowState = FormWindowState.Normal;
                        hostForm.Bounds = new Rectangle(wa.Left, wa.Top, leftW, wa.Height);
                    }
                    ShowWindow(jyHwnd, SW_RESTORE);
                    MoveWindow(jyHwnd, wa.Left + leftW, wa.Top, rightW, wa.Height, true);
                    SetForegroundWindow(jyHwnd);
                    SetStatus("已与剪映专业版完成左右并排停靠联动！");
                }
                catch (Exception ex)
                {
                    SetStatus("剪映停靠联动失败：" + ex.Message);
                }
            });
        }

        private static IntPtr FindJianyingMainWindow()
        {
            string[] names = new string[] { "JianyingPro", "CapCut" };
            for (int n = 0; n < names.Length; n++)
            {
                try
                {
                    Process[] procs = Process.GetProcessesByName(names[n]);
                    for (int i = 0; i < procs.Length; i++)
                    {
                        try
                        {
                            if (procs[i].MainWindowHandle != IntPtr.Zero)
                            {
                                return procs[i].MainWindowHandle;
                            }
                        }
                        finally { procs[i].Dispose(); }
                    }
                }
                catch { }
            }
            return IntPtr.Zero;
        }

        private void RefreshTimeUi(bool fromSeekBar)
        {
            if (IsDisposed || !engine.IsReady) return;
            long len = engine.LengthMs;
            long cur = fromSeekBar && len > 0 ? (long)Math.Round(seekBar.Fraction * len) : engine.TimeMs;
            if (!seekDragging && len > 0)
            {
                seekBar.SetFraction(cur / (double)len);
            }
            timeLabel.Text = FormatTimecode(cur) + " / " + FormatTimecode(len);
        }

        private static string FormatTimecode(long ms)
        {
            TimeSpan ts = TimeSpan.FromMilliseconds(Math.Max(0L, ms));
            return string.Format("{0:00}:{1:00}:{2:00}.{3:000}", (int)ts.TotalHours, ts.Minutes, ts.Seconds, ts.Milliseconds);
        }

        private static string SafeFileName(string raw)
        {
            string s = (raw ?? "").Trim();
            char[] bad = Path.GetInvalidFileNameChars();
            for (int i = 0; i < bad.Length; i++) s = s.Replace(bad[i], '_');
            return s.Length == 0 ? "review" : s;
        }

        private void CleanupCurrentCachedFileAsync()
        {
            string path = cachedLocalPath;
            cachedLocalPath = "";
            cachedSourcePath = "";
            if (string.IsNullOrEmpty(path)) return;
            Task.Run(delegate { DeleteFileQuietly(path); });
        }

        private static void DeleteFileQuietly(string path)
        {
            if (string.IsNullOrWhiteSpace(path)) return;
            for (int i = 0; i < 8; i++)
            {
                try
                {
                    if (File.Exists(path)) File.Delete(path);
                    if (!File.Exists(path)) break;
                }
                catch { }
                Thread.Sleep(200);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                if (cacheCts != null) { try { cacheCts.Cancel(); cacheCts.Dispose(); } catch { } cacheCts = null; }
                try { uiTimer.Stop(); uiTimer.Dispose(); } catch { }
                engine.Dispose();
                DeleteFileQuietly(cachedLocalPath);
                if (!string.IsNullOrEmpty(cacheSessionDir))
                {
                    try { if (Directory.Exists(cacheSessionDir)) Directory.Delete(cacheSessionDir, true); } catch { }
                }
            }
            base.Dispose(disposing);
        }
    }

    internal sealed class ReviewNativePlayerForm : Form
    {
        private readonly ReviewNativePlayerPanel panel;

        public ReviewNativePlayerPanel PlayerPanel { get { return panel; } }

        public ReviewNativePlayerForm(string appBaseDir, Action<Dictionary<string, object>> emitToWeb)
        {
            Text = "花花 · 原生审片播放器（LibVLC 软解防绿屏 · Ctrl+1 水印截屏）";
            Size = new Size(1060, 700);
            MinimumSize = new Size(720, 480);
            StartPosition = FormStartPosition.CenterScreen;
            BackColor = Color.FromArgb(24, 24, 26);

            panel = new ReviewNativePlayerPanel(appBaseDir, emitToWeb);
            Controls.Add(panel);
        }

        protected override bool ProcessCmdKey(ref Message msg, Keys keyData)
        {
            if (keyData == (Keys.Control | Keys.D1) || keyData == (Keys.Control | Keys.NumPad1))
            {
                panel.CaptureCurrentFrameWithWatermark();
                return true;
            }
            if (keyData == Keys.Space)
            {
                panel.TogglePlayPause();
                return true;
            }
            if (keyData == Keys.Left)
            {
                panel.StepFrame(-1);
                return true;
            }
            if (keyData == Keys.Right)
            {
                panel.StepFrame(1);
                return true;
            }
            return base.ProcessCmdKey(ref msg, keyData);
        }
    }

    /// <summary>
    /// Host controller for Program.cs wiring. Handles review native player messages:
    /// open_review_player / review_player_load_folder / review_player_seek / review_player_capture /
    /// review_player_dock_jianying / hide_review_player.
    /// </summary>
    internal sealed class ReviewNativePlayerHostController : IDisposable
    {
        private readonly Form ownerForm;
        private readonly string appBaseDir;
        private readonly Action<Dictionary<string, object>> postToWeb;
        private ReviewNativePlayerForm floatingForm;
        private ReviewNativePlayerPanel dockedPanel;
        private bool disposed;

        public ReviewNativePlayerHostController(Form owner, string baseDir, Action<Dictionary<string, object>> webPoster)
        {
            ownerForm = owner;
            appBaseDir = baseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            postToWeb = webPoster;
        }

        public bool HandleShortcutKey(Keys keyData)
        {
            ReviewNativePlayerPanel active = GetActivePanel();
            if (active == null) return false;
            if (keyData == (Keys.Control | Keys.D1) || keyData == (Keys.Control | Keys.NumPad1))
            {
                active.CaptureCurrentFrameWithWatermark();
                return true;
            }
            return false;
        }

        public bool HandleMessage(string action, Dictionary<string, object> payload, Rectangle dockBounds)
        {
            if (disposed || string.IsNullOrWhiteSpace(action)) return false;
            string act = action.Trim().ToLowerInvariant();
            switch (act)
            {
                case "open_review_player":
                    {
                        string mode = JsonHelper.GetString(payload, "mode", "window");
                        string videoPath = JsonHelper.GetString(payload, "videoPath", "");
                        string folderPath = JsonHelper.GetString(payload, "folderPath", "");
                        string dramaTitle = JsonHelper.GetString(payload, "dramaTitle", "");
                        OpenOrFocus(mode, dockBounds, videoPath, folderPath, dramaTitle);
                        return true;
                    }
                case "review_player_load_folder":
                    {
                        ReviewNativePlayerPanel p = EnsureWindowPanel();
                        string folder = JsonHelper.GetString(payload, "folderPath", "");
                        string title = JsonHelper.GetString(payload, "dramaTitle", "");
                        if (string.IsNullOrWhiteSpace(folder)) p.BeginPickFolderAsync();
                        else p.LoadFolder(folder, title);
                        return true;
                    }
                case "review_player_seek":
                    {
                        ReviewNativePlayerPanel p = GetActivePanel();
                        if (p != null) p.SeekToMs(JsonHelper.GetInt(payload, "timestampMs", 0));
                        return true;
                    }
                case "review_player_capture":
                    {
                        ReviewNativePlayerPanel p = GetActivePanel();
                        if (p != null) p.CaptureCurrentFrameWithWatermark();
                        return true;
                    }
                case "review_player_dock_jianying":
                    {
                        ReviewNativePlayerPanel p = EnsureWindowPanel();
                        p.DockSideBySideWithJianying();
                        return true;
                    }
                case "hide_review_player":
                    HideDocked();
                    return true;
                default:
                    return false;
            }
        }

        public void OpenOrFocus(string mode, Rectangle dockBounds, string videoPath, string folderPath, string dramaTitle)
        {
            if (string.Equals(mode, "dock", StringComparison.OrdinalIgnoreCase) && ownerForm != null && !ownerForm.IsDisposed && dockBounds.Width >= 100 && dockBounds.Height >= 80)
            {
                if (dockedPanel == null || dockedPanel.IsDisposed)
                {
                    dockedPanel = new ReviewNativePlayerPanel(appBaseDir, postToWeb);
                    ownerForm.Controls.Add(dockedPanel);
                }
                dockedPanel.Dock = DockStyle.None;
                dockedPanel.Bounds = dockBounds;
                dockedPanel.Visible = true;
                dockedPanel.BringToFront();
                LoadTargetIntoPanel(dockedPanel, videoPath, folderPath, dramaTitle);
                return;
            }

            ReviewNativePlayerPanel winPanel = EnsureWindowPanel();
            LoadTargetIntoPanel(winPanel, videoPath, folderPath, dramaTitle);
        }

        public void UpdateDockedBounds(Rectangle bounds)
        {
            if (dockedPanel != null && !dockedPanel.IsDisposed && dockedPanel.Visible && bounds.Width >= 80 && bounds.Height >= 60)
            {
                dockedPanel.Bounds = bounds;
            }
        }

        public void HideDocked()
        {
            if (dockedPanel != null && !dockedPanel.IsDisposed)
            {
                dockedPanel.Visible = false;
            }
        }

        private ReviewNativePlayerPanel EnsureWindowPanel()
        {
            if (floatingForm == null || floatingForm.IsDisposed)
            {
                floatingForm = new ReviewNativePlayerForm(appBaseDir, postToWeb);
                floatingForm.FormClosed += delegate { floatingForm = null; };
                if (ownerForm != null && !ownerForm.IsDisposed) floatingForm.Show(ownerForm);
                else floatingForm.Show();
            }
            else
            {
                if (floatingForm.WindowState == FormWindowState.Minimized) floatingForm.WindowState = FormWindowState.Normal;
                floatingForm.Activate();
            }
            return floatingForm.PlayerPanel;
        }

        private ReviewNativePlayerPanel GetActivePanel()
        {
            if (dockedPanel != null && !dockedPanel.IsDisposed && dockedPanel.Visible) return dockedPanel;
            if (floatingForm != null && !floatingForm.IsDisposed) return floatingForm.PlayerPanel;
            return null;
        }

        private static void LoadTargetIntoPanel(ReviewNativePlayerPanel panel, string videoPath, string folderPath, string dramaTitle)
        {
            if (panel == null) return;
            if (!string.IsNullOrWhiteSpace(videoPath) && File.Exists(videoPath))
            {
                panel.OpenVideoFile(videoPath, dramaTitle);
            }
            else if (!string.IsNullOrWhiteSpace(folderPath) && Directory.Exists(folderPath))
            {
                panel.LoadFolder(folderPath, dramaTitle);
            }
        }

        public void Dispose()
        {
            if (disposed) return;
            disposed = true;
            try { if (floatingForm != null && !floatingForm.IsDisposed) floatingForm.Close(); } catch { }
            try { if (dockedPanel != null && !dockedPanel.IsDisposed) dockedPanel.Dispose(); } catch { }
            floatingForm = null;
            dockedPanel = null;
        }
    }
}
