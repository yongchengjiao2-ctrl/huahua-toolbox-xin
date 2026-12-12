using System;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    /// <summary>
    /// Universal hot-swappable local 127.0.0.1 HTTP + HTTPS CONNECT proxy relay:
    /// 1. Supports authenticated dedicated US proxies (http://user:pass@us-ip:port or ip:port:user:pass)
    ///    with automatic Proxy-Authorization header injection (zero WebView2 auth popups).
    /// 2. Supports unauthenticated local proxies (Clash Verge 7897, Clash 7890, v2rayN 10809, etc.).
    /// 3. Supports direct TCP tunnel fallback when no local HTTP proxy port is open (e.g. TUN-only VPN).
    /// 4. Hot-swaps upstream proxy targets at runtime without changing LocalPort, so WebView2 never needs restarting.
    /// </summary>
    internal sealed class LocalUsProxyRelay : IDisposable
    {
        private readonly object _cfgLock = new object();
        private string _upstreamHost = "";
        private int _upstreamPort;
        private string _basicAuthHeader = "";
        private string _upstreamLabel = "系统直连";

        private TcpListener _listener;
        private CancellationTokenSource _cts;

        public int LocalPort { get; private set; }
        public string LocalProxyUrl => LocalPort > 0 ? ("http://127.0.0.1:" + LocalPort) : "";

        public string UpstreamLabel
        {
            get { lock (_cfgLock) { return _upstreamLabel; } }
        }

        public static bool TryParseAuthenticatedProxy(string rawInput, out string host, out int port, out string user, out string pass)
        {
            host = ""; port = 0; user = ""; pass = "";
            if (string.IsNullOrWhiteSpace(rawInput)) return false;
            string s = rawInput.Trim();

            // Format 1: http://user:pass@host:port
            if (s.Contains("@"))
            {
                if (!s.Contains("://")) s = "http://" + s;
                if (Uri.TryCreate(s, UriKind.Absolute, out Uri u) && !string.IsNullOrEmpty(u.UserInfo) && u.Port > 0)
                {
                    string[] up = u.UserInfo.Split(new[] { ':' }, 2);
                    user = Uri.UnescapeDataString(up[0]);
                    pass = up.Length > 1 ? Uri.UnescapeDataString(up[1]) : "";
                    host = u.Host;
                    port = u.Port;
                    return !string.IsNullOrEmpty(host) && !string.IsNullOrEmpty(user);
                }
            }

            // Format 2: host:port:user:pass (standard US static ISP / residential proxy format)
            string clean = s.Replace("http://", "").Replace("https://", "").TrimEnd('/');
            string[] parts = clean.Split(':');
            if (parts.Length >= 4 && int.TryParse(parts[1], out int p) && p > 0 && p <= 65535)
            {
                host = parts[0].Trim();
                port = p;
                user = parts[2].Trim();
                pass = string.Join(":", parts, 3, parts.Length - 3).Trim();
                return !string.IsNullOrEmpty(host) && !string.IsNullOrEmpty(user);
            }

            return false;
        }

        public void EnsureListening()
        {
            if (LocalPort > 0 && _listener != null) return;
            _cts = new CancellationTokenSource();
            _listener = new TcpListener(IPAddress.Loopback, 0);
            _listener.Start();
            LocalPort = ((IPEndPoint)_listener.LocalEndpoint).Port;
            Task.Run(() => AcceptLoopAsync(_cts.Token));
        }

        /// <summary>
        /// Updates the upstream proxy from user settings (authenticated US proxy, manual HTTP proxy, or auto-detected Clash/v2ray).
        /// </summary>
        public string RefreshUpstream(string manualProxySetting, bool forceDetect = true)
        {
            EnsureListening();

            // Priority 0: Built-in Mihomo direct imported node engine (when user imported subscription/nodes directly inside our app!)
            if (ProxyToolboxManager.IsBuiltInRunning &&
                Uri.TryCreate(ProxyToolboxManager.BuiltInMixedProxyUrl, UriKind.Absolute, out Uri biUri) &&
                biUri.Port > 0)
            {
                lock (_cfgLock)
                {
                    _upstreamHost = biUri.Host;
                    _upstreamPort = biUri.Port;
                    _basicAuthHeader = "";
                    _upstreamLabel = "内置直连引擎 (" + ProxyToolboxManager.ActiveSourceSummary + ")";
                }
                return LocalProxyUrl;
            }

            if (TryParseAuthenticatedProxy(manualProxySetting, out string aHost, out int aPort, out string aUser, out string aPass))
            {
                string auth = "Proxy-Authorization: Basic " +
                              Convert.ToBase64String(Encoding.UTF8.GetBytes(aUser + ":" + aPass)) + "\r\n";
                lock (_cfgLock)
                {
                    _upstreamHost = aHost;
                    _upstreamPort = aPort;
                    _basicAuthHeader = auth;
                    _upstreamLabel = "美区专线代理 " + aHost + ":" + aPort;
                }
                return LocalProxyUrl;
            }

            DetectedProxyInfo detected = ProxyDetector.DetectEffectiveProxy(manualProxySetting, forceRefresh: forceDetect);
            if (!string.IsNullOrWhiteSpace(detected.ProxyUrl) &&
                Uri.TryCreate(detected.ProxyUrl, UriKind.Absolute, out Uri u) &&
                u.Port > 0 &&
                !(u.IsLoopback && u.Port == LocalPort))
            {
                lock (_cfgLock)
                {
                    _upstreamHost = u.Host;
                    _upstreamPort = u.Port;
                    _basicAuthHeader = "";
                    _upstreamLabel = detected.SourceLabel;
                }
                return LocalProxyUrl;
            }

            lock (_cfgLock)
            {
                _upstreamHost = "";
                _upstreamPort = 0;
                _basicAuthHeader = "";
                _upstreamLabel = "系统网络直连 (TUN)";
            }
            return LocalProxyUrl;
        }

        private async Task AcceptLoopAsync(CancellationToken ct)
        {
            while (!ct.IsCancellationRequested)
            {
                TcpClient client = null;
                try
                {
                    client = await _listener.AcceptTcpClientAsync().ConfigureAwait(false);
                    _ = Task.Run(() => RelayClientAsync(client, ct));
                }
                catch
                {
                    try { client?.Close(); } catch { }
                    if (ct.IsCancellationRequested) break;
                }
            }
        }

        private async Task RelayClientAsync(TcpClient client, CancellationToken ct)
        {
            using (client)
            {
                try
                {
                    client.NoDelay = true;
                    using (NetworkStream cStream = client.GetStream())
                    {
                        byte[] headBuf = new byte[16384];
                        int len = 0;
                        int endIdx = -1;
                        while (len < headBuf.Length)
                        {
                            int n = await cStream.ReadAsync(headBuf, len, headBuf.Length - len, ct).ConfigureAwait(false);
                            if (n <= 0) return;
                            len += n;
                            endIdx = FindCrLfCrLf(headBuf, len);
                            if (endIdx >= 0) break;
                        }
                        if (endIdx < 0) return;

                        string upHost;
                        int upPort;
                        string authHeader;
                        lock (_cfgLock)
                        {
                            upHost = _upstreamHost;
                            upPort = _upstreamPort;
                            authHeader = _basicAuthHeader;
                        }

                        string rawHeader = Encoding.ASCII.GetString(headBuf, 0, endIdx);
                        int extraBody = len - (endIdx + 4);

                        if (!string.IsNullOrEmpty(upHost) && upPort > 0)
                        {
                            // Forward via upstream HTTP proxy (with optional Basic Auth injection)
                            using (var upstream = new TcpClient())
                            {
                                upstream.NoDelay = true;
                                await upstream.ConnectAsync(upHost, upPort).ConfigureAwait(false);
                                using (NetworkStream uStream = upstream.GetStream())
                                {
                                    if (!string.IsNullOrEmpty(authHeader))
                                    {
                                        int firstCrLf = rawHeader.IndexOf("\r\n", StringComparison.Ordinal);
                                        string rebuilt = firstCrLf > 0
                                            ? (rawHeader.Substring(0, firstCrLf + 2) + authHeader + rawHeader.Substring(firstCrLf + 2) + "\r\n\r\n")
                                            : (rawHeader + "\r\n" + authHeader + "\r\n");
                                        byte[] outHead = Encoding.ASCII.GetBytes(rebuilt);
                                        await uStream.WriteAsync(outHead, 0, outHead.Length, ct).ConfigureAwait(false);
                                    }
                                    else
                                    {
                                        await uStream.WriteAsync(headBuf, 0, endIdx + 4, ct).ConfigureAwait(false);
                                    }

                                    if (extraBody > 0)
                                    {
                                        await uStream.WriteAsync(headBuf, endIdx + 4, extraBody, ct).ConfigureAwait(false);
                                    }
                                    await uStream.FlushAsync(ct).ConfigureAwait(false);

                                    Task t1 = cStream.CopyToAsync(uStream, 65536, ct);
                                    Task t2 = uStream.CopyToAsync(cStream, 65536, ct);
                                    await Task.WhenAny(t1, t2).ConfigureAwait(false);
                                }
                            }
                        }
                        else
                        {
                            // Direct tunnel fallback (e.g. TUN VPN mode without local HTTP proxy port)
                            int firstLineEnd = rawHeader.IndexOf("\r\n", StringComparison.Ordinal);
                            string firstLine = firstLineEnd > 0 ? rawHeader.Substring(0, firstLineEnd) : rawHeader;
                            string[] tokens = firstLine.Split(' ');
                            if (tokens.Length < 2) return;

                            if (string.Equals(tokens[0], "CONNECT", StringComparison.OrdinalIgnoreCase))
                            {
                                string authority = tokens[1];
                                int colon = authority.LastIndexOf(':');
                                string targetHost = colon > 0 ? authority.Substring(0, colon) : authority;
                                int targetPort = (colon > 0 && int.TryParse(authority.Substring(colon + 1), out int tp)) ? tp : 443;

                                using (var direct = new TcpClient())
                                {
                                    direct.NoDelay = true;
                                    await direct.ConnectAsync(targetHost, targetPort).ConfigureAwait(false);
                                    using (NetworkStream dStream = direct.GetStream())
                                    {
                                        byte[] okBytes = Encoding.ASCII.GetBytes("HTTP/1.1 200 Connection Established\r\n\r\n");
                                        await cStream.WriteAsync(okBytes, 0, okBytes.Length, ct).ConfigureAwait(false);
                                        await cStream.FlushAsync(ct).ConfigureAwait(false);

                                        if (extraBody > 0)
                                        {
                                            await dStream.WriteAsync(headBuf, endIdx + 4, extraBody, ct).ConfigureAwait(false);
                                            await dStream.FlushAsync(ct).ConfigureAwait(false);
                                        }

                                        Task t1 = cStream.CopyToAsync(dStream, 65536, ct);
                                        Task t2 = dStream.CopyToAsync(cStream, 65536, ct);
                                        await Task.WhenAny(t1, t2).ConfigureAwait(false);
                                    }
                                }
                            }
                            else if (Uri.TryCreate(tokens[1], UriKind.Absolute, out Uri httpUri))
                            {
                                using (var direct = new TcpClient())
                                {
                                    direct.NoDelay = true;
                                    await direct.ConnectAsync(httpUri.Host, httpUri.Port > 0 ? httpUri.Port : 80).ConfigureAwait(false);
                                    using (NetworkStream dStream = direct.GetStream())
                                    {
                                        string relLine = tokens[0] + " " + httpUri.PathAndQuery + " " + (tokens.Length > 2 ? tokens[2] : "HTTP/1.1");
                                        string restHeaders = firstLineEnd > 0 ? rawHeader.Substring(firstLineEnd) : "";
                                        byte[] outHead = Encoding.ASCII.GetBytes(relLine + restHeaders + "\r\n\r\n");
                                        await dStream.WriteAsync(outHead, 0, outHead.Length, ct).ConfigureAwait(false);
                                        if (extraBody > 0)
                                            await dStream.WriteAsync(headBuf, endIdx + 4, extraBody, ct).ConfigureAwait(false);
                                        await dStream.FlushAsync(ct).ConfigureAwait(false);

                                        Task t1 = cStream.CopyToAsync(dStream, 65536, ct);
                                        Task t2 = dStream.CopyToAsync(cStream, 65536, ct);
                                        await Task.WhenAny(t1, t2).ConfigureAwait(false);
                                    }
                                }
                            }
                        }
                    }
                }
                catch { }
            }
        }

        private static int FindCrLfCrLf(byte[] b, int len)
        {
            for (int i = 0; i <= len - 4; i++)
            {
                if (b[i] == '\r' && b[i + 1] == '\n' && b[i + 2] == '\r' && b[i + 3] == '\n')
                    return i;
            }
            return -1;
        }

        public void Stop()
        {
            try { _cts?.Cancel(); } catch { }
            try { _listener?.Stop(); } catch { }
            _listener = null;
            LocalPort = 0;
        }

        public void Dispose()
        {
            Stop();
        }
    }
}
