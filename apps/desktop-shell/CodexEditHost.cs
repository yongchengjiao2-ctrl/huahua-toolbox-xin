using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Net;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Auto-discovers the native Huahua Edit / Codex Edit Python engine, bundled Python runtime,
    /// WeftCut standalone desktop NLE, and Jianying 6.0.1 installation paths.
    /// Strict C# 5.0 (.NET Framework 4.8) compatible.
    /// </summary>
    internal static class CodexEditRuntimeResolver
    {
        public static string GetCodexWorkspaceDir()
        {
            string envWs = Environment.GetEnvironmentVariable("HUAHUA_CODEX_WORKSPACE");
            if (!string.IsNullOrWhiteSpace(envWs))
            {
                return Path.GetFullPath(envWs.Trim());
            }
            return Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "HuahuaToolbox", "codex-edit");
        }

        public static string ResolveEngineScript(string appBaseDir)
        {
            string baseDir = string.IsNullOrWhiteSpace(appBaseDir)
                ? AppDomain.CurrentDomain.BaseDirectory
                : appBaseDir.Trim();
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string dataRoot = RuntimeLinksStore.GetDataRoot();

            var candidates = new List<string>();

            // 1. Highest priority: upgraded 87.5KB huahua-edit\engine\server.py
            AddEngineCandidates(candidates, Environment.GetEnvironmentVariable("HUAHUA_EDIT_ENGINE"));
            AddEngineCandidates(candidates, RuntimeLinksStore.ReadLink("huahua-edit"));
            AddRelativeChain(candidates, baseDir, Path.Combine("tools", "huahua-edit", "engine", "server.py"));
            candidates.Add(Path.Combine(dataRoot, "tools", "huahua-edit", "engine", "server.py"));
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "huahua-edit", "engine", "server.py"));
            candidates.Add(Path.Combine(localApp, "HuahuaToolboxV6", "tools", "huahua-edit", "engine", "server.py"));

            // 2. Fallback: codex-edit\server.py
            AddEngineCandidates(candidates, Environment.GetEnvironmentVariable("HUAHUA_CODEX_EDIT_DIR"));
            AddEngineCandidates(candidates, RuntimeLinksStore.ReadLink("codex-edit"));
            AddRelativeChain(candidates, baseDir, Path.Combine("tools", "codex-edit", "server.py"));
            candidates.Add(Path.Combine(dataRoot, "tools", "codex-edit", "server.py"));
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "codex-edit", "server.py"));
            candidates.Add(Path.Combine(localApp, "HuahuaToolboxV6", "tools", "codex-edit", "server.py"));

            for (int i = 0; i < candidates.Count; i++)
            {
                string cand = candidates[i];
                if (string.IsNullOrWhiteSpace(cand)) continue;
                try
                {
                    if (File.Exists(cand))
                    {
                        return Path.GetFullPath(cand);
                    }
                }
                catch { }
            }
            return "";
        }

        private static void AddEngineCandidates(List<string> list, string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return;
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean) && string.Equals(Path.GetFileName(clean), "server.py", StringComparison.OrdinalIgnoreCase))
                {
                    list.Add(clean);
                    return;
                }
                if (Directory.Exists(clean))
                {
                    list.Add(Path.Combine(clean, "engine", "server.py"));
                    list.Add(Path.Combine(clean, "server.py"));
                    list.Add(Path.Combine(clean, "tools", "huahua-edit", "engine", "server.py"));
                    list.Add(Path.Combine(clean, "tools", "codex-edit", "server.py"));
                }
            }
            catch { }
        }

        private static void AddRelativeChain(List<string> list, string startDir, string relPath)
        {
            string cur = startDir;
            for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
            {
                list.Add(Path.Combine(cur, relPath));
                cur = Path.GetDirectoryName(cur);
            }
        }

        public static string ResolveToolboxRoot(string appBaseDir, string serverPyPath)
        {
            var roots = new List<string>();
            if (!string.IsNullOrWhiteSpace(serverPyPath))
            {
                try
                {
                    string dir = Path.GetDirectoryName(Path.GetFullPath(serverPyPath));
                    for (int i = 0; i < 4 && !string.IsNullOrEmpty(dir); i++)
                    {
                        if (Directory.Exists(Path.Combine(dir, "tools")))
                        {
                            roots.Add(dir);
                        }
                        dir = Path.GetDirectoryName(dir);
                    }
                }
                catch { }
            }

            string cur = appBaseDir;
            for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
            {
                if (Directory.Exists(Path.Combine(cur, "tools")))
                {
                    roots.Add(cur);
                }
                cur = Path.GetDirectoryName(cur);
            }

            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            roots.Add(Path.Combine(localApp, "花花的工具箱"));
            roots.Add(RuntimeLinksStore.GetDataRoot());

            // Prefer root that also ships ffmpeg or drama-roughcut
            for (int i = 0; i < roots.Count; i++)
            {
                string r = roots[i];
                if (string.IsNullOrWhiteSpace(r) || !Directory.Exists(r)) continue;
                if (File.Exists(Path.Combine(r, "tools", "ffmpeg", "bin", "ffmpeg.exe")) ||
                    File.Exists(Path.Combine(r, "tools", "drama-roughcut", "runtime", "python.exe")))
                {
                    return Path.GetFullPath(r);
                }
            }
            for (int i = 0; i < roots.Count; i++)
            {
                string r = roots[i];
                if (!string.IsNullOrWhiteSpace(r) && Directory.Exists(r))
                {
                    return Path.GetFullPath(r);
                }
            }
            return string.IsNullOrWhiteSpace(appBaseDir) ? AppDomain.CurrentDomain.BaseDirectory : appBaseDir;
        }

        public static string ResolvePythonExe(string appBaseDir, string toolboxRoot)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            var candidates = new List<string>();

            if (!string.IsNullOrWhiteSpace(toolboxRoot))
            {
                candidates.Add(Path.Combine(toolboxRoot, "tools", "drama-roughcut", "runtime", "python.exe"));
            }
            AddRelativeChain(candidates, appBaseDir, Path.Combine("tools", "drama-roughcut", "runtime", "python.exe"));
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "drama-roughcut", "runtime", "python.exe"));
            candidates.Add(Path.Combine(localApp, "HuahuaToolboxV6", "tools", "drama-roughcut", "runtime", "python.exe"));

            string linkedPy = RuntimeLinksStore.ReadLink("python");
            if (!string.IsNullOrWhiteSpace(linkedPy))
            {
                if (File.Exists(linkedPy) && string.Equals(Path.GetFileName(linkedPy), "python.exe", StringComparison.OrdinalIgnoreCase))
                {
                    candidates.Add(linkedPy);
                }
                else if (Directory.Exists(linkedPy))
                {
                    candidates.Add(Path.Combine(linkedPy, "python.exe"));
                }
            }

            string envPy = Environment.GetEnvironmentVariable("HUAHUA_PYTHON_EXE");
            if (!string.IsNullOrWhiteSpace(envPy)) candidates.Add(envPy.Trim());

            for (int i = 0; i < candidates.Count; i++)
            {
                string p = candidates[i];
                if (!string.IsNullOrWhiteSpace(p) && File.Exists(p))
                {
                    return Path.GetFullPath(p);
                }
            }

            // Fallback: scan system PATH for python.exe (prefer real installs over WindowsApps stub)
            string pathEnv = Environment.GetEnvironmentVariable("PATH") ?? "";
            string fallbackStub = "";
            string[] dirs = pathEnv.Split(new[] { ';' }, StringSplitOptions.RemoveEmptyEntries);
            for (int i = 0; i < dirs.Length; i++)
            {
                string d = dirs[i].Trim().Trim('"');
                if (string.IsNullOrWhiteSpace(d)) continue;
                try
                {
                    string cand = Path.Combine(d, "python.exe");
                    if (!File.Exists(cand)) continue;
                    if (cand.IndexOf("WindowsApps", StringComparison.OrdinalIgnoreCase) >= 0)
                    {
                        if (string.IsNullOrEmpty(fallbackStub)) fallbackStub = cand;
                        continue;
                    }
                    return Path.GetFullPath(cand);
                }
                catch { }
            }
            return fallbackStub;
        }

        public static string ResolveWeftCutExe(string appBaseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string dataRoot = RuntimeLinksStore.GetDataRoot();
            var candidates = new List<string>();

            string linked = RuntimeLinksStore.ReadLink("huahua-edit");
            if (!string.IsNullOrWhiteSpace(linked))
            {
                if (File.Exists(linked) && string.Equals(Path.GetFileName(linked), "WeftCut.exe", StringComparison.OrdinalIgnoreCase))
                {
                    candidates.Add(linked);
                }
                else if (Directory.Exists(linked))
                {
                    candidates.Add(Path.Combine(linked, "WeftCut", "WeftCut.exe"));
                    candidates.Add(Path.Combine(linked, "WeftCut.exe"));
                }
            }

            AddRelativeChain(candidates, appBaseDir, Path.Combine("tools", "huahua-edit", "WeftCut", "WeftCut.exe"));
            candidates.Add(Path.Combine(dataRoot, "tools", "huahua-edit", "WeftCut", "WeftCut.exe"));
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "huahua-edit", "WeftCut", "WeftCut.exe"));
            candidates.Add(Path.Combine(localApp, "HuahuaToolboxV6", "tools", "huahua-edit", "WeftCut", "WeftCut.exe"));

            for (int i = 0; i < candidates.Count; i++)
            {
                string c = candidates[i];
                if (!string.IsNullOrWhiteSpace(c) && File.Exists(c))
                {
                    return Path.GetFullPath(c);
                }
            }
            return "";
        }

        public static string ResolveJianyingDraftRoot()
        {
            string linked = RuntimeLinksStore.ReadLink("jianying-drafts");
            if (!string.IsNullOrWhiteSpace(linked) && Directory.Exists(linked))
            {
                return Path.GetFullPath(linked);
            }

            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string[] candidates = new[]
            {
                Path.Combine(localApp, "JianyingPro", "User Data", "Projects", "com.lveditor.draft"),
                Path.Combine(localApp, "JianyingPro Drafts"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.MyDocuments), "JianyingPro Drafts")
            };
            for (int i = 0; i < candidates.Length; i++)
            {
                string c = candidates[i];
                if (Directory.Exists(c) && File.Exists(Path.Combine(c, "root_meta_info.json")))
                {
                    return Path.GetFullPath(c);
                }
            }
            for (int i = 0; i < candidates.Length; i++)
            {
                if (Directory.Exists(candidates[i]))
                {
                    return Path.GetFullPath(candidates[i]);
                }
            }
            return "";
        }

        public static string ResolveJianyingExe()
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string progFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
            string[] candidates = new[]
            {
                Path.Combine(localApp, "JianyingPro", "Apps", "JianyingPro.exe"),
                Path.Combine(localApp, "JianyingPro", "JianyingPro.exe"),
                Path.Combine(progFiles, "JianyingPro", "JianyingPro.exe")
            };
            for (int i = 0; i < candidates.Length; i++)
            {
                if (File.Exists(candidates[i])) return Path.GetFullPath(candidates[i]);
            }
            return "";
        }
    }

    /// <summary>
    /// Top-most 460x350 floating command dialog hosting the original Codex Edit floating.html
    /// (accessible via Ctrl+Shift+E or the toolbar "浮窗指令" button).
    /// </summary>
    internal sealed class CodexFloatingForm : Form
    {
        private readonly WebView2 webView;
        private readonly Action onOpenWorkspace;
        private readonly Func<bool> isShellClosing;
        private string activeOrigin = "";
        private string activeToken = "";
        private string profileDir = "";

        private bool brandingScriptInstalled;

        internal const string HuahuaBrandingRewriterScript = @"
(function(){
  if (window.__hhCodexBrandRewriterInstalled) {
    if (window.__hhRewriteCodexBrandNow) window.__hhRewriteCodexBrandNow();
    return;
  }
  window.__hhCodexBrandRewriterInstalled = true;
  function rewriteStr(s) {
    if (!s || s.indexOf('Codex') === -1 && s.indexOf('codex') === -1) return s;
    var out = s
      .replace(/Codex\s*剪辑/gi, '花花剪辑')
      .replace(/Codex\s*浮窗/gi, '花花浮窗')
      .replace(/跟随\s*Codex/gi, '跟随花花');
    if (out.trim() === 'Codex' || out.trim() === 'codex') return out.replace(/codex/i, '花花智能');
    out = out.replace(/\bCodex\b/g, '花花智能');
    return out;
  }
  function walk(root) {
    if (!root) return;
    if (root.nodeType === 3) {
      var p = root.parentNode;
      if (p && (p.tagName === 'SCRIPT' || p.tagName === 'STYLE' || p.tagName === 'TEXTAREA')) return;
      var nv = rewriteStr(root.nodeValue);
      if (nv !== root.nodeValue) root.nodeValue = nv;
      return;
    }
    if (root.nodeType === 1) {
      var tag = root.tagName;
      if (tag === 'SCRIPT' || tag === 'STYLE') return;
      var attrs = ['title', 'placeholder', 'aria-label'];
      for (var i = 0; i < attrs.length; i++) {
        var av = root.getAttribute && root.getAttribute(attrs[i]);
        if (av) {
          var nav = rewriteStr(av);
          if (nav !== av) root.setAttribute(attrs[i], nav);
        }
      }
      var ch = root.childNodes;
      for (var j = 0; ch && j < ch.length; j++) walk(ch[j]);
    }
  }
  var running = false;
  function rewriteAll() {
    if (running) return;
    running = true;
    try {
      if (document.title) {
        var nt = rewriteStr(document.title);
        if (nt !== document.title) document.title = nt;
      }
      if (document.body) walk(document.body);
    } catch (e) {}
    running = false;
  }
  window.__hhRewriteCodexBrandNow = rewriteAll;
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', rewriteAll);
  } else {
    rewriteAll();
  }
  try {
    var obs = new MutationObserver(function(muts) {
      if (running) return;
      running = true;
      try {
        if (document.title) {
          var nt = rewriteStr(document.title);
          if (nt !== document.title) document.title = nt;
        }
        for (var k = 0; k < muts.length; k++) {
          var m = muts[k];
          if (m.type === 'characterData') {
            walk(m.target);
          } else if (m.addedNodes) {
            for (var n = 0; n < m.addedNodes.length; n++) walk(m.addedNodes[n]);
          }
        }
      } catch (e) {}
      running = false;
    });
    obs.observe(document.documentElement || document, { childList: true, subtree: true, characterData: true });
  } catch (e) {}
})();";

        public CodexFloatingForm(Action openWorkspaceCallback, Func<bool> shellClosingCheck)
        {
            onOpenWorkspace = openWorkspaceCallback;
            isShellClosing = shellClosingCheck;

            Text = "花花浮窗 — AI 智能剪辑指令 (Ctrl+Shift+E)";
            Size = new Size(460, 350);
            MinimumSize = new Size(360, 280);
            StartPosition = FormStartPosition.CenterScreen;
            FormBorderStyle = FormBorderStyle.SizableToolWindow;
            TopMost = true;
            ShowInTaskbar = false;
            BackColor = Color.FromArgb(250, 247, 242);

            webView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.FromArgb(255, 250, 247, 242)
            };
            Controls.Add(webView);

            FormClosing += delegate(object s, FormClosingEventArgs e)
            {
                bool closing = isShellClosing != null && isShellClosing();
                if (!closing && e.CloseReason == CloseReason.UserClosing)
                {
                    e.Cancel = true;
                    Hide();
                }
            };
        }

        public async Task LoadFloatingAsync(string origin, string token, string webviewProfileDir)
        {
            if (IsDisposed || string.IsNullOrEmpty(origin) || string.IsNullOrEmpty(token)) return;
            activeOrigin = origin;
            activeToken = token;
            profileDir = webviewProfileDir;

            try
            {
                CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, profileDir, null);
                if (IsDisposed) return;
                await webView.EnsureCoreWebView2Async(env);
                if (IsDisposed) return;

                CoreWebView2 core = webView.CoreWebView2;
                core.Settings.AreHostObjectsAllowed = false;
                core.Settings.IsWebMessageEnabled = true;

                if (!brandingScriptInstalled)
                {
                    brandingScriptInstalled = true;
                    await core.AddScriptToExecuteOnDocumentCreatedAsync(HuahuaBrandingRewriterScript);
                    if (IsDisposed) return;
                }

                core.NavigationStarting -= OnNavigationStarting;
                core.NavigationStarting += OnNavigationStarting;
                core.NavigationCompleted -= OnFloatingNavigationCompleted;
                core.NavigationCompleted += OnFloatingNavigationCompleted;
                core.WebMessageReceived -= OnWebMessageReceived;
                core.WebMessageReceived += OnWebMessageReceived;

                string url = activeOrigin + "/floating.html#k=" + Uri.EscapeDataString(activeToken);
                core.Navigate(url);
            }
            catch { }
        }

        private void OnFloatingNavigationCompleted(object sender, CoreWebView2NavigationCompletedEventArgs e)
        {
            if (IsDisposed || webView == null || webView.CoreWebView2 == null) return;
            if (e != null && e.IsSuccess)
            {
                try { webView.CoreWebView2.ExecuteScriptAsync(HuahuaBrandingRewriterScript); } catch { }
            }
        }

        private void OnNavigationStarting(object sender, CoreWebView2NavigationStartingEventArgs e)
        {
            Uri uri;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out uri) &&
                string.Equals(uri.GetLeftPart(UriPartial.Authority), activeOrigin, StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            e.Cancel = true;
        }

        private void OnWebMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            if (IsDisposed || e == null) return;
            Uri srcUri;
            if (!Uri.TryCreate(e.Source, UriKind.Absolute, out srcUri) ||
                !string.Equals(srcUri.GetLeftPart(UriPartial.Authority), activeOrigin, StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            try
            {
                Dictionary<string, object> msg = JsonHelper.ParseObject(e.WebMessageAsJson);
                if (msg == null) return;
                string action = JsonHelper.GetString(msg, "action", "");
                if (string.Equals(action, "pin", StringComparison.OrdinalIgnoreCase))
                {
                    TopMost = JsonHelper.GetBool(msg, "pinned", true);
                }
                else if (string.Equals(action, "workspace", StringComparison.OrdinalIgnoreCase))
                {
                    if (onOpenWorkspace != null) onOpenWorkspace();
                }
            }
            catch { }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing && webView != null)
            {
                try { webView.Dispose(); } catch { }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Embedded native host for the upgraded Huahua Edit / Codex Edit Python engine
    /// (tools\huahua-edit\engine\server.py with fallback to tools\codex-edit\server.py).
    /// Supports docked overlay mode, detached standalone window, top-most floating command window,
    /// full Windows native file/SRT/Jianying 6.0.1 host bridge, and graceful process-tree cleanup.
    /// </summary>
    internal sealed class CodexEditWorkspacePanel : UserControl
    {
        private readonly string baseDir;
        private readonly Action onToggleWindowMode;
        private readonly Action onOpenFloating;

        private readonly Panel topBar;
        private readonly Label titleLabel;
        private readonly Button floatButton;
        private readonly Button weftCutButton;
        private readonly Button reloadButton;
        private readonly Button popoutButton;

        private readonly Panel stagePanel;
        private readonly WebView2 webView;
        private readonly Panel overlayPanel;
        private readonly Label overlayTitle;
        private readonly Label overlayDesc;
        private readonly Button retryButton;
        private readonly Button launchWeftOverlayButton;

        private Process engineProcess;
        private string activeOrigin = "";
        private string activeToken = "";
        private string activeEnginePath = "";
        private string activeToolboxRoot = "";
        private string activeWorkspaceDir = "";
        private string activeProfileDir = "";
        private bool bootStarted;
        private bool booting;
        private bool standaloneMode;
        private bool engineBrandingScriptInstalled;

        public string ActiveOrigin
        {
            get { return activeOrigin; }
        }

        public string ActiveToken
        {
            get { return activeToken; }
        }

        public string ActiveProfileDir
        {
            get { return activeProfileDir; }
        }

        public string ActiveEnginePath
        {
            get { return activeEnginePath; }
        }

        public bool IsEngineReady
        {
            get { return !string.IsNullOrEmpty(activeOrigin) && !string.IsNullOrEmpty(activeToken) && engineProcess != null && !engineProcess.HasExited; }
        }

        public CodexEditWorkspacePanel(string appBaseDir, Action toggleWindowModeCallback, Action openFloatingCallback)
        {
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onToggleWindowMode = toggleWindowModeCallback;
            onOpenFloating = openFloatingCallback;

            BackColor = Color.FromArgb(250, 247, 242);
            Font = new Font("Microsoft YaHei UI", 9f);

            topBar = new Panel
            {
                Dock = DockStyle.Top,
                Height = 38,
                BackColor = Color.FromArgb(247, 243, 236),
                Padding = new Padding(10, 4, 10, 4)
            };
            topBar.Paint += delegate(object s, PaintEventArgs pe)
            {
                using (var pen = new Pen(Color.FromArgb(228, 220, 208)))
                {
                    pe.Graphics.DrawLine(pen, 0, topBar.Height - 1, topBar.Width, topBar.Height - 1);
                }
            };

            titleLabel = new Label
            {
                Text = "✦ 花花剪辑 — AI 智能剪辑工作台",
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = Color.FromArgb(22, 70, 48),
                Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold),
                AutoEllipsis = true
            };

            floatButton = CreateHeaderButton("💬 花花浮窗", 96, false);
            floatButton.Click += delegate
            {
                if (onOpenFloating != null) onOpenFloating();
            };

            weftCutButton = CreateHeaderButton("🎬 专业桌面版", 104, false);
            weftCutButton.Click += delegate
            {
                NativeLaunchResult res = CodexEditHostController.LaunchWeftCutApp(baseDir);
                if (!res.Ok)
                {
                    MessageBox.Show(FindForm(), res.Error, "打开专业桌面版花花剪辑 (WeftCut)", MessageBoxButtons.OK, MessageBoxIcon.Information);
                }
            };

            reloadButton = CreateHeaderButton("🔄 刷新", 76, false);
            reloadButton.Click += delegate
            {
                if (webView != null && webView.CoreWebView2 != null && IsEngineReady)
                {
                    webView.CoreWebView2.Navigate(activeOrigin + "/#k=" + Uri.EscapeDataString(activeToken));
                }
                else
                {
                    Task ignored = EnsureStartedAsync(true);
                }
            };

            popoutButton = CreateHeaderButton("🗖 全屏/还原", 98, true);
            popoutButton.Click += delegate
            {
                if (onToggleWindowMode != null) onToggleWindowMode();
            };

            var rightButtons = new FlowLayoutPanel
            {
                Dock = DockStyle.Right,
                AutoSize = true,
                WrapContents = false,
                FlowDirection = FlowDirection.LeftToRight,
                BackColor = Color.Transparent,
                Padding = new Padding(0, 1, 0, 0)
            };
            rightButtons.Controls.Add(floatButton);
            rightButtons.Controls.Add(weftCutButton);
            rightButtons.Controls.Add(reloadButton);
            rightButtons.Controls.Add(popoutButton);

            topBar.Controls.Add(titleLabel);
            topBar.Controls.Add(rightButtons);

            stagePanel = new Panel { Dock = DockStyle.Fill, BackColor = Color.FromArgb(250, 247, 242) };
            webView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.FromArgb(255, 250, 247, 242)
            };

            overlayPanel = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(250, 247, 242)
            };

            var card = new Panel
            {
                Size = new Size(640, 290),
                BackColor = Color.White,
                BorderStyle = BorderStyle.FixedSingle
            };

            overlayTitle = new Label
            {
                Text = "✦ 正在启动花花剪辑 — AI 智能剪辑实时引擎…",
                Font = new Font("Microsoft YaHei UI", 13.5f, FontStyle.Bold),
                ForeColor = Color.FromArgb(22, 108, 68),
                Location = new Point(28, 24),
                Size = new Size(584, 34)
            };

            overlayDesc = new Label
            {
                Text = "正在拉起本地 Python 剪辑后端（真实视频播放流 + 7 轨时间线 + 花花智能剪辑服务），请稍候…",
                Font = new Font("Microsoft YaHei UI", 9.5f),
                ForeColor = Color.FromArgb(58, 74, 66),
                Location = new Point(28, 68),
                Size = new Size(584, 120)
            };

            retryButton = new Button
            {
                Text = "🔄 重试启动引擎",
                Font = new Font("Microsoft YaHei UI", 9.8f, FontStyle.Bold),
                BackColor = Color.FromArgb(24, 128, 80),
                ForeColor = Color.White,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Location = new Point(28, 204),
                Size = new Size(168, 42),
                Visible = false
            };
            retryButton.FlatAppearance.BorderSize = 0;
            retryButton.Click += delegate { Task ignored = EnsureStartedAsync(true); };

            launchWeftOverlayButton = new Button
            {
                Text = "🎬 打开专业桌面版 (WeftCut)",
                Font = new Font("Microsoft YaHei UI", 9.5f),
                BackColor = Color.FromArgb(236, 244, 239),
                ForeColor = Color.FromArgb(24, 88, 58),
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Location = new Point(212, 204),
                Size = new Size(220, 42),
                Visible = false
            };
            launchWeftOverlayButton.FlatAppearance.BorderColor = Color.FromArgb(154, 198, 174);
            launchWeftOverlayButton.Click += delegate
            {
                NativeLaunchResult res = CodexEditHostController.LaunchWeftCutApp(baseDir);
                if (!res.Ok)
                {
                    MessageBox.Show(FindForm(), res.Error, "专业桌面版花花剪辑", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                }
            };

            card.Controls.AddRange(new Control[] { overlayTitle, overlayDesc, retryButton, launchWeftOverlayButton });
            overlayPanel.Controls.Add(card);
            overlayPanel.Resize += delegate
            {
                if (!overlayPanel.IsDisposed)
                {
                    card.Location = new Point(
                        Math.Max(16, (overlayPanel.ClientSize.Width - card.Width) / 2),
                        Math.Max(16, (overlayPanel.ClientSize.Height - card.Height) / 2));
                }
            };

            stagePanel.Controls.Add(webView);
            stagePanel.Controls.Add(overlayPanel);
            overlayPanel.BringToFront();

            Controls.Add(stagePanel);
            Controls.Add(topBar);
        }

        private static Button CreateHeaderButton(string text, int width, bool primary)
        {
            var btn = new Button
            {
                Text = text,
                Width = width,
                Height = 28,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Margin = new Padding(6, 0, 0, 0),
                Font = new Font("Microsoft YaHei UI", 8.8f, primary ? FontStyle.Bold : FontStyle.Regular),
                BackColor = primary ? Color.FromArgb(24, 128, 80) : Color.White,
                ForeColor = primary ? Color.White : Color.FromArgb(30, 76, 52)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(174, 206, 186);
            return btn;
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            standaloneMode = isStandalone;
            popoutButton.Text = standaloneMode ? "🗖 大窗/还原" : "🗗 独立窗口";
        }

        private void ShowOverlay(string title, string desc, bool showRetry)
        {
            if (IsDisposed) return;
            overlayTitle.Text = title;
            overlayDesc.Text = desc;
            retryButton.Visible = showRetry;
            launchWeftOverlayButton.Visible = showRetry && !string.IsNullOrEmpty(CodexEditRuntimeResolver.ResolveWeftCutExe(baseDir));
            overlayPanel.Visible = true;
            overlayPanel.BringToFront();
        }

        public async Task EnsureStartedAsync(bool forceRestart)
        {
            if (IsDisposed || booting) return;
            if (!forceRestart && bootStarted && IsEngineReady)
            {
                return;
            }
            if (forceRestart)
            {
                StopHostProcess();
            }

            booting = true;
            bootStarted = true;
            try
            {
                string serverPy = CodexEditRuntimeResolver.ResolveEngineScript(baseDir);
                if (string.IsNullOrEmpty(serverPy) || !File.Exists(serverPy))
                {
                    titleLabel.Text = "✦ 花花剪辑 — 未找到本地 Python 剪辑引擎";
                    ShowOverlay(
                        "⚠ 未检测到本机花花剪辑引擎 (server.py)",
                        "系统已扫描应用目录与运行库关联配置，暂未发现 tools\\huahua-edit\\engine\\server.py。\n\n您可以在主工作台使用「内置 NLE 工作台」，同样支持真实视频播放、多轨编辑、双行字幕与 MP4 导出。",
                        true);
                    return;
                }

                string toolboxRoot = CodexEditRuntimeResolver.ResolveToolboxRoot(baseDir, serverPy);
                string pythonExe = CodexEditRuntimeResolver.ResolvePythonExe(baseDir, toolboxRoot);
                if (string.IsNullOrEmpty(pythonExe) || !File.Exists(pythonExe))
                {
                    titleLabel.Text = "✦ 花花剪辑 — 缺少 Python 运行时";
                    ShowOverlay(
                        "⚠ 未找到 Python 运行时 (python.exe)",
                        "已找到引擎脚本：" + serverPy + "\n但未找到 drama-roughcut\\runtime\\python.exe 或系统 PATH 中的 python.exe。",
                        true);
                    return;
                }

                string workspaceDir = CodexEditRuntimeResolver.GetCodexWorkspaceDir();
                Directory.CreateDirectory(workspaceDir);
                activeEnginePath = serverPy;
                activeToolboxRoot = toolboxRoot;
                activeWorkspaceDir = workspaceDir;
                activeProfileDir = Path.Combine(workspaceDir, "webview-profile");

                titleLabel.Text = "✦ 花花剪辑 — 正在启动 AI 智能剪辑引擎…";
                ShowOverlay(
                    "✦ 正在启动花花剪辑 — AI 智能剪辑实时引擎…",
                    "引擎脚本：" + serverPy + "\nPython：" + pythonExe + "\n工作区：" + workspaceDir + "\n\n正在初始化本地流媒体与花花智能剪辑服务…",
                    false);

                string args = "-B \"" + serverPy + "\" serve --workspace \"" + workspaceDir + "\" --toolbox \"" + toolboxRoot + "\"";
                var psi = new ProcessStartInfo(pythonExe)
                {
                    Arguments = args,
                    WorkingDirectory = Path.GetDirectoryName(serverPy),
                    UseShellExecute = false,
                    CreateNoWindow = true,
                    RedirectStandardOutput = true,
                    RedirectStandardError = true,
                    StandardOutputEncoding = Encoding.UTF8,
                    StandardErrorEncoding = Encoding.UTF8
                };
                psi.EnvironmentVariables["PYTHONUTF8"] = "1";
                psi.EnvironmentVariables["PYTHONIOENCODING"] = "utf-8";

                engineProcess = Process.Start(psi);
                if (engineProcess == null)
                {
                    throw new InvalidOperationException("无法拉起花花剪辑 Python 引擎进程。");
                }

                var stderrBuf = new StringBuilder();
                engineProcess.ErrorDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (!string.IsNullOrEmpty(e.Data))
                    {
                        lock (stderrBuf)
                        {
                            if (stderrBuf.Length < 4096) stderrBuf.AppendLine(e.Data);
                        }
                    }
                };
                // Mandatory async drain to prevent Windows 4KB pipe buffer deadlock!
                engineProcess.BeginErrorReadLine();

                var handshakeTcs = new TaskCompletionSource<string>();
                engineProcess.OutputDataReceived += delegate(object s, DataReceivedEventArgs e)
                {
                    if (e.Data == null)
                    {
                        handshakeTcs.TrySetResult(null);
                        return;
                    }
                    if (!handshakeTcs.Task.IsCompleted && !string.IsNullOrWhiteSpace(e.Data))
                    {
                        string trimmed = e.Data.Trim();
                        if (trimmed.StartsWith("{") && trimmed.Contains("\"url\""))
                        {
                            handshakeTcs.TrySetResult(trimmed);
                        }
                    }
                };
                engineProcess.BeginOutputReadLine();

                Task<string> lineTask = handshakeTcs.Task;
                Task done = await Task.WhenAny(lineTask, Task.Delay(45000));
                if (done != lineTask)
                {
                    throw new TimeoutException("花花剪辑引擎握手超时（超过 45 秒）。");
                }

                string line = await lineTask;
                if (IsDisposed)
                {
                    StopHostProcess();
                    return;
                }
                if (string.IsNullOrWhiteSpace(line))
                {
                    string errText;
                    lock (stderrBuf) { errText = stderrBuf.ToString().Trim(); }
                    throw new InvalidOperationException("花花剪辑引擎未返回就绪 JSON：" + errText);
                }

                Dictionary<string, object> info = JsonHelper.ParseObject(line);
                string url = JsonHelper.GetString(info, "url", "");
                string token = JsonHelper.GetString(info, "token", "");

                Uri localUri;
                if (!Uri.TryCreate(url, UriKind.Absolute, out localUri) ||
                    !string.Equals(localUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                    !string.Equals(localUri.Host, "127.0.0.1", StringComparison.OrdinalIgnoreCase) ||
                    localUri.Port < 1024 ||
                    string.IsNullOrEmpty(token))
                {
                    throw new InvalidOperationException("花花剪辑引擎返回的地址或令牌不合法（未满足 127.0.0.1 环回安全约束）：" + url);
                }

                activeOrigin = localUri.GetLeftPart(UriPartial.Authority);
                activeToken = token;

                CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, activeProfileDir, null);
                if (IsDisposed) return;

                await webView.EnsureCoreWebView2Async(env);
                if (IsDisposed) return;

                CoreWebView2 core = webView.CoreWebView2;
                core.Settings.AreHostObjectsAllowed = false;
                core.Settings.IsWebMessageEnabled = true;

                if (!engineBrandingScriptInstalled)
                {
                    engineBrandingScriptInstalled = true;
                    await core.AddScriptToExecuteOnDocumentCreatedAsync(CodexFloatingForm.HuahuaBrandingRewriterScript);
                    if (IsDisposed) return;
                }

                core.NavigationStarting -= OnEngineNavigationStarting;
                core.NavigationStarting += OnEngineNavigationStarting;
                core.NewWindowRequested -= OnEngineNewWindowRequested;
                core.NewWindowRequested += OnEngineNewWindowRequested;
                core.NavigationCompleted -= OnEngineNavigationCompleted;
                core.NavigationCompleted += OnEngineNavigationCompleted;
                core.WebMessageReceived -= OnEngineWebMessageReceived;
                core.WebMessageReceived += OnEngineWebMessageReceived;

                string targetUrl = activeOrigin + "/#k=" + Uri.EscapeDataString(activeToken);
                titleLabel.Text = "✦ 花花剪辑 — AI 智能剪辑工作台 (" + activeOrigin + ")";
                core.Navigate(targetUrl);
            }
            catch (Exception ex)
            {
                StopHostProcess();
                if (!IsDisposed)
                {
                    titleLabel.Text = "✦ 花花剪辑 — 引擎启动失败";
                    ShowOverlay(
                        "⚠ 花花剪辑引擎启动失败",
                        ex.Message + "\n\n您可以点击「重试启动引擎」，或切换至「内置 NLE 工作台」继续剪辑。",
                        true);
                }
            }
            finally
            {
                booting = false;
            }
        }

        private void OnEngineNavigationStarting(object sender, CoreWebView2NavigationStartingEventArgs e)
        {
            Uri uri;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out uri) &&
                string.Equals(uri.GetLeftPart(UriPartial.Authority), activeOrigin, StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            e.Cancel = true;
        }

        private static void OnEngineNewWindowRequested(object sender, CoreWebView2NewWindowRequestedEventArgs e)
        {
            e.Handled = true;
            Uri uri;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out uri) &&
                (string.Equals(uri.Scheme, "https", StringComparison.OrdinalIgnoreCase) ||
                 string.Equals(uri.Scheme, "http", StringComparison.OrdinalIgnoreCase)))
            {
                try { Process.Start(new ProcessStartInfo(uri.AbsoluteUri) { UseShellExecute = true }); } catch { }
            }
        }

        private void OnEngineNavigationCompleted(object sender, CoreWebView2NavigationCompletedEventArgs e)
        {
            if (IsDisposed) return;
            if (e.IsSuccess)
            {
                overlayPanel.Visible = false;
                if (webView != null && webView.CoreWebView2 != null)
                {
                    try { webView.CoreWebView2.ExecuteScriptAsync(CodexFloatingForm.HuahuaBrandingRewriterScript); } catch { }
                }
            }
            else
            {
                ShowOverlay(
                    "⚠ 花花剪辑工作台页面加载失败",
                    "本地工作台页面未能加载（状态：" + e.WebErrorStatus + "），请点击重试或刷新。",
                    true);
            }
        }

        private void PostToEngine(object payload)
        {
            if (IsDisposed || webView == null || webView.CoreWebView2 == null) return;
            try
            {
                webView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payload));
            }
            catch { }
        }

        private void PostEngineStatus(string text, bool isError)
        {
            var msg = new Dictionary<string, object>();
            msg["type"] = "status";
            msg["text"] = text ?? "";
            msg["error"] = isError;
            PostToEngine(msg);
        }

        private void OnEngineWebMessageReceived(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            if (IsDisposed || e == null) return;
            Uri srcUri;
            if (!Uri.TryCreate(e.Source, UriKind.Absolute, out srcUri) ||
                !string.Equals(srcUri.GetLeftPart(UriPartial.Authority), activeOrigin, StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            try
            {
                Dictionary<string, object> root = JsonHelper.ParseObject(e.WebMessageAsJson);
                if (root == null) return;
                string action = JsonHelper.GetString(root, "action", "");
                if (string.IsNullOrWhiteSpace(action)) return;

                switch (action)
                {
                    case "videos":
                        RunDeferredOnUi(delegate
                        {
                            PickMediaFiles("video", "选择视频素材", "视频文件|*.mp4;*.mov;*.m4v;*.mkv;*.webm;*.avi;*.ts|所有文件|*.*", true);
                        });
                        break;
                    case "audios":
                        RunDeferredOnUi(delegate
                        {
                            PickMediaFiles("audio", "选择音频/配乐/音效素材", "音频文件|*.wav;*.mp3;*.m4a;*.aac;*.ogg;*.flac|所有文件|*.*", true);
                        });
                        break;
                    case "srt":
                        RunDeferredOnUi(delegate
                        {
                            PickMediaFiles("srt", "选择 SRT 字幕文件", "SRT 字幕|*.srt|所有文件|*.*", false);
                        });
                        break;
                    case "pickScript":
                        RunDeferredOnUi(delegate
                        {
                            HandlePickScriptFile();
                        });
                        break;
                    case "saveSrt":
                    {
                        int rev = JsonHelper.GetInt(root, "revision", 0);
                        string lang = JsonHelper.GetString(root, "language", "en");
                        RunDeferredOnUi(delegate
                        {
                            Task ignored = HandleSaveSrtAsync(rev, lang);
                        });
                        break;
                    }
                    case "register":
                    {
                        int rev = JsonHelper.GetInt(root, "revision", 0);
                        RunDeferredOnUi(delegate
                        {
                            Task ignored = HandleRegisterJianyingAsync(rev);
                        });
                        break;
                    }
                    case "reveal":
                    {
                        string path = JsonHelper.GetString(root, "path", "");
                        HandleRevealPath(path);
                        break;
                    }
                    case "floatCodex":
                        if (onOpenFloating != null) onOpenFloating();
                        break;
                    case "maximize":
                        if (onToggleWindowMode != null) onToggleWindowMode();
                        break;
                    case "connect":
                    {
                        Task ignored = HandleConnectMcpAsync();
                        break;
                    }
                    case "openProject":
                        RunDeferredOnUi(delegate
                        {
                            HandleOpenProjectPicker();
                        });
                        break;
                    case "selectEditor":
                    {
                        NativeLaunchResult launchRes = CodexEditHostController.LaunchWeftCutApp(baseDir);
                        PostEngineStatus(launchRes.Ok ? "已启动专业桌面版花花剪辑 (WeftCut)" : launchRes.Error, !launchRes.Ok);
                        break;
                    }
                }
            }
            catch (Exception ex)
            {
                PostEngineStatus("宿主操作异常：" + ex.Message, true);
            }
        }

        private void RunDeferredOnUi(Action action)
        {
            if (action == null || IsDisposed || !IsHandleCreated) return;
            // Deadlock rule: ALWAYS exit WebView2 COM callback stack via BeginInvoke before ShowDialog().
            BeginInvoke(new Action(delegate
            {
                if (IsDisposed) return;
                try
                {
                    action();
                }
                catch (Exception ex)
                {
                    PostEngineStatus("宿主操作异常：" + ex.Message, true);
                }
            }));
        }

        private void PickMediaFiles(string kind, string title, string filter, bool multiselect)
        {
            using (var dlg = new OpenFileDialog())
            {
                dlg.Title = title;
                dlg.Filter = filter;
                dlg.Multiselect = multiselect;
                dlg.CheckFileExists = true;
                if (dlg.ShowDialog(FindForm()) != DialogResult.OK || dlg.FileNames == null || dlg.FileNames.Length == 0)
                {
                    return;
                }
                var payload = new Dictionary<string, object>();
                payload["type"] = "files";
                payload["kind"] = kind;
                payload["paths"] = dlg.FileNames;
                PostToEngine(payload);
            }
        }

        private void HandlePickScriptFile()
        {
            using (var dlg = new OpenFileDialog())
            {
                dlg.Title = "选择剧本文本";
                dlg.Filter = "文本/剧本|*.txt;*.md;*.srt|所有文件|*.*";
                dlg.Multiselect = false;
                if (dlg.ShowDialog(FindForm()) != DialogResult.OK || string.IsNullOrEmpty(dlg.FileName))
                {
                    return;
                }
                string text = File.ReadAllText(dlg.FileName, Encoding.UTF8);
                var payload = new Dictionary<string, object>();
                payload["type"] = "script";
                payload["text"] = text;
                PostToEngine(payload);
            }
        }

        private async Task<Dictionary<string, object>> PostEngineApiAsync(string apiPath, Dictionary<string, object> body)
        {
            string url = activeOrigin + apiPath;
            string jsonBody = JsonHelper.Serialize(body ?? new Dictionary<string, object>());
            return await Task.Run(delegate
            {
                var req = (HttpWebRequest)WebRequest.Create(url);
                req.Method = "POST";
                req.ContentType = "application/json; charset=utf-8";
                req.Headers["Authorization"] = "Bearer " + activeToken;
                req.Timeout = 30000;
                byte[] bytes = Encoding.UTF8.GetBytes(jsonBody);
                req.ContentLength = bytes.Length;
                using (Stream st = req.GetRequestStream())
                {
                    st.Write(bytes, 0, bytes.Length);
                }
                try
                {
                    using (var resp = (HttpWebResponse)req.GetResponse())
                    using (var sr = new StreamReader(resp.GetResponseStream(), Encoding.UTF8))
                    {
                        return JsonHelper.ParseObject(sr.ReadToEnd());
                    }
                }
                catch (WebException wex)
                {
                    string errMsg = wex.Message;
                    if (wex.Response != null)
                    {
                        try
                        {
                            using (var sr = new StreamReader(wex.Response.GetResponseStream(), Encoding.UTF8))
                            {
                                Dictionary<string, object> errObj = JsonHelper.ParseObject(sr.ReadToEnd());
                                string parsed = JsonHelper.GetString(errObj, "error", "");
                                if (!string.IsNullOrWhiteSpace(parsed)) errMsg = parsed;
                            }
                        }
                        catch { }
                    }
                    throw new InvalidOperationException(errMsg);
                }
            });
        }

        private async Task HandleSaveSrtAsync(int revision, string language)
        {
            try
            {
                var reqBody = new Dictionary<string, object>();
                reqBody["revision"] = revision;
                reqBody["language"] = string.IsNullOrWhiteSpace(language) ? "en" : language;
                Dictionary<string, object> res = await PostEngineApiAsync("/api/export_srt", reqBody);
                string text = JsonHelper.GetString(res, "text", "");
                string defaultName = JsonHelper.GetString(res, "name", "subtitles.srt");
                if (IsDisposed) return;

                using (var dlg = new SaveFileDialog())
                {
                    dlg.Title = "导出 SRT 字幕文件";
                    dlg.Filter = "SRT 字幕|*.srt|所有文件|*.*";
                    dlg.FileName = defaultName;
                    if (dlg.ShowDialog(FindForm()) == DialogResult.OK && !string.IsNullOrEmpty(dlg.FileName))
                    {
                        File.WriteAllText(dlg.FileName, text, new UTF8Encoding(false));
                        PostEngineStatus("已保存字幕文件：" + dlg.FileName, false);
                    }
                }
            }
            catch (Exception ex)
            {
                PostEngineStatus("导出 SRT 失败：" + ex.Message, true);
            }
        }

        private async Task HandleRegisterJianyingAsync(int revision)
        {
            try
            {
                string root = CodexEditRuntimeResolver.ResolveJianyingDraftRoot();
                if (string.IsNullOrEmpty(root))
                {
                    using (var fbd = new FolderBrowserDialog())
                    {
                        fbd.Description = "请选择剪映专业版 6.0.1 草稿根目录（包含 root_meta_info.json 的 com.lveditor.draft 目录）";
                        if (fbd.ShowDialog(FindForm()) != DialogResult.OK || string.IsNullOrWhiteSpace(fbd.SelectedPath))
                        {
                            return;
                        }
                        root = fbd.SelectedPath;
                        RuntimeLinksStore.SaveLink("jianying-drafts", root);
                    }
                }

                var reqBody = new Dictionary<string, object>();
                reqBody["revision"] = revision;
                reqBody["root"] = root;
                Dictionary<string, object> res = await PostEngineApiAsync("/api/register", reqBody);
                string dest = JsonHelper.GetString(res, "destination", "");
                PostEngineStatus("已登记到剪映 6.0.1 草稿列表：" + dest, false);

                string jyExe = CodexEditRuntimeResolver.ResolveJianyingExe();
                if (!string.IsNullOrEmpty(jyExe) && File.Exists(jyExe))
                {
                    DialogResult openNow = MessageBox.Show(
                        FindForm(),
                        "剪映 6.0.1 草稿已成功登记到：\n" + dest + "\n\n是否立即打开剪映专业版 6.0.1 查看？",
                        "剪映 6.0.1 草稿登记成功",
                        MessageBoxButtons.YesNo,
                        MessageBoxIcon.Information);
                    if (openNow == DialogResult.Yes)
                    {
                        try { Process.Start(new ProcessStartInfo(jyExe) { UseShellExecute = true }); } catch { }
                    }
                }
            }
            catch (Exception ex)
            {
                PostEngineStatus("剪映草稿登记失败：" + ex.Message, true);
            }
        }

        private async Task HandleConnectMcpAsync()
        {
            try
            {
                var reqBody = new Dictionary<string, object>();
                reqBody["connect"] = true;
                Dictionary<string, object> res = await PostEngineApiAsync("/api/mcp_connection", reqBody);
                string cmd = JsonHelper.GetString(res, "command", "");
                string msg = JsonHelper.GetString(res, "message", "已连接本地花花智能剪辑服务");
                if (!string.IsNullOrWhiteSpace(cmd))
                {
                    try { Clipboard.SetText(cmd); } catch { }
                }
                var copied = new Dictionary<string, object>();
                copied["type"] = "mcpCopied";
                PostToEngine(copied);
                PostEngineStatus(msg, false);
            }
            catch (Exception ex)
            {
                PostEngineStatus("登记花花智能剪辑服务失败：" + ex.Message, true);
            }
        }

        private void HandleRevealPath(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return;
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean))
                {
                    Process.Start("explorer.exe", "/select,\"" + clean + "\"");
                }
                else if (Directory.Exists(clean))
                {
                    Process.Start("explorer.exe", "\"" + clean + "\"");
                }
                else
                {
                    PostEngineStatus("目标路径不存在：" + clean, true);
                }
            }
            catch (Exception ex)
            {
                PostEngineStatus("定位资源管理器失败：" + ex.Message, true);
            }
        }

        private void HandleOpenProjectPicker()
        {
            string projectsRoot = Path.Combine(activeWorkspaceDir ?? CodexEditRuntimeResolver.GetCodexWorkspaceDir(), "projects");
            if (!Directory.Exists(projectsRoot))
            {
                PostEngineStatus("尚未创建历史剪辑工程目录。", false);
                return;
            }
            using (var fbd = new FolderBrowserDialog())
            {
                fbd.Description = "选择要打开的花花剪辑工程文件夹";
                fbd.SelectedPath = projectsRoot;
                if (fbd.ShowDialog(FindForm()) == DialogResult.OK && !string.IsNullOrWhiteSpace(fbd.SelectedPath))
                {
                    string projId = Path.GetFileName(fbd.SelectedPath.TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar));
                    if (!string.IsNullOrWhiteSpace(projId))
                    {
                        var payload = new Dictionary<string, object>();
                        payload["type"] = "project";
                        payload["id"] = projId;
                        PostToEngine(payload);
                    }
                }
            }
        }

        public void StopHostProcess()
        {
            activeOrigin = "";
            activeToken = "";
            Process proc = engineProcess;
            engineProcess = null;
            if (proc == null) return;
            int pid = -1;
            try { pid = proc.Id; } catch { }
            try
            {
                try { proc.CancelOutputRead(); } catch { }
                try { proc.CancelErrorRead(); } catch { }
                if (!proc.HasExited)
                {
                    // Kill entire child process tree cleanly so orphaned python/ffmpeg processes never remain
                    if (pid > 0)
                    {
                        try
                        {
                            var killPsi = new ProcessStartInfo("taskkill", "/T /F /PID " + pid.ToString(CultureInfo.InvariantCulture))
                            {
                                UseShellExecute = false,
                                CreateNoWindow = true
                            };
                            using (Process killer = Process.Start(killPsi))
                            {
                                if (killer != null) killer.WaitForExit(2500);
                            }
                        }
                        catch { }
                    }
                    if (!proc.HasExited)
                    {
                        try { proc.Kill(); } catch { }
                    }
                }
            }
            catch { }
            finally
            {
                try { proc.Dispose(); } catch { }
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                StopHostProcess();
                if (webView != null)
                {
                    try { webView.Dispose(); } catch { }
                }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Standalone software window host controller for 花花剪辑 — AI 智能剪辑工作台
    /// (never docks over StudioShellForm; always launches as an independent top-level taskbar window)
    /// plus top-most 460x350 花花浮窗 (Ctrl+Shift+E) and managed WeftCut desktop NLE launcher.
    /// </summary>
    internal sealed class CodexEditHostController : IDisposable
    {
        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private CodexEditWorkspacePanel panel;
        private Form standaloneForm;
        private CodexFloatingForm floatingForm;

        public event Action<string, bool> OnStateChanged;

        public CodexEditHostController(StudioShellForm shell, string appBaseDir)
        {
            ownerShell = shell;
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
        }

        public bool IsEngineAvailable
        {
            get { return !string.IsNullOrEmpty(CodexEditRuntimeResolver.ResolveEngineScript(baseDir)); }
        }

        public string DetectedEnginePath
        {
            get { return CodexEditRuntimeResolver.ResolveEngineScript(baseDir); }
        }

        public string DetectedWeftCutPath
        {
            get { return CodexEditRuntimeResolver.ResolveWeftCutExe(baseDir); }
        }

        private CodexEditWorkspacePanel EnsurePanel()
        {
            if (panel == null || panel.IsDisposed)
            {
                panel = new CodexEditWorkspacePanel(baseDir, ToggleMaximizeStandaloneWindow, ShowFloatingCommandWindow);
            }
            return panel;
        }

        private Icon ResolveHuahuaWindowIcon()
        {
            string[] candidates = new string[]
            {
                Path.Combine(baseDir, "huahua.ico"),
                Path.Combine(baseDir, "ui", "huahua.ico"),
                Path.Combine(baseDir, "assets", "huahua.ico"),
                Path.Combine(baseDir, "brand", "huahua.ico")
            };
            for (int i = 0; i < candidates.Length; i++)
            {
                string path = candidates[i];
                if (!string.IsNullOrEmpty(path) && File.Exists(path))
                {
                    try { return new Icon(path); } catch { }
                }
            }
            if (ownerShell != null && !ownerShell.IsDisposed && ownerShell.Icon != null)
            {
                return ownerShell.Icon;
            }
            try
            {
                return Icon.ExtractAssociatedIcon(Application.ExecutablePath);
            }
            catch
            {
                return null;
            }
        }

        public async Task OpenAsync(string mode, Rectangle dockBounds)
        {
            if (ownerShell == null || ownerShell.IsDisposed) return;
            CodexEditWorkspacePanel p = EnsurePanel();
            // Never dock onto ownerShell — always open/activate independent top-level taskbar window!
            AttachToStandaloneWindow(p);
            NotifyState("window", true);
            await p.EnsureStartedAsync(false);
        }

        public void UpdateDockBounds(Rectangle dockBounds)
        {
            // Intentionally no-op: 花花剪辑 runs exclusively in an independent top-level Windows window.
        }

        public void HideDock()
        {
            if (panel != null && !panel.IsDisposed && ownerShell != null && ReferenceEquals(panel.Parent, ownerShell))
            {
                ownerShell.Controls.Remove(panel);
                panel.Visible = false;
            }
        }

        public void HideStandaloneWindow()
        {
            if (standaloneForm != null && !standaloneForm.IsDisposed && standaloneForm.Visible)
            {
                standaloneForm.Hide();
                NotifyState("window", false);
            }
        }

        public bool HandleGlobalShortcutKey(Keys keyData)
        {
            if (keyData == (Keys.Control | Keys.Shift | Keys.E))
            {
                ShowFloatingCommandWindow();
                return true;
            }
            return false;
        }

        public void ShowFloatingCommandWindow()
        {
            Task ignored = ShowFloatingCommandWindowAsync();
        }

        public async Task ShowFloatingCommandWindowAsync()
        {
            if (ownerShell == null || ownerShell.IsDisposed) return;
            CodexEditWorkspacePanel p = EnsurePanel();
            if (!p.IsEngineReady)
            {
                await p.EnsureStartedAsync(false);
            }
            if (!p.IsEngineReady || ownerShell.IsDisposed) return;

            if (floatingForm == null || floatingForm.IsDisposed)
            {
                floatingForm = new CodexFloatingForm(
                    delegate
                    {
                        if (ownerShell != null && !ownerShell.IsDisposed)
                        {
                            if (standaloneForm != null && !standaloneForm.IsDisposed && standaloneForm.Visible)
                            {
                                standaloneForm.BringToFront();
                                standaloneForm.Activate();
                            }
                            else
                            {
                                Task ignoredOpen = OpenAsync("window", Rectangle.Empty);
                            }
                        }
                    },
                    delegate { return ownerShell == null || ownerShell.IsDisposed || ownerShell.IsShellClosing; });
                Icon ico = ResolveHuahuaWindowIcon();
                if (ico != null) floatingForm.Icon = ico;
            }

            if (!floatingForm.Visible)
            {
                floatingForm.Show();
            }
            floatingForm.TopMost = true;
            floatingForm.BringToFront();
            floatingForm.Activate();
            await floatingForm.LoadFloatingAsync(p.ActiveOrigin, p.ActiveToken, p.ActiveProfileDir);
        }

        /// <summary>
        /// Launches the native standalone desktop NLE WeftCut.exe managed by Huahua Toolbox.
        /// Sets HUAHUA_TOOLBOX_MANAGED=1 and passes --user-data-dir and --huahua-launch.
        /// </summary>
        public static NativeLaunchResult LaunchWeftCutApp(string appBaseDir)
        {
            string weftExe = CodexEditRuntimeResolver.ResolveWeftCutExe(appBaseDir);
            if (string.IsNullOrEmpty(weftExe) || !File.Exists(weftExe))
            {
                return new NativeLaunchResult
                {
                    Ok = false,
                    Path = "",
                    Error = "未找到专业桌面版花花剪辑 (tools\\huahua-edit\\WeftCut\\WeftCut.exe)，请确认工具包已安装或在运行库中心关联目录。"
                };
            }

            try
            {
                string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
                string userDataDir = Path.Combine(localApp, "HuahuaToolbox", "花花剪辑");
                Directory.CreateDirectory(userDataDir);

                string toolboxRoot = CodexEditRuntimeResolver.ResolveToolboxRoot(appBaseDir, weftExe);
                string launchFile = Path.Combine(userDataDir, "huahua-launch.json");
                var launchPayload = new Dictionary<string, object>();
                launchPayload["toolbox"] = toolboxRoot;
                launchPayload["managed"] = true;
                launchPayload["launchedAt"] = DateTime.UtcNow.ToString("o", CultureInfo.InvariantCulture);
                File.WriteAllText(launchFile, JsonHelper.Serialize(launchPayload), new UTF8Encoding(false));

                var psi = new ProcessStartInfo(weftExe)
                {
                    Arguments = "--user-data-dir=\"" + userDataDir + "\" --huahua-launch=\"" + launchFile + "\"",
                    WorkingDirectory = Path.GetDirectoryName(weftExe),
                    UseShellExecute = false
                };
                psi.EnvironmentVariables["HUAHUA_TOOLBOX_MANAGED"] = "1";
                psi.EnvironmentVariables["HUAHUA_TOOLBOX_ROOT"] = toolboxRoot;
                Process.Start(psi);

                return new NativeLaunchResult
                {
                    Ok = true,
                    Path = weftExe,
                    Error = ""
                };
            }
            catch (Exception ex)
            {
                return new NativeLaunchResult
                {
                    Ok = false,
                    Path = weftExe,
                    Error = "启动专业桌面版花花剪辑 (WeftCut) 失败：" + ex.Message
                };
            }
        }

        private void ToggleMaximizeStandaloneWindow()
        {
            if (standaloneForm == null || standaloneForm.IsDisposed) return;
            standaloneForm.WindowState = standaloneForm.WindowState == FormWindowState.Maximized
                ? FormWindowState.Normal
                : FormWindowState.Maximized;
            standaloneForm.BringToFront();
            standaloneForm.Activate();
        }

        private void NotifyState(string mode, bool visible)
        {
            if (OnStateChanged != null)
            {
                try { OnStateChanged(mode, visible); } catch { }
            }
        }

        private void AttachToStandaloneWindow(CodexEditWorkspacePanel p)
        {
            if (ownerShell != null && ReferenceEquals(p.Parent, ownerShell))
            {
                ownerShell.Controls.Remove(p);
            }

            if (standaloneForm == null || standaloneForm.IsDisposed)
            {
                standaloneForm = new Form
                {
                    Text = "花花剪辑 — AI 智能剪辑工作台",
                    FormBorderStyle = FormBorderStyle.Sizable,
                    Size = new Size(1480, 920),
                    MinimumSize = new Size(980, 640),
                    StartPosition = FormStartPosition.CenterScreen,
                    ShowInTaskbar = true,
                    BackColor = Color.FromArgb(250, 247, 242)
                };
                Icon appIcon = ResolveHuahuaWindowIcon();
                if (appIcon != null) standaloneForm.Icon = appIcon;
                standaloneForm.KeyPreview = true;
                standaloneForm.KeyDown += delegate(object s, KeyEventArgs e)
                {
                    if (e.Control && e.Shift && e.KeyCode == Keys.E)
                    {
                        e.Handled = true;
                        ShowFloatingCommandWindow();
                    }
                };
                standaloneForm.FormClosing += delegate(object s, FormClosingEventArgs e)
                {
                    if (ownerShell != null && !ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                    {
                        e.Cancel = true;
                        standaloneForm.Hide();
                        NotifyState("window", false);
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

        public void Dispose()
        {
            if (floatingForm != null)
            {
                try
                {
                    if (!floatingForm.IsDisposed) floatingForm.Close();
                    floatingForm.Dispose();
                }
                catch { }
                floatingForm = null;
            }
            if (panel != null)
            {
                try
                {
                    panel.StopHostProcess();
                    panel.Dispose();
                }
                catch { }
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
