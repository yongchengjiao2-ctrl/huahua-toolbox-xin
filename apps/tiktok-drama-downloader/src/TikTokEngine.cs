using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Net;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    internal sealed class DownloadProgressUpdate
    {
        public string Stage = "";
        public long BytesReceived;
        public long? TotalBytes;
        public double SpeedBytesPerSec;
    }

    internal delegate Task<bool> BrowserNativeDownloadDelegate(
        string mediaUrl,
        string referer,
        string targetFile,
        Action<long, long?, double> onBytes,
        CancellationToken ct);

    internal static class TikTokEngine
    {
        public const string SiteOrigin = "https://www.tiktok.com";
        public const long MaxEpisodeBytes = 400L * 1024L * 1024L;
        public const string DefaultUserAgent =
            "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";

        private static readonly Regex RxExtractLink = new Regex(
            @"https://(?:www\.)?tiktok\.com/shortdrama/episode/(\d{10,24})/([1-9]\d{0,3})\b",
            RegexOptions.IgnoreCase | RegexOptions.Compiled);

        private static readonly Regex RxBarePath = new Regex(
            @"(?:^|/|\s)shortdrama/episode/(\d{10,24})/([1-9]\d{0,3})\b",
            RegexOptions.IgnoreCase | RegexOptions.Compiled);

        private static readonly Regex RxAllowedCdnHost = new Regex(
            @"(?:^|\.)(?:tiktok(?:cdn(?:-[a-z0-9]+)?|v)?\.com|byteoversea\.com|ibytedtos\.com|bytefcdn-oversea\.com|muscdn\.com)$",
            RegexOptions.IgnoreCase | RegexOptions.Compiled);

        private static readonly Regex RxContentRange = new Regex(
            @"^bytes\s+(\d+)-(\d+)/(\d+)$",
            RegexOptions.IgnoreCase | RegexOptions.Compiled);

        static TikTokEngine()
        {
            try
            {
                ServicePointManager.SecurityProtocol |= SecurityProtocolType.Tls12;
                try { ServicePointManager.SecurityProtocol |= (SecurityProtocolType)12288; } catch { }
                ServicePointManager.DefaultConnectionLimit = 64;
                ServicePointManager.Expect100Continue = false;
            }
            catch { }
        }

        public static string BuildEpisodePath(string dramaId, int episodeNumber)
        {
            return string.Format("/shortdrama/episode/{0}/{1}", dramaId, episodeNumber);
        }

        public static string BuildEpisodeUrl(string dramaId, int episodeNumber)
        {
            return SiteOrigin + BuildEpisodePath(dramaId, episodeNumber);
        }

        public static ParsedDramaLink ParseDramaLink(string rawInput)
        {
            string text = (rawInput ?? "").Trim();
            if (string.IsNullOrEmpty(text))
                throw new ArgumentException("请粘贴 TikTok 短剧分集链接（例如 https://www.tiktok.com/shortdrama/episode/剧集ID/1）。");

            Match m = RxExtractLink.Match(text);
            if (!m.Success) m = RxBarePath.Match(text);

            if (m.Success)
            {
                string id = m.Groups[1].Value;
                int start = int.Parse(m.Groups[2].Value);
                return new ParsedDramaLink
                {
                    DramaId = id,
                    StartEpisode = start,
                    NormalizedUrl = BuildEpisodeUrl(id, start)
                };
            }

            if (Uri.TryCreate(text, UriKind.Absolute, out Uri uri))
            {
                if (!string.Equals(uri.Scheme, "https", StringComparison.OrdinalIgnoreCase) ||
                    (!string.Equals(uri.Host, "www.tiktok.com", StringComparison.OrdinalIgnoreCase) &&
                     !string.Equals(uri.Host, "tiktok.com", StringComparison.OrdinalIgnoreCase)))
                {
                    throw new ArgumentException("请输入 www.tiktok.com 域名下的 HTTPS 短剧链接。");
                }
            }

            throw new ArgumentException("未识别到有效的 TikTok 短剧分集链接，请确认链接包含 /shortdrama/episode/剧集ID/集号");
        }

        public static bool IsAllowedMediaUrl(string urlText)
        {
            if (string.IsNullOrWhiteSpace(urlText) || urlText.Length > 8192) return false;
            if (urlText.IndexOf("playback1.mp4", StringComparison.OrdinalIgnoreCase) >= 0 ||
                urlText.IndexOf("playback2.mp4", StringComparison.OrdinalIgnoreCase) >= 0 ||
                urlText.IndexOf("/obj/tiktok-web", StringComparison.OrdinalIgnoreCase) >= 0 ||
                urlText.IndexOf("tiktok_web_login_static", StringComparison.OrdinalIgnoreCase) >= 0 ||
                urlText.IndexOf("ttwstatic.com", StringComparison.OrdinalIgnoreCase) >= 0)
                return false;
            if (!Uri.TryCreate(urlText, UriKind.Absolute, out Uri uri)) return false;
            if (!string.Equals(uri.Scheme, "https", StringComparison.OrdinalIgnoreCase)) return false;
            if (!string.IsNullOrEmpty(uri.UserInfo)) return false;
            if (!uri.IsDefaultPort && uri.Port != 443) return false;
            return RxAllowedCdnHost.IsMatch(uri.Host);
        }

        private static readonly Regex RxStripMediaTrackSuffix = new Regex(
            @"/media-(?:video|audio)-[^/]+/?$",
            RegexOptions.IgnoreCase | RegexOptions.Compiled);

        /// <summary>
        /// Extracts a CDN-mirror-independent media asset identity key so two episodes in the same drama
        /// can NEVER reuse a stale media stream from a previous episode during rapid pipelined switching.
        /// </summary>
        public static string ExtractMediaIdentityKey(string urlText)
        {
            if (string.IsNullOrWhiteSpace(urlText)) return "";
            if (!Uri.TryCreate(urlText, UriKind.Absolute, out Uri uri)) return urlText.Trim();

            string path = RxStripMediaTrackSuffix.Replace(uri.AbsolutePath ?? "", "").TrimEnd('/');
            var q = System.Web.HttpUtility.ParseQueryString(uri.Query ?? "");
            string vid = q["video_id"] ?? q["file_id"] ?? q["item_id"] ?? "";
            if (!string.IsNullOrWhiteSpace(vid))
                return path + "?vid=" + vid.Trim();
            return path;
        }

        public static string ComputeFileSha256(string filePath)
        {
            using (var sha = SHA256.Create())
            using (var fs = new FileStream(filePath, FileMode.Open, FileAccess.Read, FileShare.ReadWrite, 131072))
            {
                byte[] hash = sha.ComputeHash(fs);
                return BitConverter.ToString(hash).Replace("-", "").ToLowerInvariant();
            }
        }

        public static IWebProxy ResolveProxy(string customProxyUrl)
        {
            DetectedProxyInfo info = ProxyDetector.DetectEffectiveProxy(customProxyUrl);
            if (!string.IsNullOrWhiteSpace(info.ProxyUrl) && Uri.TryCreate(info.ProxyUrl, UriKind.Absolute, out Uri proxyUri))
            {
                return new WebProxy(proxyUri);
            }
            return WebRequest.GetSystemWebProxy();
        }

        public static async Task<DramaCatalog> ReadCatalogAsync(
            string rawLink,
            string proxyUrl,
            string cookieHeader,
            Func<string, string, CancellationToken, Task<string>> browserFetchOrNull,
            CancellationToken ct)
        {
            ParsedDramaLink parsed = ParseDramaLink(rawLink);
            var catalog = new DramaCatalog
            {
                Token = Guid.NewGuid().ToString("N"),
                SourceLink = parsed.NormalizedUrl,
                DramaId = parsed.DramaId,
                StartEpisode = parsed.StartEpisode
            };

            string referer = BuildEpisodeUrl(parsed.DramaId, parsed.StartEpisode);
            long cursor = 0;

            for (int page = 0; page < 50; page++)
            {
                ct.ThrowIfCancellationRequested();
                string endpoint = string.Format(
                    "{0}/api/drama/episode/item_list/?dramaID={1}&cursor={2}&count=20&aid=1988&language=en&region=&storeRegion=",
                    SiteOrigin, Uri.EscapeDataString(parsed.DramaId), cursor);

                string json = null;
                Exception lastErr = null;
                bool parsedOk = false;
                bool hasMore = false;
                long nextCursor = 0;

                // 1. Direct fast anonymous HTTP over US proxy FIRST (~250ms per page, avoids sessionid/X-Bogus rejection & old region cookie taint!)
                foreach (string ckTry in string.IsNullOrWhiteSpace(cookieHeader) ? new[] { "" } : new[] { "", cookieHeader })
                {
                    if (parsedOk) break;
                    try
                    {
                        json = await HttpGetStringAsync(endpoint, referer, proxyUrl, ckTry, ct).ConfigureAwait(false);
                        if (!string.IsNullOrWhiteSpace(json))
                        {
                            hasMore = ParseCatalogJsonPage(catalog, json, out nextCursor);
                            parsedOk = true;
                        }
                    }
                    catch (Exception ex)
                    {
                        lastErr = ex;
                        json = null;
                    }
                }

                // 2. Fallback to embedded TikTok HTML WebView fetch (auto-attaches X-Bogus / X-Gnarly web signatures!)
                if (!parsedOk && browserFetchOrNull != null)
                {
                    try
                    {
                        json = await browserFetchOrNull(endpoint, referer, ct).ConfigureAwait(false);
                        if (!string.IsNullOrWhiteSpace(json))
                        {
                            hasMore = ParseCatalogJsonPage(catalog, json, out nextCursor);
                            parsedOk = true;
                        }
                    }
                    catch (Exception ex)
                    {
                        lastErr = ex;
                    }
                }

                if (!parsedOk)
                {
                    throw new InvalidOperationException(
                        "无法连接 TikTok 读取分集目录，请确认美区网络/代理已开启。" +
                        (lastErr != null ? " (" + lastErr.Message + ")" : ""));
                }
                if (!hasMore)
                {
                    if (catalog.Episodes.Count == 0)
                        throw new InvalidOperationException("TikTok 未返回任何可核对的剧集分集，请确认该短剧可正常访问。");
                    if (!catalog.Episodes.ContainsKey(parsed.StartEpisode))
                        catalog.StartEpisode = catalog.Episodes.Keys.First();
                    if (string.IsNullOrWhiteSpace(catalog.Title))
                        catalog.Title = "TikTok 短剧 " + catalog.DramaId;
                    catalog.TotalEpisodes = Math.Max(catalog.TotalEpisodes, catalog.Episodes.Keys.Max());
                    return catalog;
                }

                if (nextCursor <= cursor) break;
                cursor = nextCursor;
            }

            if (catalog.Episodes.Count > 0)
            {
                if (string.IsNullOrWhiteSpace(catalog.Title))
                    catalog.Title = "TikTok 短剧 " + catalog.DramaId;
                catalog.TotalEpisodes = Math.Max(catalog.TotalEpisodes, catalog.Episodes.Keys.Max());
                return catalog;
            }

            throw new InvalidOperationException("TikTok 分集目录未完整返回，请重试。");
        }

        public static bool ParseCatalogJsonPage(DramaCatalog catalog, string json, out long nextCursor)
        {
            nextCursor = 0;
            var data = JsonUtil.ParseObject(json);
            if (data == null)
                throw new InvalidOperationException("TikTok 返回的数据格式异常，请稍后重试。");

            int statusCode = JsonUtil.GetInt(data, "statusCode", JsonUtil.GetInt(data, "status_code", 0));
            if (statusCode != 0 || !data.TryGetValue("itemList", out object itemListObj) || !(itemListObj is System.Collections.IEnumerable itemList))
            {
                throw new InvalidOperationException("TikTok 暂未返回分集目录，请确认该短剧链接有效。");
            }

            catalog.TotalEpisodes = Math.Max(catalog.TotalEpisodes, JsonUtil.GetInt(data, "totalEpisodeCount", 0));

            foreach (object rawItem in itemList)
            {
                var item = rawItem as Dictionary<string, object>;
                if (item == null) continue;

                var drama = item.TryGetValue("dramaInfo", out object dObj) ? dObj as Dictionary<string, object> : null;
                if (drama == null) continue;

                string itemDramaId = JsonUtil.GetString(drama, "dramaID");
                if (!string.IsNullOrEmpty(itemDramaId) && itemDramaId != catalog.DramaId) continue;

                var videoData = drama.TryGetValue("DramaVideoData", out object vdObj) ? vdObj as Dictionary<string, object> : null;
                int number = JsonUtil.GetInt(videoData, "EpisodeNumber", 0);

                var video = item.TryGetValue("video", out object vObj) ? vObj as Dictionary<string, object> : null;
                double duration = JsonUtil.GetDouble(video, "duration", 0);
                string itemId = JsonUtil.GetString(item, "id");

                if (number < 1 || number > 9999 || !Regex.IsMatch(itemId ?? "", @"^\d{10,24}$") || duration <= 0 || duration > 7200)
                    continue;

                if (catalog.Episodes.TryGetValue(number, out DramaEpisodeInfo existing) && existing.ItemId != itemId)
                    throw new InvalidOperationException(string.Format("TikTok 返回了互相冲突的第 {0} 集编号信息。", number));

                if (string.IsNullOrWhiteSpace(catalog.Title))
                {
                    string dName = JsonUtil.GetString(drama, "dramaName").Trim();
                    if (!string.IsNullOrEmpty(dName))
                        catalog.Title = dName.Length > 160 ? dName.Substring(0, 160) : dName;
                }
                if (string.IsNullOrWhiteSpace(catalog.Description))
                    catalog.Description = JsonUtil.GetString(drama, "description").Trim();
                if (string.IsNullOrWhiteSpace(catalog.CoverUrl))
                    catalog.CoverUrl = ExtractFirstUrl(drama.TryGetValue("cover", out object cov) ? cov : null);

                catalog.TotalEpisodes = Math.Max(catalog.TotalEpisodes, Math.Max(JsonUtil.GetInt(drama, "numVideos", 0), number));
                if (catalog.TotalDurationSec <= 0)
                    catalog.TotalDurationSec = JsonUtil.GetInt(drama, "totalDuration", 0);

                var authorDict = item.TryGetValue("author", out object aObj) ? aObj as Dictionary<string, object> : null;
                string uniqueId = JsonUtil.GetString(authorDict, "uniqueId");
                if (!Regex.IsMatch(uniqueId ?? "", @"^[\w.]{1,40}$")) uniqueId = "";
                if (string.IsNullOrWhiteSpace(catalog.AuthorUniqueId) && !string.IsNullOrEmpty(uniqueId))
                {
                    catalog.AuthorUniqueId = uniqueId;
                    catalog.AuthorNickname = JsonUtil.GetString(authorDict, "nickname");
                }

                var statsDict = item.TryGetValue("stats", out object sObj) ? sObj as Dictionary<string, object> : null;
                long playCount = JsonUtil.GetLong(statsDict, "playCount", 0);

                catalog.Episodes[number] = new DramaEpisodeInfo
                {
                    Number = number,
                    ItemId = itemId,
                    Duration = duration,
                    Author = uniqueId,
                    IsPreview = JsonUtil.GetBool(videoData, "IsPreview", false),
                    CoverUrl = JsonUtil.GetString(video, "cover"),
                    PlayCount = playCount,
                    DirectCandidates = ExtractVideoCandidatesFromDict(video)
                };
            }

            bool hasMore = JsonUtil.GetBool(data, "hasMore", false);
            nextCursor = JsonUtil.GetLong(data, "cursor", 0);
            return hasMore;
        }

        private static List<MediaCandidate> ExtractVideoCandidatesFromDict(Dictionary<string, object> video)
        {
            var list = new List<MediaCandidate>();
            if (video == null) return list;

            string audio = ExtractAllUrls(new object[]
            {
                video.TryGetValue("audioAddr", out object a1) ? a1 : null,
                video.TryGetValue("AudioAddr", out object a2) ? a2 : null,
                video.TryGetValue("audio_addr", out object a3) ? a3 : null
            }).FirstOrDefault(IsAllowedMediaUrl) ?? "";

            var urlPool = new List<string>();
            if (video.TryGetValue("bitrateInfo", out object biObj) && biObj is System.Collections.IEnumerable biList)
            {
                var rows = new List<Dictionary<string, object>>();
                foreach (object r in biList)
                {
                    if (r is Dictionary<string, object> rd) rows.Add(rd);
                }
                rows.Sort((x, y) => JsonUtil.GetLong(y, "Bitrate", 0).CompareTo(JsonUtil.GetLong(x, "Bitrate", 0)));
                foreach (var r in rows)
                {
                    urlPool.AddRange(ExtractAllUrls(new object[]
                    {
                        r.TryGetValue("PlayAddr", out object p1) ? p1 : null,
                        r.TryGetValue("playAddr", out object p2) ? p2 : null,
                        r.TryGetValue("play_addr", out object p3) ? p3 : null
                    }));
                }
            }

            urlPool.AddRange(ExtractAllUrls(new object[]
            {
                video.TryGetValue("playAddr", out object vp1) ? vp1 : null,
                video.TryGetValue("PlayAddr", out object vp2) ? vp2 : null,
                video.TryGetValue("downloadAddr", out object vd1) ? vd1 : null,
                video.TryGetValue("DownloadAddr", out object vd2) ? vd2 : null
            }));

            var seen = new HashSet<string>(StringComparer.Ordinal);
            foreach (string u in urlPool)
            {
                if (IsAllowedMediaUrl(u) && seen.Add(u))
                {
                    list.Add(new MediaCandidate { VideoUrl = u, AudioUrl = audio });
                    if (list.Count >= 6) break;
                }
            }
            return list;
        }

        private static string ExtractFirstUrl(object node)
        {
            return ExtractAllUrls(node).FirstOrDefault() ?? "";
        }

        private static List<string> ExtractAllUrls(object node, int depth = 0)
        {
            var results = new List<string>();
            if (node == null || depth > 5) return results;
            if (node is string s)
            {
                if (s.StartsWith("https://", StringComparison.OrdinalIgnoreCase))
                    results.Add(s);
                return results;
            }
            if (node is Dictionary<string, object> dict)
            {
                foreach (string k in new[] { "url", "urlList", "UrlList", "url_list" })
                {
                    if (dict.TryGetValue(k, out object child))
                        results.AddRange(ExtractAllUrls(child, depth + 1));
                }
                return results;
            }
            if (node is System.Collections.IEnumerable enumerable)
            {
                int count = 0;
                foreach (object item in enumerable)
                {
                    if (count++ >= 12) break;
                    results.AddRange(ExtractAllUrls(item, depth + 1));
                }
            }
            return results;
        }

        private static async Task<string> HttpGetStringAsync(
            string url,
            string referer,
            string proxyUrl,
            string cookieHeader,
            CancellationToken ct)
        {
            var req = (HttpWebRequest)WebRequest.Create(url);
            req.Method = "GET";
            req.UserAgent = DefaultUserAgent;
            req.Accept = "application/json, text/plain, */*";
            req.Referer = referer;
            req.AllowAutoRedirect = false;
            req.Timeout = 10000;
            req.ReadWriteTimeout = 12000;
            req.Proxy = ResolveProxy(proxyUrl);
            if (!string.IsNullOrWhiteSpace(cookieHeader))
                req.Headers[HttpRequestHeader.Cookie] = cookieHeader;

            using (ct.Register(() => { try { req.Abort(); } catch { } }))
            using (var resp = (HttpWebResponse)await req.GetResponseAsync().ConfigureAwait(false))
            {
                if ((int)resp.StatusCode < 200 || (int)resp.StatusCode >= 300)
                    throw new InvalidOperationException("TikTok 分集目录返回 HTTP " + (int)resp.StatusCode);
                using (Stream s = resp.GetResponseStream())
                using (var sr = new StreamReader(s, Encoding.UTF8))
                {
                    return await sr.ReadToEndAsync().ConfigureAwait(false);
                }
            }
        }

        /// <summary>
        /// Snapshots current video element sources and clears performance resource buffer before episode transition,
        /// optionally performing an instant client-side SPA episode switch (0.4s, zero full page reload!).
        /// </summary>
        public static string BuildSpaSwitchScript(string expectedPath, bool allowSpaClick = true)
        {
            return "(function(p,allowClick){try{" +
                   "window.__ttdlPrevPlayerSrcs=[...document.querySelectorAll('video')].map(v=>v.currentSrc||v.src||'').filter(Boolean);" +
                   "try{performance.clearResourceTimings();}catch{}" +
                   "if(!allowClick)return false;" +
                   "if(location.pathname.replace(/\\/$/,'')===p){window.__ttdlPrevPlayerSrcs=[];return true;}" +
                   "const links=[...document.querySelectorAll('a[href]')];" +
                   "const hit=links.find(a=>{try{return new URL(a.href,location.origin).pathname.replace(/\\/$/,'')===p;}catch{return false;}});" +
                   "if(hit){hit.click();return true;}" +
                   "return false;}catch{return false;}})(" + JsonUtil.Serialize(expectedPath) + "," + (allowSpaClick ? "true" : "false") + ")";
        }

        /// <summary>
        /// Streams a media URL directly inside Chromium WebView2 to our local BrowserDirectStreamServer at full QUIC/HTTP2 speed!
        /// </summary>
        public static string BuildInBrowserDirectPipeScript(string mediaUrl, string pipeEndpoint)
        {
            return "(async function(u,pipe){" +
                   "const r=await fetch(u,{credentials:'include'});" +
                   "let resp=r;" +
                   "if(resp.status===403||resp.status===401){resp=await fetch(u,{credentials:'omit'});}" +
                   "if(!resp.ok)throw Error('浏览器下载返回 HTTP '+resp.status);" +
                   "const total=Number(resp.headers.get('content-length')||0);" +
                   "const reader=resp.body.getReader();" +
                   "let pending=[],pendingBytes=0,sent=0;" +
                   "const flush=async()=>{" +
                   "  if(!pendingBytes)return;" +
                   "  const merged=new Uint8Array(pendingBytes);let off=0;" +
                   "  for(const c of pending){merged.set(c,off);off+=c.byteLength;}" +
                   "  pending=[];pendingBytes=0;" +
                   "  const pr=await fetch(pipe+(total>0?('?total='+total):''),{method:'POST',headers:{'Content-Type':'application/octet-stream'},body:merged});" +
                   "  if(!pr.ok)throw Error('本地接收管道已关闭');" +
                   "  sent+=merged.byteLength;" +
                   "};" +
                   "for(;;){" +
                   "  const {done,value}=await reader.read();" +
                   "  if(done)break;" +
                   "  pending.push(value);pendingBytes+=value.byteLength;" +
                   "  if(pendingBytes>=2097152)await flush();" +
                   "}" +
                   "await flush();" +
                   "return {ok:true,bytes:sent};" +
                   "})(" + JsonUtil.Serialize(mediaUrl) + "," + JsonUtil.Serialize(pipeEndpoint) + ")";
        }

        public static string BuildWebViewInspectScript(
            string expectedItemId,
            string expectedPath,
            string author,
            double expectedCatalogDuration,
            bool shouldMute,
            IEnumerable<string> capturedNetworkUrls,
            IEnumerable<string> consumedMediaKeys)
        {
            string argsJson = JsonUtil.Serialize(new object[]
            {
                expectedItemId ?? "",
                expectedPath ?? "",
                author ?? "",
                expectedCatalogDuration,
                shouldMute,
                (capturedNetworkUrls ?? Enumerable.Empty<string>()).ToArray(),
                (consumedMediaKeys ?? Enumerable.Empty<string>()).ToArray()
            });

            return @"(function(expectedId, expectedPath, author, expectedDur, shouldMute, capturedUrls, consumedKeys) {
  try {
    const cleanPath = location.pathname.replace(/\/$/, '');
    if (['www.tiktok.com', 'tiktok.com'].includes(location.hostname) && cleanPath === '/foryou') {
      return { feed: true, detail: 'TikTok 跳转到了推荐页' };
    }
    if (cleanPath !== expectedPath) {
      if (/^\/login(\/|$)/.test(cleanPath)) {
        return { waitingNav: true, loginGate: true, pageLoggedIn: false, page: performance.timeOrigin, detail: 'TikTok 要求登录' };
      }
      return { waitingNav: true, detail: '正在切换分集…' };
    }

    const isSplashAsset = (u) => /playback\d*\.mp4|ttwstatic\.com|\/obj\/tiktok-web|tiktok_web_login_static/i.test(u || '');
    const prevSrcs = new Set(Array.isArray(window.__ttdlPrevPlayerSrcs) ? window.__ttdlPrevPlayerSrcs : []);
    const consumedSet = new Set(Array.isArray(consumedKeys) ? consumedKeys : []);

    function mediaIdentity(addr) {
      try {
        const u = new URL(addr);
        const p = u.pathname.replace(/\/media-(?:video|audio)-[^/]+\/?$/i, '').replace(/\/$/, '');
        const vid = u.searchParams.get('video_id') || u.searchParams.get('file_id') || u.searchParams.get('item_id') || '';
        return vid ? (p + '?vid=' + vid) : p;
      } catch {
        return String(addr || '');
      }
    }

    // Auto-heal TikTok 'Something went wrong / Sorry about that! [刷新]' error screen immediately!
    const bodyText = (document.body?.innerText || '').slice(0, 2800);
    if (/Something went wrong|Sorry about that|出错了|加载失败|Couldn't load/i.test(bodyText)) {
      const retryBtn = [...document.querySelectorAll('button')].find(b => /刷新|重试|Refresh|Retry|Try again/i.test((b.textContent || '').trim()));
      const now = Date.now();
      if (!window.__ttdlLastAutoRefresh || now - window.__ttdlLastAutoRefresh > 2600) {
        window.__ttdlLastAutoRefresh = now;
        if (retryBtn) { retryBtn.click(); return { autoRefreshed: true, detail: '检测到页面繁忙，已自动点击刷新重试…' }; }
      }
      return { pageError: true, detail: '页面繁忙，正在自动恢复…' };
    }

    // Filter out TikTok's 2.06s login splash video (both global ttwstatic.com and US tiktokcdn-us.com/obj/tiktok-web)!
    const allVideos = [...document.querySelectorAll('video')];
    const isLoginSplash = allVideos.some(v => isSplashAsset(v.currentSrc || v.src || ''));
    const videos = allVideos.filter(v => {
      const src = v.currentSrc || v.src || '';
      if (isSplashAsset(src)) return false;
      const box = v.getBoundingClientRect();
      return box.width >= 80 && box.height >= 80 && box.bottom > 0 && box.right > 0 &&
             box.top < innerHeight && box.left < innerWidth;
    });

    const player = videos.sort((a, b) => (b.clientHeight * b.clientWidth) - (a.clientHeight * a.clientWidth))[0];
    const playerSrc = player ? (player.currentSrc || player.src || '') : '';
    const isStalePlayer = !!(playerSrc && prevSrcs.has(playerSrc));

    if (player && !isStalePlayer) {
      if (shouldMute && !player.muted) player.muted = true;
      if (!player.dataset.ttdlPrimed || player.paused) {
        player.dataset.ttdlPrimed = '1';
        if (shouldMute) player.muted = true;
        void player.play().catch(() => {});
      }
    }

    const loginGate = isLoginSplash || (!player && /Log in to TikTok|登录\s*TikTok/i.test(bodyText));
    const unlockGate = !player && /Unlock episode|解锁本集/i.test(bodyText);
    const regionGate = !player && /(?:isn.t|not) available in your (?:country|region)|所在的?(?:国家|地区).{0,8}(?:不可用|无法)/i.test(bodyText);
    const unavailable = !player && !regionGate && /Video (?:is )?(?:currently )?unavailable|Couldn.t find this (?:video|page|episode)|视频(?:目前|暂时)?不可用|视频不存在/i.test(bodyText);
    const hasLoginGate = loginGate || unlockGate;

    function hydration(node) {
      try { return JSON.parse(node?.textContent); } catch { return undefined; }
    }

    const state = window.__ttdlEpisodeSource ??= {};
    if (state.item !== expectedId) {
      state.item = expectedId;
      state.detail = null;
      void fetch('/api/item/detail/?aid=1988&itemId=' + expectedId, { credentials: 'include', signal: AbortSignal.timeout(4500) })
        .then(r => r.ok ? r.json() : null)
        .then(d => {
          const item = d?.itemInfo?.itemStruct;
          if (String(item?.id) === expectedId && state.item === expectedId) state.detail = item;
        }).catch(() => {});

      const videoPagePath = /^[A-Za-z0-9_.]+$/.test(author || '')
        ? '/@' + author + '/video/' + expectedId
        : '/video/' + expectedId;
      void fetch(videoPagePath, { credentials: 'include', signal: AbortSignal.timeout(5500) })
        .then(r => r.ok ? r.text() : '')
        .then(html => {
          if (!html || state.item !== expectedId || state.detail) return;
          const doc = new DOMParser().parseFromString(html, 'text/html');
          const d = hydration(doc.querySelector('#__UNIVERSAL_DATA_FOR_REHYDRATION__'));
          const item = d?.__DEFAULT_SCOPE__?.['webapp.video-detail']?.itemInfo?.itemStruct;
          if (String(item?.id) === expectedId && state.item === expectedId) state.detail = item;
        }).catch(() => {});
    }

    const pageData = hydration(document.querySelector('#__UNIVERSAL_DATA_FOR_REHYDRATION__'));
    // 只取「是否登录」，不把账号信息带出页面
    const appContext = pageData?.__DEFAULT_SCOPE__?.['webapp.app-context'];
    const me = appContext?.user;
    const pageLoggedIn = appContext ? !!(me?.uid || me?.secUid || me?.uniqueId) : null;
    const matches = new Set();
    const seen = new Set();
    const skip = new Set(['return', '_owner', 'stateNode', 'ref', '_store', 'alternate']);
    function visit(roots, budget, maxDepth) {
      const queue = roots.map(v => [v, 0]);
      for (let i = 0; i < queue.length && budget > 0; i++) {
        const [val, depth] = queue[i];
        if (!val || typeof val !== 'object' || seen.has(val)) continue;
        seen.add(val);
        budget--;
        const ids = [val.id, valueId(val), val.itemId, val.item_id, val.videoId, val.aweme_id, val.video?.id];
        if (ids.some(id => String(id) === expectedId)) matches.add(val.video ?? val);
        if (depth >= maxDepth || queue.length > 16000) continue;
        for (const k of Object.keys(val).slice(0, 160)) {
          if (!skip.has(k) && val[k] && typeof val[k] === 'object') {
            queue.push([val[k], depth + 1]);
          }
        }
      }
    }
    function valueId(v) { return v && v.id; }

    const playerData = [];
    for (let node = player, d = 0; node && d < 8; node = node.parentElement, d++) {
      const keys = Object.keys(node);
      const pk = keys.find(k => k.startsWith('__reactProps$'));
      if (pk) playerData.push(node[pk]);
      const fk = keys.find(k => k.startsWith('__reactFiber$'));
      for (let fiber = fk ? node[fk] : null, h = 0; fiber && h < 7; fiber = fiber.return, h++) {
        playerData.push(fiber.memoizedProps, fiber.pendingProps, fiber.memoizedState, fiber.child);
      }
    }
    visit([state.detail], 120, 3);
    visit(playerData, 2800, 10);
    visit([pageData, window.__$UNIVERSAL_DATA$__, window.SIGI_STATE, hydration(document.querySelector('#SIGI_STATE'))], 2800, 12);

    const matchedDuration = [...matches].map(m => Number(m.duration ?? m.Duration)).find(n => Number.isFinite(n) && n >= 2);
    const livePlayerDuration = (!isStalePlayer && Number.isFinite(player?.duration) && player.duration >= 2) ? player.duration : 0;
    const duration = matchedDuration || livePlayerDuration || 0;

    function addresses(v) {
      if (Array.isArray(v)) return v.flatMap(addresses);
      if (typeof v === 'string') return /^https:\/\/.{1,8184}$/.test(v) && !isSplashAsset(v) ? [v] : [];
      if (!v || typeof v !== 'object') return [];
      return [v.url, v.urlList, v.UrlList, v.url_list].flatMap(addresses);
    }

    function trackKey(addr, track) {
      try {
        const u = new URL(addr);
        const suffix = new RegExp('/media-' + track + '-[^/]+/?$');
        const corr = u.searchParams.get('l');
        if (u.protocol === 'https:' && corr && suffix.test(u.pathname)) {
          return corr + '|' + u.pathname.replace(suffix, '');
        }
      } catch {}
      return null;
    }

    const allResourceNames = [
      ...performance.getEntriesByType('resource').map(e => e.name),
      ...(Array.isArray(capturedUrls) ? capturedUrls : [])
    ].filter(n => !isSplashAsset(n));

    const audioByKey = new Map();
    for (const name of allResourceNames) {
      const key = trackKey(name, 'audio');
      if (key) audioByKey.set(key, name);
    }

    const items = new Map();
    function add(addr, audio) {
      if (!addr || isSplashAsset(addr)) return;
      const ident = mediaIdentity(addr);
      if (ident && consumedSet.has(ident)) return;
      const key = trackKey(addr, 'video');
      audio = (key ? audioByKey.get(key) : null) || audio || '';
      if ((!key || audio) && (!items.has(addr) || audio)) {
        items.set(addr, { video: addr, audio: audio });
      }
    }

    for (const media of matches) {
      const variants = media.bitrateInfo ?? media.BitrateInfo ?? media.bit_rate;
      const explicitAudio = addresses([media.audioAddr, media.AudioAddr, media.audio_addr])[0] || '';
      const fields = [];
      if (Array.isArray(variants)) {
        const sorted = [...variants].sort((a, b) => (Number(b?.Bitrate || 0) - Number(a?.Bitrate || 0)));
        for (const v of sorted) fields.push(v.PlayAddr, v.playAddr, v.play_addr);
      }
      fields.push(media.playAddr, media.PlayAddr, media.PlayAddrStruct, media.play_addr,
                  media.downloadAddr, media.DownloadAddr, media.download_addr);
      for (const addr of addresses(fields)) add(addr, explicitAudio);
    }

    if (!isStalePlayer && videos.length === 1 && playerSrc.startsWith('https://')) {
      add(playerSrc, '');
    }

    if (!items.size && !isStalePlayer && player && playerSrc.startsWith('blob:') && livePlayerDuration > 0) {
      const durMatchesCatalog = expectedDur > 0 && Math.abs(livePlayerDuration - expectedDur) <= Math.max(3.6, expectedDur * 0.13);
      if (matches.size > 0 || durMatchesCatalog) {
        const observed = new Map();
        for (const name of allResourceNames) {
          const key = trackKey(name, 'video');
          const ident = mediaIdentity(name);
          if (key && audioByKey.has(key) && (!ident || !consumedSet.has(ident))) {
            observed.set(key, name);
          }
        }
        if (observed.size >= 1) {
          const latest = [...observed.values()].at(-1);
          if (latest) add(latest, '');
        }
      }
    }

    return {
      duration: duration || 0,
      matchedId: matches.size > 0,
      agent: navigator.userAgent,
      loginHint: hasLoginGate,
      loginGate, unlockGate, regionGate, unavailable, pageLoggedIn, page: performance.timeOrigin,
      candidates: [...items.values()].slice(0, 6),
      detail: hasLoginGate
        ? '需要美区 TikTok 登录态（可在右侧内置面板登录，或切换常用浏览器直下）'
        : (!duration ? '等待本集播放器加载媒体流…' : '正在高速拉取音画流…')
    };
  } catch (err) {
    return { error: String(err && err.message || err) };
  }
})(...(" + argsJson + "))";
        }

        /// <summary>
        /// Downloads, muxes, and verifies an ALREADY-RESOLVED EpisodeMediaSource (allowing concurrent pipelined downloads!).
        /// </summary>
        public static async Task<string> DownloadResolvedEpisodeAsync(
            DramaCatalog catalog,
            DramaEpisodeInfo episode,
            EpisodeMediaSource source,
            string dramaFolder,
            string episodeFileName,
            bool exportMp3,
            string proxyUrl,
            Func<CancellationToken, Task> waitIfPausedAsync,
            BrowserNativeDownloadDelegate browserDirectDownloadOrNull,
            Action<DownloadProgressUpdate> onProgress,
            CancellationToken ct)
        {
            Directory.CreateDirectory(dramaFolder);
            string targetMp4 = Path.Combine(dramaFolder, episodeFileName);

            if (File.Exists(targetMp4))
            {
                try
                {
                    await FfmpegProcessor.VerifyMp4Async(targetMp4, episode.Duration, allowLonger: true, ct).ConfigureAwait(false);
                    if (exportMp3)
                    {
                        string mp3Target = Path.Combine(dramaFolder, "MP3", Path.GetFileNameWithoutExtension(episodeFileName) + ".mp3");
                        if (!File.Exists(mp3Target))
                            await FfmpegProcessor.ExtractMp3Async(targetMp4, mp3Target, ct).ConfigureAwait(false);
                    }
                    return targetMp4;
                }
                catch
                {
                    try { File.Delete(targetMp4); } catch { }
                }
            }

            if (waitIfPausedAsync != null) await waitIfPausedAsync(ct).ConfigureAwait(false);

            string referer = BuildEpisodeUrl(catalog.DramaId, episode.Number);
            var allCandidates = new List<MediaCandidate>();
            if (source?.Candidates != null) allCandidates.AddRange(source.Candidates);
            if (episode.DirectCandidates != null)
            {
                foreach (var dc in episode.DirectCandidates)
                {
                    if (!allCandidates.Any(x => x.VideoUrl == dc.VideoUrl))
                        allCandidates.Add(dc);
                }
            }

            var validCandidates = allCandidates
                .Where(c => c != null && IsAllowedMediaUrl(c.VideoUrl) && (string.IsNullOrEmpty(c.AudioUrl) || IsAllowedMediaUrl(c.AudioUrl)))
                .Take(6)
                .ToList();

            if (validCandidates.Count == 0)
                throw new InvalidOperationException("未取得有效的 TikTok 视频流地址。");

            string userAgent = (!string.IsNullOrWhiteSpace(source?.UserAgent) && source.UserAgent.Length <= 512)
                ? source.UserAgent
                : DefaultUserAgent;
            string cookieHeader = source?.CookieHeader ?? "";
            double expectedDuration = (source != null && source.Duration > 0) ? source.Duration : episode.Duration;

            var failures = new List<string>();

            foreach (MediaCandidate pair in validCandidates)
            {
                ct.ThrowIfCancellationRequested();
                if (waitIfPausedAsync != null) await waitIfPausedAsync(ct).ConfigureAwait(false);

                string scratch = Path.Combine(dramaFolder, ".ttdl-" + Guid.NewGuid().ToString("N").Substring(0, 10));
                Directory.CreateDirectory(scratch);
                string stage = "高速下载画面";

                try
                {
                    string videoBin = Path.Combine(scratch, "video.bin");
                    string audioBin = Path.Combine(scratch, "audio.bin");
                    string completedMp4 = Path.Combine(scratch, "episode.mp4");

                    await DownloadTrackFastAsync(
                        pair.VideoUrl,
                        videoBin,
                        referer,
                        userAgent,
                        cookieHeader,
                        proxyUrl,
                        browserDirectDownloadOrNull,
                        waitIfPausedAsync,
                        (bytes, total, speed) => onProgress?.Invoke(new DownloadProgressUpdate
                        {
                            Stage = "下载画面",
                            BytesReceived = bytes,
                            TotalBytes = total,
                            SpeedBytesPerSec = speed
                        }),
                        ct).ConfigureAwait(false);

                    bool hasSeparateAudio = !string.IsNullOrWhiteSpace(pair.AudioUrl);
                    if (hasSeparateAudio)
                    {
                        stage = "高速下载音轨";
                        await DownloadTrackFastAsync(
                            pair.AudioUrl,
                            audioBin,
                            referer,
                            userAgent,
                            cookieHeader,
                            proxyUrl,
                            browserDirectDownloadOrNull,
                            waitIfPausedAsync,
                            (bytes, total, speed) => onProgress?.Invoke(new DownloadProgressUpdate
                            {
                                Stage = "下载音轨",
                                BytesReceived = bytes,
                                TotalBytes = total,
                                SpeedBytesPerSec = speed
                            }),
                            ct).ConfigureAwait(false);
                    }

                    stage = "封装 MP4";
                    onProgress?.Invoke(new DownloadProgressUpdate { Stage = "无损合成 MP4…" });
                    await FfmpegProcessor.MuxToMp4Async(videoBin, hasSeparateAudio ? audioBin : null, completedMp4, ct).ConfigureAwait(false);

                    stage = "快速校验";
                    onProgress?.Invoke(new DownloadProgressUpdate { Stage = "极速音画校验…" });
                    await FfmpegProcessor.VerifyMp4Async(completedMp4, expectedDuration, allowLonger: true, ct).ConfigureAwait(false);

                    ct.ThrowIfCancellationRequested();
                    if (File.Exists(targetMp4)) File.Delete(targetMp4);
                    File.Move(completedMp4, targetMp4);

                    if (exportMp3)
                    {
                        onProgress?.Invoke(new DownloadProgressUpdate { Stage = "导出 MP3…" });
                        string mp3Target = Path.Combine(dramaFolder, "MP3", Path.GetFileNameWithoutExtension(episodeFileName) + ".mp3");
                        await FfmpegProcessor.ExtractMp3Async(targetMp4, mp3Target, ct).ConfigureAwait(false);
                    }

                    return targetMp4;
                }
                catch (OperationCanceledException)
                {
                    throw;
                }
                catch (Exception ex)
                {
                    string reason = stage + ": " + ex.Message;
                    if (!failures.Contains(reason)) failures.Add(reason);
                }
                finally
                {
                    try { Directory.Delete(scratch, true); } catch { }
                }
            }

            throw new InvalidOperationException("下载未成功：" + string.Join("；", failures.Take(2)));
        }

        private static async Task DownloadTrackFastAsync(
            string mediaUrl,
            string targetFile,
            string referer,
            string userAgent,
            string cookieHeader,
            string proxyUrl,
            BrowserNativeDownloadDelegate browserDirectOrNull,
            Func<CancellationToken, Task> waitIfPausedAsync,
            Action<long, long?, double> onBytes,
            CancellationToken ct)
        {
            Exception lastErr = null;

            // Priority 1: Direct Browser Native Streaming (uses Chrome/Edge/Chromium's own QUIC + VPN/Proxy stack at full speed!)
            if (browserDirectOrNull != null)
            {
                try
                {
                    bool handled = await browserDirectOrNull(mediaUrl, referer, targetFile, onBytes, ct).ConfigureAwait(false);
                    if (handled && File.Exists(targetFile) && new FileInfo(targetFile).Length > 1024)
                    {
                        return;
                    }
                }
                catch (OperationCanceledException) { throw; }
                catch (Exception ex)
                {
                    lastErr = ex;
                    try { if (File.Exists(targetFile)) File.Delete(targetFile); } catch { }
                }
            }

            // Priority 2: Multi-Segment 4x Parallel HTTP Range Engine with Auto-Detected Local Proxy!
            string[] cookieModes = !string.IsNullOrWhiteSpace(cookieHeader)
                ? new[] { cookieHeader, "" }
                : new[] { "" };

            foreach (string ck in cookieModes)
            {
                try
                {
                    await DownloadTrackParallelHttpAsync(mediaUrl, targetFile, referer, userAgent, ck, proxyUrl, waitIfPausedAsync, onBytes, ct).ConfigureAwait(false);
                    return;
                }
                catch (OperationCanceledException) { throw; }
                catch (Exception ex)
                {
                    lastErr = ex;
                    try { if (File.Exists(targetFile)) File.Delete(targetFile); } catch { }
                }
            }

            throw lastErr ?? new InvalidOperationException("媒体流下载失败");
        }

        private static async Task DownloadTrackParallelHttpAsync(
            string initialUrl,
            string targetFile,
            string referer,
            string userAgent,
            string cookieHeader,
            string proxyUrl,
            Func<CancellationToken, Task> waitIfPausedAsync,
            Action<long, long?, double> onBytes,
            CancellationToken ct)
        {
            IWebProxy proxy = ResolveProxy(proxyUrl);

            // Step 1: Resolve redirects & probe Range capability with fast 7s timeout!
            string resolvedUrl = initialUrl;
            long? totalLength = null;
            bool supportsRange = false;

            for (int redir = 0; redir < 5; redir++)
            {
                if (!IsAllowedMediaUrl(resolvedUrl))
                    throw new InvalidOperationException("不受支持的媒体域名");

                var probeReq = (HttpWebRequest)WebRequest.Create(resolvedUrl);
                probeReq.Method = "GET";
                probeReq.AllowAutoRedirect = false;
                probeReq.Referer = referer;
                probeReq.UserAgent = userAgent;
                probeReq.Headers[HttpRequestHeader.AcceptEncoding] = "identity";
                probeReq.AddRange(0, 0);
                probeReq.Timeout = 7000;
                probeReq.ReadWriteTimeout = 8000;
                probeReq.Proxy = proxy;
                if (!string.IsNullOrWhiteSpace(cookieHeader))
                    probeReq.Headers[HttpRequestHeader.Cookie] = cookieHeader;

                HttpWebResponse probeResp;
                try
                {
                    using (ct.Register(() => { try { probeReq.Abort(); } catch { } }))
                    {
                        probeResp = (HttpWebResponse)await probeReq.GetResponseAsync().ConfigureAwait(false);
                    }
                }
                catch (WebException wex) when (wex.Response is HttpWebResponse errR)
                {
                    int code = (int)errR.StatusCode;
                    errR.Dispose();
                    throw new InvalidOperationException("HTTP " + code);
                }

                using (probeResp)
                {
                    int st = (int)probeResp.StatusCode;
                    if (st == 301 || st == 302 || st == 303 || st == 307 || st == 308)
                    {
                        string loc = probeResp.Headers["Location"];
                        if (string.IsNullOrWhiteSpace(loc)) throw new InvalidOperationException("重定向缺少目标");
                        resolvedUrl = new Uri(new Uri(resolvedUrl), loc).AbsoluteUri;
                        continue;
                    }

                    if (st == 206)
                    {
                        Match m = RxContentRange.Match((probeResp.Headers["Content-Range"] ?? "").Trim());
                        if (m.Success)
                        {
                            totalLength = long.Parse(m.Groups[3].Value);
                            supportsRange = true;
                        }
                    }
                    else if (st == 200)
                    {
                        // Server ignored Range: stream directly from this response!
                        long cl = probeResp.ContentLength;
                        totalLength = cl > 0 ? (long?)cl : null;
                        await SaveSingleStreamResponseAsync(probeResp, targetFile, totalLength, waitIfPausedAsync, onBytes, ct).ConfigureAwait(false);
                        return;
                    }
                    else
                    {
                        throw new InvalidOperationException("HTTP " + st);
                    }
                    break;
                }
            }

            if (!supportsRange || !totalLength.HasValue || totalLength.Value <= 0)
                throw new InvalidOperationException("无法确定媒体长度");
            if (totalLength.Value > MaxEpisodeBytes)
                throw new InvalidOperationException("媒体体积超限");

            long fileSize = totalLength.Value;
            // Use 4 parallel range connections for files >= 1.2 MB, 1 connection for tiny tracks
            int segments = fileSize >= 1200 * 1024 ? 4 : 1;

            using (var preAlloc = new FileStream(targetFile, FileMode.CreateNew, FileAccess.Write, FileShare.ReadWrite))
            {
                preAlloc.SetLength(fileSize);
            }

            long totalReceived = 0;
            long windowBytes = 0;
            long lastReportMs = 0;
            double currentSpeed = 0;
            var swSpeed = Stopwatch.StartNew();
            object meterLock = new object();

            long partSize = fileSize / segments;
            var tasks = new Task[segments];

            for (int idx = 0; idx < segments; idx++)
            {
                long segStart = idx * partSize;
                long segEnd = (idx == segments - 1) ? (fileSize - 1) : ((idx + 1) * partSize - 1);

                tasks[idx] = Task.Run(async () =>
                {
                    long cursor = segStart;
                    int retries = 0;
                    while (cursor <= segEnd)
                    {
                        ct.ThrowIfCancellationRequested();
                        if (waitIfPausedAsync != null) await waitIfPausedAsync(ct).ConfigureAwait(false);

                        try
                        {
                            var req = (HttpWebRequest)WebRequest.Create(resolvedUrl);
                            req.Method = "GET";
                            req.AllowAutoRedirect = true;
                            req.Referer = referer;
                            req.UserAgent = userAgent;
                            req.Headers[HttpRequestHeader.AcceptEncoding] = "identity";
                            req.AddRange(cursor, segEnd);
                            req.Timeout = 10000;
                            req.ReadWriteTimeout = 15000;
                            req.Proxy = proxy;
                            if (!string.IsNullOrWhiteSpace(cookieHeader))
                                req.Headers[HttpRequestHeader.Cookie] = cookieHeader;

                            using (ct.Register(() => { try { req.Abort(); } catch { } }))
                            using (var resp = (HttpWebResponse)await req.GetResponseAsync().ConfigureAwait(false))
                            {
                                if ((int)resp.StatusCode != 206)
                                    throw new InvalidOperationException("分段返回 HTTP " + (int)resp.StatusCode);

                                using (Stream ns = resp.GetResponseStream())
                                using (var fs = new FileStream(targetFile, FileMode.Open, FileAccess.Write, FileShare.ReadWrite, 65536, useAsync: true))
                                {
                                    fs.Position = cursor;
                                    byte[] buf = new byte[65536];
                                    while (cursor <= segEnd)
                                    {
                                        ct.ThrowIfCancellationRequested();
                                        if (waitIfPausedAsync != null) await waitIfPausedAsync(ct).ConfigureAwait(false);

                                        int maxNeed = (int)Math.Min(buf.Length, segEnd - cursor + 1);
                                        int read = await ns.ReadAsync(buf, 0, maxNeed, ct).ConfigureAwait(false);
                                        if (read <= 0) break;

                                        await fs.WriteAsync(buf, 0, read, ct).ConfigureAwait(false);
                                        cursor += read;

                                        bool reportNow = false;
                                        long snapTotal = 0;
                                        double snapSpeed = 0;
                                        lock (meterLock)
                                        {
                                            totalReceived += read;
                                            windowBytes += read;
                                            long elapsed = swSpeed.ElapsedMilliseconds;
                                            if (elapsed - lastReportMs >= 160)
                                            {
                                                double dt = (elapsed - lastReportMs) / 1000.0;
                                                if (dt > 0.04)
                                                {
                                                    currentSpeed = windowBytes / dt;
                                                    windowBytes = 0;
                                                }
                                                lastReportMs = elapsed;
                                                reportNow = true;
                                            }
                                            snapTotal = totalReceived;
                                            snapSpeed = currentSpeed;
                                        }

                                        if (reportNow)
                                            onBytes?.Invoke(snapTotal, fileSize, snapSpeed);
                                    }
                                }
                            }
                        }
                        catch (OperationCanceledException) { throw; }
                        catch
                        {
                            if (++retries > 2) throw;
                            await Task.Delay(300 * retries, ct).ConfigureAwait(false);
                        }
                    }
                }, ct);
            }

            await Task.WhenAll(tasks).ConfigureAwait(false);
            onBytes?.Invoke(fileSize, fileSize, currentSpeed);
        }

        private static async Task SaveSingleStreamResponseAsync(
            HttpWebResponse resp,
            string targetFile,
            long? totalLength,
            Func<CancellationToken, Task> waitIfPausedAsync,
            Action<long, long?, double> onBytes,
            CancellationToken ct)
        {
            long received = 0;
            long winBytes = 0;
            long lastMs = 0;
            double speed = 0;
            var sw = Stopwatch.StartNew();

            using (Stream ns = resp.GetResponseStream())
            using (var fs = new FileStream(targetFile, FileMode.CreateNew, FileAccess.Write, FileShare.None, 65536, useAsync: true))
            {
                byte[] buf = new byte[65536];
                while (true)
                {
                    ct.ThrowIfCancellationRequested();
                    if (waitIfPausedAsync != null) await waitIfPausedAsync(ct).ConfigureAwait(false);

                    int r = await ns.ReadAsync(buf, 0, buf.Length, ct).ConfigureAwait(false);
                    if (r <= 0) break;
                    received += r;
                    winBytes += r;
                    if (received > MaxEpisodeBytes) throw new InvalidOperationException("体积超限");

                    await fs.WriteAsync(buf, 0, r, ct).ConfigureAwait(false);

                    long el = sw.ElapsedMilliseconds;
                    if (el - lastMs >= 160)
                    {
                        double dt = (el - lastMs) / 1000.0;
                        if (dt > 0.04) { speed = winBytes / dt; winBytes = 0; }
                        lastMs = el;
                        onBytes?.Invoke(received, totalLength, speed);
                    }
                }
                await fs.FlushAsync(ct).ConfigureAwait(false);
            }
            if (received < 1024 || (totalLength.HasValue && received != totalLength.Value))
                throw new InvalidOperationException("下载流不完整");
            onBytes?.Invoke(received, totalLength, speed);
        }

        public static void WriteDramaManifestFiles(DramaCatalog catalog, string dramaFolder, HashSet<int> savedEpisodes, AppSettings settings)
        {
            try
            {
                if (catalog == null || catalog.IsSingleVideo) return;
                Directory.CreateDirectory(dramaFolder);
                string platLabel = PlatformNames.GetDisplayLabel(catalog.Platform);
                var sb = new StringBuilder();
                sb.AppendLine("========================================");
                sb.AppendLine("  " + platLabel + " 下载清单");
                sb.AppendLine("========================================");
                sb.AppendLine("标题：" + catalog.Title);
                sb.AppendLine("标识 ID：" + catalog.DramaId);
                if (!string.IsNullOrWhiteSpace(catalog.AuthorUniqueId) || !string.IsNullOrWhiteSpace(catalog.AuthorNickname))
                {
                    string authorLine = !string.IsNullOrWhiteSpace(catalog.AuthorNickname)
                        ? catalog.AuthorNickname
                        : ("@" + catalog.AuthorUniqueId);
                    sb.AppendLine("创作者：" + authorLine);
                }
                sb.AppendLine("总集数：" + catalog.TotalEpisodes + " 集（已下载 " + savedEpisodes.Count + " 集）");
                sb.AppendLine("原始链接：" + catalog.SourceLink);
                sb.AppendLine("更新时间：" + DateTime.Now.ToString("yyyy-MM-dd HH:mm:ss"));
                if (!string.IsNullOrWhiteSpace(catalog.Description))
                {
                    sb.AppendLine();
                    sb.AppendLine("内容简介：");
                    sb.AppendLine(catalog.Description);
                }
                sb.AppendLine();
                sb.AppendLine("分集列表：");
                foreach (var kv in catalog.Episodes)
                {
                    string fileName = settings.ResolveEpisodeFileName(catalog, kv.Key);
                    bool exists = savedEpisodes.Contains(kv.Key) || File.Exists(Path.Combine(dramaFolder, fileName));
                    string itemUrl = !string.IsNullOrWhiteSpace(kv.Value.PageUrl)
                        ? kv.Value.PageUrl
                        : (catalog.Platform == PlatformNames.TikTok ? BuildEpisodeUrl(catalog.DramaId, kv.Key) : catalog.SourceLink);
                    sb.AppendFormat("  [{0}] 第 {1:D3} 集  ({2:F0} 秒)  -> {3}  ({4})",
                        exists ? "✓" : " ",
                        kv.Key,
                        kv.Value.Duration,
                        fileName,
                        itemUrl);
                    sb.AppendLine();
                }

                File.WriteAllText(Path.Combine(dramaFolder, "剧集目录.txt"), sb.ToString(), new UTF8Encoding(false));
            }
            catch { }
        }
    }
}
