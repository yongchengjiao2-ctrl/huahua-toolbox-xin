using System;
using System.Drawing;
using System.IO;
using System.IO.Compression;
using System.Net.Http;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace MeowToolbox;

/// <summary>
/// 首次播放时自动下载 LibVLC 解码组件（NuGet 官方包 VideoLAN.LibVLC.Windows，仅解压 x64），
/// 安装到 %LOCALAPPDATA%\…\runtimes\libvlc\win-x64，之后 ResolveLibVlcDirectory 直接命中。
/// </summary>
internal static class LibVlcInstaller
{
    private const string Version = "3.0.21";

    private static string PackageUrl =>
        Environment.GetEnvironmentVariable("HUAHUA_LIBVLC_URL") is { Length: > 0 } custom
            ? custom
            : "https://api.nuget.org/v3-flatcontainer/videolan.libvlc.windows/" + Version + "/videolan.libvlc.windows." + Version + ".nupkg";

    internal static string TargetDir => Path.Combine(FilmRuntimePaths.DataRoot, "runtimes", "libvlc", "win-x64");

    /// <summary>显示下载进度窗口，成功返回 libvlc 目录，失败或取消返回 null。</summary>
    internal static string InstallWithDialog(IWin32Window owner)
    {
        string result = null;
        using var cts = new CancellationTokenSource();
        using var dlg = new Form
        {
            Text = "花花影视",
            Size = new Size(440, 170),
            FormBorderStyle = FormBorderStyle.FixedDialog,
            StartPosition = FormStartPosition.CenterParent,
            MaximizeBox = false,
            MinimizeBox = false,
            ShowInTaskbar = false,
            BackColor = Color.FromArgb(18, 18, 20),
            ForeColor = Color.White,
            Font = new Font("Microsoft YaHei UI", 9.5f)
        };
        BrandAssets.ApplyWindowIcon(dlg);
        var title = new Label
        {
            Text = "正在准备播放组件（首次约 90MB）",
            Font = new Font("Microsoft YaHei UI", 10.5f, FontStyle.Bold),
            Bounds = new Rectangle(22, 18, 390, 24)
        };
        var bar = new ProgressBar { Bounds = new Rectangle(22, 52, 390, 10), Maximum = 1000, Style = ProgressBarStyle.Continuous };
        var status = new Label { Text = "连接中…", ForeColor = Color.FromArgb(170, 170, 176), Bounds = new Rectangle(22, 70, 300, 22) };
        var cancel = new RoundedButton
        {
            Text = "取消",
            BackColor = Color.FromArgb(40, 40, 44),
            ForeColor = Color.White,
            Radius = 8,
            Bounds = new Rectangle(322, 88, 90, 32)
        };
        cancel.Click += delegate { cts.Cancel(); };
        dlg.Controls.AddRange(new Control[] { title, bar, status, cancel });

        dlg.Shown += async delegate
        {
            try
            {
                var progress = new Progress<(long done, long total, string phase)>(p =>
                {
                    if (dlg.IsDisposed) return;
                    if (p.total > 0) bar.Value = (int)Math.Max(0, Math.Min(1000, p.done * 1000 / p.total));
                    status.Text = p.phase == "extract"
                        ? "正在解压…"
                        : (p.done / 1048576) + " / " + Math.Max(1, p.total / 1048576) + " MB";
                });
                result = await Task.Run(() => InstallAsync(progress, cts.Token));
                dlg.DialogResult = DialogResult.OK;
            }
            catch (OperationCanceledException)
            {
                dlg.DialogResult = DialogResult.Cancel;
            }
            catch (Exception ex)
            {
                if (!dlg.IsDisposed)
                {
                    MessageBox.Show(dlg, "播放组件下载失败：" + ex.Message, "花花影视", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                }
                dlg.DialogResult = DialogResult.Abort;
            }
            if (!dlg.IsDisposed) dlg.Close();
        };
        dlg.FormClosing += (s, e) => { if (dlg.DialogResult == DialogResult.None) cts.Cancel(); };
        dlg.ShowDialog(owner);
        return result;
    }

    private static async Task<string> InstallAsync(IProgress<(long, long, string)> progress, CancellationToken ct)
    {
        string target = TargetDir;
        string root = Path.GetDirectoryName(target);
        Directory.CreateDirectory(root);
        string pkg = Path.Combine(root, "libvlc-" + Version + ".nupkg");
        string part = pkg + ".part";

        if (!File.Exists(pkg))
        {
            using var http = new HttpClient { Timeout = TimeSpan.FromMinutes(30) };
            http.DefaultRequestHeaders.UserAgent.ParseAdd("HuahuaFilm/6");
            long have = File.Exists(part) ? new FileInfo(part).Length : 0;
            using var req = new HttpRequestMessage(HttpMethod.Get, PackageUrl);
            if (have > 0) req.Headers.Range = new System.Net.Http.Headers.RangeHeaderValue(have, null);
            using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false);
            if (resp.StatusCode == System.Net.HttpStatusCode.OK) have = 0;
            else if (resp.StatusCode != System.Net.HttpStatusCode.PartialContent) resp.EnsureSuccessStatusCode();
            long total = have + (resp.Content.Headers.ContentLength ?? 0);
            using (var src = await resp.Content.ReadAsStreamAsync().ConfigureAwait(false))
            using (var dst = new FileStream(part, have > 0 ? FileMode.Append : FileMode.Create, FileAccess.Write))
            {
                var buf = new byte[256 * 1024];
                long done = have;
                int n;
                while ((n = await src.ReadAsync(buf, 0, buf.Length, ct).ConfigureAwait(false)) > 0)
                {
                    await dst.WriteAsync(buf, 0, n, ct).ConfigureAwait(false);
                    done += n;
                    progress.Report((done, total, "download"));
                }
            }
            File.Move(part, pkg);
        }

        string staging = target + ".partial";
        if (Directory.Exists(staging)) Directory.Delete(staging, true);
        Directory.CreateDirectory(staging);
        const string prefix = "build/x64/";
        using (var zip = ZipFile.OpenRead(pkg))
        {
            long total = zip.Entries.Count, done = 0;
            string stagingFull = Path.GetFullPath(staging) + Path.DirectorySeparatorChar;
            foreach (var entry in zip.Entries)
            {
                ct.ThrowIfCancellationRequested();
                done++;
                string name = entry.FullName.Replace('\\', '/');
                if (!name.StartsWith(prefix, StringComparison.OrdinalIgnoreCase)) continue;
                string rel = name.Substring(prefix.Length);
                if (rel.Length == 0 || rel.EndsWith("/")) continue;
                if (rel.StartsWith("include/", StringComparison.OrdinalIgnoreCase) || rel.EndsWith(".lib", StringComparison.OrdinalIgnoreCase)) continue;
                string outPath = Path.GetFullPath(Path.Combine(staging, rel));
                if (!outPath.StartsWith(stagingFull, StringComparison.OrdinalIgnoreCase)) continue;
                Directory.CreateDirectory(Path.GetDirectoryName(outPath));
                entry.ExtractToFile(outPath, true);
                if (done % 20 == 0) progress.Report((done, total, "extract"));
            }
        }
        if (!File.Exists(Path.Combine(staging, "libvlc.dll"))) throw new InvalidDataException("组件包不完整");
        if (Directory.Exists(target)) Directory.Delete(target, true);
        Directory.Move(staging, target);
        try { File.Delete(pkg); } catch { }
        return target;
    }
}
