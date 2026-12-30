using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Drawing.Text;
using System.Globalization;
using System.IO;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Win32;

[assembly: AssemblyTitle("花花工具箱 卸载程序")]
[assembly: AssemblyDescription("花花工具箱安全受管卸载程序（保护用户个人数据与自定义文件）")]
[assembly: AssemblyCompany("Huahua Studio")]
[assembly: AssemblyProduct("花花工具箱")]
[assembly: AssemblyCopyright("Copyright © 2026 Huahua Studio")]
[assembly: AssemblyVersion("6.9.33.0")]
[assembly: AssemblyFileVersion("6.9.33.0")]

namespace HuahuaUninstall
{
    internal sealed class UninstallSummary
    {
        public string InstallDir = "";
        public int RemovedManagedFiles;
        public int PreservedCustomOrModifiedFiles;
        public bool SelfDeleteScheduled;
        public bool PurgedPersonalAppData;
    }

    internal static class NativeWin32
    {
        public const int WM_NCLBUTTONDOWN = 0x00A1;
        public const int HTCAPTION = 0x0002;
        public const int CS_DROPSHADOW = 0x00020000;
        public const int DWMWA_WINDOW_CORNER_PREFERENCE = 33;
        public const int DWMWCP_ROUND = 2;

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
                if (SetProcessDpiAwarenessContext(new IntPtr(-4)))
                    return;
            }
            catch { }

            try
            {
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

    internal static class UninstallProgram
    {
        internal const string UninstallRegSubKey = @"Software\Microsoft\Windows\CurrentVersion\Uninstall\HuahuaToolboxV6";
        internal const string ManifestFileName = "managed-files.sha256";
        internal const string PreviousManifestFileName = "previous-managed-files.sha256";
        internal const string ShortcutDisplayName = "花花工具箱";
        internal const string LegacyShortcutDisplayName = "花花的工具箱 v6.0";

        [STAThread]
        private static int Main(string[] args)
        {
            NativeWin32.EnablePerMonitorDpiAwareness();
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);

            bool silent = false;
            string explicitTargetDir = null;

            for (int i = 0; i < args.Length; i++)
            {
                string a = args[i];
                if (string.Equals(a, "--silent", StringComparison.OrdinalIgnoreCase) ||
                    string.Equals(a, "/S", StringComparison.OrdinalIgnoreCase) ||
                    string.Equals(a, "--quiet", StringComparison.OrdinalIgnoreCase))
                {
                    silent = true;
                }
                else if (string.Equals(a, "--target-dir", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                {
                    explicitTargetDir = args[++i];
                }
            }

            string installDir = ResolveInstallDirectory(explicitTargetDir);
            if (silent)
            {
                try { Console.OutputEncoding = Encoding.UTF8; } catch { }
                try
                {
                    UninstallSummary res = ExecuteUninstall(installDir, removePersonalAppData: false);
                    Console.WriteLine(
                        "UNINSTALLED dir={0} removed={1} preserved={2}",
                        res.InstallDir, res.RemovedManagedFiles, res.PreservedCustomOrModifiedFiles);
                    return 0;
                }
                catch (Exception ex)
                {
                    Console.Error.WriteLine("UNINSTALL_ERROR: " + ex.Message);
                    return 1;
                }
            }

            using (var form = new UninstallerForm(installDir))
            {
                Application.Run(form);
            }
            return 0;
        }

        internal static string ResolveInstallDirectory(string explicitTargetDir)
        {
            if (!string.IsNullOrWhiteSpace(explicitTargetDir))
                return Path.GetFullPath(explicitTargetDir.Trim());

            string selfDir = Path.GetDirectoryName(Path.GetFullPath(Application.ExecutablePath)) ?? "";
            if (!string.IsNullOrEmpty(selfDir) && File.Exists(Path.Combine(selfDir, ManifestFileName)))
                return selfDir;

            try
            {
                using (RegistryKey key = Registry.CurrentUser.OpenSubKey(UninstallRegSubKey))
                {
                    if (key != null)
                    {
                        string regLoc = Convert.ToString(key.GetValue("InstallLocation")) ?? "";
                        if (!string.IsNullOrWhiteSpace(regLoc) && Directory.Exists(regLoc))
                            return Path.GetFullPath(regLoc);
                    }
                }
            }
            catch { }

            return selfDir;
        }

        internal static UninstallSummary ExecuteUninstall(string rawInstallDir, bool removePersonalAppData)
        {
            if (string.IsNullOrWhiteSpace(rawInstallDir))
                throw new InvalidOperationException("未找到需要卸载的目标安装目录。");

            string installDir = Path.GetFullPath(rawInstallDir.Trim());
            if (!Directory.Exists(installDir))
            {
                CleanRegistryIfMatching(installDir);
                return new UninstallSummary { InstallDir = installDir, PurgedPersonalAppData = removePersonalAppData };
            }

            StopProcessesInDirectory(installDir);

            string selfExeFull = Path.GetFullPath(Application.ExecutablePath);
            string manifestPath = Path.Combine(installDir, ManifestFileName);
            var summary = new UninstallSummary
            {
                InstallDir = installDir,
                PurgedPersonalAppData = removePersonalAppData
            };
            bool runningInsideInstallDir = false;

            if (File.Exists(manifestPath))
            {
                string text = File.ReadAllText(manifestPath, Encoding.UTF8);
                Dictionary<string, string> manifest = ParseManifest(text);

                foreach (KeyValuePair<string, string> kv in manifest)
                {
                    string fullFile = ResolveSafePath(installDir, kv.Key);
                    if (fullFile == null || !File.Exists(fullFile))
                        continue;

                    if (string.Equals(fullFile, selfExeFull, StringComparison.OrdinalIgnoreCase))
                    {
                        runningInsideInstallDir = true;
                        continue;
                    }

                    // Protect user-customized files whose content hash differs from managed-files.sha256
                    string diskHash = ComputeFileSha256(fullFile);
                    if (!string.Equals(diskHash, kv.Value, StringComparison.OrdinalIgnoreCase))
                    {
                        summary.PreservedCustomOrModifiedFiles++;
                        continue;
                    }

                    File.SetAttributes(fullFile, FileAttributes.Normal);
                    File.Delete(fullFile);
                    PruneEmptyParents(Path.GetDirectoryName(fullFile), installDir);
                    summary.RemovedManagedFiles++;
                }

                try { File.Delete(manifestPath); } catch { }
            }

            string prevManifestPath = Path.Combine(installDir, PreviousManifestFileName);
            if (File.Exists(prevManifestPath))
            {
                try { File.Delete(prevManifestPath); } catch { }
            }

            // Remove shortcuts ONLY if they target this installDir
            RemoveShortcutsPointingTo(installDir);
            CleanRegistryIfMatching(installDir);

            // Personal user data in %LOCALAPPDATA%\HuahuaToolboxV6 is strictly preserved by default!
            if (removePersonalAppData)
            {
                string localData = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolboxV6");
                if (Directory.Exists(localData))
                {
                    try { Directory.Delete(localData, true); } catch { }
                }
            }

            // Count remaining custom/unmanaged files in installDir (excluding self Uninstall.exe)
            int remainingOtherFiles = 0;
            try
            {
                foreach (string f in Directory.GetFiles(installDir, "*", SearchOption.AllDirectories))
                {
                    if (!string.Equals(Path.GetFullPath(f), selfExeFull, StringComparison.OrdinalIgnoreCase))
                    {
                        remainingOtherFiles++;
                    }
                }
            }
            catch { }
            if (remainingOtherFiles > summary.PreservedCustomOrModifiedFiles)
            {
                summary.PreservedCustomOrModifiedFiles = remainingOtherFiles;
            }

            PruneAllEmptySubdirectories(installDir);

            string targetUninstallExe = Path.Combine(installDir, "Uninstall.exe");
            if (!runningInsideInstallDir && File.Exists(targetUninstallExe))
            {
                try
                {
                    File.SetAttributes(targetUninstallExe, FileAttributes.Normal);
                    File.Delete(targetUninstallExe);
                    summary.RemovedManagedFiles++;
                }
                catch { }
                TryRemoveEmptyRoot(installDir);
            }
            else if (runningInsideInstallDir)
            {
                ScheduleSelfCleanupOnExit(selfExeFull, installDir);
                summary.SelfDeleteScheduled = true;
                summary.RemovedManagedFiles++;
            }

            return summary;
        }

        private static void ScheduleSelfCleanupOnExit(string selfExePath, string installDir)
        {
            // Uses a tight loop to unlink Uninstall.exe within milliseconds after process exit,
            // and executes `rmdir` (without /s!) so installDir is ONLY removed if 100% empty (custom files stay safe!).
            string escapedExe = selfExePath.Replace("\"", "\"\"");
            string escapedDir = installDir.TrimEnd(Path.DirectorySeparatorChar).Replace("\"", "\"\"");
            string cmdArgs = string.Format(
                CultureInfo.InvariantCulture,
                "/d /c \"for /L %i in (1,1,60) do @(del /f /q \"{0}\" >nul 2>nul & if not exist \"{0}\" (rmdir \"{1}\" >nul 2>nul & exit /b 0) & ping 127.0.0.1 -n 1 -w 30 >nul)\"",
                escapedExe,
                escapedDir);

            var psi = new ProcessStartInfo("cmd.exe", cmdArgs)
            {
                WorkingDirectory = Path.GetTempPath(),
                CreateNoWindow = true,
                UseShellExecute = false,
                WindowStyle = ProcessWindowStyle.Hidden
            };
            try { Process.Start(psi); } catch { }
        }

        private static void RemoveShortcutsPointingTo(string installDir)
        {
            string prefix = Path.GetFullPath(installDir).TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar;

            string desktop = Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory);
            if (!string.IsNullOrEmpty(desktop))
            {
                TryDeleteShortcutIfTargetUnder(Path.Combine(desktop, ShortcutDisplayName + ".lnk"), prefix);
                TryDeleteShortcutIfTargetUnder(Path.Combine(desktop, LegacyShortcutDisplayName + ".lnk"), prefix);
                TryDeleteShortcutIfTargetUnder(Path.Combine(desktop, "花花画布.lnk"), prefix);
                TryDeleteShortcutIfTargetUnder(Path.Combine(desktop, "花花剪辑.lnk"), prefix);
                TryDeleteShortcutIfTargetUnder(Path.Combine(desktop, "花花影策.lnk"), prefix);
                TryDeleteShortcutIfTargetUnder(Path.Combine(desktop, "影策画布.lnk"), prefix);
            }

            string programs = Environment.GetFolderPath(Environment.SpecialFolder.Programs);
            if (!string.IsNullOrEmpty(programs))
            {
                foreach (string grpName in new[] { ShortcutDisplayName, LegacyShortcutDisplayName })
                {
                    string groupDir = Path.Combine(programs, grpName);
                    if (Directory.Exists(groupDir))
                    {
                        TryDeleteShortcutIfTargetUnder(Path.Combine(groupDir, grpName + ".lnk"), prefix);
                        TryDeleteShortcutIfTargetUnder(Path.Combine(groupDir, "花花画布.lnk"), prefix);
                        TryDeleteShortcutIfTargetUnder(Path.Combine(groupDir, "花花剪辑.lnk"), prefix);
                        TryDeleteShortcutIfTargetUnder(Path.Combine(groupDir, "花花影策.lnk"), prefix);
                        TryDeleteShortcutIfTargetUnder(Path.Combine(groupDir, "影策画布.lnk"), prefix);
                        TryDeleteShortcutIfTargetUnder(Path.Combine(groupDir, "卸载 " + grpName + ".lnk"), prefix);
                        TryRemoveEmptyRoot(groupDir);
                    }
                }
            }
        }

        private static void TryDeleteShortcutIfTargetUnder(string lnkPath, string dirPrefixWithSlash)
        {
            if (!File.Exists(lnkPath)) return;
            try
            {
                string target = ReadShortcutTarget(lnkPath);
                if (string.IsNullOrEmpty(target) ||
                    Path.GetFullPath(target).StartsWith(dirPrefixWithSlash, StringComparison.OrdinalIgnoreCase))
                {
                    File.Delete(lnkPath);
                }
            }
            catch { }
        }

        private static string ReadShortcutTarget(string lnkPath)
        {
            Type shellType = Type.GetTypeFromProgID("WScript.Shell");
            if (shellType == null) return "";
            object shell = null;
            object sc = null;
            try
            {
                shell = Activator.CreateInstance(shellType);
                sc = shellType.InvokeMember("CreateShortcut", BindingFlags.InvokeMethod, null, shell, new object[] { lnkPath });
                if (sc == null) return "";
                object val = sc.GetType().InvokeMember("TargetPath", BindingFlags.GetProperty, null, sc, null);
                return Convert.ToString(val) ?? "";
            }
            catch
            {
                return "";
            }
            finally
            {
                if (sc != null && Marshal.IsComObject(sc))
                    Marshal.FinalReleaseComObject(sc);
                if (shell != null && Marshal.IsComObject(shell))
                    Marshal.FinalReleaseComObject(shell);
            }
        }

        private static void CleanRegistryIfMatching(string installDir)
        {
            try
            {
                using (RegistryKey key = Registry.CurrentUser.OpenSubKey(UninstallRegSubKey))
                {
                    if (key == null) return;
                    string regLoc = Convert.ToString(key.GetValue("InstallLocation")) ?? "";
                    if (!string.IsNullOrWhiteSpace(regLoc))
                    {
                        string normReg = Path.GetFullPath(regLoc).TrimEnd(Path.DirectorySeparatorChar);
                        string normCur = Path.GetFullPath(installDir).TrimEnd(Path.DirectorySeparatorChar);
                        if (!string.Equals(normReg, normCur, StringComparison.OrdinalIgnoreCase) && Directory.Exists(normReg))
                        {
                            return;
                        }
                    }
                }
                Registry.CurrentUser.DeleteSubKeyTree(UninstallRegSubKey, false);
                // 浏览器回到花花工具箱的 huahua-toolbox:// 链接
                Registry.CurrentUser.DeleteSubKeyTree("Software\\Classes\\huahua-toolbox", false);
            }
            catch { }
        }

        private static Dictionary<string, string> ParseManifest(string content)
        {
            var dict = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
            if (string.IsNullOrWhiteSpace(content)) return dict;
            string[] lines = content.Split(new[] { '\r', '\n' }, StringSplitOptions.RemoveEmptyEntries);
            foreach (string rawLine in lines)
            {
                string line = rawLine.Trim();
                if (line.Length < 66 || line.StartsWith("#", StringComparison.Ordinal))
                    continue;
                string hash = line.Substring(0, 64).ToLowerInvariant();
                string rel = line.Substring(64).TrimStart(' ', '\t').TrimStart('*').Replace('\\', '/').TrimStart('/');
                if (rel.Length > 0 && !rel.Contains("..") && !rel.Contains(":"))
                {
                    dict[rel] = hash;
                }
            }
            return dict;
        }

        private static string ResolveSafePath(string rootDir, string relPath)
        {
            string rootFull = Path.GetFullPath(rootDir);
            if (!rootFull.EndsWith(Path.DirectorySeparatorChar.ToString(), StringComparison.Ordinal))
                rootFull += Path.DirectorySeparatorChar;
            string full = Path.GetFullPath(Path.Combine(rootFull, relPath.Replace('/', Path.DirectorySeparatorChar)));
            return full.StartsWith(rootFull, StringComparison.OrdinalIgnoreCase) ? full : null;
        }

        private static string ComputeFileSha256(string filePath)
        {
            using (FileStream fs = File.OpenRead(filePath))
            using (SHA256 sha = SHA256.Create())
            {
                byte[] hash = sha.ComputeHash(fs);
                var sb = new StringBuilder(64);
                for (int i = 0; i < hash.Length; i++)
                    sb.Append(hash[i].ToString("x2", CultureInfo.InvariantCulture));
                return sb.ToString();
            }
        }

        private static void PruneEmptyParents(string startDir, string rootDir)
        {
            string rootNorm = Path.GetFullPath(rootDir).TrimEnd(Path.DirectorySeparatorChar);
            string cur = startDir;
            while (!string.IsNullOrEmpty(cur))
            {
                string curNorm = Path.GetFullPath(cur).TrimEnd(Path.DirectorySeparatorChar);
                if (string.Equals(curNorm, rootNorm, StringComparison.OrdinalIgnoreCase)) break;
                if (!curNorm.StartsWith(rootNorm + Path.DirectorySeparatorChar, StringComparison.OrdinalIgnoreCase)) break;
                try
                {
                    if (Directory.Exists(curNorm) && Directory.GetFileSystemEntries(curNorm).Length == 0)
                    {
                        Directory.Delete(curNorm, false);
                        cur = Path.GetDirectoryName(curNorm);
                    }
                    else break;
                }
                catch { break; }
            }
        }

        private static void PruneAllEmptySubdirectories(string dir)
        {
            try
            {
                foreach (string sub in Directory.GetDirectories(dir))
                {
                    PruneAllEmptySubdirectories(sub);
                    if (Directory.GetFileSystemEntries(sub).Length == 0)
                    {
                        try { Directory.Delete(sub, false); } catch { }
                    }
                }
            }
            catch { }
        }

        private static void TryRemoveEmptyRoot(string dir)
        {
            try
            {
                if (Directory.Exists(dir) && Directory.GetFileSystemEntries(dir).Length == 0)
                    Directory.Delete(dir, false);
            }
            catch { }
        }

        private static void StopProcessesInDirectory(string targetDir)
        {
            string prefix = Path.GetFullPath(targetDir).TrimEnd(Path.DirectorySeparatorChar) + Path.DirectorySeparatorChar;
            foreach (string procName in new[] { "HuahuaToolbox", "HuahuaFilm", "core-engine", "yingce-engine", "node" })
            {
                try
                {
                    foreach (Process p in Process.GetProcessesByName(procName))
                    {
                        using (p)
                        {
                            try
                            {
                                string exePath = p.MainModule != null ? p.MainModule.FileName : "";
                                if (!string.IsNullOrEmpty(exePath) &&
                                    Path.GetFullPath(exePath).StartsWith(prefix, StringComparison.OrdinalIgnoreCase))
                                {
                                    p.Kill();
                                    p.WaitForExit(2000);
                                }
                            }
                            catch { }
                        }
                    }
                }
                catch { }
            }
            Thread.Sleep(80);
        }
    }

    internal static class UninstPalette
    {
        public static readonly Color BgCanvas = Color.FromArgb(250, 246, 240);       // #FAF6F0
        public static readonly Color TitleBarBg = Color.FromArgb(245, 239, 230);     // #F5EFE6
        public static readonly Color CardBg = Color.FromArgb(255, 253, 249);         // #FFFDF9
        public static readonly Color CardBorder = Color.FromArgb(234, 224, 210);     // #EAE0D2
        public static readonly Color WindowBorder = Color.FromArgb(224, 211, 193);

        public static readonly Color AmberStart = Color.FromArgb(230, 138, 46);      // #E68A2E
        public static readonly Color AmberEnd = Color.FromArgb(244, 176, 74);        // #F4B04A
        public static readonly Color ApricotSoft = Color.FromArgb(253, 242, 227);    // #FDF2E3
        public static readonly Color ApricotBorder = Color.FromArgb(243, 217, 180);

        public static readonly Color GreenMain = Color.FromArgb(7, 193, 96);         // #07C160
        public static readonly Color GreenSoft = Color.FromArgb(234, 249, 240);      // #EAF9F0
        public static readonly Color GreenBorder = Color.FromArgb(196, 235, 212);
        public static readonly Color GreenText = Color.FromArgb(11, 135, 70);        // #0B8746
        public static readonly Color GreenBody = Color.FromArgb(38, 108, 72);

        public static readonly Color DangerStart = Color.FromArgb(212, 74, 64);
        public static readonly Color DangerEnd = Color.FromArgb(232, 102, 90);
        public static readonly Color DangerHoverStart = Color.FromArgb(194, 60, 50);
        public static readonly Color DangerHoverEnd = Color.FromArgb(218, 86, 74);
        public static readonly Color DangerText = Color.FromArgb(166, 66, 54);

        public static readonly Color InkPrimary = Color.FromArgb(43, 33, 24);        // #2B2118
        public static readonly Color InkSecondary = Color.FromArgb(123, 104, 87);    // #7B6857
        public static readonly Color InkMuted = Color.FromArgb(164, 147, 130);
    }

    internal static class UninstGdi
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
                using (Stream s = Assembly.GetExecutingAssembly().GetManifestResourceStream(resourceName))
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
            GraphicsState st = g.Save();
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
                g.Restore(st);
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
                g.DrawLines(pen, new PointF[]
                {
                    new PointF(x + w * 0.22f, y + h * 0.54f),
                    new PointF(x + w * 0.43f, y + h * 0.75f),
                    new PointF(x + w * 0.80f, y + h * 0.28f)
                });
            }
        }

        public static void DrawFallbackKitten(Graphics g, RectangleF rect, bool darkBackdrop)
        {
            GraphicsState st = g.Save();
            try
            {
                using (GraphicsPath clip = RoundedRect(rect, rect.Width * 0.24f))
                {
                    g.SetClip(clip, CombineMode.Intersect);
                    if (darkBackdrop)
                    {
                        using (var bg = new LinearGradientBrush(rect, Color.FromArgb(46, 30, 28), Color.FromArgb(26, 17, 20), 65f))
                            g.FillRectangle(bg, rect);
                    }
                    else
                    {
                        using (var bg = new SolidBrush(UninstPalette.ApricotSoft))
                            g.FillRectangle(bg, rect);
                    }

                    float cx = rect.X + rect.Width * 0.50f;
                    float cy = rect.Y + rect.Height * 0.54f;
                    float fw = rect.Width * 0.64f;
                    float fh = rect.Height * 0.54f;

                    PointF[] leftEar = new PointF[]
                    {
                        new PointF(cx - fw * 0.40f, cy - fh * 0.16f),
                        new PointF(cx - fw * 0.44f, cy - fh * 0.65f),
                        new PointF(cx - fw * 0.10f, cy - fh * 0.42f)
                    };
                    PointF[] rightEar = new PointF[]
                    {
                        new PointF(cx + fw * 0.40f, cy - fh * 0.16f),
                        new PointF(cx + fw * 0.44f, cy - fh * 0.65f),
                        new PointF(cx + fw * 0.10f, cy - fh * 0.42f)
                    };
                    using (var earBrush = new SolidBrush(Color.FromArgb(228, 152, 54)))
                    using (var innerEar = new SolidBrush(Color.FromArgb(245, 172, 180)))
                    using (var stroke = new Pen(Color.FromArgb(124, 68, 18), Math.Max(1.1f, rect.Width * 0.022f)))
                    {
                        g.FillPolygon(earBrush, leftEar);
                        g.FillPolygon(earBrush, rightEar);
                        g.DrawPolygon(stroke, leftEar);
                        g.DrawPolygon(stroke, rightEar);

                        g.FillPolygon(innerEar, new PointF[]
                        {
                            new PointF(cx - fw * 0.34f, cy - fh * 0.24f),
                            new PointF(cx - fw * 0.37f, cy - fh * 0.53f),
                            new PointF(cx - fw * 0.17f, cy - fh * 0.38f)
                        });
                        g.FillPolygon(innerEar, new PointF[]
                        {
                            new PointF(cx + fw * 0.34f, cy - fh * 0.24f),
                            new PointF(cx + fw * 0.37f, cy - fh * 0.53f),
                            new PointF(cx + fw * 0.17f, cy - fh * 0.38f)
                        });

                        RectangleF faceRect = new RectangleF(cx - fw * 0.5f, cy - fh * 0.5f, fw, fh);
                        using (var fur = new LinearGradientBrush(faceRect, Color.FromArgb(250, 206, 118), Color.FromArgb(228, 146, 48), 90f))
                            g.FillEllipse(fur, faceRect);
                        using (var cream = new SolidBrush(Color.FromArgb(255, 245, 224)))
                            g.FillEllipse(cream, cx - fw * 0.38f, cy + fh * 0.02f, fw * 0.76f, fh * 0.46f);
                        g.DrawEllipse(stroke, faceRect);

                        float eyeR = fw * 0.125f;
                        float eyeY = cy - fh * 0.04f;
                        using (var iris = new SolidBrush(Color.FromArgb(30, 142, 86)))
                        using (var pupil = new SolidBrush(Color.FromArgb(22, 34, 28)))
                        {
                            foreach (float sign in new float[] { -1f, 1f })
                            {
                                float ex = cx + sign * fw * 0.20f;
                                g.FillEllipse(iris, ex - eyeR, eyeY - eyeR, eyeR * 2f, eyeR * 2f);
                                g.FillEllipse(pupil, ex - eyeR * 0.56f, eyeY - eyeR * 0.56f, eyeR * 1.12f, eyeR * 1.12f);
                                g.FillEllipse(Brushes.White, ex - eyeR * 0.44f, eyeY - eyeR * 0.50f, eyeR * 0.46f, eyeR * 0.46f);
                            }
                        }

                        using (var nose = new SolidBrush(Color.FromArgb(240, 124, 146)))
                        {
                            float nw = fw * 0.11f;
                            g.FillPolygon(nose, new PointF[]
                            {
                                new PointF(cx - nw * 0.5f, cy + fh * 0.12f),
                                new PointF(cx + nw * 0.5f, cy + fh * 0.12f),
                                new PointF(cx, cy + fh * 0.20f)
                            });
                        }
                        using (var mouthPen = new Pen(Color.FromArgb(116, 62, 22), Math.Max(1.0f, rect.Width * 0.018f)))
                        {
                            mouthPen.StartCap = LineCap.Round;
                            mouthPen.EndCap = LineCap.Round;
                            g.DrawArc(mouthPen, cx - fw * 0.14f, cy + fh * 0.16f, fw * 0.14f, fh * 0.14f, 10f, 160f);
                            g.DrawArc(mouthPen, cx, cy + fh * 0.16f, fw * 0.14f, fh * 0.14f, 10f, 160f);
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

    internal enum UninstButtonKind
    {
        DangerGradient,
        AmberGradient,
        Secondary,
        TitleClose
    }

    internal sealed class UninstButton : Control
    {
        private readonly UninstButtonKind kind;
        private readonly float radius;
        private bool hovered;
        private bool pressed;

        public UninstButton(UninstButtonKind btnKind, float cornerRadius)
        {
            kind = btnKind;
            radius = cornerRadius;
            SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.UserPaint |
                     ControlStyles.OptimizedDoubleBuffer | ControlStyles.SupportsTransparentBackColor |
                     ControlStyles.Selectable, true);
            BackColor = Color.Transparent;
            Cursor = Cursors.Hand;
        }

        protected override void OnMouseEnter(EventArgs e) { hovered = true; Invalidate(); base.OnMouseEnter(e); }
        protected override void OnMouseLeave(EventArgs e) { hovered = false; pressed = false; Invalidate(); base.OnMouseLeave(e); }
        protected override void OnMouseDown(MouseEventArgs e) { if (e.Button == MouseButtons.Left) { pressed = true; Invalidate(); } base.OnMouseDown(e); }
        protected override void OnMouseUp(MouseEventArgs e) { pressed = false; Invalidate(); base.OnMouseUp(e); }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            UninstGdi.ConfigureHighQuality(g);
            RectangleF bounds = new RectangleF(0.5f, 0.5f, Width - 1.5f, Height - 1.5f);

            if (kind == UninstButtonKind.TitleClose)
            {
                Color bg = Color.Transparent;
                Color glyph = Enabled ? UninstPalette.InkSecondary : UninstPalette.InkMuted;
                if (Enabled && hovered)
                {
                    bg = pressed ? Color.FromArgb(196, 62, 52) : Color.FromArgb(224, 82, 70);
                    glyph = Color.White;
                }
                if (bg != Color.Transparent)
                {
                    using (GraphicsPath p = UninstGdi.RoundedRect(bounds, radius))
                    using (var b = new SolidBrush(bg))
                        g.FillPath(b, p);
                }
                float cx = Width / 2f;
                float cy = Height / 2f;
                float s = Math.Min(Width, Height) * 0.16f;
                using (var pen = new Pen(glyph, Math.Max(1.4f, Width * 0.05f)))
                {
                    pen.StartCap = LineCap.Round;
                    pen.EndCap = LineCap.Round;
                    g.DrawLine(pen, cx - s, cy - s, cx + s, cy + s);
                    g.DrawLine(pen, cx + s, cy - s, cx - s, cy + s);
                }
                return;
            }

            using (GraphicsPath path = UninstGdi.RoundedRect(bounds, radius))
            {
                if (kind == UninstButtonKind.DangerGradient || kind == UninstButtonKind.AmberGradient)
                {
                    Color c1;
                    Color c2;
                    if (!Enabled)
                    {
                        c1 = Color.FromArgb(216, 202, 188);
                        c2 = Color.FromArgb(224, 212, 200);
                    }
                    else if (kind == UninstButtonKind.DangerGradient)
                    {
                        c1 = hovered ? UninstPalette.DangerHoverStart : UninstPalette.DangerStart;
                        c2 = hovered ? UninstPalette.DangerHoverEnd : UninstPalette.DangerEnd;
                    }
                    else
                    {
                        c1 = hovered ? Color.FromArgb(215, 122, 32) : UninstPalette.AmberStart;
                        c2 = hovered ? Color.FromArgb(236, 160, 52) : UninstPalette.AmberEnd;
                    }
                    using (var lg = new LinearGradientBrush(bounds, c1, c2, 12f))
                        g.FillPath(lg, path);

                    g.TextRenderingHint = TextRenderingHint.AntiAliasGridFit;
                    using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    using (var tb = new SolidBrush(Color.White))
                        g.DrawString(Text, Font, tb, bounds, sf);
                }
                else
                {
                    Color fill = !Enabled ? Color.FromArgb(246, 241, 234)
                               : hovered ? UninstPalette.ApricotSoft
                               : UninstPalette.CardBg;
                    Color border = hovered ? UninstPalette.AmberStart : Color.FromArgb(222, 208, 190);
                    Color fg = !Enabled ? UninstPalette.InkMuted : UninstPalette.InkPrimary;
                    using (var b = new SolidBrush(fill)) g.FillPath(b, path);
                    using (var p = new Pen(border, 1f)) g.DrawPath(p, path);
                    using (var sf = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
                    using (var tb = new SolidBrush(fg))
                        g.DrawString(Text, Font, tb, bounds, sf);
                }
            }
        }
    }

    internal sealed class UninstCheckBox : Control
    {
        private readonly float scale;
        private bool isChecked;
        private bool hovered;

        public bool Checked
        {
            get { return isChecked; }
            set { if (isChecked != value) { isChecked = value; Invalidate(); } }
        }

        public UninstCheckBox(float dpiScale)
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

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            UninstGdi.ConfigureHighQuality(g);
            float boxSz = 16.5f * scale;
            float boxY = (Height - boxSz) / 2f;
            RectangleF boxRect = new RectangleF(1f, boxY, boxSz, boxSz);

            using (GraphicsPath bp = UninstGdi.RoundedRect(boxRect, 4.5f * scale))
            {
                if (isChecked)
                {
                    using (var b = new SolidBrush(UninstPalette.DangerStart)) g.FillPath(b, bp);
                    UninstGdi.DrawCheckGlyph(g, boxRect, Color.White, Math.Max(1.6f, 1.9f * scale));
                }
                else
                {
                    using (var b = new SolidBrush(Color.White)) g.FillPath(b, bp);
                    using (var p = new Pen(hovered ? UninstPalette.DangerStart : Color.FromArgb(208, 194, 176), Math.Max(1.2f, 1.3f * scale)))
                        g.DrawPath(p, bp);
                }
            }

            float tx = boxSz + 9f * scale;
            using (var sf = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            using (var tb = new SolidBrush(Enabled ? UninstPalette.DangerText : UninstPalette.InkMuted))
            {
                g.DrawString(Text, Font, tb, new RectangleF(tx, 0f, Math.Max(10f, Width - tx), Height), sf);
            }
        }
    }

    internal sealed class UninstallerForm : Form
    {
        private const int LogicalWidth = 560;
        private const int LogicalHeight = 380;
        private const int TitleBarHeight = 48;

        private readonly string installDir;
        private readonly float dpiScale;
        private Bitmap bmpLogo;
        private Bitmap bmpWave;
        private bool win11Rounded;

        private bool isRunning;
        private bool isCompleted;
        private string statusMessage = "准备就绪，等待确认";
        private UninstallSummary finishedSummary;

        private UninstButton closeBtn;
        private UninstCheckBox purgeUserDataChk;
        private UninstButton cancelBtn;
        private UninstButton uninstallBtn;
        private UninstButton doneCloseBtn;

        public UninstallerForm(string resolvedDir)
        {
            installDir = resolvedDir;
            AutoScaleMode = AutoScaleMode.None;
            FormBorderStyle = FormBorderStyle.None;
            StartPosition = FormStartPosition.CenterScreen;
            BackColor = UninstPalette.BgCanvas;
            Text = "花花工具箱 卸载程序";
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

            bmpLogo = UninstGdi.LoadEmbeddedBitmap("HuahuaLogo.png");
            bmpWave = UninstGdi.LoadEmbeddedBitmap("HuahuaWave.png");

            closeBtn = new UninstButton(UninstButtonKind.TitleClose, Sf(8f));
            closeBtn.SetBounds(S(LogicalWidth - 40), S(8), S(32), S(32));
            closeBtn.Click += delegate
            {
                if (!isRunning) Close();
            };

            purgeUserDataChk = new UninstCheckBox(dpiScale)
            {
                Text = "同时清理本地个人数据目录（默认不勾选，强烈建议保留画布与聊天记录）",
                Checked = false,
                Font = UiFont(11.4f, FontStyle.Regular)
            };
            purgeUserDataChk.SetBounds(S(40), S(TitleBarHeight + 214), S(482), S(32));

            cancelBtn = new UninstButton(UninstButtonKind.Secondary, Sf(11f))
            {
                Text = "取消",
                Font = UiFont(12.8f, FontStyle.Bold)
            };
            cancelBtn.SetBounds(S(284), S(TitleBarHeight + 272), S(102), S(40));
            cancelBtn.Click += delegate { Close(); };

            uninstallBtn = new UninstButton(UninstButtonKind.DangerGradient, Sf(11f))
            {
                Text = "确认卸载",
                Font = UiFont(13.2f, FontStyle.Bold)
            };
            uninstallBtn.SetBounds(S(398), S(TitleBarHeight + 272), S(138), S(40));
            uninstallBtn.Click += OnUninstallClick;

            doneCloseBtn = new UninstButton(UninstButtonKind.AmberGradient, Sf(12f))
            {
                Text = "完成并关闭",
                Font = UiFont(13.8f, FontStyle.Bold),
                Visible = false
            };
            doneCloseBtn.SetBounds(S(190), S(TitleBarHeight + 272), S(180), S(42));
            doneCloseBtn.Click += delegate { Close(); };

            Controls.AddRange(new Control[] { closeBtn, purgeUserDataChk, cancelBtn, uninstallBtn, doneCloseBtn });
        }

        private float DetectDpiScale()
        {
            return NativeWin32.GetSystemDpiScale();
        }

        private int S(int logicalPx) { return (int)Math.Round(logicalPx * dpiScale); }
        private float Sf(float logicalPx) { return logicalPx * dpiScale; }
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
            if (!win11Rounded) ApplyFallbackRegion();
        }

        protected override void OnResize(EventArgs e)
        {
            base.OnResize(e);
            if (IsHandleCreated && !win11Rounded) ApplyFallbackRegion();
        }

        protected override void OnSizeChanged(EventArgs e)
        {
            base.OnSizeChanged(e);
            if (IsHandleCreated && !win11Rounded) ApplyFallbackRegion();
        }

        protected override void OnShown(EventArgs e)
        {
            base.OnShown(e);
            if (IsHandleCreated && !win11Rounded) ApplyFallbackRegion();
        }

        private void ApplyFallbackRegion()
        {
            if (Width <= 0 || Height <= 0) return;
            using (GraphicsPath p = UninstGdi.RoundedRect(new RectangleF(0, 0, Width, Height), Sf(14f)))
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
                if (bmpLogo != null) { bmpLogo.Dispose(); bmpLogo = null; }
                if (bmpWave != null) { bmpWave.Dispose(); bmpWave = null; }
            }
            base.Dispose(disposing);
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
            UninstGdi.ConfigureHighQuality(g);

            // Title bar
            using (var tb = new SolidBrush(UninstPalette.TitleBarBg))
                g.FillRectangle(tb, 0, 0, Width, S(TitleBarHeight));
            using (var div = new Pen(UninstPalette.CardBorder, 1f))
                g.DrawLine(div, 0, S(TitleBarHeight) - 0.5f, Width, S(TitleBarHeight) - 0.5f);

            RectangleF iconRect = new RectangleF(Sf(16f), Sf(11f), Sf(26f), Sf(26f));
            if (bmpLogo != null)
                UninstGdi.DrawRoundedImage(g, bmpLogo, iconRect, Sf(7f));
            else
                UninstGdi.DrawFallbackKitten(g, iconRect, true);

            using (var tFont = UiFont(14f, FontStyle.Bold))
            using (var sFont = UiFont(11.6f, FontStyle.Regular))
            using (var ink = new SolidBrush(UninstPalette.InkPrimary))
            using (var muted = new SolidBrush(UninstPalette.InkSecondary))
            using (var sf = new StringFormat { LineAlignment = StringAlignment.Center })
            {
                g.DrawString("花花工具箱", tFont, ink, new RectangleF(Sf(50f), 0, Sf(100f), Sf(TitleBarHeight)), sf);
                using (var sep = new Pen(Color.FromArgb(215, 200, 180), 1f))
                    g.DrawLine(sep, Sf(134f), Sf(15f), Sf(134f), Sf(33f));
                g.DrawString("安全卸载向导", sFont, muted, new RectangleF(Sf(145f), 0, Sf(140f), Sf(TitleBarHeight)), sf);
            }

            if (!isCompleted)
            {
                PaintConfirmBody(g);
            }
            else
            {
                PaintCompletedBody(g);
            }

            // Outer frame stroke
            if (win11Rounded)
            {
                using (var border = new Pen(UninstPalette.WindowBorder, 1f))
                    g.DrawRectangle(border, 0.5f, 0.5f, Width - 1.5f, Height - 1.5f);
            }
            else
            {
                using (GraphicsPath fp = UninstGdi.RoundedRect(new RectangleF(0.5f, 0.5f, Width - 1.5f, Height - 1.5f), Sf(14f)))
                using (var border = new Pen(UninstPalette.WindowBorder, 1.2f))
                    g.DrawPath(border, fp);
            }
        }

        private void PaintConfirmBody(Graphics g)
        {
            float baseY = Sf(TitleBarHeight);

            // Header kitten avatar halo
            RectangleF halo = new RectangleF(Sf(24f), baseY + Sf(18f), Sf(64f), Sf(64f));
            using (var hb = new SolidBrush(UninstPalette.ApricotSoft))
            using (var hbo = new Pen(UninstPalette.ApricotBorder, Sf(1.5f)))
            {
                g.FillEllipse(hb, halo);
                g.DrawEllipse(hbo, halo);
            }
            RectangleF catR = new RectangleF(halo.X + Sf(5f), halo.Y + Sf(5f), halo.Width - Sf(10f), halo.Height - Sf(10f));
            if (bmpWave != null)
            {
                g.DrawImage(bmpWave, catR);
            }
            else if (bmpLogo != null)
            {
                UninstGdi.DrawRoundedImage(g, bmpLogo, catR, catR.Width / 2f);
            }
            else
            {
                UninstGdi.DrawFallbackKitten(g, catR, false);
            }

            using (var hFont = UiFont(18.5f, FontStyle.Bold))
            using (var pFont = UiFont(11.6f, FontStyle.Regular))
            using (var ink = new SolidBrush(UninstPalette.InkPrimary))
            using (var sub = new SolidBrush(UninstPalette.InkSecondary))
            using (var sf = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center, Trimming = StringTrimming.EllipsisPath, FormatFlags = StringFormatFlags.NoWrap })
            {
                g.DrawString("卸载 花花工具箱", hFont, ink, new RectangleF(Sf(102f), baseY + Sf(20f), Sf(430f), Sf(28f)), sf);
                g.DrawString("程序目录：" + installDir, pFont, sub, new RectangleF(Sf(102f), baseY + Sf(52f), Sf(434f), Sf(22f)), sf);
            }

            // Data protection assurance card (24, 98, 512, 94)
            RectangleF safeCard = new RectangleF(Sf(24f), baseY + Sf(98f), Sf(512f), Sf(94f));
            using (GraphicsPath sp = UninstGdi.RoundedRect(safeCard, Sf(14f)))
            using (var bg = new SolidBrush(UninstPalette.GreenSoft))
            using (var bdr = new Pen(UninstPalette.GreenBorder, 1f))
            {
                g.FillPath(bg, sp);
                g.DrawPath(bdr, sp);
            }

            RectangleF chkCircle = new RectangleF(safeCard.X + Sf(16f), safeCard.Y + Sf(16f), Sf(26f), Sf(26f));
            using (var gb = new SolidBrush(UninstPalette.GreenMain)) g.FillEllipse(gb, chkCircle);
            UninstGdi.DrawCheckGlyph(g, chkCircle, Color.White, Math.Max(1.8f, Sf(2.2f)));

            using (var sTitleFont = UiFont(13f, FontStyle.Bold))
            using (var sBodyFont = UiFont(11.4f, FontStyle.Regular))
            using (var gt = new SolidBrush(UninstPalette.GreenText))
            using (var gb = new SolidBrush(UninstPalette.GreenBody))
            {
                g.DrawString("仅移除程序受管文件，完整保留你的个人项目与本地数据", sTitleFont, gt,
                    new RectangleF(safeCard.X + Sf(52f), safeCard.Y + Sf(16f), safeCard.Width - Sf(68f), Sf(24f)));
                g.DrawString("严格按照 SHA-256 受管清单精准清理程序本体、快捷方式与卸载登记项，\n安装目录内的自定义文件及你的画布、剧本与聊天记录绝不会被误删。",
                    sBodyFont, gb, new RectangleF(safeCard.X + Sf(52f), safeCard.Y + Sf(44f), safeCard.Width - Sf(68f), Sf(40f)));
            }

            // Optional purge container card (24, 204, 512, 52)
            RectangleF purgeCard = new RectangleF(Sf(24f), baseY + Sf(204f), Sf(512f), Sf(52f));
            using (GraphicsPath pp = UninstGdi.RoundedRect(purgeCard, Sf(12f)))
            using (var bg = new SolidBrush(UninstPalette.CardBg))
            using (var bdr = new Pen(UninstPalette.CardBorder, 1f))
            {
                g.FillPath(bg, pp);
                g.DrawPath(bdr, pp);
            }

            // Bottom status line
            using (var stFont = UiFont(11.8f, FontStyle.Regular))
            using (var sb = new SolidBrush(isRunning ? UninstPalette.AmberStart : UninstPalette.InkSecondary))
            using (var sf = new StringFormat { Alignment = StringAlignment.Near, LineAlignment = StringAlignment.Center })
            {
                g.DrawString(statusMessage, stFont, sb, new RectangleF(Sf(24f), baseY + Sf(276f), Sf(246f), Sf(32f)), sf);
            }
        }

        private void PaintCompletedBody(Graphics g)
        {
            float baseY = Sf(TitleBarHeight);

            float haloSz = Sf(84f);
            RectangleF halo = new RectangleF((Width - haloSz) / 2f, baseY + Sf(20f), haloSz, haloSz);
            using (var hb = new SolidBrush(UninstPalette.ApricotSoft))
            using (var hbo = new Pen(UninstPalette.ApricotBorder, Sf(1.6f)))
            {
                g.FillEllipse(hb, halo);
                g.DrawEllipse(hbo, halo);
            }
            RectangleF catR = new RectangleF(halo.X + Sf(6f), halo.Y + Sf(6f), halo.Width - Sf(12f), halo.Height - Sf(12f));
            if (bmpWave != null) g.DrawImage(bmpWave, catR);
            else if (bmpLogo != null) UninstGdi.DrawRoundedImage(g, bmpLogo, catR, catR.Width / 2f);
            else UninstGdi.DrawFallbackKitten(g, catR, false);

            RectangleF chk = new RectangleF(halo.Right - Sf(22f), halo.Bottom - Sf(24f), Sf(24f), Sf(24f));
            using (var wb = new SolidBrush(UninstPalette.BgCanvas)) g.FillEllipse(wb, chk.X - Sf(2f), chk.Y - Sf(2f), chk.Width + Sf(4f), chk.Height + Sf(4f));
            using (var gb = new SolidBrush(UninstPalette.GreenMain)) g.FillEllipse(gb, chk);
            UninstGdi.DrawCheckGlyph(g, chk, Color.White, Math.Max(1.8f, Sf(2.2f)));

            using (var pillFont = UiFont(11.4f, FontStyle.Bold))
            using (var headFont = UiFont(19.5f, FontStyle.Bold))
            using (var bodyFont = UiFont(12f, FontStyle.Bold))
            using (var noteFont = UiFont(11.4f, FontStyle.Regular))
            using (var sfCenter = new StringFormat { Alignment = StringAlignment.Center, LineAlignment = StringAlignment.Center })
            {
                RectangleF pill = new RectangleF((Width - Sf(156f)) / 2f, baseY + Sf(114f), Sf(156f), Sf(24f));
                using (GraphicsPath pp = UninstGdi.RoundedRect(pill, Sf(12f)))
                using (var pb = new SolidBrush(UninstPalette.GreenSoft))
                using (var pbo = new Pen(UninstPalette.GreenBorder, 1f))
                using (var pt = new SolidBrush(UninstPalette.GreenText))
                {
                    g.FillPath(pb, pp);
                    g.DrawPath(pbo, pp);
                    g.DrawString("已安全移除受管程序", pillFont, pt, pill, sfCenter);
                }

                using (var ink = new SolidBrush(UninstPalette.InkPrimary))
                {
                    g.DrawString("花花工具箱 已完成卸载", headFont, ink,
                        new RectangleF(Sf(24f), baseY + Sf(146f), Width - Sf(48f), Sf(30f)), sfCenter);
                }

                RectangleF sumCard = new RectangleF(Sf(32f), baseY + Sf(186f), Width - Sf(64f), Sf(68f));
                using (GraphicsPath sp = UninstGdi.RoundedRect(sumCard, Sf(12f)))
                using (var bg = new SolidBrush(UninstPalette.CardBg))
                using (var bdr = new Pen(UninstPalette.CardBorder, 1f))
                {
                    g.FillPath(bg, sp);
                    g.DrawPath(bdr, sp);
                }

                int removed = finishedSummary != null ? finishedSummary.RemovedManagedFiles : 0;
                int preserved = finishedSummary != null ? finishedSummary.PreservedCustomOrModifiedFiles : 0;
                string line1 = string.Format(
                    CultureInfo.InvariantCulture,
                    "已移除 {0} 项受管程序文件  ·  保留 {1} 项用户自定义文件",
                    removed, preserved);
                string line2 = (finishedSummary != null && finishedSummary.PurgedPersonalAppData)
                    ? "已按你的勾选同步清理本地个人数据目录，期待与你再次相见。"
                    : "你的个人项目与本地数据已完整保留，随时可重新安装花花工具箱。";

                using (var b1 = new SolidBrush(UninstPalette.InkPrimary))
                using (var b2 = new SolidBrush(UninstPalette.InkSecondary))
                {
                    g.DrawString(line1, bodyFont, b1, new RectangleF(sumCard.X + Sf(10f), sumCard.Y + Sf(12f), sumCard.Width - Sf(20f), Sf(22f)), sfCenter);
                    g.DrawString(line2, noteFont, b2, new RectangleF(sumCard.X + Sf(10f), sumCard.Y + Sf(38f), sumCard.Width - Sf(20f), Sf(20f)), sfCenter);
                }
            }
        }

        private async void OnUninstallClick(object sender, EventArgs e)
        {
            if (isRunning) return;
            if (purgeUserDataChk.Checked &&
                MessageBox.Show(this, "你勾选了清理个人数据。所有画布、素材、聊天记录和账号信息都会从这台电脑永久删除，无法恢复。\n\n确定要一起删除吗？",
                    "花花工具箱 卸载", MessageBoxButtons.YesNo, MessageBoxIcon.Warning, MessageBoxDefaultButton.Button2) != DialogResult.Yes)
            {
                return;
            }
            isRunning = true;
            uninstallBtn.Enabled = false;
            cancelBtn.Enabled = false;
            purgeUserDataChk.Enabled = false;
            closeBtn.Enabled = false;
            statusMessage = "正在安全移除受管程序文件…";
            Invalidate();

            bool deleteData = purgeUserDataChk.Checked;
            try
            {
                UninstallSummary res = await Task.Run(() => UninstallProgram.ExecuteUninstall(installDir, deleteData));
                finishedSummary = res;
                isRunning = false;
                isCompleted = true;
                closeBtn.Enabled = true;
                purgeUserDataChk.Visible = false;
                cancelBtn.Visible = false;
                uninstallBtn.Visible = false;
                doneCloseBtn.Visible = true;
                Invalidate();
            }
            catch (Exception ex)
            {
                isRunning = false;
                uninstallBtn.Enabled = true;
                cancelBtn.Enabled = true;
                purgeUserDataChk.Enabled = true;
                closeBtn.Enabled = true;
                statusMessage = "卸载中止，请查看错误提示";
                Invalidate();
                MessageBox.Show(this, ex.Message, "花花工具箱 卸载失败", MessageBoxButtons.OK, MessageBoxIcon.Error);
            }
        }
    }
}
