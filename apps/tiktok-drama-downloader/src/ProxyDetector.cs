using System;
using System.Collections.Generic;
using System.Net;
using System.Net.Sockets;
using System.Threading.Tasks;
using Microsoft.Win32;

namespace TikTokDramaDownloader
{
    internal sealed class DetectedProxyInfo
    {
        public string ProxyUrl = "";
        public string SourceLabel = "系统直连";
        public bool IsAutoDetected;
    }

    /// <summary>
    /// Automatically detects active local proxy (Clash Verge 7897, Clash 7890, v2rayN 10809/10808, etc.)
    /// even when Windows System Proxy (ProxyEnable) is turned OFF (e.g. TUN mode or browser-only proxy),
    /// eliminating 30-second direct TCP connection timeouts!
    /// </summary>
    internal static class ProxyDetector
    {
        private static DetectedProxyInfo _cached;
        private static DateTime _cacheTimeUtc = DateTime.MinValue;
        private static readonly object _lock = new object();

        public static DetectedProxyInfo DetectEffectiveProxy(string manualProxyUrl, bool forceRefresh = false)
        {
            if (!string.IsNullOrWhiteSpace(manualProxyUrl))
            {
                string norm = NormalizeProxyUrl(manualProxyUrl);
                return new DetectedProxyInfo
                {
                    ProxyUrl = norm,
                    SourceLabel = "手动代理 " + ShortHostPort(norm),
                    IsAutoDetected = false
                };
            }

            lock (_lock)
            {
                if (!forceRefresh && _cached != null && (DateTime.UtcNow - _cacheTimeUtc).TotalSeconds < 20)
                {
                    return _cached;
                }
            }

            DetectedProxyInfo found = ProbeSystemAndLocalPorts();
            lock (_lock)
            {
                _cached = found;
                _cacheTimeUtc = DateTime.UtcNow;
            }
            return found;
        }

        private static DetectedProxyInfo ProbeSystemAndLocalPorts()
        {
            string regProxyServer = "";
            int regProxyEnable = 0;

            try
            {
                using (RegistryKey key = Registry.CurrentUser.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\Internet Settings"))
                {
                    if (key != null)
                    {
                        object enObj = key.GetValue("ProxyEnable");
                        if (enObj != null) int.TryParse(Convert.ToString(enObj), out regProxyEnable);
                        regProxyServer = Convert.ToString(key.GetValue("ProxyServer") ?? "").Trim();
                    }
                }
            }
            catch { }

            string parsedRegProxy = ExtractHttpProxyFromRegistryString(regProxyServer);

            // 1. If Windows System Proxy is actively enabled, honor it immediately
            if (regProxyEnable == 1 && !string.IsNullOrEmpty(parsedRegProxy))
            {
                string norm = NormalizeProxyUrl(parsedRegProxy);
                return new DetectedProxyInfo
                {
                    ProxyUrl = norm,
                    SourceLabel = "系统代理 " + ShortHostPort(norm),
                    IsAutoDetected = true
                };
            }

            // 2. Even when ProxyEnable == 0 (Clash Verge / TUN / SwitchyOmega users!), check if Registry's remembered ProxyServer port is listening!
            if (!string.IsNullOrEmpty(parsedRegProxy))
            {
                string norm = NormalizeProxyUrl(parsedRegProxy);
                if (Uri.TryCreate(norm, UriKind.Absolute, out Uri regUri) && IsLocalPortOpen(regUri.Host, regUri.Port, 120))
                {
                    return new DetectedProxyInfo
                    {
                        ProxyUrl = norm,
                        SourceLabel = "智能接入本机代理 " + regUri.Host + ":" + regUri.Port,
                        IsAutoDetected = true
                    };
                }
            }

            // 3. Probe popular local proxy HTTP ports in parallel (< 100ms total!)
            int[] candidatePorts = new[] { 7897, 7890, 7891, 10809, 10808, 7892, 10801, 8889 };
            var tasks = new Task<int>[candidatePorts.Length];
            for (int i = 0; i < candidatePorts.Length; i++)
            {
                int port = candidatePorts[i];
                tasks[i] = Task.Run(() => IsLocalPortOpen("127.0.0.1", port, 110) ? port : 0);
            }
            try { Task.WaitAll(tasks, 280); } catch { }

            for (int i = 0; i < tasks.Length; i++)
            {
                if (tasks[i].IsCompleted && !tasks[i].IsFaulted && tasks[i].Result > 0)
                {
                    int openPort = tasks[i].Result;
                    string url = "http://127.0.0.1:" + openPort;
                    return new DetectedProxyInfo
                    {
                        ProxyUrl = url,
                        SourceLabel = "智能接入本机代理 127.0.0.1:" + openPort,
                        IsAutoDetected = true
                    };
                }
            }

            return new DetectedProxyInfo
            {
                ProxyUrl = "",
                SourceLabel = "系统网络直连",
                IsAutoDetected = false
            };
        }

        private static string ExtractHttpProxyFromRegistryString(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return "";
            // Format can be "127.0.0.1:7897" or "http=127.0.0.1:7897;https=127.0.0.1:7897"
            if (!raw.Contains("=")) return raw.Trim();
            foreach (string part in raw.Split(new[] { ';' }, StringSplitOptions.RemoveEmptyEntries))
            {
                int eq = part.IndexOf('=');
                if (eq <= 0) continue;
                string k = part.Substring(0, eq).Trim();
                string v = part.Substring(eq + 1).Trim();
                if (k.Equals("https", StringComparison.OrdinalIgnoreCase) || k.Equals("http", StringComparison.OrdinalIgnoreCase))
                {
                    return v;
                }
            }
            return "";
        }

        public static string NormalizeProxyUrl(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return "";
            string s = raw.Trim();
            if (!s.Contains("://")) s = "http://" + s;
            return s;
        }

        private static string ShortHostPort(string url)
        {
            if (Uri.TryCreate(url, UriKind.Absolute, out Uri u))
                return u.Host + ":" + u.Port;
            return url;
        }

        private static bool IsLocalPortOpen(string host, int port, int timeoutMs)
        {
            if (port <= 0 || port > 65535) return false;
            try
            {
                using (var client = new TcpClient())
                {
                    IAsyncResult ar = client.BeginConnect(host, port, null, null);
                    bool ok = ar.AsyncWaitHandle.WaitOne(timeoutMs);
                    if (!ok) return false;
                    client.EndConnect(ar);
                    return true;
                }
            }
            catch
            {
                return false;
            }
        }
    }
}
