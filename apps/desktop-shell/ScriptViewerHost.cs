using System;
using System.Collections.Generic;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Singleton coordinator for the independent non-owned floating ScriptViewerHostForm
    /// (Feishu embedded WebView2 + TreeWalker episode locator + local per-episode auto-save +
    /// TopMost + mouse-leave auto-opacity 35%~100% + WndProc anti-misclick lock + F4 borderless mode).
    /// Strict C# 5.0 syntax for .NET Framework 4.8.
    /// </summary>
    internal static class ScriptViewerHostManager
    {
        private static ScriptViewerHostForm activeForm;

        public static void OpenOrActivate(string feishuUrl, int episodeNumber, string chapterTitle, string chapterContent)
        {
            if (activeForm == null || activeForm.IsDisposed)
            {
                activeForm = new ScriptViewerHostForm();
                activeForm.FormClosed += delegate
                {
                    activeForm = null;
                };
            }
            activeForm.ApplyExternalPayload(feishuUrl, episodeNumber, chapterTitle, chapterContent);
            if (!activeForm.Visible)
            {
                activeForm.Show();
            }
            if (activeForm.WindowState == FormWindowState.Minimized)
            {
                activeForm.WindowState = FormWindowState.Normal;
            }
            activeForm.BringToFront();
            activeForm.Activate();
        }

        public static void CloseIfOpen()
        {
            if (activeForm != null && !activeForm.IsDisposed)
            {
                try { activeForm.Close(); } catch { }
            }
            activeForm = null;
        }
    }

    internal sealed class ScriptViewerHostForm : Form
    {
        private const int WM_NCHITTEST = 0x0084;
        private const int WM_NCLBUTTONDOWN = 0x00A1;
        private const int WM_SYSCOMMAND = 0x0112;
        private const int SC_MOVE = 0xF010;
        private const int SC_SIZE = 0xF000;
        private const int HTCLIENT = 1;
        private const int HTCAPTION = 2;

        [DllImport("user32.dll")]
        private static extern bool ReleaseCapture();

        [DllImport("user32.dll")]
        private static extern IntPtr SendMessage(IntPtr hWnd, int msg, IntPtr wParam, IntPtr lParam);

        private readonly Panel headerPanel;
        private readonly Panel urlBarPanel;
        private readonly Panel contentHost;
        private readonly Panel borderlessDragStrip;
        private readonly Panel lockShieldOverlay;
        private readonly Button unlockOverlayBtn;

        private readonly ComboBox modeCombo;
        private readonly NumericUpDown episodeInput;
        private readonly Button locateBtn;
        private readonly CheckBox topMostCheck;
        private readonly CheckBox autoFadeCheck;
        private readonly TrackBar opacitySlider;
        private readonly Label opacityLabel;
        private readonly CheckBox lockCheck;
        private readonly Button borderlessBtn;

        private readonly TextBox urlInput;
        private readonly Button goUrlBtn;
        private readonly Label statusLabel;

        private readonly WebView2 feishuWebView;
        private readonly RichTextBox localEditor;

        private readonly Timer fadeTimer;
        private readonly Timer saveDebounceTimer;

        private CoreWebView2Environment viewerEnv;
        private bool webViewInitialized;
        private bool webViewInitializing;
        private bool isLocked;
        private bool isBorderless;
        private bool loadingEpisodeText;
        private double inactiveOpacity = 0.55;
        private string pendingUrl = "https://feishu.cn/drive/home/";
        private int currentEpisode = 1;
        private string currentExternalTitle = "";
        private Rectangle savedRestoreBounds = Rectangle.Empty;

        public ScriptViewerHostForm()
        {
            Text = "📜 花花剧本悬浮提词窗 · 飞书内嵌 / 本地按集（F4 极简无边框）";
            Size = new Size(560, 740);
            MinimumSize = new Size(340, 260);
            StartPosition = FormStartPosition.Manual;
            ShowInTaskbar = true;
            TopMost = true;
            KeyPreview = true;
            BackColor = Color.FromArgb(247, 250, 248);
            Font = new Font("Microsoft YaHei UI", 9f);

            Rectangle wa = Screen.PrimaryScreen != null ? Screen.PrimaryScreen.WorkingArea : new Rectangle(0, 0, 1440, 900);
            Location = new Point(Math.Max(wa.Left + 20, wa.Right - 580), wa.Top + 48);

            // Top thin drag strip visible in F4 borderless mode
            borderlessDragStrip = new Panel
            {
                Dock = DockStyle.Top,
                Height = 20,
                BackColor = Color.FromArgb(30, 118, 76),
                Visible = false,
                Cursor = Cursors.SizeAll
            };
            var stripHint = new Label
            {
                Text = "  📜 极简提词模式 · 拖动此处移动 · 按 F4 恢复工具栏",
                Dock = DockStyle.Fill,
                ForeColor = Color.White,
                Font = new Font("Microsoft YaHei UI", 8f),
                TextAlign = ContentAlignment.MiddleLeft
            };
            MouseEventHandler dragHandler = delegate(object s, MouseEventArgs e)
            {
                if (e.Button == MouseButtons.Left && !isLocked)
                {
                    ReleaseCapture();
                    SendMessage(Handle, WM_NCLBUTTONDOWN, (IntPtr)HTCAPTION, IntPtr.Zero);
                }
            };
            borderlessDragStrip.MouseDown += dragHandler;
            stripHint.MouseDown += dragHandler;
            borderlessDragStrip.Controls.Add(stripHint);

            // Row 1 controls
            headerPanel = new Panel
            {
                Dock = DockStyle.Top,
                Height = 42,
                BackColor = Color.FromArgb(236, 246, 240),
                Padding = new Padding(8, 6, 8, 4)
            };

            var row1 = new FlowLayoutPanel
            {
                Dock = DockStyle.Fill,
                WrapContents = false,
                FlowDirection = FlowDirection.LeftToRight,
                BackColor = Color.Transparent
            };

            modeCombo = new ComboBox
            {
                DropDownStyle = ComboBoxStyle.DropDownList,
                Width = 104,
                Margin = new Padding(0, 2, 6, 0)
            };
            modeCombo.Items.Add("飞书/在线文档");
            modeCombo.Items.Add("本地按集台词");
            modeCombo.SelectedIndex = 0;
            modeCombo.SelectedIndexChanged += delegate
            {
                ApplyViewMode();
                SavePrefsSafe();
            };

            var epLabel = new Label
            {
                Text = "第",
                AutoSize = true,
                Margin = new Padding(2, 6, 2, 0),
                ForeColor = Color.FromArgb(32, 64, 48)
            };
            episodeInput = new NumericUpDown
            {
                Minimum = 1,
                Maximum = 9999,
                Value = 1,
                Width = 58,
                Margin = new Padding(0, 2, 2, 0)
            };
            episodeInput.ValueChanged += delegate
            {
                OnEpisodeChanged((int)episodeInput.Value);
            };
            var epSuffix = new Label
            {
                Text = "集",
                AutoSize = true,
                Margin = new Padding(0, 6, 6, 0),
                ForeColor = Color.FromArgb(32, 64, 48)
            };

            locateBtn = CreateCompactButton("🎯 定位本集", 84, true);
            locateBtn.Click += delegate { Task ignored = LocateCurrentEpisodeAsync(); };

            topMostCheck = new CheckBox
            {
                Text = "置顶",
                Checked = true,
                AutoSize = true,
                Margin = new Padding(8, 5, 4, 0)
            };
            topMostCheck.CheckedChanged += delegate
            {
                TopMost = topMostCheck.Checked;
                SavePrefsSafe();
            };

            lockCheck = new CheckBox
            {
                Text = "锁定",
                Checked = false,
                AutoSize = true,
                Margin = new Padding(4, 5, 4, 0)
            };
            lockCheck.CheckedChanged += delegate
            {
                SetLocked(lockCheck.Checked);
            };

            borderlessBtn = CreateCompactButton("F4 极简", 64, false);
            borderlessBtn.Click += delegate { ToggleBorderlessMode(); };

            row1.Controls.Add(modeCombo);
            row1.Controls.Add(epLabel);
            row1.Controls.Add(episodeInput);
            row1.Controls.Add(epSuffix);
            row1.Controls.Add(locateBtn);
            row1.Controls.Add(topMostCheck);
            row1.Controls.Add(lockCheck);
            row1.Controls.Add(borderlessBtn);
            headerPanel.Controls.Add(row1);

            // Row 2: URL + opacity controls
            urlBarPanel = new Panel
            {
                Dock = DockStyle.Top,
                Height = 68,
                BackColor = Color.FromArgb(245, 249, 246),
                Padding = new Padding(8, 4, 8, 4)
            };

            urlInput = new TextBox
            {
                Location = new Point(8, 6),
                Width = 446,
                Anchor = AnchorStyles.Top | AnchorStyles.Left | AnchorStyles.Right,
                Text = pendingUrl
            };
            urlInput.KeyDown += delegate(object s, KeyEventArgs e)
            {
                if (e.KeyCode == Keys.Enter)
                {
                    e.SuppressKeyPress = true;
                    NavigateFeishuUrl(urlInput.Text);
                }
            };
            goUrlBtn = CreateCompactButton("打开链接", 76, false);
            goUrlBtn.Location = new Point(460, 4);
            goUrlBtn.Anchor = AnchorStyles.Top | AnchorStyles.Right;
            goUrlBtn.Click += delegate { NavigateFeishuUrl(urlInput.Text); };

            autoFadeCheck = new CheckBox
            {
                Text = "移出半透明",
                Checked = true,
                AutoSize = true,
                Location = new Point(8, 38)
            };
            autoFadeCheck.CheckedChanged += delegate
            {
                if (!autoFadeCheck.Checked) Opacity = 1.0;
                SavePrefsSafe();
            };

            opacitySlider = new TrackBar
            {
                Minimum = 35,
                Maximum = 100,
                Value = 55,
                TickFrequency = 5,
                TickStyle = TickStyle.None,
                AutoSize = false,
                Size = new Size(128, 24),
                Location = new Point(102, 36)
            };
            opacitySlider.ValueChanged += delegate
            {
                inactiveOpacity = Math.Max(0.35, Math.Min(1.0, opacitySlider.Value / 100.0));
                opacityLabel.Text = opacitySlider.Value + "%";
                SavePrefsSafe();
            };

            opacityLabel = new Label
            {
                Text = "55%",
                AutoSize = true,
                Location = new Point(234, 39),
                ForeColor = Color.FromArgb(40, 88, 64)
            };

            statusLabel = new Label
            {
                Text = "就绪 · 鼠标移出自动半透明",
                Location = new Point(278, 39),
                Size = new Size(260, 20),
                Anchor = AnchorStyles.Top | AnchorStyles.Left | AnchorStyles.Right,
                ForeColor = Color.FromArgb(88, 108, 96),
                AutoEllipsis = true
            };

            urlBarPanel.Controls.Add(urlInput);
            urlBarPanel.Controls.Add(goUrlBtn);
            urlBarPanel.Controls.Add(autoFadeCheck);
            urlBarPanel.Controls.Add(opacitySlider);
            urlBarPanel.Controls.Add(opacityLabel);
            urlBarPanel.Controls.Add(statusLabel);

            contentHost = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.White
            };

            feishuWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                BackColor = Color.White
            };

            localEditor = new RichTextBox
            {
                Dock = DockStyle.Fill,
                BorderStyle = BorderStyle.None,
                BackColor = Color.FromArgb(254, 253, 248),
                ForeColor = Color.FromArgb(30, 42, 36),
                Font = new Font("Microsoft YaHei UI", 11.5f),
                Padding = new Padding(12),
                Visible = false,
                AcceptsTab = true,
                HideSelection = false
            };
            localEditor.TextChanged += delegate
            {
                if (!loadingEpisodeText)
                {
                    saveDebounceTimer.Stop();
                    saveDebounceTimer.Start();
                }
            };

            lockShieldOverlay = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(245, 250, 247),
                Visible = false
            };
            var lockInfo = new Label
            {
                Text = "🔒 窗口已锁定防误触（无法拖动、缩放或误改正文）\r\n按 F4 可切换极简模式，或点击下方按钮立即解锁。",
                AutoSize = false,
                TextAlign = ContentAlignment.MiddleCenter,
                Dock = DockStyle.Fill,
                ForeColor = Color.FromArgb(52, 86, 68),
                Font = new Font("Microsoft YaHei UI", 10f)
            };
            unlockOverlayBtn = CreateCompactButton("🔓 解除锁定", 120, true);
            unlockOverlayBtn.Height = 32;
            unlockOverlayBtn.Dock = DockStyle.Bottom;
            unlockOverlayBtn.Click += delegate
            {
                lockCheck.Checked = false;
                SetLocked(false);
            };
            lockShieldOverlay.Controls.Add(lockInfo);
            lockShieldOverlay.Controls.Add(unlockOverlayBtn);

            contentHost.Controls.Add(feishuWebView);
            contentHost.Controls.Add(localEditor);
            contentHost.Controls.Add(lockShieldOverlay);

            Controls.Add(contentHost);
            Controls.Add(urlBarPanel);
            Controls.Add(headerPanel);
            Controls.Add(borderlessDragStrip);

            fadeTimer = new Timer { Interval = 120 };
            fadeTimer.Tick += delegate { UpdateAutoFadeOpacity(); };

            saveDebounceTimer = new Timer { Interval = 450 };
            saveDebounceTimer.Tick += delegate
            {
                saveDebounceTimer.Stop();
                SaveCurrentEpisodeLocalNote();
            };

            LoadPrefsSafe();
            LoadEpisodeLocalNote(currentEpisode);

            Shown += delegate
            {
                fadeTimer.Start();
                if (modeCombo.SelectedIndex == 0)
                {
                    Task ignored = EnsureFeishuWebViewAsync();
                }
            };
            FormClosing += delegate
            {
                fadeTimer.Stop();
                saveDebounceTimer.Stop();
                SaveCurrentEpisodeLocalNote();
                SavePrefsSafe();
            };
        }

        private static Button CreateCompactButton(string text, int width, bool primary)
        {
            var btn = new Button
            {
                Text = text,
                Width = width,
                Height = 26,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Margin = new Padding(2, 1, 2, 0),
                Font = new Font("Microsoft YaHei UI", 8.5f, primary ? FontStyle.Bold : FontStyle.Regular),
                BackColor = primary ? Color.FromArgb(24, 134, 84) : Color.White,
                ForeColor = primary ? Color.White : Color.FromArgb(34, 72, 52)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(176, 208, 190);
            return btn;
        }

        public void ApplyExternalPayload(string feishuUrl, int episodeNumber, string chapterTitle, string chapterContent)
        {
            if (episodeNumber >= 1 && episodeNumber <= 9999)
            {
                currentEpisode = episodeNumber;
                episodeInput.Value = episodeNumber;
            }
            if (!string.IsNullOrWhiteSpace(feishuUrl))
            {
                pendingUrl = NormalizeHttpUrl(feishuUrl);
                urlInput.Text = pendingUrl;
                modeCombo.SelectedIndex = 0;
                ApplyViewMode();
                if (webViewInitialized && feishuWebView.CoreWebView2 != null)
                {
                    feishuWebView.CoreWebView2.Navigate(pendingUrl);
                }
                else
                {
                    Task ignored = EnsureFeishuWebViewAsync();
                }
                return;
            }
            if (!string.IsNullOrWhiteSpace(chapterContent))
            {
                currentExternalTitle = chapterTitle ?? "";
                modeCombo.SelectedIndex = 1;
                ApplyViewMode();
                loadingEpisodeText = true;
                try
                {
                    localEditor.Text = (!string.IsNullOrEmpty(currentExternalTitle) ? "【" + currentExternalTitle + "】\r\n\r\n" : "") + chapterContent;
                    localEditor.SelectionStart = 0;
                    localEditor.ScrollToCaret();
                }
                finally
                {
                    loadingEpisodeText = false;
                }
                statusLabel.Text = "已载入章节：" + (string.IsNullOrEmpty(currentExternalTitle) ? ("第" + currentEpisode + "集") : currentExternalTitle);
            }
        }

        private void ApplyViewMode()
        {
            bool isFeishu = modeCombo.SelectedIndex == 0;
            feishuWebView.Visible = isFeishu;
            localEditor.Visible = !isFeishu;
            urlInput.Enabled = isFeishu;
            goUrlBtn.Enabled = isFeishu;
            if (isFeishu)
            {
                feishuWebView.BringToFront();
                Task ignored = EnsureFeishuWebViewAsync();
            }
            else
            {
                localEditor.BringToFront();
                if (string.IsNullOrEmpty(localEditor.Text))
                {
                    LoadEpisodeLocalNote(currentEpisode);
                }
            }
            if (isLocked) lockShieldOverlay.BringToFront();
        }

        private async Task EnsureFeishuWebViewAsync()
        {
            if (webViewInitialized || webViewInitializing || IsDisposed) return;
            webViewInitializing = true;
            try
            {
                string root = GetHuahuaLocalRoot();
                string profileDir = Path.Combine(root, "WebView2-ScriptViewer");
                Directory.CreateDirectory(profileDir);
                viewerEnv = await CoreWebView2Environment.CreateAsync(null, profileDir);
                if (IsDisposed) return;
                await feishuWebView.EnsureCoreWebView2Async(viewerEnv);
                if (IsDisposed || feishuWebView.CoreWebView2 == null) return;

                feishuWebView.CoreWebView2.Settings.AreHostObjectsAllowed = false;
                feishuWebView.CoreWebView2.SourceChanged += delegate
                {
                    if (!IsDisposed && feishuWebView.Source != null)
                    {
                        string u = feishuWebView.Source.ToString();
                        if (!string.IsNullOrEmpty(u))
                        {
                            urlInput.Text = u;
                            pendingUrl = u;
                        }
                    }
                };
                feishuWebView.CoreWebView2.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs e)
                {
                    if (e != null && !string.IsNullOrWhiteSpace(e.Uri))
                    {
                        e.Handled = true;
                        feishuWebView.CoreWebView2.Navigate(e.Uri);
                    }
                };
                webViewInitialized = true;
                feishuWebView.CoreWebView2.Navigate(NormalizeHttpUrl(pendingUrl));
                statusLabel.Text = "飞书/在线文档视口已就绪";
            }
            catch (Exception ex)
            {
                if (!IsDisposed)
                {
                    statusLabel.Text = "文档视口初始化失败：" + ex.Message;
                }
            }
            finally
            {
                webViewInitializing = false;
            }
        }

        private void NavigateFeishuUrl(string raw)
        {
            string target = NormalizeHttpUrl(raw);
            pendingUrl = target;
            urlInput.Text = target;
            SavePrefsSafe();
            if (webViewInitialized && feishuWebView.CoreWebView2 != null)
            {
                feishuWebView.CoreWebView2.Navigate(target);
            }
            else
            {
                Task ignored = EnsureFeishuWebViewAsync();
            }
        }

        private void OnEpisodeChanged(int nextEp)
        {
            if (nextEp == currentEpisode) return;
            if (modeCombo.SelectedIndex == 1)
            {
                SaveCurrentEpisodeLocalNote();
            }
            currentEpisode = nextEp;
            if (modeCombo.SelectedIndex == 1)
            {
                LoadEpisodeLocalNote(currentEpisode);
            }
            SavePrefsSafe();
        }

        /// <summary>
        /// Locates Episode N inside embedded Feishu/WebView2 using DOM TreeWalker (Arabic + Chinese numerals + scene markers),
        /// or switches & highlights inside the local per-episode editor.
        /// </summary>
        private async Task LocateCurrentEpisodeAsync()
        {
            int ep = (int)episodeInput.Value;
            currentEpisode = ep;

            if (modeCombo.SelectedIndex == 1)
            {
                LoadEpisodeLocalNote(ep);
                statusLabel.Text = "已切换至本地第 " + ep + " 集台词本";
                return;
            }

            if (!webViewInitialized || feishuWebView.CoreWebView2 == null)
            {
                statusLabel.Text = "正在初始化文档页面，请稍后再点定位…";
                await EnsureFeishuWebViewAsync();
                if (!webViewInitialized || feishuWebView.CoreWebView2 == null) return;
            }

            string cn = ToChineseNumeral(ep);
            var args = new Dictionary<string, object>();
            args["num"] = ep;
            args["cn"] = cn;
            string argJson = JsonHelper.Serialize(args);

            string script =
                "(function(cfg){" +
                "  try {" +
                "    var num = String(cfg.num), cn = String(cfg.cn || '');" +
                "    var patterns = [" +
                "      new RegExp('第\\\\s*0*' + num + '\\\\s*[集章回]')," +
                "      cn ? new RegExp('第\\\\s*' + cn + '\\\\s*[集章回]') : null," +
                "      new RegExp('(?:场次|場次)\\\\s*[：:]?\\\\s*0*' + num + '\\\\s*[-–—]')," +
                "      new RegExp('^\\\\s*0*' + num + '(?:\\\\s+|[：:._-])')" +
                "    ].filter(Boolean);" +
                "    var walker = document.createTreeWalker(document.body || document.documentElement, NodeFilter.SHOW_TEXT, null, false);" +
                "    var node, best = null;" +
                "    while ((node = walker.nextNode())) {" +
                "      var txt = (node.nodeValue || '').trim();" +
                "      if (!txt || txt.length > 160) continue;" +
                "      var p = node.parentElement;" +
                "      if (!p || p.offsetParent === null) continue;" +
                "      for (var i = 0; i < patterns.length; i++) {" +
                "        if (patterns[i].test(txt)) { best = p; break; }" +
                "      }" +
                "      if (best) break;" +
                "    }" +
                "    if (!best) return JSON.stringify({ found: false });" +
                "    best.scrollIntoView({ behavior: 'smooth', block: 'center' });" +
                "    var oldBg = best.style.backgroundColor, oldOutline = best.style.outline;" +
                "    best.style.backgroundColor = '#fff3b0';" +
                "    best.style.outline = '2px solid #16a34a';" +
                "    setTimeout(function(){ best.style.backgroundColor = oldBg; best.style.outline = oldOutline; }, 2400);" +
                "    return JSON.stringify({ found: true, text: (best.innerText || best.textContent || '').slice(0, 48) });" +
                "  } catch (e) { return JSON.stringify({ found: false, error: e.message }); }" +
                "})(" + argJson + ");";

            try
            {
                string raw = await feishuWebView.CoreWebView2.ExecuteScriptAsync(script);
                Dictionary<string, object> parsed = JsonHelper.ParseObject(raw);
                bool found = JsonHelper.GetBool(parsed, "found", false);
                if (found)
                {
                    string snippet = JsonHelper.GetString(parsed, "text", "");
                    statusLabel.Text = "已定位第 " + ep + " 集：" + snippet;
                }
                else
                {
                    statusLabel.Text = "当前可视文档未找到第 " + ep + " 集，请向下滚动加载后再试";
                }
            }
            catch (Exception ex)
            {
                statusLabel.Text = "定位失败：" + ex.Message;
            }
        }

        private void SetLocked(bool locked)
        {
            isLocked = locked;
            localEditor.ReadOnly = locked;
            urlInput.ReadOnly = locked;
            goUrlBtn.Enabled = !locked && modeCombo.SelectedIndex == 0;
            modeCombo.Enabled = !locked;
            episodeInput.Enabled = !locked;
            locateBtn.Enabled = !locked;
            lockShieldOverlay.Visible = locked && modeCombo.SelectedIndex == 0;
            if (lockShieldOverlay.Visible) lockShieldOverlay.BringToFront();
            statusLabel.Text = locked ? "🔒 已锁定位置与内容（防误触）" : "🔓 已解锁，可自由操作";
        }

        private void ToggleBorderlessMode()
        {
            isBorderless = !isBorderless;
            if (isBorderless)
            {
                savedRestoreBounds = Bounds;
                FormBorderStyle = FormBorderStyle.None;
                headerPanel.Visible = false;
                urlBarPanel.Visible = false;
                borderlessDragStrip.Visible = true;
                borderlessBtn.Text = "F4 还原";
            }
            else
            {
                FormBorderStyle = FormBorderStyle.Sizable;
                borderlessDragStrip.Visible = false;
                headerPanel.Visible = true;
                urlBarPanel.Visible = true;
                borderlessBtn.Text = "F4 极简";
                if (!savedRestoreBounds.IsEmpty)
                {
                    Bounds = savedRestoreBounds;
                }
            }
        }

        private void UpdateAutoFadeOpacity()
        {
            if (IsDisposed || !Visible) return;
            if (!autoFadeCheck.Checked)
            {
                if (Math.Abs(Opacity - 1.0) > 0.01) Opacity = 1.0;
                return;
            }
            bool inside = Bounds.Contains(Cursor.Position);
            double target = inside ? 1.0 : inactiveOpacity;
            if (Math.Abs(Opacity - target) > 0.01)
            {
                Opacity = target;
            }
        }

        protected override bool ProcessCmdKey(ref Message msg, Keys keyData)
        {
            if (keyData == Keys.F4)
            {
                ToggleBorderlessMode();
                return true;
            }
            if (keyData == (Keys.Control | Keys.Shift | Keys.L))
            {
                lockCheck.Checked = !lockCheck.Checked;
                return true;
            }
            return base.ProcessCmdKey(ref msg, keyData);
        }

        protected override void WndProc(ref Message m)
        {
            if (isLocked)
            {
                if (m.Msg == WM_SYSCOMMAND)
                {
                    int cmd = m.WParam.ToInt32() & 0xFFF0;
                    if (cmd == SC_MOVE || cmd == SC_SIZE)
                    {
                        return;
                    }
                }
                if (m.Msg == WM_NCHITTEST)
                {
                    base.WndProc(ref m);
                    int ht = m.Result.ToInt32();
                    if (ht == HTCAPTION || (ht >= 10 && ht <= 17))
                    {
                        m.Result = (IntPtr)HTCLIENT;
                    }
                    return;
                }
            }
            base.WndProc(ref m);
        }

        private static string GetHuahuaLocalRoot()
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string dir = Path.Combine(localApp, "HuahuaToolbox");
            try { Directory.CreateDirectory(dir); } catch { }
            return dir;
        }

        private string GetNotePath(int ep)
        {
            string dir = Path.Combine(GetHuahuaLocalRoot(), "ScriptViewerNotes");
            try { Directory.CreateDirectory(dir); } catch { }
            return Path.Combine(dir, "ep_" + ep.ToString(CultureInfo.InvariantCulture) + ".txt");
        }

        private void LoadEpisodeLocalNote(int ep)
        {
            loadingEpisodeText = true;
            try
            {
                string path = GetNotePath(ep);
                localEditor.Text = File.Exists(path) ? File.ReadAllText(path, Encoding.UTF8) : "";
            }
            catch
            {
                localEditor.Text = "";
            }
            finally
            {
                loadingEpisodeText = false;
            }
        }

        private void SaveCurrentEpisodeLocalNote()
        {
            if (loadingEpisodeText || IsDisposed) return;
            try
            {
                string path = GetNotePath(currentEpisode);
                File.WriteAllText(path, localEditor.Text ?? "", new UTF8Encoding(false));
            }
            catch { }
        }

        private string GetPrefsPath()
        {
            return Path.Combine(GetHuahuaLocalRoot(), "script-viewer-prefs.json");
        }

        private void LoadPrefsSafe()
        {
            try
            {
                string path = GetPrefsPath();
                if (!File.Exists(path)) return;
                Dictionary<string, object> dict = JsonHelper.ParseObject(File.ReadAllText(path, Encoding.UTF8));
                if (dict == null) return;
                string url = JsonHelper.GetString(dict, "feishuUrl", "");
                if (!string.IsNullOrWhiteSpace(url))
                {
                    pendingUrl = NormalizeHttpUrl(url);
                    urlInput.Text = pendingUrl;
                }
                int ep = JsonHelper.GetInt(dict, "episode", 1);
                if (ep >= 1 && ep <= 9999)
                {
                    currentEpisode = ep;
                    episodeInput.Value = ep;
                }
                int op = JsonHelper.GetInt(dict, "opacityPct", 55);
                if (op >= 35 && op <= 100)
                {
                    opacitySlider.Value = op;
                    inactiveOpacity = op / 100.0;
                    opacityLabel.Text = op + "%";
                }
                autoFadeCheck.Checked = JsonHelper.GetBool(dict, "autoFade", true);
                topMostCheck.Checked = JsonHelper.GetBool(dict, "topMost", true);
                TopMost = topMostCheck.Checked;
                int modeIdx = JsonHelper.GetInt(dict, "modeIndex", 0);
                if (modeIdx == 0 || modeIdx == 1)
                {
                    modeCombo.SelectedIndex = modeIdx;
                }
            }
            catch { }
        }

        private void SavePrefsSafe()
        {
            try
            {
                var map = new Dictionary<string, object>();
                map["feishuUrl"] = pendingUrl ?? "";
                map["episode"] = currentEpisode;
                map["opacityPct"] = opacitySlider.Value;
                map["autoFade"] = autoFadeCheck.Checked;
                map["topMost"] = topMostCheck.Checked;
                map["modeIndex"] = modeCombo.SelectedIndex;
                File.WriteAllText(GetPrefsPath(), JsonHelper.Serialize(map), new UTF8Encoding(false));
            }
            catch { }
        }

        private static string NormalizeHttpUrl(string raw)
        {
            string s = (raw ?? "").Trim();
            if (string.IsNullOrEmpty(s)) return "https://feishu.cn/drive/home/";
            if (s.IndexOf("://", StringComparison.Ordinal) < 0) s = "https://" + s;
            Uri parsed;
            if (!Uri.TryCreate(s, UriKind.Absolute, out parsed)) return "https://feishu.cn/drive/home/";
            if (!string.Equals(parsed.Scheme, "https", StringComparison.OrdinalIgnoreCase) &&
                !string.Equals(parsed.Scheme, "http", StringComparison.OrdinalIgnoreCase))
            {
                return "https://feishu.cn/drive/home/";
            }
            return parsed.AbsoluteUri;
        }

        private static string ToChineseNumeral(int n)
        {
            if (n <= 0 || n > 9999) return n.ToString(CultureInfo.InvariantCulture);
            string[] digits = new[] { "零", "一", "二", "三", "四", "五", "六", "七", "八", "九" };
            if (n < 10) return digits[n];
            if (n < 20) return "十" + (n % 10 == 0 ? "" : digits[n % 10]);
            if (n < 100) return digits[n / 10] + "十" + (n % 10 == 0 ? "" : digits[n % 10]);
            var sb = new StringBuilder();
            int thousands = n / 1000;
            int hundreds = (n % 1000) / 100;
            int tens = (n % 100) / 10;
            int ones = n % 10;
            if (thousands > 0) sb.Append(digits[thousands]).Append("千");
            if (hundreds > 0) sb.Append(digits[hundreds]).Append("百");
            else if (thousands > 0 && (tens > 0 || ones > 0)) sb.Append("零");
            if (tens > 0) sb.Append(digits[tens]).Append("十");
            else if (hundreds > 0 && ones > 0) sb.Append("零");
            if (ones > 0) sb.Append(digits[ones]);
            return sb.ToString();
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                if (fadeTimer != null) { fadeTimer.Dispose(); }
                if (saveDebounceTimer != null) { saveDebounceTimer.Dispose(); }
                if (feishuWebView != null) { try { feishuWebView.Dispose(); } catch { } }
            }
            base.Dispose(disposing);
        }
    }
}
