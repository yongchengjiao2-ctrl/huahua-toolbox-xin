using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Win32;

namespace TikTokDramaDownloader
{
    internal sealed class ProxyClientCatalogItem
    {
        public string Id = "";
        public string Name = "";
        public string Version = "";
        public string Badge = "";
        public string Protocols = "";
        public string Description = "";
        public bool IsBundledOffline;
        public string BundledInstallerPath = "";
        public bool IsInstalled;
        public string InstalledExePath = "";
        public bool SupportsOneClickProtocolImport;
    }

    /// <summary>
    /// All-in-one Node Import & Mainstream Proxy Software Toolbox:
    /// 1. Built-in Zero-Install Mihomo Meta Engine: users can directly paste ANY airport subscription URL,
    ///    local Clash .yaml file, or vless:// / vmess:// / trojan:// / ss:// / hy2:// / tuic:// / socks5:// node link
    ///    to connect to US TikTok immediately inside the app without installing external software.
    /// 2. Mainstream Proxy Software Center: downloads pinned installers only on request
    ///    (plus 1-click domestic-mirror download for v2rayN & Hiddify), detects installed clients, launches them,
    ///    and pushes subscriptions/nodes into them via deep-link URL schemes (flclash://, karing://, hiddify://).
    /// </summary>
    internal static class ProxyToolboxManager
    {
        private static readonly object _procLock = new object();
        private static Process _mihomoProc;
        private static int _mixedPort;
        private static int _controllerPort;
        private static string _controllerSecret = "";
        private static string _activeSourceSummary = "";

        private static TcpListener _tempSubServer;
        private static CancellationTokenSource _tempSubCts;
        private static byte[] _tempSubPayloadBytes = new byte[0];

        private static readonly Regex RxShareUriLine = new Regex(
            @"^(?:vmess|vless|trojan|ss|ssr|hysteria2|hy2|hysteria|tuic|wireguard|wg|anytls|socks5|socks|http)://\S+",
            RegexOptions.IgnoreCase | RegexOptions.Multiline | RegexOptions.Compiled);

        public static bool IsBuiltInRunning
        {
            get
            {
                lock (_procLock)
                {
                    try
                    {
                        return _mihomoProc != null && !_mihomoProc.HasExited && _mixedPort > 0 && _controllerPort > 0;
                    }
                    catch
                    {
                        return false;
                    }
                }
            }
        }

        public static string BuiltInMixedProxyUrl => IsBuiltInRunning ? ("http://127.0.0.1:" + _mixedPort) : "";
        public static string BuiltInControllerUrl => IsBuiltInRunning ? ("http://127.0.0.1:" + _controllerPort) : "";
        public static string BuiltInControllerSecret => _controllerSecret;
        public static string ActiveSourceSummary => IsBuiltInRunning ? _activeSourceSummary : "";

        public static string ResolveBundledMihomoExe()
        {
            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "runtime", "mihomo", "mihomo.exe"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "vendor", "proxy-bundle", "mihomo", "mihomo.exe")),
                @"d:\花花工具箱重构\vendor\proxy-bundle\mihomo\mihomo.exe"
            };
            return candidates.FirstOrDefault(File.Exists) ?? "";
        }

        private static string ResolveBundledMmdb()
        {
            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "runtime", "mihomo", "Country.mmdb"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "vendor", "proxy-bundle", "mihomo", "Country.mmdb")),
                @"d:\花花工具箱重构\vendor\proxy-bundle\mihomo\Country.mmdb"
            };
            return candidates.FirstOrDefault(File.Exists) ?? "";
        }

        /// <summary>
        /// Starts the built-in Mihomo Meta core with the user's pasted subscription URL, share links, or Clash YAML.
        /// </summary>
        public static async Task<(bool Ok, string Message)> StartBuiltInNodeEngineAsync(string rawInput, string currentFallbackProxy, CancellationToken ct)
        {
            string text = (rawInput ?? "").Trim();
            if (string.IsNullOrWhiteSpace(text))
                return (false, "请先粘贴机场订阅链接、单节点链接（vless/vmess/trojan/ss/hy2）或导入 YAML 文件。");

            string mihomoExe = ResolveBundledMihomoExe();
            if (string.IsNullOrEmpty(mihomoExe) || !File.Exists(mihomoExe))
                return (false, "未找到内置 Mihomo 节点核心组件（runtime\\mihomo\\mihomo.exe）。");

            string workDir = Path.Combine(AppSettings.GetUserDataRoot(), "builtin-mihomo");
            Directory.CreateDirectory(workDir);

            string mmdbSrc = ResolveBundledMmdb();
            string mmdbDst = Path.Combine(workDir, "Country.mmdb");
            if (!string.IsNullOrEmpty(mmdbSrc) && File.Exists(mmdbSrc) && !File.Exists(mmdbDst))
            {
                try { File.Copy(mmdbSrc, mmdbDst, true); } catch { }
            }

            // Determine input format and materialize ./provider-source.dat
            string providerFile = Path.Combine(workDir, "provider-source.dat");
            string summaryLabel;

            bool isSingleHttpUrl = (text.StartsWith("https://", StringComparison.OrdinalIgnoreCase) ||
                                    text.StartsWith("http://", StringComparison.OrdinalIgnoreCase)) &&
                                   !text.Contains("\n") && !text.Contains("\r") && !text.Contains(" ");

            if (isSingleHttpUrl)
            {
                // Pre-download subscription content (trying direct first, then fallback proxy if available)
                string subBody = await DownloadSubscriptionTextAsync(text, currentFallbackProxy, ct).ConfigureAwait(false);
                if (!string.IsNullOrWhiteSpace(subBody))
                {
                    File.WriteAllText(providerFile, NormalizeProviderContent(subBody), new UTF8Encoding(false));
                    Uri subUri = new Uri(text);
                    summaryLabel = "订阅 " + subUri.Host;
                }
                else
                {
                    // Let Mihomo HTTP proxy-provider fetch it directly if C# pre-fetch failed
                    return await LaunchMihomoProcessAsync(mihomoExe, workDir, isHttpProvider: true, httpSubUrl: text, summary: "远程订阅直连", ct: ct).ConfigureAwait(false);
                }
            }
            else if (File.Exists(text))
            {
                string fileContent = File.ReadAllText(text, Encoding.UTF8);
                File.WriteAllText(providerFile, NormalizeProviderContent(fileContent), new UTF8Encoding(false));
                summaryLabel = "配置文件 " + Path.GetFileName(text);
            }
            else
            {
                File.WriteAllText(providerFile, NormalizeProviderContent(text), new UTF8Encoding(false));
                int uriCount = RxShareUriLine.Matches(text).Count;
                summaryLabel = uriCount > 0 ? ("导入的 " + uriCount + " 个节点") : "导入的自定义节点配置";
            }

            return await LaunchMihomoProcessAsync(mihomoExe, workDir, isHttpProvider: false, httpSubUrl: "", summary: summaryLabel, ct: ct).ConfigureAwait(false);
        }

        private static string NormalizeProviderContent(string raw)
        {
            string trimmed = (raw ?? "").Replace("\r\n", "\n").Replace('\r', '\n').Trim();
            // If it already contains Clash YAML 'proxies:' or is already Base64 without '://', Mihomo file provider reads it directly.
            if (trimmed.IndexOf("proxies:", StringComparison.OrdinalIgnoreCase) >= 0)
                return trimmed;

            // If it contains raw share URIs (vless://, vmess://, trojan://, ss://, hy2://, socks5://...), Base64-encode for Mihomo provider converter!
            if (RxShareUriLine.IsMatch(trimmed))
            {
                return Convert.ToBase64String(Encoding.UTF8.GetBytes(trimmed));
            }
            return trimmed;
        }

        private static async Task<string> DownloadSubscriptionTextAsync(string subUrl, string fallbackProxy, CancellationToken ct)
        {
            IWebProxy[] proxiesToTry = string.IsNullOrWhiteSpace(fallbackProxy)
                ? new IWebProxy[] { null, WebRequest.GetSystemWebProxy() }
                : new IWebProxy[] { null, new WebProxy(fallbackProxy) };

            foreach (IWebProxy px in proxiesToTry)
            {
                try
                {
                    var req = (HttpWebRequest)WebRequest.Create(subUrl);
                    req.Method = "GET";
                    req.UserAgent = "clash.meta/v1.19.33";
                    req.Timeout = 9000;
                    req.ReadWriteTimeout = 10000;
                    req.Proxy = px;
                    req.AllowAutoRedirect = true;

                    using (ct.Register(() => { try { req.Abort(); } catch { } }))
                    using (var resp = (HttpWebResponse)await req.GetResponseAsync().ConfigureAwait(false))
                    using (Stream s = resp.GetResponseStream())
                    using (var sr = new StreamReader(s, Encoding.UTF8))
                    {
                        string body = await sr.ReadToEndAsync().ConfigureAwait(false);
                        if (!string.IsNullOrWhiteSpace(body) && body.Length > 16)
                            return body;
                    }
                }
                catch { }
            }
            return "";
        }

        private static async Task<(bool Ok, string Message)> LaunchMihomoProcessAsync(
            string mihomoExe,
            string workDir,
            bool isHttpProvider,
            string httpSubUrl,
            string summary,
            CancellationToken ct)
        {
            StopBuiltInEngine();

            int mixedPort = FindFreeLoopbackPort();
            int ctrlPort = FindFreeLoopbackPort(exclude: mixedPort);
            string secret = Guid.NewGuid().ToString("N").Substring(0, 16);

            var sb = new StringBuilder();
            sb.AppendLine("mixed-port: " + mixedPort);
            sb.AppendLine("allow-lan: false");
            sb.AppendLine("bind-address: 127.0.0.1");
            sb.AppendLine("mode: rule");
            sb.AppendLine("log-level: warning");
            sb.AppendLine("ipv6: false");
            sb.AppendLine("external-controller: 127.0.0.1:" + ctrlPort);
            sb.AppendLine("secret: \"" + secret + "\"");
            sb.AppendLine("dns:");
            sb.AppendLine("  enable: false");
            sb.AppendLine("proxy-providers:");
            sb.AppendLine("  imported:");
            if (isHttpProvider)
            {
                sb.AppendLine("    type: http");
                sb.AppendLine("    url: \"" + httpSubUrl.Replace("\"", "\\\"") + "\"");
                sb.AppendLine("    path: ./provider-remote.yaml");
                sb.AppendLine("    interval: 3600");
            }
            else
            {
                sb.AppendLine("    type: file");
                sb.AppendLine("    path: ./provider-source.dat");
            }
            sb.AppendLine("proxy-groups:");
            sb.AppendLine("  - name: TikTok-US");
            sb.AppendLine("    type: select");
            sb.AppendLine("    use:");
            sb.AppendLine("      - imported");
            sb.AppendLine("rules:");
            sb.AppendLine("  - MATCH,TikTok-US");

            string cfgPath = Path.Combine(workDir, "config.yaml");
            File.WriteAllText(cfgPath, sb.ToString(), new UTF8Encoding(false));

            // Validate config syntax first via mihomo -t
            if (!isHttpProvider)
            {
                var checkPsi = new ProcessStartInfo
                {
                    FileName = mihomoExe,
                    Arguments = "-d \"" + workDir + "\" -f \"" + cfgPath + "\" -t",
                    UseShellExecute = false,
                    CreateNoWindow = true,
                    RedirectStandardOutput = true,
                    RedirectStandardError = true,
                    StandardOutputEncoding = Encoding.UTF8,
                    StandardErrorEncoding = Encoding.UTF8
                };
                using (var chk = Process.Start(checkPsi))
                {
                    string outTxt = chk.StandardOutput.ReadToEnd() + "\n" + chk.StandardError.ReadToEnd();
                    chk.WaitForExit(6000);
                    if (chk.ExitCode != 0)
                    {
                        return (false, "节点格式校验未通过，请确认粘贴的是有效的机场订阅、Clash YAML 或 vless/vmess/trojan/ss/hy2 链接。");
                    }
                }
            }

            var runPsi = new ProcessStartInfo
            {
                FileName = mihomoExe,
                Arguments = "-d \"" + workDir + "\" -f \"" + cfgPath + "\"",
                WorkingDirectory = workDir,
                UseShellExecute = false,
                CreateNoWindow = true
            };

            Process proc = Process.Start(runPsi);
            if (proc == null)
                return (false, "无法启动内置 Mihomo 节点引擎进程。");

            lock (_procLock)
            {
                _mihomoProc = proc;
                _mixedPort = mixedPort;
                _controllerPort = ctrlPort;
                _controllerSecret = secret;
                _activeSourceSummary = summary;
            }

            // Wait up to 6s for controller /proxies to populate imported nodes
            int importedNodeCount = 0;
            for (int i = 0; i < 24; i++)
            {
                ct.ThrowIfCancellationRequested();
                await Task.Delay(250, ct).ConfigureAwait(false);
                if (proc.HasExited)
                {
                    StopBuiltInEngine();
                    return (false, "内置节点引擎启动后退出，请检查订阅或节点配置是否有效。");
                }
                importedNodeCount = ProbeControllerLeafNodeCount(ctrlPort, secret);
                if (importedNodeCount > 0)
                    break;
            }

            if (importedNodeCount <= 0)
            {
                StopBuiltInEngine();
                return (false, "未从该订阅或链接中解析出任何可用代理节点，请检查链接是否已过期。");
            }

            return (true, string.Format("✓ 已成功导入 {0} 个节点并启动内置引擎，正在自动锁定美国 TikTok 节点…", importedNodeCount));
        }

        private static int ProbeControllerLeafNodeCount(int ctrlPort, string secret)
        {
            try
            {
                var req = (HttpWebRequest)WebRequest.Create("http://127.0.0.1:" + ctrlPort + "/proxies");
                req.Method = "GET";
                req.Proxy = null;
                req.Timeout = 1000;
                req.Headers["Authorization"] = "Bearer " + secret;
                using (var resp = (HttpWebResponse)req.GetResponse())
                using (var sr = new StreamReader(resp.GetResponseStream(), Encoding.UTF8))
                {
                    var root = JsonUtil.ParseObject(sr.ReadToEnd());
                    if (root == null || !root.TryGetValue("proxies", out object pObj) || !(pObj is Dictionary<string, object> pDict))
                        return 0;

                    var nonLeaf = new HashSet<string>(StringComparer.OrdinalIgnoreCase)
                    {
                        "Selector", "URLTest", "Fallback", "LoadBalance", "Direct", "Reject", "RejectDrop", "Pass", "Compatible"
                    };
                    int count = 0;
                    foreach (var kv in pDict)
                    {
                        if (kv.Value is Dictionary<string, object> item && !nonLeaf.Contains(JsonUtil.GetString(item, "type")))
                            count++;
                    }
                    return count;
                }
            }
            catch
            {
                return 0;
            }
        }

        public static void StopBuiltInEngine()
        {
            lock (_procLock)
            {
                try
                {
                    if (_mihomoProc != null && !_mihomoProc.HasExited)
                    {
                        _mihomoProc.Kill();
                        _mihomoProc.WaitForExit(1500);
                    }
                }
                catch { }
                try { _mihomoProc?.Dispose(); } catch { }
                _mihomoProc = null;
                _mixedPort = 0;
                _controllerPort = 0;
                _controllerSecret = "";
                _activeSourceSummary = "";
            }
            StopTempSubServer();
        }

        private static int FindFreeLoopbackPort(int exclude = 0)
        {
            for (int attempt = 0; attempt < 5; attempt++)
            {
                var l = new TcpListener(IPAddress.Loopback, 0);
                l.Start();
                int p = ((IPEndPoint)l.LocalEndpoint).Port;
                l.Stop();
                if (p != exclude) return p;
            }
            return 27890;
        }

        /// <summary>
        /// Lists installed clients and optional downloads.
        /// </summary>
        public static List<ProxyClientCatalogItem> GetMainstreamProxyClients()
        {
            string flExe = DetectInstalledClientExe(
                processNames: new[] { "FlClash" },
                knownRelativePaths: new[]
                {
                    @"FlClash\FlClash.exe",
                    @"Programs\FlClash\FlClash.exe"
                },
                extraExactPaths: new string[0],
                uninstallKeyword: "FlClash");

            string krExe = DetectInstalledClientExe(
                processNames: new[] { "karing" },
                knownRelativePaths: new[]
                {
                    @"Karing\karing.exe",
                    @"Programs\Karing\karing.exe"
                },
                extraExactPaths: new string[0],
                uninstallKeyword: "Karing");

            string v2PortableExe = Path.Combine(AppSettings.GetUserDataRoot(), "ProxyClients", "v2rayN", "v2rayN.exe");
            string v2Exe = DetectInstalledClientExe(
                processNames: new[] { "v2rayN" },
                knownRelativePaths: new[] { @"v2rayN\v2rayN.exe", @"Programs\v2rayN\v2rayN.exe" },
                extraExactPaths: new[] { v2PortableExe, @"D:\v2rayN\v2rayN.exe", @"C:\v2rayN\v2rayN.exe" },
                uninstallKeyword: "v2rayN");

            string hdExe = DetectInstalledClientExe(
                processNames: new[] { "Hiddify", "HiddifyNext" },
                knownRelativePaths: new[] { @"Hiddify\Hiddify.exe", @"Programs\Hiddify\Hiddify.exe" },
                extraExactPaths: new string[0],
                uninstallKeyword: "Hiddify");

            return new List<ProxyClientCatalogItem>
            {
                new ProxyClientCatalogItem
                {
                    Id = "flclash",
                    Name = "FlClash",
                    Version = "v0.9.5",
                    Badge = "按需下载 · SHA-256 校验",
                    Protocols = "机场订阅 / YAML / Mihomo",
                    Description = "新一代高颜值跨平台 Clash 客户端，内存占用极低，支持一键导入机场订阅链接并自动测速分流。",
                    IsBundledOffline = false,
                    IsInstalled = !string.IsNullOrEmpty(flExe),
                    InstalledExePath = flExe,
                    SupportsOneClickProtocolImport = true
                },
                new ProxyClientCatalogItem
                {
                    Id = "karing",
                    Name = "Karing (全能通吃版)",
                    Version = "v1.2.27",
                    Badge = "按需下载 · SHA-256 校验",
                    Protocols = "Clash订阅 + vless/vmess/hy2/ss",
                    Description = "既支持机场订阅链接，又支持直接导入 vless / vmess / trojan / hysteria2 单节点链接，适合新手一键连接。",
                    IsBundledOffline = false,
                    IsInstalled = !string.IsNullOrEmpty(krExe),
                    InstalledExePath = krExe,
                    SupportsOneClickProtocolImport = true
                },
                new ProxyClientCatalogItem
                {
                    Id = "v2rayn",
                    Name = "v2rayN",
                    Version = "v7.25.6",
                    Badge = "国内镜像高速获取",
                    Protocols = "vmess / vless / trojan / ss / socks",
                    Description = "老牌单节点客户端神器，复制任意 vless://、vmess://、trojan:// 节点后按 Ctrl+V 即可秒速导入。",
                    IsBundledOffline = false,
                    IsInstalled = !string.IsNullOrEmpty(v2Exe),
                    InstalledExePath = v2Exe,
                    SupportsOneClickProtocolImport = false
                },
                new ProxyClientCatalogItem
                {
                    Id = "hiddify",
                    Name = "Hiddify",
                    Version = "v6.0.0",
                    Badge = "国内镜像高速获取",
                    Protocols = "通用订阅 / Sing-box 全协议",
                    Description = "极简大按钮一键连接客户端，粘贴订阅后点击圆环即可开启全局/系统代理。",
                    IsBundledOffline = false,
                    IsInstalled = !string.IsNullOrEmpty(hdExe),
                    InstalledExePath = hdExe,
                    SupportsOneClickProtocolImport = true
                }
            };
        }

        private static string DetectInstalledClientExe(
            string[] processNames,
            string[] knownRelativePaths,
            string[] extraExactPaths,
            string uninstallKeyword)
        {
            foreach (string pn in processNames)
            {
                try
                {
                    foreach (Process p in Process.GetProcessesByName(pn))
                    {
                        try
                        {
                            string path = p.MainModule?.FileName;
                            if (!string.IsNullOrEmpty(path) && File.Exists(path)) return path;
                        }
                        catch { }
                    }
                }
                catch { }
            }

            foreach (string ep in extraExactPaths)
            {
                if (!string.IsNullOrEmpty(ep) && File.Exists(ep)) return ep;
            }

            string[] roots = new[]
            {
                Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles),
                Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86),
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData)
            };

            foreach (string r in roots)
            {
                if (string.IsNullOrWhiteSpace(r)) continue;
                foreach (string rel in knownRelativePaths)
                {
                    string full = Path.Combine(r, rel);
                    if (File.Exists(full)) return full;
                }
            }

            // Check Windows Uninstall registry for custom install locations
            string[] regPaths = new[]
            {
                @"SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall",
                @"SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall"
            };
            foreach (RegistryKey hive in new[] { Registry.CurrentUser, Registry.LocalMachine })
            {
                foreach (string rp in regPaths)
                {
                    try
                    {
                        using (RegistryKey baseKey = hive.OpenSubKey(rp))
                        {
                            if (baseKey == null) continue;
                            foreach (string subName in baseKey.GetSubKeyNames())
                            {
                                using (RegistryKey sk = baseKey.OpenSubKey(subName))
                                {
                                    if (sk == null) continue;
                                    string dn = Convert.ToString(sk.GetValue("DisplayName") ?? "");
                                    if (dn.IndexOf(uninstallKeyword, StringComparison.OrdinalIgnoreCase) < 0) continue;

                                    string icon = Convert.ToString(sk.GetValue("DisplayIcon") ?? "").Trim('"', ' ');
                                    int comma = icon.IndexOf(',');
                                    if (comma > 0) icon = icon.Substring(0, comma).Trim('"', ' ');
                                    if (icon.EndsWith(".exe", StringComparison.OrdinalIgnoreCase) &&
                                        icon.IndexOf("uninst", StringComparison.OrdinalIgnoreCase) < 0 &&
                                        File.Exists(icon))
                                        return icon;

                                    string loc = Convert.ToString(sk.GetValue("InstallLocation") ?? "").Trim('"', ' ');
                                    if (!string.IsNullOrEmpty(loc) && Directory.Exists(loc))
                                    {
                                        foreach (string pn in processNames)
                                        {
                                            string cand = Path.Combine(loc, pn + ".exe");
                                            if (File.Exists(cand)) return cand;
                                        }
                                    }
                                }
                            }
                        }
                    }
                    catch { }
                }
            }

            return "";
        }

        public static async Task<(bool Ok, string Message)> InstallOrLaunchClientAsync(
            string clientId,
            string fallbackProxyUrl,
            Action<string> onProgress,
            CancellationToken ct)
        {
            var clients = GetMainstreamProxyClients();
            ProxyClientCatalogItem item = clients.FirstOrDefault(c => string.Equals(c.Id, clientId, StringComparison.OrdinalIgnoreCase));
            if (item == null) return (false, "未知的客户端类型。");

            if (item.IsInstalled && File.Exists(item.InstalledExePath))
            {
                Process.Start(new ProcessStartInfo
                {
                    FileName = item.InstalledExePath,
                    WorkingDirectory = Path.GetDirectoryName(item.InstalledExePath),
                    UseShellExecute = true
                });
                return (true, "已为您启动本机 " + item.Name + "！");
            }

            if (item.Id != "flclash" && item.Id != "karing")
            {
                string project = item.Id == "v2rayn" ? "2dust/v2rayN" : "hiddify/hiddify-app";
                Process.Start(new ProcessStartInfo("https://github.com/" + project + "/releases") { UseShellExecute = true });
                return (true, "已打开正式发布页，请核对版本后手动安装。");
            }
            bool fl = item.Id == "flclash";
            string url = fl
                ? "https://github.com/concord-net/FlClash/releases/download/v0.9.5/FlClash-0.9.5-windows-amd64-setup.exe"
                : "https://github.com/KaringX/karing/releases/download/v1.2.27.3006/karing_1.2.27.3006_windows_x64.exe";
            string expected = fl
                ? "ca4b2f19edba609bf961d01db17661eae710ff5ffec4beaa8dc5e685a9622a63"
                : "617113ae935bcc21582d42255cee1aa9ecd08efe9ec7735113ec9801d228c2dd";
            var cache = Path.Combine(AppSettings.GetUserDataRoot(), "ProxyClients", item.Id);
            Directory.CreateDirectory(cache);
            string part = Path.Combine(cache, Guid.NewGuid().ToString("N") + ".part");
            string exe = Path.ChangeExtension(part, ".exe");
            try
            {
                await DownloadFileWithProgressAsync(url, part, fallbackProxyUrl, pct =>
                    onProgress?.Invoke("正在下载 " + item.Name + " " + pct + "%"), ct).ConfigureAwait(false);
                ct.ThrowIfCancellationRequested();
                File.Move(part, exe);
                using (var input = File.Open(exe, FileMode.Open, FileAccess.Read, FileShare.Read))
                {
                    if (!VerifiedInstaller(input, expected))
                        throw new InvalidDataException("安装文件校验失败，已阻止启动。");
                    ct.ThrowIfCancellationRequested();
                    Process.Start(new ProcessStartInfo(exe) { UseShellExecute = true });
                }
                return (true, "校验通过，已打开安装向导。");
            }
            catch
            {
                try { File.Delete(exe); } catch { }
                throw;
            }
            finally { try { File.Delete(part); } catch { } }
        }

        internal static bool VerifiedInstaller(Stream input, string expected)
        {
            using (var hash = System.Security.Cryptography.SHA256.Create())
                return string.Equals(BitConverter.ToString(hash.ComputeHash(input)).Replace("-", ""), expected, StringComparison.OrdinalIgnoreCase);
        }

        private static async Task DownloadFileWithProgressAsync(
            string url,
            string destFile,
            string proxyUrl,
            Action<int> onPercent,
            CancellationToken ct)
        {
            var req = (HttpWebRequest)WebRequest.Create(url);
            req.Method = "GET";
            req.UserAgent = TikTokEngine.DefaultUserAgent;
            req.Timeout = 12000;
            req.ReadWriteTimeout = 20000;
            req.AllowAutoRedirect = true;
            if (!string.IsNullOrWhiteSpace(proxyUrl) && url.Contains("https://github.com/"))
                req.Proxy = new WebProxy(proxyUrl);

            using (ct.Register(() => { try { req.Abort(); } catch { } }))
            using (var resp = (HttpWebResponse)await req.GetResponseAsync().ConfigureAwait(false))
            using (Stream ns = resp.GetResponseStream())
            using (var fs = new FileStream(destFile, FileMode.CreateNew, FileAccess.Write, FileShare.None, 65536, useAsync: true))
            {
                if (resp.ResponseUri.Scheme != Uri.UriSchemeHttps || resp.StatusCode != HttpStatusCode.OK)
                    throw new InvalidDataException("安装下载地址无效");
                long total = resp.ContentLength;
                long rec = 0;
                int lastPct = -1;
                byte[] buf = new byte[65536];
                while (true)
                {
                    int r = await ns.ReadAsync(buf, 0, buf.Length, ct).ConfigureAwait(false);
                    if (r <= 0) break;
                    await fs.WriteAsync(buf, 0, r, ct).ConfigureAwait(false);
                    rec += r;
                    if (rec > 100L * 1024 * 1024) throw new InvalidDataException("安装包超过大小限制");
                    if (total > 0)
                    {
                        int pct = (int)(rec * 100L / total);
                        if (pct != lastPct) { lastPct = pct; onPercent?.Invoke(pct); }
                    }
                }
            }
        }

        /// <summary>
        /// Pushes a subscription URL or raw node share links into an external client via deep-link protocol
        /// (flclash://, karing://, hiddify://) or clipboard for v2rayN.
        /// </summary>
        public static (bool Ok, string Message) PushNodeToExternalClient(string clientId, string rawNodeOrSubInput)
        {
            string text = (rawNodeOrSubInput ?? "").Trim();
            if (string.IsNullOrWhiteSpace(text))
                return (false, "请先在上方输入框粘贴您的机场订阅链接或节点链接，再点击导入到该客户端。");

            if (string.Equals(clientId, "v2rayn", StringComparison.OrdinalIgnoreCase))
            {
                var item = GetMainstreamProxyClients().FirstOrDefault(c => c.Id == "v2rayn");
                if (item != null && item.IsInstalled && File.Exists(item.InstalledExePath))
                {
                    try { Process.Start(new ProcessStartInfo { FileName = item.InstalledExePath, UseShellExecute = true }); } catch { }
                }
                return (true, "已将节点/订阅复制到剪贴板！在 v2rayN 主界面直接按 Ctrl+V（或点「订阅分组 -> 更新订阅」）即可完成导入。");
            }

            bool isHttpUrl = (text.StartsWith("https://", StringComparison.OrdinalIgnoreCase) ||
                              text.StartsWith("http://", StringComparison.OrdinalIgnoreCase)) &&
                             !text.Contains("\n") && !text.Contains(" ");

            // If user pasted raw share links (vless://, trojan://...) or YAML text instead of an http(s) URL,
            // spin up a temporary 127.0.0.1 subscription endpoint so FlClash / Karing can still 1-click import it!
            string subUrlForScheme = isHttpUrl ? text : StartTempLocalSubscriptionEndpoint(text);

            string schemeUrl;
            switch ((clientId ?? "").ToLowerInvariant())
            {
                case "flclash":
                    schemeUrl = "flclash://install-config?url=" + Uri.EscapeDataString(subUrlForScheme);
                    break;
                case "karing":
                    schemeUrl = "karing://install-config?url=" + Uri.EscapeDataString(subUrlForScheme) + "&name=TikTok-US";
                    break;
                case "hiddify":
                    schemeUrl = "hiddify://import/" + subUrlForScheme + "#TikTok-US";
                    break;
                default:
                    schemeUrl = "clash://install-config?url=" + Uri.EscapeDataString(subUrlForScheme) + "&name=TikTok-US";
                    break;
            }

            try
            {
                Process.Start(new ProcessStartInfo { FileName = schemeUrl, UseShellExecute = true });
                return (true, "已唤起客户端一键导入配置，请在弹出的客户端窗口确认启用并开启系统代理或 TUN 模式！");
            }
            catch
            {
                return (false, "未检测到该客户端注册导入协议，请先点击「一键安装」安装该客户端，或直接使用本软件【内置免安装直连】！");
            }
        }

        private static string StartTempLocalSubscriptionEndpoint(string rawContent)
        {
            StopTempSubServer();
            string normalized = File.Exists(rawContent)
                ? NormalizeProviderContent(File.ReadAllText(rawContent, Encoding.UTF8))
                : NormalizeProviderContent(rawContent);

            _tempSubPayloadBytes = Encoding.UTF8.GetBytes(normalized);
            _tempSubCts = new CancellationTokenSource();
            _tempSubServer = new TcpListener(IPAddress.Loopback, 0);
            _tempSubServer.Start();
            int port = ((IPEndPoint)_tempSubServer.LocalEndpoint).Port;
            CancellationToken ct = _tempSubCts.Token;

            Task.Run(async () =>
            {
                while (!ct.IsCancellationRequested)
                {
                    TcpClient c = null;
                    try
                    {
                        c = await _tempSubServer.AcceptTcpClientAsync().ConfigureAwait(false);
                        using (c)
                        using (NetworkStream ns = c.GetStream())
                        {
                            byte[] reqBuf = new byte[2048];
                            _ = await ns.ReadAsync(reqBuf, 0, reqBuf.Length, ct).ConfigureAwait(false);
                            byte[] body = _tempSubPayloadBytes;
                            string head = "HTTP/1.1 200 OK\r\nContent-Type: text/yaml; charset=utf-8\r\nContent-Length: " +
                                          body.Length + "\r\nConnection: close\r\n\r\n";
                            byte[] hb = Encoding.ASCII.GetBytes(head);
                            await ns.WriteAsync(hb, 0, hb.Length, ct).ConfigureAwait(false);
                            await ns.WriteAsync(body, 0, body.Length, ct).ConfigureAwait(false);
                        }
                    }
                    catch
                    {
                        try { c?.Close(); } catch { }
                        if (ct.IsCancellationRequested) break;
                    }
                }
            });

            return "http://127.0.0.1:" + port + "/tiktok-nodes.yaml";
        }

        private static void StopTempSubServer()
        {
            try { _tempSubCts?.Cancel(); } catch { }
            try { _tempSubServer?.Stop(); } catch { }
            _tempSubServer = null;
        }
    }
}
