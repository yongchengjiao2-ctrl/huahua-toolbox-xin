using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Drawing.Text;
using System.Globalization;
using System.IO;
using System.IO.Compression;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Win32;

[assembly: AssemblyTitle("花花工具箱 安装向导")]
[assembly: AssemblyDescription("花花工具箱正式版安装与 SHA-256 增量升级程序")]
[assembly: AssemblyCompany("Huahua Studio")]
[assembly: AssemblyProduct("花花工具箱")]
[assembly: AssemblyCopyright("Copyright © 2026 Huahua Studio")]
[assembly: AssemblyVersion("6.9.31.0")]
[assembly: AssemblyFileVersion("6.9.31.0")]

namespace HuahuaSetup
{
    internal sealed class InstallSummary
    {
        public string TargetDir = "";
        public bool IsUpgrade;
        public int TotalManagedFiles;
        public int WrittenFiles;
        public int SkippedUnchangedFiles;
        public int RemovedObsoleteFiles;
        public int PreservedModifiedFiles;
        public long EstimatedSizeKB;
    }

    internal sealed class EnvironmentCheckResult
    {
        public bool Is64BitOS;
        public bool HasWebView2Runtime;
        public string WebView2Version = "";
        public long FreeSpaceMB;
        public string UserDataDir = "";
    }

    internal static class NativeWin32
    {
        public const int WM_NCLBUTTONDOWN = 0x00A1;
        public const int HTCAPTION = 0x0002;
        public const int CS_DROPSHADOW = 0x00020000;
        public const int DWMWA_WINDOW_CORNER_PREFERENCE = 33;
        public const int DWMWCP_ROUND = 2;
        public const uint PROCESS_QUERY_LIMITED_INFORMATION = 0x1000;

        [DllImport("user32.dll")]
        public static extern bool ReleaseCapture();

        [DllImport("user32.dll")]
        public static extern IntPtr SendMessage(IntPtr hWnd, int msg, IntPtr wParam, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern bool SetProcessDPIAware();

        [DllImport("user32.dll")]
        private static extern bool SetProcessDpiAwarenessContext(IntPtr value);

        [DllImport("shcore.dll")]
        private static extern int SetProcessDpiAwareness(int awareness);

        [DllImport("dwmapi.dll")]
        public static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);

        [DllImport("user32.dll")]
        private static extern uint GetDpiForSystem();

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern IntPtr OpenProcess(uint dwDesiredAccess, bool bInheritHandle, int dwProcessId);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool CloseHandle(IntPtr hObject);

        [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        private static extern bool QueryFullProcessImageName(IntPtr hProcess, int dwFlags, StringBuilder lpExeName, ref int lpdwSize);

        public static string TryGetProcessImagePath(int pid)
        {
            if (pid <= 0) return "";
            IntPtr hProc = IntPtr.Zero;
            try
            {
                hProc = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, pid);
                if (hProc == IntPtr.Zero) return "";
                var sb = new StringBuilder(1024);
                int cap = sb.Capacity;
                if (QueryFullProcessImageName(hProc, 0, sb, ref cap) && cap > 0)
                {
                    return sb.ToString(0, cap);
                }
            }
            catch { }
            finally
            {
                if (hProc != IntPtr.Zero)
                {
                    try { CloseHandle(hProc); } catch { }
                }
            }
            return "";
        }

        public static float GetSystemDpiScale()
        {
            try
            {
                uint dpi = GetDpiForSystem();
                if (dpi >= 96 && dpi <= 480)
                    return Math.Max(1.0f, Math.Min(2.5f, dpi / 96f));
            }
            catch { }

            try
            {
                using (Graphics g = Graphics.FromHwnd(IntPtr.Zero))
                {
                    float sc = g.DpiX / 96f;
                    return Math.Max(1.0f, Math.Min(2.5f, sc));
                }
            }
            catch
            {
                return 1.0f;
            }
        }

        public static void EnablePerMonitorDpiAwareness()
        {
            try
            {
                // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
                if (SetProcessDpiAwarenessContext(new IntPtr(-4)))
                    return;
            }
            catch { }

            try
            {
                // PROCESS_PER_MONITOR_DPI_AWARE = 2
                if (SetProcessDpiAwareness(2) == 0)
                    return;
            }
            catch { }

            try
            {
                SetProcessDPIAware();
            }
            catch { }
        }

        public static bool TryEnableWin11RoundedCorners(IntPtr handle)
        {
            try
            {
                int pref = DWMWCP_ROUND;
                int hr = DwmSetWindowAttribute(handle, DWMWA_WINDOW_CORNER_PREFERENCE, ref pref, Marshal.SizeOf(typeof(int)));
                return hr == 0;
            }
            catch
            {
                return false;
            }
        }
    }

    internal static class SetupProgram
    {
        internal const string UninstallRegSubKey = @"Software\Microsoft\Windows\CurrentVersion\Uninstall\HuahuaToolboxV6";
        internal const string ManifestFileName = "managed-files.sha256";
        internal const string PreviousManifestFileName = "previous-managed-files.sha256";
        internal const string ShortcutDisplayName = "花花工具箱";
        // 花花画布独立启动器（packaging/installer-src/YingceLauncherProgram.cs → HuahuaToolbox.exe --canvas）
        internal const string CanvasLauncherFileName = "花花画布.exe";

        [STAThread]
        private static int Main(string[] args)
        {
            NativeWin32.EnablePerMonitorDpiAwareness();
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);

            string silentDir = null;
            bool silentFlag = false;
            string explicitInstallDir = null;
            string customPayloadZip = null;
            bool createShortcutsInSilent = false;
            int waitPid = 0;
            bool relaunchFlag = false;
            bool updateUiFlag = false;

            for (int i = 0; i < args.Length; i++)
            {
                string a = args[i];
                if (string.Equals(a, "--silent-dir", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                {
                    silentDir = args[++i];
                    silentFlag = true;
                }
                else if ((string.Equals(a, "--install-dir", StringComparison.OrdinalIgnoreCase) ||
                          string.Equals(a, "--target-dir", StringComparison.OrdinalIgnoreCase)) && i + 1 < args.Length)
                {
                    explicitInstallDir = args[++i];
                }
                else if (a.StartsWith("/DIR=", StringComparison.OrdinalIgnoreCase))
                {
                    string v = a.Substring(5).Trim().Trim('"');
                    if (!string.IsNullOrWhiteSpace(v)) explicitInstallDir = v;
                }
                else if (a.StartsWith("/D=", StringComparison.OrdinalIgnoreCase))
                {
                    string v = a.Substring(3).Trim().Trim('"');
                    if (!string.IsNullOrWhiteSpace(v)) explicitInstallDir = v;
                }
                else if (string.Equals(a, "--silent", StringComparison.OrdinalIgnoreCase) ||
                         string.Equals(a, "/S", StringComparison.OrdinalIgnoreCase) ||
                         string.Equals(a, "--quiet", StringComparison.OrdinalIgnoreCase))
                {
                    silentFlag = true;
                }
                else if (string.Equals(a, "--payload-zip", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                {
                    customPayloadZip = args[++i];
                }
                else if (string.Equals(a, "--with-shortcuts", StringComparison.OrdinalIgnoreCase))
                {
                    createShortcutsInSilent = true;
                }
                else if (string.Equals(a, "--wait-pid", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                {
                    int parsedPid;
                    if (int.TryParse(args[++i], NumberStyles.Integer, CultureInfo.InvariantCulture, out parsedPid) && parsedPid > 0)
                    {
                        waitPid = parsedPid;
                    }
                }
                else if (a.StartsWith("--wait-pid=", StringComparison.OrdinalIgnoreCase))
                {
                    int parsedPid;
                    if (int.TryParse(a.Substring(11).Trim(), NumberStyles.Integer, CultureInfo.InvariantCulture, out parsedPid) && parsedPid > 0)
                    {
                        waitPid = parsedPid;
                    }
                }
                else if (string.Equals(a, "--relaunch", StringComparison.OrdinalIgnoreCase))
                {
                    relaunchFlag = true;
                }
                else if (string.Equals(a, "--update-ui", StringComparison.OrdinalIgnoreCase))
                {
                    updateUiFlag = true;
                }
            }

            if (string.IsNullOrWhiteSpace(silentDir) && silentFlag)
            {
                if (!string.IsNullOrWhiteSpace(explicitInstallDir))
                {
                    silentDir = explicitInstallDir;
                }
                else
                {
                    string existing = DetectExistingInstallDir();
                    silentDir = !string.IsNullOrEmpty(existing)
                        ? existing
                        : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Programs", "HuahuaToolboxV6");
                }
            }

            if (!string.IsNullOrWhiteSpace(silentDir))
            {
                if (updateUiFlag)
                {
                    using (var mini = new UpdateProgressForm(silentDir, waitPid, relaunchFlag, createShortcutsInSilent, customPayloadZip))
                    {
                        Application.Run(mini);
                        return mini.ExitCode;
                    }
                }

                try { Console.OutputEncoding = Encoding.UTF8; } catch { }
                try
                {
                    WaitForTargetProcessExit(waitPid, silentDir, null);
                    InstallSummary summary = InstallTo(silentDir, createShortcutsInSilent, createShortcutsInSilent, customPayloadZip, null);
                    Console.WriteLine(
                        "OK target={0} upgrade={1} total={2} written={3} skipped={4} removedObsolete={5} preservedModified={6}",
                        summary.TargetDir,
                        summary.IsUpgrade,
                        summary.TotalManagedFiles,
                        summary.WrittenFiles,
                        summary.SkippedUnchangedFiles,
                        summary.RemovedObsoleteFiles,
                        summary.PreservedModifiedFiles);
                    if (relaunchFlag)
                    {
                        RelaunchInstalledApp(summary.TargetDir);
                    }
                    return 0;
                }
                catch (Exception ex)
                {
                    Console.Error.WriteLine("INSTALL_ERROR: " + ex.Message);
                    return 1;
                }
            }

            using (var wizard = new InstallerForm(explicitInstallDir, customPayloadZip))
            {
                Application.Run(wizard);
            }
            return 0;
        }

        internal static EnvironmentCheckResult InspectEnvironment(string targetPathCandidate)
        {
            var res = new EnvironmentCheckResult
            {
                Is64BitOS = Environment.Is64BitOperatingSystem,
                UserDataDir = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolboxV6")
            };

            try
            {
                if (!string.IsNullOrWhiteSpace(targetPathCandidate))
                {
                    string root = Path.GetPathRoot(Path.GetFullPath(targetPathCandidate.Trim()));
                    if (!string.IsNullOrEmpty(root))
                    {
                        var drive = new DriveInfo(root);
                        if (drive.IsReady)
                        {
                            res.FreeSpaceMB = drive.AvailableFreeSpace / (1024 * 1024);
                        }
                    }
                }
            }
            catch { }

            string[] wv2Keys = new[]
            {
                @"SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
                @"SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
            };
            foreach (RegistryKey hive in new[] { Registry.LocalMachine, Registry.CurrentUser })
            {
                foreach (string sub in wv2Keys)
                {
                    try
                    {
                        using (RegistryKey k = hive.OpenSubKey(sub))
                        {
                            if (k != null)
                            {
                                string pv = Convert.ToString(k.GetValue("pv")) ?? "";
                                if (!string.IsNullOrWhiteSpace(pv) && pv != "0.0.0.0")
                                {
                                    res.HasWebView2Runtime = true;
                                    res.WebView2Version = pv;
                                    break;
                                }
                            }
                        }
                    }
                    catch { }
                }
                if (res.HasWebView2Runtime) break;
            }
            return res;
        }

        internal static string DetectExistingInstallDir()
        {
            try
            {
                using (RegistryKey key = Registry.CurrentUser.OpenSubKey(UninstallRegSubKey))
                {
                    if (key != null)
                    {
                        string loc = Convert.ToString(key.GetValue("InstallLocation")) ?? "";
                        if (!string.IsNullOrWhiteSpace(loc) && Directory.Exists(loc))
                        {
                            return loc;
                        }
                    }
                }
            }
            catch { }
            return null;
        }

        internal static bool IsExistingInstallationAt(string dir)
        {
            try
            {
                if (string.IsNullOrWhiteSpace(dir)) return false;
                string full = Path.GetFullPath(dir.Trim());
                return File.Exists(Path.Combine(full, ManifestFileName)) ||
                       File.Exists(Path.Combine(full, "HuahuaToolbox.exe"));
            }
            catch
            {
                return false;
            }
        }

        internal static InstallSummary InstallTo(
            string rawTargetDir,
            bool createDesktopShortcut,
            bool createStartMenuShortcut,
            string customPayloadZipPath,
            Action<string, int> onProgress)
        {
            if (string.IsNullOrWhiteSpace(rawTargetDir))
                throw new ArgumentException("安装目标目录不能为空。");

            string targetDir = Path.GetFullPath(rawTargetDir.Trim());
            string rootPath = Path.GetPathRoot(targetDir);
            if (string.Equals(
                targetDir.TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar),
                (rootPath ?? "").TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar),
                StringComparison.OrdinalIgnoreCase))
            {
                throw new InvalidOperationException("为保护磁盘安全，请勿直接安装到磁盘根目录（请选择子文件夹，如 D:\\HuahuaToolbox）。");
            }

            if (!Environment.Is64BitOperatingSystem)
                throw new InvalidOperationException("当前系统不是 64 位 Windows，无法安装 x64 版本。");

            EnvironmentCheckResult envCheck = InspectEnvironment(targetDir);
            if (envCheck.FreeSpaceMB > 0 && envCheck.FreeSpaceMB < 50)
                throw new IOException("目标磁盘可用空间不足 50 MB，请清理空间或更换盘符后重试。");

            Stream payloadStream = null;
            try
            {
                if (!string.IsNullOrWhiteSpace(customPayloadZipPath))
                {
                    if (!File.Exists(customPayloadZipPath))
                        throw new FileNotFoundException("指定的载荷包不存在: " + customPayloadZipPath);
                    payloadStream = File.OpenRead(customPayloadZipPath);
                }
                else
                {
                    payloadStream = Assembly.GetExecutingAssembly().GetManifestResourceStream("HuahuaPayload.zip");
                    if (payloadStream == null)
                        throw new InvalidOperationException("安装包内缺少嵌入载荷 HuahuaPayload.zip。");
                }

                return InstallFromPayloadStream(
                    payloadStream,
                    targetDir,
                    createDesktopShortcut,
                    createStartMenuShortcut,
                    onProgress);
            }
            finally
            {
                if (payloadStream != null) payloadStream.Dispose();
            }
        }

        internal static InstallSummary InstallFromPayloadStream(
            Stream payloadStream,
            string targetDir,
            bool createDesktopShortcut,
            bool createStartMenuShortcut,
            Action<string, int> onProgress)
        {
            ReportProgress(onProgress, "正在校验载荷完整性与 SHA-256 受管清单…", 5);

            using (var archive = new ZipArchive(payloadStream, ZipArchiveMode.Read, leaveOpen: true))
            {
                var archiveFiles = new Dictionary<string, ZipArchiveEntry>(StringComparer.OrdinalIgnoreCase);
                ZipArchiveEntry manifestEntry = null;

                foreach (ZipArchiveEntry entry in archive.Entries)
                {
                    if (string.IsNullOrEmpty(entry.Name) && entry.FullName.EndsWith("/", StringComparison.Ordinal))
                        continue;

                    string normRel = NormalizeRelativePath(entry.FullName);
                    if (string.Equals(normRel, ManifestFileName, StringComparison.OrdinalIgnoreCase))
                    {
                        manifestEntry = entry;
                        continue;
                    }
                    if (string.Equals(normRel, PreviousManifestFileName, StringComparison.OrdinalIgnoreCase))
                        continue;

                    archiveFiles[normRel] = entry;
                }

                if (manifestEntry == null)
                {
                    throw new InvalidDataException("安装包损坏：缺少权威受管清单 managed-files.sha256，已拒绝安装。");
                }

                string manifestContent;
                using (Stream ms = manifestEntry.Open())
                using (var sr = new StreamReader(ms, Encoding.UTF8, detectEncodingFromByteOrderMarks: true))
                {
                    manifestContent = sr.ReadToEnd();
                }

                Dictionary<string, string> newManifest = ParseManifestText(manifestContent);
                if (newManifest.Count == 0)
                {
                    throw new InvalidDataException("安装包损坏：受管清单 managed-files.sha256 为空，已中止安装。");
                }

                // Ensure archive entries and manifest entries match 1:1 with 100% verified SHA-256 BEFORE touching targetDir!
                foreach (KeyValuePair<string, ZipArchiveEntry> kv in archiveFiles)
                {
                    if (!newManifest.ContainsKey(kv.Key))
                    {
                        throw new InvalidDataException("安装包完整性校验失败：载荷包含未登记在 managed-files.sha256 中的文件: " + kv.Key);
                    }
                }

                long totalBytes = 0;
                int checkedIdx = 0;
                foreach (KeyValuePair<string, string> item in newManifest)
                {
                    string relPath = item.Key;
                    string expectedHash = item.Value;
                    ZipArchiveEntry zipEntry;
                    if (!archiveFiles.TryGetValue(relPath, out zipEntry))
                    {
                        throw new InvalidDataException("安装包损坏：缺少受管清单声明的文件: " + relPath);
                    }

                    string actualEntryHash;
                    using (Stream es = zipEntry.Open())
                    {
                        actualEntryHash = ComputeStreamSha256(es);
                    }
                    if (!string.Equals(actualEntryHash, expectedHash, StringComparison.OrdinalIgnoreCase))
                    {
                        throw new InvalidDataException(string.Format(
                            CultureInfo.InvariantCulture,
                            "安装包哈希校验不通过（文件损坏或被篡改）：{0} 期望={1} 实际={2}，已立即中止安装！",
                            relPath, expectedHash, actualEntryHash));
                    }
                    totalBytes += zipEntry.Length;
                    checkedIdx++;
                    if (checkedIdx % 8 == 0 || checkedIdx == newManifest.Count)
                    {
                        int pct = 5 + (checkedIdx * 35 / Math.Max(1, newManifest.Count));
                        ReportProgress(onProgress, "正在校验载荷完整性 (" + checkedIdx + "/" + newManifest.Count + ")…", pct);
                    }
                }

                // HC-24：画布 Agent 依赖的路径很深。安装目录过长时在动任何文件之前就说清楚，而不是装到一半才失败回滚。
                foreach (string relPath in newManifest.Keys)
                {
                    int over = targetDir.TrimEnd('\\').Length + 1 + relPath.Length + ".setup.tmp".Length - 259;
                    if (over > 0)
                    {
                        throw new PathTooLongException("安装目录太长，请换一个更短的文件夹（至少缩短 " + over.ToString(CultureInfo.InvariantCulture) + " 个字符），例如 D:\\HuahuaToolbox。");
                    }
                }

                // Package is 100% verified intact! Stop ALL running processes inside targetDir before updating files.
                StopProcessesInDirectory(targetDir);
                Directory.CreateDirectory(targetDir);
                PurgeStaleSetupTrashFiles(targetDir);
                ClearStaleWebView2HttpCache();

                var summary = new InstallSummary
                {
                    TargetDir = targetDir,
                    TotalManagedFiles = newManifest.Count,
                    EstimatedSizeKB = Math.Max(1L, totalBytes / 1024L)
                };

                // Read existing managed-files.sha256 into memory WITHOUT deleting old files yet!
                // Deleting old ui/chunks/* BEFORE writing new files would break the existing installation if any file is locked.
                string currentManifestDiskPath = Path.Combine(targetDir, ManifestFileName);
                string oldManifestText = null;
                Dictionary<string, string> oldManifest = null;
                if (File.Exists(currentManifestDiskPath))
                {
                    summary.IsUpgrade = true;
                    try
                    {
                        oldManifestText = File.ReadAllText(currentManifestDiskPath, Encoding.UTF8);
                        oldManifest = ParseManifestText(oldManifestText);
                    }
                    catch
                    {
                        oldManifestText = null;
                        oldManifest = null;
                    }
                }

                ReportProgress(onProgress, "正在展开程序核心与 108 项内置插件…", 44);

                // Sort extraction order so ui/chunks/* and binaries land on disk BEFORE entrypoints (ui/app.css, ui/app.js, ui/index.html).
                var orderedItems = new List<KeyValuePair<string, string>>(newManifest);
                orderedItems.Sort(delegate(KeyValuePair<string, string> a, KeyValuePair<string, string> b)
                {
                    int pa = GetInstallOrderPriority(a.Key);
                    int pb = GetInstallOrderPriority(b.Key);
                    if (pa != pb) return pa.CompareTo(pb);
                    return string.Compare(a.Key, b.Key, StringComparison.OrdinalIgnoreCase);
                });

                // Extract new/changed files incrementally, skipping files whose on-disk SHA-256 already matches!
                using (var rollback = new InstallTransaction(targetDir))
                {
                    int processed = 0;
                    foreach (KeyValuePair<string, string> item in orderedItems)
                    {
                        string relPath = item.Key;
                        string expectedHash = item.Value;
                        string fullDest = ResolveSafeTargetPath(targetDir, relPath);

                        if (File.Exists(fullDest))
                        {
                            try
                            {
                                string existingDiskHash = ComputeFileSha256(fullDest);
                                if (string.Equals(existingDiskHash, expectedHash, StringComparison.OrdinalIgnoreCase))
                                {
                                    summary.SkippedUnchangedFiles++;
                                    processed++;
                                    if (processed % 12 == 0 || processed == newManifest.Count)
                                    {
                                        int pctSkip = 44 + (processed * 44 / Math.Max(1, newManifest.Count));
                                        ReportProgress(onProgress, "正在展开程序核心与内置插件 (" + processed + "/" + newManifest.Count + ")…", pctSkip);
                                    }
                                    continue;
                                }
                            }
                            catch
                            {
                                // If existing file cannot be read right now, fall through to atomic replace with retry.
                            }
                        }

                        string parentDir = Path.GetDirectoryName(fullDest);
                        if (!string.IsNullOrEmpty(parentDir))
                        {
                            Directory.CreateDirectory(parentDir);
                        }

                        string tmpDest = fullDest + ".setup.tmp";
                        try { if (File.Exists(tmpDest)) File.Delete(tmpDest); } catch { }
                        archiveFiles[relPath].ExtractToFile(tmpDest, true);

                        string writtenHash = ComputeFileSha256(tmpDest);
                        if (!string.Equals(writtenHash, expectedHash, StringComparison.OrdinalIgnoreCase))
                        {
                            try { File.Delete(tmpDest); } catch { }
                            throw new InvalidDataException("释放后磁盘文件 SHA-256 校验失败: " + relPath);
                        }

                        rollback.Save(fullDest);
                        ReplaceDiskFileWithRetry(tmpDest, fullDest, targetDir);
                        summary.WrittenFiles++;

                        processed++;
                        if (processed % 6 == 0 || processed == newManifest.Count)
                        {
                            int pct = 44 + (processed * 44 / Math.Max(1, newManifest.Count));
                            ReportProgress(onProgress, "正在展开程序核心与内置插件 (" + processed + "/" + newManifest.Count + ")…", pct);
                        }
                    }

                    // Atomically write authoritative managed-files.sha256 AFTER 100% of new files are safely written!
                    if (!string.IsNullOrEmpty(oldManifestText))
                    {
                        try
                        {
                            string prevBackupPath = Path.Combine(targetDir, PreviousManifestFileName);
                            rollback.Save(prevBackupPath);
                            File.WriteAllText(prevBackupPath, oldManifestText, new UTF8Encoding(false));
                        }
                        catch { }
                    }
                    string tmpManifest = currentManifestDiskPath + ".setup.tmp";
                    File.WriteAllText(tmpManifest, manifestContent, new UTF8Encoding(false));
                    rollback.Save(currentManifestDiskPath);
                    ReplaceDiskFileWithRetry(tmpManifest, currentManifestDiskPath, targetDir);

                    // Now safely remove unmodified obsolete files from the previous version (best-effort, never failing completed install).
                    rollback.Commit();
                }

                if (oldManifest != null && oldManifest.Count > 0)
                {
                    ReportProgress(onProgress, "正在平滑清理旧版废弃缓存文件…", 91);
                    foreach (KeyValuePair<string, string> oldItem in oldManifest)
                    {
                        if (newManifest.ContainsKey(oldItem.Key))
                            continue;

                        try
                        {
                            string oldFullPath = ResolveSafeTargetPath(targetDir, oldItem.Key);
                            if (!File.Exists(oldFullPath))
                                continue;

                            string diskHash = ComputeFileSha256(oldFullPath);
                            if (string.Equals(diskHash, oldItem.Value, StringComparison.OrdinalIgnoreCase))
                            {
                                File.SetAttributes(oldFullPath, FileAttributes.Normal);
                                File.Delete(oldFullPath);
                                PruneEmptyParentDirectories(Path.GetDirectoryName(oldFullPath), targetDir);
                                summary.RemovedObsoleteFiles++;
                            }
                            else
                            {
                                summary.PreservedModifiedFiles++;
                            }
                        }
                        catch
                        {
                            // Ignore stray read locks on deprecated files; new version is already 100% intact.
                        }
                    }
                }

                PurgeStaleSetupTrashFiles(targetDir);

                ReportProgress(onProgress, "正在配置快捷方式与卸载登记…", 94);
                WriteUninstallRegistry(targetDir, (int)Math.Min(int.MaxValue, summary.EstimatedSizeKB));

                string mainExePath = Path.Combine(targetDir, "HuahuaToolbox.exe");
                string uninstExePath = Path.Combine(targetDir, "Uninstall.exe");

                string cutExePath = Path.Combine(targetDir, "HuahuaCut.exe");
                string canvasExePath = Path.Combine(targetDir, CanvasLauncherFileName);
                CleanupObsoleteStandaloneShortcutsAndLaunchers(targetDir);

                if (createDesktopShortcut)
                {
                    string desktopDir = Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory);
                    if (!string.IsNullOrEmpty(desktopDir))
                    {
                        CreateShortcut(
                            Path.Combine(desktopDir, ShortcutDisplayName + ".lnk"),
                            mainExePath,
                            targetDir,
                            mainExePath,
                            "启动 花花工具箱（本机与云端双模创作工作台）");
                        if (File.Exists(cutExePath)) CreateShortcut(Path.Combine(desktopDir, "花花剪辑.lnk"), cutExePath, targetDir, cutExePath, "打开花花剪辑");
                        if (File.Exists(canvasExePath)) CreateShortcut(Path.Combine(desktopDir, "花花画布.lnk"), canvasExePath, targetDir, canvasExePath, "打开花花画布");
                    }
                }

                if (createStartMenuShortcut)
                {
                    string programsDir = Environment.GetFolderPath(Environment.SpecialFolder.Programs);
                    if (!string.IsNullOrEmpty(programsDir))
                    {
                        string groupDir = Path.Combine(programsDir, ShortcutDisplayName);
                        Directory.CreateDirectory(groupDir);
                        if (File.Exists(cutExePath)) CreateShortcut(Path.Combine(groupDir, "花花剪辑.lnk"), cutExePath, targetDir, cutExePath, "打开花花剪辑");
                        if (File.Exists(canvasExePath)) CreateShortcut(Path.Combine(groupDir, "花花画布.lnk"), canvasExePath, targetDir, canvasExePath, "打开花花画布");
                        CreateShortcut(
                            Path.Combine(groupDir, ShortcutDisplayName + ".lnk"),
                            mainExePath,
                            targetDir,
                            mainExePath,
                            "启动 花花工具箱");
                        CreateShortcut(
                            Path.Combine(groupDir, "卸载 " + ShortcutDisplayName + ".lnk"),
                            uninstExePath,
                            targetDir,
                            uninstExePath,
                            "安全卸载 花花工具箱（保留个人数据）");
                    }
                }

                ReportProgress(onProgress, "正在准备下次差量更新…", 98);
                KeepVerifiedUpdateBase();
                ReportProgress(onProgress, "安装完成，花花工具箱 已准备就绪！", 100);
                return summary;
            }
        }

        // In-app upgrades already have the package. A manual install can seed
        // the same private updater cache when there is sufficient free space.
        // Never touch a user's original download or any unmarked files.
        private static void KeepVerifiedUpdateBase()
        {
            string temporary = null;
            try
            {
                string data = Path.GetDirectoryName(GetRuntimeInstallQueuePath());
                string dir = Path.Combine(data, "updater", "downloads");
                Directory.CreateDirectory(dir);
                if ((File.GetAttributes(dir) & FileAttributes.ReparsePoint) != 0) return;
                string source = Assembly.GetExecutingAssembly().Location;
                string version = Assembly.GetExecutingAssembly().GetName().Version.ToString(3);
                const string prefix = "HuahuaToolbox-Setup-";
                const string marker = ".delta-base";
                string current = Path.Combine(dir, prefix + version + ".exe");
                if (!File.Exists(current))
                {
                    var drive = new DriveInfo(Path.GetPathRoot(Path.GetFullPath(current)));
                    if (drive.AvailableFreeSpace < new FileInfo(source).Length + (2L << 30)) return;
                    temporary = current + "." + Guid.NewGuid().ToString("N") + ".tmp";
                    File.Copy(source, temporary, false);
                    File.Move(temporary, current);
                    temporary = null;
                }
                if ((File.GetAttributes(current) & FileAttributes.ReparsePoint) != 0) return;
                string sha = ComputeFileSha256(current);
                if (!string.Equals(Path.GetFullPath(current), Path.GetFullPath(source), StringComparison.OrdinalIgnoreCase)
                    && !string.Equals(ComputeFileSha256(source), sha, StringComparison.OrdinalIgnoreCase)) return;
                if (!File.Exists(current + marker))
                {
                    using (var stream = new FileStream(current + marker, FileMode.CreateNew, FileAccess.Write))
                    using (var writer = new StreamWriter(stream)) writer.Write(sha);
                }
                // Preserve the most recent rollback package and any modified
                // or unmanaged file. Only our hash-marked cache is eligible.
                var previous = new List<FileInfo>();
                foreach (FileInfo note in new DirectoryInfo(dir).GetFiles(prefix + "*.exe" + marker))
                {
                    if ((note.Attributes & FileAttributes.ReparsePoint) != 0 || note.Length > 128) continue;
                    if (string.Equals(note.FullName, current + marker, StringComparison.OrdinalIgnoreCase)) continue;
                    string suffix = ".exe" + marker;
                    if (!note.Name.StartsWith(prefix, StringComparison.Ordinal) || !note.Name.EndsWith(suffix, StringComparison.Ordinal)) continue;
                    Version ver;
                    if (!Version.TryParse(note.Name.Substring(prefix.Length, note.Name.Length - prefix.Length - suffix.Length), out ver)
                        || ver >= Assembly.GetExecutingAssembly().GetName().Version) continue;
                    previous.Add(note);
                }
                previous.Sort((a, b) => b.LastWriteTimeUtc.CompareTo(a.LastWriteTimeUtc));
                for (int i = 1; i < previous.Count; i++)
                {
                    string note = previous[i].FullName;
                    string package = note.Substring(0, note.Length - marker.Length);
                    if (!File.Exists(package) || (File.GetAttributes(package) & FileAttributes.ReparsePoint) != 0) continue;
                    if (string.Equals(package, source, StringComparison.OrdinalIgnoreCase)) continue;
                    if (!string.Equals(ComputeFileSha256(package), File.ReadAllText(note), StringComparison.OrdinalIgnoreCase)) continue;
                    File.Delete(package);
                    File.Delete(note);
                }
            }
            catch { /* Optional cache. A full update remains available. */ }
            finally { if (temporary != null) { try { File.Delete(temporary); } catch { } } }
        }

        private static void CleanupObsoleteStandaloneShortcutsAndLaunchers(string targetDir)
        {
            string[] obsoleteLaunchers = new string[] { "HuahuaCanvas.exe", "HuahuaYingce.exe", "HuahuaEdit.exe" };
            if (!string.IsNullOrEmpty(targetDir))
            {
                for (int i = 0; i < obsoleteLaunchers.Length; i++)
                {
                    string p = Path.Combine(targetDir, obsoleteLaunchers[i]);
                    try
                    {
                        if (File.Exists(p))
                        {
                            File.SetAttributes(p, FileAttributes.Normal);
                            File.Delete(p);
                        }
                    }
                    catch { }
                }
            }

            // 「花花画布.lnk」从 HC-05 起重新启用（指向 花花画布.exe），不再当作旧快捷方式删除。
            string[] obsoleteShortcuts = new string[] { "花花影策.lnk", "影策画布.lnk" };
            string[] shortcutFolders = new string[]
            {
                Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory),
                Environment.GetFolderPath(Environment.SpecialFolder.CommonDesktopDirectory),
                string.IsNullOrEmpty(Environment.GetFolderPath(Environment.SpecialFolder.Programs))
                    ? ""
                    : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Programs), ShortcutDisplayName)
            };

            for (int d = 0; d < shortcutFolders.Length; d++)
            {
                string dir = shortcutFolders[d];
                if (string.IsNullOrEmpty(dir) || !Directory.Exists(dir)) continue;
                for (int s = 0; s < obsoleteShortcuts.Length; s++)
                {
                    string lnk = Path.Combine(dir, obsoleteShortcuts[s]);
                    try
                    {
                        if (File.Exists(lnk))
                        {
                            File.SetAttributes(lnk, FileAttributes.Normal);
                            File.Delete(lnk);
                        }
                    }
                    catch { }
                }
            }
        }

        private static void WriteUninstallRegistry(string targetDir, int estimatedSizeKB)
        {
            using (RegistryKey key = Registry.CurrentUser.CreateSubKey(UninstallRegSubKey))
            {
                if (key == null) return;
                string mainExe = Path.Combine(targetDir, "HuahuaToolbox.exe");
                string uninstallExe = Path.Combine(targetDir, "Uninstall.exe");

                key.SetValue("DisplayName", ShortcutDisplayName, RegistryValueKind.String);
                key.SetValue("DisplayVersion", "6.9.31", RegistryValueKind.String);
                key.SetValue("Publisher", "Huahua Studio", RegistryValueKind.String);
                key.SetValue("InstallLocation", targetDir, RegistryValueKind.String);
                key.SetValue("DisplayIcon", mainExe, RegistryValueKind.String);
                key.SetValue("UninstallString", "\"" + uninstallExe + "\"", RegistryValueKind.String);
                key.SetValue("QuietUninstallString", "\"" + uninstallExe + "\" --silent", RegistryValueKind.String);
                key.SetValue("EstimatedSize", estimatedSizeKB, RegistryValueKind.DWord);
                key.SetValue("NoModify", 1, RegistryValueKind.DWord);
                key.SetValue("NoRepair", 1, RegistryValueKind.DWord);
                key.SetValue("InstallDate", DateTime.Now.ToString("yyyyMMdd", CultureInfo.InvariantCulture), RegistryValueKind.String);
            }
        }

        private static void CreateShortcut(string lnkPath, string targetExe, string workDir, string iconPath, string description)
        {
            Type shellType = Type.GetTypeFromProgID("WScript.Shell");
            if (shellType == null) return;
            object shell = null;
            object shortcut = null;
            try
            {
                shell = Activator.CreateInstance(shellType);
                shortcut = shellType.InvokeMember("CreateShortcut", BindingFlags.InvokeMethod, null, shell, new object[] { lnkPath });
                if (shortcut == null) return;
                Type scType = shortcut.GetType();
                scType.InvokeMember("TargetPath", BindingFlags.SetProperty, null, shortcut, new object[] { targetExe });
                scType.InvokeMember("WorkingDirectory", BindingFlags.SetProperty, null, shortcut, new object[] { workDir });
                if (!string.IsNullOrEmpty(iconPath))
                    scType.InvokeMember("IconLocation", BindingFlags.SetProperty, null, shortcut, new object[] { iconPath + ",0" });
                if (!string.IsNullOrEmpty(description))
                    scType.InvokeMember("Description", BindingFlags.SetProperty, null, shortcut, new object[] { description });
                scType.InvokeMember("Save", BindingFlags.InvokeMethod, null, shortcut, null);
            }
            finally
            {
                if (shortcut != null && Marshal.IsComObject(shortcut))
                    Marshal.FinalReleaseComObject(shortcut);
                if (shell != null && Marshal.IsComObject(shell))
                    Marshal.FinalReleaseComObject(shell);
            }
        }

        internal static Dictionary<string, string> ParseManifestText(string content)
        {
            var dict = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
            if (string.IsNullOrWhiteSpace(content)) return dict;

            string[] lines = content.Split(new[] { '\r', '\n' }, StringSplitOptions.RemoveEmptyEntries);
            foreach (string rawLine in lines)
            {
                string line = rawLine.Trim();
                if (line.Length == 0 || line.StartsWith("#", StringComparison.Ordinal))
                    continue;

                if (line.Length < 66)
                    throw new InvalidDataException("受管清单格式异常: " + line);

                string hashPart = line.Substring(0, 64);
                for (int i = 0; i < 64; i++)
                {
                    char c = hashPart[i];
                    bool isHex = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F');
                    if (!isHex)
                        throw new InvalidDataException("受管清单包含非法 SHA-256 哈希值: " + hashPart);
                }

                string rest = line.Substring(64).TrimStart(' ', '\t');
                if (rest.StartsWith("*", StringComparison.Ordinal))
                    rest = rest.Substring(1);

                string normPath = NormalizeRelativePath(rest);
                dict[normPath] = hashPart.ToLowerInvariant();
            }
            return dict;
        }

        internal static string NormalizeRelativePath(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath))
                throw new InvalidDataException("受管清单包含空文件路径。");

            string norm = rawPath.Trim().Replace('\\', '/').TrimStart('/');
            if (norm.Length == 0 || norm.Contains(":"))
                throw new InvalidDataException("非法受管文件路径: " + rawPath);

            string[] segments = norm.Split('/');
            var clean = new List<string>(segments.Length);
            foreach (string seg in segments)
            {
                if (seg.Length == 0 || seg == ".")
                    throw new InvalidDataException("非法路径段: " + rawPath);
                if (seg == "..")
                    throw new InvalidDataException("禁止目录穿越路径: " + rawPath);
                clean.Add(seg);
            }
            return string.Join("/", clean.ToArray());
        }

        internal static string ResolveSafeTargetPath(string targetRoot, string normalizedRelPath)
        {
            string rootFull = Path.GetFullPath(targetRoot);
            if (!rootFull.EndsWith(Path.DirectorySeparatorChar.ToString(), StringComparison.Ordinal))
                rootFull += Path.DirectorySeparatorChar;

            string combined = Path.GetFullPath(Path.Combine(rootFull, normalizedRelPath.Replace('/', Path.DirectorySeparatorChar)));
            if (!combined.StartsWith(rootFull, StringComparison.OrdinalIgnoreCase))
                throw new InvalidDataException("拒绝越界写入路径: " + normalizedRelPath);

            return combined;
        }

        internal static string ComputeFileSha256(string filePath)
        {
            using (FileStream fs = File.OpenRead(filePath))
            {
                return ComputeStreamSha256(fs);
            }
        }

        internal static string ComputeStreamSha256(Stream stream)
        {
            using (SHA256 sha = SHA256.Create())
            {
                byte[] hash = sha.ComputeHash(stream);
                var sb = new StringBuilder(64);
                for (int i = 0; i < hash.Length; i++)
                {
                    sb.Append(hash[i].ToString("x2", CultureInfo.InvariantCulture));
                }
                return sb.ToString();
            }
        }

        private static void PruneEmptyParentDirectories(string startDir, string stopAtRoot)
        {
            string rootNorm = Path.GetFullPath(stopAtRoot).TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar);
            string cur = startDir;
            while (!string.IsNullOrEmpty(cur))
            {
                string curNorm = Path.GetFullPath(cur).TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar);
                if (string.Equals(curNorm, rootNorm, StringComparison.OrdinalIgnoreCase))
                    break;
                if (!curNorm.StartsWith(rootNorm + Path.DirectorySeparatorChar, StringComparison.OrdinalIgnoreCase))
                    break;

                try
                {
                    if (Directory.Exists(curNorm) && Directory.GetFileSystemEntries(curNorm).Length == 0)
                    {
                        Directory.Delete(curNorm, false);
                        cur = Path.GetDirectoryName(curNorm);
                    }
                    else
                    {
                        break;
                    }
                }
                catch
                {
                    break;
                }
            }
        }

        private static int GetInstallOrderPriority(string normRelPath)
        {
            if (string.IsNullOrEmpty(normRelPath)) return 0;
            if (string.Equals(normRelPath, "ui/index.html", StringComparison.OrdinalIgnoreCase)) return 30;
            if (string.Equals(normRelPath, "ui/app.js", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(normRelPath, "ui/app.css", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(normRelPath, "ui/m8.js", StringComparison.OrdinalIgnoreCase) ||
                string.Equals(normRelPath, "ui/m10_overseas.js", StringComparison.OrdinalIgnoreCase))
            {
                return 20;
            }
            if (normRelPath.StartsWith("ui/chunks/", StringComparison.OrdinalIgnoreCase)) return 5;
            return 10;
        }

        private static void PurgeStaleSetupTrashFiles(string targetDir)
        {
            try
            {
                if (string.IsNullOrWhiteSpace(targetDir) || !Directory.Exists(targetDir)) return;
                foreach (string oldTrash in Directory.GetFiles(targetDir, "*.setup.old.*", SearchOption.AllDirectories))
                {
                    try
                    {
                        File.SetAttributes(oldTrash, FileAttributes.Normal);
                        File.Delete(oldTrash);
                    }
                    catch { }
                }
                foreach (string oldTmp in Directory.GetFiles(targetDir, "*.setup.tmp", SearchOption.AllDirectories))
                {
                    try
                    {
                        File.SetAttributes(oldTmp, FileAttributes.Normal);
                        File.Delete(oldTmp);
                    }
                    catch { }
                }
            }
            catch { }
        }

        private static void ClearStaleWebView2HttpCache()
        {
            // Wipe ONLY transient HTTP/JS Code Cache & Service Worker script caches inside
            // %LOCALAPPDATA%\HuahuaToolboxV6\webview-profile while strictly preserving
            // Local Storage, Cookies, IndexedDB, and user preferences!
            try
            {
                string wvBase = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolboxV6",
                    "webview-profile");
                string[] profileRoots = new[]
                {
                    Path.Combine(wvBase, "EBWebView", "Default"),
                    Path.Combine(wvBase, "Default")
                };
                foreach (string profileRoot in profileRoots)
                {
                    if (!Directory.Exists(profileRoot)) continue;
                    string[] cacheFolders = new[]
                    {
                        Path.Combine(profileRoot, "Cache"),
                        Path.Combine(profileRoot, "Code Cache"),
                        Path.Combine(profileRoot, "GPUCache"),
                        Path.Combine(profileRoot, "DawnCache"),
                        Path.Combine(profileRoot, "Network", "Cache"),
                        Path.Combine(profileRoot, "Service Worker", "CacheStorage"),
                        Path.Combine(profileRoot, "Service Worker", "ScriptCache")
                    };
                    foreach (string cf in cacheFolders)
                    {
                        try
                        {
                            if (Directory.Exists(cf))
                            {
                                Directory.Delete(cf, true);
                            }
                        }
                        catch { }
                    }
                }
            }
            catch { }
        }

        // Commit only when every changed file and the new manifest are on disk.
        internal sealed class InstallTransaction : IDisposable
        {
            private readonly string folder;
            private readonly List<KeyValuePair<string,string>> saved = new List<KeyValuePair<string,string>>();
            private bool committed;

            internal InstallTransaction(string target)
            {
                folder = Path.Combine(target, ".install-recovery-" + Guid.NewGuid().ToString("N"));
                Directory.CreateDirectory(folder);
            }

            internal void Save(string target)
            {
                string backup = null;
                if (File.Exists(target))
                {
                    if ((File.GetAttributes(target) & FileAttributes.ReparsePoint) != 0)
                        throw new IOException("安装目标不能是链接");
                    backup = Path.Combine(folder, saved.Count.ToString(CultureInfo.InvariantCulture));
                    File.Copy(target, backup);
                    if (ComputeFileSha256(backup) != ComputeFileSha256(target))
                        throw new IOException("旧文件备份校验失败");
                }
                File.AppendAllText(Path.Combine(folder, "paths.txt"), (backup ?? "-") + "\t" + target + Environment.NewLine);
                saved.Add(new KeyValuePair<string,string>(target, backup));
            }

            internal void Commit() { committed = true; }

            public void Dispose()
            {
                var errors = new List<Exception>();
                if (!committed)
                {
                    for (int i = saved.Count - 1; i >= 0; i--)
                    {
                        var file = saved[i];
                        try
                        {
                            if (file.Value == null) File.Delete(file.Key);
                            else if (!File.Exists(file.Key) || ComputeFileSha256(file.Value) != ComputeFileSha256(file.Key))
                            {
                                File.Copy(file.Value, file.Key, true);
                                if (ComputeFileSha256(file.Value) != ComputeFileSha256(file.Key))
                                    throw new IOException("恢复校验失败");
                            }
                        }
                        catch (Exception e) { errors.Add(e); }
                    }
                }
                if (errors.Count != 0)
                    throw new AggregateException("恢复未完成，已保留备份和清单：" + folder, errors);
                try { Directory.Delete(folder, true); } catch (IOException) { } catch (UnauthorizedAccessException) { }
            }
        }

        private static void ReplaceDiskFileWithRetry(string tmpDest, string fullDest, string targetDir)
        {
            Exception lastErr = null;
            for (int attempt = 0; attempt < 12; attempt++)
            {
                try
                {
                    if (File.Exists(fullDest))
                    {
                        File.SetAttributes(fullDest, FileAttributes.Normal);
                        File.Delete(fullDest);
                    }
                    File.Move(tmpDest, fullDest);
                    return;
                }
                catch (Exception ex)
                {
                    lastErr = ex;
                    if (!string.IsNullOrWhiteSpace(targetDir) && (attempt == 1 || attempt == 4 || attempt == 8))
                    {
                        try { StopProcessesInDirectory(targetDir); } catch { }
                    }

                    // Windows NTFS in-use executable/DLL rename fallback:
                    // Even when Windows Defender or Explorer temporarily maps an .exe/.dll image section,
                    // renaming the existing directory entry to .setup.old.<id> succeeds and frees fullDest immediately!
                    if (attempt >= 1)
                    {
                        string trashPath = fullDest + ".setup.old." + Guid.NewGuid().ToString("N").Substring(0, 8);
                        try
                        {
                            if (File.Exists(fullDest))
                            {
                                try { File.SetAttributes(fullDest, FileAttributes.Normal); } catch { }
                                File.Move(fullDest, trashPath);
                            }
                            File.Move(tmpDest, fullDest);
                            try { File.Delete(trashPath); } catch { }
                            return;
                        }
                        catch
                        {
                            // If rename failed because fullDest wasn't moved yet, keep retrying after backoff.
                            if (!File.Exists(fullDest) && File.Exists(trashPath) && File.Exists(tmpDest))
                            {
                                try
                                {
                                    File.Move(tmpDest, fullDest);
                                    try { File.Delete(trashPath); } catch { }
                                    return;
                                }
                                catch
                                {
                                    try { File.Move(trashPath, fullDest); } catch { }
                                }
                            }
                        }
                    }

                    if (attempt < 11)
                    {
                        Thread.Sleep(150 * Math.Min(5, attempt + 1));
                    }
                }
            }
            if (lastErr != null)
            {
                throw lastErr;
            }
        }

        private static void ForceKillProcessTree(int pid)
        {
            if (pid <= 0 || pid == Process.GetCurrentProcess().Id) return;
            try
            {
                var psi = new ProcessStartInfo("taskkill.exe", "/F /T /PID " + pid.ToString(CultureInfo.InvariantCulture))
                {
                    CreateNoWindow = true,
                    UseShellExecute = false,
                    WindowStyle = ProcessWindowStyle.Hidden
                };
                using (Process tk = Process.Start(psi))
                {
                    if (tk != null) tk.WaitForExit(2500);
                }
            }
            catch { }
            try
            {
                using (Process p = Process.GetProcessById(pid))
                {
                    if (!p.HasExited)
                    {
                        p.Kill();
                        p.WaitForExit(1500);
                    }
                }
            }
            catch { }
        }

        internal static void WaitForTargetProcessExit(int waitPid, string targetDir, Action<string, int> onProgress)
        {
            if (waitPid > 0 && waitPid != Process.GetCurrentProcess().Id)
            {
                ReportProgress(onProgress, "正在关闭旧版窗口…", 4);
                const int gracefulWaitMs = 3600;
                const int pollMs = 200;
                int waitedMs = 0;
                bool stillRunning = false;

                while (waitedMs < gracefulWaitMs)
                {
                    stillRunning = false;
                    try
                    {
                        using (Process targetProc = Process.GetProcessById(waitPid))
                        {
                            stillRunning = !targetProc.HasExited;
                        }
                    }
                    catch
                    {
                        stillRunning = false;
                    }

                    if (!stillRunning)
                        break;

                    Thread.Sleep(pollMs);
                    waitedMs += pollMs;
                    int waitPct = 4 + Math.Min(8, (waitedMs * 8) / gracefulWaitMs);
                    ReportProgress(onProgress, "正在关闭旧版窗口…", waitPct);
                }

                if (stillRunning)
                {
                    ForceKillProcessTree(waitPid);
                }

                Thread.Sleep(250);
            }

            if (!string.IsNullOrWhiteSpace(targetDir))
            {
                WaitOrStopCoreEngineInDirectory(targetDir, onProgress);
                StopProcessesInDirectory(targetDir);
            }
        }

        // core-engine 及其拉起的花花画布引擎（tools\yingce-engine\yingce-engine.exe，HC-05）：
        // 覆盖文件前都要等它们退出，否则 yingce-engine.exe / node.exe 被占用会导致更新失败。
        private static Process[] GetEngineProcesses()
        {
            var list = new List<Process>();
            foreach (string name in new string[] { "core-engine", "yingce-engine" })
            {
                try { list.AddRange(Process.GetProcessesByName(name)); } catch { }
            }
            return list.ToArray();
        }

        private static void WaitOrStopCoreEngineInDirectory(string targetDir, Action<string, int> onProgress)
        {
            string prefix;
            try
            {
                prefix = Path.GetFullPath(targetDir.Trim()).TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar) + Path.DirectorySeparatorChar;
            }
            catch
            {
                return;
            }

            int selfPid = Process.GetCurrentProcess().Id;
            for (int waitRound = 0; waitRound < 8; waitRound++)
            {
                bool anyInDir = false;
                try
                {
                    foreach (Process p in GetEngineProcesses())
                    {
                        using (p)
                        {
                            try
                            {
                                if (p.Id == selfPid || p.HasExited) continue;
                                string exePath = NativeWin32.TryGetProcessImagePath(p.Id);
                                if (string.IsNullOrEmpty(exePath))
                                {
                                    try { exePath = p.MainModule != null ? p.MainModule.FileName : ""; } catch { }
                                }
                                if (!string.IsNullOrEmpty(exePath) &&
                                    Path.GetFullPath(exePath).StartsWith(prefix, StringComparison.OrdinalIgnoreCase))
                                {
                                    anyInDir = true;
                                }
                            }
                            catch { }
                        }
                    }
                }
                catch { }

                if (!anyInDir) return;
                Thread.Sleep(180);
            }

            ReportProgress(onProgress, "正在释放后台服务与插件句柄…", 13);
            StopProcessesInDirectory(targetDir);
        }

        internal static string GetRuntimeInstallQueuePath()
        {
            return Path.Combine(
                string.IsNullOrWhiteSpace(Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR"))
                ? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolboxV6")
                : Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR").Trim(), "data", "runtime-install-queue.json");
        }

        private static string EscapeJson(string raw)
        {
            if (string.IsNullOrEmpty(raw)) return "";
            var sb = new StringBuilder(raw.Length + 8);
            for (int i = 0; i < raw.Length; i++)
            {
                char ch = raw[i];
                switch (ch)
                {
                    case '\\': sb.Append("\\\\"); break;
                    case '"': sb.Append("\\\""); break;
                    case '\r': sb.Append("\\r"); break;
                    case '\n': sb.Append("\\n"); break;
                    case '\t': sb.Append("\\t"); break;
                    default:
                        if (ch < 0x20)
                        {
                            sb.Append("\\u");
                            sb.Append(((int)ch).ToString("x4", CultureInfo.InvariantCulture));
                        }
                        else
                        {
                            sb.Append(ch);
                        }
                        break;
                }
            }
            return sb.ToString();
        }

        internal static string SaveRuntimeInstallQueue(string[] componentKeys, string[] componentLabels)
        {
            string queuePath = GetRuntimeInstallQueuePath();
            try
            {
                string dir = Path.GetDirectoryName(queuePath);
                if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);

                var sb = new StringBuilder(512);
                sb.Append("{\n");
                sb.Append("  \"version\": 1,\n");
                sb.Append("  \"createdBy\": \"HuahuaToolbox-Setup\",\n");
                sb.Append("  \"createdAt\": \"").Append(EscapeJson(DateTime.UtcNow.ToString("o", CultureInfo.InvariantCulture))).Append("\",\n");
                bool hasAny = componentKeys != null && componentKeys.Length > 0;
                sb.Append("  \"autoPrompt\": ").Append(hasAny ? "true" : "false").Append(",\n");
                sb.Append("  \"components\": [");
                if (componentKeys != null)
                {
                    for (int i = 0; i < componentKeys.Length; i++)
                    {
                        if (i > 0) sb.Append(", ");
                        sb.Append("\"").Append(EscapeJson(componentKeys[i])).Append("\"");
                    }
                }
                sb.Append("],\n");
                sb.Append("  \"selectedLabels\": [");
                if (componentLabels != null)
                {
                    for (int i = 0; i < componentLabels.Length; i++)
                    {
                        if (i > 0) sb.Append(", ");
                        sb.Append("\"").Append(EscapeJson(componentLabels[i])).Append("\"");
                    }
                }
                sb.Append("]\n");
                sb.Append("}\n");

                File.WriteAllText(queuePath, sb.ToString(), new UTF8Encoding(false));
            }
            catch (Exception ex)
            {
                throw new IOException("无法保存安装选项 " + ex.Message, ex);
            }
            return queuePath;
        }

        internal static void RelaunchInstalledApp(string targetDir)
        {
            RelaunchInstalledApp(targetDir, false);
        }

        internal static void RelaunchInstalledApp(string targetDir, bool installRuntimes)
        {
            if (string.IsNullOrWhiteSpace(targetDir)) return;
            try
            {
                string fullDir = Path.GetFullPath(targetDir.Trim());
                string exe = Path.Combine(fullDir, "HuahuaToolbox.exe");
                if (File.Exists(exe))
                {
                    var psi = new ProcessStartInfo(exe)
                    {
                        WorkingDirectory = fullDir,
                        UseShellExecute = true
                    };
                    if (installRuntimes)
                    {
                        psi.Arguments = "--install-runtimes";
                    }
                    Process.Start(psi);
                }
            }
            catch { }
        }

        private static void StopProcessesInDirectory(string targetDir)
        {
            if (string.IsNullOrWhiteSpace(targetDir)) return;
            string prefix;
            try
            {
                prefix = Path.GetFullPath(targetDir).TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar) + Path.DirectorySeparatorChar;
            }
            catch
            {
                return;
            }

            int selfPid = Process.GetCurrentProcess().Id;
            var pidsToKill = new List<int>();
            try
            {
                foreach (Process p in Process.GetProcesses())
                {
                    using (p)
                    {
                        try
                        {
                            int pid = p.Id;
                            if (pid <= 4 || pid == selfPid) continue;
                            string exePath = NativeWin32.TryGetProcessImagePath(pid);
                            if (string.IsNullOrEmpty(exePath))
                            {
                                try { exePath = p.MainModule != null ? p.MainModule.FileName : ""; } catch { }
                            }
                            if (!string.IsNullOrEmpty(exePath) &&
                                Path.GetFullPath(exePath).StartsWith(prefix, StringComparison.OrdinalIgnoreCase))
                            {
                                pidsToKill.Add(pid);
                            }
                        }
                        catch { }
                    }
                }
            }
            catch { }

            foreach (int pid in pidsToKill)
            {
                ForceKillProcessTree(pid);
            }
            if (pidsToKill.Count > 0)
            {
                Thread.Sleep(250);
            }
        }

        private static void ReportProgress(Action<string, int> cb, string msg, int pct)
        {
            if (cb != null) cb(msg, Math.Max(0, Math.Min(100, pct)));
        }
    }

    internal static class ThemePalette
    {
        public static readonly Color BgCanvas = Color.FromArgb(250, 246, 240);       // #FAF6F0
        public static readonly Color TitleBarBg = Color.FromArgb(245, 239, 230);     // #F5EFE6
        public static readonly Color CardBg = Color.FromArgb(255, 253, 249);         // #FFFDF9
        public static readonly Color CardBorder = Color.FromArgb(234, 224, 210);     // #EAE0D2
        public static readonly Color WindowBorder = Color.FromArgb(224, 211, 193);   // #E0D3C1
        public static readonly Color Divider = Color.FromArgb(242, 234, 223);        // #F2EADF

        public static readonly Color AmberStart = Color.FromArgb(230, 138, 46);      // #E68A2E
        public static readonly Color AmberEnd = Color.FromArgb(244, 176, 74);        // #F4B04A
        public static readonly Color AmberHoverStart = Color.FromArgb(215, 122, 32);
        public static readonly Color AmberHoverEnd = Color.FromArgb(236, 160, 52);
        public static readonly Color AmberPressStart = Color.FromArgb(196, 108, 24);
        public static readonly Color AmberPressEnd = Color.FromArgb(220, 146, 40);

        public static readonly Color ApricotSoft = Color.FromArgb(253, 242, 227);    // #FDF2E3
        public static readonly Color ApricotBorder = Color.FromArgb(243, 217, 180);  // #F3D9B4
        public static readonly Color AmberText = Color.FromArgb(176, 94, 18);        // #B05E12

        public static readonly Color GreenMain = Color.FromArgb(7, 193, 96);         // #07C160
        public static readonly Color GreenBright = Color.FromArgb(42, 212, 122);
        public static readonly Color GreenSoft = Color.FromArgb(234, 249, 240);      // #EAF9F0
        public static readonly Color GreenBorder = Color.FromArgb(196, 235, 212);
        public static readonly Color GreenText = Color.FromArgb(11, 135, 70);        // #0B8746

        public static readonly Color InkPrimary = Color.FromArgb(43, 33, 24);        // #2B2118
        public static readonly Color InkBody = Color.FromArgb(62, 49, 38);
        public static readonly Color InkSecondary = Color.FromArgb(123, 104, 87);    // #7B6857
        public static readonly Color InkMuted = Color.FromArgb(164, 147, 130);

        public static readonly Color TrackBg = Color.FromArgb(239, 230, 216);        // #EFE6D8
        public static readonly Color HoverSoft = Color.FromArgb(238, 228, 214);
        public static readonly Color CloseHoverBg = Color.FromArgb(224, 82, 70);
    }

    internal static class GdiKit
    {
        public static GraphicsPath RoundedRect(RectangleF rect, float radius)
        {
            var path = new GraphicsPath();
            float r = Math.Max(0.5f, Math.Min(radius, Math.Min(rect.Width, rect.Height) / 2f));
            float d = r * 2f;
            path.AddArc(rect.X, rect.Y, d, d, 180f, 90f);
            path.AddArc(rect.Right - d, rect.Y, d, d, 270f, 90f);
            path.AddArc(rect.Right - d, rect.Bottom - d, d, d, 0f, 90f);
            path.AddArc(rect.X, rect.Bottom - d, d, d, 90f, 90f);
            path.CloseFigure();
            return path;
        }

        public static void ConfigureHighQuality(Graphics g)
        {
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.PixelOffsetMode = PixelOffsetMode.HighQuality;
            g.InterpolationMode = InterpolationMode.HighQualityBicubic;
            g.CompositingQuality = CompositingQuality.HighQuality;
            g.TextRenderingHint = TextRenderingHint.ClearTypeGridFit;
        }

        public static Bitmap LoadEmbeddedBitmap(string resourceName)
        {
            try
            {
                Assembly asm = Assembly.GetExecutingAssembly();
                using (Stream s = asm.GetManifestResourceStream(resourceName))
                {
                    if (s == null) return null;
                    using (Image raw = Image.FromStream(s))
                    {
                        var bmp = new Bitmap(raw.Width, raw.Height, PixelFormat.Format32bppPArgb);
                        using (Graphics g = Graphics.FromImage(bmp))
                        {
                            g.CompositingMode = CompositingMode.SourceCopy;
                            g.InterpolationMode = InterpolationMode.HighQualityBicubic;
                            g.DrawImage(raw, 0, 0, raw.Width, raw.Height);
                        }
                        return bmp;
                    }
                }
            }
            catch
            {
                return null;
            }
        }

        public static void DrawRoundedImage(Graphics g, Image img, RectangleF dest, float radius)
        {
            GraphicsState state = g.Save();
            try
            {
                using (GraphicsPath clip = RoundedRect(dest, radius))
                {
                    g.SetClip(clip, CombineMode.Intersect);
                    g.InterpolationMode = InterpolationMode.HighQualityBicubic;
                    g.DrawImage(img, dest);
                }
            }
            finally
            {
                g.Restore(state);
            }
        }

        public static void DrawCheckGlyph(Graphics g, RectangleF box, Color color, float strokeWidth)
        {
            using (var pen = new Pen(color, strokeWidth))
            {
                pen.StartCap = LineCap.Round;
                pen.EndCap = LineCap.Round;
                pen.LineJoin = LineJoin.Round;
                float x = box.X;
                float y = box.Y;
                float w = box.Width;
                float h = box.Height;
                PointF[] pts = new PointF[]
                {
                    new PointF(x + w * 0.20f, y + h * 0.54f),
                    new PointF(x + w * 0.42f, y + h * 0.76f),
                    new PointF(x + w * 0.82f, y + h * 0.28f)
                };
                g.DrawLines(pen, pts);
            }
        }

        public static void DrawPawGlyph(Graphics g, RectangleF box, Color color)
        {
            using (var brush = new SolidBrush(color))
            {
                float x = box.X;
                float y = box.Y;
                float w = box.Width;
                float h = box.Height;
                g.FillEllipse(brush, x + w * 0.24f, y + h * 0.46f, w * 0.52f, h * 0.42f);
                g.FillEllipse(brush, x + w * 0.10f, y + h * 0.24f, w * 0.22f, h * 0.26f);
                g.FillEllipse(brush, x + w * 0.30f, y + h * 0.08f, w * 0.20f, h * 0.26f);
                g.FillEllipse(brush, x + w * 0.52f, y + h * 0.08f, w * 0.20f, h * 0.26f);
                g.FillEllipse(brush, x + w * 0.70f, y + h * 0.24f, w * 0.22f, h * 0.26f);
            }
        }

        public static void DrawFallbackKitten(Graphics g, RectangleF rect, bool darkNightBackdrop, bool withStarOrWave)
        {
            GraphicsState st = g.Save();
            try
            {
                float r = rect.Width * 0.20f;
                using (GraphicsPath clip = RoundedRect(rect, r))
                {
                    g.SetClip(clip, CombineMode.Intersect);
                    if (darkNightBackdrop)
                    {
                        using (var bg = new LinearGradientBrush(rect, Color.FromArgb(46, 30, 28), Color.FromArgb(26, 17, 20), 65f))
                        {
                            g.FillRectangle(bg, rect);
                        }
                        using (var glow = new SolidBrush(Color.FromArgb(45, 244, 188, 92)))
                        {
                            g.FillEllipse(glow, rect.X + rect.Width * 0.14f, rect.Y + rect.Height * 0.12f, rect.Width * 0.72f, rect.Height * 0.72f);
                        }
                    }
                    else
                    {
                        using (var bg = new SolidBrush(ThemePalette.ApricotSoft))
                        {
                            g.FillRectangle(bg, rect);
                        }
                    }

                    float cx = rect.X + rect.Width * 0.50f;
                    float cy = rect.Y + rect.Height * 0.52f;
                    float fw = rect.Width * 0.62f;
                    float fh = rect.Height * 0.52f;

                    // Ears
                    PointF[] leftEar = new PointF[]
                    {
                        new PointF(cx - fw * 0.40f, cy - fh * 0.18f),
                        new PointF(cx - fw * 0.44f, cy - fh * 0.66f),
                        new PointF(cx - fw * 0.10f, cy - fh * 0.42f)
                    };
                    PointF[] rightEar = new PointF[]
                    {
                        new PointF(cx + fw * 0.40f, cy - fh * 0.18f),
                        new PointF(cx + fw * 0.44f, cy - fh * 0.66f),
                        new PointF(cx + fw * 0.10f, cy - fh * 0.42f)
                    };
                    using (var earBrush = new SolidBrush(Color.FromArgb(228, 152, 54)))
                    using (var innerEar = new SolidBrush(Color.FromArgb(245, 172, 180)))
                    using (var stroke = new Pen(Color.FromArgb(124, 68, 18), Math.Max(1.2f, rect.Width * 0.018f)))
                    {
                        g.FillPolygon(earBrush, leftEar);
                        g.FillPolygon(earBrush, rightEar);
                        g.DrawPolygon(stroke, leftEar);
                        g.DrawPolygon(stroke, rightEar);

                        PointF[] inL = new PointF[]
                        {
                            new PointF(cx - fw * 0.34f, cy - fh * 0.25f),
                            new PointF(cx - fw * 0.37f, cy - fh * 0.54f),
                            new PointF(cx - fw * 0.17f, cy - fh * 0.38f)
                        };
                        PointF[] inR = new PointF[]
                        {
                            new PointF(cx + fw * 0.34f, cy - fh * 0.25f),
                            new PointF(cx + fw * 0.37f, cy - fh * 0.54f),
                            new PointF(cx + fw * 0.17f, cy - fh * 0.38f)
                        };
                        g.FillPolygon(innerEar, inL);
                        g.FillPolygon(innerEar, inR);

                        // Face
                        RectangleF faceRect = new RectangleF(cx - fw * 0.5f, cy - fh * 0.5f, fw, fh);
                        using (var fur = new LinearGradientBrush(faceRect, Color.FromArgb(250, 206, 118), Color.FromArgb(228, 146, 48), 90f))
                        {
                            g.FillEllipse(fur, faceRect);
                        }
                        using (var cream = new SolidBrush(Color.FromArgb(255, 245, 224)))
                        {
                            g.FillEllipse(cream, cx - fw * 0.38f, cy + fh * 0.02f, fw * 0.76f, fh * 0.46f);
                        }
                        g.DrawEllipse(stroke, faceRect);

                        // Emerald eyes
                        float eyeR = fw * 0.125f;
                        float eyeY = cy - fh * 0.04f;
                        using (var iris = new SolidBrush(Color.FromArgb(30, 142, 86)))
                        using (var pupil = new SolidBrush(Color.FromArgb(22, 34, 28)))
                        {
                            foreach (float sign in new float[] { -1f, 1f })
                            {
                                float ex = cx + sign * fw * 0.20f;
                                g.FillEllipse(iris, ex - eyeR, eyeY - eyeR, eyeR * 2f, eyeR * 2f);
                                g.FillEllipse(pupil, ex - eyeR * 0.58f, eyeY - eyeR * 0.58f, eyeR * 1.16f, eyeR * 1.16f);
                                g.FillEllipse(Brushes.White, ex - eyeR * 0.45f, eyeY - eyeR * 0.52f, eyeR * 0.48f, eyeR * 0.48f);
                            }
                        }

                        // Pink nose & smile
                        using (var nose = new SolidBrush(Color.FromArgb(240, 124, 146)))
                        {
                            float nw = fw * 0.10f;
                            g.FillPolygon(nose, new PointF[]
                            {
                                new PointF(cx - nw * 0.5f, cy + fh * 0.12f),
                                new PointF(cx + nw * 0.5f, cy + fh * 0.12f),
                                new PointF(cx, cy + fh * 0.20f)
                            });
                        }
                        using (var mouthPen = new Pen(Color.FromArgb(116, 62, 22), Math.Max(1.1f, rect.Width * 0.016f)))
                        {
                            mouthPen.StartCap = LineCap.Round;
                            mouthPen.EndCap = LineCap.Round;
                            g.DrawArc(mouthPen, cx - fw * 0.14f, cy + fh * 0.16f, fw * 0.14f, fh * 0.14f, 10f, 160f);
                            g.DrawArc(mouthPen, cx, cy + fh * 0.16f, fw * 0.14f, fh * 0.14f, 10f, 160f);
                        }

                        if (withStarOrWave)
                        {
                            using (var starBrush = new SolidBrush(Color.FromArgb(255, 212, 92)))
                            {
                                g.FillEllipse(starBrush, cx - fw * 0.18f, cy + fh * 0.42f, fw * 0.36f, fh * 0.34f);
                            }
                        }
                    }
                }
            }
            finally
            {
                g.Restore(st);
            }
        }
    }

    internal sealed class FeatureSlide
    {
        public string IndexLabel;
        public string Tag;
        public string ShortSummary;
        public string Headline;
        public string[] Bullets;
        public string BadgeTitle;
        public string BadgeSub;
        public string TipText;
        public Color Accent;
        public Color SoftBg;
        public Color SoftBorder;
        public int VisualKind;
    }

    internal static class FeatureCatalog
    {
        public static FeatureSlide[] CreateSlides()
        {
            return new FeatureSlide[]
            {
                new FeatureSlide
                {
                    IndexLabel = "01 / 05",
                    Tag = "无限画布 · 花花画布",
                    ShortSummary = "内置完整无限画布，AI 读接口文档一键部署 105+ 模型",
                    Headline = "内置花花画布 + AI 读接口文档一键部署",
                    Bullets = new string[]
                    {
                        "内置花花画布无限画布，支持工具箱内使用与独立大窗；",
                        "粘贴 OpenAPI/cURL/接口文档由 AI 自动解析部署新模型插件，105+ 渠道一键测活；",
                        "Skill 技能库自由上传下载并一键导入画布，支持云端多人实时协作。"
                    },
                    BadgeTitle = "105+ 渠道",
                    BadgeSub = "花花画布 · AI 读文档部署",
                    TipText = "支持独立大窗与多人实时协作",
                    Accent = Color.FromArgb(230, 138, 46),
                    SoftBg = Color.FromArgb(253, 242, 227),
                    SoftBorder = Color.FromArgb(243, 216, 178),
                    VisualKind = 0
                },
                new FeatureSlide
                {
                    IndexLabel = "02 / 05",
                    Tag = "数据情报 · 剧查查同款",
                    ShortSummary = "国内外 6 大短剧榜单 + 22 类题材 + 爆款 BGM 每日采集",
                    Headline = "国内外短剧日/周/月数据方向\n+ 爆款短剧音乐每日采集",
                    Bullets = new string[]
                    {
                        "完整对齐剧查查 6 大榜单（热力/飙升/新剧/端原生/免费/海外出海榜）与 22 类题材；",
                        "多维直出总集数、单集时长、整剧时长、发布平台与承制方，一键洞察数据方向；",
                        "同步搜寻国内抖音/汽水与海外 TikTok 爆款短剧 BGM 情绪卡点，服务端每日强制定时自动汇总。"
                    },
                    BadgeTitle = "6 榜 · 22 题材",
                    BadgeSub = "国内外爆款数据与 BGM 卡点",
                    TipText = "服务端每日强制定时自动汇总",
                    Accent = Color.FromArgb(217, 107, 67),
                    SoftBg = Color.FromArgb(253, 238, 232),
                    SoftBorder = Color.FromArgb(245, 206, 190),
                    VisualKind = 1
                },
                new FeatureSlide
                {
                    IndexLabel = "03 / 05",
                    Tag = "剪辑与成片 · 自由掌控",
                    ShortSummary = "自由画幅与双行独立字幕高度，Codex 跨机即连 + 5 模式分集",
                    Headline = "自由画幅与双行独立字幕高度\n+ Codex 跨机即连 + 5 模式分集",
                    Bullets = new string[]
                    {
                        "取消强制 9:16 断行，自由选择 9:16/16:9/4:5/1:1/自定义比例；",
                        "第一行与第二行支持各自独立字体、字号与垂直高度，实时预览直出剪映 6.0.1 草稿；",
                        "Codex 对话剪辑跨机即连即回，5 种自由分集模式彻底告别死板规则。"
                    },
                    BadgeTitle = "5 模式分集",
                    BadgeSub = "自由画幅 · 双行独立字幕",
                    TipText = "实时预览直出剪映草稿",
                    Accent = Color.FromArgb(7, 193, 96),
                    SoftBg = Color.FromArgb(234, 249, 240),
                    SoftBorder = Color.FromArgb(190, 234, 208),
                    VisualKind = 2
                },
                new FeatureSlide
                {
                    IndexLabel = "04 / 05",
                    Tag = "831 与独立影音 · 原汁原味",
                    ShortSummary = "内置 831 扩展分屏浏览 + 原版花花影视 & 洛雪音乐 10 音源",
                    Headline = "831 内置 Chrome 扩展浏览器\n+ 独立原版花花影视 & 洛雪音乐",
                    Bullets = new string[]
                    {
                        "内置 WebView2 分屏浏览器直接展示原版 831 Chrome 扩展插件，剧集/剧本一键采集；",
                        "独立启动原版「花花影视」与「洛雪音乐」（10 音源管理），原汁原味不阉割；",
                        "FFmpeg / TTS / 洛雪 / LibVLC 统一运行库中心，本机有则自动链接、无则按需下载。"
                    },
                    BadgeTitle = "原汁原味",
                    BadgeSub = "831 扩展 · 花花影视 · 洛雪音乐",
                    TipText = "统一运行库中心自动链接",
                    Accent = Color.FromArgb(123, 92, 224),
                    SoftBg = Color.FromArgb(243, 238, 253),
                    SoftBorder = Color.FromArgb(215, 203, 247),
                    VisualKind = 3
                },
                new FeatureSlide
                {
                    IndexLabel = "05 / 05",
                    Tag = "个人社交 · 本机云端双模",
                    ShortSummary = "去“组”化个人好友与局域网发现，免费注册扫码登录即用",
                    Headline = "彻底去“组”化个人好友体系\n+ 局域网自动发现 + 免费注册扫码登录",
                    Bullets = new string[]
                    {
                        "支持免费注册、短信验证码登录、微信扫码绑手机与独立个人头像/好友号设置；",
                        "账号/手机号/好友号精准搜索加好友 + 局域网自动发现附近在线用户一键加好友 + 自由拉群；",
                        "本机离线微内核与云端服务器一键切换，一机一码与 SHA-256 校验安全护航。"
                    },
                    BadgeTitle = "本机 ⇄ 云端",
                    BadgeSub = "自由好友体系 · 局域网发现",
                    TipText = "一次注册 · 多端安全通用",
                    Accent = Color.FromArgb(46, 139, 230),
                    SoftBg = Color.FromArgb(234, 244, 253),
                    SoftBorder = Color.FromArgb(192, 221, 247),
                    VisualKind = 4
                }
            };
        }
    }

    internal enum WarmButtonKind
    {
        PrimaryGradient,
        SecondaryCard,
        SoftAmber,
        TitleMin,
        TitleClose
    }

    internal sealed class WarmButton : Control
    {
        private readonly WarmButtonKind kind;
        private readonly float cornerRadius;
        private bool hovered;
        private bool pressed;

        public WarmButton(WarmButtonKind buttonKind, float radiusPx)
        {
            kind = buttonKind;
            cornerRadius = radiusPx;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint |
                     ControlStyles.OptimizedDoubleBuffer | ControlStyles.SupportsTransparentBackColor |
                     ControlStyles.Selectable, true);
            BackColor = Color.Transparent;
            Cursor = Cursors.Hand;
        }

        protected override void OnMouseEnter(EventArgs e)
        {
            hovered = true;
            Invalidate();
            base.OnMouseEnter(e);
        }

        protected override void OnMouseLeave(EventArgs e)
        {
            hovered = false;
            pressed = false;
            Invalidate();
            base.OnMouseLeave(e);
        }

        protected override void OnMouseDown(MouseEventArgs e)
        {
            if (e.Button == MouseButtons.Left)
            {
                pressed = true;
                Invalidate();
            }
            base.OnMouseDown(e);
        }

        protected override void OnMouseUp(MouseEventArgs e)
        {
            pressed = false;
            Invalidate();
            base.OnMouseUp(e);
        }

        protected override void OnKeyDown(KeyEventArgs e)
        {
            if (e.KeyCode == Keys.Space || e.KeyCode == Keys.Enter)
            {
                OnClick(EventArgs.Empty);
                e.Handled = true;
            }
            base.OnKeyDown(e);
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);
            RectangleF bounds = new RectangleF(0.5f, 0.5f, Width - 1.5f, Height - 1.5f);

            if (kind == WarmButtonKind.TitleMin || kind == WarmButtonKind.TitleClose)
            {
                Color bg = Color.Transparent;
                Color glyph = ThemePalette.InkSecondary;
                if (!Enabled)
                {
                    glyph = ThemePalette.InkMuted;
                }
                else if (kind == WarmButtonKind.TitleClose)
                {
                    if (pressed) { bg = Color.FromArgb(198, 64, 54); glyph = Color.White; }
                    else if (hovered) { bg = ThemePalette.CloseHoverBg; glyph = Color.White; }
                }
                else
                {
                    if (pressed) { bg = Color.FromArgb(228, 217, 202); glyph = ThemePalette.InkPrimary; }
                    else if (hovered) { bg = ThemePalette.HoverSoft; glyph = ThemePalette.InkPrimary; }
                }

                if (bg != Color.Transparent)
                {
                    using (GraphicsPath p = GdiKit.RoundedRect(bounds, cornerRadius))
                    using (var b = new SolidBrush(bg))
                    {
                        g.FillPath(b, p);
                    }
                }

                float cx = Width / 2f;
                float cy = Height / 2f;
                float s = Math.Min(Width, Height) * 0.16f;
                using (var pen = new Pen(glyph, Math.Max(1.4f, Width * 0.048f)))
                {
                    pen.StartCap = LineCap.Round;
                    pen.EndCap = LineCap.Round;
                    if (kind == WarmButtonKind.TitleMin)
                    {
                        g.DrawLine(pen, cx - s, cy + 0.5f, cx + s, cy + 0.5f);
                    }
                    else
                    {
                        g.DrawLine(pen, cx - s, cy - s, cx + s, cy + s);
                        g.DrawLine(pen, cx + s, cy - s, cx - s, cy + s);
                    }
                }
                return;
            }

            using (GraphicsPath path = GdiKit.RoundedRect(bounds, cornerRadius))
            {
                if (kind == WarmButtonKind.PrimaryGradient)
                {
                    Color c1 = !Enabled ? Color.FromArgb(218, 204, 188)
                             : pressed ? ThemePalette.AmberPressStart
                             : hovered ? ThemePalette.AmberHoverStart
                             : ThemePalette.AmberStart;
                    Color c2 = !Enabled ? Color.FromArgb(226, 214, 200)
                             : pressed ? ThemePalette.AmberPressEnd
                             : hovered ? ThemePalette.AmberHoverEnd
                             : ThemePalette.AmberEnd;

                    using (var lg = new LinearGradientBrush(bounds, c1, c2, 12f))
                    {
                        g.FillPath(lg, path);
                    }
                    if (Enabled && !pressed)
                    {
                        using (var gloss = new Pen(Color.FromArgb(55, 255, 255, 255), 1f))
                        {
                            RectangleF inner = new RectangleF(bounds.X + 1f, bounds.Y + 1f, bounds.Width - 2f, bounds.Height - 2f);
                            using (GraphicsPath ip = GdiKit.RoundedRect(inner, Math.Max(2f, cornerRadius - 1f)))
                            {
                                g.DrawPath(gloss, ip);
                            }
                        }
                    }

                    g.TextRenderingHint = TextRenderingHint.AntiAliasGridFit;
                    using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    using (var tb = new SolidBrush(Color.White))
                    {
                        g.DrawString(Text, Font, tb, bounds, sf);
                    }
                }
                else if (kind == WarmButtonKind.SoftAmber)
                {
                    Color fill = pressed ? Color.FromArgb(245, 224, 194)
                               : hovered ? ThemePalette.ApricotSoft
                               : ThemePalette.BgCanvas;
                    Color border = hovered ? ThemePalette.AmberStart : ThemePalette.CardBorder;
                    Color fg = hovered ? ThemePalette.AmberText : ThemePalette.InkSecondary;

                    using (var b = new SolidBrush(fill)) g.FillPath(b, path);
                    using (var p = new Pen(border, 1f)) g.DrawPath(p, path);
                    using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    using (var tb = new SolidBrush(fg))
                    {
                        g.DrawString(Text, Font, tb, bounds, sf);
                    }
                }
                else
                {
                    Color fill = !Enabled ? Color.FromArgb(246, 241, 234)
                               : pressed ? Color.FromArgb(244, 235, 222)
                               : hovered ? ThemePalette.ApricotSoft
                               : ThemePalette.CardBg;
                    Color border = !Enabled ? ThemePalette.Divider
                                 : hovered ? ThemePalette.AmberStart
                                 : Color.FromArgb(222, 208, 190);
                    Color fg = !Enabled ? ThemePalette.InkMuted
                             : hovered ? ThemePalette.AmberText
                             : ThemePalette.InkPrimary;

                    using (var b = new SolidBrush(fill)) g.FillPath(b, path);
                    using (var p = new Pen(border, 1f)) g.DrawPath(p, path);
                    using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    using (var tb = new SolidBrush(fg))
                    {
                        g.DrawString(Text, Font, tb, bounds, sf);
                    }
                }
            }
        }
    }

    internal sealed class WarmCheckBox : Control
    {
        private bool isChecked = true;
        private bool hovered;
        private readonly float scale;

        public event EventHandler CheckedChanged;

        public bool Checked
        {
            get { return isChecked; }
            set
            {
                if (isChecked != value)
                {
                    isChecked = value;
                    Invalidate();
                    if (CheckedChanged != null) CheckedChanged(this, EventArgs.Empty);
                }
            }
        }

        public WarmCheckBox(float dpiScale)
        {
            scale = dpiScale;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint |
                     ControlStyles.OptimizedDoubleBuffer | ControlStyles.SupportsTransparentBackColor |
                     ControlStyles.Selectable, true);
            BackColor = Color.Transparent;
            Cursor = Cursors.Hand;
        }

        protected override void OnMouseEnter(EventArgs e) { hovered = true; Invalidate(); base.OnMouseEnter(e); }
        protected override void OnMouseLeave(EventArgs e) { hovered = false; Invalidate(); base.OnMouseLeave(e); }
        protected override void OnClick(EventArgs e) { Checked = !Checked; base.OnClick(e); }
        protected override void OnKeyDown(KeyEventArgs e)
        {
            if (e.KeyCode == Keys.Space)
            {
                Checked = !Checked;
                e.Handled = true;
            }
            base.OnKeyDown(e);
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);

            float boxSz = 17f * scale;
            float boxY = (Height - boxSz) / 2f;
            RectangleF boxRect = new RectangleF(1f, boxY, boxSz, boxSz);

            using (GraphicsPath bp = GdiKit.RoundedRect(boxRect, 4.5f * scale))
            {
                if (isChecked)
                {
                    using (var lg = new LinearGradientBrush(boxRect, ThemePalette.AmberStart, ThemePalette.AmberEnd, 35f))
                    {
                        g.FillPath(lg, bp);
                    }
                    GdiKit.DrawCheckGlyph(g, boxRect, Color.White, Math.Max(1.7f, 2.0f * scale));
                }
                else
                {
                    using (var bg = new SolidBrush(Color.White)) g.FillPath(bg, bp);
                    using (var pen = new Pen(hovered ? ThemePalette.AmberStart : Color.FromArgb(208, 194, 176), Math.Max(1.2f, 1.3f * scale)))
                    {
                        g.DrawPath(pen, bp);
                    }
                }
            }

            float textX = boxSz + 9f * scale;
            RectangleF textRect = new RectangleF(textX, 0f, Math.Max(10f, Width - textX), Height);
            using (var sf = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            using (var tb = new SolidBrush(Enabled ? ThemePalette.InkPrimary : ThemePalette.InkMuted))
            {
                g.DrawString(Text, Font, tb, textRect, sf);
            }
        }
    }

    internal sealed class RoundedInputBox : Panel
    {
        private readonly float scale;
        private readonly TextBox innerBox;
        private bool focused;

        public TextBox InnerTextBox { get { return innerBox; } }

        public RoundedInputBox(float dpiScale, Font font)
        {
            scale = dpiScale;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint | ControlStyles.OptimizedDoubleBuffer, true);
            BackColor = ThemePalette.CardBg;

            innerBox = new TextBox
            {
                BorderStyle = BorderStyle.None,
                BackColor = Color.White,
                ForeColor = ThemePalette.InkPrimary,
                Font = font
            };
            innerBox.GotFocus += delegate { focused = true; Invalidate(); };
            innerBox.LostFocus += delegate { focused = false; Invalidate(); };
            Controls.Add(innerBox);
        }

        protected override void OnLayout(LayoutEventArgs levent)
        {
            base.OnLayout(levent);
            int padX = (int)Math.Round(10 * scale);
            int h = innerBox.PreferredHeight;
            int y = Math.Max(2, (Height - h) / 2);
            innerBox.SetBounds(padX, y, Math.Max(20, Width - padX * 2), h);
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);
            RectangleF rect = new RectangleF(0.5f, 0.5f, Width - 1.5f, Height - 1.5f);
            using (GraphicsPath path = GdiKit.RoundedRect(rect, 9f * scale))
            {
                using (var fill = new SolidBrush(Color.White))
                {
                    g.FillPath(fill, path);
                }
                Color border = focused ? ThemePalette.AmberStart : Color.FromArgb(222, 208, 190);
                using (var pen = new Pen(border, focused ? Math.Max(1.4f, 1.5f * scale) : 1f))
                {
                    g.DrawPath(pen, path);
                }
            }
        }
    }

    internal sealed class SilkyProgressBar : Control
    {
        private readonly float scale;
        private float displayValue;
        private int targetValue;
        private float shimmerPos;
        private bool completed;

        public SilkyProgressBar(float dpiScale)
        {
            scale = dpiScale;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint |
                     ControlStyles.OptimizedDoubleBuffer | ControlStyles.SupportsTransparentBackColor, true);
            BackColor = Color.Transparent;
        }

        public void SetTarget(int pct, bool isDone)
        {
            targetValue = Math.Max(0, Math.Min(100, pct));
            completed = isDone;
            if (targetValue == 0) displayValue = 0f;
            Invalidate();
        }

        public int DisplayPercent
        {
            get { return (int)Math.Round(displayValue); }
        }

        public bool StepAnimation()
        {
            bool changed = false;
            float diff = targetValue - displayValue;
            if (Math.Abs(diff) > 0.15f)
            {
                displayValue += diff * 0.24f;
                if (Math.Abs(targetValue - displayValue) < 0.35f)
                    displayValue = targetValue;
                changed = true;
            }
            if (!completed && displayValue > 1f)
            {
                shimmerPos += 0.032f;
                if (shimmerPos > 1.35f) shimmerPos = -0.35f;
                changed = true;
            }
            if (changed) Invalidate();
            return changed;
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);

            RectangleF track = new RectangleF(0.5f, 0.5f, Width - 1.5f, Height - 1.5f);
            float r = track.Height / 2f;

            using (GraphicsPath trackPath = GdiKit.RoundedRect(track, r))
            {
                using (var tb = new SolidBrush(ThemePalette.TrackBg))
                {
                    g.FillPath(tb, trackPath);
                }

                float ratio = Math.Max(0f, Math.Min(1f, displayValue / 100f));
                if (ratio > 0.005f)
                {
                    float fillW = Math.Max(track.Height, track.Width * ratio);
                    RectangleF fillRect = new RectangleF(track.X, track.Y, Math.Min(track.Width, fillW), track.Height);

                    GraphicsState st = g.Save();
                    try
                    {
                        g.SetClip(trackPath, CombineMode.Intersect);
                        using (GraphicsPath fillPath = GdiKit.RoundedRect(fillRect, r))
                        {
                            Color c1 = completed ? ThemePalette.GreenMain : ThemePalette.AmberStart;
                            Color c2 = completed ? ThemePalette.GreenBright : ThemePalette.AmberEnd;
                            using (var lg = new LinearGradientBrush(fillRect, c1, c2, 0f))
                            {
                                g.FillPath(lg, fillPath);
                            }

                            if (!completed && fillRect.Width > track.Height * 1.5f)
                            {
                                float bandW = Math.Max(36f * scale, fillRect.Width * 0.26f);
                                float sx = fillRect.X + shimmerPos * fillRect.Width - bandW / 2f;
                                RectangleF sRect = new RectangleF(sx, fillRect.Y, bandW, fillRect.Height);
                                using (var sb = new LinearGradientBrush(sRect, Color.FromArgb(0, 255, 255, 255), Color.FromArgb(0, 255, 255, 255), 0f))
                                {
                                    var blend = new ColorBlend(3);
                                    blend.Positions = new float[] { 0f, 0.5f, 1f };
                                    blend.Colors = new Color[]
                                    {
                                        Color.FromArgb(0, 255, 255, 255),
                                        Color.FromArgb(95, 255, 250, 235),
                                        Color.FromArgb(0, 255, 255, 255)
                                    };
                                    sb.InterpolationColors = blend;
                                    g.SetClip(fillPath, CombineMode.Intersect);
                                    g.FillRectangle(sb, sRect);
                                }
                            }
                        }
                    }
                    finally
                    {
                        g.Restore(st);
                    }
                }
            }
        }
    }

    internal sealed class FeatureCarouselPanel : Control
    {
        private readonly float scale;
        private readonly FeatureSlide[] slides;
        private readonly Bitmap logoBmp;
        private int activeIndex;
        private RectangleF leftArrowRect;
        private RectangleF rightArrowRect;
        private RectangleF[] dotRects;
        private bool hoverLeft;
        private bool hoverRight;
        private int hoverDot = -1;

        public event EventHandler UserInteracted;

        public FeatureCarouselPanel(float dpiScale, FeatureSlide[] items, Bitmap catLogo)
        {
            scale = dpiScale;
            slides = items;
            logoBmp = catLogo;
            dotRects = new RectangleF[items.Length];
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint |
                     ControlStyles.OptimizedDoubleBuffer | ControlStyles.SupportsTransparentBackColor, true);
            BackColor = Color.Transparent;
        }

        public int ActiveIndex { get { return activeIndex; } }

        public void NextSlide(bool byUser)
        {
            activeIndex = (activeIndex + 1) % slides.Length;
            Invalidate();
            if (byUser && UserInteracted != null) UserInteracted(this, EventArgs.Empty);
        }

        public void PrevSlide(bool byUser)
        {
            activeIndex = (activeIndex - 1 + slides.Length) % slides.Length;
            Invalidate();
            if (byUser && UserInteracted != null) UserInteracted(this, EventArgs.Empty);
        }

        public void SetSlide(int idx, bool byUser)
        {
            if (idx < 0 || idx >= slides.Length) return;
            activeIndex = idx;
            Invalidate();
            if (byUser && UserInteracted != null) UserInteracted(this, EventArgs.Empty);
        }

        private void ComputeHitRegions()
        {
            float arrowSz = 36f * scale;
            float arrowY = (Height - 34f * scale - arrowSz) / 2f;
            leftArrowRect = new RectangleF(14f * scale, arrowY, arrowSz, arrowSz);
            rightArrowRect = new RectangleF(Width - 14f * scale - arrowSz, arrowY, arrowSz, arrowSz);

            float dotH = 9f * scale;
            float activeW = 28f * scale;
            float idleW = 9f * scale;
            float gap = 8f * scale;
            float totalW = activeW + (slides.Length - 1) * idleW + (slides.Length - 1) * gap;
            float startX = (Width - totalW) / 2f;
            float dotY = Height - 26f * scale;

            float curX = startX;
            for (int i = 0; i < slides.Length; i++)
            {
                float w = (i == activeIndex) ? activeW : idleW;
                // Slightly larger hit target for comfortable clicking
                dotRects[i] = new RectangleF(curX - 3f * scale, dotY - 5f * scale, w + 6f * scale, dotH + 10f * scale);
                curX += w + gap;
            }
        }

        protected override void OnMouseMove(MouseEventArgs e)
        {
            ComputeHitRegions();
            bool nLeft = leftArrowRect.Contains(e.Location);
            bool nRight = rightArrowRect.Contains(e.Location);
            int nDot = -1;
            for (int i = 0; i < dotRects.Length; i++)
            {
                if (dotRects[i].Contains(e.Location)) { nDot = i; break; }
            }
            if (nLeft != hoverLeft || nRight != hoverRight || nDot != hoverDot)
            {
                hoverLeft = nLeft;
                hoverRight = nRight;
                hoverDot = nDot;
                Cursor = (hoverLeft || hoverRight || hoverDot >= 0) ? Cursors.Hand : Cursors.Default;
                Invalidate();
            }
            base.OnMouseMove(e);
        }

        protected override void OnMouseLeave(EventArgs e)
        {
            hoverLeft = false;
            hoverRight = false;
            hoverDot = -1;
            Cursor = Cursors.Default;
            Invalidate();
            base.OnMouseLeave(e);
        }

        protected override void OnMouseClick(MouseEventArgs e)
        {
            if (e.Button != MouseButtons.Left) return;
            ComputeHitRegions();
            if (leftArrowRect.Contains(e.Location))
            {
                PrevSlide(true);
                return;
            }
            if (rightArrowRect.Contains(e.Location))
            {
                NextSlide(true);
                return;
            }
            for (int i = 0; i < dotRects.Length; i++)
            {
                if (dotRects[i].Contains(e.Location))
                {
                    SetSlide(i, true);
                    return;
                }
            }
            base.OnMouseClick(e);
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);
            ComputeHitRegions();

            FeatureSlide slide = slides[activeIndex];
            RectangleF card = new RectangleF(0.5f, 0.5f, Width - 1.5f, Height - 1.5f);

            using (GraphicsPath cp = GdiKit.RoundedRect(card, 18f * scale))
            {
                using (var bg = new SolidBrush(ThemePalette.CardBg))
                {
                    g.FillPath(bg, cp);
                }
                using (var pen = new Pen(ThemePalette.CardBorder, 1f))
                {
                    g.DrawPath(pen, cp);
                }
            }

            // Left content column
            float contentLeft = 66f * scale;
            float contentW = 456f * scale;
            float topY = 24f * scale;

            // Index badge + feature tag pill
            using (var idxFont = new Font("Microsoft YaHei UI", 11f * scale, FontStyle.Bold, GraphicsUnit.Pixel))
            using (var tagFont = new Font("Microsoft YaHei UI", 12f * scale, FontStyle.Bold, GraphicsUnit.Pixel))
            {
                float idxW = 58f * scale;
                RectangleF idxRect = new RectangleF(contentLeft, topY, idxW, 25f * scale);
                using (GraphicsPath ip = GdiKit.RoundedRect(idxRect, 12f * scale))
                using (var ib = new SolidBrush(ThemePalette.BgCanvas))
                using (var ibo = new Pen(ThemePalette.CardBorder, 1f))
                using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                using (var it = new SolidBrush(ThemePalette.InkSecondary))
                {
                    g.FillPath(ib, ip);
                    g.DrawPath(ibo, ip);
                    g.DrawString(slide.IndexLabel, idxFont, it, idxRect, sf);
                }

                SizeF tagSz = g.MeasureString(slide.Tag, tagFont);
                float tagW = tagSz.Width + 24f * scale;
                RectangleF tagRect = new RectangleF(contentLeft + idxW + 10f * scale, topY, tagW, 25f * scale);
                using (GraphicsPath tp = GdiKit.RoundedRect(tagRect, 12f * scale))
                using (var tb = new SolidBrush(slide.SoftBg))
                using (var tbo = new Pen(slide.SoftBorder, 1f))
                using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                using (var tt = new SolidBrush(slide.Accent))
                {
                    g.FillPath(tb, tp);
                    g.DrawPath(tbo, tp);
                    g.DrawString(slide.Tag, tagFont, tt, tagRect, sf);
                }
            }

            // Slide big headline
            RectangleF headRect = new RectangleF(contentLeft, topY + 36f * scale, contentW, 56f * scale);
            using (var headFont = new Font("Microsoft YaHei UI", 18.5f * scale, FontStyle.Bold, GraphicsUnit.Pixel))
            using (var hb = new SolidBrush(ThemePalette.InkPrimary))
            using (var sf = new StringFormat { Trimming = StringTrimming.EllipsisWord })
            {
                g.DrawString(slide.Headline, headFont, hb, headRect, sf);
            }

            // 3 detailed selling point bullet cards
            float bulletY = topY + 102f * scale;
            float bulletH = 60f * scale;
            float bulletGap = 9f * scale;
            using (var numFont = new Font("Microsoft YaHei UI", 11f * scale, FontStyle.Bold, GraphicsUnit.Pixel))
            using (var bodyFont = new Font("Microsoft YaHei UI", 12.2f * scale, FontStyle.Regular, GraphicsUnit.Pixel))
            {
                for (int i = 0; i < slide.Bullets.Length; i++)
                {
                    RectangleF bRect = new RectangleF(contentLeft, bulletY + i * (bulletH + bulletGap), contentW, bulletH);
                    using (GraphicsPath bp = GdiKit.RoundedRect(bRect, 11f * scale))
                    using (var fill = new SolidBrush(ThemePalette.BgCanvas))
                    using (var border = new Pen(Color.FromArgb(238, 228, 214), 1f))
                    {
                        g.FillPath(fill, bp);
                        g.DrawPath(border, bp);
                    }

                    // Accent circle number badge
                    float badgeSz = 22f * scale;
                    RectangleF numRect = new RectangleF(bRect.X + 12f * scale, bRect.Y + (bRect.Height - badgeSz) / 2f, badgeSz, badgeSz);
                    using (var nb = new SolidBrush(slide.SoftBg))
                    using (var nbo = new Pen(slide.SoftBorder, 1f))
                    using (var nt = new SolidBrush(slide.Accent))
                    using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    {
                        g.FillEllipse(nb, numRect);
                        g.DrawEllipse(nbo, numRect);
                        g.DrawString((i + 1).ToString(CultureInfo.InvariantCulture), numFont, nt, numRect, sf);
                    }

                    RectangleF txtRect = new RectangleF(
                        bRect.X + 44f * scale,
                        bRect.Y + 6f * scale,
                        bRect.Width - 54f * scale,
                        bRect.Height - 12f * scale);
                    using (var tb = new SolidBrush(ThemePalette.InkBody))
                    using (var sf = new StringFormat { LineAlignment = StringAlignment.Center })
                    {
                        g.DrawString(slide.Bullets[i], bodyFont, tb, txtRect, sf);
                    }
                }
            }

            // Right visual emblem showcase panel
            float visX = contentLeft + contentW + 20f * scale;
            float visW = Width - visX - 64f * scale;
            float visH = 300f * scale;
            RectangleF visRect = new RectangleF(visX, topY, visW, visH);
            DrawVisualShowcaseCard(g, visRect, slide);

            // Left / Right navigation arrows
            DrawNavArrow(g, leftArrowRect, true, hoverLeft);
            DrawNavArrow(g, rightArrowRect, false, hoverRight);

            // Bottom pagination dots & hint
            float dotH = 9f * scale;
            float activeW = 28f * scale;
            float idleW = 9f * scale;
            float gap = 8f * scale;
            float totalW = activeW + (slides.Length - 1) * idleW + (slides.Length - 1) * gap;
            float curX = (Width - totalW) / 2f;
            float dotY = Height - 26f * scale;

            for (int i = 0; i < slides.Length; i++)
            {
                bool isAct = (i == activeIndex);
                float w = isAct ? activeW : idleW;
                RectangleF dr = new RectangleF(curX, dotY, w, dotH);
                using (GraphicsPath dp = GdiKit.RoundedRect(dr, dotH / 2f))
                {
                    if (isAct)
                    {
                        using (var lg = new LinearGradientBrush(dr, ThemePalette.AmberStart, ThemePalette.AmberEnd, 0f))
                        {
                            g.FillPath(lg, dp);
                        }
                    }
                    else
                    {
                        Color dc = (hoverDot == i) ? Color.FromArgb(206, 184, 156) : Color.FromArgb(224, 212, 194);
                        using (var db = new SolidBrush(dc)) g.FillPath(db, dp);
                    }
                }
                curX += w + gap;
            }

            using (var hintFont = new Font("Microsoft YaHei UI", 10.5f * scale, FontStyle.Regular, GraphicsUnit.Pixel))
            using (var hb = new SolidBrush(ThemePalette.InkMuted))
            using (var sf = new StringFormat { Alignment = StringAlignment.Far, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("每 3 秒自动切换 · 可随时点击箭头或圆点浏览", hintFont, hb,
                    new RectangleF(Width - 310f * scale, Height - 33f * scale, 290f * scale, 22f * scale), sf);
            }
        }

        private void DrawVisualShowcaseCard(Graphics g, RectangleF rect, FeatureSlide slide)
        {
            using (GraphicsPath vp = GdiKit.RoundedRect(rect, 16f * scale))
            {
                using (var lg = new LinearGradientBrush(rect, slide.SoftBg, ThemePalette.CardBg, 120f))
                {
                    g.FillPath(lg, vp);
                }
                using (var pen = new Pen(slide.SoftBorder, 1.2f))
                {
                    g.DrawPath(pen, vp);
                }
            }

            // Soft glow orb inside card
            using (var orb = new SolidBrush(Color.FromArgb(26, slide.Accent)))
            {
                g.FillEllipse(orb, rect.X + rect.Width * 0.12f, rect.Y + 26f * scale, rect.Width * 0.76f, rect.Width * 0.76f);
            }

            // Custom vector graphic per slide
            RectangleF artBox = new RectangleF(rect.X + 20f * scale, rect.Y + 22f * scale, rect.Width - 40f * scale, 134f * scale);
            DrawSlideDiagram(g, artBox, slide);

            // Big metric highlight
            using (var bigFont = new Font("Microsoft YaHei UI", 21f * scale, FontStyle.Bold, GraphicsUnit.Pixel))
            using (var subFont = new Font("Microsoft YaHei UI", 12f * scale, FontStyle.Bold, GraphicsUnit.Pixel))
            using (var tipFont = new Font("Microsoft YaHei UI", 11f * scale, FontStyle.Regular, GraphicsUnit.Pixel))
            using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                using (var ab = new SolidBrush(slide.Accent))
                {
                    g.DrawString(slide.BadgeTitle, bigFont, ab,
                        new RectangleF(rect.X + 10f * scale, rect.Y + 168f * scale, rect.Width - 20f * scale, 32f * scale), sf);
                }
                using (var sb = new SolidBrush(ThemePalette.InkPrimary))
                {
                    g.DrawString(slide.BadgeSub, subFont, sb,
                        new RectangleF(rect.X + 10f * scale, rect.Y + 204f * scale, rect.Width - 20f * scale, 24f * scale), sf);
                }

                // Bottom warm tip pill with mini kitten mark
                RectangleF tipPill = new RectangleF(rect.X + 16f * scale, rect.Bottom - 44f * scale, rect.Width - 32f * scale, 28f * scale);
                using (GraphicsPath tp = GdiKit.RoundedRect(tipPill, 14f * scale))
                using (var fill = new SolidBrush(Color.FromArgb(230, 255, 253, 249)))
                using (var border = new Pen(slide.SoftBorder, 1f))
                using (var tb = new SolidBrush(ThemePalette.InkSecondary))
                {
                    g.FillPath(fill, tp);
                    g.DrawPath(border, tp);
                    g.DrawString(slide.TipText, tipFont, tb, tipPill, sf);
                }
            }

            // Mini kitten corner seal
            if (logoBmp != null)
            {
                float kSz = 26f * scale;
                GdiKit.DrawRoundedImage(g, logoBmp,
                    new RectangleF(rect.Right - kSz - 10f * scale, rect.Y + 10f * scale, kSz, kSz), 7f * scale);
            }
        }

        private void DrawSlideDiagram(Graphics g, RectangleF box, FeatureSlide slide)
        {
            float cx = box.X + box.Width / 2f;
            float cy = box.Y + box.Height / 2f;

            using (var accentPen = new Pen(slide.Accent, Math.Max(1.8f, 2f * scale)))
            using (var accentBrush = new SolidBrush(slide.Accent))
            using (var whiteBrush = new SolidBrush(ThemePalette.CardBg))
            using (var softBrush = new SolidBrush(Color.FromArgb(46, slide.Accent)))
            using (var miniFont = new Font("Microsoft YaHei UI", 10f * scale, FontStyle.Bold, GraphicsUnit.Pixel))
            using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                if (slide.VisualKind == 0)
                {
                    // Infinite canvas connected node graph
                    PointF n1 = new PointF(cx - 52f * scale, cy - 22f * scale);
                    PointF n2 = new PointF(cx + 46f * scale, cy - 28f * scale);
                    PointF n3 = new PointF(cx + 4f * scale, cy + 28f * scale);
                    accentPen.DashStyle = DashStyle.Dash;
                    g.DrawLine(accentPen, n1, n2);
                    g.DrawLine(accentPen, n1, n3);
                    g.DrawLine(accentPen, n2, n3);
                    accentPen.DashStyle = DashStyle.Solid;

                    DrawMiniNode(g, n1, 56f * scale, 30f * scale, "AI 文档", slide, whiteBrush, accentBrush, miniFont, sf);
                    DrawMiniNode(g, n2, 56f * scale, 30f * scale, "模型插件", slide, whiteBrush, accentBrush, miniFont, sf);
                    DrawMiniNode(g, n3, 70f * scale, 32f * scale, "花花画布", slide, accentBrush, whiteBrush, miniFont, sf);
                }
                else if (slide.VisualKind == 1)
                {
                    // Drama intel chart bars + BGM pulse wave
                    float baseLine = box.Bottom - 22f * scale;
                    float[] heights = new float[] { 34f, 54f, 76f, 62f, 88f };
                    float barW = 18f * scale;
                    float gap = 10f * scale;
                    float startX = cx - (heights.Length * barW + (heights.Length - 1) * gap) / 2f;
                    for (int i = 0; i < heights.Length; i++)
                    {
                        float bh = heights[i] * scale;
                        RectangleF br = new RectangleF(startX + i * (barW + gap), baseLine - bh, barW, bh);
                        using (GraphicsPath bp = GdiKit.RoundedRect(br, 5f * scale))
                        {
                            g.FillPath(i == 4 ? accentBrush : softBrush, bp);
                            if (i == 4) g.DrawPath(accentPen, bp);
                        }
                    }
                    // Trend line
                    PointF[] trend = new PointF[]
                    {
                        new PointF(startX + 8f * scale, baseLine - 42f * scale),
                        new PointF(startX + 36f * scale, baseLine - 62f * scale),
                        new PointF(startX + 64f * scale, baseLine - 82f * scale),
                        new PointF(startX + 92f * scale, baseLine - 70f * scale),
                        new PointF(startX + 120f * scale, baseLine - 94f * scale)
                    };
                    g.DrawLines(accentPen, trend);
                }
                else if (slide.VisualKind == 2)
                {
                    // Aspect ratio frames + dual independent subtitle lines
                    RectangleF frame169 = new RectangleF(cx - 66f * scale, cy - 36f * scale, 88f * scale, 56f * scale);
                    RectangleF frame916 = new RectangleF(cx + 10f * scale, cy - 46f * scale, 54f * scale, 90f * scale);
                    using (GraphicsPath p1 = GdiKit.RoundedRect(frame169, 9f * scale))
                    using (GraphicsPath p2 = GdiKit.RoundedRect(frame916, 10f * scale))
                    {
                        g.FillPath(whiteBrush, p1);
                        g.DrawPath(accentPen, p1);
                        g.DrawString("16:9", miniFont, accentBrush, new RectangleF(frame169.X, frame169.Y + 6f * scale, frame169.Width, 18f * scale), sf);

                        g.FillPath(whiteBrush, p2);
                        g.DrawPath(accentPen, p2);
                        g.DrawString("9:16", miniFont, accentBrush, new RectangleF(frame916.X, frame916.Y + 8f * scale, frame916.Width, 18f * scale), sf);

                        // Dual subtitle bars inside 9:16
                        g.FillRectangle(accentBrush, frame916.X + 8f * scale, frame916.Bottom - 26f * scale, frame916.Width - 16f * scale, 5f * scale);
                        g.FillRectangle(softBrush, frame916.X + 12f * scale, frame916.Bottom - 16f * scale, frame916.Width - 24f * scale, 5f * scale);
                    }
                }
                else if (slide.VisualKind == 3)
                {
                    // Split browser + media play card
                    RectangleF win = new RectangleF(cx - 70f * scale, cy - 44f * scale, 140f * scale, 88f * scale);
                    using (GraphicsPath wp = GdiKit.RoundedRect(win, 12f * scale))
                    {
                        g.FillPath(whiteBrush, wp);
                        g.DrawPath(accentPen, wp);
                    }
                    g.DrawLine(accentPen, cx, win.Y, cx, win.Bottom);
                    g.DrawString("831", miniFont, accentBrush, new RectangleF(win.X, win.Y + 14f * scale, win.Width / 2f, 22f * scale), sf);
                    using (var secBrush = new SolidBrush(ThemePalette.InkSecondary))
                    {
                        g.DrawString("分屏采集", miniFont, secBrush, new RectangleF(win.X, win.Y + 40f * scale, win.Width / 2f, 22f * scale), sf);
                    }

                    // Play triangle on right side
                    float rx = cx + win.Width * 0.25f;
                    PointF[] tri = new PointF[]
                    {
                        new PointF(rx - 8f * scale, cy - 12f * scale),
                        new PointF(rx + 12f * scale, cy),
                        new PointF(rx - 8f * scale, cy + 12f * scale)
                    };
                    g.FillPolygon(accentBrush, tri);
                }
                else
                {
                    // Dual-mode radar + peer friend bubbles
                    for (int r = 1; r <= 3; r++)
                    {
                        float rad = r * 20f * scale;
                        using (var rp = new Pen(Color.FromArgb(40 + (3 - r) * 25, slide.Accent), 1.3f))
                        {
                            g.DrawEllipse(rp, cx - rad, cy - rad, rad * 2f, rad * 2f);
                        }
                    }
                    g.FillEllipse(accentBrush, cx - 16f * scale, cy - 16f * scale, 32f * scale, 32f * scale);
                    g.DrawString("双模", miniFont, whiteBrush, new RectangleF(cx - 16f * scale, cy - 16f * scale, 32f * scale, 32f * scale), sf);

                    PointF[] peers = new PointF[]
                    {
                        new PointF(cx - 46f * scale, cy - 22f * scale),
                        new PointF(cx + 48f * scale, cy - 14f * scale),
                        new PointF(cx + 22f * scale, cy + 40f * scale)
                    };
                    foreach (PointF pt in peers)
                    {
                        g.FillEllipse(whiteBrush, pt.X - 11f * scale, pt.Y - 11f * scale, 22f * scale, 22f * scale);
                        g.DrawEllipse(accentPen, pt.X - 11f * scale, pt.Y - 11f * scale, 22f * scale, 22f * scale);
                        g.FillEllipse(accentBrush, pt.X - 4f * scale, pt.Y - 4f * scale, 8f * scale, 8f * scale);
                    }
                }
            }
        }

        private void DrawMiniNode(Graphics g, PointF center, float w, float h, string text, FeatureSlide slide,
            Brush fillBrush, Brush textBrush, Font font, StringFormat sf)
        {
            RectangleF r = new RectangleF(center.X - w / 2f, center.Y - h / 2f, w, h);
            using (GraphicsPath p = GdiKit.RoundedRect(r, 8f * scale))
            using (var pen = new Pen(slide.Accent, 1.4f))
            {
                g.FillPath(fillBrush, p);
                g.DrawPath(pen, p);
                g.DrawString(text, font, textBrush, r, sf);
            }
        }

        private void DrawNavArrow(Graphics g, RectangleF rect, bool isLeft, bool isHover)
        {
            using (var bg = new SolidBrush(isHover ? ThemePalette.ApricotSoft : ThemePalette.CardBg))
            using (var border = new Pen(isHover ? ThemePalette.AmberStart : Color.FromArgb(224, 211, 193), 1.2f))
            {
                g.FillEllipse(bg, rect);
                g.DrawEllipse(border, rect);
            }
            float cx = rect.X + rect.Width / 2f;
            float cy = rect.Y + rect.Height / 2f;
            float d = rect.Width * 0.16f;
            using (var pen = new Pen(isHover ? ThemePalette.AmberText : ThemePalette.InkSecondary, Math.Max(1.8f, 2.0f * scale)))
            {
                pen.StartCap = LineCap.Round;
                pen.EndCap = LineCap.Round;
                pen.LineJoin = LineJoin.Round;
                PointF[] pts = isLeft
                    ? new PointF[] { new PointF(cx + d * 0.6f, cy - d), new PointF(cx - d * 0.7f, cy), new PointF(cx + d * 0.6f, cy + d) }
                    : new PointF[] { new PointF(cx - d * 0.6f, cy - d), new PointF(cx + d * 0.7f, cy), new PointF(cx - d * 0.6f, cy + d) };
                g.DrawLines(pen, pts);
            }
        }
    }

    internal sealed class DoubleBufferedPanel : Panel
    {
        public DoubleBufferedPanel()
        {
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint |
                     ControlStyles.OptimizedDoubleBuffer | ControlStyles.SupportsTransparentBackColor, true);
        }
    }

    internal sealed class InstallerForm : Form
    {
        private const int LogicalWidth = 880;
        private const int LogicalHeight = 590;
        private const int TitleBarHeight = 54;

        private readonly float dpiScale;
        private readonly string customPayloadZip;
        private readonly FeatureSlide[] slides;

        private Bitmap bmpAbout;
        private Bitmap bmpLogo;
        private Bitmap bmpWave;

        private bool win11Rounded;
        private int currentPage; // 0 = Welcome, 1 = Installing/Carousel, 2 = Complete
        private bool isInstalling;
        private bool installFinished;
        private bool userTouchedCarousel;
        private InstallSummary lastSummary;
        private string currentStatusText = "准备开始安装…";
        private int currentRawPercent;

        // Title bar controls
        private WarmButton minBtn;
        private WarmButton closeBtn;

        private sealed class CompanionOptionDef
        {
            public readonly string[] RuntimeKeys;
            public readonly string Title;
            public readonly bool DefaultChecked;

            public CompanionOptionDef(string[] keys, string title, bool defaultChecked)
            {
                RuntimeKeys = keys;
                Title = title;
                DefaultChecked = defaultChecked;
            }
        }

        private static readonly CompanionOptionDef[] CompanionOptions = new CompanionOptionDef[]
        {
            new CompanionOptionDef(new string[] { "ffmpeg", "drama-roughcut" }, "FFmpeg 与语音识别", true),
            new CompanionOptionDef(new string[] { "tts1" }, "TTS配音1 (Index-TTS2)", true),
            new CompanionOptionDef(new string[] { "tts2" }, "TTS配音2 (VoxCPM2)", true),
            new CompanionOptionDef(new string[] { "lx-music" }, "洛雪音乐桌面端", true),
            new CompanionOptionDef(new string[] { "libvlc" }, "花花影视 (LibVLC)", true),
            new CompanionOptionDef(new string[] { "huahua-edit" }, "旧工程兼容运行包（新版剪辑已内置）", true)
        };

        // Page 0 controls
        private DoubleBufferedPanel pageWelcome;
        private WarmCheckBox selectAllCompChk;
        private WarmCheckBox[] companionChks;
        private bool syncingCompanionCheckboxes;
        private string[] queuedRuntimeKeys = new string[0];
        private string[] queuedRuntimeLabels = new string[0];
        private RoundedInputBox dirInputWrap;
        private WarmButton browseBtn;
        private WarmCheckBox shortcutChk;
        private WarmButton primaryInstallBtn;
        private EnvironmentCheckResult envSnapshot;
        private bool targetIsUpgrade;

        // Page 1 controls
        private DoubleBufferedPanel pageInstalling;
        private FeatureCarouselPanel carouselPanel;
        private SilkyProgressBar silkyProgress;
        private WarmButton gotoCompleteBtn;
        private System.Windows.Forms.Timer carouselTimer;
        private System.Windows.Forms.Timer animTimer;

        // Page 2 controls
        private DoubleBufferedPanel pageComplete;
        private WarmButton reviewSlidesBtn;
        private WarmButton launchNowBtn;
        private WarmButton finishCloseBtn;

        public InstallerForm(string explicitInstallDir, string payloadZipOverride)
        {
            customPayloadZip = payloadZipOverride;
            slides = FeatureCatalog.CreateSlides();

            AutoScaleMode = AutoScaleMode.None;
            FormBorderStyle = FormBorderStyle.None;
            StartPosition = FormStartPosition.CenterScreen;
            BackColor = ThemePalette.BgCanvas;
            Text = "花花工具箱 安装向导";
            KeyPreview = true;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint | ControlStyles.OptimizedDoubleBuffer, true);

            dpiScale = DetectDpiScale();
            Size targetSize = new Size(S(LogicalWidth), S(LogicalHeight));
            ClientSize = targetSize;
            Size = targetSize;
            MinimumSize = targetSize;
            MaximumSize = targetSize;

            try
            {
                Icon assocIcon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
                if (assocIcon != null) Icon = assocIcon;
            }
            catch { }

            bmpAbout = GdiKit.LoadEmbeddedBitmap("HuahuaAbout.png");
            bmpLogo = GdiKit.LoadEmbeddedBitmap("HuahuaLogo.png");
            bmpWave = GdiKit.LoadEmbeddedBitmap("HuahuaWave.png");

            BuildTitleBarButtons();
            BuildPageWelcome(explicitInstallDir);
            BuildPageInstalling();
            BuildPageComplete();

            SwitchToPage(0);
        }

        private float DetectDpiScale()
        {
            return NativeWin32.GetSystemDpiScale();
        }

        private int S(int logicalPx)
        {
            return (int)Math.Round(logicalPx * dpiScale);
        }

        private float Sf(float logicalPx)
        {
            return logicalPx * dpiScale;
        }

        private Font UiFont(float logicalPx, FontStyle style)
        {
            return new Font("Microsoft YaHei UI", Sf(logicalPx), style, GraphicsUnit.Pixel);
        }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                cp.ClassStyle |= NativeWin32.CS_DROPSHADOW;
                return cp;
            }
        }

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            win11Rounded = NativeWin32.TryEnableWin11RoundedCorners(Handle);
            if (!win11Rounded)
            {
                ApplyFallbackWindowRegion();
            }
        }

        protected override void OnResize(EventArgs e)
        {
            base.OnResize(e);
            if (IsHandleCreated && !win11Rounded)
            {
                ApplyFallbackWindowRegion();
            }
        }

        protected override void OnSizeChanged(EventArgs e)
        {
            base.OnSizeChanged(e);
            if (IsHandleCreated && !win11Rounded)
            {
                ApplyFallbackWindowRegion();
            }
        }

        protected override void OnShown(EventArgs e)
        {
            base.OnShown(e);
            if (IsHandleCreated && !win11Rounded)
            {
                ApplyFallbackWindowRegion();
            }
        }

        private void ApplyFallbackWindowRegion()
        {
            if (Width <= 0 || Height <= 0) return;
            using (GraphicsPath p = GdiKit.RoundedRect(new RectangleF(0, 0, Width, Height), Sf(14f)))
            {
                Region old = Region;
                Region = new Region(p);
                if (old != null) old.Dispose();
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                if (carouselTimer != null) { carouselTimer.Stop(); carouselTimer.Dispose(); carouselTimer = null; }
                if (animTimer != null) { animTimer.Stop(); animTimer.Dispose(); animTimer = null; }
                if (bmpAbout != null) { bmpAbout.Dispose(); bmpAbout = null; }
                if (bmpLogo != null) { bmpLogo.Dispose(); bmpLogo = null; }
                if (bmpWave != null) { bmpWave.Dispose(); bmpWave = null; }
            }
            base.Dispose(disposing);
        }

        protected override void OnKeyDown(KeyEventArgs e)
        {
            if (currentPage == 1 && carouselPanel != null)
            {
                if (e.KeyCode == Keys.Left)
                {
                    carouselPanel.PrevSlide(true);
                    ResetCarouselAutoTimer();
                    e.Handled = true;
                }
                else if (e.KeyCode == Keys.Right)
                {
                    carouselPanel.NextSlide(true);
                    ResetCarouselAutoTimer();
                    e.Handled = true;
                }
            }
            base.OnKeyDown(e);
        }

        private void BuildTitleBarButtons()
        {
            minBtn = new WarmButton(WarmButtonKind.TitleMin, Sf(8f));
            minBtn.SetBounds(S(LogicalWidth - 82), S(10), S(34), S(34));
            minBtn.Click += delegate { WindowState = FormWindowState.Minimized; };

            closeBtn = new WarmButton(WarmButtonKind.TitleClose, Sf(8f));
            closeBtn.SetBounds(S(LogicalWidth - 44), S(10), S(34), S(34));
            closeBtn.Click += delegate
            {
                if (isInstalling) return;
                Close();
            };

            Controls.Add(minBtn);
            Controls.Add(closeBtn);
        }

        private void BuildPageWelcome(string explicitInstallDir)
        {
            pageWelcome = new DoubleBufferedPanel
            {
                BackColor = ThemePalette.BgCanvas
            };
            pageWelcome.SetBounds(0, S(TitleBarHeight), S(LogicalWidth), S(LogicalHeight - TitleBarHeight));
            pageWelcome.Paint += OnPaintPageWelcome;

            // Right top card (x=380, y=18, w=476, h=258): Companion components selection
            selectAllCompChk = new WarmCheckBox(dpiScale)
            {
                Text = "全选推荐配套组件",
                Checked = true,
                Font = UiFont(11.4f, FontStyle.Bold)
            };
            selectAllCompChk.SetBounds(S(692), S(27), S(150), S(24));
            selectAllCompChk.CheckedChanged += delegate
            {
                if (syncingCompanionCheckboxes || companionChks == null) return;
                syncingCompanionCheckboxes = true;
                try
                {
                    bool targetState = selectAllCompChk.Checked;
                    for (int i = 0; i < companionChks.Length; i++)
                    {
                        companionChks[i].Checked = targetState;
                    }
                }
                finally
                {
                    syncingCompanionCheckboxes = false;
                }
                pageWelcome.Invalidate(new Rectangle(S(380), S(18), S(476), S(258)));
            };
            pageWelcome.Controls.Add(selectAllCompChk);

            companionChks = new WarmCheckBox[CompanionOptions.Length];
            for (int i = 0; i < CompanionOptions.Length; i++)
            {
                int row = i / 2;
                int col = i % 2;
                int cellX = 396 + col * 226;
                int cellY = 82 + row * 41;
                var chk = new WarmCheckBox(dpiScale)
                {
                    Text = CompanionOptions[i].Title,
                    Checked = CompanionOptions[i].DefaultChecked,
                    Font = UiFont(11.3f, FontStyle.Regular)
                };
                chk.SetBounds(S(cellX + 8), S(cellY + 4), S(204), S(26));
                chk.CheckedChanged += delegate
                {
                    if (syncingCompanionCheckboxes) return;
                    syncingCompanionCheckboxes = true;
                    try
                    {
                        bool allChecked = true;
                        for (int j = 0; j < companionChks.Length; j++)
                        {
                            if (!companionChks[j].Checked)
                            {
                                allChecked = false;
                                break;
                            }
                        }
                        selectAllCompChk.Checked = allChecked;
                    }
                    finally
                    {
                        syncingCompanionCheckboxes = false;
                    }
                    pageWelcome.Invalidate(new Rectangle(S(380), S(18), S(476), S(258)));
                };
                companionChks[i] = chk;
                pageWelcome.Controls.Add(chk);
            }

            string existingDir = SetupProgram.DetectExistingInstallDir();
            string defaultDir = !string.IsNullOrWhiteSpace(explicitInstallDir)
                ? explicitInstallDir.Trim()
                : (!string.IsNullOrEmpty(existingDir)
                    ? existingDir
                    : (Directory.Exists(@"D:\")
                        ? @"D:\HuahuaToolboxV6"
                        : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "Programs", "HuahuaToolboxV6")));

            // Right column path input & controls (card starts at x=380, y=288)
            dirInputWrap = new RoundedInputBox(dpiScale, UiFont(12.8f, FontStyle.Regular));
            dirInputWrap.SetBounds(S(396), S(328), S(342), S(34));
            dirInputWrap.InnerTextBox.Text = defaultDir;
            dirInputWrap.InnerTextBox.TextChanged += delegate { RefreshTargetDirectoryState(); };

            browseBtn = new WarmButton(WarmButtonKind.SecondaryCard, Sf(9f))
            {
                Text = "浏览目录",
                Font = UiFont(12.2f, FontStyle.Bold)
            };
            browseBtn.SetBounds(S(746), S(328), S(94), S(34));
            browseBtn.Click += delegate
            {
                using (var fbd = new FolderBrowserDialog())
                {
                    fbd.Description = "选择 花花工具箱 的安装文件夹";
                    try
                    {
                        if (Directory.Exists(dirInputWrap.InnerTextBox.Text))
                            fbd.SelectedPath = dirInputWrap.InnerTextBox.Text;
                    }
                    catch { }
                    if (fbd.ShowDialog(this) == DialogResult.OK && !string.IsNullOrWhiteSpace(fbd.SelectedPath))
                    {
                        string chosen = fbd.SelectedPath.Trim();
                        string leaf = Path.GetFileName(chosen.TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar));
                        if (!string.Equals(leaf, "HuahuaToolboxV6", StringComparison.OrdinalIgnoreCase) &&
                            !string.Equals(leaf, "HuahuaToolbox", StringComparison.OrdinalIgnoreCase) &&
                            !SetupProgram.IsExistingInstallationAt(chosen))
                        {
                            chosen = Path.Combine(chosen, "HuahuaToolboxV6");
                        }
                        dirInputWrap.InnerTextBox.Text = chosen;
                    }
                }
            };

            shortcutChk = new WarmCheckBox(dpiScale)
            {
                Text = "创建桌面与开始菜单快捷方式 (花花工具箱)",
                Checked = true,
                Font = UiFont(12.2f, FontStyle.Regular)
            };
            shortcutChk.SetBounds(S(396), S(399), S(430), S(28));

            primaryInstallBtn = new WarmButton(WarmButtonKind.PrimaryGradient, Sf(14f))
            {
                Text = "一键安装 花花工具箱",
                Font = UiFont(15.5f, FontStyle.Bold)
            };
            primaryInstallBtn.SetBounds(S(380), S(454), S(476), S(52));
            primaryInstallBtn.Click += OnStartInstallClick;

            pageWelcome.Controls.Add(dirInputWrap);
            pageWelcome.Controls.Add(browseBtn);
            pageWelcome.Controls.Add(shortcutChk);
            pageWelcome.Controls.Add(primaryInstallBtn);

            Controls.Add(pageWelcome);
            RefreshTargetDirectoryState();
        }

        private void BuildPageInstalling()
        {
            pageInstalling = new DoubleBufferedPanel
            {
                BackColor = ThemePalette.BgCanvas,
                Visible = false
            };
            pageInstalling.SetBounds(0, S(TitleBarHeight), S(LogicalWidth), S(LogicalHeight - TitleBarHeight));
            pageInstalling.Paint += OnPaintPageInstalling;

            carouselPanel = new FeatureCarouselPanel(dpiScale, slides, bmpLogo);
            carouselPanel.SetBounds(S(24), S(16), S(832), S(382));
            carouselPanel.UserInteracted += delegate
            {
                userTouchedCarousel = true;
                ResetCarouselAutoTimer();
            };

            silkyProgress = new SilkyProgressBar(dpiScale);
            silkyProgress.SetBounds(S(44), S(460), S(792), S(16));

            gotoCompleteBtn = new WarmButton(WarmButtonKind.PrimaryGradient, Sf(13f))
            {
                Text = "前往完成页 →",
                Font = UiFont(11.8f, FontStyle.Bold),
                Visible = false
            };
            gotoCompleteBtn.SetBounds(S(712), S(482), S(124), S(26));
            gotoCompleteBtn.Click += delegate { SwitchToPage(2); };

            pageInstalling.Controls.Add(carouselPanel);
            pageInstalling.Controls.Add(silkyProgress);
            pageInstalling.Controls.Add(gotoCompleteBtn);
            Controls.Add(pageInstalling);

            carouselTimer = new System.Windows.Forms.Timer { Interval = 3000 };
            carouselTimer.Tick += delegate
            {
                if (currentPage == 1 && carouselPanel != null)
                {
                    carouselPanel.NextSlide(false);
                }
            };

            animTimer = new System.Windows.Forms.Timer { Interval = 33 };
            animTimer.Tick += delegate
            {
                if (currentPage == 1 && silkyProgress != null)
                {
                    if (silkyProgress.StepAnimation())
                    {
                        pageInstalling.Invalidate(new Rectangle(S(680), S(418), S(170), S(38)));
                    }
                }
            };
        }

        private void BuildPageComplete()
        {
            pageComplete = new DoubleBufferedPanel
            {
                BackColor = ThemePalette.BgCanvas,
                Visible = false
            };
            pageComplete.SetBounds(0, S(TitleBarHeight), S(LogicalWidth), S(LogicalHeight - TitleBarHeight));
            pageComplete.Paint += OnPaintPageComplete;

            reviewSlidesBtn = new WarmButton(WarmButtonKind.SoftAmber, Sf(13f))
            {
                Text = "← 回看 5 大卖点",
                Font = UiFont(12.6f, FontStyle.Bold)
            };
            reviewSlidesBtn.SetBounds(S(166), S(422), S(148), S(46));
            reviewSlidesBtn.Click += delegate { SwitchToPage(1); };

            launchNowBtn = new WarmButton(WarmButtonKind.PrimaryGradient, Sf(13f))
            {
                Text = "立即启动 花花工具箱",
                Font = UiFont(15f, FontStyle.Bold)
            };
            launchNowBtn.SetBounds(S(328), S(422), S(240), S(46));
            launchNowBtn.Click += OnLaunchNowClick;

            finishCloseBtn = new WarmButton(WarmButtonKind.SecondaryCard, Sf(13f))
            {
                Text = "完成并关闭",
                Font = UiFont(13f, FontStyle.Bold)
            };
            finishCloseBtn.SetBounds(S(582), S(422), S(132), S(46));
            finishCloseBtn.Click += delegate { Close(); };

            pageComplete.Controls.Add(reviewSlidesBtn);
            pageComplete.Controls.Add(launchNowBtn);
            pageComplete.Controls.Add(finishCloseBtn);
            Controls.Add(pageComplete);
        }

        private void ResetCarouselAutoTimer()
        {
            if (carouselTimer != null && currentPage == 1)
            {
                carouselTimer.Stop();
                carouselTimer.Start();
            }
        }

        private void SwitchToPage(int pageIdx)
        {
            currentPage = pageIdx;
            pageWelcome.Visible = (pageIdx == 0);
            pageInstalling.Visible = (pageIdx == 1);
            pageComplete.Visible = (pageIdx == 2);

            if (pageIdx == 1)
            {
                gotoCompleteBtn.Visible = installFinished;
                carouselTimer.Start();
                animTimer.Start();
            }
            else
            {
                carouselTimer.Stop();
                animTimer.Stop();
            }

            Invalidate();
            if (pageIdx == 0) pageWelcome.Invalidate();
            else if (pageIdx == 1) pageInstalling.Invalidate();
            else if (pageIdx == 2) pageComplete.Invalidate();
        }

        private void RefreshTargetDirectoryState()
        {
            string dir = dirInputWrap.InnerTextBox.Text.Trim();
            envSnapshot = SetupProgram.InspectEnvironment(dir);
            targetIsUpgrade = SetupProgram.IsExistingInstallationAt(dir);
            primaryInstallBtn.Text = targetIsUpgrade ? "一键平滑升级" : "一键安装 花花工具箱";
            pageWelcome.Invalidate();
        }

        protected override void OnMouseDown(MouseEventArgs e)
        {
            if (e.Button == MouseButtons.Left && e.Y <= S(TitleBarHeight))
            {
                NativeWin32.ReleaseCapture();
                NativeWin32.SendMessage(Handle, NativeWin32.WM_NCLBUTTONDOWN, new IntPtr(NativeWin32.HTCAPTION), IntPtr.Zero);
                return;
            }
            base.OnMouseDown(e);
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);

            // Title bar background
            RectangleF titleRect = new RectangleF(0, 0, Width, S(TitleBarHeight));
            using (var tb = new SolidBrush(ThemePalette.TitleBarBg))
            {
                g.FillRectangle(tb, titleRect);
            }
            using (var div = new Pen(ThemePalette.CardBorder, 1f))
            {
                g.DrawLine(div, 0, S(TitleBarHeight) - 0.5f, Width, S(TitleBarHeight) - 0.5f);
            }

            // Left kitten icon
            RectangleF iconRect = new RectangleF(Sf(18f), Sf(11f), Sf(32f), Sf(32f));
            if (bmpLogo != null)
            {
                GdiKit.DrawRoundedImage(g, bmpLogo, iconRect, Sf(8f));
            }
            else
            {
                GdiKit.DrawFallbackKitten(g, iconRect, true, false);
            }

            // Title & subtitle
            using (var titleFont = UiFont(15f, FontStyle.Bold))
            using (var subFont = UiFont(11.8f, FontStyle.Regular))
            using (var ink = new SolidBrush(ThemePalette.InkPrimary))
            using (var muted = new SolidBrush(ThemePalette.InkSecondary))
            using (var sf = new StringFormat { LineAlignment = StringAlignment.Center })
            {
                g.DrawString("花花工具箱", titleFont, ink, new RectangleF(Sf(60f), 0, Sf(110f), Sf(TitleBarHeight)), sf);
                using (var sep = new Pen(Color.FromArgb(215, 200, 180), 1f))
                {
                    g.DrawLine(sep, Sf(150f), Sf(18f), Sf(150f), Sf(36f));
                }
                g.DrawString("桌面全能创作工作台 · 安装向导", subFont, muted, new RectangleF(Sf(162f), 0, Sf(250f), Sf(TitleBarHeight)), sf);
            }

            // 3-step indicator pills
            DrawStepIndicator(g);

            // Subtle outer frame border
            if (win11Rounded)
            {
                using (var border = new Pen(ThemePalette.WindowBorder, 1f))
                {
                    g.DrawRectangle(border, 0.5f, 0.5f, Width - 1.5f, Height - 1.5f);
                }
            }
            else
            {
                using (GraphicsPath fp = GdiKit.RoundedRect(new RectangleF(0.5f, 0.5f, Width - 1.5f, Height - 1.5f), Sf(14f)))
                using (var border = new Pen(ThemePalette.WindowBorder, 1.2f))
                {
                    g.DrawPath(border, fp);
                }
            }
        }

        private void DrawStepIndicator(Graphics g)
        {
            string[] labels = new string[] { "1. 欢迎配置", "2. 卖点与安装", "3. 准备就绪" };
            float startX = Sf(466f);
            float pillH = Sf(26f);
            float pillY = Sf(14f);
            float curX = startX;

            using (var stepFont = UiFont(11f, FontStyle.Bold))
            using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                for (int i = 0; i < labels.Length; i++)
                {
                    bool isActive = (i == currentPage);
                    bool isDone = (i < currentPage) || (installFinished && i <= 1);
                    float w = (i == 1) ? Sf(102f) : Sf(92f);
                    RectangleF r = new RectangleF(curX, pillY, w, pillH);

                    using (GraphicsPath p = GdiKit.RoundedRect(r, Sf(13f)))
                    {
                        if (isActive)
                        {
                            using (var fb = new SolidBrush(ThemePalette.ApricotSoft)) g.FillPath(fb, p);
                            using (var fp = new Pen(ThemePalette.ApricotBorder, 1f)) g.DrawPath(fp, p);
                            using (var tb = new SolidBrush(ThemePalette.AmberText)) g.DrawString(labels[i], stepFont, tb, r, sf);
                        }
                        else if (isDone)
                        {
                            using (var fb = new SolidBrush(ThemePalette.GreenSoft)) g.FillPath(fb, p);
                            using (var fp = new Pen(ThemePalette.GreenBorder, 1f)) g.DrawPath(fp, p);
                            using (var tb = new SolidBrush(ThemePalette.GreenText)) g.DrawString(labels[i], stepFont, tb, r, sf);
                        }
                        else
                        {
                            using (var tb = new SolidBrush(ThemePalette.InkMuted)) g.DrawString(labels[i], stepFont, tb, r, sf);
                        }
                    }
                    curX += w + Sf(8f);
                }
            }
        }

        private void OnPaintPageWelcome(object sender, PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);

            // === LEFT BRAND VISUAL CARD (24, 18, 336, 488) ===
            RectangleF leftCard = new RectangleF(Sf(24f), Sf(18f), Sf(336f), Sf(488f));
            using (GraphicsPath lcp = GdiKit.RoundedRect(leftCard, Sf(18f)))
            {
                using (var bg = new SolidBrush(ThemePalette.CardBg)) g.FillPath(bg, lcp);
                // Soft radial warm glow at top of card (smooth CSS-like fade)
                GraphicsState st = g.Save();
                g.SetClip(lcp, CombineMode.Intersect);
                using (var glowPath = new GraphicsPath())
                {
                    glowPath.AddEllipse(leftCard.X - Sf(30f), leftCard.Y - Sf(70f), leftCard.Width + Sf(60f), Sf(290f));
                    using (var pgb = new PathGradientBrush(glowPath))
                    {
                        pgb.CenterColor = Color.FromArgb(190, 253, 240, 220);
                        pgb.SurroundColors = new Color[] { Color.FromArgb(0, 255, 253, 249) };
                        g.FillPath(pgb, glowPath);
                    }
                }
                g.Restore(st);
                using (var pen = new Pen(ThemePalette.CardBorder, 1f)) g.DrawPath(pen, lcp);
            }

            // Kitten About Illustration (centered 160x160)
            RectangleF artRect = new RectangleF(leftCard.X + Sf(88f), leftCard.Y + Sf(22f), Sf(160f), Sf(160f));
            using (GraphicsPath shadowPath = GdiKit.RoundedRect(new RectangleF(artRect.X, artRect.Y + Sf(4f), artRect.Width, artRect.Height), Sf(24f)))
            using (var sb = new SolidBrush(Color.FromArgb(28, 120, 74, 24)))
            {
                g.FillPath(sb, shadowPath);
            }
            if (bmpAbout != null)
            {
                GdiKit.DrawRoundedImage(g, bmpAbout, artRect, Sf(24f));
            }
            else
            {
                GdiKit.DrawFallbackKitten(g, artRect, true, true);
            }
            using (GraphicsPath rimPath = GdiKit.RoundedRect(artRect, Sf(24f)))
            using (var rim = new Pen(Color.FromArgb(240, 202, 138), Sf(2.2f)))
            {
                g.DrawPath(rim, rimPath);
            }

            // Warm kitten mascot pill
            RectangleF mascotPill = new RectangleF(leftCard.X + Sf(88f), leftCard.Y + Sf(192f), Sf(160f), Sf(24f));
            using (GraphicsPath mp = GdiKit.RoundedRect(mascotPill, Sf(12f)))
            using (var mb = new SolidBrush(ThemePalette.ApricotSoft))
            using (var mbo = new Pen(ThemePalette.ApricotBorder, 1f))
            using (var mf = UiFont(11f, FontStyle.Bold))
            using (var mt = new SolidBrush(ThemePalette.AmberText))
            using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.FillPath(mb, mp);
                g.DrawPath(mbo, mp);
                GdiKit.DrawPawGlyph(g, new RectangleF(mascotPill.X + Sf(12f), mascotPill.Y + Sf(5f), Sf(14f), Sf(14f)), ThemePalette.AmberStart);
                g.DrawString("金渐层拍档 · 花花", mf, mt, new RectangleF(mascotPill.X + Sf(14f), mascotPill.Y, mascotPill.Width - Sf(14f), mascotPill.Height), sf);
            }

            // Big Hero Headline
            using (var heroFont = UiFont(21.5f, FontStyle.Bold))
            using (var ink = new SolidBrush(ThemePalette.InkPrimary))
            using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Near })
            {
                g.DrawString("让每一部短剧，\n都顺畅落地", heroFont, ink,
                    new RectangleF(leftCard.X + Sf(16f), leftCard.Y + Sf(226f), leftCard.Width - Sf(32f), Sf(64f)), sf);
            }
            // Warm curved brush accent under headline
            using (var brushPen = new Pen(Color.FromArgb(190, 238, 158, 58), Sf(3f)))
            {
                brushPen.StartCap = LineCap.Round;
                brushPen.EndCap = LineCap.Round;
                g.DrawBezier(brushPen,
                    new PointF(leftCard.X + Sf(104f), leftCard.Y + Sf(288f)),
                    new PointF(leftCard.X + Sf(145f), leftCard.Y + Sf(283f)),
                    new PointF(leftCard.X + Sf(192f), leftCard.Y + Sf(283f)),
                    new PointF(leftCard.X + Sf(232f), leftCard.Y + Sf(288f)));
            }

            // Concise subtitle
            using (var subFont = UiFont(12f, FontStyle.Regular))
            using (var sb = new SolidBrush(ThemePalette.InkSecondary))
            using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Near })
            {
                g.DrawString("把剪辑、剧本、花花画布、剧查查情报、\nAI 创作与好友聊天装进一个清爽工作台", subFont, sb,
                    new RectangleF(leftCard.X + Sf(18f), leftCard.Y + Sf(300f), leftCard.Width - Sf(36f), Sf(46f)), sf);
            }

            // 4 Core Highlight Capsules (2x2)
            string[] capsules = new string[] { "45+ 专业工具", "105+ 模型渠道", "本机/云端双模", "原生免依赖" };
            Color[] capDots = new Color[]
            {
                ThemePalette.AmberStart,
                Color.FromArgb(217, 107, 67),
                Color.FromArgb(46, 139, 230),
                ThemePalette.GreenMain
            };
            using (var capFont = UiFont(11.6f, FontStyle.Bold))
            using (var sf = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            {
                float cw = Sf(144f);
                float ch = Sf(32f);
                float cGapX = Sf(12f);
                float cGapY = Sf(10f);
                float startX = leftCard.X + Sf(18f);
                float startY = leftCard.Y + Sf(356f);

                for (int i = 0; i < 4; i++)
                {
                    int row = i / 2;
                    int col = i % 2;
                    RectangleF cr = new RectangleF(startX + col * (cw + cGapX), startY + row * (ch + cGapY), cw, ch);
                    using (GraphicsPath cp = GdiKit.RoundedRect(cr, Sf(10f)))
                    using (var fill = new SolidBrush(ThemePalette.ApricotSoft))
                    using (var border = new Pen(ThemePalette.ApricotBorder, 1f))
                    using (var dotB = new SolidBrush(capDots[i]))
                    using (var txtB = new SolidBrush(ThemePalette.InkPrimary))
                    {
                        g.FillPath(fill, cp);
                        g.DrawPath(border, cp);
                        g.FillEllipse(dotB, cr.X + Sf(12f), cr.Y + (cr.Height - Sf(7f)) / 2f, Sf(7f), Sf(7f));
                        g.DrawString(capsules[i], capFont, txtB, new RectangleF(cr.X + Sf(25f), cr.Y, cr.Width - Sf(30f), cr.Height), sf);
                    }
                }
            }

            // Bottom trust bar
            using (var div = new Pen(ThemePalette.Divider, 1f))
            {
                g.DrawLine(div, leftCard.X + Sf(22f), leftCard.Y + Sf(444f), leftCard.Right - Sf(22f), leftCard.Y + Sf(444f));
            }
            using (var trustFont = UiFont(10.8f, FontStyle.Regular))
            using (var tb = new SolidBrush(ThemePalette.InkSecondary))
            using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("Windows x64  ·  SHA-256 校验  ·  个人数据零丢失", trustFont, tb,
                    new RectangleF(leftCard.X + Sf(10f), leftCard.Y + Sf(452f), leftCard.Width - Sf(20f), Sf(24f)), sf);
            }

            // === RIGHT TOP CARD: Companion Components One-Click Download Selection (380, 18, 476, 258) ===
            RectangleF compCard = new RectangleF(Sf(380f), Sf(18f), Sf(476f), Sf(258f));
            using (GraphicsPath fcp = GdiKit.RoundedRect(compCard, Sf(16f)))
            using (var bg = new SolidBrush(ThemePalette.CardBg))
            using (var border = new Pen(ThemePalette.CardBorder, 1f))
            {
                g.FillPath(bg, fcp);
                g.DrawPath(border, fcp);
            }

            int selectedPkgCount = 0;
            if (companionChks != null)
            {
                for (int i = 0; i < companionChks.Length; i++)
                {
                    if (companionChks[i] != null && companionChks[i].Checked) selectedPkgCount++;
                }
            }

            using (var secFont = UiFont(13.2f, FontStyle.Bold))
            using (var subFont = UiFont(10.8f, FontStyle.Regular))
            using (var badgeFont = UiFont(10.4f, FontStyle.Bold))
            using (var ink = new SolidBrush(ThemePalette.InkPrimary))
            using (var muted = new SolidBrush(ThemePalette.InkSecondary))
            using (var sfNear = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("配套组件一键下载选择", secFont, ink,
                    new RectangleF(compCard.X + Sf(16f), compCard.Y + Sf(9f), Sf(190f), Sf(24f)), sfNear);

                RectangleF countPill = new RectangleF(compCard.X + Sf(194f), compCard.Y + Sf(11f), Sf(98f), Sf(20f));
                using (GraphicsPath cp = GdiKit.RoundedRect(countPill, Sf(10f)))
                using (var pb = new SolidBrush(selectedPkgCount > 0 ? ThemePalette.GreenSoft : ThemePalette.ApricotSoft))
                using (var pt = new SolidBrush(selectedPkgCount > 0 ? ThemePalette.GreenText : ThemePalette.AmberText))
                {
                    g.FillPath(pb, cp);
                    g.DrawString(
                        string.Format(CultureInfo.InvariantCulture, "已选 {0} / {1} 项", selectedPkgCount, CompanionOptions.Length),
                        badgeFont, pt, countPill, sfCenter);
                }

                g.DrawString("勾选组件将先下载并校验，全选请预留 65 GB，失败可重试续传", subFont, muted,
                    new RectangleF(compCard.X + Sf(16f), compCard.Y + Sf(36f), compCard.Width - Sf(32f), Sf(18f)), sfNear);
            }

            using (var div = new Pen(ThemePalette.Divider, 1f))
            {
                g.DrawLine(div, compCard.X + Sf(16f), compCard.Y + Sf(58f), compCard.Right - Sf(16f), compCard.Y + Sf(58f));
            }

            // 2 x 4 rounded option tiles backing the 8 WarmCheckBox controls
            for (int i = 0; i < CompanionOptions.Length; i++)
            {
                int row = i / 2;
                int col = i % 2;
                bool isChecked = companionChks != null && i < companionChks.Length && companionChks[i] != null && companionChks[i].Checked;
                RectangleF cellR = new RectangleF(Sf(396f + col * 226f), Sf(82f + row * 41f), Sf(218f), Sf(34f));
                using (GraphicsPath cp = GdiKit.RoundedRect(cellR, Sf(9f)))
                using (var fill = new SolidBrush(isChecked ? ThemePalette.ApricotSoft : ThemePalette.BgCanvas))
                using (var bdr = new Pen(isChecked ? ThemePalette.ApricotBorder : ThemePalette.CardBorder, 1f))
                {
                    g.FillPath(fill, cp);
                    g.DrawPath(bdr, cp);
                }
            }

            using (var footFont = UiFont(10.5f, FontStyle.Regular))
            using (var footBrush = new SolidBrush(ThemePalette.InkMuted))
            using (var sfNear = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            {
                g.DrawString("安装核心本体时自动保存勾选清单 · 全程 SHA-256 校验 · 支持跳过与断点续传", footFont, footBrush,
                    new RectangleF(compCard.X + Sf(16f), compCard.Bottom - Sf(24f), compCard.Width - Sf(32f), Sf(18f)), sfNear);
            }

            // === RIGHT MIDDLE CARD: Install Path & Options (380, 288, 476, 152) ===
            RectangleF optCard = new RectangleF(Sf(380f), Sf(288f), Sf(476f), Sf(152f));
            using (GraphicsPath ocp = GdiKit.RoundedRect(optCard, Sf(16f)))
            using (var bg = new SolidBrush(ThemePalette.CardBg))
            using (var border = new Pen(ThemePalette.CardBorder, 1f))
            {
                g.FillPath(bg, ocp);
                g.DrawPath(border, ocp);
            }

            using (var secFont = UiFont(12.6f, FontStyle.Bold))
            using (var badgeFont = UiFont(10.8f, FontStyle.Bold))
            using (var infoFont = UiFont(11.2f, FontStyle.Regular))
            using (var sfNear = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                using (var ink = new SolidBrush(ThemePalette.InkPrimary))
                {
                    g.DrawString("安装位置", secFont, ink,
                        new RectangleF(optCard.X + Sf(16f), optCard.Y + Sf(11f), Sf(90f), Sf(22f)), sfNear);
                }

                // Upgrade / fresh install detection badge
                string badgeText = targetIsUpgrade ? "检测到已安装 · 支持 SHA-256 平滑升级" : "首次全新安装 · 自动保护个人数据";
                RectangleF badgeR = new RectangleF(optCard.Right - Sf(254f), optCard.Y + Sf(11f), Sf(238f), Sf(22f));
                using (GraphicsPath bp = GdiKit.RoundedRect(badgeR, Sf(11f)))
                using (var fill = new SolidBrush(targetIsUpgrade ? ThemePalette.GreenSoft : ThemePalette.ApricotSoft))
                using (var bdr = new Pen(targetIsUpgrade ? ThemePalette.GreenBorder : ThemePalette.ApricotBorder, 1f))
                using (var txt = new SolidBrush(targetIsUpgrade ? ThemePalette.GreenText : ThemePalette.AmberText))
                {
                    g.FillPath(fill, bp);
                    g.DrawPath(bdr, bp);
                    g.DrawString(badgeText, badgeFont, txt, badgeR, sfCenter);
                }

                // Disk free space & runtime check row
                string spaceText = (envSnapshot != null && envSnapshot.FreeSpaceMB > 0)
                    ? string.Format(CultureInfo.InvariantCulture, "磁盘剩余 {0:F1} GB 可用", envSnapshot.FreeSpaceMB / 1024.0)
                    : "磁盘空间充足";
                string wv2Text = (envSnapshot != null && envSnapshot.HasWebView2Runtime)
                    ? "WebView2 v" + envSnapshot.WebView2Version + " 已就绪"
                    : "WebView2 待首次启动引导";
                string infoLine = spaceText + "  ·  " + wv2Text;

                RectangleF dotChk = new RectangleF(optCard.X + Sf(16f), optCard.Y + Sf(84f), Sf(14f), Sf(14f));
                using (var gb = new SolidBrush(ThemePalette.GreenMain)) g.FillEllipse(gb, dotChk);
                GdiKit.DrawCheckGlyph(g, dotChk, Color.White, Math.Max(1.3f, Sf(1.5f)));

                using (var sb = new SolidBrush(ThemePalette.InkSecondary))
                {
                    g.DrawString(infoLine, infoFont, sb,
                        new RectangleF(optCard.X + Sf(36f), optCard.Y + Sf(80f), optCard.Width - Sf(52f), Sf(22f)), sfNear);
                }
            }
        }

        private void OnPaintPageInstalling(object sender, PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);

            // Bottom progress card (24, 412, 832, 106)
            RectangleF progCard = new RectangleF(Sf(24f), Sf(412f), Sf(832f), Sf(106f));
            using (GraphicsPath pcp = GdiKit.RoundedRect(progCard, Sf(16f)))
            using (var bg = new SolidBrush(ThemePalette.CardBg))
            using (var border = new Pen(ThemePalette.CardBorder, 1f))
            {
                g.FillPath(bg, pcp);
                g.DrawPath(border, pcp);
            }

            // Stage label + big percentage
            using (var statusFont = UiFont(13.2f, FontStyle.Bold))
            using (var pctFont = UiFont(22f, FontStyle.Bold))
            using (var stageFont = UiFont(11f, FontStyle.Regular))
            using (var sfNear = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            using (var sfFar = new StringFormat { Alignment = StringAlignment.Far, LineAlignment = StringAlignment.Center })
            {
                // Status dot
                Color dotColor = installFinished ? ThemePalette.GreenMain : ThemePalette.AmberStart;
                using (var db = new SolidBrush(dotColor))
                {
                    g.FillEllipse(db, progCard.X + Sf(20f), progCard.Y + Sf(21f), Sf(10f), Sf(10f));
                }
                using (var ink = new SolidBrush(ThemePalette.InkPrimary))
                {
                    g.DrawString(currentStatusText, statusFont, ink,
                        new RectangleF(progCard.X + Sf(38f), progCard.Y + Sf(12f), Sf(630f), Sf(28f)), sfNear);
                }

                int dispPct = installFinished ? 100 : Math.Max(silkyProgress.DisplayPercent, currentRawPercent > 0 ? 1 : 0);
                using (var pb = new SolidBrush(installFinished ? ThemePalette.GreenMain : ThemePalette.AmberStart))
                {
                    g.DrawString(dispPct.ToString(CultureInfo.InvariantCulture) + "%", pctFont, pb,
                        new RectangleF(progCard.Right - Sf(140f), progCard.Y + Sf(8f), Sf(120f), Sf(34f)), sfFar);
                }

                // 3 Stage Milestones at bottom
                string[] stages = new string[]
                {
                    "校验载荷完整性",
                    "展开程序核心与 108 项内置插件",
                    "配置快捷方式与卸载登记"
                };
                int activeStage = installFinished ? 3 : (currentRawPercent >= 92 ? 2 : (currentRawPercent >= 42 ? 1 : 0));
                float sx = progCard.X + Sf(20f);
                float sy = progCard.Y + Sf(74f);
                float[] widths = new float[] { Sf(126f), Sf(210f), Sf(180f) };

                for (int i = 0; i < stages.Length; i++)
                {
                    bool done = i < activeStage;
                    bool cur = (i == activeStage) && !installFinished;
                    RectangleF badge = new RectangleF(sx, sy + Sf(3f), Sf(14f), Sf(14f));
                    if (done)
                    {
                        using (var gb = new SolidBrush(ThemePalette.GreenMain)) g.FillEllipse(gb, badge);
                        GdiKit.DrawCheckGlyph(g, badge, Color.White, Math.Max(1.2f, Sf(1.5f)));
                    }
                    else if (cur)
                    {
                        using (var ab = new SolidBrush(ThemePalette.AmberStart)) g.FillEllipse(ab, badge);
                        using (var wb = new SolidBrush(Color.White)) g.FillEllipse(wb, badge.X + Sf(4f), badge.Y + Sf(4f), Sf(6f), Sf(6f));
                    }
                    else
                    {
                        using (var mb = new SolidBrush(ThemePalette.TrackBg)) g.FillEllipse(mb, badge);
                    }

                    Color txtCol = done ? ThemePalette.GreenText : (cur ? ThemePalette.AmberText : ThemePalette.InkMuted);
                    using (var tb = new SolidBrush(txtCol))
                    {
                        g.DrawString(stages[i], stageFont, tb,
                            new RectangleF(sx + Sf(20f), sy, widths[i] - Sf(20f), Sf(20f)), sfNear);
                    }
                    sx += widths[i] + Sf(10f);
                }
            }
        }

        private void OnPaintPageComplete(object sender, PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);

            // Centered celebratory card (64, 22, 752, 488)
            RectangleF card = new RectangleF(Sf(64f), Sf(22f), Sf(752f), Sf(488f));
            using (GraphicsPath cp = GdiKit.RoundedRect(card, Sf(22f)))
            {
                using (var bg = new SolidBrush(ThemePalette.CardBg)) g.FillPath(bg, cp);

                GraphicsState st = g.Save();
                g.SetClip(cp, CombineMode.Intersect);
                using (var glowPath = new GraphicsPath())
                {
                    glowPath.AddEllipse(card.X + Sf(136f), card.Y - Sf(80f), Sf(480f), Sf(280f));
                    using (var pgb = new PathGradientBrush(glowPath))
                    {
                        pgb.CenterColor = Color.FromArgb(185, 253, 240, 220);
                        pgb.SurroundColors = new Color[] { Color.FromArgb(0, 255, 253, 249) };
                        g.FillPath(pgb, glowPath);
                    }
                }
                g.Restore(st);

                using (var border = new Pen(ThemePalette.CardBorder, 1f)) g.DrawPath(border, cp);
            }

            // Waving kitten inside warm circular halo
            float haloSz = Sf(138f);
            RectangleF haloRect = new RectangleF(card.X + (card.Width - haloSz) / 2f, card.Y + Sf(22f), haloSz, haloSz);
            using (var hb = new SolidBrush(ThemePalette.ApricotSoft))
            using (var hbo = new Pen(ThemePalette.ApricotBorder, Sf(2f)))
            {
                g.FillEllipse(hb, haloRect);
                g.DrawEllipse(hbo, haloRect);
            }

            RectangleF waveRect = new RectangleF(haloRect.X + Sf(8f), haloRect.Y + Sf(8f), haloRect.Width - Sf(16f), haloRect.Height - Sf(16f));
            if (bmpWave != null)
            {
                g.InterpolationMode = InterpolationMode.HighQualityBicubic;
                g.DrawImage(bmpWave, waveRect);
            }
            else if (bmpAbout != null)
            {
                GdiKit.DrawRoundedImage(g, bmpAbout, waveRect, waveRect.Width / 2f);
            }
            else
            {
                GdiKit.DrawFallbackKitten(g, waveRect, false, true);
            }

            // Floating green check emblem at bottom-right of halo
            float chkSz = Sf(34f);
            RectangleF chkRect = new RectangleF(haloRect.Right - Sf(30f), haloRect.Bottom - Sf(32f), chkSz, chkSz);
            using (var wb = new SolidBrush(ThemePalette.CardBg)) g.FillEllipse(wb, chkRect.X - Sf(3f), chkRect.Y - Sf(3f), chkSz + Sf(6f), chkSz + Sf(6f));
            using (var gb = new SolidBrush(ThemePalette.GreenMain)) g.FillEllipse(gb, chkRect);
            GdiKit.DrawCheckGlyph(g, chkRect, Color.White, Math.Max(2.2f, Sf(2.6f)));

            // Green badge pill
            using (var pillFont = UiFont(12f, FontStyle.Bold))
            using (var headFont = UiFont(24f, FontStyle.Bold))
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                RectangleF pillRect = new RectangleF(card.X + (card.Width - Sf(228f)) / 2f, card.Y + Sf(172f), Sf(228f), Sf(26f));
                using (GraphicsPath pp = GdiKit.RoundedRect(pillRect, Sf(13f)))
                using (var pb = new SolidBrush(ThemePalette.GreenSoft))
                using (var pbo = new Pen(ThemePalette.GreenBorder, 1f))
                using (var pt = new SolidBrush(ThemePalette.GreenText))
                {
                    g.FillPath(pb, pp);
                    g.DrawPath(pbo, pp);
                    g.DrawString("安全校验与部署已全部完成", pillFont, pt, pillRect, sfCenter);
                }

                using (var ink = new SolidBrush(ThemePalette.InkPrimary))
                {
                    g.DrawString("花花工具箱 已准备就绪", headFont, ink,
                        new RectangleF(card.X + Sf(20f), card.Y + Sf(206f), card.Width - Sf(40f), Sf(38f)), sfCenter);
                }
            }

            // Summary info box (x + 56, y + 256, 640, 122)
            RectangleF sumBox = new RectangleF(card.X + Sf(56f), card.Y + Sf(254f), Sf(640f), Sf(124f));
            using (GraphicsPath sp = GdiKit.RoundedRect(sumBox, Sf(14f)))
            using (var bg = new SolidBrush(ThemePalette.BgCanvas))
            using (var bdr = new Pen(ThemePalette.CardBorder, 1f))
            {
                g.FillPath(bg, sp);
                g.DrawPath(bdr, sp);
            }

            string targetDirStr = (lastSummary != null && !string.IsNullOrEmpty(lastSummary.TargetDir))
                ? lastSummary.TargetDir
                : dirInputWrap.InnerTextBox.Text.Trim();
            string modeTag = (lastSummary != null && lastSummary.IsUpgrade) ? "平滑增量升级完成" : "全新安装完成";
            string statsLine = lastSummary != null
                ? string.Format(CultureInfo.InvariantCulture,
                    "SHA-256 全量校验通过 · 原生免依赖运行（受管 {0} 项 · 写入 {1} 项 · 增量跳过 {2} 项）",
                    lastSummary.TotalManagedFiles, lastSummary.WrittenFiles, lastSummary.SkippedUnchangedFiles)
                : "SHA-256 全量校验通过 · 原生免依赖运行";

            using (var lblFont = UiFont(11.8f, FontStyle.Bold))
            using (var valFont = UiFont(12f, FontStyle.Regular))
            using (var tagFont = UiFont(10.8f, FontStyle.Bold))
            using (var tipFont = UiFont(11.5f, FontStyle.Regular))
            using (var sfNear = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center, Trimming = StringTrimming.EllipsisPath, FormatFlags = StringFormatFlags.NoWrap })
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                // Row 1: Install path
                using (var lb = new SolidBrush(ThemePalette.InkSecondary))
                {
                    g.DrawString("安装路径", lblFont, lb, new RectangleF(sumBox.X + Sf(18f), sumBox.Y + Sf(14f), Sf(66f), Sf(24f)), sfNear);
                }
                using (var vb = new SolidBrush(ThemePalette.InkPrimary))
                {
                    g.DrawString(targetDirStr, valFont, vb, new RectangleF(sumBox.X + Sf(88f), sumBox.Y + Sf(14f), Sf(410f), Sf(24f)), sfNear);
                }
                RectangleF mTagR = new RectangleF(sumBox.Right - Sf(132f), sumBox.Y + Sf(15f), Sf(116f), Sf(22f));
                using (GraphicsPath mp = GdiKit.RoundedRect(mTagR, Sf(11f)))
                using (var mb = new SolidBrush(ThemePalette.ApricotSoft))
                using (var mt = new SolidBrush(ThemePalette.AmberText))
                {
                    g.FillPath(mb, mp);
                    g.DrawString(modeTag, tagFont, mt, mTagR, sfCenter);
                }

                // Row 2: SHA-256 verified summary
                RectangleF vDot = new RectangleF(sumBox.X + Sf(18f), sumBox.Y + Sf(49f), Sf(15f), Sf(15f));
                using (var gb = new SolidBrush(ThemePalette.GreenMain)) g.FillEllipse(gb, vDot);
                GdiKit.DrawCheckGlyph(g, vDot, Color.White, Math.Max(1.3f, Sf(1.5f)));
                using (var gt = new SolidBrush(ThemePalette.GreenText))
                {
                    g.DrawString(statsLine, lblFont, gt, new RectangleF(sumBox.X + Sf(40f), sumBox.Y + Sf(45f), sumBox.Width - Sf(56f), Sf(24f)), sfNear);
                }

                // Row 3: Companion component queue summary or out-of-the-box tip strip
                RectangleF tipStrip = new RectangleF(sumBox.X + Sf(14f), sumBox.Y + Sf(79f), sumBox.Width - Sf(28f), Sf(32f));
                using (GraphicsPath tp = GdiKit.RoundedRect(tipStrip, Sf(9f)))
                using (var tb = new SolidBrush(ThemePalette.ApricotSoft))
                using (var tbo = new Pen(ThemePalette.ApricotBorder, 1f))
                using (var tt = new SolidBrush(ThemePalette.AmberText))
                {
                    g.FillPath(tb, tp);
                    g.DrawPath(tbo, tp);
                    GdiKit.DrawPawGlyph(g, new RectangleF(tipStrip.X + Sf(10f), tipStrip.Y + Sf(9f), Sf(14f), Sf(14f)), ThemePalette.AmberStart);
                    string tipLine = (queuedRuntimeLabels != null && queuedRuntimeLabels.Length > 0)
                        ? string.Format(
                            CultureInfo.InvariantCulture,
                            "已校验 {0} 项配套组件（{1}），可以启动工具箱。",
                            queuedRuntimeLabels.Length,
                            string.Join("、", queuedRuntimeLabels))
                        : "开箱即用提示：进入工作台后，可在「系统设置 → 运行库中心」随时一键下载或挂载配套组件。";
                    g.DrawString(tipLine, tipFont, tt,
                        new RectangleF(tipStrip.X + Sf(30f), tipStrip.Y, tipStrip.Width - Sf(40f), tipStrip.Height), sfNear);
                }
            }
        }

        private void CollectSelectedCompanionComponents()
        {
            var keys = new List<string>();
            var labels = new List<string>();
            if (companionChks != null)
            {
                for (int i = 0; i < companionChks.Length && i < CompanionOptions.Length; i++)
                {
                    if (companionChks[i] != null && companionChks[i].Checked)
                    {
                        labels.Add(CompanionOptions[i].Title);
                        string[] optKeys = CompanionOptions[i].RuntimeKeys;
                        if (optKeys != null)
                        {
                            for (int k = 0; k < optKeys.Length; k++)
                            {
                                keys.Add(optKeys[k]);
                            }
                        }
                    }
                }
            }
            queuedRuntimeKeys = keys.ToArray();
            queuedRuntimeLabels = labels.ToArray();
        }

        private async void OnStartInstallClick(object sender, EventArgs e)
        {
            if (isInstalling) return;

            string target = dirInputWrap.InnerTextBox.Text.Trim();
            if (string.IsNullOrWhiteSpace(target))
            {
                MessageBox.Show(this, "请先选择有效的安装目录。", "花花工具箱 安装向导", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                return;
            }

            CollectSelectedCompanionComponents();
            string[] chosenKeys = queuedRuntimeKeys;
            string[] chosenLabels = queuedRuntimeLabels;

            bool makeShortcuts = shortcutChk.Checked;
            isInstalling = true;
            installFinished = false;
            userTouchedCarousel = false;
            currentRawPercent = 3;
            currentStatusText = "正在校验载荷完整性与 SHA-256 受管清单…";
            closeBtn.Enabled = false;
            silkyProgress.SetTarget(3, false);
            carouselPanel.SetSlide(0, false);

            SwitchToPage(1);

            try
            {
                InstallSummary summary = await Task.Run(() =>
                {
                    string queue = SetupProgram.SaveRuntimeInstallQueue(chosenKeys, chosenLabels);
                    string pending = queue + ".pending";
                    File.WriteAllText(pending, "6.9.31");
                    Action<string,int> progress = (msg,pct) => {
                        if (IsHandleCreated && !IsDisposed)
                            BeginInvoke((Action)(() => {
                                currentStatusText = msg;
                                currentRawPercent = pct;
                                silkyProgress.SetTarget(pct, false);
                                pageInstalling.Invalidate();
                            }));
                    };
                    InstallSummary res = SetupProgram.InstallTo(target, makeShortcuts, makeShortcuts,
                        customPayloadZip, (msg,pct) => progress(msg,pct/4));
                    if (chosenKeys.Length > 0)
                    {
                        string root = Path.Combine(Path.GetDirectoryName(Path.GetDirectoryName(queue)), "runtimes");
                        if (!Directory.Exists(root) && new DriveInfo(Path.GetPathRoot(root)).AvailableFreeSpace < (65L << 30))
                        {
                            foreach (DriveInfo drive in DriveInfo.GetDrives())
                            {
                                if (drive.DriveType == DriveType.Fixed && drive.IsReady && drive.AvailableFreeSpace >= (65L << 30))
                                {
                                    root = Path.Combine(drive.RootDirectory.FullName,"HuahuaToolboxCache", Environment.UserName,"runtimes");
                                    break;
                                }
                            }
                        }
                        progress("正在检测已有模型与运行库 " + root, 25);
                        var start = new ProcessStartInfo(Path.Combine(res.TargetDir, "core-engine.exe"),
                            "--prepare-components \"" + Path.GetDirectoryName(queue) + "\" \"" + root + "\"")
                        {
                            WorkingDirectory = res.TargetDir, CreateNoWindow = true, UseShellExecute = false,
                            RedirectStandardOutput = true, StandardOutputEncoding = Encoding.UTF8
                        };
                        using (var proc = Process.Start(start))
                        {
                            string line, error = "组件安装中断";
                            while ((line = proc.StandardOutput.ReadLine()) != null)
                            {
                                int bar = line.IndexOf('|'), pct;
                                if (line.StartsWith("ERROR|")) error = line.Substring(6);
                                else if (bar > 0 && int.TryParse(line.Substring(0,bar), out pct))
                                    progress(line.Substring(bar+1), Math.Min(99,pct));
                            }
                            proc.WaitForExit();
                            if (proc.ExitCode != 0 || File.Exists(queue))
                                throw new IOException(error + "。请检查空间和网络后重试，已校验分卷可以复用。");
                        }
                    }
                    else File.Delete(queue);
                    File.WriteAllText(queue + ".6912.done", "6.9.31");
                    File.Delete(pending);
                    return res;
                });

                lastSummary = summary;
                isInstalling = false;
                installFinished = true;
                closeBtn.Enabled = true;
                currentRawPercent = 100;
                currentStatusText = string.Format(
                    CultureInfo.InvariantCulture,
                    "安装完成！共写入 {0} 项，增量跳过 {1} 项未变文件。",
                    summary.WrittenFiles, summary.SkippedUnchangedFiles);
                silkyProgress.SetTarget(100, true);
                gotoCompleteBtn.Visible = true;
                pageInstalling.Invalidate();

                // Give user a crisp beat to see 100% completion; if they didn't manually browse slides, auto-advance to Complete page.
                await Task.Delay(750);
                if (!IsDisposed && currentPage == 1 && !userTouchedCarousel)
                {
                    SwitchToPage(2);
                }
            }
            catch (Exception ex)
            {
                isInstalling = false;
                installFinished = false;
                closeBtn.Enabled = true;
                SwitchToPage(0);
                MessageBox.Show(this, ex.Message, "花花工具箱 安装中止", MessageBoxButtons.OK, MessageBoxIcon.Error);
            }
        }

        private void OnLaunchNowClick(object sender, EventArgs e)
        {
            string target = (lastSummary != null && !string.IsNullOrEmpty(lastSummary.TargetDir))
                ? lastSummary.TargetDir
                : dirInputWrap.InnerTextBox.Text.Trim();
            try
            {
                string exe = Path.Combine(target, "HuahuaToolbox.exe");
                if (File.Exists(exe))
                {
                    var psi = new ProcessStartInfo(exe)
                    {
                        WorkingDirectory = target,
                        UseShellExecute = true
                    };
                    Process.Start(psi);
                }
            }
            catch (Exception ex)
            {
                MessageBox.Show(this, "启动失败：" + ex.Message, "花花工具箱", MessageBoxButtons.OK, MessageBoxIcon.Warning);
            }
            Close();
        }
    }

    /// <summary>
    /// Compact 420x168 warm-cream borderless rounded progress window shown only when
    /// --silent and --update-ui are both passed during seamless in-app updates.
    /// Strictly follows NativeWin32.GetSystemDpiScale() without premature CreateGraphics() calls.
    /// </summary>
    internal sealed class UpdateProgressForm : Form
    {
        private const int LogicalWidth = 420;
        private const int LogicalHeight = 168;

        private readonly string targetDir;
        private readonly int waitPid;
        private readonly bool relaunchAfter;
        private readonly bool createShortcuts;
        private readonly string customPayloadZip;
        private readonly float dpiScale;
        private readonly bool win11Rounded;
        private readonly Bitmap bmpLogo;
        private readonly SilkyProgressBar progressBar;
        private readonly System.Windows.Forms.Timer animTimer;

        private string statusText = "等待旧程序退出…";
        private int currentPercent = 4;
        private int exitCode = 1;
        private bool updateRunning = true;

        public int ExitCode { get { return exitCode; } }

        public UpdateProgressForm(string installDir, int waitProcessId, bool relaunch, bool withShortcuts, string payloadZipPath)
        {
            targetDir = installDir;
            waitPid = waitProcessId;
            relaunchAfter = relaunch;
            createShortcuts = withShortcuts;
            customPayloadZip = payloadZipPath;

            dpiScale = NativeWin32.GetSystemDpiScale();
            bmpLogo = GdiKit.LoadEmbeddedBitmap("HuahuaLogo.png");

            Text = "花花工具箱 更新程序";
            FormBorderStyle = FormBorderStyle.None;
            StartPosition = FormStartPosition.CenterScreen;
            ShowInTaskbar = true;
            TopMost = true;
            AutoScaleMode = AutoScaleMode.None;
            DoubleBuffered = true;
            BackColor = ThemePalette.BgCanvas;
            Size = new Size(S(LogicalWidth), S(LogicalHeight));
            try
            {
                Icon ico = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
                if (ico != null) Icon = ico;
            }
            catch { }

            progressBar = new SilkyProgressBar(dpiScale);
            progressBar.SetBounds(S(92), S(114), S(LogicalWidth - 114), S(12));
            progressBar.SetTarget(4, false);
            Controls.Add(progressBar);

            animTimer = new System.Windows.Forms.Timer { Interval = 16 };
            animTimer.Tick += delegate
            {
                if (!IsDisposed && progressBar != null && !progressBar.IsDisposed)
                {
                    if (progressBar.StepAnimation())
                    {
                        Invalidate(new Rectangle(S(LogicalWidth - 80), S(68), S(62), S(28)));
                    }
                }
            };
            animTimer.Start();

            MouseDown += delegate(object sender, MouseEventArgs e)
            {
                if (e.Button == MouseButtons.Left)
                {
                    NativeWin32.ReleaseCapture();
                    NativeWin32.SendMessage(Handle, NativeWin32.WM_NCLBUTTONDOWN, (IntPtr)NativeWin32.HTCAPTION, IntPtr.Zero);
                }
            };

            win11Rounded = NativeWin32.TryEnableWin11RoundedCorners(Handle);
        }

        private int S(int logicalPx)
        {
            return (int)Math.Round(logicalPx * dpiScale);
        }

        private float Sf(float logicalPx)
        {
            return logicalPx * dpiScale;
        }

        private Font UiFont(float logicalPx, FontStyle style)
        {
            return new Font("Microsoft YaHei UI", logicalPx * dpiScale, style, GraphicsUnit.Pixel);
        }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                cp.ClassStyle |= NativeWin32.CS_DROPSHADOW;
                return cp;
            }
        }

        protected override void OnFormClosing(FormClosingEventArgs e)
        {
            if (updateRunning && e.CloseReason == CloseReason.UserClosing)
            {
                e.Cancel = true;
                return;
            }
            base.OnFormClosing(e);
        }

        protected override void OnShown(EventArgs e)
        {
            base.OnShown(e);
            if (IsHandleCreated && !win11Rounded)
            {
                using (GraphicsPath p = GdiKit.RoundedRect(new RectangleF(0, 0, Width, Height), Sf(16f)))
                {
                    Region old = Region;
                    Region = new Region(p);
                    if (old != null) old.Dispose();
                }
            }
            BeginUpdateAsync();
        }

        private void UpdateUiProgress(string message, int pct, bool isDone)
        {
            if (!IsHandleCreated || IsDisposed) return;
            BeginInvoke(new Action(delegate
            {
                if (IsDisposed) return;
                statusText = message ?? "";
                currentPercent = Math.Max(0, Math.Min(100, pct));
                progressBar.SetTarget(currentPercent, isDone);
                Invalidate();
            }));
        }

        private async void BeginUpdateAsync()
        {
            try
            {
                InstallSummary summary = await Task.Run(delegate
                {
                    SetupProgram.WaitForTargetProcessExit(waitPid, targetDir, delegate(string msg, int pct)
                    {
                        UpdateUiProgress(msg, pct, false);
                    });
                    UpdateUiProgress("正在校验并增量替换文件…", 16, false);
                    return SetupProgram.InstallTo(
                        targetDir,
                        createShortcuts,
                        createShortcuts,
                        customPayloadZip,
                        delegate(string msg, int pct)
                        {
                            int mapped = 16 + (pct * 80 / 100);
                            UpdateUiProgress(msg, mapped, false);
                        });
                });

                if (relaunchAfter)
                {
                    UpdateUiProgress("更新完成，正在启动新版本…", 100, true);
                    await Task.Delay(380);
                    SetupProgram.RelaunchInstalledApp(summary.TargetDir);
                    await Task.Delay(220);
                }
                else
                {
                    UpdateUiProgress("更新完成！", 100, true);
                    await Task.Delay(320);
                }

                exitCode = 0;
                updateRunning = false;
                if (!IsDisposed) Close();
            }
            catch (Exception ex)
            {
                exitCode = 1;
                updateRunning = false;
                if (!IsDisposed)
                {
                    MessageBox.Show(
                        this,
                        "更新未能完成（已保留原有版本，您仍可正常使用）：\n\n" + ex.Message,
                        "花花工具箱 更新提示",
                        MessageBoxButtons.OK,
                        MessageBoxIcon.Warning);
                    Close();
                }
            }
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            base.OnPaint(e);
            Graphics g = e.Graphics;
            GdiKit.ConfigureHighQuality(g);

            RectangleF full = new RectangleF(0, 0, Width, Height);
            using (var bg = new SolidBrush(ThemePalette.BgCanvas))
            {
                g.FillRectangle(bg, full);
            }

            // Warm top accent strip
            RectangleF topBar = new RectangleF(0, 0, Width, Sf(4f));
            using (var grad = new LinearGradientBrush(topBar, ThemePalette.AmberStart, ThemePalette.AmberEnd, 0f))
            {
                g.FillRectangle(grad, topBar);
            }

            // Outer warm border
            RectangleF borderRect = new RectangleF(0.5f, 0.5f, Width - 1f, Height - 1f);
            using (GraphicsPath bp = GdiKit.RoundedRect(borderRect, win11Rounded ? Sf(10f) : Sf(15f)))
            using (var pen = new Pen(ThemePalette.WindowBorder, 1.2f))
            {
                g.DrawPath(pen, bp);
            }

            // Kitten avatar badge on the left
            RectangleF avatarWrap = new RectangleF(S(20), S(38), S(58), S(58));
            using (GraphicsPath ap = GdiKit.RoundedRect(avatarWrap, Sf(14f)))
            using (var ab = new SolidBrush(ThemePalette.ApricotSoft))
            using (var abo = new Pen(ThemePalette.ApricotBorder, 1.2f))
            {
                g.FillPath(ab, ap);
                g.DrawPath(abo, ap);
            }
            RectangleF avatarInner = new RectangleF(avatarWrap.X + Sf(4f), avatarWrap.Y + Sf(4f), avatarWrap.Width - Sf(8f), avatarWrap.Height - Sf(8f));
            if (bmpLogo != null)
            {
                GdiKit.DrawRoundedImage(g, bmpLogo, avatarInner, Sf(11f));
            }
            else
            {
                GdiKit.DrawFallbackKitten(g, avatarInner, false, false);
            }

            // Title, live step subtitle, and percentage
            using (var titleFont = UiFont(15.5f, FontStyle.Bold))
            using (var subFont = UiFont(12.2f, FontStyle.Regular))
            using (var pctFont = UiFont(12f, FontStyle.Bold))
            using (var footFont = UiFont(11f, FontStyle.Regular))
            using (var inkPrimary = new SolidBrush(ThemePalette.InkPrimary))
            using (var inkSecondary = new SolidBrush(ThemePalette.InkSecondary))
            using (var inkAmber = new SolidBrush(ThemePalette.AmberText))
            using (var inkMuted = new SolidBrush(ThemePalette.InkMuted))
            using (var sfNear = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center, Trimming = StringTrimming.EllipsisCharacter, FormatFlags = StringFormatFlags.NoWrap })
            using (var sfFar = new StringFormat { Alignment = StringAlignment.Far, LineAlignment = StringAlignment.Center })
            {
                g.DrawString(
                    "正在为您更新花花工具箱…",
                    titleFont,
                    inkPrimary,
                    new RectangleF(S(92), S(36), S(LogicalWidth - 114), S(28)),
                    sfNear);

                g.DrawString(
                    statusText,
                    subFont,
                    inkSecondary,
                    new RectangleF(S(92), S(70), S(LogicalWidth - 168), S(24)),
                    sfNear);

                int shownPct = progressBar != null ? Math.Max(currentPercent, progressBar.DisplayPercent) : currentPercent;
                g.DrawString(
                    shownPct.ToString(CultureInfo.InvariantCulture) + "%",
                    pctFont,
                    inkAmber,
                    new RectangleF(S(LogicalWidth - 76), S(70), S(54), S(24)),
                    sfFar);

                g.DrawString(
                    "SHA-256 增量无锁更新 · 个人数据与工程草稿全程安全保留",
                    footFont,
                    inkMuted,
                    new RectangleF(S(92), S(134), S(LogicalWidth - 114), S(20)),
                    sfNear);
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                if (animTimer != null)
                {
                    animTimer.Stop();
                    animTimer.Dispose();
                }
                if (bmpLogo != null)
                {
                    bmpLogo.Dispose();
                }
                if (Region != null)
                {
                    Region.Dispose();
                    Region = null;
                }
            }
            base.Dispose(disposing);
        }
    }
}
