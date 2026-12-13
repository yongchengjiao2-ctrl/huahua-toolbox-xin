using System;
using System.Collections.Generic;
using System.IO;
using System.IO.Pipes;
using System.Linq;
using System.Net;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    internal sealed class UsRegionStatus
    {
        public bool IsUs;
        public string CountryCode = "";
        public string ExitIp = "";
        public string Colo = "";
        public string ActiveUsNodeName = "";
        public List<string> AvailableUsNodes = new List<string>();
        public string ProxyUrl = "";
        public string SummaryLabel = "";
        public string ErrorMessage = "";
        public bool AutoSwitchedClash;
    }

    /// <summary>
    /// Enforces US-only TikTok routing ("只能走美国 TikTok 节点"):
    /// 1. Discovers local Clash Verge / Mihomo / Clash / FlClash controllers (Windows Named Pipes & HTTP REST APIs),
    ///    enumerates all US nodes, benchmarks real latency to TikTok, and switches routing (including nested sub-groups
    ///    or Global mode fallback if rule mode has hardcoded non-US overrides) to a live US node automatically.
    /// 2. Supports restoring the user's previous node and Clash mode cleanly on app exit.
    /// 3. Hard-verifies actual exit IP country == "US" via Cloudflare / TikTok trace + ipinfo fallback,
    ///    blocking non-US exit IPs from opening TikTok Login or ShortDrama pages.
    /// </summary>
    internal static class UsTikTokNodeManager
    {
        private static readonly Regex RxUsNodeName = new Regex(
            @"美国|🇺🇲|🇺🇸|美西|美东|(?i)(?:\bUS\b|\bUSA\b|United\s*States|America|Los\s*Angeles|San\s*Jose|Seattle|Silicon|New\s*York|Dallas|Chicago|Miami|Oregon|Virginia)|洛杉矶|圣何塞|西雅图|硅谷|纽约|达拉斯|芝加哥|迈阿密",
            RegexOptions.Compiled);

        private static readonly Regex RxExcludeNodeName = new Regex(
            @"(?i)(?:剩余流量|到期|官网|套餐|重置|群组|Telegram|故障转移)",
            RegexOptions.Compiled);

        private sealed class ClashControllerEndpoint
        {
            public bool IsNamedPipe;
            public string PipeName = "";
            public string HttpBaseUrl = "";
            public string Secret = "";
        }

        private sealed class SavedSelectorSnapshot
        {
            public ClashControllerEndpoint Endpoint;
            public string GroupName = "";
            public string PreviousNode = "";
        }

        private sealed class SavedModeSnapshot
        {
            public ClashControllerEndpoint Endpoint;
            public string PreviousMode = "";
        }

        private static readonly List<SavedSelectorSnapshot> _snapshotsToRestore = new List<SavedSelectorSnapshot>();
        private static SavedModeSnapshot _savedModeToRestore;
        private static readonly object _restoreLock = new object();
        private static UsRegionStatus _lastVerifiedStatus;

        public static UsRegionStatus LastVerifiedStatus => _lastVerifiedStatus;

        public static bool HasPendingRestore
        {
            get
            {
                lock (_restoreLock)
                {
                    return _snapshotsToRestore.Count > 0 || _savedModeToRestore != null;
                }
            }
        }

        /// <summary>
        /// Ensures the active proxy routes strictly through a US (loc == US) exit node.
        /// If current exit IP is non-US (e.g. JP/HK/SG/CN), automatically switches local Clash/Mihomo to the fastest US node!
        /// </summary>
        public static async Task<UsRegionStatus> EnsureUsTikTokNodeAsync(
            string effectiveLocalOrCustomProxyUrl,
            string rawManualProxySetting,
            string preferredUsNodeName,
            CancellationToken ct)
        {
            string probeProxy = !string.IsNullOrWhiteSpace(effectiveLocalOrCustomProxyUrl)
                ? effectiveLocalOrCustomProxyUrl
                : ProxyDetector.DetectEffectiveProxy(rawManualProxySetting, forceRefresh: true).ProxyUrl;

            // If user entered a dedicated authenticated external US proxy (not localhost Clash), probe it directly without touching Clash!
            bool isDedicatedExternalProxy = LocalUsProxyRelay.TryParseAuthenticatedProxy(rawManualProxySetting, out string extHost, out _, out _, out _) &&
                                            !extHost.Equals("127.0.0.1", StringComparison.OrdinalIgnoreCase) &&
                                            !extHost.Equals("localhost", StringComparison.OrdinalIgnoreCase);

            ClashControllerEndpoint controller = isDedicatedExternalProxy ? null : DiscoverClashController();
            List<string> usNodes = new List<string>();
            string currentSelectedNode = "";
            bool switched = false;

            if (controller != null)
            {
                var proxiesMap = QueryClashProxies(controller, out string clashMode, out string activeGroup, out currentSelectedNode);
                usNodes = FindUsNodes(proxiesMap);

                bool userRequestedSpecific = !string.IsNullOrWhiteSpace(preferredUsNodeName) &&
                                             usNodes.Contains(preferredUsNodeName) &&
                                             !string.Equals(currentSelectedNode, preferredUsNodeName, StringComparison.Ordinal);

                bool currentLooksUs = !string.IsNullOrEmpty(currentSelectedNode) && RxUsNodeName.IsMatch(currentSelectedNode);

                if (usNodes.Count > 0 && (userRequestedSpecific || !currentLooksUs))
                {
                    string targetUsNode = userRequestedSpecific
                        ? preferredUsNodeName
                        : PickFastestUsNode(controller, usNodes, preferredUsNodeName);

                    if (!string.IsNullOrEmpty(targetUsNode))
                    {
                        SwitchClashToUsNode(controller, proxiesMap, targetUsNode, forceAllSelectors: false);
                        currentSelectedNode = targetUsNode;
                        switched = true;
                        await Task.Delay(320, ct).ConfigureAwait(false);
                    }
                }
            }

            // Probe actual exit IP country over the effective proxy!
            UsRegionStatus probe = await ProbeExitCountryAsync(probeProxy, ct).ConfigureAwait(false);
            probe.AvailableUsNodes = usNodes;
            probe.ProxyUrl = probeProxy;
            probe.ActiveUsNodeName = currentSelectedNode;
            probe.AutoSwitchedClash = switched || HasPendingRestore;

            // Step 2 escalation: If exit IP is STILL not US (e.g. Clash rule mode matched another selector group), switch all selectors!
            if (!probe.IsUs && controller != null && usNodes.Count > 0)
            {
                string bestUs = (!string.IsNullOrWhiteSpace(preferredUsNodeName) && usNodes.Contains(preferredUsNodeName))
                    ? preferredUsNodeName
                    : PickFastestUsNode(controller, usNodes, preferredUsNodeName);

                if (!string.IsNullOrEmpty(bestUs))
                {
                    var proxiesMap = QueryClashProxies(controller, out string clashMode, out _, out _);
                    SwitchClashToUsNode(controller, proxiesMap, bestUs, forceAllSelectors: true);
                    currentSelectedNode = bestUs;
                    switched = true;
                    await Task.Delay(380, ct).ConfigureAwait(false);

                    probe = await ProbeExitCountryAsync(probeProxy, ct).ConfigureAwait(false);
                    probe.AvailableUsNodes = usNodes;
                    probe.ProxyUrl = probeProxy;
                    probe.ActiveUsNodeName = currentSelectedNode;
                    probe.AutoSwitchedClash = true;

                    // Step 3 ultimate guarantee: If a hardcoded rule in Clash profile bypassed selectors, switch Clash mode -> global!
                    if (!probe.IsUs && !string.Equals(clashMode, "global", StringComparison.OrdinalIgnoreCase))
                    {
                        ForceClashGlobalUsMode(controller, clashMode, proxiesMap, bestUs);
                        await Task.Delay(420, ct).ConfigureAwait(false);

                        probe = await ProbeExitCountryAsync(probeProxy, ct).ConfigureAwait(false);
                        probe.AvailableUsNodes = usNodes;
                        probe.ProxyUrl = probeProxy;
                        probe.ActiveUsNodeName = bestUs;
                        probe.AutoSwitchedClash = true;
                    }
                }
            }

            if (probe.IsUs)
            {
                string nodeTag = !string.IsNullOrWhiteSpace(probe.ActiveUsNodeName) && RxUsNodeName.IsMatch(probe.ActiveUsNodeName)
                    ? CleanNodeDisplayName(probe.ActiveUsNodeName)
                    : ("US " + (string.IsNullOrEmpty(probe.Colo) ? probe.ExitIp : probe.Colo));
                probe.SummaryLabel = "🇺🇸 美区专线已锁定 · " + nodeTag;
            }
            else
            {
                string detectedLoc = string.IsNullOrEmpty(probe.CountryCode) ? "未连通外网" : (probe.CountryCode + " " + probe.Colo).Trim();
                probe.SummaryLabel = "⛔ 非美国节点 (" + detectedLoc + ")";
                probe.ErrorMessage = string.IsNullOrEmpty(probe.CountryCode)
                    ? "无法连接 TikTok 美区网络！请开启 Clash / 代理软件并确保订阅中包含【美国 US】节点，或在设置中填入美国专线代理。"
                    : string.Format("已拦截非美国网络出口【{0}】（IP: {1}）！非美国节点会导致 TikTok 登录界面无法打开及短剧锁区。请切换为【美国 US】节点或在设置中配置美区代理。",
                        detectedLoc, probe.ExitIp);
            }

            _lastVerifiedStatus = probe;
            return probe;
        }

        public static void RestoreOriginalNodesOnExit()
        {
            lock (_restoreLock)
            {
                if (_savedModeToRestore != null)
                {
                    try
                    {
                        string body = JsonUtil.Serialize(new Dictionary<string, object> { ["mode"] = _savedModeToRestore.PreviousMode });
                        InvokeClashApi(_savedModeToRestore.Endpoint, "PATCH", "/configs", body, 1500);
                    }
                    catch { }
                    _savedModeToRestore = null;
                }

                if (_snapshotsToRestore.Count == 0) return;
                for (int i = _snapshotsToRestore.Count - 1; i >= 0; i--)
                {
                    var snap = _snapshotsToRestore[i];
                    try
                    {
                        string path = "/proxies/" + Uri.EscapeDataString(snap.GroupName);
                        string body = JsonUtil.Serialize(new Dictionary<string, object> { ["name"] = snap.PreviousNode });
                        InvokeClashApi(snap.Endpoint, "PUT", path, body, 1500);
                    }
                    catch { }
                }
                _snapshotsToRestore.Clear();
            }
        }

        public static string CleanNodeDisplayName(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return "US";
            string s = raw.Replace("🇺🇲", "").Replace("🇺🇸", "").Trim();
            int pipe = s.IndexOf('|');
            if (pipe > 0) s = s.Substring(0, pipe).Trim();
            return s.Length > 20 ? s.Substring(0, 20) : s;
        }

        /// <summary>
        /// Ensures YouTube uses an overseas proxy node (any non-CN country such as US/HK/SG/JP/TW/KR/EU).
        /// Preserves the user's current overseas node without forcing US, or auto-switches Clash away from DIRECT/CN if needed.
        /// </summary>
        public static async Task<UsRegionStatus> EnsureOverseasYouTubeNodeAsync(
            string effectiveProxyUrl,
            string rawManualProxySetting,
            CancellationToken ct)
        {
            string probeProxy = !string.IsNullOrWhiteSpace(effectiveProxyUrl)
                ? effectiveProxyUrl
                : ProxyDetector.DetectEffectiveProxy(rawManualProxySetting, forceRefresh: true).ProxyUrl;

            UsRegionStatus probe = await ProbeExitCountryAsync(probeProxy, ct).ConfigureAwait(false);
            probe.ProxyUrl = probeProxy;

            bool isOverseas = !string.IsNullOrEmpty(probe.CountryCode) &&
                              !string.Equals(probe.CountryCode, "CN", StringComparison.OrdinalIgnoreCase);

            // If exit is empty or CN (e.g. Clash currently set to DIRECT), try switching Clash to any working overseas node
            if (!isOverseas)
            {
                ClashControllerEndpoint controller = DiscoverClashController();
                if (controller != null)
                {
                    var proxiesMap = QueryClashProxies(controller, out _, out _, out string curNode);
                    var nonLeafTypes = new HashSet<string>(StringComparer.OrdinalIgnoreCase)
                    {
                        "Selector", "URLTest", "Fallback", "LoadBalance", "Direct", "Reject", "RejectDrop", "Pass", "Compatible"
                    };
                    var overseasCandidates = proxiesMap
                        .Where(kv => !nonLeafTypes.Contains(JsonUtil.GetString(kv.Value, "type")) && !RxExcludeNodeName.IsMatch(kv.Key))
                        .Select(kv => kv.Key)
                        .ToList();

                    if (overseasCandidates.Count > 0)
                    {
                        string picked = PickFastestUsNode(controller, overseasCandidates, "");
                        if (!string.IsNullOrEmpty(picked))
                        {
                            SwitchClashToUsNode(controller, proxiesMap, picked, forceAllSelectors: true);
                            await Task.Delay(320, ct).ConfigureAwait(false);
                            probe = await ProbeExitCountryAsync(probeProxy, ct).ConfigureAwait(false);
                            probe.ProxyUrl = probeProxy;
                            probe.ActiveUsNodeName = picked;
                            isOverseas = !string.IsNullOrEmpty(probe.CountryCode) &&
                                         !string.Equals(probe.CountryCode, "CN", StringComparison.OrdinalIgnoreCase);
                        }
                    }
                    else
                    {
                        probe.ActiveUsNodeName = curNode;
                    }
                }
            }

            // Also verify YouTube generate_204 reachability over the overseas proxy
            bool ytReachable = false;
            if (isOverseas)
            {
                try
                {
                    IWebProxy px = !string.IsNullOrWhiteSpace(probeProxy) && Uri.TryCreate(probeProxy, UriKind.Absolute, out Uri pu)
                        ? (IWebProxy)new WebProxy(pu)
                        : WebRequest.GetSystemWebProxy();
                    var req = (HttpWebRequest)WebRequest.Create("https://www.youtube.com/generate_204");
                    req.Method = "GET";
                    req.Proxy = px;
                    req.Timeout = 5500;
                    req.ReadWriteTimeout = 5500;
                    using (ct.Register(() => { try { req.Abort(); } catch { } }))
                    using (var resp = (HttpWebResponse)await req.GetResponseAsync().ConfigureAwait(false))
                    {
                        int code = (int)resp.StatusCode;
                        ytReachable = (code >= 200 && code < 400);
                    }
                }
                catch { }
            }

            if (isOverseas && ytReachable)
            {
                probe.SummaryLabel = "🌐 海外节点已连通 · " + probe.CountryCode;
                probe.ErrorMessage = "";
            }
            else
            {
                probe.CountryCode = string.Equals(probe.CountryCode, "CN", StringComparison.OrdinalIgnoreCase) ? "CN" : probe.CountryCode;
                probe.SummaryLabel = "⛔ 未连接海外节点";
                probe.ErrorMessage = "YouTube 需采用海外代理节点下载（当前未检测到可用的海外节点，或出口为国内网络）。请开启 Clash / 代理软件，或点击顶部「🧭 节点与梯子工具」导入海外节点。";
            }

            return probe;
        }

        public static async Task<UsRegionStatus> ProbeExitCountryAsync(string proxyUrl, CancellationToken ct)
        {
            var status = new UsRegionStatus();
            IWebProxy proxy = !string.IsNullOrWhiteSpace(proxyUrl) && Uri.TryCreate(proxyUrl, UriKind.Absolute, out Uri pu)
                ? (IWebProxy)new WebProxy(pu)
                : WebRequest.GetSystemWebProxy();

            string[] traceUrls = new[]
            {
                "https://www.tiktok.com/cdn-cgi/trace",
                "https://www.cloudflare.com/cdn-cgi/trace"
            };

            foreach (string url in traceUrls)
            {
                try
                {
                    string txt = await FastGetAsync(url, proxy, 6000, ct).ConfigureAwait(false);
                    if (!string.IsNullOrWhiteSpace(txt) && txt.Contains("loc="))
                    {
                        foreach (string line in txt.Split(new[] { '\n', '\r' }, StringSplitOptions.RemoveEmptyEntries))
                        {
                            if (line.StartsWith("loc=", StringComparison.OrdinalIgnoreCase))
                                status.CountryCode = line.Substring(4).Trim().ToUpperInvariant();
                            else if (line.StartsWith("ip=", StringComparison.OrdinalIgnoreCase))
                                status.ExitIp = line.Substring(3).Trim();
                            else if (line.StartsWith("colo=", StringComparison.OrdinalIgnoreCase))
                                status.Colo = line.Substring(5).Trim().ToUpperInvariant();
                        }
                        if (!string.IsNullOrEmpty(status.CountryCode))
                        {
                            status.IsUs = string.Equals(status.CountryCode, "US", StringComparison.OrdinalIgnoreCase);
                            return status;
                        }
                    }
                }
                catch { }
            }

            try
            {
                string json = await FastGetAsync("https://ipinfo.io/json", proxy, 6000, ct).ConfigureAwait(false);
                var obj = JsonUtil.ParseObject(json);
                if (obj != null)
                {
                    status.CountryCode = JsonUtil.GetString(obj, "country").Trim().ToUpperInvariant();
                    status.ExitIp = JsonUtil.GetString(obj, "ip").Trim();
                    status.Colo = JsonUtil.GetString(obj, "region").Trim();
                    status.IsUs = string.Equals(status.CountryCode, "US", StringComparison.OrdinalIgnoreCase);
                }
            }
            catch { }

            return status;
        }

        private static async Task<string> FastGetAsync(string url, IWebProxy proxy, int timeoutMs, CancellationToken ct)
        {
            var req = (HttpWebRequest)WebRequest.Create(url);
            req.Method = "GET";
            req.UserAgent = TikTokEngine.DefaultUserAgent;
            req.Timeout = timeoutMs;
            req.ReadWriteTimeout = timeoutMs;
            req.Proxy = proxy;
            req.AllowAutoRedirect = true;

            using (ct.Register(() => { try { req.Abort(); } catch { } }))
            using (var resp = (HttpWebResponse)await req.GetResponseAsync().ConfigureAwait(false))
            using (Stream s = resp.GetResponseStream())
            using (var sr = new StreamReader(s, Encoding.UTF8))
            {
                return await sr.ReadToEndAsync().ConfigureAwait(false);
            }
        }

        private static ClashControllerEndpoint DiscoverClashController()
        {
            // Priority 0: Built-in Mihomo imported node engine running inside TikTokDramaDownloader
            if (ProxyToolboxManager.IsBuiltInRunning && !string.IsNullOrEmpty(ProxyToolboxManager.BuiltInControllerUrl))
            {
                var biEp = new ClashControllerEndpoint
                {
                    IsNamedPipe = false,
                    HttpBaseUrl = ProxyToolboxManager.BuiltInControllerUrl,
                    Secret = ProxyToolboxManager.BuiltInControllerSecret
                };
                if (InvokeClashApi(biEp, "GET", "/version", null, 1000) != null)
                    return biEp;
            }

            string secret = ReadClashSecretAndController(out string yamlController);

            // 1. Prefer Clash Verge Rev / Mihomo Windows Named Pipe (works even when external-controller TCP port is disabled!)
            try
            {
                string[] pipes = Directory.GetFiles(@"\\.\pipe\");
                string hit = pipes.FirstOrDefault(p =>
                    p.IndexOf("verge-mihomo", StringComparison.OrdinalIgnoreCase) >= 0 ||
                    p.IndexOf("mihomo", StringComparison.OrdinalIgnoreCase) >= 0);
                if (!string.IsNullOrEmpty(hit))
                {
                    var ep = new ClashControllerEndpoint
                    {
                        IsNamedPipe = true,
                        PipeName = Path.GetFileName(hit),
                        Secret = secret
                    };
                    if (InvokeClashApi(ep, "GET", "/version", null, 1200) != null)
                        return ep;
                }
            }
            catch { }

            // 2. Fallback to HTTP External Controller (Clash for Windows / FlClash / Clash Verge TCP)
            var candidates = new List<string>();
            if (!string.IsNullOrWhiteSpace(yamlController))
            {
                string c = yamlController.Trim();
                if (c.StartsWith(":")) c = "127.0.0.1" + c;
                if (!c.StartsWith("http")) c = "http://" + c;
                candidates.Add(c.TrimEnd('/'));
            }
            candidates.Add("http://127.0.0.1:9097");
            candidates.Add("http://127.0.0.1:9090");
            candidates.Add("http://127.0.0.1:9091");

            foreach (string baseUrl in candidates.Distinct(StringComparer.OrdinalIgnoreCase))
            {
                var ep = new ClashControllerEndpoint
                {
                    IsNamedPipe = false,
                    HttpBaseUrl = baseUrl,
                    Secret = secret
                };
                if (InvokeClashApi(ep, "GET", "/version", null, 800) != null)
                    return ep;
            }

            return null;
        }

        private static string ReadClashSecretAndController(out string externalController)
        {
            externalController = "";
            string appData = Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData);
            string profile = Environment.GetFolderPath(Environment.SpecialFolder.UserProfile);
            string[] yamlFiles = new[]
            {
                Path.Combine(appData, "io.github.clash-verge-rev.clash-verge-rev", "clash-verge.yaml"),
                Path.Combine(appData, "io.github.clash-verge-rev.clash-verge-rev", "config.yaml"),
                Path.Combine(appData, "clash-verge", "clash-verge.yaml"),
                Path.Combine(appData, "FlClash", "config.yaml"),
                Path.Combine(profile, ".config", "clash", "config.yaml"),
                Path.Combine(profile, ".config", "mihomo", "config.yaml")
            };

            string secret = "";
            foreach (string f in yamlFiles)
            {
                try
                {
                    if (!File.Exists(f)) continue;
                    foreach (string rawLine in File.ReadAllLines(f, Encoding.UTF8))
                    {
                        string line = rawLine.Trim();
                        if (line.StartsWith("secret:", StringComparison.OrdinalIgnoreCase) && string.IsNullOrEmpty(secret))
                        {
                            secret = line.Substring(7).Trim().Trim('\'', '"');
                        }
                        else if (line.StartsWith("external-controller:", StringComparison.OrdinalIgnoreCase) && string.IsNullOrEmpty(externalController))
                        {
                            externalController = line.Substring(20).Trim().Trim('\'', '"');
                        }
                    }
                }
                catch { }
            }
            return secret;
        }

        private static Dictionary<string, Dictionary<string, object>> QueryClashProxies(
            ClashControllerEndpoint ep,
            out string mode,
            out string activeGroup,
            out string currentSelectedNode)
        {
            activeGroup = "GLOBAL";
            currentSelectedNode = "";
            mode = "rule";
            var result = new Dictionary<string, Dictionary<string, object>>(StringComparer.Ordinal);

            string modeJson = InvokeClashApi(ep, "GET", "/configs", null, 1500);
            if (!string.IsNullOrEmpty(modeJson))
            {
                var cfgObj = JsonUtil.ParseObject(modeJson);
                mode = JsonUtil.GetString(cfgObj, "mode", "rule").ToLowerInvariant();
            }

            string raw = InvokeClashApi(ep, "GET", "/proxies", null, 2000);
            var root = JsonUtil.ParseObject(raw);
            if (root == null || !root.TryGetValue("proxies", out object pObj) || !(pObj is Dictionary<string, object> pDict))
                return result;

            foreach (var kv in pDict)
            {
                if (kv.Value is Dictionary<string, object> item)
                    result[kv.Key] = item;
            }

            if (mode == "global" && result.TryGetValue("GLOBAL", out _))
            {
                activeGroup = "GLOBAL";
                currentSelectedNode = ResolveLeafNodeName(result, "GLOBAL");
                return result;
            }

            string ttGroup = result.Keys.FirstOrDefault(k => k.IndexOf("TikTok", StringComparison.OrdinalIgnoreCase) >= 0);
            if (!string.IsNullOrEmpty(ttGroup))
            {
                activeGroup = ttGroup;
                currentSelectedNode = ResolveLeafNodeName(result, ttGroup);
                return result;
            }

            string mainSel = result.Keys.FirstOrDefault(k =>
                k.Contains("选择节点") || k.Contains("节点选择") || k.Equals("Proxy", StringComparison.OrdinalIgnoreCase) || k.Contains("手动切换"));
            if (!string.IsNullOrEmpty(mainSel))
            {
                activeGroup = mainSel;
                currentSelectedNode = ResolveLeafNodeName(result, mainSel);
            }
            else if (result.ContainsKey("GLOBAL"))
            {
                currentSelectedNode = ResolveLeafNodeName(result, "GLOBAL");
            }

            return result;
        }

        private static string ResolveLeafNodeName(Dictionary<string, Dictionary<string, object>> map, string startName)
        {
            string cur = startName;
            for (int depth = 0; depth < 6 && !string.IsNullOrEmpty(cur); depth++)
            {
                if (!map.TryGetValue(cur, out var obj)) return cur;
                string now = JsonUtil.GetString(obj, "now");
                if (string.IsNullOrEmpty(now)) return cur;
                cur = now;
            }
            return cur;
        }

        private static List<string> FindUsNodes(Dictionary<string, Dictionary<string, object>> proxiesMap)
        {
            var list = new List<string>();
            var nonLeafTypes = new HashSet<string>(StringComparer.OrdinalIgnoreCase)
            {
                "Selector", "URLTest", "Fallback", "LoadBalance", "Direct", "Reject", "RejectDrop", "Pass", "Compatible"
            };

            foreach (var kv in proxiesMap)
            {
                string type = JsonUtil.GetString(kv.Value, "type");
                if (nonLeafTypes.Contains(type)) continue;
                if (RxUsNodeName.IsMatch(kv.Key) && !RxExcludeNodeName.IsMatch(kv.Key))
                {
                    list.Add(kv.Key);
                }
            }

            // If user directly imported custom nodes into our Built-in Engine and none carried "US/美国" in the title
            // (e.g. a dedicated single US node named "专线01"), expose all imported leaf nodes so latency test + IP country probe can verify US!
            if (list.Count == 0 && ProxyToolboxManager.IsBuiltInRunning)
            {
                foreach (var kv in proxiesMap)
                {
                    string type = JsonUtil.GetString(kv.Value, "type");
                    if (nonLeafTypes.Contains(type)) continue;
                    if (!RxExcludeNodeName.IsMatch(kv.Key))
                        list.Add(kv.Key);
                }
            }

            list.Sort(StringComparer.OrdinalIgnoreCase);
            return list;
        }

        private static string PickFastestUsNode(ClashControllerEndpoint ep, List<string> usNodes, string preferred)
        {
            if (usNodes == null || usNodes.Count == 0) return "";
            if (!string.IsNullOrWhiteSpace(preferred) && usNodes.Contains(preferred))
            {
                int prefDelay = TestNodeDelay(ep, preferred);
                if (prefDelay > 0) return preferred;
            }

            var candidates = usNodes.Take(8).ToList();
            var tasks = candidates.Select(node => Task.Run(() => new
            {
                Node = node,
                Delay = TestNodeDelay(ep, node)
            })).ToArray();

            try { Task.WaitAll(tasks, 3600); } catch { }

            string best = "";
            int bestDelay = int.MaxValue;
            foreach (var t in tasks)
            {
                if (t.IsCompleted && !t.IsFaulted && t.Result.Delay > 0 && t.Result.Delay < bestDelay)
                {
                    bestDelay = t.Result.Delay;
                    best = t.Result.Node;
                }
            }
            return !string.IsNullOrEmpty(best) ? best : usNodes[0];
        }

        private static int TestNodeDelay(ClashControllerEndpoint ep, string nodeName)
        {
            string path = "/proxies/" + Uri.EscapeDataString(nodeName) +
                          "/delay?url=https%3A%2F%2Fwww.tiktok.com%2Ffavicon.ico&timeout=3000";
            string raw = InvokeClashApi(ep, "GET", path, null, 3300);
            var obj = JsonUtil.ParseObject(raw);
            return JsonUtil.GetInt(obj, "delay", -1);
        }

        private static void ForceClashGlobalUsMode(
            ClashControllerEndpoint ep,
            string previousMode,
            Dictionary<string, Dictionary<string, object>> proxiesMap,
            string usNodeName)
        {
            lock (_restoreLock)
            {
                if (_savedModeToRestore == null && !string.IsNullOrEmpty(previousMode))
                {
                    _savedModeToRestore = new SavedModeSnapshot
                    {
                        Endpoint = ep,
                        PreviousMode = previousMode
                    };
                }
            }
            string modeBody = JsonUtil.Serialize(new Dictionary<string, object> { ["mode"] = "global" });
            InvokeClashApi(ep, "PATCH", "/configs", modeBody, 1800);

            if (proxiesMap.TryGetValue("GLOBAL", out var gObj))
            {
                SelectOptionWithSnapshot(ep, "GLOBAL", gObj, usNodeName, proxiesMap);
            }
        }

        private static void SwitchClashToUsNode(
            ClashControllerEndpoint ep,
            Dictionary<string, Dictionary<string, object>> proxiesMap,
            string usNodeName,
            bool forceAllSelectors = false)
        {
            var targetGroups = new List<string>();

            // 1. Dedicated TikTok selector group if user's profile has one
            foreach (var kv in proxiesMap)
            {
                if (string.Equals(JsonUtil.GetString(kv.Value, "type"), "Selector", StringComparison.OrdinalIgnoreCase) &&
                    kv.Key.IndexOf("TikTok", StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    targetGroups.Add(kv.Key);
                }
            }

            // 2. Main proxy / streaming selectors & GLOBAL
            if (targetGroups.Count == 0 || forceAllSelectors)
            {
                foreach (var kv in proxiesMap)
                {
                    if (!string.Equals(JsonUtil.GetString(kv.Value, "type"), "Selector", StringComparison.OrdinalIgnoreCase))
                        continue;

                    bool isCandidate = kv.Key == "GLOBAL" ||
                                       kv.Key.Contains("选择") ||
                                       kv.Key.Contains("节点") ||
                                       kv.Key.Contains("手动") ||
                                       kv.Key.Equals("Proxy", StringComparison.OrdinalIgnoreCase) ||
                                       (forceAllSelectors && (kv.Key.Contains("媒体") || kv.Key.Contains("国外") || kv.Key.Contains("海外") || kv.Key.Contains("漏网之鱼") || kv.Key.IndexOf("Final", StringComparison.OrdinalIgnoreCase) >= 0));

                    if (isCandidate && !targetGroups.Contains(kv.Key))
                    {
                        targetGroups.Add(kv.Key);
                    }
                }
            }

            foreach (string group in targetGroups)
            {
                if (!proxiesMap.TryGetValue(group, out var gObj)) continue;
                SelectOptionWithSnapshot(ep, group, gObj, usNodeName, proxiesMap);
            }
        }

        private static void SelectOptionWithSnapshot(
            ClashControllerEndpoint ep,
            string groupName,
            Dictionary<string, object> groupObj,
            string usNodeName,
            Dictionary<string, Dictionary<string, object>> proxiesMap)
        {
            string optionToPick = "";
            if (GroupContainsOption(groupObj, usNodeName))
            {
                optionToPick = usNodeName;
            }
            else
            {
                // Group might contain a US sub-group (e.g. "🇺🇸 美国节点" or "US Auto") instead of raw leaf nodes
                string usSubGroup = FindUsOptionInGroup(groupObj);
                if (!string.IsNullOrEmpty(usSubGroup))
                {
                    optionToPick = usSubGroup;
                    if (proxiesMap.TryGetValue(usSubGroup, out var subObj) &&
                        string.Equals(JsonUtil.GetString(subObj, "type"), "Selector", StringComparison.OrdinalIgnoreCase) &&
                        GroupContainsOption(subObj, usNodeName))
                    {
                        PutSelectorChoice(ep, usSubGroup, JsonUtil.GetString(subObj, "now"), usNodeName);
                    }
                }
            }

            if (!string.IsNullOrEmpty(optionToPick))
            {
                PutSelectorChoice(ep, groupName, JsonUtil.GetString(groupObj, "now"), optionToPick);
            }
        }

        private static void PutSelectorChoice(ClashControllerEndpoint ep, string group, string currentNow, string targetOption)
        {
            if (string.Equals(currentNow, targetOption, StringComparison.Ordinal))
                return;

            if (!string.IsNullOrEmpty(currentNow))
            {
                lock (_restoreLock)
                {
                    if (!_snapshotsToRestore.Any(s => s.GroupName == group))
                    {
                        _snapshotsToRestore.Add(new SavedSelectorSnapshot
                        {
                            Endpoint = ep,
                            GroupName = group,
                            PreviousNode = currentNow
                        });
                    }
                }
            }

            string path = "/proxies/" + Uri.EscapeDataString(group);
            string body = JsonUtil.Serialize(new Dictionary<string, object> { ["name"] = targetOption });
            InvokeClashApi(ep, "PUT", path, body, 2000);
        }

        private static string FindUsOptionInGroup(Dictionary<string, object> groupObj)
        {
            if (groupObj == null || !groupObj.TryGetValue("all", out object allObj) || !(allObj is System.Collections.IEnumerable list))
                return "";
            foreach (object item in list)
            {
                string opt = Convert.ToString(item) ?? "";
                if (RxUsNodeName.IsMatch(opt) && !RxExcludeNodeName.IsMatch(opt))
                    return opt;
            }
            return "";
        }

        private static bool GroupContainsOption(Dictionary<string, object> groupObj, string optionName)
        {
            if (groupObj == null || !groupObj.TryGetValue("all", out object allObj) || !(allObj is System.Collections.IEnumerable list))
                return false;
            foreach (object item in list)
            {
                if (string.Equals(Convert.ToString(item), optionName, StringComparison.Ordinal))
                    return true;
            }
            return false;
        }

        private static string InvokeClashApi(ClashControllerEndpoint ep, string method, string pathAndQuery, string jsonBody, int timeoutMs)
        {
            if (ep == null) return null;
            if (ep.IsNamedPipe)
            {
                try
                {
                    using (var pipe = new NamedPipeClientStream(".", ep.PipeName, PipeDirection.InOut))
                    {
                        pipe.Connect(timeoutMs);
                        byte[] bodyBytes = string.IsNullOrEmpty(jsonBody) ? new byte[0] : Encoding.UTF8.GetBytes(jsonBody);
                        var sb = new StringBuilder();
                        sb.AppendFormat("{0} {1} HTTP/1.0\r\n", method, pathAndQuery);
                        sb.Append("Host: localhost\r\n");
                        if (!string.IsNullOrEmpty(ep.Secret))
                            sb.AppendFormat("Authorization: Bearer {0}\r\n", ep.Secret);
                        if (bodyBytes.Length > 0)
                        {
                            sb.Append("Content-Type: application/json\r\n");
                            sb.AppendFormat("Content-Length: {0}\r\n", bodyBytes.Length);
                        }
                        sb.Append("\r\n");

                        byte[] headBytes = Encoding.ASCII.GetBytes(sb.ToString());
                        pipe.Write(headBytes, 0, headBytes.Length);
                        if (bodyBytes.Length > 0)
                            pipe.Write(bodyBytes, 0, bodyBytes.Length);
                        pipe.Flush();

                        using (var sr = new StreamReader(pipe, Encoding.UTF8))
                        {
                            string raw = sr.ReadToEnd();
                            int idx = raw.IndexOf("\r\n\r\n", StringComparison.Ordinal);
                            if (idx < 0) return null;
                            string statusLine = raw.Substring(0, raw.IndexOf("\r\n", StringComparison.Ordinal));
                            if (!statusLine.Contains(" 200 ") && !statusLine.Contains(" 204 "))
                                return null;
                            return statusLine.Contains(" 204 ") ? "{}" : raw.Substring(idx + 4);
                        }
                    }
                }
                catch
                {
                    return null;
                }
            }
            else
            {
                try
                {
                    var req = (HttpWebRequest)WebRequest.Create(ep.HttpBaseUrl + pathAndQuery);
                    req.Method = method;
                    req.Proxy = null;
                    req.Timeout = timeoutMs;
                    req.ReadWriteTimeout = timeoutMs;
                    if (!string.IsNullOrEmpty(ep.Secret))
                        req.Headers["Authorization"] = "Bearer " + ep.Secret;

                    if (!string.IsNullOrEmpty(jsonBody))
                    {
                        byte[] data = Encoding.UTF8.GetBytes(jsonBody);
                        req.ContentType = "application/json";
                        req.ContentLength = data.Length;
                        using (Stream rs = req.GetRequestStream())
                        {
                            rs.Write(data, 0, data.Length);
                        }
                    }

                    using (var resp = (HttpWebResponse)req.GetResponse())
                    {
                        if ((int)resp.StatusCode == 204) return "{}";
                        using (Stream s = resp.GetResponseStream())
                        using (var sr = new StreamReader(s, Encoding.UTF8))
                        {
                            return sr.ReadToEnd();
                        }
                    }
                }
                catch
                {
                    return null;
                }
            }
        }
    }
}
