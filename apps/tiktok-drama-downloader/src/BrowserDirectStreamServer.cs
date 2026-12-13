using System;
using System.Collections.Concurrent;
using System.Diagnostics;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    /// <summary>
    /// High-throughput 127.0.0.1 binary pipe server so the Browser ITSELF (Chrome / Edge / Built-in Chromium)
    /// downloads TikTok media streams directly via its own QUIC/HTTP2 + VPN/Proxy network stack and pipes
    /// raw binary chunks straight to local disk at 20-60 MB/s with zero Base64 overhead.
    /// </summary>
    internal sealed class BrowserDirectStreamServer : IDisposable
    {
        private sealed class ActivePipeSession : IDisposable
        {
            public string TargetFilePath = "";
            public FileStream Stream;
            public long BytesWritten;
            public long? TotalBytes;
            public Stopwatch SpeedWatch = Stopwatch.StartNew();
            public long WindowBytes;
            public long LastReportMs;
            public double CurrentSpeed;
            public Action<long, long?, double> OnProgress;
            public readonly object WriteLock = new object();

            public void Dispose()
            {
                try { Stream?.Dispose(); } catch { }
                Stream = null;
            }
        }

        private readonly TcpListener _listener;
        private readonly CancellationTokenSource _cts = new CancellationTokenSource();
        private readonly ConcurrentDictionary<string, ActivePipeSession> _sessions =
            new ConcurrentDictionary<string, ActivePipeSession>(StringComparer.Ordinal);

        public int Port { get; }

        public BrowserDirectStreamServer()
        {
            _listener = new TcpListener(IPAddress.Loopback, 0);
            _listener.Start();
            Port = ((IPEndPoint)_listener.LocalEndpoint).Port;
            Task.Run(() => AcceptLoopAsync(_cts.Token));
        }

        public string RegisterPipeTarget(string targetFilePath, Action<long, long?, double> onProgress)
        {
            string token = Guid.NewGuid().ToString("N");
            string dir = Path.GetDirectoryName(targetFilePath);
            if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
            if (File.Exists(targetFilePath)) File.Delete(targetFilePath);

            var session = new ActivePipeSession
            {
                TargetFilePath = targetFilePath,
                Stream = new FileStream(targetFilePath, FileMode.CreateNew, FileAccess.Write, FileShare.None, 131072),
                OnProgress = onProgress
            };
            _sessions[token] = session;
            return token;
        }

        public long CompleteAndClosePipe(string token)
        {
            if (_sessions.TryRemove(token, out ActivePipeSession session) && session != null)
            {
                lock (session.WriteLock)
                {
                    try { session.Stream?.Flush(); } catch { }
                    long total = session.BytesWritten;
                    session.Dispose();
                    return total;
                }
            }
            return 0;
        }

        public void AbortPipe(string token)
        {
            if (_sessions.TryRemove(token, out ActivePipeSession session) && session != null)
            {
                string fp = session.TargetFilePath;
                lock (session.WriteLock)
                {
                    session.Dispose();
                }
                try { if (!string.IsNullOrEmpty(fp) && File.Exists(fp)) File.Delete(fp); } catch { }
            }
        }

        public string BuildPipeEndpoint(string token)
        {
            return string.Format("http://127.0.0.1:{0}/pipe/{1}", Port, token);
        }

        private async Task AcceptLoopAsync(CancellationToken ct)
        {
            while (!ct.IsCancellationRequested)
            {
                TcpClient client = null;
                try
                {
                    client = await _listener.AcceptTcpClientAsync().ConfigureAwait(false);
                    client.NoDelay = true;
                    _ = Task.Run(() => HandleClientAsync(client));
                }
                catch
                {
                    try { client?.Close(); } catch { }
                    if (ct.IsCancellationRequested) break;
                }
            }
        }

        private async Task HandleClientAsync(TcpClient client)
        {
            using (client)
            {
                client.ReceiveBufferSize = 262144;
                client.ReceiveTimeout = 30000;
                client.SendTimeout = 15000;
                using (NetworkStream ns = client.GetStream())
                {
                    try
                    {
                        byte[] headerBuf = new byte[8192];
                        int headerLen = 0;
                        int headerEndIdx = -1;

                        while (headerLen < headerBuf.Length)
                        {
                            int n = await ns.ReadAsync(headerBuf, headerLen, headerBuf.Length - headerLen).ConfigureAwait(false);
                            if (n <= 0) return;
                            headerLen += n;
                            headerEndIdx = FindHeaderEnd(headerBuf, headerLen);
                            if (headerEndIdx >= 0) break;
                        }
                        if (headerEndIdx < 0) return;

                        string headerStr = Encoding.ASCII.GetString(headerBuf, 0, headerEndIdx);
                        string[] lines = headerStr.Split(new[] { "\r\n" }, StringSplitOptions.RemoveEmptyEntries);
                        if (lines.Length == 0) return;

                        string[] reqLine = lines[0].Split(' ');
                        if (reqLine.Length < 2) return;
                        string method = reqLine[0].Trim().ToUpperInvariant();
                        string rawUrl = reqLine[1].Trim();

                        if (method == "OPTIONS")
                        {
                            await SendCorsStatusAsync(ns, 204, "No Content").ConfigureAwait(false);
                            return;
                        }

                        long contentLength = 0;
                        long? totalMediaSize = null;
                        for (int i = 1; i < lines.Length; i++)
                        {
                            int c = lines[i].IndexOf(':');
                            if (c <= 0) continue;
                            string k = lines[i].Substring(0, c).Trim();
                            string v = lines[i].Substring(c + 1).Trim();
                            if (k.Equals("Content-Length", StringComparison.OrdinalIgnoreCase))
                                long.TryParse(v, out contentLength);
                            else if (k.Equals("X-Media-Total", StringComparison.OrdinalIgnoreCase))
                            {
                                if (long.TryParse(v, out long tot) && tot > 0) totalMediaSize = tot;
                            }
                        }

                        // Parse /pipe/{token}?total=...
                        string pathOnly = rawUrl;
                        int qIdx = rawUrl.IndexOf('?');
                        if (qIdx >= 0)
                        {
                            pathOnly = rawUrl.Substring(0, qIdx);
                            string qs = rawUrl.Substring(qIdx + 1);
                            foreach (string part in qs.Split('&'))
                            {
                                if (part.StartsWith("total=", StringComparison.OrdinalIgnoreCase))
                                {
                                    if (long.TryParse(part.Substring(6), out long qTot) && qTot > 0)
                                        totalMediaSize = qTot;
                                }
                            }
                        }

                        const string prefix = "/pipe/";
                        if (method != "POST" || !pathOnly.StartsWith(prefix, StringComparison.Ordinal))
                        {
                            await SendCorsStatusAsync(ns, 404, "Not Found").ConfigureAwait(false);
                            return;
                        }

                        string token = pathOnly.Substring(prefix.Length).Trim('/');
                        if (!_sessions.TryGetValue(token, out ActivePipeSession session) || session == null)
                        {
                            await SendCorsStatusAsync(ns, 410, "Gone").ConfigureAwait(false);
                            return;
                        }

                        if (totalMediaSize.HasValue) session.TotalBytes = totalMediaSize.Value;

                        int bodyStart = headerEndIdx + 4;
                        int alreadyReadBody = headerLen - bodyStart;
                        long remaining = contentLength - alreadyReadBody;

                        if (alreadyReadBody > 0)
                        {
                            WriteChunkToSession(session, headerBuf, bodyStart, alreadyReadBody);
                        }

                        byte[] chunkBuf = new byte[131072];
                        while (remaining > 0)
                        {
                            int toRead = (int)Math.Min(chunkBuf.Length, remaining);
                            int r = await ns.ReadAsync(chunkBuf, 0, toRead).ConfigureAwait(false);
                            if (r <= 0) break;
                            remaining -= r;
                            WriteChunkToSession(session, chunkBuf, 0, r);
                        }

                        await SendCorsStatusAsync(ns, 200, "OK").ConfigureAwait(false);
                    }
                    catch { }
                }
            }
        }

        private static void WriteChunkToSession(ActivePipeSession session, byte[] buffer, int offset, int count)
        {
            if (count <= 0) return;
            Action<long, long?, double> cb = null;
            long writtenNow;
            long? totalNow;
            double speedNow;
            bool shouldReport = false;

            lock (session.WriteLock)
            {
                if (session.Stream == null) return;
                if (session.BytesWritten + count > TikTokEngine.MaxEpisodeBytes)
                    throw new InvalidOperationException("媒体体积超出上限");

                session.Stream.Write(buffer, offset, count);
                session.BytesWritten += count;
                session.WindowBytes += count;

                long elapsed = session.SpeedWatch.ElapsedMilliseconds;
                if (elapsed - session.LastReportMs >= 160)
                {
                    double dt = (elapsed - session.LastReportMs) / 1000.0;
                    if (dt > 0.04)
                    {
                        session.CurrentSpeed = session.WindowBytes / dt;
                        session.WindowBytes = 0;
                    }
                    session.LastReportMs = elapsed;
                    shouldReport = true;
                }

                writtenNow = session.BytesWritten;
                totalNow = session.TotalBytes;
                speedNow = session.CurrentSpeed;
                cb = session.OnProgress;
            }

            if (shouldReport && cb != null)
            {
                try { cb(writtenNow, totalNow, speedNow); } catch { }
            }
        }

        private static int FindHeaderEnd(byte[] buf, int len)
        {
            for (int i = 0; i <= len - 4; i++)
            {
                if (buf[i] == '\r' && buf[i + 1] == '\n' && buf[i + 2] == '\r' && buf[i + 3] == '\n')
                    return i;
            }
            return -1;
        }

        private static async Task SendCorsStatusAsync(NetworkStream ns, int code, string text)
        {
            string resp = string.Format(
                "HTTP/1.1 {0} {1}\r\n" +
                "Access-Control-Allow-Origin: *\r\n" +
                "Access-Control-Allow-Methods: POST, OPTIONS\r\n" +
                "Access-Control-Allow-Headers: Content-Type, X-Media-Total\r\n" +
                "Access-Control-Allow-Private-Network: true\r\n" +
                "Cache-Control: no-store\r\n" +
                "Content-Length: 0\r\n" +
                "Connection: close\r\n\r\n",
                code, text);
            byte[] bytes = Encoding.ASCII.GetBytes(resp);
            await ns.WriteAsync(bytes, 0, bytes.Length).ConfigureAwait(false);
            await ns.FlushAsync().ConfigureAwait(false);
        }

        public void Dispose()
        {
            try { _cts.Cancel(); } catch { }
            try { _listener.Stop(); } catch { }
            foreach (var kv in _sessions)
            {
                AbortPipe(kv.Key);
            }
        }
    }
}
