using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    internal sealed class BridgeJobRequest
    {
        public string DramaId = "";
        public int EpisodeNumber;
        public string ItemId = "";
        public string Author = "";
        public double MinimumDuration;
        public List<string> ConsumedMediaKeys = new List<string>();
    }

    /// <summary>
    /// High-speed pipelined local bridge for Chrome / Edge extension
    /// (100% compatible with Yingce Canvas "AsrTools TikTok 本机连接 v1.4.1" AND upgraded v2.0 In-Browser Direct Pipe!).
    /// </summary>
    internal sealed class BrowserExtensionBridge : IDisposable
    {
        private readonly string _mode;
        private readonly string _route;
        private readonly string _nonce;
        private TcpListener _listener;
        private CancellationTokenSource _cts;
        private string _origin = "";
        private string _address = "";
        private bool _openedBrowser;
        private bool _connected;
        private volatile bool _supportsBrowserPipe;
        private volatile bool _done;
        private PendingBridgeJob _pending;
        private readonly ConcurrentDictionary<string, PendingPipeTask> _pipeTasks =
            new ConcurrentDictionary<string, PendingPipeTask>(StringComparer.Ordinal);
        private readonly TaskCompletionSource<bool> _releasedTcs =
            new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
        private readonly object _sync = new object();

        private sealed class PendingBridgeJob
        {
            public string Key = "";
            public BridgeJobRequest Request;
            public Action<string, string, bool> OnStatus;
            public TaskCompletionSource<EpisodeMediaSource> Tcs =
                new TaskCompletionSource<EpisodeMediaSource>(TaskCreationOptions.RunContinuationsAsynchronously);
        }

        private sealed class PendingPipeTask
        {
            public string PipeId = "";
            public string MediaUrl = "";
            public string Referer = "";
            public string PipeEndpoint = "";
            public TaskCompletionSource<bool> Tcs =
                new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);
        }

        public string BridgeUrl => _address;
        public bool SupportsBrowserPipe => _supportsBrowserPipe;

        public BrowserExtensionBridge(string browserMode)
        {
            _mode = string.IsNullOrWhiteSpace(browserMode) ? "chrome" : browserMode.Trim().ToLowerInvariant();
            _route = "/" + GenerateBase64Url24Bytes() + "/"; // exact 32 base64url chars required by shot_worker.js
            _nonce = Convert.ToBase64String(RandomBytes(18));
        }

        public void Start()
        {
            _cts = new CancellationTokenSource();
            _listener = new TcpListener(IPAddress.Loopback, 0);
            _listener.Start();
            int port = ((IPEndPoint)_listener.LocalEndpoint).Port;
            _origin = "http://127.0.0.1:" + port;
            _address = _origin + _route;
            Task.Run(() => AcceptLoopAsync(_cts.Token));
        }

        /// <summary>
        /// Downloads a media URL directly inside Chrome/Edge Service Worker via BrowserDirectStreamServer!
        /// Returns false immediately if user's installed extension is v1.4.1 without pipe capability.
        /// </summary>
        public async Task<bool> TryDirectBrowserPipeAsync(
            BrowserDirectStreamServer streamServer,
            string mediaUrl,
            string referer,
            string targetFile,
            Action<long, long?, double> onBytes,
            CancellationToken ct)
        {
            if (!_supportsBrowserPipe || _done || streamServer == null)
                return false;

            string pipeToken = streamServer.RegisterPipeTarget(targetFile, onBytes);
            string pipeId = Guid.NewGuid().ToString("N");
            var task = new PendingPipeTask
            {
                PipeId = pipeId,
                MediaUrl = mediaUrl,
                Referer = referer ?? "",
                PipeEndpoint = streamServer.BuildPipeEndpoint(pipeToken)
            };
            _pipeTasks[pipeId] = task;

            using (var timeoutCts = new CancellationTokenSource(95000))
            using (var linked = CancellationTokenSource.CreateLinkedTokenSource(ct, timeoutCts.Token))
            using (linked.Token.Register(() =>
            {
                if (ct.IsCancellationRequested) task.Tcs.TrySetCanceled(ct);
                else task.Tcs.TrySetResult(false);
            }))
            {
                try
                {
                    bool ok = await task.Tcs.Task.ConfigureAwait(false);
                    if (ok)
                    {
                        long written = streamServer.CompleteAndClosePipe(pipeToken);
                        return written > 1024;
                    }
                    streamServer.AbortPipe(pipeToken);
                    return false;
                }
                catch
                {
                    streamServer.AbortPipe(pipeToken);
                    if (ct.IsCancellationRequested) throw;
                    return false;
                }
                finally
                {
                    _pipeTasks.TryRemove(pipeId, out _);
                }
            }
        }

        public async Task<EpisodeMediaSource> GetSourceAsync(
            BridgeJobRequest req,
            Action<string, string, bool> onStatus,
            CancellationToken ct)
        {
            ct.ThrowIfCancellationRequested();

            var job = new PendingBridgeJob
            {
                Key = BitConverter.ToString(RandomBytes(12)).Replace("-", "").ToLowerInvariant(),
                Request = req,
                OnStatus = onStatus
            };

            lock (_sync)
            {
                _pending = job;
            }

            int timeoutMs = _connected ? 48000 : 45000;
            using (var timeoutCts = new CancellationTokenSource(timeoutMs))
            using (var linked = CancellationTokenSource.CreateLinkedTokenSource(ct, timeoutCts.Token))
            using (linked.Token.Register(() =>
            {
                if (ct.IsCancellationRequested)
                {
                    job.Tcs.TrySetCanceled(ct);
                }
                else
                {
                    job.Tcs.TrySetException(new TimeoutException(_connected
                        ? "本集网页响应超时，已跳过（稍后可一键重试失败集）。"
                        : "等待常用浏览器连接超时：请确认浏览器已启用连接扩展，或切换为「内置引擎直下」。"));
                }
            }))
            {
                try
                {
                    onStatus?.Invoke(
                        _connected ? "浏览器极速提取播放流…" : "正在唤醒已登录的浏览器取片…",
                        _address,
                        _connected);

                    if (!_openedBrowser)
                    {
                        _openedBrowser = true;
                        try
                        {
                            OpenExternalBrowser(_mode, _address);
                        }
                        catch
                        {
                            onStatus?.Invoke("请复制桥接地址到已登录 TikTok 的浏览器打开", _address, false);
                        }
                    }

                    return await job.Tcs.Task.ConfigureAwait(false);
                }
                finally
                {
                    lock (_sync)
                    {
                        if (ReferenceEquals(_pending, job))
                            _pending = null;
                    }
                }
            }
        }

        private async Task AcceptLoopAsync(CancellationToken token)
        {
            while (!token.IsCancellationRequested && !_done)
            {
                TcpClient client = null;
                try
                {
                    client = await _listener.AcceptTcpClientAsync().ConfigureAwait(false);
                    _ = Task.Run(() => HandleClientAsync(client));
                }
                catch
                {
                    try { client?.Close(); } catch { }
                    if (token.IsCancellationRequested || _done) break;
                }
            }
        }

        private async Task HandleClientAsync(TcpClient client)
        {
            using (client)
            {
                client.ReceiveTimeout = 8000;
                client.SendTimeout = 8000;
                using (NetworkStream stream = client.GetStream())
                {
                    try
                    {
                        HttpRequestData req = await ReadHttpRequestAsync(stream).ConfigureAwait(false);
                        if (req == null) return;

                        string expectedHost = new Uri(_origin).Authority;
                        if (!string.Equals(req.Host, expectedHost, StringComparison.OrdinalIgnoreCase))
                        {
                            await WriteResponseAsync(stream, 403, "text/plain; charset=utf-8", "", null).ConfigureAwait(false);
                            return;
                        }

                        if (req.Method == "GET" && req.Path == _route)
                        {
                            string csp = "default-src 'none'; connect-src 'self'; script-src 'nonce-" + _nonce +
                                         "'; style-src 'nonce-" + _nonce + "'; frame-ancestors 'none'; base-uri 'none'";
                            string html = BuildControllerHtml(_nonce);
                            await WriteResponseAsync(stream, 200, "text/html; charset=utf-8", html, csp).ConfigureAwait(false);
                            return;
                        }

                        if (req.Method == "GET" && req.Path == _route + "state")
                        {
                            PendingBridgeJob current;
                            lock (_sync) { current = _pending; }

                            object jobPayload = null;
                            if (current != null && !_done)
                            {
                                jobPayload = new Dictionary<string, object>
                                {
                                    ["id"] = current.Request.DramaId,
                                    ["number"] = current.Request.EpisodeNumber,
                                    ["itemId"] = current.Request.ItemId,
                                    ["author"] = current.Request.Author ?? "",
                                    ["minimum"] = current.Request.MinimumDuration,
                                    ["consumed"] = current.Request.ConsumedMediaKeys ?? new List<string>(),
                                    ["key"] = current.Key
                                };
                            }

                            var pipesPayload = _pipeTasks.Values.Select(p => new Dictionary<string, object>
                            {
                                ["pipeId"] = p.PipeId,
                                ["mediaUrl"] = p.MediaUrl,
                                ["referer"] = p.Referer,
                                ["pipeUrl"] = p.PipeEndpoint
                            }).ToList();

                            string json = JsonUtil.Serialize(new Dictionary<string, object>
                            {
                                ["job"] = jobPayload,
                                ["pipes"] = pipesPayload,
                                ["done"] = _done
                            });
                            await WriteResponseAsync(stream, 200, "application/json; charset=utf-8", json, null).ConfigureAwait(false);
                            return;
                        }

                        if (req.Method == "POST" && req.Path == _route + "result")
                        {
                            if (!string.Equals(req.Origin, _origin, StringComparison.OrdinalIgnoreCase) ||
                                !req.ContentType.StartsWith("application/json", StringComparison.OrdinalIgnoreCase))
                            {
                                await WriteResponseAsync(stream, 403, "text/plain", "", null).ConfigureAwait(false);
                                return;
                            }

                            var result = JsonUtil.ParseObject(req.Body);
                            string kind = JsonUtil.GetString(result, "kind");
                            if (kind == "released")
                            {
                                if (_done) _releasedTcs.TrySetResult(true);
                                await WriteResponseAsync(stream, 204, "text/plain", "", null).ConfigureAwait(false);
                                return;
                            }

                            if (kind == "pipe_result")
                            {
                                string pid = JsonUtil.GetString(result, "pipeId");
                                bool ok = JsonUtil.GetBool(result, "ok", false);
                                if (_pipeTasks.TryGetValue(pid, out PendingPipeTask pt) && pt != null)
                                {
                                    pt.Tcs.TrySetResult(ok);
                                }
                                await WriteResponseAsync(stream, 204, "text/plain", "", null).ConfigureAwait(false);
                                return;
                            }

                            PendingBridgeJob current;
                            lock (_sync) { current = _pending; }
                            string key = JsonUtil.GetString(result, "key");
                            if (current == null || current.Key != key || _done)
                            {
                                await WriteResponseAsync(stream, 409, "text/plain", "", null).ConfigureAwait(false);
                                return;
                            }

                            if (kind == "connected")
                            {
                                _connected = true;
                                if (JsonUtil.GetBool(result, "pipe", false)) _supportsBrowserPipe = true;
                                current.OnStatus?.Invoke("已连接浏览器 · 极速取片中", _address, true);
                            }
                            else if (kind == "media")
                            {
                                string item = JsonUtil.GetString(result, "item");
                                int ep = JsonUtil.GetInt(result, "episode");
                                double duration = JsonUtil.GetDouble(result, "duration");
                                if (item != current.Request.ItemId ||
                                    ep != current.Request.EpisodeNumber ||
                                    duration < current.Request.MinimumDuration ||
                                    duration > 7200)
                                {
                                    await WriteResponseAsync(stream, 400, "text/plain", "", null).ConfigureAwait(false);
                                    return;
                                }

                                var mediaSource = new EpisodeMediaSource
                                {
                                    Duration = duration,
                                    UserAgent = JsonUtil.GetString(result, "agent"),
                                    CookieHeader = JsonUtil.GetString(result, "cookieHeader")
                                };

                                if (result.TryGetValue("candidates", out object candObj) && candObj is System.Collections.IEnumerable list)
                                {
                                    foreach (object entry in list)
                                    {
                                        if (entry is Dictionary<string, object> cd)
                                        {
                                            string v = JsonUtil.GetString(cd, "video");
                                            string a = JsonUtil.GetString(cd, "audio");
                                            if (!string.IsNullOrWhiteSpace(v) && TikTokEngine.IsAllowedMediaUrl(v))
                                            {
                                                mediaSource.Candidates.Add(new MediaCandidate
                                                {
                                                    VideoUrl = v,
                                                    AudioUrl = a ?? ""
                                                });
                                            }
                                        }
                                    }
                                }

                                if (mediaSource.Candidates.Count == 0)
                                {
                                    await WriteResponseAsync(stream, 400, "text/plain", "", null).ConfigureAwait(false);
                                    return;
                                }
                                current.Tcs.TrySetResult(mediaSource);
                            }
                            else if (kind == "queue")
                            {
                                current.Tcs.TrySetException(new InvalidOperationException("浏览器取片队列被其它任务占用，请关闭其它取片标签页后重试。"));
                            }
                            else if (kind == "unavailable")
                            {
                                current.Tcs.TrySetException(new InvalidOperationException("浏览器多次刷新仍未加载出本集，请确认该浏览器已登录 TikTok 且网络通畅。"));
                            }
                            else
                            {
                                await WriteResponseAsync(stream, 400, "text/plain", "", null).ConfigureAwait(false);
                                return;
                            }

                            await WriteResponseAsync(stream, 204, "text/plain", "", null).ConfigureAwait(false);
                            return;
                        }

                        await WriteResponseAsync(stream, 404, "text/plain", "", null).ConfigureAwait(false);
                    }
                    catch { }
                }
            }
        }

        private static string BuildControllerHtml(string nonce)
        {
            return "<!doctype html><html lang=\"zh-CN\"><meta charset=\"utf-8\"><title>TikTok 短剧极速下载 · 浏览器直连通道</title>" +
                   "<style nonce=\"" + nonce + "\">body{font:15px/1.65 'Microsoft YaHei UI',system-ui,sans-serif;background:#090b10;color:#f3f5fb;max-width:42rem;margin:4.5rem auto;padding:0 1.25rem}" +
                   ".card{background:linear-gradient(180deg,#141824,#0f121b);border:1px solid rgba(255,255,255,.1);border-radius:18px;padding:28px 30px;box-shadow:0 24px 60px rgba(0,0,0,.55)}" +
                   "h1{font-size:1.3rem;margin:0 0 12px;display:flex;align-items:center;gap:11px;font-weight:700}" +
                   ".dot{width:10px;height:10px;border-radius:50%;background:#10b981;box-shadow:0 0 14px #10b981}" +
                   "p{color:#9ca6bf;margin:8px 0;font-size:14px}.sub{margin-top:14px;padding-top:12px;border-top:1px solid rgba(255,255,255,.07);font-size:12.5px;color:#68738f}</style>" +
                   "<main id=\"shot-review\"><div class=\"card\"><h1><span class=\"dot\"></span>TikTok 短剧下载器 · 浏览器直连高速通道</h1>" +
                   "<p id=\"status\" role=\"status\">正在连接当前浏览器扩展…</p>" +
                   "<div class=\"sub\">提示：取片与多线程下载已流水线并行运行，本页面会自动极速切换剧集并在全部取片完成后自动释放，请保持打开即可。</div></div></main>" +
                   "<script nonce=\"" + nonce + "\">" +
                   "(async function controller(){" +
                   "const status=document.getElementById('status');" +
                   "const wait=ms=>new Promise(r=>setTimeout(r,ms));" +
                   "let opened=false,stopped=false,last,keepTab=false,canPipe=false;" +
                   "const activePipes=new Set();" +
                   "const post=(action,data={})=>window.postMessage({source:'shot-review',action,...data},location.origin);" +
                   "const release=()=>{if(opened)post('release',{keepTab});opened=false;};" +
                   "addEventListener('pagehide',()=>{stopped=true;release();});" +
                   "function reply(action,data,match,timeoutMs=2500){return new Promise(resolve=>{" +
                   "const timer=setTimeout(()=>{removeEventListener('message',receive);resolve(null);},timeoutMs);" +
                   "function receive(event){if(event.source!==window||event.origin!==location.origin||event.data?.source!=='shot-extension'||!match(event.data))return;" +
                   "clearTimeout(timer);removeEventListener('message',receive);resolve(event.data);}" +
                   "addEventListener('message',receive);post(action,data);});}" +
                   "async function report(value){const r=await fetch('result',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(value),signal:AbortSignal.timeout(5000)});if(!r.ok)throw Error('批次已结束');}" +
                   "function launchPipe(p){" +
                   "  if(activePipes.has(p.pipeId))return;activePipes.add(p.pipeId);" +
                   "  const reqId=crypto.randomUUID();" +
                   "  reply('pipe',{mediaUrl:p.mediaUrl,referer:p.referer,pipeUrl:p.pipeUrl,request:reqId},d=>d.event==='pipe-done'&&d.request===reqId,90000)" +
                   "    .then(res=>report({kind:'pipe_result',pipeId:p.pipeId,ok:!!res?.ok}))" +
                   "    .catch(()=>report({kind:'pipe_result',pipeId:p.pipeId,ok:false}).catch(()=>{}));" +
                   "}" +
                   "function mediaIdent(addr){try{const u=new URL(addr);const p=u.pathname.replace(/\\/media-(?:video|audio)-[^/]+\\/?$/i,'').replace(/\\/$/,'');const v=u.searchParams.get('video_id')||u.searchParams.get('file_id')||u.searchParams.get('item_id')||'';return v?(p+'?vid='+v):p;}catch{return String(addr||'');}}" +
                   "const isSplash=u=>/playback\\d*\\.mp4|ttwstatic\\.com|\\/obj\\/tiktok-web|tiktok_web_login_static/i.test(u||'');" +
                   "try{let connected=false,openedJob,probeUntil,nextAutoReloadAt=0,reloadAttempts=0;" +
                   "while(!stopped){" +
                   "const st=await fetch('state',{signal:AbortSignal.timeout(5000)});if(!st.ok)break;" +
                   "const {job,pipes,done}=await st.json();" +
                   "if(canPipe&&Array.isArray(pipes)){for(const p of pipes)launchPipe(p);}" +
                   "if(done&&(!Array.isArray(pipes)||pipes.length===0))break;" +
                   "if(!connected){const pong=await reply('ping',{},d=>d.event==='extension-ready'&&d.download>=2);" +
                   "connected=!!pong;canPipe=!!pong?.pipe;" +
                   "if(!connected){status.textContent='请在此浏览器启用「TikTok 短剧下载器扩展」（或影策 AsrTools 扩展）后刷新本页；无需在软件内登录，直接使用当前浏览器即可极速下载。';await wait(800);continue;}}" +
                   "if(!job||job.key===last){await wait(240);continue;}" +
                   "if(job.key!==openedJob){await report({kind:'connected',key:job.key,pipe:canPipe});" +
                   "const r=await reply('open',{mode:'download',drama:job.id,episode:job.number},d=>d.event==='error'||(d.event==='target-opened'&&d.mode==='download'&&d.episode===job.number));" +
                   "if(r?.event!=='target-opened'){await report({kind:'queue',key:job.key});break;}" +
                   "opened=true;openedJob=job.key;reloadAttempts=0;nextAutoReloadAt=Date.now()+8500;probeUntil=Date.now()+44000;" +
                   "status.textContent='⚡ 正在极速提取第 '+job.number+' 集高清流（后台多线程并发下载中）…';}" +
                   "const request=crypto.randomUUID();" +
                   "const r=await reply('probe',{episode:job.number,item:job.itemId,author:job.author,request},d=>d.event==='media-probe'&&d.request===request&&d.episode===job.number);" +
                   "const media=r?.media;" +
                   "const cSet=new Set(Array.isArray(job.consumed)?job.consumed:[]);" +
                   "const freshCands=Array.isArray(media?.candidates)?media.candidates.filter(c=>c?.video&&!isSplash(c.video)&&!cSet.has(mediaIdent(c.video))):[];" +
                   "if(freshCands.length&&Number.isFinite(media?.duration)&&media.duration>=job.minimum&&media.duration<=7200){" +
                   "await report({kind:'media',key:job.key,item:job.itemId,episode:job.number,duration:media.duration,candidates:freshCands.slice(0,6),agent:media.agent,cookieHeader:media.cookieHeader||''});" +
                   "last=job.key;status.textContent='✓ 第 '+job.number+' 集已送入后台高速下载池，立即切换下一集…';await wait(120);continue;}" +
                   "if(Date.now()>=nextAutoReloadAt&&reloadAttempts<3){" +
                   "reloadAttempts++;nextAutoReloadAt=Date.now()+10500;" +
                   "status.textContent='检测到第 '+job.number+' 集网页响应较慢，正在自动刷新页面重试 ('+reloadAttempts+'/3)…';" +
                   "await reply('open',{mode:'download',drama:job.id,episode:job.number},d=>d.event==='error'||d.event==='target-opened');}" +
                   "else if(Date.now()>=probeUntil){await report({kind:'unavailable',key:job.key});last=job.key;continue;}" +
                   "await wait(360);}" +
                   "}finally{release();await report({kind:'released'}).catch(()=>{});" +
                   "status.textContent=keepTab?'请在 TikTok 标签页确认网络与登录状态后返回软件重试。':'🎉 全部剧集取片已完成！您可以关闭此页面，返回软件查看下载文件。';" +
                   "if(!keepTab){setTimeout(()=>{try{window.close();}catch{}},600);}}" +
                   "})().catch(()=>{});</script></html>";
        }

        private static void OpenExternalBrowser(string mode, string address)
        {
            if (mode == "manual") return;
            if (mode == "default")
            {
                Process.Start(new ProcessStartInfo(address) { UseShellExecute = true });
                return;
            }

            string[] rel = mode == "edge"
                ? new[] { "Microsoft", "Edge", "Application", "msedge.exe" }
                : new[] { "Google", "Chrome", "Application", "chrome.exe" };

            string[] roots = new[]
            {
                Environment.GetEnvironmentVariable("ProgramFiles"),
                Environment.GetEnvironmentVariable("ProgramFiles(x86)"),
                Environment.GetEnvironmentVariable("LOCALAPPDATA")
            };

            foreach (string root in roots)
            {
                if (string.IsNullOrWhiteSpace(root)) continue;
                string exe = Path.Combine(root, rel[0], rel[1], rel[2], rel[3]);
                if (File.Exists(exe))
                {
                    string extProfile = AppSettings.FindBrowserProfileWithExtension(mode == "edge" ? "edge" : "chrome");
                    string cliArgs = !string.IsNullOrEmpty(extProfile)
                        ? ("--profile-directory=\"" + extProfile + "\" \"" + address + "\"")
                        : ("\"" + address + "\"");

                    Process.Start(new ProcessStartInfo
                    {
                        FileName = exe,
                        Arguments = cliArgs,
                        UseShellExecute = false
                    });
                    return;
                }
            }
            // Fallback to system default browser automatically if chosen browser isn't installed
            Process.Start(new ProcessStartInfo(address) { UseShellExecute = true });
        }

        private sealed class HttpRequestData
        {
            public string Method = "";
            public string Path = "";
            public string Host = "";
            public string Origin = "";
            public string ContentType = "";
            public string Body = "";
        }

        private static async Task<HttpRequestData> ReadHttpRequestAsync(NetworkStream stream)
        {
            var headerBytes = new List<byte>(2048);
            byte[] one = new byte[1];
            int matchState = 0;
            while (headerBytes.Count < 16384)
            {
                int n = await stream.ReadAsync(one, 0, 1).ConfigureAwait(false);
                if (n <= 0) return null;
                byte b = one[0];
                headerBytes.Add(b);
                if ((matchState == 0 && b == '\r') ||
                    (matchState == 1 && b == '\n') ||
                    (matchState == 2 && b == '\r') ||
                    (matchState == 3 && b == '\n'))
                {
                    matchState++;
                    if (matchState == 4) break;
                }
                else
                {
                    matchState = (b == '\r') ? 1 : 0;
                }
            }
            if (matchState != 4) return null;

            string rawHeader = Encoding.ASCII.GetString(headerBytes.ToArray());
            string[] lines = rawHeader.Split(new[] { "\r\n" }, StringSplitOptions.RemoveEmptyEntries);
            if (lines.Length == 0) return null;

            string[] first = lines[0].Split(' ');
            if (first.Length < 2) return null;

            var data = new HttpRequestData
            {
                Method = first[0].Trim().ToUpperInvariant(),
                Path = first[1].Trim()
            };

            int contentLength = 0;
            for (int i = 1; i < lines.Length; i++)
            {
                int colon = lines[i].IndexOf(':');
                if (colon <= 0) continue;
                string name = lines[i].Substring(0, colon).Trim();
                string val = lines[i].Substring(colon + 1).Trim();
                if (name.Equals("Host", StringComparison.OrdinalIgnoreCase)) data.Host = val;
                else if (name.Equals("Origin", StringComparison.OrdinalIgnoreCase)) data.Origin = val;
                else if (name.Equals("Content-Type", StringComparison.OrdinalIgnoreCase)) data.ContentType = val;
                else if (name.Equals("Content-Length", StringComparison.OrdinalIgnoreCase)) int.TryParse(val, out contentLength);
            }

            if (contentLength > 98304) throw new InvalidOperationException("请求体积超限");
            if (contentLength > 0)
            {
                byte[] buf = new byte[contentLength];
                int offset = 0;
                while (offset < contentLength)
                {
                    int read = await stream.ReadAsync(buf, offset, contentLength - offset).ConfigureAwait(false);
                    if (read <= 0) break;
                    offset += read;
                }
                data.Body = Encoding.UTF8.GetString(buf, 0, offset);
            }
            return data;
        }

        private static async Task WriteResponseAsync(NetworkStream stream, int status, string contentType, string body, string csp)
        {
            string reason = status == 200 ? "OK" :
                            status == 204 ? "No Content" :
                            status == 400 ? "Bad Request" :
                            status == 403 ? "Forbidden" :
                            status == 404 ? "Not Found" :
                            status == 409 ? "Conflict" : "Error";
            byte[] bodyBytes = string.IsNullOrEmpty(body) ? new byte[0] : Encoding.UTF8.GetBytes(body);
            var sb = new StringBuilder();
            sb.AppendFormat("HTTP/1.1 {0} {1}\r\n", status, reason);
            sb.Append("Cache-Control: no-store\r\n");
            sb.Append("Referrer-Policy: no-referrer\r\n");
            sb.Append("X-Content-Type-Options: nosniff\r\n");
            sb.Append("Connection: close\r\n");
            if (!string.IsNullOrEmpty(csp))
                sb.AppendFormat("Content-Security-Policy: {0}\r\n", csp);
            if (status != 204)
                sb.AppendFormat("Content-Type: {0}\r\n", contentType);
            sb.AppendFormat("Content-Length: {0}\r\n\r\n", bodyBytes.Length);

            byte[] headBytes = Encoding.ASCII.GetBytes(sb.ToString());
            await stream.WriteAsync(headBytes, 0, headBytes.Length).ConfigureAwait(false);
            if (bodyBytes.Length > 0)
                await stream.WriteAsync(bodyBytes, 0, bodyBytes.Length).ConfigureAwait(false);
            await stream.FlushAsync().ConfigureAwait(false);
        }

        private static byte[] RandomBytes(int count)
        {
            byte[] buf = new byte[count];
            using (var rng = RandomNumberGenerator.Create())
            {
                rng.GetBytes(buf);
            }
            return buf;
        }

        private static string GenerateBase64Url24Bytes()
        {
            return Convert.ToBase64String(RandomBytes(24))
                .TrimEnd('=')
                .Replace('+', '-')
                .Replace('/', '_');
        }

        public async Task CloseGracefullyAsync()
        {
            _done = true;
            if (_connected)
            {
                await Task.WhenAny(_releasedTcs.Task, Task.Delay(2000)).ConfigureAwait(false);
            }
            Dispose();
        }

        public void Dispose()
        {
            _done = true;
            try { _cts?.Cancel(); } catch { }
            try { _listener?.Stop(); } catch { }
            try { _cts?.Dispose(); } catch { }
        }
    }
}
