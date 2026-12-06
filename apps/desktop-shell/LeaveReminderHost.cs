using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.IO;
using System.Media;
using System.Runtime.InteropServices;
using System.Text;
using System.Windows.Forms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Local persisted settings for off-work / leave-screen countdown reminder.
    /// SAFETY RED-LINE: AutoShutdown defaults to FALSE and only executes shutdown /s /t 0
    /// when the user has explicitly enabled it and has not cancelled it for today.
    /// Strict C# 5.0 (.NET Framework 4.8) compatible.
    /// </summary>
    internal sealed class LeaveReminderSettingsData
    {
        public bool Enabled;
        public bool AutoShutdown; // MUST default false
        public int EndMinute;     // e.g. 1110 = 18:30
        public int LeadMinutes;   // default 5
        public int SnoozeMinutes; // default 10
        public bool SoundEnabled;
        public string DismissedDay;
        public string ShutdownCancelledDay;
        public string CompletedDay;

        public LeaveReminderSettingsData()
        {
            Enabled = true;
            AutoShutdown = false;
            EndMinute = 18 * 60 + 30;
            LeadMinutes = 5;
            SnoozeMinutes = 10;
            SoundEnabled = true;
            DismissedDay = "";
            ShutdownCancelledDay = "";
            CompletedDay = "";
        }

        public static string StoragePath
        {
            get
            {
                return Path.Combine(RuntimeLinksStore.GetDataRoot(), "leave-reminder-v6.json");
            }
        }

        public static LeaveReminderSettingsData Load()
        {
            var data = new LeaveReminderSettingsData();
            try
            {
                if (!File.Exists(StoragePath)) return data;
                string raw = File.ReadAllText(StoragePath, Encoding.UTF8);
                Dictionary<string, object> dict = JsonHelper.ParseObject(raw);
                if (dict == null) return data;
                data.Enabled = JsonHelper.GetBool(dict, "enabled", true);
                data.AutoShutdown = JsonHelper.GetBool(dict, "autoShutdown", false);
                int endMin = JsonHelper.GetInt(dict, "endMinute", 18 * 60 + 30);
                if (endMin >= 1 && endMin <= 1440) data.EndMinute = endMin;
                int lead = JsonHelper.GetInt(dict, "leadMinutes", 5);
                if (lead >= 1 && lead <= 60) data.LeadMinutes = lead;
                int snooze = JsonHelper.GetInt(dict, "snoozeMinutes", 10);
                if (snooze >= 1 && snooze <= 60) data.SnoozeMinutes = snooze;
                data.SoundEnabled = JsonHelper.GetBool(dict, "soundEnabled", true);
                data.DismissedDay = JsonHelper.GetString(dict, "dismissedDay", "");
                data.ShutdownCancelledDay = JsonHelper.GetString(dict, "shutdownCancelledDay", "");
                data.CompletedDay = JsonHelper.GetString(dict, "completedDay", "");
            }
            catch { }
            return data;
        }

        public void Save()
        {
            try
            {
                string path = StoragePath;
                string dir = Path.GetDirectoryName(path);
                if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
                var payload = new Dictionary<string, object>
                {
                    { "enabled", Enabled },
                    { "autoShutdown", AutoShutdown },
                    { "endMinute", EndMinute },
                    { "leadMinutes", LeadMinutes },
                    { "snoozeMinutes", SnoozeMinutes },
                    { "soundEnabled", SoundEnabled },
                    { "dismissedDay", DismissedDay ?? "" },
                    { "shutdownCancelledDay", ShutdownCancelledDay ?? "" },
                    { "completedDay", CompletedDay ?? "" }
                };
                string tmp = path + "." + Guid.NewGuid().ToString("N") + ".tmp";
                File.WriteAllText(tmp, JsonHelper.Serialize(payload), new UTF8Encoding(false));
                if (File.Exists(path)) File.Replace(tmp, path, null);
                else File.Move(tmp, path);
            }
            catch { }
        }
    }

    /// <summary>
    /// Warm-amber TopMost non-activating countdown popup form (matching original LeaveReminderForm).
    /// Supports: Snooze +10 min, Cancel Today's Shutdown, Lock Screen (LockWorkStation), and sound bell.
    /// </summary>
    internal sealed class LeaveReminderCountdownForm : Form
    {
        public event Action SnoozeRequested;
        public event Action CancelShutdownRequested;
        public event Action LockScreenRequested;
        public event Action DismissRequested;

        private readonly SoundPlayer bell = new SoundPlayer();
        private MemoryStream bellStream;
        private readonly Button btnSnooze;
        private readonly Button btnCancelShutdown;
        private readonly Button btnLock;
        private readonly Button btnClose;

        private int remainingSeconds;
        private DateTime targetTime;
        private bool autoShutdownActive;
        private bool isPreview;
        private bool soundEnabled = true;
        private bool urgent;
        private DateTime nextBellUtc = DateTime.MinValue;
        private string errorBanner = "";

        public LeaveReminderCountdownForm(bool previewMode)
        {
            isPreview = previewMode;
            Text = previewMode ? "花花 · 下班倒计时（预览）" : "花花 · 下班倒计时";
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            StartPosition = FormStartPosition.Manual;
            ClientSize = new Size(468, 326);
            AutoScaleMode = AutoScaleMode.None;
            DoubleBuffered = true;
            BackColor = Color.FromArgb(26, 20, 16);

            btnClose = new Button
            {
                Text = "×",
                Location = new Point(418, 16),
                Size = new Size(34, 34),
                FlatStyle = FlatStyle.Flat,
                BackColor = Color.FromArgb(46, 36, 28),
                ForeColor = Color.FromArgb(255, 240, 220),
                Font = new Font("Segoe UI", 13f, FontStyle.Bold),
                Cursor = Cursors.Hand
            };
            btnClose.FlatAppearance.BorderColor = Color.FromArgb(120, 96, 72);
            btnClose.Click += delegate
            {
                StopBell();
                Action h = DismissRequested;
                if (h != null) h();
                Close();
            };
            Controls.Add(btnClose);

            btnSnooze = MakeActionBtn("延后 10 分钟", new Point(22, 236), 132);
            btnSnooze.Click += delegate
            {
                StopBell();
                Action h = SnoozeRequested;
                if (h != null) h();
            };

            btnCancelShutdown = MakeActionBtn("取消今日关机", new Point(164, 236), 136);
            btnCancelShutdown.Click += delegate
            {
                Action h = CancelShutdownRequested;
                if (h != null) h();
            };

            btnLock = MakeActionBtn("立即锁屏", new Point(310, 236), 136);
            btnLock.Click += delegate
            {
                StopBell();
                Action h = LockScreenRequested;
                if (h != null) h();
            };

            Controls.Add(btnSnooze);
            Controls.Add(btnCancelShutdown);
            Controls.Add(btnLock);

            using (GraphicsPath path = BuildRoundedRect(new Rectangle(1, 1, Width - 3, Height - 3), 22))
            {
                Region = new Region(path);
            }
        }

        private static Button MakeActionBtn(string text, Point loc, int width)
        {
            Button b = new Button
            {
                Text = text,
                Location = loc,
                Size = new Size(width, 36),
                FlatStyle = FlatStyle.Flat,
                BackColor = Color.FromArgb(56, 42, 30),
                ForeColor = Color.FromArgb(255, 244, 226),
                Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold),
                Cursor = Cursors.Hand
            };
            b.FlatAppearance.BorderColor = Color.FromArgb(165, 118, 62);
            return b;
        }

        protected override bool ShowWithoutActivation { get { return true; } }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                // WS_EX_NOACTIVATE (0x08000000) | WS_EX_TOOLWINDOW (0x00000080)
                cp.ExStyle |= 0x08000080;
                return cp;
            }
        }

        public void UpdateCountdown(double remSec, DateTime target, bool autoShut, bool soundOn, string err)
        {
            remainingSeconds = Math.Max(0, (int)Math.Ceiling(remSec));
            targetTime = target;
            autoShutdownActive = autoShut && !isPreview;
            soundEnabled = soundOn;
            errorBanner = err ?? "";

            bool nextUrgent = remainingSeconds <= 120;
            if (nextUrgent && !urgent) nextBellUtc = DateTime.MinValue;
            urgent = nextUrgent;

            btnCancelShutdown.Enabled = autoShutdownActive;
            btnCancelShutdown.Text = autoShutdownActive ? "取消今日关机" : (isPreview ? "预览不关机" : "未启用自动关机");

            Rectangle area = Screen.PrimaryScreen.WorkingArea;
            Location = new Point(area.Right - Width - 20, area.Bottom - Height - 20);

            if (soundEnabled && DateTime.UtcNow >= nextBellUtc)
            {
                PlayWarmBell(urgent);
                nextBellUtc = DateTime.UtcNow.AddSeconds(urgent ? 12 : 30);
            }
            Invalidate();
        }

        private void PlayWarmBell(bool strong)
        {
            try
            {
                bell.Stop();
                if (bellStream != null) { bellStream.Dispose(); bellStream = null; }
                bellStream = new MemoryStream(BuildBellWav(strong));
                bell.Stream = bellStream;
                bell.Play();
            }
            catch { }
        }

        private void StopBell()
        {
            try { bell.Stop(); } catch { }
        }

        // 1:1 port of original LeaveReminder.cs soft-enveloped PCM chimes (does not alter system volume).
        private static byte[] BuildBellWav(bool strong)
        {
            const int rate = 22050;
            const int count = rate * 3;
            int[] melody = new int[] { 72, 76, 79, 84, 79, 76, 81, 79, 74, 77, 81, 86 };
            using (var stream = new MemoryStream())
            using (var writer = new BinaryWriter(stream))
            {
                writer.Write(Encoding.ASCII.GetBytes("RIFF"));
                writer.Write(36 + count * 2);
                writer.Write(Encoding.ASCII.GetBytes("WAVEfmt "));
                writer.Write(16);
                writer.Write((short)1);
                writer.Write((short)1);
                writer.Write(rate);
                writer.Write(rate * 2);
                writer.Write((short)2);
                writer.Write((short)16);
                writer.Write(Encoding.ASCII.GetBytes("data"));
                writer.Write(count * 2);

                double amp = strong ? 9200.0 : 3400.0;
                for (int i = 0; i < count; i++)
                {
                    double t = i / (double)rate;
                    double beat = t % 0.25;
                    double env = Math.Min(1.0, beat / 0.008) * Math.Exp(-beat * 10.0);
                    int idx = Math.Min(melody.Length - 1, (int)(t / 0.25));
                    double freq = 440.0 * Math.Pow(2.0, (melody[idx] - 69) / 12.0);
                    double lead = (Math.Sin(2.0 * Math.PI * freq * t) + 0.22 * Math.Sin(4.0 * Math.PI * freq * t)) * env;
                    double fade = Math.Min(1.0, (3.0 - t) / 0.15);
                    short sample = (short)(lead * fade * amp);
                    writer.Write(sample);
                }
                return stream.ToArray();
            }
        }

        private static GraphicsPath BuildRoundedRect(Rectangle r, int radius)
        {
            var path = new GraphicsPath();
            int d = radius * 2;
            path.AddArc(r.X, r.Y, d, d, 180, 90);
            path.AddArc(r.Right - d, r.Y, d, d, 270, 90);
            path.AddArc(r.Right - d, r.Bottom - d, d, d, 0, 90);
            path.AddArc(r.X, r.Bottom - d, d, d, 90, 90);
            path.CloseFigure();
            return path;
        }

        protected override void OnPaintBackground(PaintEventArgs e) { }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.TextRenderingHint = System.Drawing.Text.TextRenderingHint.ClearTypeGridFit;

            Color accent = urgent ? Color.FromArgb(255, 108, 92) : Color.FromArgb(245, 178, 72);
            using (GraphicsPath surface = BuildRoundedRect(new Rectangle(1, 1, Width - 3, Height - 3), 22))
            {
                g.SetClip(surface, CombineMode.Intersect);
                using (LinearGradientBrush bg = new LinearGradientBrush(ClientRectangle, Color.FromArgb(36, 26, 19), Color.FromArgb(20, 15, 12), 55f))
                {
                    g.FillRectangle(bg, ClientRectangle);
                }
                using (SolidBrush dot = new SolidBrush(accent))
                {
                    g.FillEllipse(dot, 24, 26, 12, 12);
                }
                string heading = isPreview ? "下班提醒预览" : (urgent ? "即将下班 · 请立即保存草稿" : "准备收工 · 记得保存工程");
                DrawText(g, heading, 15f, FontStyle.Bold, Color.FromArgb(255, 246, 232), new Rectangle(46, 18, 360, 32), false);
                DrawText(g, "目标时刻 · " + targetTime.ToString("HH:mm"), 11f, FontStyle.Regular, Color.FromArgb(224, 198, 166), new Rectangle(24, 62, 420, 24), true);

                string clock = (remainingSeconds / 60).ToString("00") + ":" + (remainingSeconds % 60).ToString("00");
                DrawText(g, clock, 56f, FontStyle.Bold, accent, new Rectangle(24, 92, 420, 104), true);

                string sub = errorBanner.Length > 0
                    ? errorBanner
                    : (autoShutdownActive
                        ? "已开启到点自动关机（shutdown /s /t 0），可随时取消或延后"
                        : "仅暖焦提醒（未开启自动关机），可随时一键锁屏或延后 10 分钟");
                Color subColor = errorBanner.Length > 0 ? Color.FromArgb(255, 148, 138) : Color.FromArgb(210, 186, 158);
                DrawText(g, sub, 9.5f, FontStyle.Regular, subColor, new Rectangle(24, 286, 420, 26), true);

                g.ResetClip();
                using (Pen borderPen = new Pen(Color.FromArgb(165, accent.R, accent.G, accent.B), 1.5f))
                {
                    g.DrawPath(borderPen, surface);
                }
            }
        }

        private static void DrawText(Graphics g, string text, float size, FontStyle style, Color color, Rectangle rect, bool center)
        {
            using (Font f = new Font("Microsoft YaHei UI", size, style))
            using (SolidBrush b = new SolidBrush(color))
            using (StringFormat sf = new StringFormat
            {
                Alignment = center ? StringAlignment.Center : StringAlignment.Near,
                LineAlignment = StringAlignment.Center,
                Trimming = StringTrimming.EllipsisCharacter
            })
            {
                g.DrawString(text ?? "", f, b, rect, sf);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                StopBell();
                if (bellStream != null) { bellStream.Dispose(); bellStream = null; }
                bell.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Background daemon controller for off-work / leave-screen reminders.
    /// Wire into Program.cs OnWebMessageReceived for:
    /// leave_reminder_sync / leave_reminder_preview / leave_reminder_snooze /
    /// leave_reminder_cancel_shutdown / leave_reminder_lock_screen.
    /// </summary>
    internal sealed class LeaveReminderHostController : IDisposable
    {
        [DllImport("user32.dll", SetLastError = true)]
        private static extern bool LockWorkStation();

        private readonly Form ownerForm;
        private readonly Action<Dictionary<string, object>> postToWeb;
        private readonly object syncRoot = new object();
        private readonly System.Windows.Forms.Timer uiTimer;
        private readonly System.Threading.Timer deadlineTimer;

        private LeaveReminderSettingsData settings;
        private LeaveReminderCountdownForm activePopup;
        private LeaveReminderCountdownForm previewPopup;
        private DateTime previewTarget = DateTime.MinValue;
        private DateTime snoozeUntil = DateTime.MinValue;
        private DateTime? armedDeadline;
        private string lastError = "";
        private bool disposed;

        // Exposed delegate for clean testability; defaults to real Windows shutdown /s /t 0.
        public Action ShutdownInvoker;

        public LeaveReminderHostController(Form owner, Action<Dictionary<string, object>> webPoster)
        {
            ownerForm = owner;
            postToWeb = webPoster;
            settings = LeaveReminderSettingsData.Load();
            ShutdownInvoker = ExecuteWindowsShutdown;

            uiTimer = new System.Windows.Forms.Timer { Interval = 1000 };
            uiTimer.Tick += delegate { OnUiTick(); };
            uiTimer.Start();

            deadlineTimer = new System.Threading.Timer(delegate { CheckShutdownDeadline(DateTime.Now); }, null, 1000, 1000);
        }

        public static void ExecuteWindowsShutdown()
        {
            string exe = Path.Combine(Environment.SystemDirectory, "shutdown.exe");
            var psi = new ProcessStartInfo(exe, "/s /t 0")
            {
                UseShellExecute = false,
                CreateNoWindow = true,
                RedirectStandardError = true
            };
            using (Process p = Process.Start(psi))
            {
                if (p == null) throw new IOException("无法启动 shutdown.exe。");
                if (!p.WaitForExit(5000)) throw new IOException("shutdown.exe 响应超时。");
                if (p.ExitCode != 0 && p.ExitCode != 1115)
                {
                    throw new IOException("Windows 拒绝关机命令 (" + p.ExitCode + "): " + p.StandardError.ReadToEnd().Trim());
                }
            }
        }

        public bool HandleMessage(string action, Dictionary<string, object> payload)
        {
            if (disposed || string.IsNullOrWhiteSpace(action)) return false;
            string act = action.Trim().ToLowerInvariant();
            switch (act)
            {
                case "leave_reminder_sync":
                    SyncSettingsFromPayload(payload);
                    return true;
                case "leave_reminder_preview":
                    {
                        int previewSec = JsonHelper.GetInt(payload, "seconds", 30);
                        if (previewSec < 5 || previewSec > 300) previewSec = 30;
                        ShowPreviewPopup(previewSec);
                        return true;
                    }
                case "leave_reminder_snooze":
                    {
                        int mins = JsonHelper.GetInt(payload, "minutes", 10);
                        Snooze(mins);
                        return true;
                    }
                case "leave_reminder_cancel_shutdown":
                    CancelTodayShutdown();
                    return true;
                case "leave_reminder_lock_screen":
                    LockScreenNow();
                    return true;
                default:
                    return false;
            }
        }

        public void SyncSettingsFromPayload(Dictionary<string, object> payload)
        {
            if (payload == null) return;
            lock (syncRoot)
            {
                settings.Enabled = JsonHelper.GetBool(payload, "enabled", settings.Enabled);
                settings.AutoShutdown = JsonHelper.GetBool(payload, "autoShutdown", false);
                int endMin = JsonHelper.GetInt(payload, "endMinute", settings.EndMinute);
                if (endMin >= 1 && endMin <= 1440) settings.EndMinute = endMin;
                int lead = JsonHelper.GetInt(payload, "leadMinutes", settings.LeadMinutes);
                if (lead >= 1 && lead <= 60) settings.LeadMinutes = lead;
                int snooze = JsonHelper.GetInt(payload, "snoozeMinutes", settings.SnoozeMinutes);
                if (snooze >= 1 && snooze <= 60) settings.SnoozeMinutes = snooze;
                settings.SoundEnabled = JsonHelper.GetBool(payload, "soundEnabled", settings.SoundEnabled);
                if (!settings.AutoShutdown) armedDeadline = null;
                settings.Save();
            }
            EmitState("已同步离屏提醒设置");
        }

        public void ShowPreviewPopup(int seconds)
        {
            SafeUi(delegate
            {
                if (previewPopup != null && !previewPopup.IsDisposed)
                {
                    previewPopup.Close();
                    previewPopup.Dispose();
                    previewPopup = null;
                }
                previewTarget = DateTime.Now.AddSeconds(seconds);
                previewPopup = new LeaveReminderCountdownForm(true);
                previewPopup.SnoozeRequested += delegate
                {
                    if (previewPopup != null && !previewPopup.IsDisposed) previewPopup.Close();
                    EmitState("测试预览：已模拟延后 10 分钟");
                };
                previewPopup.LockScreenRequested += delegate { LockScreenNow(); };
                previewPopup.DismissRequested += delegate { previewPopup = null; };
                previewPopup.UpdateCountdown(seconds, previewTarget, false, settings.SoundEnabled, "");
                previewPopup.Show();
            });
        }

        public void Snooze(int minutes)
        {
            int mins = (minutes >= 1 && minutes <= 60) ? minutes : Math.Max(1, settings.SnoozeMinutes);
            lock (syncRoot)
            {
                snoozeUntil = DateTime.Now.AddMinutes(mins);
                armedDeadline = null;
            }
            SafeUi(CloseActivePopup);
            EmitState("下班提醒已延后 " + mins + " 分钟");
        }

        public void CancelTodayShutdown()
        {
            string today = DateTime.Now.ToString("yyyy-MM-dd");
            lock (syncRoot)
            {
                settings.ShutdownCancelledDay = today;
                armedDeadline = null;
                settings.Save();
            }
            EmitState("已取消今日自动关机");
        }

        public void LockScreenNow()
        {
            try
            {
                LockWorkStation();
                EmitState("已执行 Windows 立即锁屏");
            }
            catch (Exception ex)
            {
                EmitState("锁屏调用失败：" + ex.Message);
            }
        }

        private DateTime ComputeTargetEnd(DateTime now, LeaveReminderSettingsData cfg)
        {
            DateTime baseEnd = now.Date.AddMinutes(cfg.EndMinute);
            if (snoozeUntil > baseEnd && snoozeUntil.Date == now.Date)
            {
                return snoozeUntil;
            }
            return baseEnd;
        }

        private void CheckShutdownDeadline(DateTime now)
        {
            lock (syncRoot)
            {
                if (disposed) return;
                string today = now.ToString("yyyy-MM-dd");
                DateTime target = ComputeTargetEnd(now, settings);
                double remSec = (target - now).TotalSeconds;
                int leadSec = Math.Max(60, settings.LeadMinutes * 60);

                if (settings.Enabled && settings.AutoShutdown &&
                    settings.ShutdownCancelledDay != today &&
                    settings.CompletedDay != today &&
                    remSec > 0 && remSec <= leadSec)
                {
                    armedDeadline = target;
                }

                if (armedDeadline.HasValue)
                {
                    DateTime dl = armedDeadline.Value;
                    bool permitted = settings.Enabled && settings.AutoShutdown &&
                        settings.ShutdownCancelledDay != today &&
                        settings.CompletedDay != today &&
                        (now - dl) <= TimeSpan.FromMinutes(2);
                    if (!permitted)
                    {
                        armedDeadline = null;
                        return;
                    }
                    if (now >= dl)
                    {
                        try
                        {
                            Action invoker = ShutdownInvoker;
                            if (invoker != null) invoker();
                            settings.CompletedDay = today;
                            settings.DismissedDay = today;
                            settings.Save();
                            armedDeadline = null;
                            lastError = "";
                        }
                        catch (Exception ex)
                        {
                            lastError = "关机命令失败：" + ex.Message;
                        }
                    }
                }
            }
        }

        private void OnUiTick()
        {
            if (disposed) return;
            DateTime now = DateTime.Now;

            // Update preview countdown if open
            if (previewPopup != null && !previewPopup.IsDisposed)
            {
                double remP = (previewTarget - now).TotalSeconds;
                if (remP <= 0)
                {
                    previewPopup.Close();
                    previewPopup = null;
                }
                else
                {
                    previewPopup.UpdateCountdown(remP, previewTarget, false, settings.SoundEnabled, "");
                }
            }

            bool shouldShow;
            DateTime target;
            bool autoShut;
            bool soundOn;
            string err;
            lock (syncRoot)
            {
                string today = now.ToString("yyyy-MM-dd");
                target = ComputeTargetEnd(now, settings);
                double remSec = (target - now).TotalSeconds;
                int leadSec = Math.Max(60, settings.LeadMinutes * 60);
                shouldShow = settings.Enabled &&
                    settings.DismissedDay != today &&
                    remSec > 0 && remSec <= leadSec;
                autoShut = settings.AutoShutdown && settings.ShutdownCancelledDay != today;
                soundOn = settings.SoundEnabled;
                err = lastError;
            }

            if (!shouldShow)
            {
                CloseActivePopup();
                return;
            }

            if (activePopup == null || activePopup.IsDisposed)
            {
                activePopup = new LeaveReminderCountdownForm(false);
                activePopup.SnoozeRequested += delegate { Snooze(settings.SnoozeMinutes); };
                activePopup.CancelShutdownRequested += delegate { CancelTodayShutdown(); };
                activePopup.LockScreenRequested += delegate { LockScreenNow(); };
                activePopup.DismissRequested += delegate
                {
                    lock (syncRoot)
                    {
                        settings.DismissedDay = DateTime.Now.ToString("yyyy-MM-dd");
                        settings.Save();
                    }
                    activePopup = null;
                };
                activePopup.UpdateCountdown((target - now).TotalSeconds, target, autoShut, soundOn, err);
                activePopup.Show();
            }
            else
            {
                activePopup.UpdateCountdown((target - now).TotalSeconds, target, autoShut, soundOn, err);
            }
        }

        private void CloseActivePopup()
        {
            if (activePopup != null && !activePopup.IsDisposed)
            {
                try { activePopup.Close(); activePopup.Dispose(); } catch { }
            }
            activePopup = null;
        }

        private void SafeUi(Action action)
        {
            if (disposed) return;
            if (ownerForm != null && !ownerForm.IsDisposed && ownerForm.IsHandleCreated)
            {
                try { ownerForm.BeginInvoke(action); } catch { }
            }
            else
            {
                action();
            }
        }

        private void EmitState(string message)
        {
            if (postToWeb == null) return;
            lock (syncRoot)
            {
                postToWeb(new Dictionary<string, object>
                {
                    { "type", "leave_reminder_state" },
                    { "enabled", settings.Enabled },
                    { "autoShutdown", settings.AutoShutdown },
                    { "endMinute", settings.EndMinute },
                    { "leadMinutes", settings.LeadMinutes },
                    { "snoozeMinutes", settings.SnoozeMinutes },
                    { "soundEnabled", settings.SoundEnabled },
                    { "shutdownCancelledToday", settings.ShutdownCancelledDay == DateTime.Now.ToString("yyyy-MM-dd") },
                    { "message", message ?? "" }
                });
            }
        }

        public void Dispose()
        {
            lock (syncRoot)
            {
                if (disposed) return;
                disposed = true;
            }
            try { deadlineTimer.Dispose(); } catch { }
            try { uiTimer.Stop(); uiTimer.Dispose(); } catch { }
            SafeUi(delegate
            {
                CloseActivePopup();
                if (previewPopup != null && !previewPopup.IsDisposed)
                {
                    try { previewPopup.Close(); previewPopup.Dispose(); } catch { }
                }
                previewPopup = null;
            });
        }
    }
}
