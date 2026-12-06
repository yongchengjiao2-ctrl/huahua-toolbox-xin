using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.IO;
using System.Net;
using System.Net.NetworkInformation;
using System.Net.Security;
using System.Net.Sockets;
using System.Security.Authentication;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Describes an active physical IPv4 network interface (Ethernet/Wi-Fi) capable of bypassing
    /// L3 virtual TUN adapters (Clash Meta / Mihomo / Tailscale / WireGuard).
    /// </summary>
    internal sealed class PhysicalLanInfo
    {
        public IPAddress LocalIp { get; private set; }
        public int InterfaceIndex { get; private set; }
        public string InterfaceName { get; private set; }
        public string InterfaceDescription { get; private set; }
        public IPAddress GatewayIp { get; private set; }
        public IPAddress[] DnsServers { get; private set; }

        public PhysicalLanInfo(
            IPAddress localIp,
            int interfaceIndex,
            string interfaceName,
            string interfaceDescription,
            IPAddress gatewayIp,
            IPAddress[] dnsServers)
        {
            LocalIp = localIp;
            InterfaceIndex = interfaceIndex;
            InterfaceName = interfaceName ?? "";
            InterfaceDescription = interfaceDescription ?? "";
            GatewayIp = gatewayIp;
            DnsServers = dnsServers ?? new IPAddress[0];
        }
    }

    /// <summary>
    /// Pure-loopback (127.0.0.1) transparent HTTP CONNECT / HTTP forwarding bridge that binds
    /// outbound UDP:53 DNS queries and TCP connections directly to the host's physical LAN IPv4
    /// interface, completely bypassing Clash Meta / Mihomo L3 TUN TLS resets without ANY MITM or
    /// TLS decryption (100% native end-to-end Chromium HTTPS encryption).
    /// Strictly C# 5.0 / .NET Framework 4.8 / /warn:4 /warnaserror+ compliant.
    /// </summary>
    internal sealed class Direct831LanBridge : IDisposable
    {
        private sealed class DnsCacheEntry
        {
            public readonly IPAddress[] Addresses;
            public readonly DateTime ExpiresUtc;

            public DnsCacheEntry(IPAddress[] addresses, DateTime expiresUtc)
            {
                Addresses = addresses;
                ExpiresUtc = expiresUtc;
            }
        }

        private sealed class AdapterCandidate
        {
            public readonly PhysicalLanInfo Info;
            public readonly int Score;

            public AdapterCandidate(PhysicalLanInfo info, int score)
            {
                Info = info;
                Score = score;
            }
        }

        private static readonly string[] ExcludedKeywords = new[]
        {
            "meta", "clash", "mihomo", "tun", "tap", "tailscale", "wireguard", "wiresock",
            "vethernet", "wsl", "hyper-v", "docker", "vmware", "virtualbox", "vbox",
            "zerotier", "loopback", "sing-box", "wintun", "utun", "vpn", "bluetooth",
            "teredo", "isatap", "radmin", "hamachi"
        };

        private static readonly IPAddress[] FallbackPublicDns = new[]
        {
            IPAddress.Parse("223.5.5.5"),
            IPAddress.Parse("119.29.29.29")
        };

        private static readonly ConcurrentDictionary<string, DnsCacheEntry> DnsCache =
            new ConcurrentDictionary<string, DnsCacheEntry>(StringComparer.OrdinalIgnoreCase);

        private static readonly object LanCacheSync = new object();
        private static PhysicalLanInfo cachedLanInfo;
        private static DateTime cachedLanExpiryUtc = DateTime.MinValue;

        private readonly object stateLock = new object();
        private readonly ConcurrentDictionary<TcpClient, byte> activeClients = new ConcurrentDictionary<TcpClient, byte>();
        private TcpListener listener;
        private CancellationTokenSource cts;
        private PhysicalLanInfo activeLan;
        private bool started;
        private bool disposed;

        public int Port { get; private set; }
        public string PhysicalLanIpText { get; private set; }

        public string ProxyUrl
        {
            get
            {
                return Port > 0 ? "http://127.0.0.1:" + Port : "";
            }
        }

        public bool IsRunning
        {
            get
            {
                lock (stateLock)
                {
                    return started && !disposed && listener != null && Port > 0;
                }
            }
        }

        public Direct831LanBridge()
        {
            PhysicalLanIpText = "";
        }

        public void Start()
        {
            lock (stateLock)
            {
                if (disposed)
                {
                    throw new ObjectDisposedException("Direct831LanBridge");
                }
                if (started)
                {
                    return;
                }

                PhysicalLanInfo lan = DiscoverPhysicalLan(true);
                if (lan == null)
                {
                    throw new InvalidOperationException("未探测到可用的物理 IPv4 网卡，无法启动物理网卡直连桥。");
                }

                // Strictly bind 127.0.0.1 loopback on an ephemeral free port — NEVER expose to LAN!
                var tcpListener = new TcpListener(IPAddress.Loopback, 0);
                tcpListener.Start(128);
                int assignedPort = ((IPEndPoint)tcpListener.LocalEndpoint).Port;

                activeLan = lan;
                listener = tcpListener;
                Port = assignedPort;
                PhysicalLanIpText = lan.LocalIp.ToString();
                cts = new CancellationTokenSource();
                started = true;

                CancellationToken token = cts.Token;
                Task acceptTask = Task.Run(delegate { return AcceptLoopAsync(tcpListener, token); });
                ObserveBackgroundFault(acceptTask);
            }
        }

        private async Task AcceptLoopAsync(TcpListener tcpListener, CancellationToken token)
        {
            while (!token.IsCancellationRequested)
            {
                TcpClient client = null;
                try
                {
                    client = await tcpListener.AcceptTcpClientAsync().ConfigureAwait(false);
                }
                catch
                {
                    break;
                }

                if (token.IsCancellationRequested)
                {
                    SafeCloseClient(client);
                    break;
                }

                TcpClient captured = client;
                activeClients.TryAdd(captured, 0);
                Task handlerTask = Task.Run(delegate { return HandleClientAsync(captured, token); });
                ObserveBackgroundFault(handlerTask);
            }
        }

        private async Task HandleClientAsync(TcpClient client, CancellationToken token)
        {
            try
            {
                client.NoDelay = true;
                NetworkStream clientStream = client.GetStream();
                await DispatchClientRequestAsync(clientStream, token).ConfigureAwait(false);
            }
            catch
            {
            }
            finally
            {
                byte ignored;
                activeClients.TryRemove(client, out ignored);
                SafeCloseClient(client);
            }
        }

        private sealed class HeaderReadResult
        {
            public readonly byte[] HeaderBytes;
            public readonly byte[] ExtraBytes;

            public HeaderReadResult(byte[] headerBytes, byte[] extraBytes)
            {
                HeaderBytes = headerBytes;
                ExtraBytes = extraBytes;
            }
        }

        private async Task DispatchClientRequestAsync(NetworkStream clientStream, CancellationToken token)
        {
            HeaderReadResult parsed = await ReadHttpHeaderResultAsync(clientStream, token).ConfigureAwait(false);
            if (parsed == null || parsed.HeaderBytes == null || parsed.HeaderBytes.Length == 0)
            {
                return;
            }

            string headerText = Encoding.ASCII.GetString(parsed.HeaderBytes);
            string[] lines = headerText.Split(new[] { "\r\n" }, StringSplitOptions.None);
            if (lines.Length == 0 || string.IsNullOrWhiteSpace(lines[0]))
            {
                return;
            }

            string[] reqParts = lines[0].Trim().Split(new[] { ' ' }, StringSplitOptions.RemoveEmptyEntries);
            if (reqParts.Length < 2)
            {
                return;
            }

            string method = reqParts[0].ToUpperInvariant();
            string target = reqParts[1].Trim();
            string httpVersion = reqParts.Length >= 3 ? reqParts[2].Trim() : "HTTP/1.1";

            if (method == "CONNECT")
            {
                await HandleConnectTunnelAsync(clientStream, target, token).ConfigureAwait(false);
            }
            else
            {
                await HandlePlainHttpForwardAsync(clientStream, method, target, httpVersion, lines, parsed.ExtraBytes, token).ConfigureAwait(false);
            }
        }

        private static async Task<HeaderReadResult> ReadHttpHeaderResultAsync(NetworkStream stream, CancellationToken token)
        {
            const int maxHeaderBytes = 65536;
            byte[] buf = new byte[4096];
            using (var ms = new MemoryStream(1024))
            {
                while (ms.Length < maxHeaderBytes && !token.IsCancellationRequested)
                {
                    int read = await ReadWithTimeoutAsync(stream, buf, 0, buf.Length, 15000, token).ConfigureAwait(false);
                    if (read <= 0)
                    {
                        return null;
                    }
                    ms.Write(buf, 0, read);
                    byte[] raw = ms.GetBuffer();
                    int len = (int)ms.Length;
                    int endIdx = FindHeaderEnd(raw, len);
                    if (endIdx >= 0)
                    {
                        int headerLen = endIdx + 4;
                        byte[] header = new byte[headerLen];
                        Buffer.BlockCopy(raw, 0, header, 0, headerLen);
                        int extraLen = len - headerLen;
                        byte[] extra = extraLen > 0 ? new byte[extraLen] : new byte[0];
                        if (extraLen > 0)
                        {
                            Buffer.BlockCopy(raw, headerLen, extra, 0, extraLen);
                        }
                        return new HeaderReadResult(header, extra);
                    }
                }
            }
            return null;
        }

        private static int FindHeaderEnd(byte[] data, int length)
        {
            int limit = length - 3;
            for (int i = 0; i < limit; i++)
            {
                if (data[i] == 13 && data[i + 1] == 10 && data[i + 2] == 13 && data[i + 3] == 10)
                {
                    return i;
                }
            }
            return -1;
        }

        private async Task HandleConnectTunnelAsync(NetworkStream clientStream, string authority, CancellationToken token)
        {
            string host;
            int port;
            if (!TryParseHostPort(authority, 443, out host, out port))
            {
                await WriteAsciiAsync(clientStream, "HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n", token).ConfigureAwait(false);
                return;
            }

            TcpClient remote = await ConnectViaPhysicalLanAsync(host, port, 10000, token).ConfigureAwait(false);
            if (remote == null)
            {
                await WriteAsciiAsync(clientStream, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n", token).ConfigureAwait(false);
                return;
            }

            try
            {
                remote.NoDelay = true;
                await WriteAsciiAsync(clientStream, "HTTP/1.1 200 Connection Established\r\nProxy-Agent: HuahuaDirectLanBridge\r\n\r\n", token).ConfigureAwait(false);
                NetworkStream remoteStream = remote.GetStream();
                await PumpBidirectionalAsync(clientStream, remoteStream, token).ConfigureAwait(false);
            }
            finally
            {
                SafeCloseClient(remote);
            }
        }

        private async Task HandlePlainHttpForwardAsync(
            NetworkStream clientStream,
            string method,
            string rawTarget,
            string httpVersion,
            string[] lines,
            byte[] extraBytes,
            CancellationToken token)
        {
            string host = "";
            int port = 80;
            string pathAndQuery = "/";

            Uri targetUri;
            if (Uri.TryCreate(rawTarget, UriKind.Absolute, out targetUri) && !string.IsNullOrEmpty(targetUri.Host))
            {
                host = targetUri.Host;
                port = targetUri.Port > 0 ? targetUri.Port : 80;
                pathAndQuery = string.IsNullOrEmpty(targetUri.PathAndQuery) ? "/" : targetUri.PathAndQuery;
            }
            else
            {
                pathAndQuery = string.IsNullOrEmpty(rawTarget) ? "/" : rawTarget;
                for (int i = 1; i < lines.Length; i++)
                {
                    string ln = lines[i];
                    if (ln.StartsWith("Host:", StringComparison.OrdinalIgnoreCase))
                    {
                        string hv = ln.Substring(5).Trim();
                        TryParseHostPort(hv, 80, out host, out port);
                        break;
                    }
                }
            }

            if (string.IsNullOrWhiteSpace(host))
            {
                await WriteAsciiAsync(clientStream, "HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n", token).ConfigureAwait(false);
                return;
            }

            TcpClient remote = await ConnectViaPhysicalLanAsync(host, port, 10000, token).ConfigureAwait(false);
            if (remote == null)
            {
                await WriteAsciiAsync(clientStream, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n", token).ConfigureAwait(false);
                return;
            }

            try
            {
                remote.NoDelay = true;
                NetworkStream remoteStream = remote.GetStream();

                var sb = new StringBuilder();
                sb.Append(method).Append(' ').Append(pathAndQuery).Append(' ').Append(httpVersion).Append("\r\n");
                bool hasHostHeader = false;
                for (int i = 1; i < lines.Length; i++)
                {
                    string ln = lines[i];
                    if (string.IsNullOrEmpty(ln)) continue;
                    if (ln.StartsWith("Proxy-Connection:", StringComparison.OrdinalIgnoreCase) ||
                        ln.StartsWith("Proxy-Authorization:", StringComparison.OrdinalIgnoreCase))
                    {
                        continue;
                    }
                    if (ln.StartsWith("Host:", StringComparison.OrdinalIgnoreCase))
                    {
                        hasHostHeader = true;
                    }
                    sb.Append(ln).Append("\r\n");
                }
                if (!hasHostHeader)
                {
                    sb.Append("Host: ").Append(port == 80 ? host : (host + ":" + port)).Append("\r\n");
                }
                sb.Append("\r\n");

                byte[] rewrittenHeader = Encoding.ASCII.GetBytes(sb.ToString());
                await remoteStream.WriteAsync(rewrittenHeader, 0, rewrittenHeader.Length, token).ConfigureAwait(false);
                if (extraBytes != null && extraBytes.Length > 0)
                {
                    await remoteStream.WriteAsync(extraBytes, 0, extraBytes.Length, token).ConfigureAwait(false);
                }

                await PumpBidirectionalAsync(clientStream, remoteStream, token).ConfigureAwait(false);
            }
            finally
            {
                SafeCloseClient(remote);
            }
        }

        private async Task<TcpClient> ConnectViaPhysicalLanAsync(string host, int port, int timeoutMs, CancellationToken token)
        {
            string lower = (host ?? "").Trim().ToLowerInvariant();
            if (lower == "localhost" || lower == "127.0.0.1" || lower == "::1")
            {
                return await ConnectTcpWithTimeoutAsync(null, 0, IPAddress.Loopback, port, timeoutMs, token).ConfigureAwait(false);
            }

            PhysicalLanInfo lan = activeLan ?? DiscoverPhysicalLan(false);
            if (lan == null)
            {
                return null;
            }

            IPAddress[] ips = await ResolveHostViaPhysicalLanAsync(host, lan, token).ConfigureAwait(false);
            if (ips == null || ips.Length == 0)
            {
                return null;
            }

            for (int i = 0; i < ips.Length; i++)
            {
                TcpClient conn = await ConnectTcpWithTimeoutAsync(lan.LocalIp, lan.InterfaceIndex, ips[i], port, timeoutMs, token).ConfigureAwait(false);
                if (conn != null)
                {
                    return conn;
                }
            }
            return null;
        }

        private static async Task PumpBidirectionalAsync(NetworkStream a, NetworkStream b, CancellationToken token)
        {
            using (var linkCts = CancellationTokenSource.CreateLinkedTokenSource(token))
            {
                Task t1 = CopyStreamSafeAsync(a, b, linkCts.Token);
                Task t2 = CopyStreamSafeAsync(b, a, linkCts.Token);
                await Task.WhenAny(t1, t2).ConfigureAwait(false);
                try { linkCts.Cancel(); } catch { }
            }
        }

        private static async Task CopyStreamSafeAsync(Stream src, Stream dst, CancellationToken token)
        {
            try
            {
                await src.CopyToAsync(dst, 32768, token).ConfigureAwait(false);
            }
            catch
            {
            }
        }

        private static async Task WriteAsciiAsync(NetworkStream stream, string text, CancellationToken token)
        {
            try
            {
                byte[] bytes = Encoding.ASCII.GetBytes(text);
                await stream.WriteAsync(bytes, 0, bytes.Length, token).ConfigureAwait(false);
            }
            catch
            {
            }
        }

        private static async Task<int> ReadWithTimeoutAsync(NetworkStream stream, byte[] buffer, int offset, int count, int timeoutMs, CancellationToken token)
        {
            Task<int> readTask = stream.ReadAsync(buffer, offset, count, token);
            Task delayTask = Task.Delay(timeoutMs, token);
            Task finished = await Task.WhenAny(readTask, delayTask).ConfigureAwait(false);
            if (finished != readTask)
            {
                ObserveBackgroundFault(readTask);
                return 0;
            }
            return await readTask.ConfigureAwait(false);
        }

        private static bool TryParseHostPort(string raw, int defaultPort, out string host, out int port)
        {
            host = "";
            port = defaultPort;
            if (string.IsNullOrWhiteSpace(raw)) return false;
            string s = raw.Trim();

            if (s.StartsWith("[", StringComparison.Ordinal))
            {
                int close = s.IndexOf(']');
                if (close <= 1) return false;
                host = s.Substring(1, close - 1);
                if (close + 1 < s.Length && s[close + 1] == ':')
                {
                    int p;
                    if (!int.TryParse(s.Substring(close + 2), out p) || p < 1 || p > 65535) return false;
                    port = p;
                }
                return !string.IsNullOrWhiteSpace(host);
            }

            int colon = s.LastIndexOf(':');
            if (colon > 0 && colon < s.Length - 1)
            {
                int p;
                if (int.TryParse(s.Substring(colon + 1), out p) && p >= 1 && p <= 65535)
                {
                    host = s.Substring(0, colon).Trim();
                    port = p;
                    return !string.IsNullOrWhiteSpace(host);
                }
            }

            host = s;
            port = defaultPort;
            return !string.IsNullOrWhiteSpace(host);
        }

        /// <summary>
        /// Ultra-fast (~1.5s max) probe testing whether default OS routing fails TLS handshake to testHost:443
        /// (e.g. Clash Meta TUN Fake-IP reset) while physical LAN direct succeeds.
        /// Returns true ONLY when default route fails AND physical LAN direct completes a valid TLS handshake.
        /// </summary>
        public static bool ProbeDirectBypassNeeded(string testHost)
        {
            try
            {
                return ProbeDirectBypassNeededAsync(testHost).GetAwaiter().GetResult();
            }
            catch
            {
                return false;
            }
        }

        public static async Task<bool> ProbeDirectBypassNeededAsync(string testHost)
        {
            string host = string.IsNullOrWhiteSpace(testHost) ? "w2.831xz.com" : testHost.Trim();

            // 1. Test default system route first (1.4s budget). If normal route works, zero extra overhead!
            bool defaultOk = await ProbeDefaultTlsAsync(host, 443, 1400).ConfigureAwait(false);
            if (defaultOk)
            {
                return false;
            }

            // 2. Default route failed (likely TUN Fake-IP TLS reset) -> test physical LAN direct route!
            PhysicalLanInfo lan = DiscoverPhysicalLan(true);
            if (lan == null)
            {
                return false;
            }

            bool physicalOk = await ProbePhysicalLanTlsAsync(host, 443, lan, 1800).ConfigureAwait(false);
            return physicalOk;
        }

        private static async Task<bool> ProbeDefaultTlsAsync(string host, int port, int timeoutMs)
        {
            TcpClient tcp = null;
            try
            {
                tcp = new TcpClient();
                Task connectTask = tcp.ConnectAsync(host, port);
                Task finished = await Task.WhenAny(connectTask, Task.Delay(timeoutMs)).ConfigureAwait(false);
                if (finished != connectTask)
                {
                    SafeCloseClient(tcp);
                    ObserveBackgroundFault(connectTask);
                    return false;
                }
                await connectTask.ConfigureAwait(false);

                using (var ssl = new SslStream(tcp.GetStream(), false))
                {
                    Task authTask = ssl.AuthenticateAsClientAsync(host, null, SslProtocols.Tls12, false);
                    Task authDone = await Task.WhenAny(authTask, Task.Delay(timeoutMs)).ConfigureAwait(false);
                    if (authDone != authTask)
                    {
                        SafeCloseClient(tcp);
                        ObserveBackgroundFault(authTask);
                        return false;
                    }
                    await authTask.ConfigureAwait(false);
                    return ssl.IsAuthenticated;
                }
            }
            catch
            {
                return false;
            }
            finally
            {
                SafeCloseClient(tcp);
            }
        }

        private static async Task<bool> ProbePhysicalLanTlsAsync(string host, int port, PhysicalLanInfo lan, int timeoutMs)
        {
            using (var probeCts = new CancellationTokenSource(timeoutMs))
            {
                IPAddress[] ips = await ResolveHostViaPhysicalLanAsync(host, lan, probeCts.Token).ConfigureAwait(false);
                if (ips == null || ips.Length == 0)
                {
                    return false;
                }

                for (int i = 0; i < ips.Length; i++)
                {
                    TcpClient tcp = await ConnectTcpWithTimeoutAsync(lan.LocalIp, lan.InterfaceIndex, ips[i], port, timeoutMs, probeCts.Token).ConfigureAwait(false);
                    if (tcp == null) continue;
                    try
                    {
                        using (var ssl = new SslStream(tcp.GetStream(), false))
                        {
                            Task authTask = ssl.AuthenticateAsClientAsync(host, null, SslProtocols.Tls12, false);
                            Task authDone = await Task.WhenAny(authTask, Task.Delay(timeoutMs)).ConfigureAwait(false);
                            if (authDone != authTask)
                            {
                                SafeCloseClient(tcp);
                                ObserveBackgroundFault(authTask);
                                continue;
                            }
                            await authTask.ConfigureAwait(false);
                            if (ssl.IsAuthenticated)
                            {
                                return true;
                            }
                        }
                    }
                    catch
                    {
                    }
                    finally
                    {
                        SafeCloseClient(tcp);
                    }
                }
            }
            return false;
        }

        /// <summary>
        /// Enumerates local active non-TUN physical IPv4 adapters and their real DNS servers
        /// using .NET Framework 4.8 NetworkInterface APIs (zero external dependencies).
        /// </summary>
        public static PhysicalLanInfo DiscoverPhysicalLan(bool forceRefresh)
        {
            lock (LanCacheSync)
            {
                if (!forceRefresh && cachedLanInfo != null && DateTime.UtcNow < cachedLanExpiryUtc)
                {
                    return cachedLanInfo;
                }
            }

            PhysicalLanInfo discovered = DiscoverPhysicalLanUncached();
            lock (LanCacheSync)
            {
                cachedLanInfo = discovered;
                cachedLanExpiryUtc = DateTime.UtcNow.AddSeconds(60);
            }
            return discovered;
        }

        private static PhysicalLanInfo DiscoverPhysicalLanUncached()
        {
            NetworkInterface[] interfaces;
            try
            {
                interfaces = NetworkInterface.GetAllNetworkInterfaces();
            }
            catch
            {
                return null;
            }

            var candidates = new List<AdapterCandidate>();
            for (int i = 0; i < interfaces.Length; i++)
            {
                NetworkInterface ni = interfaces[i];
                if (ni == null) continue;
                if (ni.OperationalStatus != OperationalStatus.Up) continue;
                if (ni.NetworkInterfaceType == NetworkInterfaceType.Loopback ||
                    ni.NetworkInterfaceType == NetworkInterfaceType.Tunnel)
                {
                    continue;
                }
                if (IsExcludedAdapter(ni.Name) || IsExcludedAdapter(ni.Description))
                {
                    continue;
                }

                IPInterfaceProperties ipProps;
                try
                {
                    ipProps = ni.GetIPProperties();
                }
                catch
                {
                    continue;
                }
                if (ipProps == null) continue;

                int ifIndex = 0;
                try
                {
                    IPv4InterfaceProperties v4Props = ipProps.GetIPv4Properties();
                    if (v4Props != null) ifIndex = v4Props.Index;
                }
                catch
                {
                }

                var gateways = new List<IPAddress>();
                if (ipProps.GatewayAddresses != null)
                {
                    foreach (GatewayIPAddressInformation gw in ipProps.GatewayAddresses)
                    {
                        if (gw != null && gw.Address != null && gw.Address.AddressFamily == AddressFamily.InterNetwork &&
                            !IsExcludedVirtualIp(gw.Address))
                        {
                            gateways.Add(gw.Address);
                        }
                    }
                }

                bool virtualMac = IsVirtualMac(ni.GetPhysicalAddress());
                if (virtualMac && gateways.Count == 0)
                {
                    continue;
                }

                var dnsList = new List<IPAddress>();
                var dnsSeen = new HashSet<string>(StringComparer.Ordinal);
                Action<IPAddress> addDns = delegate(IPAddress addr)
                {
                    if (addr == null || addr.AddressFamily != AddressFamily.InterNetwork) return;
                    if (IsExcludedVirtualIp(addr)) return;
                    string s = addr.ToString();
                    if (dnsSeen.Add(s))
                    {
                        dnsList.Add(addr);
                    }
                };

                if (ipProps.DnsAddresses != null)
                {
                    foreach (IPAddress d in ipProps.DnsAddresses)
                    {
                        addDns(d);
                    }
                }
                foreach (IPAddress g in gateways)
                {
                    addDns(g);
                }

                if (ipProps.UnicastAddresses == null) continue;
                foreach (UnicastIPAddressInformation ua in ipProps.UnicastAddresses)
                {
                    if (ua == null || ua.Address == null || ua.Address.AddressFamily != AddressFamily.InterNetwork) continue;
                    IPAddress localIp = ua.Address;
                    if (IsExcludedVirtualIp(localIp)) continue;

                    var localDns = new List<IPAddress>(dnsList);
                    if (gateways.Count == 0 && IsPrivateLanIp(localIp))
                    {
                        byte[] b = localIp.GetAddressBytes();
                        IPAddress guessGw = new IPAddress(new byte[] { b[0], b[1], b[2], 1 });
                        if (!guessGw.Equals(localIp) && !dnsSeen.Contains(guessGw.ToString()))
                        {
                            localDns.Add(guessGw);
                        }
                    }
                    for (int p = 0; p < FallbackPublicDns.Length; p++)
                    {
                        if (!dnsSeen.Contains(FallbackPublicDns[p].ToString()))
                        {
                            localDns.Add(FallbackPublicDns[p]);
                        }
                    }

                    int score = 0;
                    if (gateways.Count > 0) score += 100;
                    if (ipProps.DnsAddresses != null && dnsList.Count > gateways.Count) score += 40;
                    if (ni.NetworkInterfaceType == NetworkInterfaceType.Ethernet ||
                        ni.NetworkInterfaceType == NetworkInterfaceType.GigabitEthernet ||
                        ni.NetworkInterfaceType == NetworkInterfaceType.Wireless80211)
                    {
                        score += 25;
                    }
                    if (IsPrivateLanIp(localIp)) score += 10;

                    var info = new PhysicalLanInfo(
                        localIp,
                        ifIndex,
                        ni.Name,
                        ni.Description,
                        gateways.Count > 0 ? gateways[0] : null,
                        localDns.ToArray());
                    candidates.Add(new AdapterCandidate(info, score));
                }
            }

            if (candidates.Count == 0)
            {
                return null;
            }

            candidates.Sort(delegate(AdapterCandidate a, AdapterCandidate b)
            {
                int cmp = b.Score.CompareTo(a.Score);
                if (cmp != 0) return cmp;
                return a.Info.InterfaceIndex.CompareTo(b.Info.InterfaceIndex);
            });
            return candidates[0].Info;
        }

        private static bool IsExcludedAdapter(string text)
        {
            if (string.IsNullOrWhiteSpace(text)) return false;
            string lower = text.Trim().ToLowerInvariant();
            for (int i = 0; i < ExcludedKeywords.Length; i++)
            {
                if (lower.IndexOf(ExcludedKeywords[i], StringComparison.Ordinal) >= 0)
                {
                    return true;
                }
            }
            return false;
        }

        private static bool IsVirtualMac(PhysicalAddress mac)
        {
            if (mac == null) return false;
            byte[] b = mac.GetAddressBytes();
            if (b == null || b.Length < 3) return false;
            if (b[0] == 0x00 && b[1] == 0x15 && b[2] == 0x5D) return true; // Hyper-V
            if (b[0] == 0x00 && ((b[1] == 0x50 && b[2] == 0x56) || (b[1] == 0x0C && b[2] == 0x29) || (b[1] == 0x05 && b[2] == 0x69))) return true; // VMware
            if (b[0] == 0x08 && b[1] == 0x00 && b[2] == 0x27) return true; // VirtualBox
            return false;
        }

        private static bool IsExcludedVirtualIp(IPAddress ip)
        {
            if (ip == null || ip.AddressFamily != AddressFamily.InterNetwork) return true;
            byte[] b = ip.GetAddressBytes();
            if (b == null || b.Length != 4) return true;
            if (b[0] == 0 || b[0] == 127) return true;                       // 0.0.0.0/8, 127.0.0.0/8
            if (b[0] == 169 && b[1] == 254) return true;                     // 169.254.0.0/16 APIPA
            if (b[0] == 198 && (b[1] == 18 || b[1] == 19)) return true;      // 198.18.0.0/15 Clash Meta TUN Fake-IP
            if (b[0] == 100 && b[1] >= 64 && b[1] <= 127) return true;       // 100.64.0.0/10 Tailscale / CGNAT
            if (b[0] >= 224) return true;                                    // Multicast / reserved
            return false;
        }

        private static bool IsFakeIp(IPAddress ip)
        {
            if (ip == null || ip.AddressFamily != AddressFamily.InterNetwork) return false;
            byte[] b = ip.GetAddressBytes();
            return b != null && b.Length == 4 && b[0] == 198 && (b[1] == 18 || b[1] == 19);
        }

        private static bool IsPrivateLanIp(IPAddress ip)
        {
            if (ip == null || ip.AddressFamily != AddressFamily.InterNetwork) return false;
            byte[] b = ip.GetAddressBytes();
            if (b == null || b.Length != 4) return false;
            if (b[0] == 192 && b[1] == 168) return true;
            if (b[0] == 10) return true;
            if (b[0] == 172 && b[1] >= 16 && b[1] <= 31) return true;
            return false;
        }

        private static void TryBindUnicastInterface(Socket socket, int ifIndex)
        {
            if (socket == null || ifIndex <= 0) return;
            try
            {
                // Windows Winsock IP_UNICAST_IF (31) expects a 4-byte interface index in network byte order.
                byte[] optVal = BitConverter.GetBytes(IPAddress.HostToNetworkOrder(ifIndex));
                socket.SetSocketOption(SocketOptionLevel.IP, (SocketOptionName)31, optVal);
            }
            catch
            {
            }
        }

        private static async Task<TcpClient> ConnectTcpWithTimeoutAsync(
            IPAddress localBindIp,
            int ifIndex,
            IPAddress remoteIp,
            int port,
            int timeoutMs,
            CancellationToken token)
        {
            TcpClient tcp = null;
            try
            {
                tcp = localBindIp != null
                    ? new TcpClient(new IPEndPoint(localBindIp, 0))
                    : new TcpClient(AddressFamily.InterNetwork);
                if (ifIndex > 0)
                {
                    TryBindUnicastInterface(tcp.Client, ifIndex);
                }

                Task connectTask = tcp.ConnectAsync(remoteIp, port);
                Task delayTask = Task.Delay(timeoutMs, token);
                Task finished = await Task.WhenAny(connectTask, delayTask).ConfigureAwait(false);
                if (finished != connectTask)
                {
                    SafeCloseClient(tcp);
                    ObserveBackgroundFault(connectTask);
                    return null;
                }
                await connectTask.ConfigureAwait(false);
                return tcp;
            }
            catch
            {
                SafeCloseClient(tcp);
                return null;
            }
        }

        /// <summary>
        /// Resolves IPv4 A records using RFC 1035 UDP:53 packets strictly bound to the physical LAN NIC,
        /// filtering out 198.18.0.0/15 Fake-IPs and caching valid results for 5 minutes.
        /// </summary>
        public static async Task<IPAddress[]> ResolveHostViaPhysicalLanAsync(string host, PhysicalLanInfo lan, CancellationToken token)
        {
            string cleanHost = (host ?? "").Trim().TrimEnd('.').ToLowerInvariant();
            if (string.IsNullOrEmpty(cleanHost))
            {
                return new IPAddress[0];
            }

            IPAddress literalIp;
            if (IPAddress.TryParse(cleanHost, out literalIp))
            {
                if (IsFakeIp(literalIp))
                {
                    return new IPAddress[0];
                }
                return new[] { literalIp };
            }

            DnsCacheEntry cached;
            if (DnsCache.TryGetValue(cleanHost, out cached) && cached != null && DateTime.UtcNow < cached.ExpiresUtc && cached.Addresses.Length > 0)
            {
                return cached.Addresses;
            }

            if (lan == null || lan.DnsServers == null || lan.DnsServers.Length == 0)
            {
                return new IPAddress[0];
            }

            for (int i = 0; i < lan.DnsServers.Length; i++)
            {
                if (token.IsCancellationRequested) break;
                IPAddress[] resolved = await QueryDnsARecordAsync(lan, lan.DnsServers[i], cleanHost, 1800, token).ConfigureAwait(false);
                if (resolved != null && resolved.Length > 0)
                {
                    DnsCache[cleanHost] = new DnsCacheEntry(resolved, DateTime.UtcNow.AddMinutes(5));
                    return resolved;
                }
            }
            return new IPAddress[0];
        }

        private static async Task<IPAddress[]> QueryDnsARecordAsync(
            PhysicalLanInfo lan,
            IPAddress dnsServer,
            string host,
            int timeoutMs,
            CancellationToken token)
        {
            ushort txId;
            byte[] queryPacket = BuildDnsAQueryPacket(host, out txId);
            if (queryPacket == null) return new IPAddress[0];

            UdpClient udp = null;
            try
            {
                udp = new UdpClient(new IPEndPoint(lan.LocalIp, 0));
                TryBindUnicastInterface(udp.Client, lan.InterfaceIndex);
                udp.Connect(new IPEndPoint(dnsServer, 53));

                await udp.SendAsync(queryPacket, queryPacket.Length).ConfigureAwait(false);

                Task<UdpReceiveResult> recvTask = udp.ReceiveAsync();
                Task delayTask = Task.Delay(timeoutMs, token);
                Task finished = await Task.WhenAny(recvTask, delayTask).ConfigureAwait(false);
                if (finished != recvTask)
                {
                    try { udp.Close(); } catch { }
                    ObserveBackgroundFault(recvTask);
                    return new IPAddress[0];
                }

                UdpReceiveResult result = await recvTask.ConfigureAwait(false);
                return ParseDnsAResponse(txId, result.Buffer);
            }
            catch
            {
                return new IPAddress[0];
            }
            finally
            {
                if (udp != null)
                {
                    try { udp.Close(); } catch { }
                }
            }
        }

        private static byte[] BuildDnsAQueryPacket(string host, out ushort txId)
        {
            byte[] idBytes = new byte[2];
            using (var rng = new RNGCryptoServiceProvider())
            {
                rng.GetBytes(idBytes);
            }
            txId = (ushort)((idBytes[0] << 8) | idBytes[1]);

            string[] labels = host.Split('.');
            if (labels.Length == 0) return null;

            using (var ms = new MemoryStream(64))
            {
                ms.WriteByte(idBytes[0]);
                ms.WriteByte(idBytes[1]);
                ms.WriteByte(0x01); // Standard query, Recursion Desired (RD=1)
                ms.WriteByte(0x00);
                ms.WriteByte(0x00);
                ms.WriteByte(0x01); // QDCOUNT = 1
                ms.WriteByte(0x00);
                ms.WriteByte(0x00); // ANCOUNT = 0
                ms.WriteByte(0x00);
                ms.WriteByte(0x00); // NSCOUNT = 0
                ms.WriteByte(0x00);
                ms.WriteByte(0x00); // ARCOUNT = 0

                for (int i = 0; i < labels.Length; i++)
                {
                    string lbl = labels[i];
                    if (string.IsNullOrEmpty(lbl) || lbl.Length > 63) return null;
                    byte[] lb = Encoding.ASCII.GetBytes(lbl);
                    ms.WriteByte((byte)lb.Length);
                    ms.Write(lb, 0, lb.Length);
                }
                ms.WriteByte(0x00); // Root terminator
                ms.WriteByte(0x00);
                ms.WriteByte(0x01); // QTYPE = A (1)
                ms.WriteByte(0x00);
                ms.WriteByte(0x01); // QCLASS = IN (1)
                return ms.ToArray();
            }
        }

        private static int SkipDnsName(byte[] pkt, int offset)
        {
            if (pkt == null || offset < 0 || offset >= pkt.Length) return -1;
            int guard = 0;
            while (offset < pkt.Length && guard < 128)
            {
                int len = pkt[offset];
                if (len == 0)
                {
                    return offset + 1;
                }
                if ((len & 0xC0) == 0xC0)
                {
                    return (offset + 1 < pkt.Length) ? (offset + 2) : -1;
                }
                if ((len & 0xC0) != 0)
                {
                    return -1;
                }
                offset += 1 + len;
                guard++;
            }
            return -1;
        }

        private static IPAddress[] ParseDnsAResponse(ushort expectedTxId, byte[] pkt)
        {
            if (pkt == null || pkt.Length < 12) return new IPAddress[0];
            ushort txId = (ushort)((pkt[0] << 8) | pkt[1]);
            if (txId != expectedTxId) return new IPAddress[0];

            ushort flags = (ushort)((pkt[2] << 8) | pkt[3]);
            if ((flags & 0x8000) == 0) return new IPAddress[0]; // Not a response
            if ((flags & 0x000F) != 0) return new IPAddress[0]; // Non-zero RCODE

            int qdCount = (pkt[4] << 8) | pkt[5];
            int anCount = (pkt[6] << 8) | pkt[7];

            int offset = 12;
            for (int i = 0; i < qdCount; i++)
            {
                offset = SkipDnsName(pkt, offset);
                if (offset < 0 || offset + 4 > pkt.Length) return new IPAddress[0];
                offset += 4;
            }

            var ips = new List<IPAddress>();
            var seen = new HashSet<string>(StringComparer.Ordinal);
            for (int i = 0; i < anCount; i++)
            {
                offset = SkipDnsName(pkt, offset);
                if (offset < 0 || offset + 10 > pkt.Length) break;

                int rrType = (pkt[offset] << 8) | pkt[offset + 1];
                int rrClass = (pkt[offset + 2] << 8) | pkt[offset + 3];
                int rdLen = (pkt[offset + 8] << 8) | pkt[offset + 9];
                offset += 10;
                if (offset + rdLen > pkt.Length) break;

                if (rrType == 1 && rrClass == 1 && rdLen == 4)
                {
                    IPAddress ip = new IPAddress(new byte[] { pkt[offset], pkt[offset + 1], pkt[offset + 2], pkt[offset + 3] });
                    if (!IsExcludedVirtualIp(ip) && seen.Add(ip.ToString()))
                    {
                        ips.Add(ip);
                    }
                }
                offset += rdLen;
            }
            return ips.ToArray();
        }

        private static void SafeCloseClient(TcpClient client)
        {
            if (client == null) return;
            try { client.Close(); } catch { }
        }

        private static void ObserveBackgroundFault(Task task)
        {
            if (task == null) return;
            task.ContinueWith(
                delegate(Task t)
                {
                    AggregateException ignored = t.Exception;
                    if (ignored != null) { }
                },
                TaskContinuationOptions.OnlyOnFaulted);
        }

        public void Dispose()
        {
            TcpListener listenerToStop;
            CancellationTokenSource ctsToCancel;
            lock (stateLock)
            {
                if (disposed) return;
                disposed = true;
                started = false;
                Port = 0;
                listenerToStop = listener;
                listener = null;
                ctsToCancel = cts;
                cts = null;
            }

            if (ctsToCancel != null)
            {
                try { ctsToCancel.Cancel(); } catch { }
                try { ctsToCancel.Dispose(); } catch { }
            }
            if (listenerToStop != null)
            {
                try { listenerToStop.Stop(); } catch { }
            }
            foreach (KeyValuePair<TcpClient, byte> kv in activeClients)
            {
                SafeCloseClient(kv.Key);
            }
            activeClients.Clear();
        }
    }
}
