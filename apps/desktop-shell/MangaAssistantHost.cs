using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Resolves the migrated 23-file Chrome MV3 AI Manga Assistant extension (manifest.json +
    /// Doubao watermark-free downloader + LiblibAI/Canvas auto-paste + richtext-fill).
    /// Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal static class MangaExtensionResolver
    {
        public static string ResolveExtensionDir(string appBaseDir)
        {
            var candidates = new List<string>();
            string linked = RuntimeLinksStore.ReadLink("ai-manga-assistant");
            if (!string.IsNullOrWhiteSpace(linked))
            {
                candidates.Add(linked);
            }

            if (!string.IsNullOrWhiteSpace(appBaseDir))
            {
                candidates.Add(Path.Combine(appBaseDir, "tools", "ai-manga-assistant"));
                try
                {
                    DirectoryInfo dir = new DirectoryInfo(appBaseDir);
                    for (int depth = 0; depth < 5 && dir != null; depth++, dir = dir.Parent)
                    {
                        candidates.Add(Path.Combine(dir.FullName, "tools", "ai-manga-assistant"));
                    }
                }
                catch { }
            }

            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "ai-manga-assistant"));
            candidates.Add(Path.Combine(RuntimeLinksStore.GetDataRoot(), "tools", "ai-manga-assistant"));

            for (int i = 0; i < candidates.Count; i++)
            {
                string cand = candidates[i];
                try
                {
                    if (!string.IsNullOrWhiteSpace(cand) && File.Exists(Path.Combine(cand, "manifest.json")))
                    {
                        return Path.GetFullPath(cand);
                    }
                }
                catch { }
            }
            return "";
        }
    }

    /// <summary>
    /// 1:1 port of original MainForm.AICreation.cs dual-pane WebView2 AI Manga Assistant host:
    /// Left pane = AI platform web browser (Doubao, Jimeng, Kling, DeepSeek, Kimi, Qwen, Gemini, ChatGPT, LiblibAI);
    /// Right pane = MV3 Chrome extension sidepanel (chrome-extension://.../popup.html with Doubao watermark-free capture);
    /// Plus DPAPI local credential manager and prompt auto-insertion.
    /// All modal/file dialogs are dispatched through BeginInvoke to avoid WebView2 COM re-entrancy deadlocks.
    /// Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal sealed class MangaAssistantWorkspacePanel : UserControl
    {
        private static readonly string[] PlatformOrder = new string[]
        {
            "豆包", "即梦", "可灵", "DeepSeek", "Kimi", "通义千问", "Gemini", "ChatGPT", "LiblibAI"
        };

        private readonly string baseDir;
        private readonly Action onToggleWindowMode;
        private readonly Action<string, bool, string> onStateNotify;

        private readonly Panel toolbar;
        private readonly ComboBox siteCombo;
        private readonly TextBox addressBox;
        private readonly Button btnGo;
        private readonly Button btnRefresh;
        private readonly Button btnAccount;
        private readonly Button btnPickExt;
        private readonly Button btnToggleSide;
        private readonly Button btnPopout;

        private readonly Panel promptBar;
        private readonly Label promptStatusLabel;
        private readonly Button btnRetryInsert;
        private readonly Button btnCopyPrompt;

        private readonly SplitContainer split;
        private readonly WebView2 siteWebView;
        private readonly WebView2 assistantWebView;
        private readonly Label assistantOverlay;

        private CoreWebView2Environment sharedEnv;
        private bool initialized;
        private bool initializing;
        private bool suppressSiteComboEvent;
        private bool standaloneMode;

        private string activeExtensionDir = "";
        private string loadedExtensionId = "";
        private string pendingPrompt = "";
        private string pendingSite = "豆包";
        private string lastTransferPrompt = "";
        private int promptFillGeneration;

        public string ActiveExtensionDir
        {
            get { return activeExtensionDir; }
        }

        public string LoadedExtensionId
        {
            get { return loadedExtensionId; }
        }

        public string CurrentSite
        {
            get
            {
                string selected = siteCombo != null && siteCombo.SelectedItem != null
                    ? Convert.ToString(siteCombo.SelectedItem)
                    : "豆包";
                return string.IsNullOrWhiteSpace(selected) ? "豆包" : selected;
            }
        }

        public MangaAssistantWorkspacePanel(
            string appBaseDir,
            Action toggleWindowModeCallback,
            Action<string, bool, string> stateNotifyCallback)
        {
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onToggleWindowMode = toggleWindowModeCallback;
            onStateNotify = stateNotifyCallback;

            BackColor = Color.FromArgb(248, 250, 248);
            Font = new Font("Microsoft YaHei UI", 9f);

            toolbar = new Panel
            {
                Dock = DockStyle.Top,
                Height = 82,
                BackColor = Color.FromArgb(245, 248, 245),
                Padding = new Padding(8, 6, 8, 4)
            };

            var navRow = new Panel
            {
                Dock = DockStyle.Top,
                Height = 36,
                BackColor = Color.Transparent
            };

            siteCombo = new ComboBox
            {
                Location = new Point(0, 3),
                Size = new Size(124, 28),
                DropDownStyle = ComboBoxStyle.DropDownList,
                Font = new Font("Microsoft YaHei UI", 9.2f)
            };
            for (int i = 0; i < PlatformOrder.Length; i++)
            {
                siteCombo.Items.Add(PlatformOrder[i]);
            }
            siteCombo.SelectedIndex = 0;

            addressBox = new TextBox
            {
                Location = new Point(132, 4),
                Size = new Size(320, 26),
                BorderStyle = BorderStyle.FixedSingle,
                Font = new Font("Segoe UI", 9.2f),
                Text = UrlForService("豆包")
            };

            btnGo = CreateToolbarButton("前往", 54, false);
            btnRefresh = CreateToolbarButton("刷新", 54, false);
            btnAccount = CreateToolbarButton("账号密码", 78, false);
            btnPickExt = CreateToolbarButton("扩展目录", 78, false);
            btnToggleSide = CreateToolbarButton("收起助手", 78, false);
            btnPopout = CreateToolbarButton("独立大窗", 78, true);

            navRow.Controls.Add(siteCombo);
            navRow.Controls.Add(addressBox);
            navRow.Controls.Add(btnGo);
            navRow.Controls.Add(btnRefresh);
            navRow.Controls.Add(btnAccount);
            navRow.Controls.Add(btnPickExt);
            navRow.Controls.Add(btnToggleSide);
            navRow.Controls.Add(btnPopout);

            navRow.Resize += delegate { LayoutNavRow(navRow); };

            promptBar = new Panel
            {
                Dock = DockStyle.Bottom,
                Height = 34,
                BackColor = Color.FromArgb(238, 245, 240),
                Padding = new Padding(8, 3, 6, 3)
            };

            promptStatusLabel = new Label
            {
                Dock = DockStyle.Fill,
                Text = "AI 漫剧双栏宿主就绪 · 含豆包无水印下载器与本机加密账号记忆",
                TextAlign = ContentAlignment.MiddleLeft,
                AutoEllipsis = true,
                ForeColor = Color.FromArgb(42, 74, 58)
            };

            var promptRight = new FlowLayoutPanel
            {
                Dock = DockStyle.Right,
                AutoSize = true,
                WrapContents = false,
                FlowDirection = FlowDirection.LeftToRight,
                BackColor = Color.Transparent,
                Padding = new Padding(0)
            };

            btnRetryInsert = CreateToolbarButton("重试放入", 78, false);
            btnCopyPrompt = CreateToolbarButton("复制提示词", 86, false);
            promptRight.Controls.Add(btnRetryInsert);
            promptRight.Controls.Add(btnCopyPrompt);

            promptBar.Controls.Add(promptStatusLabel);
            promptBar.Controls.Add(promptRight);

            toolbar.Controls.Add(navRow);
            toolbar.Controls.Add(promptBar);

            split = new SplitContainer
            {
                Dock = DockStyle.Fill,
                FixedPanel = FixedPanel.Panel2,
                SplitterWidth = 6,
                BackColor = Color.FromArgb(209, 224, 214)
            };

            siteWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.White
            };
            assistantWebView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.White
            };
            assistantOverlay = new Label
            {
                Text = "正在启动 AI 漫剧助手扩展…",
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleCenter,
                ForeColor = Color.FromArgb(72, 92, 82),
                BackColor = Color.White,
                Padding = new Padding(16)
            };

            split.Panel1.Controls.Add(siteWebView);
            split.Panel2.Controls.Add(assistantWebView);
            split.Panel2.Controls.Add(assistantOverlay);
            assistantOverlay.BringToFront();

            Controls.Add(split);
            Controls.Add(toolbar);

            WireEvents();
            LayoutNavRow(navRow);

            HandleCreated += delegate
            {
                BeginInvoke(new Action(delegate
                {
                    ApplySplitLayout();
                    LayoutNavRow(navRow);
                }));
            };
        }

        private static Button CreateToolbarButton(string text, int width, bool primary)
        {
            var btn = new Button
            {
                Text = text,
                Width = width,
                Height = 28,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Font = new Font("Microsoft YaHei UI", 8.8f, primary ? FontStyle.Bold : FontStyle.Regular),
                BackColor = primary ? Color.FromArgb(24, 128, 80) : Color.White,
                ForeColor = primary ? Color.White : Color.FromArgb(24, 58, 42),
                Margin = new Padding(4, 0, 0, 0)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(182, 204, 190);
            return btn;
        }

        private void LayoutNavRow(Panel row)
        {
            if (row == null || row.IsDisposed) return;
            int w = row.ClientSize.Width;
            int gap = 6;
            int rightX = w;

            Button[] rightButtons = new Button[] { btnPopout, btnToggleSide, btnPickExt, btnAccount, btnRefresh, btnGo };
            for (int i = 0; i < rightButtons.Length; i++)
            {
                rightX -= rightButtons[i].Width;
                rightButtons[i].Location = new Point(Math.Max(132, rightX), 3);
                rightX -= gap;
            }
            int addrW = Math.Max(140, rightX - 132);
            addressBox.Location = new Point(132, 4);
            addressBox.Width = addrW;
        }

        private void ApplySplitLayout()
        {
            if (split.IsDisposed || split.ClientSize.Width < 300) return;
            try
            {
                int available = Math.Max(100, split.ClientSize.Width - split.SplitterWidth);
                split.Panel1MinSize = Math.Min(360, available / 2);
                split.Panel2MinSize = Math.Min(280, available / 3);
                int desired = Math.Max(split.Panel1MinSize, available - Math.Min(460, available / 3));
                if (desired >= split.Panel1MinSize && desired <= available - split.Panel2MinSize)
                {
                    split.SplitterDistance = desired;
                }
            }
            catch { }
        }

        private void WireEvents()
        {
            siteCombo.SelectedIndexChanged += delegate
            {
                if (suppressSiteComboEvent) return;
                string svc = CurrentSite;
                addressBox.Text = UrlForService(svc);
                NavigateAddress();
            };

            addressBox.KeyDown += delegate(object s, KeyEventArgs e)
            {
                if (e.KeyCode == Keys.Enter)
                {
                    e.SuppressKeyPress = true;
                    NavigateAddress();
                }
            };

            btnGo.Click += delegate { NavigateAddress(); };
            btnRefresh.Click += delegate
            {
                if (siteWebView != null && siteWebView.CoreWebView2 != null)
                {
                    siteWebView.CoreWebView2.Reload();
                }
            };

            // Strictly marshal modal credential dialog out via BeginInvoke to never block WebView2 COM loop
            btnAccount.Click += delegate
            {
                string service = ServiceFromUrl(addressBox.Text);
                if (string.IsNullOrWhiteSpace(service)) service = CurrentSite;
                BeginInvoke(new Action(delegate { OpenCredentialDialog(service); }));
            };

            // Strictly marshal folder picker via BeginInvoke
            btnPickExt.Click += delegate
            {
                BeginInvoke(new Action(delegate { PromptPickExtensionFolder(); }));
            };

            btnToggleSide.Click += delegate
            {
                split.Panel2Collapsed = !split.Panel2Collapsed;
                btnToggleSide.Text = split.Panel2Collapsed ? "展开助手" : "收起助手";
            };

            btnPopout.Click += delegate
            {
                if (onToggleWindowMode != null) onToggleWindowMode();
            };

            btnRetryInsert.Click += delegate
            {
                string toFill = !string.IsNullOrWhiteSpace(pendingPrompt) ? pendingPrompt : lastTransferPrompt;
                if (string.IsNullOrWhiteSpace(toFill))
                {
                    SetPromptStatus("当前没有待放入的提示词。");
                    return;
                }
                QueuePromptTransfer(CurrentSite, toFill);
            };

            btnCopyPrompt.Click += delegate
            {
                string text = !string.IsNullOrWhiteSpace(pendingPrompt) ? pendingPrompt : lastTransferPrompt;
                if (string.IsNullOrWhiteSpace(text))
                {
                    SetPromptStatus("暂无可复制的提示词。");
                    return;
                }
                try
                {
                    Clipboard.SetText(text);
                    SetPromptStatus("提示词已复制到剪贴板，可在平台输入框直接粘贴。");
                }
                catch (Exception ex)
                {
                    SetPromptStatus("复制失败：" + ex.Message);
                }
            };
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            standaloneMode = isStandalone;
            btnPopout.Text = standaloneMode ? "停靠工作台" : "独立大窗";
        }

        public async Task EnsureInitializedAsync(string initialSite, string initialPrompt)
        {
            if (IsDisposed) return;

            if (!string.IsNullOrWhiteSpace(initialSite))
            {
                SelectSiteComboSilently(initialSite);
                addressBox.Text = UrlForService(initialSite);
            }
            if (!string.IsNullOrWhiteSpace(initialPrompt))
            {
                pendingPrompt = initialPrompt;
                pendingSite = CurrentSite;
                lastTransferPrompt = initialPrompt;
            }

            if (initialized)
            {
                if (!string.IsNullOrWhiteSpace(initialPrompt))
                {
                    QueuePromptTransfer(CurrentSite, initialPrompt);
                }
                else if (!string.IsNullOrWhiteSpace(initialSite) && siteWebView.CoreWebView2 != null)
                {
                    string targetUrl = UrlForService(initialSite);
                    if (!string.Equals(ServiceFromUrl(siteWebView.CoreWebView2.Source), initialSite, StringComparison.OrdinalIgnoreCase))
                    {
                        siteWebView.CoreWebView2.Navigate(targetUrl);
                    }
                }
                return;
            }

            if (initializing) return;
            initializing = true;

            try
            {
                activeExtensionDir = MangaExtensionResolver.ResolveExtensionDir(baseDir);

                if (sharedEnv == null)
                {
                    Directory.CreateDirectory(MangaCredentialStore.BrowserProfileDirectory);
                    var options = new CoreWebView2EnvironmentOptions();
                    options.AreBrowserExtensionsEnabled = true;
                    sharedEnv = await CoreWebView2Environment.CreateAsync(
                        null,
                        MangaCredentialStore.BrowserProfileDirectory,
                        options);
                    if (IsDisposed) return;
                }

                await siteWebView.EnsureCoreWebView2Async(sharedEnv);
                if (IsDisposed) return;

                ConfigureWebViewSecurity(siteWebView.CoreWebView2);

                siteWebView.CoreWebView2.SourceChanged += delegate
                {
                    if (!addressBox.IsDisposed && siteWebView.Source != null)
                    {
                        addressBox.Text = siteWebView.Source.ToString();
                        string detected = ServiceFromUrl(addressBox.Text);
                        if (!string.IsNullOrWhiteSpace(detected))
                        {
                            SelectSiteComboSilently(detected);
                        }
                    }
                };

                siteWebView.CoreWebView2.NavigationCompleted += async delegate(object s, CoreWebView2NavigationCompletedEventArgs e)
                {
                    if (siteWebView.IsDisposed || siteWebView.CoreWebView2 == null) return;
                    if (!e.IsSuccess)
                    {
                        SetPromptStatus("平台加载未完成，可刷新重试；待发送提示词已保留。");
                        return;
                    }
                    string service = ServiceFromUrl(siteWebView.CoreWebView2.Source);
                    Task ignoredCred = InjectCredentialsAsync(service);
                    await TryFillPendingPromptAsync(service);
                };

                siteWebView.CoreWebView2.NewWindowRequested += delegate(object s, CoreWebView2NewWindowRequestedEventArgs e)
                {
                    e.Handled = true;
                    Uri uri;
                    if (Uri.TryCreate(e.Uri, UriKind.Absolute, out uri) &&
                        (uri.Scheme == Uri.UriSchemeHttps || uri.Scheme == Uri.UriSchemeHttp))
                    {
                        siteWebView.CoreWebView2.Navigate(uri.ToString());
                    }
                };

                siteWebView.CoreWebView2.Navigate(addressBox.Text);

                await assistantWebView.EnsureCoreWebView2Async(sharedEnv);
                if (IsDisposed) return;
                ConfigureWebViewSecurity(assistantWebView.CoreWebView2);

                await LoadExtensionIntoAssistantPaneAsync();
                initialized = true;

                if (!string.IsNullOrWhiteSpace(pendingPrompt))
                {
                    Task ignoredTimeout = WatchTransferTimeoutAsync(++promptFillGeneration);
                }

                NotifyState();
            }
            catch (Exception ex)
            {
                assistantOverlay.Visible = true;
                assistantOverlay.ForeColor = Color.Firebrick;
                assistantOverlay.Text = "AI 漫剧助手初始化失败\r\n\r\n" + ex.Message + "\r\n\r\n可点击上方「扩展目录」重新指定 tools\\ai-manga-assistant。";
                SetPromptStatus("启动失败：" + ex.Message);
            }
            finally
            {
                initializing = false;
            }
        }

        private async Task LoadExtensionIntoAssistantPaneAsync()
        {
            if (siteWebView.CoreWebView2 == null || assistantWebView.CoreWebView2 == null) return;

            if (string.IsNullOrWhiteSpace(activeExtensionDir) || !File.Exists(Path.Combine(activeExtensionDir, "manifest.json")))
            {
                loadedExtensionId = "";
                assistantOverlay.Visible = true;
                assistantOverlay.ForeColor = Color.FromArgb(148, 72, 24);
                assistantOverlay.Text = "未检测到 AI 漫剧助手 MV3 扩展目录\r\n（tools\\ai-manga-assistant\\manifest.json）\r\n\r\n左侧 AI 平台仍可正常登录与发图，\r\n点击上方「扩展目录」挂载后即可启用豆包无水印下载器与侧栏扩展。";
                return;
            }

            IReadOnlyList<CoreWebView2BrowserExtension> existing =
                await siteWebView.CoreWebView2.Profile.GetBrowserExtensionsAsync();
            CoreWebView2BrowserExtension ext = null;
            if (existing != null)
            {
                for (int i = 0; i < existing.Count; i++)
                {
                    string name = existing[i].Name ?? "";
                    if (name.IndexOf("漫剧", StringComparison.OrdinalIgnoreCase) >= 0 ||
                        name.IndexOf("manga", StringComparison.OrdinalIgnoreCase) >= 0)
                    {
                        ext = existing[i];
                        break;
                    }
                }
            }
            if (ext == null)
            {
                ext = await siteWebView.CoreWebView2.Profile.AddBrowserExtensionAsync(activeExtensionDir);
            }
            if (ext != null)
            {
                loadedExtensionId = ext.Id ?? "";
                assistantWebView.CoreWebView2.Navigate("chrome-extension://" + loadedExtensionId + "/popup.html");
                assistantOverlay.Visible = false;
            }
        }

        private static void ConfigureWebViewSecurity(CoreWebView2 core)
        {
            if (core == null) return;
            core.Settings.IsStatusBarEnabled = false;
            core.Settings.AreDevToolsEnabled = false;
            core.Settings.AreDefaultContextMenusEnabled = true;
        }

        public void QueuePromptTransfer(string site, string prompt)
        {
            if (string.IsNullOrWhiteSpace(prompt)) return;
            string targetSite = string.IsNullOrWhiteSpace(site) ? CurrentSite : site;
            pendingSite = targetSite;
            pendingPrompt = prompt;
            lastTransferPrompt = prompt;

            int requestGen = ++promptFillGeneration;
            Task ignoredTimeout = WatchTransferTimeoutAsync(requestGen);
            SetPromptStatus("正在准备将提示词注入「" + targetSite + "」输入框…");

            if (siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null)
            {
                return;
            }

            string currentSvc = ServiceFromUrl(siteWebView.CoreWebView2.Source);
            if (!string.Equals(currentSvc, targetSite, StringComparison.OrdinalIgnoreCase))
            {
                SelectSiteComboSilently(targetSite);
                addressBox.Text = UrlForService(targetSite);
                NavigateAddress();
            }
            else
            {
                Task ignoredFill = TryFillPendingPromptAsync(targetSite);
            }
        }

        private async Task WatchTransferTimeoutAsync(int requestGen)
        {
            await Task.Delay(15000);
            if (!IsDisposed && requestGen == promptFillGeneration && !string.IsNullOrWhiteSpace(pendingPrompt))
            {
                SetPromptStatus("平台输入框暂未就绪，请先完成登录或等待页面加载，再点击「重试放入」或「复制提示词」。");
            }
        }

        private async Task TryFillPendingPromptAsync(string service)
        {
            if (string.IsNullOrWhiteSpace(pendingPrompt) || string.IsNullOrWhiteSpace(service)) return;
            if (!string.Equals(service, pendingSite, StringComparison.OrdinalIgnoreCase)) return;

            int generation = ++promptFillGeneration;
            string prompt = pendingPrompt;
            string target = pendingSite;
            SetPromptStatus("正在等待「" + target + "」输入框就绪…");

            try
            {
                for (int attempt = 0; attempt < 20; attempt++)
                {
                    if (generation != promptFillGeneration ||
                        !string.Equals(prompt, pendingPrompt, StringComparison.Ordinal) ||
                        !string.Equals(target, pendingSite, StringComparison.OrdinalIgnoreCase) ||
                        siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null)
                    {
                        return;
                    }

                    if (!string.Equals(ServiceFromUrl(siteWebView.CoreWebView2.Source), target, StringComparison.OrdinalIgnoreCase))
                    {
                        SetPromptStatus("页面已切换至其他平台，可点击「重试放入」切回目标平台。");
                        return;
                    }

                    Task<string> evalTask = siteWebView.CoreWebView2.ExecuteScriptAsync(MangaPromptInsertion.BuildScript(prompt));
                    Task completed = await Task.WhenAny(evalTask, Task.Delay(2500));
                    if (!ReferenceEquals(completed, evalTask))
                    {
                        if (generation != promptFillGeneration) return;
                        SetPromptStatus("页面响应较慢，提示词已保留；可稍后点击「重试放入」或「复制提示词」。");
                        return;
                    }

                    string raw = await evalTask;
                    string result = (raw ?? "").Trim('"');
                    if (generation != promptFillGeneration) return;

                    if (result == "inserted")
                    {
                        pendingPrompt = "";
                        SetPromptStatus("已精准注入「" + target + "」输入框，请检查确认后自行发送。");
                        return;
                    }
                    if (result == "draft")
                    {
                        SetPromptStatus("检测到输入框已有您正在编写的草稿；请清空后点击「重试放入」，或直接复制提示词。");
                        return;
                    }
                    await Task.Delay(500);
                }

                if (generation == promptFillGeneration)
                {
                    SetPromptStatus("尚未找到可用输入框，请先完成登录或进入对话页，再点击「重试放入」。");
                }
            }
            catch
            {
                if (generation == promptFillGeneration)
                {
                    SetPromptStatus("提示词注入未完成，内容已保留；可重试放入或复制粘贴。");
                }
            }
        }

        private async Task InjectCredentialsAsync(string service)
        {
            try
            {
                if (string.IsNullOrWhiteSpace(service)) return;
                if (siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null) return;
                MangaCredential cred = MangaCredentialStore.Load(service);
                if (string.IsNullOrWhiteSpace(cred.UserName) || string.IsNullOrEmpty(cred.Password)) return;
                string script = MangaCredentialStore.BuildAutoFillScript(cred.UserName, cred.Password);
                await siteWebView.CoreWebView2.ExecuteScriptAsync(script);
            }
            catch { }
        }

        public void OpenCredentialDialog(string currentService)
        {
            if (IsDisposed) return;
            Form owner = FindForm();
            using (var dialog = new Form())
            {
                dialog.Text = "AI 平台账号密码 · 本机 DPAPI 加密保存";
                dialog.StartPosition = FormStartPosition.CenterParent;
                dialog.FormBorderStyle = FormBorderStyle.FixedDialog;
                dialog.MaximizeBox = false;
                dialog.MinimizeBox = false;
                dialog.ClientSize = new Size(500, 310);
                dialog.BackColor = Color.FromArgb(248, 250, 248);
                dialog.Font = new Font("Microsoft YaHei UI", 9.5f);
                if (owner != null && owner.Icon != null) dialog.Icon = owner.Icon;

                dialog.Controls.Add(new Label { Text = "平台", Location = new Point(26, 26), Size = new Size(86, 24), Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold) });
                var serviceBox = new ComboBox { Location = new Point(120, 23), Size = new Size(346, 28), DropDownStyle = ComboBoxStyle.DropDownList };
                for (int i = 0; i < PlatformOrder.Length; i++) serviceBox.Items.Add(PlatformOrder[i]);
                int matchedIdx = Array.IndexOf(PlatformOrder, currentService ?? "");
                serviceBox.SelectedIndex = matchedIdx >= 0 ? matchedIdx : 0;
                dialog.Controls.Add(serviceBox);

                dialog.Controls.Add(new Label { Text = "账号 / 邮箱", Location = new Point(26, 74), Size = new Size(86, 24), Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold) });
                var userBox = new TextBox { Location = new Point(120, 71), Size = new Size(346, 28), BorderStyle = BorderStyle.FixedSingle };
                dialog.Controls.Add(userBox);

                dialog.Controls.Add(new Label { Text = "密码", Location = new Point(26, 120), Size = new Size(86, 24), Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold) });
                var passBox = new TextBox { Location = new Point(120, 117), Size = new Size(346, 28), BorderStyle = BorderStyle.FixedSingle, UseSystemPasswordChar = true };
                dialog.Controls.Add(passBox);

                var showPass = new CheckBox { Text = "显示密码", Location = new Point(120, 154), Size = new Size(110, 24) };
                showPass.CheckedChanged += delegate { passBox.UseSystemPasswordChar = !showPass.Checked; };
                dialog.Controls.Add(showPass);

                dialog.Controls.Add(new Label
                {
                    Text = "凭据仅加密存储在当前 Windows 用户目录（DPAPI CurrentUser）。仅在登录页自动填写，绝不上传云端、绝不自动点击登录。",
                    Location = new Point(26, 186),
                    Size = new Size(444, 44),
                    ForeColor = Color.FromArgb(90, 108, 98)
                });

                Button saveBtn = CreateToolbarButton("加密保存", 120, true);
                saveBtn.Location = new Point(26, 246);
                saveBtn.Height = 36;
                Button clearBtn = CreateToolbarButton("清除此平台", 120, false);
                clearBtn.Location = new Point(160, 246);
                clearBtn.Height = 36;
                Button folderBtn = CreateToolbarButton("打开凭据目录", 148, false);
                folderBtn.Location = new Point(294, 246);
                folderBtn.Height = 36;
                dialog.Controls.Add(saveBtn);
                dialog.Controls.Add(clearBtn);
                dialog.Controls.Add(folderBtn);

                Action reloadFields = delegate
                {
                    string svc = Convert.ToString(serviceBox.SelectedItem) ?? "豆包";
                    MangaCredential val = MangaCredentialStore.Load(svc);
                    userBox.Text = val.UserName;
                    passBox.Text = val.Password;
                };
                serviceBox.SelectedIndexChanged += delegate { reloadFields(); };
                reloadFields();

                saveBtn.Click += delegate
                {
                    try
                    {
                        string svc = Convert.ToString(serviceBox.SelectedItem) ?? "豆包";
                        MangaCredentialStore.Save(svc, userBox.Text, passBox.Text);
                        SetPromptStatus("已本机加密保存「" + svc + "」登录凭据。");
                        Task ignored = InjectCredentialsAsync(svc);
                        dialog.DialogResult = DialogResult.OK;
                    }
                    catch (Exception ex)
                    {
                        MessageBox.Show(dialog, ex.Message, "无法保存", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                    }
                };

                clearBtn.Click += delegate
                {
                    string svc = Convert.ToString(serviceBox.SelectedItem) ?? "豆包";
                    MangaCredentialStore.Clear(svc);
                    userBox.Clear();
                    passBox.Clear();
                    SetPromptStatus("已清除「" + svc + "」的本机加密凭据。");
                };

                folderBtn.Click += delegate
                {
                    Directory.CreateDirectory(MangaCredentialStore.CredentialDirectory);
                    NativeFileDialogs.OpenInExplorer(MangaCredentialStore.CredentialDirectory, false);
                };

                dialog.ShowDialog(owner);
            }
        }

        private void PromptPickExtensionFolder()
        {
            if (IsDisposed) return;
            Form owner = FindForm();
            NativeDialogResult res = NativeFileDialogs.PickFolder(
                owner,
                "选择 AI 漫剧助手 Chrome MV3 扩展目录（需包含 manifest.json）",
                activeExtensionDir);
            if (!res.Ok || string.IsNullOrWhiteSpace(res.Path)) return;

            string picked = res.Path.Trim();
            if (!File.Exists(Path.Combine(picked, "manifest.json")))
            {
                MessageBox.Show(owner, "所选目录缺少 manifest.json，请选择 tools\\ai-manga-assistant 目录。", "扩展目录无效", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                return;
            }
            activeExtensionDir = picked;
            RuntimeLinksStore.SaveLink("ai-manga-assistant", picked);
            Task ignored = LoadExtensionIntoAssistantPaneAsync();
            NotifyState();
        }

        private void NavigateAddress()
        {
            if (siteWebView == null || siteWebView.IsDisposed || siteWebView.CoreWebView2 == null) return;
            string target = (addressBox.Text ?? "").Trim();
            if (string.IsNullOrEmpty(target)) return;
            if (!target.StartsWith("http://", StringComparison.OrdinalIgnoreCase) &&
                !target.StartsWith("https://", StringComparison.OrdinalIgnoreCase))
            {
                target = "https://" + target;
            }
            Uri uri;
            if (Uri.TryCreate(target, UriKind.Absolute, out uri) &&
                (uri.Scheme == Uri.UriSchemeHttps || uri.Scheme == Uri.UriSchemeHttp))
            {
                siteWebView.CoreWebView2.Navigate(uri.ToString());
            }
        }

        private void SelectSiteComboSilently(string service)
        {
            if (siteCombo == null || siteCombo.IsDisposed) return;
            int idx = Array.IndexOf(PlatformOrder, service ?? "");
            if (idx < 0) return;
            suppressSiteComboEvent = true;
            try { siteCombo.SelectedIndex = idx; }
            finally { suppressSiteComboEvent = false; }
        }

        private void SetPromptStatus(string text)
        {
            if (promptStatusLabel != null && !promptStatusLabel.IsDisposed)
            {
                promptStatusLabel.Text = text ?? "";
            }
        }

        private void NotifyState()
        {
            if (onStateNotify != null)
            {
                try { onStateNotify(CurrentSite, !string.IsNullOrEmpty(loadedExtensionId), activeExtensionDir); }
                catch { }
            }
        }

        public static string ServiceFromUrl(string value)
        {
            Uri uri;
            if (!Uri.TryCreate(value ?? "", UriKind.Absolute, out uri)) return "";
            string host = uri.Host.ToLowerInvariant();
            if (host.Contains("google.com")) return "Gemini";
            if (host.Contains("chatgpt.com") || host.Contains("openai.com")) return "ChatGPT";
            if (host.Contains("deepseek.com")) return "DeepSeek";
            if (host.Contains("kimi.com")) return "Kimi";
            if (host.Contains("qianwen.com") || host.Contains("aliyun.com")) return "通义千问";
            if (host.Contains("liblib.tv")) return "LiblibAI";
            if (host.Contains("klingai.com")) return "可灵";
            if (host.Contains("jianying.com")) return "即梦";
            if (host.Contains("doubao.com")) return "豆包";
            return "";
        }

        public static string UrlForService(string service)
        {
            string s = (service ?? "").Trim();
            if (s == "即梦") return "https://jimeng.jianying.com/";
            if (s == "可灵") return "https://klingai.com/";
            if (s == "DeepSeek") return "https://chat.deepseek.com/";
            if (s == "Kimi") return "https://www.kimi.com/";
            if (s == "通义千问") return "https://qianwen.com/";
            if (s == "Gemini") return "https://gemini.google.com/app";
            if (s == "ChatGPT") return "https://chatgpt.com/";
            if (s == "LiblibAI") return "https://www.liblib.tv/";
            return "https://www.doubao.com/chat/";
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                try { siteWebView.Dispose(); } catch { }
                try { assistantWebView.Dispose(); } catch { }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Coordinates MangaAssistantWorkspacePanel between docked overlay inside StudioShellForm
    /// and a standalone top-level window without losing login sessions or extension state.
    /// Program.cs integration contract:
    /// - Messages handled: open_manga_assistant / queue_manga_prompt / open_manga_credentials / update_overlay_bounds(target="manga") / hide_embedded_overlays(target="manga"|"all").
    /// - Emits native_overlay_state with target="manga".
    /// Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal sealed class MangaAssistantHostController : IDisposable
    {
        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private readonly Action<string, bool, bool, string, string> onStateChanged;

        private MangaAssistantWorkspacePanel panel;
        private Form standaloneForm;
        private bool isDocked;
        private Rectangle lastDockBounds = Rectangle.Empty;

        public bool IsStandalone
        {
            get { return standaloneForm != null && !standaloneForm.IsDisposed && standaloneForm.Visible; }
        }

        public MangaAssistantHostController(
            StudioShellForm shell,
            string appBaseDir,
            Action<string, bool, bool, string, string> stateChangedCallback)
        {
            ownerShell = shell;
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onStateChanged = stateChangedCallback;
        }

        private MangaAssistantWorkspacePanel EnsurePanel()
        {
            if (panel == null || panel.IsDisposed)
            {
                panel = new MangaAssistantWorkspacePanel(
                    baseDir,
                    ToggleDockWindowMode,
                    delegate(string site, bool extLoaded, string extDir)
                    {
                        NotifyState(isDocked ? "dock" : "window", true, extLoaded, extDir, site);
                    });
            }
            return panel;
        }

        public async Task OpenAsync(string mode, string site, string prompt, Rectangle dockBounds)
        {
            if (ownerShell.IsDisposed) return;
            MangaAssistantWorkspacePanel p = EnsurePanel();
            bool openWindow = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);

            if (openWindow)
            {
                AttachToStandaloneWindow(p);
            }
            else
            {
                AttachDocked(p, dockBounds);
            }

            await p.EnsureInitializedAsync(site, prompt);
            NotifyState(openWindow ? "window" : "dock", true, !string.IsNullOrEmpty(p.LoadedExtensionId), p.ActiveExtensionDir, p.CurrentSite);
        }

        public void QueuePrompt(string site, string prompt)
        {
            if (panel != null && !panel.IsDisposed)
            {
                panel.QueuePromptTransfer(site, prompt);
            }
        }

        public void OpenCredentialDialog(string site)
        {
            if (ownerShell.IsDisposed) return;
            MangaAssistantWorkspacePanel p = EnsurePanel();
            ownerShell.BeginInvoke(new Action(delegate { p.OpenCredentialDialog(site); }));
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
                NotifyState("dock", false, !string.IsNullOrEmpty(panel.LoadedExtensionId), panel.ActiveExtensionDir, panel.CurrentSite);
            }
        }

        private void ToggleDockWindowMode()
        {
            if (panel == null || panel.IsDisposed) return;
            if (isDocked)
            {
                AttachToStandaloneWindow(panel);
                NotifyState("window", true, !string.IsNullOrEmpty(panel.LoadedExtensionId), panel.ActiveExtensionDir, panel.CurrentSite);
            }
            else
            {
                Rectangle target = !lastDockBounds.IsEmpty
                    ? lastDockBounds
                    : new Rectangle(240, 120, Math.Max(480, ownerShell.ClientSize.Width - 260), Math.Max(360, ownerShell.ClientSize.Height - 140));
                AttachDocked(panel, target);
                NotifyState("dock", true, !string.IsNullOrEmpty(panel.LoadedExtensionId), panel.ActiveExtensionDir, panel.CurrentSite);
            }
        }

        private void AttachDocked(MangaAssistantWorkspacePanel p, Rectangle bounds)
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

        private void AttachToStandaloneWindow(MangaAssistantWorkspacePanel p)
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
                    Text = "AI 漫剧助手 · 双栏创作与豆包无水印下载宿主",
                    Size = new Size(1440, 900),
                    MinimumSize = new Size(960, 640),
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
                        NotifyState("window", false, !string.IsNullOrEmpty(p.LoadedExtensionId), p.ActiveExtensionDir, p.CurrentSite);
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

        private void NotifyState(string mode, bool visible, bool extDetected, string extPath, string site)
        {
            if (onStateChanged != null)
            {
                try { onStateChanged(mode, visible, extDetected, extPath ?? "", site ?? ""); }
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
