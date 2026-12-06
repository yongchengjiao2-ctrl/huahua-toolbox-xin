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
    /// 1:1 C# 5.0 port of original SharedPathResolver.cs:
    /// Treats 192.168.110.221 and 192.168.110.220 as dual-active entrances to the same company SMB share,
    /// supporting group preference (Group 6/7 -> 220, others -> 221) and hot failover probing.
    /// </summary>
    internal static class NasDualActiveResolver
    {
        public const string PrimaryAddress = "192.168.110.221";
        public const string AlternateAddress = "192.168.110.220";
        public const string PrimaryHost = @"\\192.168.110.221\";
        public const string AlternateHost = @"\\192.168.110.220\";
        private const string ConfirmationSuffix = @"短剧项目\四组\工具发布\喵喵工具箱\update.ini";
        private const int ProbeTimeoutMs = 3000;

        private static readonly object SyncRoot = new object();
        private static string selectedAddress = "";
        private static string groupPreferredAddress = "";
        private static bool selectionLoaded;

        private static string SelectionFilePath
        {
            get
            {
                return Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolbox", "shared_endpoint.txt");
            }
        }

        public static void ConfigureGroup(string groupName)
        {
            string g = (groupName ?? "").Trim();
            string preferred = (g == "6" || g == "6组" || g == "六组" || g == "7" || g == "7组" || g == "七组")
                ? AlternateAddress
                : PrimaryAddress;
            lock (SyncRoot)
            {
                groupPreferredAddress = preferred;
                selectedAddress = preferred;
                selectionLoaded = true;
            }
        }

        public static string SelectedHostAddress
        {
            get { return EnsureSelection(""); }
        }

        public static string Redetect()
        {
            lock (SyncRoot)
            {
                selectedAddress = "";
                selectionLoaded = false;
                try { if (File.Exists(SelectionFilePath)) File.Delete(SelectionFilePath); } catch { }
            }
            return EnsureSelection(PrimaryHost + ConfirmationSuffix);
        }

        public static bool IsManagedShare(string path)
        {
            if (string.IsNullOrWhiteSpace(path)) return false;
            return path.StartsWith(PrimaryHost, StringComparison.OrdinalIgnoreCase)
                || path.StartsWith(AlternateHost, StringComparison.OrdinalIgnoreCase);
        }

        public static List<string> Candidates(string path)
        {
            var list = new List<string>();
            if (string.IsNullOrWhiteSpace(path)) return list;
            if (!IsManagedShare(path))
            {
                list.Add(path);
                return list;
            }
            string suffix = path.StartsWith(PrimaryHost, StringComparison.OrdinalIgnoreCase)
                ? path.Substring(PrimaryHost.Length)
                : path.Substring(AlternateHost.Length);
            string sel = EnsureSelection(path);
            string alt = string.Equals(sel, PrimaryAddress, StringComparison.OrdinalIgnoreCase)
                ? AlternateAddress
                : PrimaryAddress;
            list.Add(HostPrefix(sel) + suffix);
            list.Add(HostPrefix(alt) + suffix);
            return list;
        }

        public static string ResolveDirectory(string path)
        {
            return ResolveExisting(path, false);
        }

        public static string ResolveFile(string path)
        {
            return ResolveExisting(path, true);
        }

        private static string ResolveExisting(string path, bool isFile)
        {
            List<string> cands = Candidates(path);
            for (int i = 0; i < cands.Count; i++)
            {
                string cand = cands[i];
                if (!IsManagedShare(cand))
                {
                    try
                    {
                        if (isFile ? File.Exists(cand) : Directory.Exists(cand)) return cand;
                    }
                    catch { }
                    continue;
                }
                Task<bool> probe = Task.Run(delegate
                {
                    try { return isFile ? File.Exists(cand) : Directory.Exists(cand); }
                    catch { return false; }
                });
                try
                {
                    if (probe.Wait(ProbeTimeoutMs) && probe.Result)
                    {
                        RememberCandidate(cand);
                        return cand;
                    }
                }
                catch { }
            }
            return "";
        }

        private static string EnsureSelection(string requestedPath)
        {
            lock (SyncRoot)
            {
                if (selectionLoaded && IsValidAddress(selectedAddress)) return selectedAddress;
                selectionLoaded = true;
                if (IsValidAddress(groupPreferredAddress))
                {
                    selectedAddress = groupPreferredAddress;
                    return selectedAddress;
                }
                string saved = ReadPersistedSelection();
                if (IsValidAddress(saved))
                {
                    selectedAddress = saved;
                    return selectedAddress;
                }
                bool primaryOk = ProbeMarker(PrimaryHost);
                bool altOk = !primaryOk && ProbeMarker(AlternateHost);
                if (primaryOk) selectedAddress = PrimaryAddress;
                else if (altOk) selectedAddress = AlternateAddress;
                else selectedAddress = (requestedPath ?? "").StartsWith(AlternateHost, StringComparison.OrdinalIgnoreCase) ? AlternateAddress : PrimaryAddress;

                if (primaryOk || altOk) PersistSelection(selectedAddress);
                return selectedAddress;
            }
        }

        private static void RememberCandidate(string cand)
        {
            if (!IsManagedShare(cand)) return;
            string addr = cand.StartsWith(AlternateHost, StringComparison.OrdinalIgnoreCase) ? AlternateAddress : PrimaryAddress;
            lock (SyncRoot)
            {
                selectedAddress = addr;
                selectionLoaded = true;
                if (!IsValidAddress(groupPreferredAddress)) PersistSelection(addr);
            }
        }

        private static bool IsValidAddress(string addr)
        {
            return string.Equals(addr, PrimaryAddress, StringComparison.OrdinalIgnoreCase)
                || string.Equals(addr, AlternateAddress, StringComparison.OrdinalIgnoreCase);
        }

        private static string HostPrefix(string addr)
        {
            return string.Equals(addr, AlternateAddress, StringComparison.OrdinalIgnoreCase) ? AlternateHost : PrimaryHost;
        }

        private static bool ProbeMarker(string hostPrefix)
        {
            Task<bool> t = Task.Run(delegate
            {
                try { return File.Exists(hostPrefix + ConfirmationSuffix) || Directory.Exists(hostPrefix + "短剧项目"); }
                catch { return false; }
            });
            try { return t.Wait(ProbeTimeoutMs) && t.Result; }
            catch { return false; }
        }

        private static string ReadPersistedSelection()
        {
            try { return File.Exists(SelectionFilePath) ? File.ReadAllText(SelectionFilePath).Trim() : ""; }
            catch { return ""; }
        }

        private static void PersistSelection(string addr)
        {
            try
            {
                string dir = Path.GetDirectoryName(SelectionFilePath);
                if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
                File.WriteAllText(SelectionFilePath, addr);
            }
            catch { }
        }
    }

    /// <summary>
    /// Embedded Synology QuickConnect WebView2 Window (1:1 C# 5.0 port of NasRemoteWindow.cs).
    /// Intercepts WebView2 DownloadStarting to track real download bytes/progress and emits
    /// final local saved paths back to the workspace UI without exposing host objects to remote pages.
    /// All modal pickers dispatch asynchronously via BeginInvoke to prevent WebView2 re-entrancy deadlocks.
    /// </summary>
    internal sealed class NasRemotePortalForm : Form
    {
        public const string DefaultPortalUrl = "https://quickconnect.cn/zzdy-nas";

        private readonly string portalUrl;
        private readonly Action<Dictionary<string, object>> postToWeb;
        private readonly WebView2 browser;
        private readonly Label statusLabel;
        private readonly TextBox downloadFolderBox;

        public NasRemotePortalForm(string url, string initialDownloadDir, Action<Dictionary<string, object>> webPoster)
        {
            portalUrl = string.IsNullOrWhiteSpace(url) ? DefaultPortalUrl : url.Trim();
            postToWeb = webPoster;

            Text = "花花 · 群晖 QuickConnect NAS 远程文件";
            Size = new Size(1220, 840);
            MinimumSize = new Size(860, 580);
            StartPosition = FormStartPosition.CenterScreen;
            BackColor = Color.FromArgb(248, 245, 240);
            Font = new Font("Microsoft YaHei UI", 9f);

            string defaultDir = string.IsNullOrWhiteSpace(initialDownloadDir)
                ? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.MyDocuments), "花花NAS素材")
                : initialDownloadDir.Trim();

            var topTools = new FlowLayoutPanel
            {
                Dock = DockStyle.Top,
                Height = 46,
                Padding = new Padding(10, 8, 10, 6),
                BackColor = Color.FromArgb(242, 237, 229),
                WrapContents = false
            };

            topTools.Controls.Add(MakeBtn("NAS 首页", delegate
            {
                if (browser.CoreWebView2 != null) browser.CoreWebView2.Navigate(portalUrl);
            }));
            topTools.Controls.Add(MakeBtn("刷新", delegate
            {
                try { browser.Reload(); } catch { }
            }));
            topTools.Controls.Add(MakeBtn("系统浏览器打开", delegate
            {
                try { Process.Start(new ProcessStartInfo(portalUrl) { UseShellExecute = true }); } catch { }
            }));

            downloadFolderBox = new TextBox
            {
                Width = 360,
                ReadOnly = true,
                Text = defaultDir,
                Margin = new Padding(10, 4, 6, 0)
            };
            topTools.Controls.Add(downloadFolderBox);

            topTools.Controls.Add(MakeBtn("选择下载位置", delegate { BeginPickDownloadFolder(); }));
            topTools.Controls.Add(MakeBtn("打开下载目录", delegate
            {
                try
                {
                    Directory.CreateDirectory(downloadFolderBox.Text);
                    Process.Start(new ProcessStartInfo(downloadFolderBox.Text) { UseShellExecute = true });
                }
                catch (Exception ex) { SetStatus("打开目录失败：" + ex.Message); }
            }));
            topTools.Controls.Add(MakeBtn("此文件夹用于混剪", delegate
            {
                try { Directory.CreateDirectory(downloadFolderBox.Text); } catch { }
                EmitToWeb("nas_use_folder_for_mix", new Dictionary<string, object>
                {
                    { "folderPath", downloadFolderBox.Text }
                });
                SetStatus("已通知工作台使用该目录进行混剪：" + downloadFolderBox.Text);
            }));

            var helpBanner = new Label
            {
                Dock = DockStyle.Top,
                Height = 36,
                Padding = new Padding(12, 8, 12, 0),
                BackColor = Color.FromArgb(255, 250, 240),
                ForeColor = Color.FromArgb(92, 74, 52),
                Text = "提示：请自行登录群晖 File Station 下载素材，文件将自动保存至右侧下载目录并实时回传进度至花花工作台。"
            };

            statusLabel = new Label
            {
                Dock = DockStyle.Bottom,
                Height = 32,
                Padding = new Padding(12, 6, 12, 0),
                BackColor = Color.FromArgb(242, 237, 229),
                ForeColor = Color.FromArgb(52, 46, 40),
                Text = "正在初始化 NAS WebView2 安全容器…"
            };

            browser = new WebView2 { Dock = DockStyle.Fill };
            Controls.Add(browser);
            Controls.Add(helpBanner);
            Controls.Add(topTools);
            Controls.Add(statusLabel);

            Shown += delegate { InitializeBrowserAsync(); };
        }

        private static Button MakeBtn(string text, Action onClick)
        {
            Button b = new Button
            {
                Text = text,
                AutoSize = true,
                Height = 28,
                Margin = new Padding(0, 0, 6, 0),
                Cursor = Cursors.Hand
            };
            b.Click += delegate { if (onClick != null) onClick(); };
            return b;
        }

        private void SetStatus(string msg)
        {
            if (IsDisposed) return;
            if (InvokeRequired)
            {
                try { BeginInvoke((Action)delegate { if (!IsDisposed) statusLabel.Text = msg ?? ""; }); } catch { }
            }
            else
            {
                statusLabel.Text = msg ?? "";
            }
        }

        private void EmitToWeb(string type, Dictionary<string, object> payload)
        {
            if (postToWeb == null) return;
            payload["type"] = type;
            try { postToWeb(payload); } catch { }
        }

        private void BeginPickDownloadFolder()
        {
            if (IsDisposed || !IsHandleCreated) return;
            BeginInvoke((Action)delegate
            {
                NativeDialogResult res = NativeFileDialogs.PickFolder(this, "选择 NAS 素材本地下载目录", downloadFolderBox.Text);
                if (res != null && res.Ok && !string.IsNullOrWhiteSpace(res.Path))
                {
                    downloadFolderBox.Text = res.Path;
                    SetStatus("下载目录已更新：" + res.Path);
                }
            });
        }

        private async void InitializeBrowserAsync()
        {
            try
            {
                string profileDir = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolbox", "nas-webview");
                CoreWebView2Environment env = await CoreWebView2Environment.CreateAsync(null, profileDir);
                if (IsDisposed) return;
                await browser.EnsureCoreWebView2Async(env);
                if (IsDisposed || browser.CoreWebView2 == null) return;

                // Hard isolation: remote NAS page can never invoke host objects or shell web messages
                browser.CoreWebView2.Settings.AreHostObjectsAllowed = false;
                browser.CoreWebView2.Settings.IsWebMessageEnabled = false;

                browser.CoreWebView2.NewWindowRequested += delegate(object sender, CoreWebView2NewWindowRequestedEventArgs e)
                {
                    e.Handled = true;
                    Uri target;
                    if (Uri.TryCreate(e.Uri, UriKind.Absolute, out target) &&
                        (string.Equals(target.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase) ||
                         string.Equals(target.Scheme, Uri.UriSchemeHttp, StringComparison.OrdinalIgnoreCase)))
                    {
                        browser.CoreWebView2.Navigate(e.Uri);
                    }
                };

                browser.CoreWebView2.DownloadStarting += HandleDownloadStarting;
                browser.NavigationCompleted += delegate(object sender, CoreWebView2NavigationCompletedEventArgs e)
                {
                    SetStatus(e.IsSuccess
                        ? "QuickConnect NAS 页面已就绪，请登录后在 File Station 中选择文件下载。"
                        : "NAS 页面加载失败（" + e.WebErrorStatus + "），可点击「系统浏览器打开」排查网络。");
                };

                browser.CoreWebView2.Navigate(portalUrl);
            }
            catch (Exception ex)
            {
                SetStatus("NAS WebView2 启动失败：" + ex.Message);
            }
        }

        private void HandleDownloadStarting(object sender, CoreWebView2DownloadStartingEventArgs e)
        {
            try
            {
                string targetDir = downloadFolderBox.Text;
                Directory.CreateDirectory(targetDir);
                string fileName = Path.GetFileName(e.ResultFilePath);
                if (string.IsNullOrWhiteSpace(fileName)) fileName = "nas_download_" + DateTime.Now.ToString("HHmmss");
                string finalPath = Path.Combine(targetDir, fileName);
                e.ResultFilePath = finalPath;

                CoreWebView2DownloadOperation op = e.DownloadOperation;
                if (op == null) return;

                op.BytesReceivedChanged += delegate
                {
                    if (IsDisposed) return;
                    long recv = op.BytesReceived;
                    long total = op.TotalBytesToReceive.HasValue ? (long)op.TotalBytesToReceive.Value : 0L;
                    double pct = total > 0 ? Math.Min(100d, recv * 100d / total) : 0d;
                    string mbText = (recv / (1024.0 * 1024.0)).ToString("0.0") + " MB";
                    SetStatus("下载中：" + fileName + " · " + mbText + (total > 0 ? " (" + pct.ToString("0") + "%)" : ""));
                    EmitToWeb("nas_download_progress", new Dictionary<string, object>
                    {
                        { "fileName", fileName },
                        { "savePath", finalPath },
                        { "bytesReceived", recv },
                        { "totalBytes", total },
                        { "percent", Math.Round(pct, 1) }
                    });
                };

                op.StateChanged += delegate
                {
                    if (IsDisposed) return;
                    if (op.State == CoreWebView2DownloadState.Completed)
                    {
                        SetStatus("下载完成：" + finalPath);
                        EmitToWeb("nas_download_completed", new Dictionary<string, object>
                        {
                            { "ok", true },
                            { "fileName", fileName },
                            { "savePath", finalPath },
                            { "folderPath", targetDir },
                            { "bytesReceived", op.BytesReceived }
                        });
                    }
                    else if (op.State == CoreWebView2DownloadState.Interrupted)
                    {
                        string reason = op.InterruptReason.ToString();
                        SetStatus("下载中断：" + fileName + " (" + reason + ")");
                        EmitToWeb("nas_download_completed", new Dictionary<string, object>
                        {
                            { "ok", false },
                            { "fileName", fileName },
                            { "savePath", finalPath },
                            { "error", reason }
                        });
                    }
                };
            }
            catch (Exception ex)
            {
                e.Cancel = true;
                SetStatus("无法保存 NAS 下载：" + ex.Message);
            }
        }
    }

    /// <summary>
    /// Host controller for Program.cs wiring.
    /// Handles messages: open_nas_remote / probe_nas_dual_active.
    /// </summary>
    internal sealed class NasRemoteHostController : IDisposable
    {
        private readonly Form ownerForm;
        private readonly Action<Dictionary<string, object>> postToWeb;
        private NasRemotePortalForm portalForm;
        private bool disposed;

        public NasRemoteHostController(Form owner, Action<Dictionary<string, object>> webPoster)
        {
            ownerForm = owner;
            postToWeb = webPoster;
        }

        public bool HandleMessage(string action, Dictionary<string, object> payload)
        {
            if (disposed || string.IsNullOrWhiteSpace(action)) return false;
            string act = action.Trim().ToLowerInvariant();
            if (act == "open_nas_remote")
            {
                string url = JsonHelper.GetString(payload, "portalUrl", NasRemotePortalForm.DefaultPortalUrl);
                string downloadDir = JsonHelper.GetString(payload, "downloadDir", "");
                OpenPortal(url, downloadDir);
                return true;
            }
            if (act == "probe_nas_dual_active")
            {
                string group = JsonHelper.GetString(payload, "group", "");
                if (!string.IsNullOrWhiteSpace(group)) NasDualActiveResolver.ConfigureGroup(group);
                Task.Run(delegate
                {
                    string selected = NasDualActiveResolver.Redetect();
                    if (postToWeb != null)
                    {
                        postToWeb(new Dictionary<string, object>
                        {
                            { "type", "nas_dual_active_result" },
                            { "selectedIp", selected },
                            { "selectedUnc", @"\\" + selected + @"\" }
                        });
                    }
                });
                return true;
            }
            return false;
        }

        public void OpenPortal(string portalUrl, string downloadDir)
        {
            if (ownerForm != null && !ownerForm.IsDisposed && ownerForm.IsHandleCreated)
            {
                ownerForm.BeginInvoke((Action)delegate { OpenPortalOnUi(portalUrl, downloadDir); });
            }
            else
            {
                OpenPortalOnUi(portalUrl, downloadDir);
            }
        }

        private void OpenPortalOnUi(string portalUrl, string downloadDir)
        {
            if (disposed) return;
            if (portalForm == null || portalForm.IsDisposed)
            {
                portalForm = new NasRemotePortalForm(portalUrl, downloadDir, postToWeb);
                portalForm.FormClosed += delegate { portalForm = null; };
                if (ownerForm != null && !ownerForm.IsDisposed) portalForm.Show(ownerForm);
                else portalForm.Show();
            }
            else
            {
                if (portalForm.WindowState == FormWindowState.Minimized) portalForm.WindowState = FormWindowState.Normal;
                portalForm.Activate();
            }
        }

        public void Dispose()
        {
            if (disposed) return;
            disposed = true;
            try { if (portalForm != null && !portalForm.IsDisposed) portalForm.Close(); } catch { }
            portalForm = null;
        }
    }
}
