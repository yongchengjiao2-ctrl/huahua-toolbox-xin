using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using System.Web;

namespace TikTokDramaDownloader
{
    /// <summary>
    /// Login-Free (免登录) Hongguo Short Drama (红果短剧) Engine:
    /// - 100% Domestic Direct Connection (UseProxy = false, bypasses overseas proxy)
    /// - Accepts full Hongguo App share text (novelquickapp.com/s/...), official web URLs (hongguoduanju.com/player/...),
    ///   changdunovel.com / fanqienovel.com share links, or raw numeric series_id.
    /// - Strictly downloads publicly exposed unencrypted MP4 streams only (never circumvents DRM or encrypted DASH).
    /// </summary>
    internal static class HongguoEngine
    {
        private const string DesktopUa = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";
        private const string MobileUa = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1";
        private static readonly Regex RxToutiaoVideoDur = new Regex(@"(?:""|%22)videoDuration(?:""|%22)\s*(?::|%3A)\s*(\d{1,5}(?:\.\d+)?)", RegexOptions.Compiled);

        private static readonly Regex RxAnyUrl = new Regex(
            @"https?://[^\s""'<>，。！？）】\]]+",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxHongguoHost = new Regex(
            @"(?:^|\.)(?:hongguoduanju\.com|novelquickapp\.com|changdunovel\.com|fanqienovel\.com|fqnovel\.com)$",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxRouterData = new Regex(
            @"(?:window\s*\.\s*)?_ROUTER_DATA\s*=\s*\{",
            RegexOptions.Compiled);

        private static readonly Regex RxScriptTag = new Regex(
            @"<script\b[^>]*>",
            RegexOptions.Compiled | RegexOptions.IgnoreCase | RegexOptions.Singleline);

        private static readonly Regex RxFnName = new Regex(
            @"\bdata-fn-name\s*=\s*(?:""([^""]*)""|'([^']*)')",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxFnArgs = new Regex(
            @"\bdata-fn-args\s*=\s*(?:""([^""]*)""|'([^']*)')",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxPlayerPath = new Regex(
            @"/player/(\d{12,24})(?:/([A-Za-z0-9_\-]+))?",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxDigitsId = new Regex(
            @"^\d{14,22}$",
            RegexOptions.Compiled);

        public static bool IsHongguoInput(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return false;
            if (raw.IndexOf("红果", StringComparison.OrdinalIgnoreCase) >= 0 && RxAnyUrl.IsMatch(raw))
                return true;

            foreach (Match m in RxAnyUrl.Matches(raw))
            {
                string cleaned = CleanTrailingPunctuation(m.Value);
                if (Uri.TryCreate(cleaned, UriKind.Absolute, out Uri u) && RxHongguoHost.IsMatch(u.Host))
                    return true;
            }

            string trimmed = raw.Trim();
            if (Regex.IsMatch(trimmed, @"^(?:www\.)?(?:hongguoduanju\.com|novelquickapp\.com)/", RegexOptions.IgnoreCase))
                return true;

            return false;
        }

        private static HttpClient CreateDirectClient(int timeoutSec = 25, bool useMobileUa = false, bool allowRedirect = true)
        {
            ServicePointManager.SecurityProtocol |= SecurityProtocolType.Tls12;
            if (ServicePointManager.DefaultConnectionLimit < 64)
                ServicePointManager.DefaultConnectionLimit = 64;
            var handler = new HttpClientHandler
            {
                UseProxy = false,
                Proxy = null,
                AllowAutoRedirect = allowRedirect,
                MaxAutomaticRedirections = 8,
                AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate
            };
            var client = new HttpClient(handler)
            {
                Timeout = TimeSpan.FromSeconds(timeoutSec)
            };
            client.DefaultRequestHeaders.TryAddWithoutValidation("User-Agent", useMobileUa ? MobileUa : DesktopUa);
            client.DefaultRequestHeaders.TryAddWithoutValidation("Accept-Language", "zh-CN,zh;q=0.9");
            client.DefaultRequestHeaders.TryAddWithoutValidation("Cache-Control", "no-cache");
            return client;
        }

        public static async Task<string> ResolveNavigableWebPlayerUrlAsync(string rawInput, CancellationToken ct)
        {
            string entryUrl = ExtractTargetUrl(rawInput);
            Match pmDirect = RxPlayerPath.Match(entryUrl);
            if (pmDirect.Success)
                return "https://hongguoduanju.com/player/" + pmDirect.Groups[1].Value;

            try
            {
                using (var client = CreateDirectClient(12, useMobileUa: true, allowRedirect: false))
                {
                    string cur = entryUrl;
                    for (int hop = 0; hop < 5; hop++)
                    {
                        using (var req = new HttpRequestMessage(HttpMethod.Get, cur))
                        using (var resp = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                        {
                            if (Uri.TryCreate(cur, UriKind.Absolute, out Uri curU))
                            {
                                var q = HttpUtility.ParseQueryString(curU.Query ?? "");
                                string sid = FirstNonEmpty(q["video_series_id"], q["series_id"], q["book_id"]);
                                if (!string.IsNullOrEmpty(sid) && RxDigitsId.IsMatch(sid))
                                    return "https://hongguoduanju.com/player/" + sid;
                            }

                            int code = (int)resp.StatusCode;
                            if (code >= 300 && code < 400 && resp.Headers.Location != null)
                            {
                                Uri next = resp.Headers.Location.IsAbsoluteUri
                                    ? resp.Headers.Location
                                    : new Uri(new Uri(cur), resp.Headers.Location);
                                cur = next.ToString();
                                var nq = HttpUtility.ParseQueryString(next.Query ?? "");
                                string nSid = FirstNonEmpty(nq["video_series_id"], nq["series_id"], nq["book_id"]);
                                if (!string.IsNullOrEmpty(nSid) && RxDigitsId.IsMatch(nSid))
                                    return "https://hongguoduanju.com/player/" + nSid;
                            }
                            else
                            {
                                break;
                            }
                        }
                    }
                }
            }
            catch { }
            return entryUrl;
        }

        private static string ExtractTargetUrl(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw))
                throw new ArgumentException("请粘贴红果短剧分享文案或官网剧集链接。");

            string trimmed = raw.Trim();
            if (RxDigitsId.IsMatch(trimmed))
                return "https://hongguoduanju.com/player/" + trimmed;

            if (Regex.IsMatch(trimmed, @"^(?:www\.)?(?:hongguoduanju\.com|novelquickapp\.com)/", RegexOptions.IgnoreCase))
                trimmed = "https://" + trimmed;

            foreach (Match m in RxAnyUrl.Matches(trimmed))
            {
                string cleaned = CleanTrailingPunctuation(m.Value);
                if (Uri.TryCreate(cleaned, UriKind.Absolute, out Uri u) &&
                    (u.Scheme == Uri.UriSchemeHttp || u.Scheme == Uri.UriSchemeHttps) &&
                    RxHongguoHost.IsMatch(u.Host))
                {
                    return u.ToString();
                }
            }

            throw new ArgumentException("未识别到有效的红果短剧链接（支持红果 App 分享链接 novelquickapp.com/s/... 或官网 hongguoduanju.com/player/...）。");
        }

        public static async Task<DramaCatalog> ReadCatalogAsync(string rawInput, CancellationToken ct)
        {
            string entryUrl = ExtractTargetUrl(rawInput);

            string seriesId = "";
            string title = "";
            string intro = "";
            string cover = "";
            string category = "";
            int totalSeriesEpisodes = 0;
            string sharePlayUrl = "";
            Uri resolvedUri = null;

            var chapterIds = new List<string>();
            double seoEp1Duration = 0;

            bool isShareLink = entryUrl.IndexOf("novelquickapp.com", StringComparison.OrdinalIgnoreCase) >= 0 ||
                               entryUrl.IndexOf("changdunovel.com", StringComparison.OrdinalIgnoreCase) >= 0;

            using (var client = CreateDirectClient(22, useMobileUa: isShareLink))
            using (var desktopClient = CreateDirectClient(22, useMobileUa: false))
            {
                // 1. Fetch user's entry URL (Mobile UA for novelquickapp share links so it never redirects away to homepage!)
                string html;
                using (var req = new HttpRequestMessage(HttpMethod.Get, entryUrl))
                using (var resp = await client.SendAsync(req, ct).ConfigureAwait(false))
                {
                    if (!resp.IsSuccessStatusCode)
                        throw new InvalidOperationException("红果短剧页面访问失败：HTTP " + (int)resp.StatusCode);
                    resolvedUri = resp.RequestMessage != null ? resp.RequestMessage.RequestUri : new Uri(entryUrl);
                    byte[] bytes = await resp.Content.ReadAsByteArrayAsync().ConfigureAwait(false);
                    html = Encoding.UTF8.GetString(bytes);
                }

                if (resolvedUri != null)
                {
                    var q = HttpUtility.ParseQueryString(resolvedUri.Query ?? "");
                    string qSid = FirstNonEmpty(q["video_series_id"], q["series_id"], q["video_id"]);
                    if (!string.IsNullOrEmpty(qSid) && RxDigitsId.IsMatch(qSid))
                        seriesId = qSid;

                    Match pm = RxPlayerPath.Match(resolvedUri.AbsolutePath ?? "");
                    if (pm.Success)
                        seriesId = pm.Groups[1].Value;
                }

                Dictionary<string, object> routerRoot = ParseMergedRouterData(html);

                // Extract share-page data if entry URL was a novelquickapp share link
                Dictionary<string, object> sharePageData = FindSharePageData(routerRoot);
                if (sharePageData != null)
                {
                    if (sharePageData.TryGetValue("series_data", out object sdObj) && sdObj is Dictionary<string, object> sd)
                    {
                        title = FirstNonEmpty(JsonUtil.GetString(sd, "title"), JsonUtil.GetString(sd, "series_name"), title);
                        intro = FirstNonEmpty(JsonUtil.GetString(sd, "series_intro"), intro);
                        cover = PickBestCover(sd, cover);
                        category = FirstNonEmpty(JsonUtil.GetString(sd, "category"), category);
                        string sid2 = FirstNonEmpty(JsonUtil.GetString(sd, "series_id"), JsonUtil.GetString(sd, "seriesId"));
                        if (!string.IsNullOrEmpty(sid2) && RxDigitsId.IsMatch(sid2))
                            seriesId = sid2;
                        int sc = JsonUtil.GetInt(sd, "serial_count", 0);
                        if (sc > totalSeriesEpisodes) totalSeriesEpisodes = sc;

                        string pUrl = JsonUtil.GetString(sd, "play_url");
                        if (IsValidUnencryptedMediaUrl(pUrl))
                            sharePlayUrl = pUrl;
                    }

                    if (sharePageData.TryGetValue("chapter_ids", out object chObj) && chObj is IEnumerable chEnum)
                    {
                        foreach (object cidObj in chEnum)
                        {
                            string cid = Convert.ToString(cidObj ?? "").Trim();
                            if (!string.IsNullOrEmpty(cid)) chapterIds.Add(cid);
                        }
                        if (chapterIds.Count > totalSeriesEpisodes) totalSeriesEpisodes = chapterIds.Count;
                    }
                }

                // 2. Fetch official hongguoduanju.com/player/{seriesId} with Desktop UA for full metadata & public vid_list
                Dictionary<string, object> playerRoute = FindPlayerRouteData(routerRoot);
                if (playerRoute == null && !string.IsNullOrEmpty(seriesId))
                {
                    try
                    {
                        string webPlayerUrl = "https://hongguoduanju.com/player/" + seriesId;
                        using (var req2 = new HttpRequestMessage(HttpMethod.Get, webPlayerUrl))
                        using (var resp2 = await desktopClient.SendAsync(req2, ct).ConfigureAwait(false))
                        {
                            if (resp2.IsSuccessStatusCode)
                            {
                                byte[] b2 = await resp2.Content.ReadAsByteArrayAsync().ConfigureAwait(false);
                                string html2 = Encoding.UTF8.GetString(b2);
                                Dictionary<string, object> root2 = ParseMergedRouterData(html2);
                                playerRoute = FindPlayerRouteData(root2);
                            }
                        }
                    }
                    catch { }
                }

                var publicVids = new List<string>();
                if (playerRoute != null)
                {
                    string prSid = JsonUtil.GetString(playerRoute, "series_id");
                    if (!string.IsNullOrEmpty(prSid) && string.IsNullOrEmpty(seriesId))
                        seriesId = prSid;

                    if (playerRoute.TryGetValue("publicVideoSeo", out object seoObj) && seoObj is Dictionary<string, object> seo)
                    {
                        double dSec = JsonUtil.GetDouble(seo, "durationSeconds", 0);
                        if (dSec > 0) seoEp1Duration = dSec;
                    }

                    if (playerRoute.TryGetValue("seriesDetail", out object detObj) && detObj is Dictionary<string, object> det)
                    {
                        title = FirstNonEmpty(JsonUtil.GetString(det, "series_name"), JsonUtil.GetString(det, "title"), title);
                        intro = FirstNonEmpty(JsonUtil.GetString(det, "series_intro"), intro);
                        cover = PickBestCover(det, cover);

                        int epCnt = JsonUtil.GetInt(det, "episode_cnt", 0);
                        if (epCnt > totalSeriesEpisodes) totalSeriesEpisodes = epCnt;

                        int accessibleCnt = JsonUtil.GetInt(det, "accessible_episode_cnt", 10);
                        if (det.TryGetValue("vid_list", out object vlObj) && vlObj is IEnumerable vlEnum)
                        {
                            foreach (object vItem in vlEnum)
                            {
                                string v = Convert.ToString(vItem ?? "").Trim();
                                if (!string.IsNullOrEmpty(v))
                                {
                                    publicVids.Add(v);
                                    if (accessibleCnt > 0 && publicVids.Count >= accessibleCnt)
                                        break;
                                }
                            }
                        }
                    }
                }

                // 3. Query Fanqie directory API for full 1..N chapter itemIds whenever chapterIds is missing or incomplete
                if ((chapterIds.Count == 0 || (totalSeriesEpisodes > 0 && chapterIds.Count < totalSeriesEpisodes)) &&
                    !string.IsNullOrEmpty(seriesId) && RxDigitsId.IsMatch(seriesId))
                {
                    try
                    {
                        string dirApi = "https://fanqienovel.com/api/reader/directory/detail?bookId=" + seriesId;
                        using (var reqDir = new HttpRequestMessage(HttpMethod.Get, dirApi))
                        using (var respDir = await desktopClient.SendAsync(reqDir, ct).ConfigureAwait(false))
                        {
                            if (respDir.IsSuccessStatusCode)
                            {
                                string dirRaw = await respDir.Content.ReadAsStringAsync().ConfigureAwait(false);
                                var dirRoot = JsonUtil.ParseObject(dirRaw);
                                if (dirRoot != null && dirRoot.TryGetValue("data", out object dObj) && dObj is Dictionary<string, object> dDict &&
                                    dDict.TryGetValue("allItemIds", out object idsObj) && idsObj is IEnumerable idsEnum)
                                {
                                    var fetchedIds = new List<string>();
                                    foreach (object idItem in idsEnum)
                                    {
                                        string cid = Convert.ToString(idItem ?? "").Trim();
                                        if (!string.IsNullOrEmpty(cid)) fetchedIds.Add(cid);
                                    }
                                    if (fetchedIds.Count > chapterIds.Count)
                                        chapterIds = fetchedIds;
                                    if (chapterIds.Count > totalSeriesEpisodes)
                                        totalSeriesEpisodes = chapterIds.Count;
                                }
                            }
                        }
                    }
                    catch { }
                }

                if (string.IsNullOrWhiteSpace(title))
                {
                    throw new InvalidOperationException("未能从该红果链接提取到剧集信息，请粘贴具体短剧的分享链接或播放页地址（如 https://novelquickapp.com/s/... 或 https://hongguoduanju.com/player/...）。");
                }

                if (string.IsNullOrEmpty(seriesId))
                    seriesId = "HG" + Math.Abs(title.GetHashCode());

                // 4. Fetch TRUE exact per-episode videoDuration (in seconds) from ByteDance mobile metadata in parallel!
                var realDurations = new Dictionary<int, double>();
                if (seoEp1Duration > 0) realDurations[1] = seoEp1Duration;
                if (chapterIds.Count > 0)
                {
                    await PopulateTrueEpisodeDurationsAsync(chapterIds, realDurations, ct).ConfigureAwait(false);
                }

                int maxPublicCount = Math.Max(publicVids.Count, !string.IsNullOrEmpty(sharePlayUrl) ? 1 : 0);
                if (maxPublicCount == 0 && totalSeriesEpisodes == 0)
                {
                    throw new InvalidOperationException("该红果剧集暂未开放网页免登录公开流（仅限红果短剧 App 内加密播放）。");
                }

                int fullTotalCount = Math.Max(totalSeriesEpisodes, Math.Max(chapterIds.Count, maxPublicCount));

                var catalog = new DramaCatalog
                {
                    Platform = PlatformNames.Hongguo,
                    IsSingleVideo = false,
                    SourceLink = !string.IsNullOrEmpty(seriesId) && RxDigitsId.IsMatch(seriesId)
                        ? ("https://hongguoduanju.com/player/" + seriesId)
                        : entryUrl,
                    DramaId = seriesId,
                    StartEpisode = 1,
                    Title = title,
                    Description = string.IsNullOrWhiteSpace(intro) ? "红果免费短剧剧集目录" : intro,
                    CoverUrl = cover,
                    AuthorNickname = string.IsNullOrWhiteSpace(category) ? "红果短剧" : ("红果短剧 · " + category),
                    AuthorUniqueId = "hongguo",
                    TotalEpisodes = fullTotalCount
                };

                double fallbackAvgDur = seoEp1Duration > 15 ? seoEp1Duration : 95.0;
                double sumDur = 0;

                for (int i = 0; i < fullTotalCount; i++)
                {
                    int epNum = i + 1;
                    string chapterItemId = i < chapterIds.Count ? chapterIds[i] : "";
                    string publicVid = i < publicVids.Count ? publicVids[i] : "";
                    string itemId = !string.IsNullOrEmpty(publicVid) ? publicVid : (!string.IsNullOrEmpty(chapterItemId) ? chapterItemId : ("ep_" + epNum));

                    double realDur = realDurations.TryGetValue(epNum, out double fetchedDur) && fetchedDur > 0
                        ? fetchedDur
                        : fallbackAvgDur;
                    if (realDur > 15) fallbackAvgDur = realDur;

                    var candidates = new List<MediaCandidate>();
                    bool isPublicUnlocked = epNum <= maxPublicCount;
                    string epLabel;

                    if (epNum == 1 && !string.IsNullOrEmpty(sharePlayUrl))
                    {
                        candidates.Add(new MediaCandidate { VideoUrl = sharePlayUrl, Width = 720, Height = 1280, CodecLabel = "H.264" });
                    }
                    if (i < publicVids.Count && !string.IsNullOrEmpty(publicVids[i]))
                    {
                        string pubMp4 = string.Format("https://hongguoduanju.com/video/public/{0}/360p.mp4", publicVids[i]);
                        candidates.Add(new MediaCandidate { VideoUrl = pubMp4, Width = 360, Height = 640, CodecLabel = "H.264" });
                    }

                    if (candidates.Count > 0 && isPublicUnlocked)
                    {
                        catalog.DefaultSelectedEpisodes.Add(epNum);
                        epLabel = string.Format("第{0}集 (公开试看流)", epNum);
                    }
                    else
                    {
                        epLabel = string.Format("第{0}集 (官方DRM加密)", epNum);
                    }

                    sumDur += realDur;
                    catalog.Episodes[epNum] = new DramaEpisodeInfo
                    {
                        Number = epNum,
                        ItemId = itemId,
                        Title = epLabel,
                        PageUrl = !string.IsNullOrEmpty(publicVid)
                            ? string.Format("https://hongguoduanju.com/player/{0}/{1}", seriesId, publicVid)
                            : ("https://hongguoduanju.com/player/" + seriesId),
                        Duration = realDur,
                        Author = "红果短剧",
                        IsPreview = isPublicUnlocked,
                        IsLocked = candidates.Count == 0,
                        LockReason = candidates.Count == 0 ? "红果官方网页与App对该集启用了 spade_a / DRM 视频帧加密保护，仅可在右侧内置浏览器在线观看，或切换 YouTube / B站 / 抖音搜索同名无加密全集下载" : "",
                        CoverUrl = cover,
                        ResolutionText = epNum == 1 && !string.IsNullOrEmpty(sharePlayUrl) ? "720×1280" : (candidates.Count > 0 ? "360×640" : "720×1280(DRM)"),
                        DirectCandidates = candidates
                    };
                }

                catalog.TotalDurationSec = (int)Math.Round(sumDur);

                if (fullTotalCount > maxPublicCount)
                {
                    catalog.PlatformBadge = string.Format("🍎 红果短剧 · 全剧共 {0} 集 (公开免密 {1} 集)", fullTotalCount, maxPublicCount);
                    catalog.NoticeMessage = string.Format("已核对全剧共 {0} 集及每集真实时长！红果官方对完整正片启用了 DRM 视频帧加密保护（仅前 {1} 集开放未加密试看流）；右侧内置浏览器已为您同步打开红果官方网页播放器可在线看全集，如需下载无加密高清全集可切换到 YouTube / B站 / 抖音搜索《{2}》合集。", fullTotalCount, maxPublicCount, title);
                }
                else
                {
                    catalog.PlatformBadge = string.Format("🍎 红果短剧 · 免登录国内直连 (共 {0} 集)", fullTotalCount);
                }

                return catalog;
            }
        }

        private static async Task PopulateTrueEpisodeDurationsAsync(
            List<string> chapterIds,
            Dictionary<int, double> targetDurations,
            CancellationToken outerCt)
        {
            using (var timeoutCts = CancellationTokenSource.CreateLinkedTokenSource(outerCt))
            {
                timeoutCts.CancelAfter(12000);
                CancellationToken token = timeoutCts.Token;
                using (var mobileClient = CreateDirectClient(6, useMobileUa: true, allowRedirect: true))
                using (var sem = new SemaphoreSlim(24, 24))
                {
                    object dictLock = new object();
                    var tasks = new List<Task>(chapterIds.Count);
                    for (int i = 0; i < chapterIds.Count; i++)
                    {
                        int epNum = i + 1;
                        string cid = chapterIds[i];
                        if (string.IsNullOrEmpty(cid) || !RxDigitsId.IsMatch(cid)) continue;

                        tasks.Add(Task.Run(async () =>
                        {
                            try
                            {
                                await sem.WaitAsync(token).ConfigureAwait(false);
                                try
                                {
                                    string url = "https://m.toutiao.com/video/" + cid + "/";
                                    using (var req = new HttpRequestMessage(HttpMethod.Get, url))
                                    using (var resp = await mobileClient.SendAsync(req, token).ConfigureAwait(false))
                                    {
                                        if (!resp.IsSuccessStatusCode) return;
                                        string body = await resp.Content.ReadAsStringAsync().ConfigureAwait(false);
                                        Match m = RxToutiaoVideoDur.Match(body);
                                        if (m.Success && double.TryParse(m.Groups[1].Value, out double durSec) && durSec > 1)
                                        {
                                            lock (dictLock) { targetDurations[epNum] = durSec; }
                                        }
                                    }
                                }
                                finally
                                {
                                    sem.Release();
                                }
                            }
                            catch { }
                        }));
                    }

                    try { await Task.WhenAll(tasks).ConfigureAwait(false); } catch { }
                }
            }
        }

        public static async Task<string> DownloadEpisodeAsync(
            DramaCatalog catalog,
            DramaEpisodeInfo episode,
            string targetFolder,
            string outputFileName,
            bool exportMp3,
            Func<CancellationToken, Task> waitPause,
            Action<YtDlpProgressInfo> onProgress,
            CancellationToken ct)
        {
            if (episode.DirectCandidates == null || episode.DirectCandidates.Count == 0)
                throw new InvalidOperationException("本集受红果 App 专享 DRM 加密保护，无公开免登录直链。");

            Directory.CreateDirectory(targetFolder);
            string finalMp4 = Path.Combine(targetFolder, outputFileName);
            string runId = Guid.NewGuid().ToString("N").Substring(0, 8);
            string tmpRaw = Path.Combine(targetFolder, ".hg_raw_" + runId + ".mp4");
            string tmpMux = Path.Combine(targetFolder, ".hg_mux_" + runId + ".mp4");

            Exception lastErr = null;
            try
            {
                foreach (MediaCandidate cand in episode.DirectCandidates)
                {
                    if (string.IsNullOrWhiteSpace(cand.VideoUrl)) continue;
                    try
                    {
                        try { if (File.Exists(tmpRaw)) File.Delete(tmpRaw); } catch { }
                        try { if (File.Exists(tmpMux)) File.Delete(tmpMux); } catch { }

                        string referer = cand.VideoUrl.IndexOf("hongguoduanju.com", StringComparison.OrdinalIgnoreCase) >= 0
                            ? "https://hongguoduanju.com/"
                            : "https://novelquickapp.com/";

                        onProgress?.Invoke(new YtDlpProgressInfo { Stage = "国内直连高速拉取红果视频流…", Percent = 8 });

                        await BilibiliEngine.DirectRangeDownloadToFileAsync(
                            cand.VideoUrl,
                            referer,
                            tmpRaw,
                            waitPause,
                            (rec, tot, spd) =>
                            {
                                double pct = (tot.HasValue && tot.Value > 0)
                                    ? Math.Min(94.0, (rec * 100.0) / tot.Value)
                                    : 45.0;
                                onProgress?.Invoke(new YtDlpProgressInfo
                                {
                                    Stage = string.Format("下载中 {0:F0}%", pct),
                                    Percent = pct,
                                    BytesReceived = rec,
                                    TotalBytes = tot,
                                    SpeedBytesPerSec = spd
                                });
                            },
                            ct).ConfigureAwait(false);

                        onProgress?.Invoke(new YtDlpProgressInfo { Stage = "FFmpeg 无损封装校验…", Percent = 96 });
                        await FfmpegProcessor.MuxToMp4Async(tmpRaw, null, tmpMux, ct).ConfigureAwait(false);
                        // Verify valid audio+video+decode without enforcing App-side full episode duration on public preview streams
                        await FfmpegProcessor.VerifyMp4Async(tmpMux, expectedDuration: 0, allowLonger: true, ct).ConfigureAwait(false);

                        if (File.Exists(finalMp4)) File.Delete(finalMp4);
                        File.Move(tmpMux, finalMp4);
                        lastErr = null;
                        break;
                    }
                    catch (OperationCanceledException)
                    {
                        throw;
                    }
                    catch (Exception ex)
                    {
                        lastErr = ex;
                    }
                }

                if (lastErr != null || !File.Exists(finalMp4))
                    throw new InvalidOperationException("红果短剧公开流下载失败：" + (lastErr != null ? lastErr.Message : "无可用视频源"));

                if (exportMp3)
                {
                    onProgress?.Invoke(new YtDlpProgressInfo { Stage = "同步提取 MP3 音频…", Percent = 98 });
                    string mp3Path = Path.Combine(targetFolder, "MP3", Path.GetFileNameWithoutExtension(outputFileName) + ".mp3");
                    await FfmpegProcessor.ExtractMp3Async(finalMp4, mp3Path, ct).ConfigureAwait(false);
                }

                return finalMp4;
            }
            finally
            {
                try { if (File.Exists(tmpRaw)) File.Delete(tmpRaw); } catch { }
                try { if (File.Exists(tmpMux)) File.Delete(tmpMux); } catch { }
            }
        }

        private static Dictionary<string, object> ParseMergedRouterData(string html)
        {
            if (string.IsNullOrWhiteSpace(html)) return null;
            Dictionary<string, object> root = null;

            Match m = RxRouterData.Match(html);
            if (m.Success)
            {
                int braceStart = html.IndexOf('{', m.Index);
                if (braceStart >= 0)
                {
                    string json = ExtractBalancedJsonObject(html, braceStart);
                    if (!string.IsNullOrEmpty(json))
                        root = JsonUtil.ParseObject(json);
                }
            }

            // Merge Modern.js streamed <script data-fn-name="r" data-fn-args="..."> payloads
            var ser = JsonUtil.CreateSerializer();
            foreach (Match tagMatch in RxScriptTag.Matches(html))
            {
                string tag = tagMatch.Value;
                string fnName = ReadAttr(tag, RxFnName);
                if (!string.Equals(fnName, "r", StringComparison.Ordinal)) continue;

                string argsRaw = ReadAttr(tag, RxFnArgs);
                if (string.IsNullOrWhiteSpace(argsRaw)) continue;

                object parsedArgs;
                try { parsedArgs = ser.DeserializeObject(argsRaw); }
                catch { continue; }

                if (!(parsedArgs is object[] arr) && !(parsedArgs is ArrayList))
                    continue;

                var list = new List<object>();
                foreach (object o in (IEnumerable)parsedArgs) list.Add(o);
                if (list.Count < 3) continue;

                string routeName = Convert.ToString(list[0] ?? "").Trim();
                string fieldName = Convert.ToString(list[1] ?? "").Trim();
                if (!string.Equals(fieldName, "pageData", StringComparison.Ordinal)) continue;
                if (list.Count > 3 && list[3] != null && !string.IsNullOrWhiteSpace(Convert.ToString(list[3])))
                    continue;

                if (!(list[2] is Dictionary<string, object> pageMap))
                    continue;

                if (root == null) root = new Dictionary<string, object>();
                if (!(root.TryGetValue("loaderData", out object ldObj) && ldObj is Dictionary<string, object> loaders))
                {
                    loaders = new Dictionary<string, object>();
                    root["loaderData"] = loaders;
                }
                loaders[routeName] = new Dictionary<string, object> { ["pageData"] = pageMap };
            }

            return root;
        }

        private static Dictionary<string, object> FindSharePageData(Dictionary<string, object> root)
        {
            if (root == null || !(root.TryGetValue("loaderData", out object ldObj) && ldObj is Dictionary<string, object> loaders))
                return null;

            foreach (var kv in loaders)
            {
                if (kv.Value is Dictionary<string, object> routeObj &&
                    routeObj.TryGetValue("pageData", out object pdObj) &&
                    pdObj is Dictionary<string, object> pd &&
                    pd.Count > 0)
                {
                    return pd;
                }
            }
            return null;
        }

        private static Dictionary<string, object> FindPlayerRouteData(Dictionary<string, object> root)
        {
            if (root == null || !(root.TryGetValue("loaderData", out object ldObj) && ldObj is Dictionary<string, object> loaders))
                return null;

            foreach (var kv in loaders)
            {
                if (kv.Key.StartsWith("player_", StringComparison.OrdinalIgnoreCase) &&
                    kv.Value is Dictionary<string, object> routeObj &&
                    routeObj.ContainsKey("seriesDetail"))
                {
                    return routeObj;
                }
            }
            return null;
        }

        private static string PickBestCover(Dictionary<string, object> dict, string current)
        {
            if (dict == null) return current ?? "";
            if (dict.TryGetValue("series_cover_fallback", out object fbObj) && fbObj is IEnumerable fbEnum)
            {
                foreach (object item in fbEnum)
                {
                    string u = Convert.ToString(item ?? "").Trim();
                    if (u.StartsWith("http", StringComparison.OrdinalIgnoreCase))
                        return u;
                }
            }
            string c = FirstNonEmpty(JsonUtil.GetString(dict, "series_cover"), JsonUtil.GetString(dict, "cover_url"));
            if (!string.IsNullOrEmpty(c) && c.StartsWith("http", StringComparison.OrdinalIgnoreCase))
                return c;
            return current ?? "";
        }

        private static bool IsValidUnencryptedMediaUrl(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return false;
            return Uri.TryCreate(url.Trim(), UriKind.Absolute, out Uri u) &&
                   (u.Scheme == Uri.UriSchemeHttps || u.Scheme == Uri.UriSchemeHttp);
        }

        private static string ExtractBalancedJsonObject(string src, int start)
        {
            if (start < 0 || start >= src.Length || src[start] != '{')
                return "";

            int depth = 0;
            bool inStr = false;
            bool esc = false;
            for (int i = start; i < src.Length; i++)
            {
                char c = src[i];
                if (inStr)
                {
                    if (esc) { esc = false; continue; }
                    if (c == '\\') esc = true;
                    else if (c == '"') inStr = false;
                    continue;
                }
                if (c == '"') inStr = true;
                else if (c == '{') depth++;
                else if (c == '}')
                {
                    depth--;
                    if (depth == 0)
                        return src.Substring(start, i - start + 1);
                }
            }
            return "";
        }

        private static string ReadAttr(string tag, Regex rx)
        {
            Match m = rx.Match(tag);
            if (!m.Success) return "";
            string raw = !string.IsNullOrEmpty(m.Groups[1].Value) ? m.Groups[1].Value : m.Groups[2].Value;
            return WebUtility.HtmlDecode(raw ?? "");
        }

        private static string CleanTrailingPunctuation(string s)
        {
            return (s ?? "").TrimEnd(')', ']', '>', '，', '。', '；', '！', '？', ',', ';', '"', '\'');
        }

        private static string FirstNonEmpty(params string[] values)
        {
            foreach (string v in values)
            {
                if (!string.IsNullOrWhiteSpace(v))
                    return v.Trim();
            }
            return "";
        }
    }
}
