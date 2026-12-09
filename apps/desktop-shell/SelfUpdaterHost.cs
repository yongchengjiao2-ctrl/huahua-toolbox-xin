using System;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Security.Cryptography;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Win32;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Native desktop host for seamless in-app self-updates.
    /// Enforces 4 security gates (path/.exe/non-self, PE MZ header, live SHA-256 verification,
    /// and safe install-directory resolution) before launching the new Setup.exe with
    /// --silent --install-dir --wait-pid --relaunch [--update-ui] and gracefully shutting down.
    /// </summary>
    internal static class SelfUpdaterHost
    {
        private const string UninstallRegSubKey = @"Software\Microsoft\Windows\CurrentVersion\Uninstall\HuahuaToolboxV6";

        public static string ResolveInstallDirectory()
        {
            try
            {
                string baseDir = Path.GetFullPath(AppDomain.CurrentDomain.BaseDirectory)
                    .TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar);
                if (!string.IsNullOrEmpty(baseDir) &&
                    File.Exists(Path.Combine(baseDir, "HuahuaToolbox.exe")) &&
                    !IsSourceDevDirectory(baseDir))
                {
                    return baseDir;
                }
            }
            catch { }

            try
            {
                using (RegistryKey key = Registry.CurrentUser.OpenSubKey(UninstallRegSubKey))
                {
                    if (key != null)
                    {
                        string loc = Convert.ToString(key.GetValue("InstallLocation")) ?? "";
                        if (!string.IsNullOrWhiteSpace(loc))
                        {
                            string fullLoc = Path.GetFullPath(loc.Trim())
                                .TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar);
                            if (Directory.Exists(fullLoc))
                            {
                                return fullLoc;
                            }
                        }
                    }
                }
            }
            catch { }

            return Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "Programs",
                "HuahuaToolboxV6");
        }

        private static bool IsSourceDevDirectory(string dir)
        {
            if (string.IsNullOrWhiteSpace(dir)) return false;
            // Real installed copies always contain managed-files.sha256 from Setup.exe.
            if (File.Exists(Path.Combine(dir, "managed-files.sha256")))
            {
                return false;
            }
            try
            {
                string cur = Path.GetFullPath(dir);
                for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
                {
                    if (File.Exists(Path.Combine(cur, "apps", "desktop-shell", "Program.cs")) &&
                        File.Exists(Path.Combine(cur, "services", "core-engine", "go.mod")))
                    {
                        return true;
                    }
                    cur = Path.GetDirectoryName(cur);
                }
            }
            catch { }
            return false;
        }

        public static void ApplyDownloadedUpdate(
            Form ownerShell,
            string installerPath,
            string expectedSha256,
            bool showMiniUi,
            Action shutdownCoreCallback,
            Action<bool, string> notifyWebCallback)
        {
            Action<bool, string> safeNotify = delegate(bool ok, string msg)
            {
                if (notifyWebCallback == null) return;
                if (ownerShell != null && !ownerShell.IsDisposed && ownerShell.IsHandleCreated && ownerShell.InvokeRequired)
                {
                    try
                    {
                        ownerShell.BeginInvoke(new Action(delegate
                        {
                            notifyWebCallback(ok, msg);
                        }));
                    }
                    catch { }
                }
                else
                {
                    notifyWebCallback(ok, msg);
                }
            };

            Task.Run(delegate
            {
                try
                {
                    // Gate 1: Non-empty path, file exists, .exe extension, and NOT currently running HuahuaToolbox.exe itself.
                    if (string.IsNullOrWhiteSpace(installerPath))
                    {
                        safeNotify(false, "未提供有效的安装包路径。");
                        return;
                    }
                    string fullInstaller = Path.GetFullPath(installerPath.Trim().Trim('"'));
                    if (!File.Exists(fullInstaller))
                    {
                        safeNotify(false, "安装包文件不存在：" + fullInstaller);
                        return;
                    }
                    if (!string.Equals(Path.GetExtension(fullInstaller), ".exe", StringComparison.OrdinalIgnoreCase))
                    {
                        safeNotify(false, "安全拦截：仅允许执行 .exe 格式的安装程序。");
                        return;
                    }
                    string currentSelfExe = "";
                    try { currentSelfExe = Path.GetFullPath(Application.ExecutablePath); } catch { }
                    if (!string.IsNullOrEmpty(currentSelfExe) &&
                        string.Equals(fullInstaller, currentSelfExe, StringComparison.OrdinalIgnoreCase))
                    {
                        safeNotify(false, "安全拦截：更新安装包不能指向正在运行的程序自身。");
                        return;
                    }

                    // Gate 2: Verify Windows PE "MZ" (0x4D 0x5A) magic header.
                    if (!HasPeMzHeader(fullInstaller))
                    {
                        safeNotify(false, "安全拦截：目标文件不是有效的 Windows 可执行安装包（缺少 PE MZ 文件头）。");
                        return;
                    }

                    // Gate 3: Fail-Closed — strictly require a 64-hex SHA-256 fingerprint and verify full file SHA-256 on disk.
                    string cleanExpected = (expectedSha256 ?? "").Trim();
                    if (string.IsNullOrWhiteSpace(cleanExpected))
                    {
                        safeNotify(false, "安全拦截：缺少安装包 SHA-256 校验指纹，已拒绝执行。");
                        return;
                    }
                    if (!IsValidSha256Hex(cleanExpected))
                    {
                        safeNotify(false, "安全拦截：期望的 SHA-256 指纹格式非法，已拒绝安装。");
                        return;
                    }
                    string actualSha = ComputeFileSha256(fullInstaller);
                    if (!string.Equals(actualSha, cleanExpected, StringComparison.OrdinalIgnoreCase))
                    {
                        safeNotify(false, "安全拦截：安装包现场 SHA-256 校验不通过，文件可能已损坏或被篡改，已中止更新！");
                        return;
                    }

                    // Gate 4: Resolve safe target installation directory.
                    string targetDir = ResolveInstallDirectory();
                    if (string.IsNullOrWhiteSpace(targetDir))
                    {
                        safeNotify(false, "无法确定覆盖安装目标目录，请手动运行安装包完成更新。");
                        return;
                    }
                    string fullTarget = Path.GetFullPath(targetDir).TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar);
                    string rootPath = (Path.GetPathRoot(fullTarget) ?? "").TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar);
                    if (string.Equals(fullTarget, rootPath, StringComparison.OrdinalIgnoreCase))
                    {
                        safeNotify(false, "安全拦截：拒绝将更新安装到磁盘根目录。");
                        return;
                    }

                    // Always copy installer to %TEMP% so the running updater is completely decoupled from targetDir & dataDir.
                    string tempCopy = Path.Combine(
                        Path.GetTempPath(),
                        "HuahuaToolbox-Update-" + DateTime.UtcNow.ToString("yyyyMMddHHmmssfff", CultureInfo.InvariantCulture) + ".exe");
                    File.Copy(fullInstaller, tempCopy, true);
                    string launchInstallerPath = tempCopy;

                    int currentPid = Process.GetCurrentProcess().Id;
                    string cliArgs = string.Format(
                        CultureInfo.InvariantCulture,
                        "--silent --install-dir \"{0}\" --wait-pid {1} --relaunch{2}",
                        fullTarget,
                        currentPid,
                        showMiniUi ? " --update-ui" : "");

                    var psi = new ProcessStartInfo(launchInstallerPath, cliArgs)
                    {
                        WorkingDirectory = Path.GetTempPath(),
                        UseShellExecute = true
                    };
                    Process launched = Process.Start(psi);
                    if (launched == null)
                    {
                        safeNotify(false, "无法拉起新版安装程序，请检查系统权限或手动打开安装包。");
                        return;
                    }
                    try { launched.Dispose(); } catch { }

                    // Schedule a hard background exit failsafe so no lingering thread or modal can block --wait-pid.
                    var hardExitThread = new System.Threading.Thread(delegate()
                    {
                        try { System.Threading.Thread.Sleep(950); } catch { }
                        try { Environment.Exit(0); } catch { }
                    });
                    hardExitThread.IsBackground = true;
                    hardExitThread.Start();

                    // Notify web UI, immediately hide main window, tear down WebView2 & core-engine, and close cleanly.
                    if (ownerShell != null && !ownerShell.IsDisposed && ownerShell.IsHandleCreated)
                    {
                        ownerShell.BeginInvoke(new Action(delegate
                        {
                            if (notifyWebCallback != null)
                            {
                                try { notifyWebCallback(true, "已启动更新程序，正在关闭当前窗口并打开新版本…"); } catch { }
                            }
                            try { ownerShell.Hide(); } catch { }
                            if (shutdownCoreCallback != null)
                            {
                                try { shutdownCoreCallback(); } catch { }
                            }
                            var exitTimer = new Timer { Interval = 120 };
                            exitTimer.Tick += delegate
                            {
                                exitTimer.Stop();
                                exitTimer.Dispose();
                                try
                                {
                                    if (!ownerShell.IsDisposed)
                                    {
                                        ownerShell.Close();
                                    }
                                }
                                catch { }
                                try
                                {
                                    Application.Exit();
                                }
                                catch { }
                            };
                            exitTimer.Start();
                        }));
                    }
                    else
                    {
                        safeNotify(true, "已启动更新程序，正在完成升级…");
                        if (shutdownCoreCallback != null)
                        {
                            try { shutdownCoreCallback(); } catch { }
                        }
                        try { Application.Exit(); } catch { }
                    }
                }
                catch (Exception ex)
                {
                    safeNotify(false, "启动自动更新失败：" + ex.Message);
                }
            });
        }

        private static bool HasPeMzHeader(string filePath)
        {
            using (FileStream fs = File.OpenRead(filePath))
            {
                if (fs.Length < 2) return false;
                int b0 = fs.ReadByte();
                int b1 = fs.ReadByte();
                return b0 == 0x4D && b1 == 0x5A;
            }
        }

        private static bool IsValidSha256Hex(string value)
        {
            if (string.IsNullOrEmpty(value) || value.Length != 64) return false;
            for (int i = 0; i < value.Length; i++)
            {
                char c = value[i];
                bool ok = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F');
                if (!ok) return false;
            }
            return true;
        }

        private static string ComputeFileSha256(string filePath)
        {
            using (FileStream fs = File.OpenRead(filePath))
            using (SHA256 sha = SHA256.Create())
            {
                byte[] hash = sha.ComputeHash(fs);
                var sb = new StringBuilder(64);
                for (int i = 0; i < hash.Length; i++)
                {
                    sb.Append(hash[i].ToString("x2", CultureInfo.InvariantCulture));
                }
                return sb.ToString();
            }
        }
    }
}
