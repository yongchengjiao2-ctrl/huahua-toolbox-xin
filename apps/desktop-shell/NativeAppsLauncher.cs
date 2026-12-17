using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Net;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Win32;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Shared path resolver and bidirectional runtime-links.json store consumed by
    /// HuahuaToolbox.exe, core-engine (runtimehub), and standalone HuahuaFilm.exe.
    /// </summary>
    internal static class RuntimeLinksStore
    {
        private static readonly object SyncRoot = new object();

        public static string GetDataRoot()
        {
            string envData = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
            if (!string.IsNullOrWhiteSpace(envData))
            {
                return envData.Trim();
            }
            return Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "HuahuaToolboxV6");
        }

        public static string GetRuntimeLinksPath()
        {
            return Path.Combine(GetDataRoot(), "runtime-links.json");
        }

        public static string ReadLink(string component)
        {
            if (string.IsNullOrWhiteSpace(component)) return "";
            string key = component.Trim().ToLowerInvariant();
            string dataRoot = GetDataRoot();
            string[] files = new[]
            {
                Path.Combine(dataRoot, "runtime-links.json"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolboxV6", "runtime-links.json"),
                Path.Combine(dataRoot, "data", "runtimehub", "linkedPaths.json")
            };

            foreach (string file in files)
            {
                try
                {
                    if (!File.Exists(file)) continue;
                    string raw = File.ReadAllText(file, Encoding.UTF8);
                    Dictionary<string, object> root = JsonHelper.ParseObject(raw);
                    if (root == null) continue;

                    // Flat runtime-links.json schema
                    object directVal;
                    if (TryGetCaseInsensitive(root, key, out directVal))
                    {
                        string s = directVal as string;
                        if (!string.IsNullOrWhiteSpace(s)) return s.Trim();
                    }

                    // Nested linkedPaths.json schema
                    object nestedObj;
                    if (TryGetCaseInsensitive(root, "linkedPaths", out nestedObj))
                    {
                        Dictionary<string, object> nested = nestedObj as Dictionary<string, object>;
                        object recObj;
                        if (nested != null && TryGetCaseInsensitive(nested, key, out recObj))
                        {
                            Dictionary<string, object> rec = recObj as Dictionary<string, object>;
                            if (rec != null)
                            {
                                string p = JsonHelper.GetString(rec, "path", "");
                                if (!string.IsNullOrWhiteSpace(p)) return p.Trim();
                            }
                        }
                    }
                }
                catch { }
            }
            return "";
        }

        public static bool SaveLink(string component, string targetPath)
        {
            if (string.IsNullOrWhiteSpace(component) || string.IsNullOrWhiteSpace(targetPath)) return false;
            string key = component.Trim().ToLowerInvariant();
            string val = targetPath.Trim();

            lock (SyncRoot)
            {
                try
                {
                    string file = GetRuntimeLinksPath();
                    string dir = Path.GetDirectoryName(file);
                    if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);

                    var map = new Dictionary<string, object>(StringComparer.OrdinalIgnoreCase);
                    if (File.Exists(file))
                    {
                        try
                        {
                            Dictionary<string, object> existing = JsonHelper.ParseObject(File.ReadAllText(file, Encoding.UTF8));
                            if (existing != null)
                            {
                                foreach (KeyValuePair<string, object> kv in existing)
                                {
                                    map[kv.Key] = kv.Value;
                                }
                            }
                        }
                        catch { }
                    }
                    map[key] = val;
                    map["updatedAt"] = DateTime.UtcNow.ToString("o", CultureInfo.InvariantCulture);

                    string tmp = file + "." + Guid.NewGuid().ToString("N").Substring(0, 6) + ".tmp";
                    File.WriteAllText(tmp, JsonHelper.Serialize(map), new UTF8Encoding(false));
                    if (File.Exists(file))
                    {
                        try
                        {
                            File.Replace(tmp, file, null);
                        }
                        catch
                        {
                            File.Delete(file);
                            File.Move(tmp, file);
                        }
                    }
                    else
                    {
                        File.Move(tmp, file);
                    }
                    return true;
                }
                catch
                {
                    return false;
                }
            }
        }

        private static bool TryGetCaseInsensitive(Dictionary<string, object> dict, string key, out object value)
        {
            value = null;
            if (dict == null || string.IsNullOrEmpty(key)) return false;
            if (dict.TryGetValue(key, out value)) return true;
            foreach (KeyValuePair<string, object> kv in dict)
            {
                if (string.Equals(kv.Key, key, StringComparison.OrdinalIgnoreCase))
                {
                    value = kv.Value;
                    return true;
                }
            }
            return false;
        }

        public static string NormalizeYingceDir(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean)) clean = Path.GetDirectoryName(clean);
                if (string.IsNullOrEmpty(clean) || !Directory.Exists(clean)) return "";

                var candidates = new List<string>
                {
                    clean,
                    Path.Combine(clean, "tools", "yingce"),
                    Path.Combine(clean, "yingce")
                };
                // Support Yingce 1.3.20–1.3.23 portable layout (<InstallRoot>\current.txt + <InstallRoot>\versions\<ver>)
                string currentTxt = Path.Combine(clean, "current.txt");
                if (File.Exists(currentTxt))
                {
                    try
                    {
                        string curVer = File.ReadAllText(currentTxt, Encoding.UTF8).Trim();
                        if (!string.IsNullOrEmpty(curVer) && curVer.IndexOfAny(new[] { '/', '\\', ':' }) < 0)
                        {
                            candidates.Add(Path.Combine(clean, "versions", curVer));
                        }
                    }
                    catch { }
                }
                string versionsRoot = Path.Combine(clean, "versions");
                if (Directory.Exists(versionsRoot))
                {
                    try
                    {
                        string[] verDirs = Directory.GetDirectories(versionsRoot);
                        Array.Sort(verDirs, StringComparer.OrdinalIgnoreCase);
                        for (int vi = verDirs.Length - 1; vi >= 0; vi--)
                        {
                            candidates.Add(verDirs[vi]);
                        }
                    }
                    catch { }
                }
                string parent = Path.GetDirectoryName(clean);
                if (!string.IsNullOrEmpty(parent))
                {
                    candidates.Add(parent);
                    string grand = Path.GetDirectoryName(parent);
                    if (!string.IsNullOrEmpty(grand)) candidates.Add(grand);
                }

                foreach (string dir in candidates)
                {
                    if (string.IsNullOrEmpty(dir) || !Directory.Exists(dir)) continue;
                    string nodeExe = Path.Combine(dir, "runtime", "node", "node.exe");
                    if (!File.Exists(nodeExe)) continue;
                    string backendExe = Path.Combine(dir, "runtime", "canvas-backend.exe");
                    string webIndex = Path.Combine(dir, "web", "dist", "index.html");
                    if (File.Exists(backendExe) || File.Exists(webIndex))
                    {
                        return Path.GetFullPath(dir);
                    }
                }
            }
            catch { }
            return "";
        }

        public static string ResolveYingceDir(string baseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string progFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
            string[] candidates = new[]
            {
                Path.Combine(baseDir ?? "", "tools", "yingce"),
                ReadLink("yingce"),
                Environment.GetEnvironmentVariable("HUAHUA_YINGCE_DIR"),
                Environment.GetEnvironmentVariable("YINGCE_DIR"),
                Path.Combine(GetDataRoot(), "runtimes", "yingce"),
                Path.Combine(localApp, "YingceCanvas"),
                Path.Combine(localApp, "花花的工具箱", "tools", "yingce"),
                Path.Combine(localApp, "HuahuaToolboxV6", "tools", "yingce"),
                Path.Combine(progFiles, "YingceCanvas")
            };
            foreach (string c in candidates)
            {
                string valid = NormalizeYingceDir(c);
                if (!string.IsNullOrEmpty(valid)) return valid;
            }
            return "";
        }

        public static string ResolveYingceHostScript(string baseDir)
        {
            string direct = Path.Combine(baseDir ?? "", "tools", "yingce-host", "host-v3.cjs");
            if (File.Exists(direct)) return direct;

            string cur = baseDir;
            for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
            {
                string cand = Path.Combine(cur, "tools", "yingce-host", "host-v3.cjs");
                if (File.Exists(cand)) return cand;
                cur = Path.GetDirectoryName(cur);
            }

            string legacy = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "花花的工具箱", "tools", "yingce-host", "host-v3.cjs");
            if (File.Exists(legacy)) return legacy;

            return "";
        }

        public static string Resolve831ExtensionDir(string baseDir)
        {
            string direct = Path.Combine(baseDir ?? "", "tools", "831-extension");
            if (File.Exists(Path.Combine(direct, "manifest.json"))) return direct;

            string cur = baseDir;
            for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
            {
                string cand = Path.Combine(cur, "tools", "831-extension");
                if (File.Exists(Path.Combine(cand, "manifest.json"))) return cand;
                cur = Path.GetDirectoryName(cur);
            }

            string legacy = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "花花的工具箱", "tools", "831-extension");
            if (File.Exists(Path.Combine(legacy, "manifest.json"))) return legacy;

            return "";
        }

        public static string NormalizeLxMusicExe(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean) &&
                    string.Equals(Path.GetFileName(clean), "lx-music-desktop.exe", StringComparison.OrdinalIgnoreCase))
                {
                    return Path.GetFullPath(clean);
                }
                if (!Directory.Exists(clean)) return "";

                string[] candidates = new[]
                {
                    Path.Combine(clean, "lx-music-desktop.exe"),
                    Path.Combine(clean, "tools", "lx-music", "lx-music-desktop.exe"),
                    Path.Combine(clean, "lx-music", "lx-music-desktop.exe")
                };
                foreach (string c in candidates)
                {
                    if (File.Exists(c)) return Path.GetFullPath(c);
                }
            }
            catch { }
            return "";
        }

        public static string ResolveLxMusicExe(string baseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string progFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
            string progFiles86 = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86);
            string[] candidates = new[]
            {
                Path.Combine(baseDir ?? "", "tools", "lx-music", "lx-music-desktop.exe"),
                ReadLink("lx-music"),
                Environment.GetEnvironmentVariable("HUAHUA_LXMUSIC_DIR"),
                Path.Combine(GetDataRoot(), "runtimes", "lx-music", "lx-music-desktop.exe"),
                Path.Combine(localApp, "花花的工具箱", "tools", "lx-music", "lx-music-desktop.exe"),
                Path.Combine(localApp, "HuahuaToolboxV6", "tools", "lx-music", "lx-music-desktop.exe"),
                Path.Combine(localApp, "Programs", "lx-music-desktop", "lx-music-desktop.exe"),
                Path.Combine(progFiles, "lx-music-desktop", "lx-music-desktop.exe"),
                Path.Combine(progFiles86, "lx-music-desktop", "lx-music-desktop.exe")
            };
            foreach (string c in candidates)
            {
                string valid = NormalizeLxMusicExe(c);
                if (!string.IsNullOrEmpty(valid)) return valid;
            }
            return "";
        }

        public static string NormalizeLibVlcDir(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean) &&
                    string.Equals(Path.GetFileName(clean), "libvlc.dll", StringComparison.OrdinalIgnoreCase))
                {
                    return Path.GetFullPath(Path.GetDirectoryName(clean));
                }
                if (!Directory.Exists(clean)) return "";

                string[] candidates = new[]
                {
                    clean,
                    Path.Combine(clean, "win-x64"),
                    Path.Combine(clean, "libvlc", "win-x64"),
                    Path.Combine(clean, "libvlc")
                };
                foreach (string d in candidates)
                {
                    if (File.Exists(Path.Combine(d, "libvlc.dll"))) return Path.GetFullPath(d);
                }
            }
            catch { }
            return "";
        }

        public static string ResolveLibVlcDir(string baseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string progFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
            string progFiles86 = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86);
            string[] candidates = new[]
            {
                Path.Combine(baseDir ?? "", "libvlc", "win-x64"),
                ReadLink("libvlc"),
                Environment.GetEnvironmentVariable("HUAHUA_LIBVLC_DIR"),
                Path.Combine(GetDataRoot(), "runtimes", "libvlc", "win-x64"),
                Path.Combine(localApp, "花花的工具箱", "libvlc", "win-x64"),
                Path.Combine(localApp, "HuahuaToolboxV6", "libvlc", "win-x64"),
                Path.Combine(progFiles, "VideoLAN", "VLC"),
                @"C:\Program Files\VideoLAN\VLC",
                Path.Combine(progFiles86, "VideoLAN", "VLC")
            };
            foreach (string c in candidates)
            {
                string valid = NormalizeLibVlcDir(c);
                if (!string.IsNullOrEmpty(valid)) return valid;
            }
            return "";
        }

        public static string ResolveHuahuaFilmExe(string baseDir)
        {
            string direct = Path.Combine(baseDir ?? "", "HuahuaFilm.exe");
            if (File.Exists(direct)) return direct;

            string inTools = Path.Combine(baseDir ?? "", "tools", "huahua-film", "HuahuaFilm.exe");
            if (File.Exists(inTools)) return inTools;

            string cur = baseDir;
            for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
            {
                string devRel = Path.Combine(cur, "apps", "huahua-film", "bin", "Release", "net48", "HuahuaFilm.exe");
                if (File.Exists(devRel)) return devRel;
                string buildBin = Path.Combine(cur, "build", "bin", "HuahuaFilm.exe");
                if (File.Exists(buildBin)) return buildBin;
                cur = Path.GetDirectoryName(cur);
            }
            return "";
        }

        public static string NormalizeFfmpegPath(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean) &&
                    string.Equals(Path.GetFileName(clean), "ffmpeg.exe", StringComparison.OrdinalIgnoreCase))
                {
                    return Path.GetFullPath(clean);
                }
                if (!Directory.Exists(clean)) return "";
                string direct = Path.Combine(clean, "ffmpeg.exe");
                if (File.Exists(direct)) return Path.GetFullPath(direct);
                string bin = Path.Combine(clean, "bin", "ffmpeg.exe");
                if (File.Exists(bin)) return Path.GetFullPath(bin);
            }
            catch { }
            return "";
        }

        public static string NormalizeHuahuaEditDir(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean)) clean = Path.GetDirectoryName(clean);
                if (string.IsNullOrEmpty(clean) || !Directory.Exists(clean)) return "";

                string[] candidates = new[]
                {
                    clean,
                    Path.Combine(clean, "tools", "huahua-edit"),
                    Path.Combine(clean, "tools", "weftcut"),
                    Path.Combine(clean, "huahua-edit"),
                    Path.Combine(clean, "weftcut")
                };
                foreach (string d in candidates)
                {
                    if (string.IsNullOrEmpty(d) || !Directory.Exists(d)) continue;
                    if (File.Exists(Path.Combine(d, "huahua-edit.exe")) ||
                        File.Exists(Path.Combine(d, "WeftCut.exe")) ||
                        File.Exists(Path.Combine(d, "weftcut.exe")) ||
                        File.Exists(Path.Combine(d, "package.json")) ||
                        File.Exists(Path.Combine(d, "index.html")) ||
                        File.Exists(Path.Combine(d, "dist", "index.html")))
                    {
                        return Path.GetFullPath(d);
                    }
                }
            }
            catch { }
            return "";
        }

        public static string ResolveHuahuaEditDir(string baseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string[] candidates = new[]
            {
                Path.Combine(baseDir ?? "", "tools", "huahua-edit"),
                Path.Combine(baseDir ?? "", "tools", "weftcut"),
                ReadLink("huahua-edit"),
                ReadLink("weftcut"),
                Environment.GetEnvironmentVariable("HUAHUA_EDIT_DIR"),
                Environment.GetEnvironmentVariable("WEFTCUT_DIR"),
                Path.Combine(GetDataRoot(), "runtimes", "huahua-edit"),
                Path.Combine(localApp, "花花的工具箱", "tools", "huahua-edit"),
                Path.Combine(localApp, "HuahuaToolboxV6", "tools", "huahua-edit")
            };
            foreach (string c in candidates)
            {
                string valid = NormalizeHuahuaEditDir(c);
                if (!string.IsNullOrEmpty(valid)) return valid;
            }
            return "";
        }

        public static string NormalizeCodexEditDir(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean)) clean = Path.GetDirectoryName(clean);
                if (string.IsNullOrEmpty(clean) || !Directory.Exists(clean)) return "";

                string[] candidates = new[]
                {
                    clean,
                    Path.Combine(clean, "tools", "codex-edit"),
                    Path.Combine(clean, "codex-edit")
                };
                foreach (string d in candidates)
                {
                    if (string.IsNullOrEmpty(d) || !Directory.Exists(d)) continue;
                    if (File.Exists(Path.Combine(d, "codex-edit.exe")) ||
                        File.Exists(Path.Combine(d, "server.cjs")) ||
                        File.Exists(Path.Combine(d, "server.js")) ||
                        File.Exists(Path.Combine(d, "index.js")) ||
                        File.Exists(Path.Combine(d, "package.json")) ||
                        File.Exists(Path.Combine(d, "dist", "index.html")))
                    {
                        return Path.GetFullPath(d);
                    }
                }
            }
            catch { }
            return "";
        }

        public static string ResolveCodexEditDir(string baseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string[] candidates = new[]
            {
                Path.Combine(baseDir ?? "", "tools", "codex-edit"),
                ReadLink("codex-edit"),
                Environment.GetEnvironmentVariable("HUAHUA_CODEX_EDIT_DIR"),
                Path.Combine(GetDataRoot(), "runtimes", "codex-edit"),
                Path.Combine(localApp, "花花的工具箱", "tools", "codex-edit"),
                Path.Combine(localApp, "HuahuaToolboxV6", "tools", "codex-edit")
            };
            foreach (string c in candidates)
            {
                string valid = NormalizeCodexEditDir(c);
                if (!string.IsNullOrEmpty(valid)) return valid;
            }
            return "";
        }

        public static string NormalizeTtsDir(string rawPath, string engineKey)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            string key = string.IsNullOrWhiteSpace(engineKey) ? "tts1" : engineKey.Trim().ToLowerInvariant();
            try
            {
                if (File.Exists(clean)) clean = Path.GetDirectoryName(clean);
                if (string.IsNullOrEmpty(clean) || !Directory.Exists(clean)) return "";

                string[] candidates = new[]
                {
                    clean,
                    Path.Combine(clean, "tools", key),
                    Path.Combine(clean, key),
                    Path.Combine(clean, "tools", "tts")
                };
                foreach (string d in candidates)
                {
                    if (string.IsNullOrEmpty(d) || !Directory.Exists(d)) continue;
                    if (File.Exists(Path.Combine(d, "start.bat")) ||
                        File.Exists(Path.Combine(d, "webui.py")) ||
                        File.Exists(Path.Combine(d, "api.py")) ||
                        File.Exists(Path.Combine(d, "server.py")) ||
                        File.Exists(Path.Combine(d, "app.py")) ||
                        File.Exists(Path.Combine(d, "runtime", "python.exe")) ||
                        File.Exists(Path.Combine(d, "python", "python.exe")) ||
                        File.Exists(Path.Combine(d, "tts-server.exe")))
                    {
                        return Path.GetFullPath(d);
                    }
                }
                // Fallback: allow any existing non-empty directory selected explicitly by user
                if (Directory.Exists(clean))
                {
                    return Path.GetFullPath(clean);
                }
            }
            catch { }
            return "";
        }

        public static string ResolveTtsDir(string baseDir, string engineKey)
        {
            string key = string.IsNullOrWhiteSpace(engineKey) ? "tts1" : engineKey.Trim().ToLowerInvariant();
            string envKey = key == "tts2" ? "HUAHUA_TTS2_DIR" : "HUAHUA_TTS1_DIR";
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string[] candidates = new[]
            {
                Path.Combine(baseDir ?? "", "tools", key),
                ReadLink(key),
                key == "tts1" ? ReadLink("tts") : "",
                Environment.GetEnvironmentVariable(envKey),
                key == "tts1" ? Environment.GetEnvironmentVariable("HUAHUA_TTS_DIR") : "",
                Path.Combine(GetDataRoot(), "runtimes", key),
                Path.Combine(localApp, "花花的工具箱", "tools", key),
                Path.Combine(localApp, "HuahuaToolboxV6", "tools", key)
            };
            foreach (string c in candidates)
            {
                if (string.IsNullOrWhiteSpace(c)) continue;
                string clean = c.Trim();
                try
                {
                    if (Directory.Exists(clean))
                    {
                        return Path.GetFullPath(clean);
                    }
                }
                catch { }
            }
            return "";
        }
    }

    internal sealed class NativeLaunchResult
    {
        public bool Ok;
        public string Path;
        public string Error;
    }

    internal sealed class FolderPickResult
    {
        public bool Ok;
        public bool Cancelled;
        public string Component;
        public string Path;
        public string Error;
    }

    /// <summary>
    /// Launches standalone native software processes (HuahuaFilm.exe and lx-music-desktop.exe),
    /// provides the original LX Music 10-source manager dialog, and handles native runtime folder selection.
    /// </summary>
    internal static class NativeAppsLauncher
    {
        private const int SW_HIDE = 0;
        private const int SW_SHOW = 5;
        private const int SW_RESTORE = 9;

        /// <summary>洛雪音乐跟随花花工具箱外观：浅色用暖橙主题，深色用黑色主题（下次启动洛雪时生效）。</summary>
        public static bool LxPreferDark;

        [DllImport("user32.dll")]
        private static extern bool IsWindowVisible(IntPtr hWnd);

        [DllImport("user32.dll")]
        private static extern bool IsIconic(IntPtr hWnd);

        [DllImport("user32.dll")]
        private static extern int GetWindowTextLength(IntPtr hWnd);

        [DllImport("user32.dll", CharSet = CharSet.Unicode)]
        private static extern int GetWindowText(IntPtr hWnd, StringBuilder title, int capacity);

        [DllImport("user32.dll")]
        private static extern bool GetWindowRect(IntPtr hWnd, out LxWindowRect bounds);
        [StructLayout(LayoutKind.Sequential)]
        private struct LxWindowRect { public int Left, Top, Right, Bottom; }

        [DllImport("user32.dll")]
        private static extern IntPtr GetWindow(IntPtr hWnd, uint uCmd);

        private delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern bool EnumWindows(EnumWindowsProc lpEnumFunc, IntPtr lParam);

        [DllImport("user32.dll")]
        private static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint lpdwProcessId);

        [DllImport("user32.dll")]
        private static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);

        [DllImport("user32.dll")]
        private static extern bool SetForegroundWindow(IntPtr hWnd);
        [DllImport("user32.dll")]
        private static extern bool SetWindowPos(IntPtr hwnd, IntPtr after, int x, int y, int w, int h, uint flags);

        public static string GetMusicDataRoot()
        {
            string envData = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
            if (!string.IsNullOrWhiteSpace(envData))
            {
                return Path.Combine(envData.Trim(), "Music");
            }
            return Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "HuahuaToolbox", "Music");
        }

        public static string GetMusicSourceFile()
        {
            return Path.Combine(GetMusicDataRoot(), "team-source.js");
        }

        public static NativeLaunchResult LaunchHuahuaFilm(IWin32Window owner, string baseDir)
        {
            // Bring existing standalone HuahuaFilm window to foreground if already running.
            try
            {
                Process[] running = Process.GetProcessesByName("HuahuaFilm");
                foreach (Process p in running)
                {
                    try
                    {
                        if (!p.HasExited && p.MainWindowHandle != IntPtr.Zero)
                        {
                            ShowWindow(p.MainWindowHandle, SW_RESTORE);
                            SetForegroundWindow(p.MainWindowHandle);
                            string runningPath = "";
                            try { runningPath = p.MainModule != null ? p.MainModule.FileName : ""; } catch { }
                            return new NativeLaunchResult { Ok = true, Path = runningPath, Error = "" };
                        }
                    }
                    catch { }
                    finally
                    {
                        try { p.Dispose(); } catch { }
                    }
                }
            }
            catch { }

            string exe = RuntimeLinksStore.ResolveHuahuaFilmExe(baseDir);
            try
            {
                exe = FilmBundle.EnsureClient(exe);
                var psi = new ProcessStartInfo(exe)
                {
                    UseShellExecute = false,
                    WorkingDirectory = Path.GetDirectoryName(exe)
                };
                using (Process launched = Process.Start(psi))
                {
                    if (launched == null)
                    {
                        return new NativeLaunchResult { Ok = false, Path = exe, Error = "无法拉起 HuahuaFilm.exe 进程" };
                    }
                }
                return new NativeLaunchResult { Ok = true, Path = exe, Error = "" };
            }
            catch (Exception ex)
            {
                if (owner != null)
                {
                    MessageBox.Show(owner, "启动花花影视失败：" + ex.Message, "花花影视", MessageBoxButtons.OK, MessageBoxIcon.Error);
                }
                return new NativeLaunchResult { Ok = false, Path = exe, Error = ex.Message };
            }
        }

        /// <summary>花花剪辑独立程序路径：安装目录 / tools\huahua-cut / 开发构建目录。</summary>
        public static string ResolveHuahuaCutExe(string baseDir)
        {
            string direct = Path.Combine(baseDir ?? "", "HuahuaCut.exe");
            if (File.Exists(direct)) return direct;
            string inTools = Path.Combine(baseDir ?? "", "tools", "huahua-cut", "HuahuaCut.exe");
            if (File.Exists(inTools)) return inTools;
            string cur = baseDir;
            for (int i = 0; i < 6 && !string.IsNullOrEmpty(cur); i++)
            {
                string devRel = Path.Combine(cur, "apps", "huahua-cut", "bin", "Release", "net48", "HuahuaCut.exe");
                if (File.Exists(devRel)) return devRel;
                string buildBin = Path.Combine(cur, "build", "bin", "HuahuaCut.exe");
                if (File.Exists(buildBin)) return buildBin;
                cur = Path.GetDirectoryName(cur);
            }
            return "";
        }

        /// <summary>
        /// 把工具箱当前登录的账号交给花花剪辑：写到 %LOCALAPPDATA%\HuahuaCut\toolbox-session.json，
        /// 花花剪辑引擎启动时 / 查询账号时读取并立即删除（令牌之后只存在它自己的 cloud-session.json）。
        /// mode=remote 时 apiBase 是云端地址，令牌可用于云端 AI；mode=local 只同步用户名。
        /// </summary>
        public static void WriteHuahuaCutSession(string mode, string apiBase, string token, string username, string displayName)
        {
            try
            {
                string dir = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaCut");
                Directory.CreateDirectory(dir);
                var user = new Dictionary<string, object>();
                user["username"] = username ?? "";
                user["displayName"] = displayName ?? "";
                var map = new Dictionary<string, object>();
                map["mode"] = string.Equals(mode, "remote", StringComparison.OrdinalIgnoreCase) ? "remote" : "local";
                map["url"] = apiBase ?? "";
                map["token"] = token ?? "";
                map["user"] = user;
                string file = Path.Combine(dir, "toolbox-session.json");
                string tmp = file + ".tmp";
                File.WriteAllText(tmp, new JavaScriptSerializer().Serialize(map), new UTF8Encoding(false));
                if (File.Exists(file)) File.Delete(file);
                File.Move(tmp, file);
            }
            catch { }
        }

        /// <summary>启动或聚焦独立的花花剪辑（HuahuaCut.exe，独立进程与任务栏图标，自带开屏动画）。</summary>
        public static NativeLaunchResult LaunchHuahuaCut(IWin32Window owner, string baseDir)
        {
            try
            {
                foreach (Process p in Process.GetProcessesByName("HuahuaCut"))
                {
                    try
                    {
                        if (!p.HasExited && p.MainWindowHandle != IntPtr.Zero)
                        {
                            ShowWindow(p.MainWindowHandle, SW_RESTORE);
                            SetForegroundWindow(p.MainWindowHandle);
                            return new NativeLaunchResult { Ok = true, Path = "", Error = "" };
                        }
                    }
                    catch { }
                    finally { try { p.Dispose(); } catch { } }
                }
            }
            catch { }

            string exe = ResolveHuahuaCutExe(baseDir);
            if (string.IsNullOrEmpty(exe) || !File.Exists(exe))
            {
                string msg = "未找到花花剪辑程序（HuahuaCut.exe）。请确认已完整安装花花工具箱。";
                if (owner != null) MessageBox.Show(owner, msg, "花花剪辑", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                return new NativeLaunchResult { Ok = false, Path = "", Error = msg };
            }
            try
            {
                var psi = new ProcessStartInfo(exe) { UseShellExecute = false, WorkingDirectory = Path.GetDirectoryName(exe) };
                using (Process launched = Process.Start(psi))
                {
                    if (launched == null) return new NativeLaunchResult { Ok = false, Path = exe, Error = "无法拉起 HuahuaCut.exe 进程" };
                }
                return new NativeLaunchResult { Ok = true, Path = exe, Error = "" };
            }
            catch (Exception ex)
            {
                if (owner != null) MessageBox.Show(owner, "启动花花剪辑失败：" + ex.Message, "花花剪辑", MessageBoxButtons.OK, MessageBoxIcon.Error);
                return new NativeLaunchResult { Ok = false, Path = exe, Error = ex.Message };
            }
        }

        public static NativeLaunchResult RestoreHuahuaFilm(IWin32Window owner, string baseDir)
        {
            try
            {
                Process[] running = Process.GetProcessesByName("HuahuaFilm");
                var pids = new HashSet<uint>();
                string runningPath = "";
                foreach (Process p in running)
                {
                    try
                    {
                        if (!p.HasExited)
                        {
                            pids.Add((uint)p.Id);
                            if (string.IsNullOrEmpty(runningPath))
                            {
                                try { runningPath = p.MainModule != null ? p.MainModule.FileName : ""; } catch { }
                            }
                            if (p.MainWindowHandle != IntPtr.Zero)
                            {
                                ShowWindow(p.MainWindowHandle, SW_SHOW);
                                ShowWindow(p.MainWindowHandle, SW_RESTORE);
                                SetForegroundWindow(p.MainWindowHandle);
                            }
                        }
                    }
                    catch { }
                    finally
                    {
                        try { p.Dispose(); } catch { }
                    }
                }
                if (pids.Count > 0)
                {
                    IntPtr restoredHwnd = IntPtr.Zero;
                    EnumWindows(delegate(IntPtr hWnd, IntPtr lParam)
                    {
                        uint pid;
                        GetWindowThreadProcessId(hWnd, out pid);
                        if (pids.Contains(pid))
                        {
                            ShowWindow(hWnd, SW_SHOW);
                            ShowWindow(hWnd, SW_RESTORE);
                            SetForegroundWindow(hWnd);
                            restoredHwnd = hWnd;
                        }
                        return true;
                    }, IntPtr.Zero);
                    if (restoredHwnd != IntPtr.Zero)
                    {
                        return new NativeLaunchResult { Ok = true, Path = runningPath, Error = "" };
                    }
                }
            }
            catch { }

            return LaunchHuahuaFilm(owner, baseDir);
        }

        private static void ApplyLxThemeKeys(Dictionary<string, object> dictV2)
        {
            string themeId = LxPreferDark ? "black" : "orange";
            dictV2["theme.id"] = themeId;
            dictV2["theme.lightId"] = "orange";
            dictV2["theme.darkId"] = "black";
            // 托盘常驻：窗口隐藏到后台后仍可从托盘唤回
            dictV2["tray.enable"] = true;
        }

        /// <summary>把洛雪音乐窗口隐藏到后台，并把花花工具箱留在最前面。</summary>
        private static int lxHideGeneration;

        private static void HideLxWindowsInBackground(IntPtr ownerHandle, int durationMs)
        {
            int myGen = System.Threading.Interlocked.Increment(ref lxHideGeneration);
            Task bg = Task.Run(async delegate
            {
                DateTime until = DateTime.UtcNow.AddMilliseconds(durationMs);
                while (DateTime.UtcNow < until && myGen == System.Threading.Volatile.Read(ref lxHideGeneration))
                {
                    bool hidAny = false;
                    try
                    {
                        var pids = new HashSet<uint>();
                        Process[] running = Process.GetProcessesByName("lx-music-desktop");
                        foreach (Process p in running)
                        {
                            try { pids.Add((uint)p.Id); } catch { }
                            try { p.Dispose(); } catch { }
                        }
                        if (pids.Count > 0)
                        {
                            EnumWindows(delegate(IntPtr hWnd, IntPtr lParam)
                            {
                                uint pid;
                                GetWindowThreadProcessId(hWnd, out pid);
                                if (pids.Contains(pid) && IsWindowVisible(hWnd) && GetWindow(hWnd, 4) == IntPtr.Zero && GetWindowTextLength(hWnd) > 0)
                                {
                                    ShowWindow(hWnd, SW_HIDE);
                                    hidAny = true;
                                }
                                return true;
                            }, IntPtr.Zero);
                        }
                    }
                    catch { }
                    if (hidAny && ownerHandle != IntPtr.Zero)
                    {
                        try { SetForegroundWindow(ownerHandle); } catch { }
                    }
                    await Task.Delay(250);
                }
            });
            bg.ContinueWith(delegate(Task t) { Exception ignored = t.Exception; if (ignored != null) { } }, TaskContinuationOptions.OnlyOnFaulted);
        }

        /// <summary>用户主动打开洛雪：停止后台隐藏，并把已在运行的洛雪窗口显示到前台。</summary>
        internal static bool ShowLxWindowsForeground()
        {
            System.Threading.Interlocked.Increment(ref lxHideGeneration);
            bool shown = false;
            IntPtr main = IntPtr.Zero;
            long best = 0;
            try
            {
                var pids = new HashSet<uint>();
                Process[] running = Process.GetProcessesByName("lx-music-desktop");
                foreach (Process p in running)
                {
                    try { pids.Add((uint)p.Id); } catch { }
                    try { p.Dispose(); } catch { }
                }
                if (pids.Count == 0) return false;
                EnumWindows(delegate(IntPtr hWnd, IntPtr lParam)
                {
                    uint pid;
                    GetWindowThreadProcessId(hWnd, out pid);
                    if (pids.Contains(pid) && GetWindow(hWnd, 4) == IntPtr.Zero)
                    {
                        var caption = new StringBuilder(512);
                        GetWindowText(hWnd, caption, caption.Capacity);
                        string title = caption.ToString().Trim();
                        if (title.StartsWith("User api", StringComparison.OrdinalIgnoreCase))
                        {
                            if (IsWindowVisible(hWnd)) ShowWindow(hWnd, SW_HIDE);
                            return true;
                        }
                        if (title.Length == 0 || title.IndexOf("DevTools",StringComparison.OrdinalIgnoreCase)>=0 || title.StartsWith("Lyric -",StringComparison.OrdinalIgnoreCase) || title == "桌面歌词") return true;
                        LxWindowRect rect;
                        if (!GetWindowRect(hWnd, out rect)) return true;
                        long area = (long)(rect.Right - rect.Left) * (rect.Bottom - rect.Top);
                        if (area < 180000 && !IsIconic(hWnd)) return true;
                        if (IsWindowVisible(hWnd)) area += 100000000;
                        if (area > best) { best = area; main = hWnd; }
                    }
                    return true;
                }, IntPtr.Zero);
            }
            catch { }
            if (main != IntPtr.Zero)
            {
                ShowWindow(main, SW_RESTORE);
                LxWindowRect bounds;
                if (GetWindowRect(main, out bounds)) {
                    var rect = Rectangle.FromLTRB(bounds.Left, bounds.Top, bounds.Right, bounds.Bottom);
                    if (!Array.Exists(Screen.AllScreens, screen => screen.WorkingArea.IntersectsWith(rect))) {
                        var area = Screen.PrimaryScreen.WorkingArea;
                        SetWindowPos(main, IntPtr.Zero, area.Left + 24, area.Top + 24, 0, 0, 0x0001 | 0x0004);
                    }
                }
                SetForegroundWindow(main);
                shown = IsWindowVisible(main) && !IsIconic(main);
            }
            return shown;
        }

        /// <summary>删除上一次留下的播放请求，避免洛雪启动时自动续播旧歌曲。</summary>
        private static void ClearStaleLxPlayRequests(params string[] dirs)
        {
            foreach (string d in dirs)
            {
                if (string.IsNullOrEmpty(d)) continue;
                try
                {
                    string f = Path.Combine(d, "huahua-play-request.json");
                    if (File.Exists(f)) File.Delete(f);
                }
                catch { }
            }
        }

        /// <summary>控制正在后台运行的洛雪：togglePlay / play / pause / skipNext / skipPrev。</summary>
        public static bool ControlLxMusic(string baseDir, string action)
        {
            string act = (action ?? "").Trim();
            if (act != "togglePlay" && act != "play" && act != "pause" && act != "skipNext" && act != "skipPrev") return false;
            bool running = false;
            try
            {
                Process[] ps = Process.GetProcessesByName("lx-music-desktop");
                running = ps.Length > 0;
                foreach (Process p in ps) { try { p.Dispose(); } catch { } }
            }
            catch { }
            if (!running) return false;
            string url = "lxmusic://player/" + act;
            string exe = RuntimeLinksStore.ResolveLxMusicExe(baseDir);
            try
            {
                if (!string.IsNullOrEmpty(exe) && File.Exists(exe))
                {
                    string musicRoot = GetMusicDataRoot();
                    var psi = new ProcessStartInfo(exe)
                    {
                        UseShellExecute = false,
                        WorkingDirectory = Path.GetDirectoryName(exe),
                        Arguments = "\"" + url + "\""
                    };
                    ConfigureLxMusicEnv(psi, Path.Combine(musicRoot, "Player"), Path.Combine(musicRoot, "HomeDaily"), MediaSources.MusicFile(exe, GetMusicSourceFile()), "", true);
                    using (Process.Start(psi)) { }
                    return true;
                }
                if (IsLxMusicProtocolRegistered())
                {
                    using (Process.Start(new ProcessStartInfo(url) { UseShellExecute = true })) { }
                    return true;
                }
            }
            catch { }
            return false;
        }

        private static void EnsureLxMusicLicenseAccepted(string exePath, IEnumerable<string> dataDirs)
        {
            var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            var targets = new List<KeyValuePair<string, bool>>();

            string appData = Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData);
            if (!string.IsNullOrEmpty(appData))
            {
                string roamed = Path.Combine(appData, "lx-music-desktop", "LxDatas");
                if (seen.Add(roamed))
                {
                    targets.Add(new KeyValuePair<string, bool>(roamed, true));
                }
            }

            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            if (!string.IsNullOrEmpty(localApp))
            {
                string playerLxDatas = Path.Combine(localApp, "HuahuaToolbox", "Music", "Player", "LxDatas");
                if (seen.Add(playerLxDatas))
                {
                    targets.Add(new KeyValuePair<string, bool>(playerLxDatas, true));
                }

                string altLxDatas = Path.Combine(localApp, "HuahuaToolbox", "lx-music-data", "LxDatas");
                if (seen.Add(altLxDatas))
                {
                    targets.Add(new KeyValuePair<string, bool>(altLxDatas, true));
                }
            }

            if (dataDirs != null)
            {
                foreach (string d in dataDirs)
                {
                    if (string.IsNullOrWhiteSpace(d)) continue;
                    string customLxDatas = Path.Combine(d.Trim(), "LxDatas");
                    if (seen.Add(customLxDatas))
                    {
                        targets.Add(new KeyValuePair<string, bool>(customLxDatas, true));
                    }
                }
            }

            if (!string.IsNullOrWhiteSpace(exePath) && File.Exists(exePath))
            {
                string exeDir = Path.GetDirectoryName(exePath);
                if (!string.IsNullOrEmpty(exeDir))
                {
                    string portableParent = Path.Combine(exeDir, "portable");
                    string portableLxDatas = Path.Combine(portableParent, "LxDatas");
                    if (seen.Add(portableLxDatas))
                    {
                        // Only create portable\LxDatas if <exeDir>\portable already exists so non-portable installs stay non-portable
                        targets.Add(new KeyValuePair<string, bool>(portableLxDatas, Directory.Exists(portableParent)));
                    }
                }
            }

            var serializer = new JavaScriptSerializer();
            serializer.MaxJsonLength = int.MaxValue;
            Encoding utf8NoBom = new UTF8Encoding(false);

            for (int i = 0; i < targets.Count; i++)
            {
                string lxDatasDir = targets[i].Key;
                bool allowCreate = targets[i].Value;
                try
                {
                    if (!Directory.Exists(lxDatasDir))
                    {
                        if (!allowCreate) continue;
                        Directory.CreateDirectory(lxDatasDir);
                    }

                    // 1. LX Music v2 config_v2.json ("common.isAgreePact": true)
                    string cfgV2Path = Path.Combine(lxDatasDir, "config_v2.json");
                    try
                    {
                        if (File.Exists(cfgV2Path))
                        {
                            string rawV2 = File.ReadAllText(cfgV2Path, Encoding.UTF8);
                            Dictionary<string, object> dictV2 = null;
                            if (!string.IsNullOrWhiteSpace(rawV2))
                            {
                                dictV2 = serializer.DeserializeObject(rawV2) as Dictionary<string, object>;
                            }
                            if (dictV2 == null)
                            {
                                dictV2 = new Dictionary<string, object>();
                            }
                            dictV2["common.isAgreePact"] = true;
                            ApplyLxThemeKeys(dictV2);
                            object nestedCommonObj;
                            if (dictV2.TryGetValue("common", out nestedCommonObj))
                            {
                                var nestedCommon = nestedCommonObj as Dictionary<string, object>;
                                if (nestedCommon != null)
                                {
                                    nestedCommon["isAgreePact"] = true;
                                }
                            }
                            File.WriteAllText(cfgV2Path, serializer.Serialize(dictV2), utf8NoBom);
                        }
                        else
                        {
                            var freshV2 = new Dictionary<string, object>();
                            freshV2["common.isAgreePact"] = true;
                            ApplyLxThemeKeys(freshV2);
                            File.WriteAllText(cfgV2Path, serializer.Serialize(freshV2), utf8NoBom);
                        }
                    }
                    catch { }

                    // 2. LX Music v1 / legacy config.json (common.isAgreePact = true & setting.isAgreePact = true)
                    string cfgV1Path = Path.Combine(lxDatasDir, "config.json");
                    try
                    {
                        Dictionary<string, object> dictV1 = null;
                        if (File.Exists(cfgV1Path))
                        {
                            string rawV1 = File.ReadAllText(cfgV1Path, Encoding.UTF8);
                            if (!string.IsNullOrWhiteSpace(rawV1))
                            {
                                dictV1 = serializer.DeserializeObject(rawV1) as Dictionary<string, object>;
                            }
                        }
                        if (dictV1 == null)
                        {
                            dictV1 = new Dictionary<string, object>();
                        }

                        dictV1["common.isAgreePact"] = true;
                        dictV1["setting.isAgreePact"] = true;

                        object commonObj;
                        Dictionary<string, object> commonDict = null;
                        if (dictV1.TryGetValue("common", out commonObj))
                        {
                            commonDict = commonObj as Dictionary<string, object>;
                        }
                        if (commonDict == null)
                        {
                            commonDict = new Dictionary<string, object>();
                            dictV1["common"] = commonDict;
                        }
                        commonDict["isAgreePact"] = true;

                        object settingObj;
                        Dictionary<string, object> settingDict = null;
                        if (dictV1.TryGetValue("setting", out settingObj))
                        {
                            settingDict = settingObj as Dictionary<string, object>;
                        }
                        if (settingDict == null)
                        {
                            settingDict = new Dictionary<string, object>();
                            dictV1["setting"] = settingDict;
                        }
                        settingDict["isAgreePact"] = true;

                        File.WriteAllText(cfgV1Path, serializer.Serialize(dictV1), utf8NoBom);
                    }
                    catch { }
                }
                catch { }
            }
        }

        private static bool IsLxMusicProtocolRegistered()
        {
            try
            {
                using (RegistryKey hkcu = Registry.CurrentUser.OpenSubKey(@"Software\Classes\lxmusic"))
                {
                    if (hkcu != null) return true;
                }
            }
            catch { }
            try
            {
                using (RegistryKey hkcr = Registry.ClassesRoot.OpenSubKey("lxmusic"))
                {
                    if (hkcr != null) return true;
                }
            }
            catch { }
            return false;
        }

        private static readonly object lxLaunchSync = new object();
        private static int lxLaunchSeq;
        private static DateTime lastLxProcessSpawnUtc = DateTime.MinValue;

        private static string CleanLxSongName(string rawName)
        {
            string s = (rawName ?? "").Trim();
            if (string.IsNullOrEmpty(s)) return "";
            // Strip noisy mood/remix suffixes like "· 强节奏女频反杀" or "(Phonk Boss Edit)" only if core title remains non-empty
            int dotIdx = s.IndexOf('·');
            if (dotIdx > 1)
            {
                s = s.Substring(0, dotIdx).Trim();
            }
            int parenIdx = s.IndexOf('(');
            if (parenIdx > 2)
            {
                string head = s.Substring(0, parenIdx).Trim();
                if (head.Length >= 2) s = head;
            }
            int cnParenIdx = s.IndexOf('（');
            if (cnParenIdx > 2)
            {
                string head = s.Substring(0, cnParenIdx).Trim();
                if (head.Length >= 2) s = head;
            }
            return s;
        }

        private static bool IsSyntheticStudioArtist(string artist)
        {
            string a = (artist ?? "").Trim();
            if (string.IsNullOrEmpty(a)) return true;
            string lower = a.ToLowerInvariant();
            string[] tags = new string[]
            {
                "工坊", "配乐", "短剧", "热歌", "音效", "工作室", "曲库", "原声", "纯音乐",
                "tiktok", "bgm", "drift", "nocturne", "studio", "workshop", "sound"
            };
            for (int i = 0; i < tags.Length; i++)
            {
                if (lower.IndexOf(tags[i], StringComparison.OrdinalIgnoreCase) >= 0) return true;
            }
            return false;
        }

        private static string BuildLxMusicSearchKeyword(string searchQuery, string safeTitle, string safeArtist)
        {
            string cleanName = CleanLxSongName(!string.IsNullOrEmpty(safeTitle) ? safeTitle : searchQuery);
            if (string.IsNullOrEmpty(cleanName)) cleanName = CleanLxSongName(searchQuery);
            if (string.IsNullOrEmpty(cleanName)) cleanName = (searchQuery ?? "").Trim();
            string cleanArtist = CleanLxSongName(safeArtist);
            if (!string.IsNullOrEmpty(cleanArtist) && !IsSyntheticStudioArtist(cleanArtist) &&
                cleanName.IndexOf(cleanArtist, StringComparison.OrdinalIgnoreCase) < 0)
            {
                return (cleanName + " " + cleanArtist).Trim();
            }
            return cleanName;
        }

        private static string BuildLxMusicSearchPlayUrl(string searchQuery, string safeTitle, string safeArtist, bool autoPlay)
        {
            string cleanName = CleanLxSongName(!string.IsNullOrEmpty(safeTitle) ? safeTitle : searchQuery);
            if (string.IsNullOrEmpty(cleanName)) cleanName = CleanLxSongName(searchQuery);
            if (string.IsNullOrEmpty(cleanName)) cleanName = (searchQuery ?? "").Trim();
            var schemeData = new Dictionary<string, object>();
            schemeData["name"] = cleanName;
            string cleanArtist = CleanLxSongName(safeArtist);
            if (!string.IsNullOrEmpty(cleanArtist) && !IsSyntheticStudioArtist(cleanArtist))
            {
                schemeData["singer"] = cleanArtist;
            }
            schemeData["playLater"] = !autoPlay;
            return "lxmusic://music/searchPlay?data=" + Uri.EscapeDataString(JsonHelper.Serialize(schemeData));
        }

        private static string BuildLxMusicCliArgs(string searchKeyword, string deepLinkUrl)
        {
            string kw = (searchKeyword ?? "").Replace("\"", " ").Trim();
            var parts = new List<string>();
            if (!string.IsNullOrEmpty(kw))
            {
                parts.Add("-search=\"" + kw + "\"");
            }
            if (!string.IsNullOrEmpty(deepLinkUrl))
            {
                parts.Add("\"" + deepLinkUrl + "\"");
            }
            return string.Join(" ", parts.ToArray());
        }

        private static void ConfigureLxMusicEnv(ProcessStartInfo psi, string playerDir, string dailyDir, string sourceFile, string searchKeyword, bool autoPlay)
        {
            psi.EnvironmentVariables["HUAHUA_MUSIC_DATA"] = playerDir;
            psi.EnvironmentVariables["HUAHUA_MUSIC_DAILY"] = dailyDir;
            if (!string.IsNullOrEmpty(sourceFile) && File.Exists(sourceFile))
            {
                psi.EnvironmentVariables["HUAHUA_MUSIC_SOURCE"] = sourceFile;
            }
            if (!string.IsNullOrEmpty(searchKeyword))
            {
                psi.EnvironmentVariables["HUAHUA_MUSIC_SEARCH"] = searchKeyword;
                psi.EnvironmentVariables["HUAHUA_MUSIC_AUTOPLAY"] = autoPlay ? "1" : "0";
            }
        }

        private static void TriggerLxMusicSchemeSearchPlay(
            int seq,
            string exePath,
            string playerDir,
            string dailyDir,
            string sourceFile,
            string searchQuery,
            string safeTitle,
            string safeArtist,
            bool autoPlay,
            int delayMs)
        {
            if (string.IsNullOrWhiteSpace(searchQuery))
            {
                return;
            }
            string searchKeyword = BuildLxMusicSearchKeyword(searchQuery, safeTitle, safeArtist);
            string jsonSchemeUrl = BuildLxMusicSearchPlayUrl(searchQuery, safeTitle, safeArtist, autoPlay);
            bool protocolRegistered = IsLxMusicProtocolRegistered();

            Task bgTask = Task.Run(async delegate
            {
                try
                {
                    if (delayMs > 0)
                    {
                        await Task.Delay(delayMs);
                    }
                    lock (lxLaunchSync)
                    {
                        if (seq != lxLaunchSeq) return;
                    }
                    // Only forward deep-link to an ALREADY-RUNNING single-instance LX Music with identical HUAHUA_MUSIC_DATA
                    Process[] running = null;
                    bool aliveWithWindow = false;
                    try
                    {
                        running = Process.GetProcessesByName("lx-music-desktop");
                        if (running != null)
                        {
                            for (int i = 0; i < running.Length; i++)
                            {
                                try
                                {
                                    // 洛雪隐藏在后台时 MainWindowHandle 为 0，只要进程在就继续投递播放请求
                                    if (!running[i].HasExited)
                                    {
                                        aliveWithWindow = true;
                                    }
                                }
                                catch { }
                                try { running[i].Dispose(); } catch { }
                            }
                        }
                    }
                    catch { }

                    if (!aliveWithWindow) return;

                    if (!string.IsNullOrEmpty(exePath) && File.Exists(exePath))
                    {
                        var cliPsi = new ProcessStartInfo(exePath)
                        {
                            Arguments = BuildLxMusicCliArgs(searchKeyword, jsonSchemeUrl),
                            WorkingDirectory = Path.GetDirectoryName(exePath),
                            UseShellExecute = false
                        };
                        ConfigureLxMusicEnv(cliPsi, playerDir, dailyDir, sourceFile, searchKeyword, autoPlay);
                        using (Process.Start(cliPsi))
                        {
                        }
                        return;
                    }

                    if (protocolRegistered)
                    {
                        try
                        {
                            using (Process.Start(new ProcessStartInfo(jsonSchemeUrl) { UseShellExecute = true }))
                            {
                            }
                        }
                        catch { }
                    }
                }
                catch { }
            });
            bgTask.ContinueWith(
                delegate(Task t) { Exception ignored = t.Exception; if (ignored != null) { } },
                TaskContinuationOptions.OnlyOnFaulted);
        }

        public static NativeLaunchResult LaunchLxMusic(IWin32Window owner, string baseDir, Icon appIcon)
        {
            return LaunchLxMusic(owner, baseDir, appIcon, "", "", "", true);
        }

        public static NativeLaunchResult LaunchLxMusic(IWin32Window owner, string baseDir, Icon appIcon, string query, string title, string artist)
        {
            return LaunchLxMusic(owner, baseDir, appIcon, query, title, artist, true);
        }

        public static NativeLaunchResult LaunchLxMusic(IWin32Window owner, string baseDir, Icon appIcon, string query, string title, string artist, bool autoPlay)
        {
            return LaunchLxMusic(owner, baseDir, appIcon, query, title, artist, autoPlay, false);
        }

        /// <param name="foreground">用户点「洛雪播放」时为 true：洛雪窗口显示到前台，而不是藏在后台。</param>
        public static NativeLaunchResult LaunchLxMusic(IWin32Window owner, string baseDir, Icon appIcon, string query, string title, string artist, bool autoPlay, bool foreground)
        {
            string exe = RuntimeLinksStore.ResolveLxMusicExe(baseDir);
            if (string.IsNullOrEmpty(exe) || !File.Exists(exe))
            {
                string pickedExe = PromptMountLxMusicDirectory(owner, appIcon);
                if (string.IsNullOrEmpty(pickedExe))
                {
                    return new NativeLaunchResult
                    {
                        Ok = false,
                        Path = "",
                        Error = "尚未挂载本机洛雪音乐（lx-music-desktop.exe）目录"
                    };
                }
                exe = pickedExe;
            }

            try
            {
                string musicRoot = GetMusicDataRoot();
                string playerDir = Path.Combine(musicRoot, "Player");
                string dailyDir = Path.Combine(musicRoot, "HomeDaily");
                string altDataDir = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolbox",
                    "lx-music-data");
                string sourceFile = MediaSources.MusicFile(exe,GetMusicSourceFile());
                Directory.CreateDirectory(playerDir);
                Directory.CreateDirectory(dailyDir);
                try { Directory.CreateDirectory(altDataDir); } catch { }

                EnsureLxMusicLicenseAccepted(exe, new string[] { playerDir, altDataDir });

                string safeTitle = (title ?? "").Trim();
                string safeArtist = (artist ?? "").Trim();
                string searchQuery = (query ?? "").Trim();
                if (string.IsNullOrEmpty(searchQuery))
                {
                    searchQuery = string.IsNullOrEmpty(safeArtist)
                        ? safeTitle
                        : (safeTitle + " " + safeArtist).Trim();
                }

                if (string.IsNullOrEmpty(searchQuery))
                {
                    // 只是打开洛雪：清掉旧的播放请求（防止自动续播），已运行则直接显示窗口
                    ClearStaleLxPlayRequests(playerDir, altDataDir);
                    if (ShowLxWindowsForeground())
                    {
                        return new NativeLaunchResult { Ok = true, Path = exe, Error = "" };
                    }
                }

                string deepLinkUrl = "";
                if (!string.IsNullOrEmpty(searchQuery))
                {
                    deepLinkUrl = BuildLxMusicSearchPlayUrl(searchQuery, safeTitle, safeArtist, autoPlay);
                    try { Clipboard.SetText(CleanLxSongName(!string.IsNullOrEmpty(safeTitle) ? safeTitle : searchQuery)); } catch { }

                    var reqPayload = new Dictionary<string, object>();
                    reqPayload["query"] = CleanLxSongName(!string.IsNullOrEmpty(safeTitle) ? safeTitle : searchQuery);
                    reqPayload["rawQuery"] = searchQuery;
                    reqPayload["title"] = string.IsNullOrEmpty(safeTitle) ? CleanLxSongName(searchQuery) : CleanLxSongName(safeTitle);
                    reqPayload["artist"] = CleanLxSongName(safeArtist);
                    reqPayload["autoPlay"] = autoPlay;
                    reqPayload["schemeUrl"] = deepLinkUrl;
                    reqPayload["requestedAt"] = DateTime.UtcNow.ToString("o", CultureInfo.InvariantCulture);
                    string reqJson = JsonHelper.Serialize(reqPayload);

                    try
                    {
                        File.WriteAllText(Path.Combine(playerDir, "huahua-play-request.json"), reqJson, new UTF8Encoding(false));
                    }
                    catch { }

                    try
                    {
                        File.WriteAllText(Path.Combine(altDataDir, "huahua-play-request.json"), reqJson, new UTF8Encoding(false));
                    }
                    catch { }
                }

                bool wasRunning = false;
                try
                {
                    Process[] running = Process.GetProcessesByName("lx-music-desktop");
                    if (running != null)
                    {
                        wasRunning = running.Length > 0;
                        for (int i = 0; i < running.Length; i++)
                        {
                            try { running[i].Dispose(); } catch { }
                        }
                    }
                }
                catch { }

                int currentSeq;
                bool skipColdDuplicateSpawn = false;
                lock (lxLaunchSync)
                {
                    currentSeq = ++lxLaunchSeq;
                    DateTime nowUtc = DateTime.UtcNow;
                    if (!wasRunning && (nowUtc - lastLxProcessSpawnUtc).TotalMilliseconds < 1800)
                    {
                        skipColdDuplicateSpawn = true;
                    }
                    else
                    {
                        lastLxProcessSpawnUtc = nowUtc;
                    }
                }

                if (!skipColdDuplicateSpawn)
                {
                    string searchKeyword = BuildLxMusicSearchKeyword(searchQuery, safeTitle, safeArtist);
                    var psi = new ProcessStartInfo(exe)
                    {
                        UseShellExecute = false,
                        WorkingDirectory = Path.GetDirectoryName(exe)
                    };
                    if (!string.IsNullOrEmpty(searchKeyword) || !string.IsNullOrEmpty(deepLinkUrl))
                    {
                        psi.Arguments = BuildLxMusicCliArgs(searchKeyword, deepLinkUrl);
                    }
                    psi.CreateNoWindow = true;
                    ConfigureLxMusicEnv(psi, playerDir, dailyDir, sourceFile, searchKeyword, autoPlay);

                    using (Process launched = Process.Start(psi))
                    {
                        if (launched == null)
                        {
                            return new NativeLaunchResult { Ok = false, Path = exe, Error = "无法拉起洛雪音乐进程" };
                        }
                    }
                }

                // Only if cold-starting (renderer wasn't ready yet when main process booted), re-deliver scheme URL once window is ready
                if (!wasRunning && !string.IsNullOrEmpty(searchQuery))
                {
                    TriggerLxMusicSchemeSearchPlay(currentSeq, exe, playerDir, dailyDir, sourceFile, searchQuery, safeTitle, safeArtist, autoPlay, 2800);
                }

                if (!foreground && !string.IsNullOrEmpty(searchQuery))
                {
                    IntPtr ownerHandle = owner != null ? owner.Handle : IntPtr.Zero;
                    HideLxWindowsInBackground(ownerHandle, wasRunning ? 4000 : 15000);
                }

                return new NativeLaunchResult { Ok = true, Path = exe, Error = "" };
            }
            catch (Exception ex)
            {
                if (owner != null)
                {
                    MessageBox.Show(owner, "启动洛雪音乐失败：" + ex.Message, "洛雪音乐", MessageBoxButtons.OK, MessageBoxIcon.Error);
                }
                return new NativeLaunchResult { Ok = false, Path = exe, Error = ex.Message };
            }
        }

        private static string PromptMountLxMusicDirectory(IWin32Window owner, Icon appIcon)
        {
            string resolvedExe = "";
            using (var dlg = new Form())
            {
                dlg.Text = "洛雪音乐 · 挂载本地播放器";
                dlg.Size = new Size(540, 260);
                dlg.FormBorderStyle = FormBorderStyle.FixedDialog;
                dlg.StartPosition = FormStartPosition.CenterParent;
                dlg.MaximizeBox = false;
                dlg.MinimizeBox = false;
                dlg.BackColor = Color.FromArgb(246, 250, 247);
                dlg.Font = new Font("Microsoft YaHei UI", 9.5f);
                if (appIcon != null) dlg.Icon = appIcon;

                var titleLbl = new Label
                {
                    Text = "未在本机自动检测到洛雪音乐（lx-music-desktop.exe）",
                    Font = new Font("Microsoft YaHei UI", 11f, FontStyle.Bold),
                    ForeColor = Color.FromArgb(22, 108, 68),
                    Location = new Point(24, 22),
                    Size = new Size(480, 28)
                };
                var descLbl = new Label
                {
                    Text = "花花工具箱采用轻量外置挂载模式，您可以直接选择电脑上已有的\n" +
                           "lx-music 目录（包含 lx-music-desktop.exe），一次挂载永久生效并立即启动。",
                    ForeColor = Color.FromArgb(62, 78, 68),
                    Location = new Point(24, 58),
                    Size = new Size(480, 56)
                };
                var pickBtn = new Button
                {
                    Text = "📁 选择本地 lx-music 目录并立即启动",
                    BackColor = Color.FromArgb(24, 128, 80),
                    ForeColor = Color.White,
                    FlatStyle = FlatStyle.Flat,
                    Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold),
                    Cursor = Cursors.Hand,
                    Location = new Point(24, 130),
                    Size = new Size(320, 42)
                };
                pickBtn.FlatAppearance.BorderSize = 0;

                var cancelBtn = new Button
                {
                    Text = "取消",
                    BackColor = Color.FromArgb(230, 236, 232),
                    ForeColor = Color.FromArgb(44, 58, 50),
                    FlatStyle = FlatStyle.Flat,
                    Cursor = Cursors.Hand,
                    Location = new Point(358, 130),
                    Size = new Size(140, 42)
                };
                cancelBtn.FlatAppearance.BorderSize = 0;

                pickBtn.Click += delegate
                {
                    NativeDialogResult picked = NativeFileDialogs.PickFolder(
                        dlg,
                        "请选择包含 lx-music-desktop.exe 的目录",
                        "");
                    if (picked.Cancelled || !picked.Ok || string.IsNullOrEmpty(picked.Path)) return;
                    string valid = RuntimeLinksStore.NormalizeLxMusicExe(picked.Path);
                    if (string.IsNullOrEmpty(valid))
                    {
                        MessageBox.Show(dlg, "所选目录中未找到 lx-music-desktop.exe，请重新选择。", "目录校验失败", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                        return;
                    }
                    RuntimeLinksStore.SaveLink("lx-music", valid);
                    resolvedExe = valid;
                    dlg.DialogResult = DialogResult.OK;
                    dlg.Close();
                };
                cancelBtn.Click += delegate
                {
                    dlg.DialogResult = DialogResult.Cancel;
                    dlg.Close();
                };

                dlg.Controls.AddRange(new Control[] { titleLbl, descLbl, pickBtn, cancelBtn });
                dlg.ShowDialog(owner);
            }
            return resolvedExe;
        }

        /// <summary>
        /// Original LX Music source manager dialog (10 built-in sources update + custom .js import).
        /// </summary>
        public static void ShowLxMusicSourceSettingsDialog(IWin32Window owner, Icon appIcon)
        {
            using (var dialog = new Form())
            {
                dialog.Text = "洛雪音乐 · 音源管理";
                dialog.Size = new Size(550, 315);
                dialog.StartPosition = FormStartPosition.CenterParent;
                dialog.FormBorderStyle = FormBorderStyle.FixedDialog;
                dialog.MinimizeBox = false;
                dialog.MaximizeBox = false;
                dialog.BackColor = Color.FromArgb(246, 250, 247);
                dialog.Font = new Font("Microsoft YaHei UI", 9.5f);
                if (appIcon != null) dialog.Icon = appIcon;

                string sourceFile = GetMusicSourceFile();
                string existsHint = File.Exists(sourceFile)
                    ? ("当前已配置本机音源：" + sourceFile)
                    : "当前使用洛雪内置默认音源，可一键拉取 10 种常用音源或导入自定义 .js 脚本。";

                var info = new Label
                {
                    Text = "已支持内置 10 种音源，失败自动尝试其他音源。\n配置更新后，退出洛雪音乐播放器并重新打开即可生效。\n" + existsHint,
                    Location = new Point(24, 20),
                    Size = new Size(490, 78),
                    ForeColor = Color.FromArgb(44, 62, 52)
                };

                var importBtn = new Button
                {
                    Text = "📥 导入自定义洛雪音源脚本 (*.js)",
                    Location = new Point(24, 112),
                    Size = new Size(486, 44),
                    BackColor = Color.White,
                    ForeColor = Color.FromArgb(24, 86, 58),
                    FlatStyle = FlatStyle.Flat,
                    Cursor = Cursors.Hand
                };
                importBtn.FlatAppearance.BorderColor = Color.FromArgb(156, 202, 174);

                var updateBtn = new Button
                {
                    Text = "🔄 一键更新仓库全部 10 种内置音源",
                    Location = new Point(24, 172),
                    Size = new Size(486, 44),
                    BackColor = Color.FromArgb(24, 128, 80),
                    ForeColor = Color.White,
                    FlatStyle = FlatStyle.Flat,
                    Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Bold),
                    Cursor = Cursors.Hand
                };
                updateBtn.FlatAppearance.BorderSize = 0;

                var tipLbl = new Label
                {
                    Text = "包含音源：changqing / flower / grass / huanyin / huibq / ikun / juhe / lx / qdy / sixyin",
                    Location = new Point(24, 230),
                    Size = new Size(490, 32),
                    ForeColor = Color.FromArgb(100, 118, 108),
                    Font = new Font("Microsoft YaHei UI", 8.5f)
                };

                bool busy = false;
                updateBtn.Click += async delegate
                {
                    if (busy) return;
                    busy = true;
                    updateBtn.Enabled = false;
                    importBtn.Enabled = false;
                    try
                    {
                        info.Text = "⏳ 正在获取仓库全部 10 种音源，完成前保留原配置…";
                        string[] names = new[]
                        {
                            "changqing", "flower", "grass", "huanyin", "huibq",
                            "ikun", "juhe", "lx", "qdy", "sixyin"
                        };

                        var sourcesList = new List<Dictionary<string, object>>();
                        int okCount = 0;
                        foreach (string name in names)
                        {
                            string url = "https://raw.githubusercontent.com/pdone/lx-music-source/main/" + name + "/latest.js";
                            string script = await DownloadTextWithTimeoutAsync(url, 25000);
                            if (string.IsNullOrEmpty(script) || script.IndexOf("@name", StringComparison.Ordinal) < 0 || script.Length > 4 * 1024 * 1024)
                            {
                                throw new InvalidDataException(name + " 音源内容无效");
                            }
                            var item = new Dictionary<string, object>();
                            item["id"] = name;
                            item["name"] = name;
                            item["script"] = script;
                            sourcesList.Add(item);
                            okCount++;
                            if (!dialog.IsDisposed)
                            {
                                info.Text = string.Format(
                                    CultureInfo.InvariantCulture,
                                    "⏳ 正在获取仓库音源 ({0}/{1})：{2} …",
                                    okCount, names.Length, name);
                            }
                        }

                        var payload = new Dictionary<string, object>();
                        payload["sources"] = sourcesList;
                        var ser = new JavaScriptSerializer();
                        ser.MaxJsonLength = 32 * 1024 * 1024;
                        string data = ser.Serialize(payload);

                        await SaveMusicSourceAtomicallyAsync(sourceFile, data);
                        if (!dialog.IsDisposed)
                        {
                            info.Text = "✅ 10 种音源已全部更新保存！\n请退出洛雪音乐后重新打开，即可自动生效并在失败时智能切换。";
                        }
                    }
                    catch (Exception ex)
                    {
                        if (!dialog.IsDisposed)
                        {
                            info.Text = "⚠ 更新失败，原音源配置保持不变。";
                            MessageBox.Show(dialog, ex.Message, "音源更新失败", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                        }
                    }
                    finally
                    {
                        busy = false;
                        if (!dialog.IsDisposed)
                        {
                            updateBtn.Enabled = true;
                            importBtn.Enabled = true;
                        }
                    }
                };

                importBtn.Click += async delegate
                {
                    if (busy) return;
                    using (var picker = new OpenFileDialog())
                    {
                        picker.Filter = "洛雪自定义音源 (*.js)|*.js";
                        picker.Title = "选择要导入的洛雪音源脚本";
                        if (picker.ShowDialog(dialog) != DialogResult.OK) return;

                        busy = true;
                        importBtn.Enabled = false;
                        updateBtn.Enabled = false;
                        try
                        {
                            string script = File.ReadAllText(picker.FileName, Encoding.UTF8);
                            if (script.Length > 4 * 1024 * 1024 ||
                                script.IndexOf("@name", StringComparison.Ordinal) < 0 ||
                                script.IndexOf("lx", StringComparison.OrdinalIgnoreCase) < 0)
                            {
                                throw new InvalidDataException("请选择有效的洛雪音源脚本（需包含 @name 与 lx 标识，最大 4MB）。");
                            }
                            await SaveMusicSourceAtomicallyAsync(sourceFile, script);
                            if (!dialog.IsDisposed)
                            {
                                info.Text = "✅ 自定义音源已保存到：" + sourceFile + "\n请关闭洛雪音乐后重新打开生效。";
                            }
                        }
                        catch (Exception ex)
                        {
                            if (!dialog.IsDisposed)
                            {
                                MessageBox.Show(dialog, "音源未保存：" + ex.Message, "音源设置", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                            }
                        }
                        finally
                        {
                            busy = false;
                            if (!dialog.IsDisposed)
                            {
                                importBtn.Enabled = true;
                                updateBtn.Enabled = true;
                            }
                        }
                    }
                };

                dialog.FormClosing += delegate(object s, FormClosingEventArgs e)
                {
                    if (busy) e.Cancel = true;
                };

                dialog.Controls.AddRange(new Control[] { info, importBtn, updateBtn, tipLbl });
                dialog.ShowDialog(owner);
            }
        }

        private static async Task<string> DownloadTextWithTimeoutAsync(string url, int timeoutMs)
        {
            using (var wc = new WebClient())
            {
                wc.Encoding = Encoding.UTF8;
                wc.Headers.Add("User-Agent", "HuahuaToolbox/6.0");
                Task<string> dlTask = wc.DownloadStringTaskAsync(new Uri(url));
                Task done = await Task.WhenAny(dlTask, Task.Delay(timeoutMs));
                if (done != dlTask)
                {
                    try { wc.CancelAsync(); } catch { }
                    throw new TimeoutException("下载超时：" + url);
                }
                return await dlTask;
            }
        }

        private static Task SaveMusicSourceAtomicallyAsync(string destination, string data)
        {
            return Task.Run(delegate
            {
                string dir = Path.GetDirectoryName(destination);
                if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
                string temp = destination + "." + Guid.NewGuid().ToString("N") + ".tmp";
                File.WriteAllText(temp, data, new UTF8Encoding(false));
                try
                {
                    if (File.Exists(destination))
                    {
                        File.Replace(temp, destination, destination + ".bak");
                    }
                    else
                    {
                        File.Move(temp, destination);
                    }
                }
                finally
                {
                    if (File.Exists(temp))
                    {
                        try { File.Delete(temp); } catch { }
                    }
                }
            });
        }

        public static string GetTiktokDownloaderConfigFilePath()
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            return Path.Combine(localApp, "HuahuaToolboxV6", "config", "tiktok-downloader-path.txt");
        }

        private static bool IsV3DramaDownloaderName(string text)
        {
            if (string.IsNullOrEmpty(text)) return false;
            return text.IndexOf("全能短剧", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   text.IndexOf("短剧视频下载", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   text.IndexOf("TikTokDramaDownloader", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   text.IndexOf("-3.1.", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   text.IndexOf("-3.", StringComparison.OrdinalIgnoreCase) >= 0;
        }

        private static bool IsDramaDownloaderNameMatch(string text)
        {
            if (string.IsNullOrEmpty(text)) return false;
            return IsV3DramaDownloaderName(text) ||
                   text.IndexOf("tiktok-drama-downloader", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   text.IndexOf("TikTok", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   text.IndexOf("短剧下载", StringComparison.OrdinalIgnoreCase) >= 0;
        }

        private static bool IsUninstallerOrHelperExeName(string fileName)
        {
            if (string.IsNullOrEmpty(fileName)) return true;
            return fileName.StartsWith("unins", StringComparison.OrdinalIgnoreCase) ||
                   fileName.StartsWith("Uninstall", StringComparison.OrdinalIgnoreCase) ||
                   fileName.IndexOf("elevate", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   fileName.IndexOf("squirrel", StringComparison.OrdinalIgnoreCase) >= 0;
        }

        private static bool IsLegacyV2DownloaderPath(string fullPath)
        {
            if (string.IsNullOrEmpty(fullPath)) return false;
            string fn = Path.GetFileName(fullPath) ?? "";
            if (IsV3DramaDownloaderName(fn)) return false;
            return fullPath.IndexOf("Setup-2.", StringComparison.OrdinalIgnoreCase) >= 0 ||
                   string.Equals(fn, "TikTok短剧下载器.exe", StringComparison.OrdinalIgnoreCase) ||
                   fn.IndexOf("TikTok短剧下载器-Setup", StringComparison.OrdinalIgnoreCase) >= 0;
        }

        private static string TryNormalizeTiktokExeCandidate(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim().Trim('"');
            try
            {
                if (File.Exists(clean))
                {
                    return Path.GetFullPath(clean);
                }
                if (Directory.Exists(clean))
                {
                    string[] named = new[]
                    {
                        Path.Combine(clean, "全能短剧视频下载器.exe"),
                        Path.Combine(clean, "TikTokDramaDownloader.exe"),
                        Path.Combine(clean, "tiktok-drama-downloader.exe"),
                        Path.Combine(clean, "TikTok短剧下载器.exe")
                    };
                    for (int i = 0; i < named.Length; i++)
                    {
                        if (File.Exists(named[i])) return Path.GetFullPath(named[i]);
                    }
                    string picked = PickBestExeFromDirectory(clean);
                    if (!string.IsNullOrEmpty(picked)) return picked;
                }
            }
            catch { }
            return "";
        }

        private static string PickBestExeFromDirectory(string dir)
        {
            if (string.IsNullOrWhiteSpace(dir) || !Directory.Exists(dir)) return "";
            try
            {
                string[] exes = Directory.GetFiles(dir, "*.exe", SearchOption.TopDirectoryOnly);
                if (exes == null || exes.Length == 0) return "";
                string bestV3 = "";
                string bestLegacy = "";
                string fallbackAny = "";
                for (int i = 0; i < exes.Length; i++)
                {
                    string f = exes[i];
                    string fn = Path.GetFileName(f) ?? "";
                    if (IsUninstallerOrHelperExeName(fn))
                    {
                        continue;
                    }
                    if (IsV3DramaDownloaderName(fn))
                    {
                        bestV3 = Path.GetFullPath(f);
                        break;
                    }
                    if (string.IsNullOrEmpty(bestLegacy) && IsDramaDownloaderNameMatch(fn))
                    {
                        bestLegacy = Path.GetFullPath(f);
                    }
                    if (string.IsNullOrEmpty(fallbackAny))
                    {
                        fallbackAny = Path.GetFullPath(f);
                    }
                }
                if (!string.IsNullOrEmpty(bestV3)) return bestV3;
                if (!string.IsNullOrEmpty(bestLegacy)) return bestLegacy;
                return fallbackAny;
            }
            catch
            {
                return "";
            }
        }

        private static string ExtractCleanExeFromRegistryValue(string rawVal)
        {
            if (string.IsNullOrWhiteSpace(rawVal)) return "";
            string s = rawVal.Trim();
            int commaIdx = s.LastIndexOf(',');
            if (commaIdx > 0 && s.IndexOf(".exe", StringComparison.OrdinalIgnoreCase) < commaIdx)
            {
                s = s.Substring(0, commaIdx).Trim();
            }
            if (s.StartsWith("\"", StringComparison.Ordinal))
            {
                int endQuote = s.IndexOf('"', 1);
                if (endQuote > 1)
                {
                    s = s.Substring(1, endQuote - 1);
                }
            }
            else
            {
                int exeIdx = s.IndexOf(".exe", StringComparison.OrdinalIgnoreCase);
                if (exeIdx > 0)
                {
                    s = s.Substring(0, exeIdx + 4);
                }
            }
            return s.Trim().Trim('"');
        }

        private static string TryResolveInstalledDramaDownloaderFromRegistry(out bool isV3Match)
        {
            isV3Match = false;
            string bestV3 = "";
            string bestLegacy = "";
            RegistryKey[] roots = new[] { Registry.CurrentUser, Registry.LocalMachine };
            string[] subPaths = new[]
            {
                @"Software\Microsoft\Windows\CurrentVersion\Uninstall",
                @"Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall"
            };

            for (int r = 0; r < roots.Length; r++)
            {
                for (int sp = 0; sp < subPaths.Length; sp++)
                {
                    try
                    {
                        using (RegistryKey uninstallRoot = roots[r].OpenSubKey(subPaths[sp]))
                        {
                            if (uninstallRoot == null) continue;
                            string[] keyNames = uninstallRoot.GetSubKeyNames();
                            for (int k = 0; k < keyNames.Length; k++)
                            {
                                try
                                {
                                    using (RegistryKey appKey = uninstallRoot.OpenSubKey(keyNames[k]))
                                    {
                                        if (appKey == null) continue;
                                        string displayName = Convert.ToString(appKey.GetValue("DisplayName") ?? "");
                                        if (!IsDramaDownloaderNameMatch(displayName)) continue;

                                        string displayVersion = Convert.ToString(appKey.GetValue("DisplayVersion") ?? "");
                                        bool entryIsV3 = IsV3DramaDownloaderName(displayName) ||
                                                         displayVersion.StartsWith("3.", StringComparison.OrdinalIgnoreCase);

                                        string foundExe = "";
                                        string installLoc = Convert.ToString(appKey.GetValue("InstallLocation") ?? "").Trim().Trim('"');
                                        if (!string.IsNullOrEmpty(installLoc) && Directory.Exists(installLoc))
                                        {
                                            foundExe = TryNormalizeTiktokExeCandidate(installLoc);
                                        }
                                        if (string.IsNullOrEmpty(foundExe))
                                        {
                                            string iconExe = ExtractCleanExeFromRegistryValue(Convert.ToString(appKey.GetValue("DisplayIcon") ?? ""));
                                            if (!string.IsNullOrEmpty(iconExe) && File.Exists(iconExe) &&
                                                !IsUninstallerOrHelperExeName(Path.GetFileName(iconExe) ?? ""))
                                            {
                                                foundExe = Path.GetFullPath(iconExe);
                                            }
                                        }
                                        if (string.IsNullOrEmpty(foundExe))
                                        {
                                            string uninstExe = ExtractCleanExeFromRegistryValue(Convert.ToString(appKey.GetValue("UninstallString") ?? ""));
                                            if (!string.IsNullOrEmpty(uninstExe))
                                            {
                                                string uninstDir = Path.GetDirectoryName(uninstExe);
                                                if (!string.IsNullOrEmpty(uninstDir) && Directory.Exists(uninstDir))
                                                {
                                                    foundExe = TryNormalizeTiktokExeCandidate(uninstDir);
                                                }
                                            }
                                        }

                                        if (!string.IsNullOrEmpty(foundExe) &&
                                            foundExe.IndexOf("Setup", StringComparison.OrdinalIgnoreCase) < 0)
                                        {
                                            if (entryIsV3 || IsV3DramaDownloaderName(foundExe))
                                            {
                                                bestV3 = foundExe;
                                                isV3Match = true;
                                                return bestV3;
                                            }
                                            if (string.IsNullOrEmpty(bestLegacy))
                                            {
                                                bestLegacy = foundExe;
                                            }
                                        }
                                    }
                                }
                                catch { }
                            }
                        }
                    }
                    catch { }
                }
            }

            return bestLegacy;
        }

        private static Version TryExtractExeVersion(string exePath)
        {
            if (string.IsNullOrWhiteSpace(exePath)) return new Version(0, 0, 0, 0);
            try
            {
                if (File.Exists(exePath))
                {
                    FileVersionInfo fvi = FileVersionInfo.GetVersionInfo(exePath);
                    if (fvi != null && !string.IsNullOrWhiteSpace(fvi.FileVersion))
                    {
                        string cleanVer = fvi.FileVersion.Trim().Split(' ')[0];
                        Version parsed;
                        if (Version.TryParse(cleanVer, out parsed))
                        {
                            return parsed;
                        }
                    }
                }
            }
            catch { }

            // Fallback: parse x.y.z from filename (e.g. 全能短剧视频下载器-Setup-3.2.0-x64.exe)
            string fn = Path.GetFileNameWithoutExtension(exePath) ?? "";
            string[] tokens = fn.Split(new[] { '-', '_', ' ' }, StringSplitOptions.RemoveEmptyEntries);
            for (int i = 0; i < tokens.Length; i++)
            {
                string tok = tokens[i].TrimStart('v', 'V');
                Version v;
                if (tok.IndexOf('.') > 0 && Version.TryParse(tok, out v))
                {
                    return v;
                }
            }
            return new Version(0, 0, 0, 0);
        }

        private static bool IsCandidateNewerExe(string newerCandidate, string baselinePath)
        {
            if (string.IsNullOrEmpty(newerCandidate) || !File.Exists(newerCandidate)) return false;
            if (string.IsNullOrEmpty(baselinePath) || !File.Exists(baselinePath)) return true;
            if (string.Equals(Path.GetFullPath(newerCandidate), Path.GetFullPath(baselinePath), StringComparison.OrdinalIgnoreCase))
            {
                return false;
            }
            Version vNew = TryExtractExeVersion(newerCandidate);
            Version vOld = TryExtractExeVersion(baselinePath);
            if (vNew > vOld && vNew.Major > 0) return true;
            if (vOld > vNew && vOld.Major > 0) return false;
            try
            {
                DateTime tNew = File.GetLastWriteTimeUtc(newerCandidate);
                DateTime tOld = File.GetLastWriteTimeUtc(baselinePath);
                return tNew > tOld.AddSeconds(5);
            }
            catch
            {
                return false;
            }
        }

        /// <summary>
        /// Scans D:\花花工具箱重构\build\tiktok-drama-downloader\dist, &lt;repo&gt;\build\tiktok-drama-downloader\dist,
        /// and &lt;appDir&gt;\tools\tiktok-drama-downloader for the newest runnable or Setup .exe.
        /// </summary>
        private static string TryResolveNewestDistDownloaderExe(string baseDir, out string bestRunnableExe, out string bestSetupExe)
        {
            bestRunnableExe = "";
            bestSetupExe = "";

            var searchDirs = new List<string>
            {
                @"D:\花花工具箱重构\build\tiktok-drama-downloader\dist",
                @"D:\花花工具箱重构\build\tiktok-drama-downloader",
                Path.Combine(baseDir ?? "", "tools", "tiktok-drama-downloader")
            };
            string cur = baseDir;
            for (int i = 0; i < 5 && !string.IsNullOrEmpty(cur); i++)
            {
                searchDirs.Add(Path.Combine(cur, "build", "tiktok-drama-downloader", "dist"));
                searchDirs.Add(Path.Combine(cur, "tools", "tiktok-drama-downloader"));
                cur = Path.GetDirectoryName(cur);
            }

            var candidateExes = new List<string>();
            for (int d = 0; d < searchDirs.Count; d++)
            {
                string dir = searchDirs[d];
                if (string.IsNullOrWhiteSpace(dir) || !Directory.Exists(dir)) continue;

                // 1. Check win-unpacked subfolder first (directly runnable Electron build)
                string winUnpacked = Path.Combine(dir, "win-unpacked");
                if (Directory.Exists(winUnpacked))
                {
                    string unpackedBest = PickBestExeFromDirectory(winUnpacked);
                    if (!string.IsNullOrEmpty(unpackedBest))
                    {
                        candidateExes.Add(unpackedBest);
                    }
                }

                // 2. Check top-level .exe files in dist (portable single-file exe OR Setup installer)
                try
                {
                    string[] topExes = Directory.GetFiles(dir, "*.exe", SearchOption.TopDirectoryOnly);
                    for (int i = 0; i < topExes.Length; i++)
                    {
                        string f = topExes[i];
                        string fn = Path.GetFileName(f) ?? "";
                        if (IsUninstallerOrHelperExeName(fn)) continue;
                        candidateExes.Add(Path.GetFullPath(f));
                    }
                }
                catch { }
            }

            for (int i = 0; i < candidateExes.Count; i++)
            {
                string cand = candidateExes[i];
                if (string.IsNullOrEmpty(cand) || !File.Exists(cand)) continue;
                string fn = Path.GetFileName(cand) ?? "";
                bool isSetup = fn.IndexOf("Setup", StringComparison.OrdinalIgnoreCase) >= 0;
                if (isSetup)
                {
                    if (string.IsNullOrEmpty(bestSetupExe) || IsCandidateNewerExe(cand, bestSetupExe))
                    {
                        bestSetupExe = cand;
                    }
                }
                else
                {
                    if (string.IsNullOrEmpty(bestRunnableExe) || IsCandidateNewerExe(cand, bestRunnableExe))
                    {
                        bestRunnableExe = cand;
                    }
                }
            }

            if (!string.IsNullOrEmpty(bestRunnableExe))
            {
                if (!string.IsNullOrEmpty(bestSetupExe) && IsCandidateNewerExe(bestSetupExe, bestRunnableExe))
                {
                    return bestSetupExe;
                }
                return bestRunnableExe;
            }
            return bestSetupExe;
        }

        public static string ResolveInstalledTiktokDownloaderOnly(string appBaseDir = null)
        {
            string baseDir = string.IsNullOrWhiteSpace(appBaseDir)
                ? AppDomain.CurrentDomain.BaseDirectory
                : appBaseDir.Trim();
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string progFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
            string progFiles86 = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86);
            bool v3;
            return TryResolveInstalledDramaDownloaderExe(baseDir, localApp, progFiles, progFiles86, out v3);
        }

        private static string TryResolveInstalledDramaDownloaderExe(
            string baseDir,
            string localApp,
            string progFiles,
            string progFiles86,
            out bool isV3Installed)
        {
            isV3Installed = false;

            // 1. Always check D:\花花工具箱重构\build\tiktok-drama-downloader\dist\win-unpacked and bundled tools\tiktok-drama-downloader FIRST
            var priorityUnpacked = new List<string>
            {
                @"D:\花花工具箱重构\build\tiktok-drama-downloader\dist\win-unpacked\全能短剧视频下载器.exe",
                @"D:\花花工具箱重构\build\tiktok-drama-downloader\dist\win-unpacked\TikTokDramaDownloader.exe",
                @"D:\花花工具箱重构\build\tiktok-drama-downloader\win-unpacked\全能短剧视频下载器.exe",
                @"D:\花花工具箱重构\build\tiktok-drama-downloader\win-unpacked\TikTokDramaDownloader.exe",
                Path.Combine(baseDir, "tools", "tiktok-drama-downloader", "win-unpacked", "全能短剧视频下载器.exe"),
                Path.Combine(baseDir, "tools", "tiktok-drama-downloader", "全能短剧视频下载器.exe"),
                Path.Combine(baseDir, "tools", "tiktok-drama-downloader", "TikTokDramaDownloader.exe")
            };
            if (Directory.Exists(@"D:\花花工具箱重构\build\tiktok-drama-downloader\dist\win-unpacked"))
            {
                string bestInDistUnpacked = PickBestExeFromDirectory(@"D:\花花工具箱重构\build\tiktok-drama-downloader\dist\win-unpacked");
                if (!string.IsNullOrEmpty(bestInDistUnpacked)) priorityUnpacked.Insert(0, bestInDistUnpacked);
            }
            for (int i = 0; i < priorityUnpacked.Count; i++)
            {
                string cand = priorityUnpacked[i];
                if (!string.IsNullOrWhiteSpace(cand) && File.Exists(cand))
                {
                    isV3Installed = true;
                    return Path.GetFullPath(cand);
                }
            }

            // 2. Installed v3.1+ app candidates (%LOCALAPPDATA%\Programs, Program Files)
            var v3Candidates = new List<string>
            {
                Path.Combine(localApp, "Programs", "全能短剧视频下载器", "全能短剧视频下载器.exe"),
                Path.Combine(localApp, "Programs", "tiktok-drama-downloader", "全能短剧视频下载器.exe"),
                Path.Combine(localApp, "Programs", "tiktok-drama-downloader", "TikTokDramaDownloader.exe"),
                Path.Combine(localApp, "Programs", "TikTokDramaDownloader", "TikTokDramaDownloader.exe"),
                Path.Combine(localApp, "Programs", "TikTokDramaDownloader", "全能短剧视频下载器.exe"),
                Path.Combine(progFiles, "全能短剧视频下载器", "全能短剧视频下载器.exe"),
                Path.Combine(progFiles, "TikTokDramaDownloader", "TikTokDramaDownloader.exe"),
                Path.Combine(progFiles86, "全能短剧视频下载器", "全能短剧视频下载器.exe"),
                Path.Combine(progFiles86, "TikTokDramaDownloader", "TikTokDramaDownloader.exe")
            };
            string cur = baseDir;
            for (int i = 0; i < 5 && !string.IsNullOrEmpty(cur); i++)
            {
                v3Candidates.Add(Path.Combine(cur, "build", "tiktok-drama-downloader", "dist", "win-unpacked", "全能短剧视频下载器.exe"));
                v3Candidates.Add(Path.Combine(cur, "build", "tiktok-drama-downloader", "dist", "win-unpacked", "TikTokDramaDownloader.exe"));
                v3Candidates.Add(Path.Combine(cur, "tools", "tiktok-drama-downloader", "全能短剧视频下载器.exe"));
                v3Candidates.Add(Path.Combine(cur, "tools", "tiktok-drama-downloader", "TikTokDramaDownloader.exe"));
                cur = Path.GetDirectoryName(cur);
            }
            for (int i = 0; i < v3Candidates.Count; i++)
            {
                string cand = v3Candidates[i];
                if (!string.IsNullOrWhiteSpace(cand))
                {
                    try
                    {
                        if (File.Exists(cand))
                        {
                            isV3Installed = true;
                            return Path.GetFullPath(cand);
                        }
                    }
                    catch { }
                }
            }

            // 3. Windows Registry Uninstall keys (handles custom install drives such as D:\ / E:\)
            bool regIsV3;
            string fromReg = TryResolveInstalledDramaDownloaderFromRegistry(out regIsV3);
            if (!string.IsNullOrEmpty(fromReg) && regIsV3)
            {
                isV3Installed = true;
                return fromReg;
            }

            // 4. Scan %LOCALAPPDATA%\Programs and Program Files one level deep for v3 folder names
            string[] programRoots = new[] { Path.Combine(localApp, "Programs"), progFiles, progFiles86 };
            string legacyProgramMatch = "";
            for (int r = 0; r < programRoots.Length; r++)
            {
                string pRoot = programRoots[r];
                if (string.IsNullOrWhiteSpace(pRoot) || !Directory.Exists(pRoot)) continue;
                try
                {
                    string[] subDirs = Directory.GetDirectories(pRoot);
                    for (int i = 0; i < subDirs.Length; i++)
                    {
                        string dirName = Path.GetFileName(subDirs[i]) ?? "";
                        if (!IsDramaDownloaderNameMatch(dirName)) continue;
                        string foundInSub = PickBestExeFromDirectory(subDirs[i]);
                        if (string.IsNullOrEmpty(foundInSub)) continue;
                        if (IsV3DramaDownloaderName(dirName) || IsV3DramaDownloaderName(Path.GetFileName(foundInSub) ?? ""))
                        {
                            isV3Installed = true;
                            return foundInSub;
                        }
                        if (string.IsNullOrEmpty(legacyProgramMatch))
                        {
                            legacyProgramMatch = foundInSub;
                        }
                    }
                }
                catch { }
            }

            if (!string.IsNullOrEmpty(fromReg))
            {
                return fromReg;
            }
            if (!string.IsNullOrEmpty(legacyProgramMatch))
            {
                return legacyProgramMatch;
            }

            // 5. Legacy v2 fallback locations
            var legacyCandidates = new List<string>
            {
                Path.Combine(localApp, "Programs", "tiktok-drama-downloader", "TikTok短剧下载器.exe"),
                Path.Combine(localApp, "Programs", "tiktok-drama-downloader", "tiktok-drama-downloader.exe"),
                Path.Combine(localApp, "Programs", "TikTok短剧下载器", "TikTok短剧下载器.exe"),
                Path.Combine(progFiles, "TikTok短剧下载器", "TikTok短剧下载器.exe"),
                Path.Combine(progFiles86, "TikTok短剧下载器", "TikTok短剧下载器.exe"),
                Path.Combine(baseDir, "tools", "tiktok-drama-downloader", "TikTok短剧下载器.exe"),
                Path.Combine(baseDir, "tools", "tiktok-drama-downloader", "tiktok-drama-downloader.exe")
            };
            for (int i = 0; i < legacyCandidates.Count; i++)
            {
                string cand = legacyCandidates[i];
                if (!string.IsNullOrWhiteSpace(cand))
                {
                    try
                    {
                        if (File.Exists(cand)) return Path.GetFullPath(cand);
                    }
                    catch { }
                }
            }

            return "";
        }

        public static void SaveTiktokDownloaderPath(string exePath)
        {
            if (string.IsNullOrWhiteSpace(exePath)) return;
            string clean = exePath.Trim().Trim('"');
            Encoding utf8NoBom = new UTF8Encoding(false);
            string primaryCfg = GetTiktokDownloaderConfigFilePath();
            try
            {
                string dir = Path.GetDirectoryName(primaryCfg);
                if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
                File.WriteAllText(primaryCfg, clean, utf8NoBom);
            }
            catch { }

            try
            {
                string dataRootCfg = Path.Combine(RuntimeLinksStore.GetDataRoot(), "config", "tiktok-downloader-path.txt");
                if (!string.Equals(dataRootCfg, primaryCfg, StringComparison.OrdinalIgnoreCase))
                {
                    string d2 = Path.GetDirectoryName(dataRootCfg);
                    if (!string.IsNullOrEmpty(d2)) Directory.CreateDirectory(d2);
                    File.WriteAllText(dataRootCfg, clean, utf8NoBom);
                }
            }
            catch { }

            RuntimeLinksStore.SaveLink("tiktok-downloader", clean);
        }

        public static string ResolveTiktokDownloaderExe(string customExePath = null, string appBaseDir = null)
        {
            // 1. Explicit customExePath (if provided and exists)
            string fromCustom = TryNormalizeTiktokExeCandidate(customExePath);
            if (!string.IsNullOrEmpty(fromCustom)) return fromCustom;

            string baseDir = string.IsNullOrWhiteSpace(appBaseDir)
                ? AppDomain.CurrentDomain.BaseDirectory
                : appBaseDir.Trim();
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string progFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
            string progFiles86 = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86);

            // 2. Highest priority: check newest build in D:\花花工具箱重构\build\tiktok-drama-downloader\dist & bundled tools
            string distRunnableExe;
            string distSetupExe;
            string newestDistExe = TryResolveNewestDistDownloaderExe(baseDir, out distRunnableExe, out distSetupExe);

            bool hasV3Installed;
            string installedExe = TryResolveInstalledDramaDownloaderExe(baseDir, localApp, progFiles, progFiles86, out hasV3Installed);

            // If dist has a directly runnable exe (win-unpacked or portable exe) that is newer than or equal to installedExe, use it directly!
            if (!string.IsNullOrEmpty(distRunnableExe))
            {
                if (string.IsNullOrEmpty(installedExe) ||
                    string.Equals(distRunnableExe, installedExe, StringComparison.OrdinalIgnoreCase) ||
                    IsCandidateNewerExe(distRunnableExe, installedExe))
                {
                    SaveTiktokDownloaderPath(distRunnableExe);
                    return distRunnableExe;
                }
            }

            // If dist has a newer Setup installer than the installed version, return it so DramaDownloaderHost can auto-upgrade silently (/S)!
            if (!string.IsNullOrEmpty(distSetupExe))
            {
                if (string.IsNullOrEmpty(installedExe) || IsCandidateNewerExe(distSetupExe, installedExe))
                {
                    return distSetupExe;
                }
            }

            // 3. Saved path in %LOCALAPPDATA%\HuahuaToolboxV6\config\tiktok-downloader-path.txt or runtime-links.json
            string savedCandidate = "";
            string[] savedCfgFiles = new[]
            {
                GetTiktokDownloaderConfigFilePath(),
                Path.Combine(RuntimeLinksStore.GetDataRoot(), "config", "tiktok-downloader-path.txt")
            };
            for (int i = 0; i < savedCfgFiles.Length; i++)
            {
                try
                {
                    string cfgFile = savedCfgFiles[i];
                    if (!string.IsNullOrEmpty(cfgFile) && File.Exists(cfgFile))
                    {
                        string savedRaw = File.ReadAllText(cfgFile, Encoding.UTF8);
                        string validSaved = TryNormalizeTiktokExeCandidate(savedRaw);
                        if (!string.IsNullOrEmpty(validSaved))
                        {
                            savedCandidate = validSaved;
                            break;
                        }
                    }
                }
                catch { }
            }
            if (string.IsNullOrEmpty(savedCandidate))
            {
                savedCandidate = TryNormalizeTiktokExeCandidate(RuntimeLinksStore.ReadLink("tiktok-downloader"));
            }

            if (!string.IsNullOrEmpty(savedCandidate))
            {
                bool savedIsSetup = savedCandidate.IndexOf("Setup", StringComparison.OrdinalIgnoreCase) >= 0;
                bool savedIsLegacyV2 = IsLegacyV2DownloaderPath(savedCandidate);

                if (!string.IsNullOrEmpty(installedExe) &&
                    ((savedIsSetup || savedIsLegacyV2) || IsCandidateNewerExe(installedExe, savedCandidate)))
                {
                    SaveTiktokDownloaderPath(installedExe);
                    return installedExe;
                }
                return savedCandidate;
            }

            if (!string.IsNullOrEmpty(installedExe))
            {
                return installedExe;
            }
            if (!string.IsNullOrEmpty(newestDistExe))
            {
                return newestDistExe;
            }
            return "";
        }

        private static string PromptPickTiktokDownloaderFile(IWin32Window owner, string initialPath)
        {
            using (var dlg = new OpenFileDialog())
            {
                dlg.Title = "请选择 全能短剧视频下载器.exe (3.1.0) 或安装包";
                dlg.Filter = "全能短剧视频下载器 / TikTokDramaDownloader (*.exe)|*.exe|所有文件 (*.*)|*.*";
                dlg.Multiselect = false;
                dlg.CheckFileExists = true;
                if (!string.IsNullOrWhiteSpace(initialPath))
                {
                    try
                    {
                        string initDir = File.Exists(initialPath) ? Path.GetDirectoryName(initialPath) : initialPath;
                        if (!string.IsNullOrEmpty(initDir) && Directory.Exists(initDir))
                        {
                            dlg.InitialDirectory = initDir;
                        }
                    }
                    catch { }
                }
                else if (Directory.Exists(@"D:\花花工具箱重构\build\tiktok-drama-downloader\dist"))
                {
                    dlg.InitialDirectory = @"D:\花花工具箱重构\build\tiktok-drama-downloader\dist";
                }

                if (dlg.ShowDialog(owner) == DialogResult.OK && !string.IsNullOrWhiteSpace(dlg.FileName) && File.Exists(dlg.FileName))
                {
                    return Path.GetFullPath(dlg.FileName);
                }
            }
            return "";
        }

        private static Dictionary<string, object> StartTiktokExecutable(string foundPath)
        {
            var res = new Dictionary<string, object>();
            bool isSetup = foundPath.IndexOf("Setup", StringComparison.OrdinalIgnoreCase) >= 0;
            try
            {
                var psi = new ProcessStartInfo(foundPath)
                {
                    UseShellExecute = true,
                    WorkingDirectory = Path.GetDirectoryName(foundPath) ?? ""
                };
                Process.Start(psi);
                res["ok"] = true;
                res["launched"] = true;
                res["cancelled"] = false;
                res["path"] = foundPath;
                res["isSetup"] = isSetup;
                res["error"] = "";
                return res;
            }
            catch (Exception ex)
            {
                res["ok"] = false;
                res["launched"] = false;
                res["cancelled"] = false;
                res["path"] = foundPath;
                res["isSetup"] = isSetup;
                res["error"] = "启动全能短剧视频下载器失败：" + ex.Message;
                return res;
            }
        }

        public static Dictionary<string, object> LaunchTiktokDownloader(string customExePath = null)
        {
            return LaunchTiktokDownloader(customExePath, false, null, null);
        }

        public static Dictionary<string, object> LaunchTiktokDownloader(
            string customExePath,
            bool pickIfMissing,
            IWin32Window owner = null,
            string appBaseDir = null)
        {
            string foundPath = ResolveTiktokDownloaderExe(customExePath, appBaseDir);
            if (string.IsNullOrEmpty(foundPath))
            {
                if (!pickIfMissing)
                {
                    var missing = new Dictionary<string, object>();
                    missing["ok"] = false;
                    missing["launched"] = false;
                    missing["cancelled"] = false;
                    missing["path"] = "";
                    missing["isSetup"] = false;
                    missing["error"] = "未在本机检测到全能短剧视频下载器 3.1.0（或 TikTokDramaDownloader）程序或安装包，请手动指定本地程序路径。";
                    return missing;
                }

                string picked = PromptPickTiktokDownloaderFile(owner, customExePath);
                if (string.IsNullOrEmpty(picked))
                {
                    var cancelled = new Dictionary<string, object>();
                    cancelled["ok"] = false;
                    cancelled["launched"] = false;
                    cancelled["cancelled"] = true;
                    cancelled["path"] = "";
                    cancelled["isSetup"] = false;
                    cancelled["error"] = "";
                    return cancelled;
                }

                SaveTiktokDownloaderPath(picked);
                foundPath = picked;
            }
            else if (!string.IsNullOrWhiteSpace(customExePath))
            {
                SaveTiktokDownloaderPath(foundPath);
            }

            return StartTiktokExecutable(foundPath);
        }

        public static Dictionary<string, object> PickAndLaunchTiktokDownloader(
            IWin32Window owner = null,
            bool launchAfterPick = true,
            string appBaseDir = null)
        {
            string existing = ResolveTiktokDownloaderExe(null, appBaseDir);
            string picked = PromptPickTiktokDownloaderFile(owner, existing);
            if (string.IsNullOrEmpty(picked))
            {
                var cancelled = new Dictionary<string, object>();
                cancelled["ok"] = false;
                cancelled["launched"] = false;
                cancelled["cancelled"] = true;
                cancelled["path"] = existing ?? "";
                cancelled["isSetup"] = !string.IsNullOrEmpty(existing) && existing.IndexOf("Setup", StringComparison.OrdinalIgnoreCase) >= 0;
                cancelled["error"] = "";
                return cancelled;
            }

            SaveTiktokDownloaderPath(picked);
            if (!launchAfterPick)
            {
                var savedOnly = new Dictionary<string, object>();
                savedOnly["ok"] = true;
                savedOnly["launched"] = false;
                savedOnly["cancelled"] = false;
                savedOnly["path"] = picked;
                savedOnly["isSetup"] = picked.IndexOf("Setup", StringComparison.OrdinalIgnoreCase) >= 0;
                savedOnly["error"] = "";
                return savedOnly;
            }

            return StartTiktokExecutable(picked);
        }

        public static FolderPickResult PickRuntimeFolder(IWin32Window owner, string rawComponent)
        {
            string comp = (rawComponent ?? "").Trim().ToLowerInvariant();
            string description;
            string initialDir = RuntimeLinksStore.ReadLink(comp);
            switch (comp)
            {
                case "yingce":
                    description = "请选择影策个人版目录（需包含 runtime\\node\\node.exe 及 canvas-backend.exe / web\\dist）";
                    break;
                case "lx-music":
                    description = "请选择洛雪音乐目录（需包含 lx-music-desktop.exe）";
                    break;
                case "libvlc":
                    description = "请选择 LibVLC / VLC 目录（需包含 libvlc.dll 或 win-x64\\libvlc.dll）";
                    break;
                case "ffmpeg":
                    description = "请选择 FFmpeg 目录（需包含 ffmpeg.exe 或 bin\\ffmpeg.exe）";
                    break;
                case "huahua-edit":
                case "weftcut":
                    description = "请选择花花剪辑 / WeftCut 运行目录";
                    break;
                case "codex-edit":
                    description = "请选择花花智能剪辑运行目录";
                    break;
                case "tiktok-downloader":
                    description = "请选择全能短剧视频下载器 3.1.0 安装目录";
                    break;
                case "tts":
                case "tts1":
                    description = "请选择 Index-TTS2 (TTS1 · 7860) 本地模型目录（需包含 webui.py / checkpoints / runtime）";
                    break;
                case "tts2":
                    description = "请选择 VoxCPM2 (TTS2 · 8808) 本地模型目录（需包含 app.py / voxcpm / runtime）";
                    break;
                case "pet-library":
                    description = "请选择花花桌宠图集包目录（需包含 catalog.json）";
                    break;
                case "arcade":
                    description = "请选择单机怀旧游戏扩展包目录";
                    break;
                case "drama-roughcut":
                    description = "请选择语音识别粗剪包目录（需包含 roughcut.py、runtime、models）";
                    break;
                default:
                    return new FolderPickResult
                    {
                        Ok = false,
                        Cancelled = false,
                        Component = comp,
                        Path = "",
                        Error = "不支持的运行库组件：" + rawComponent
                    };
            }

            NativeDialogResult dialogRes = NativeFileDialogs.PickFolder(owner, description, initialDir);
            if (dialogRes.Cancelled)
            {
                return new FolderPickResult
                {
                    Ok = false,
                    Cancelled = true,
                    Component = comp,
                    Path = "",
                    Error = ""
                };
            }
            if (!dialogRes.Ok || string.IsNullOrEmpty(dialogRes.Path))
            {
                return new FolderPickResult
                {
                    Ok = false,
                    Cancelled = false,
                    Component = comp,
                    Path = "",
                    Error = !string.IsNullOrEmpty(dialogRes.Error) ? dialogRes.Error : "未能获取有效文件夹路径"
                };
            }

            string selected = dialogRes.Path;
            string normalized = selected;
            switch (comp)
            {
                case "yingce":
                    normalized = RuntimeLinksStore.NormalizeYingceDir(selected);
                    if (string.IsNullOrEmpty(normalized))
                    {
                        return new FolderPickResult
                        {
                            Ok = false,
                            Cancelled = false,
                            Component = comp,
                            Path = selected,
                            Error = "所选目录未找到有效的影策运行时（需要 runtime\\node\\node.exe 及 canvas-backend.exe 或 web\\dist\\index.html）"
                        };
                    }
                    break;
                case "lx-music":
                    normalized = RuntimeLinksStore.NormalizeLxMusicExe(selected);
                    if (string.IsNullOrEmpty(normalized))
                    {
                        return new FolderPickResult
                        {
                            Ok = false,
                            Cancelled = false,
                            Component = comp,
                            Path = selected,
                            Error = "所选目录未找到 lx-music-desktop.exe"
                        };
                    }
                    break;
                case "libvlc":
                    normalized = RuntimeLinksStore.NormalizeLibVlcDir(selected);
                    if (string.IsNullOrEmpty(normalized))
                    {
                        return new FolderPickResult
                        {
                            Ok = false,
                            Cancelled = false,
                            Component = comp,
                            Path = selected,
                            Error = "所选目录及其 win-x64 子目录中未找到 libvlc.dll"
                        };
                    }
                    break;
                case "ffmpeg":
                    normalized = RuntimeLinksStore.NormalizeFfmpegPath(selected);
                    if (string.IsNullOrEmpty(normalized))
                    {
                        return new FolderPickResult
                        {
                            Ok = false,
                            Cancelled = false,
                            Component = comp,
                            Path = selected,
                            Error = "所选目录及其 bin 子目录中未找到 ffmpeg.exe"
                        };
                    }
                    break;
                case "huahua-edit":
                case "weftcut":
                    normalized = RuntimeLinksStore.NormalizeHuahuaEditDir(selected);
                    if (string.IsNullOrEmpty(normalized)) normalized = Path.GetFullPath(selected);
                    break;
                case "codex-edit":
                    normalized = RuntimeLinksStore.NormalizeCodexEditDir(selected);
                    if (string.IsNullOrEmpty(normalized)) normalized = Path.GetFullPath(selected);
                    break;
                case "tiktok-downloader":
                    normalized = TryNormalizeTiktokExeCandidate(selected);
                    if (string.IsNullOrEmpty(normalized)) normalized = Path.GetFullPath(selected);
                    SaveTiktokDownloaderPath(normalized);
                    break;
                case "tts":
                case "tts1":
                case "tts2":
                    normalized = RuntimeLinksStore.NormalizeTtsDir(selected, comp == "tts" ? "tts1" : comp);
                    if (string.IsNullOrEmpty(normalized)) normalized = Path.GetFullPath(selected);
                    break;
                case "pet-library":
                    normalized = PetSpriteLibraryResolver.NormalizePetLibraryDir(selected);
                    if (string.IsNullOrEmpty(normalized)) normalized = Path.GetFullPath(selected);
                    break;
                case "arcade":
                    normalized = Path.GetFullPath(selected);
                    break;
            }

            RuntimeLinksStore.SaveLink(comp, normalized);
            return new FolderPickResult
            {
                Ok = true,
                Cancelled = false,
                Component = comp,
                Path = normalized,
                Error = ""
            };
        }

        public static Dictionary<string, object> CollectNativeCapabilities(string baseDir, string requestId)
        {
            string yingcePath = RuntimeLinksStore.ResolveYingceDir(baseDir);
            string yingceHostPath = RuntimeLinksStore.ResolveYingceHostScript(baseDir);
            string ext831Path = RuntimeLinksStore.Resolve831ExtensionDir(baseDir);
            string filmExePath = RuntimeLinksStore.ResolveHuahuaFilmExe(baseDir);
            string lxMusicPath = RuntimeLinksStore.ResolveLxMusicExe(baseDir);
            string libvlcPath = RuntimeLinksStore.ResolveLibVlcDir(baseDir);
            string huahuaEditPath = RuntimeLinksStore.ResolveHuahuaEditDir(baseDir);
            string codexScriptPath = CodexEditRuntimeResolver.ResolveEngineScript(baseDir);
            string codexEditPath = !string.IsNullOrEmpty(codexScriptPath)
                ? codexScriptPath
                : RuntimeLinksStore.ResolveCodexEditDir(baseDir);
            string weftCutPath = CodexEditRuntimeResolver.ResolveWeftCutExe(baseDir);
            string tiktokDownloaderPath = ResolveTiktokDownloaderExe(null, baseDir);
            string tts1Path = RuntimeLinksStore.ResolveTtsDir(baseDir, "tts1");
            string tts2Path = RuntimeLinksStore.ResolveTtsDir(baseDir, "tts2");

            var caps = new Dictionary<string, object>();
            caps["type"] = "native_capabilities";
            if (!string.IsNullOrEmpty(requestId)) caps["requestId"] = requestId;
            caps["shellVersion"] = "6.9.16";
            caps["nativeFileDialogsSupported"] = true;
            caps["codexHostSupported"] = true;
            caps["ttsHostSupported"] = true;
            caps["scriptViewerHostSupported"] = true;
            caps["vsrHostSupported"] = true;
            caps["mangaHostSupported"] = true;
            caps["reviewPlayerSupported"] = true;
            caps["nasRemoteSupported"] = true;
            caps["leaveReminderSupported"] = true;
            caps["petSpriteSupported"] = true;
            caps["arcadeHostSupported"] = true;
            caps["selfUpdaterSupported"] = true;
            caps["tiktokDownloaderSupported"] = true;
            caps["windowPresetsSupported"] = true;
            caps["currentInstallDir"] = SelfUpdaterHost.ResolveInstallDirectory();
            caps["yingceDetected"] = !string.IsNullOrEmpty(yingcePath) && !string.IsNullOrEmpty(yingceHostPath);
            caps["yingcePath"] = yingcePath;
            caps["yingceHostDetected"] = !string.IsNullOrEmpty(yingceHostPath);
            caps["ext831Detected"] = !string.IsNullOrEmpty(ext831Path);
            caps["ext831Path"] = ext831Path;
            caps["filmExeDetected"] = !string.IsNullOrEmpty(filmExePath) || FilmBundle.IsAvailable;
            caps["filmExePath"] = filmExePath;
            caps["lxMusicDetected"] = !string.IsNullOrEmpty(lxMusicPath);
            caps["lxMusicPath"] = lxMusicPath;
            caps["libvlcDetected"] = !string.IsNullOrEmpty(libvlcPath);
            caps["libvlcPath"] = libvlcPath;
            caps["huahuaEditDetected"] = !string.IsNullOrEmpty(huahuaEditPath);
            caps["huahuaEditPath"] = huahuaEditPath;
            caps["codexEditDetected"] = !string.IsNullOrEmpty(codexEditPath);
            caps["codexEditPath"] = codexEditPath;
            caps["weftCutDetected"] = !string.IsNullOrEmpty(weftCutPath);
            caps["weftCutPath"] = weftCutPath;
            caps["tiktokDownloaderDetected"] = !string.IsNullOrEmpty(tiktokDownloaderPath);
            caps["tiktokDownloaderPath"] = tiktokDownloaderPath;
            caps["tts1Detected"] = !string.IsNullOrEmpty(tts1Path);
            caps["tts1Path"] = tts1Path;
            caps["tts2Detected"] = !string.IsNullOrEmpty(tts2Path);
            caps["tts2Path"] = tts2Path;
            caps["runtimeLinksPath"] = RuntimeLinksStore.GetRuntimeLinksPath();
            return caps;
        }
    }
}
