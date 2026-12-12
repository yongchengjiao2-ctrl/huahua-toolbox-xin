using System;
using System.Collections;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Net.Http.Headers;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using System.Web;

namespace TikTokDramaDownloader
{
    /// <summary>
    /// Login-Free (免登录) High-Speed Bilibili Engine:
    /// - 100% Domestic Direct Connection (UseProxy = false, bypasses US/overseas proxy for full domestic CDN speed!)
    /// - Supports single BV/av videos, b23.tv share short-links, multi-part 分P (pages), and full Bilibili 合集 (ugc_season)
    /// - Native C# WBI signature + try_look=1 unlocks login-free 1080P DASH H.264 video + AAC audio with multi-thread Range download,
    ///   backed by automatic yt-dlp (--proxy= --legacy-server-connect) secondary fallback.
    /// </summary>
    internal static class BilibiliEngine
    {
        private const string DesktopUa = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";

        private static readonly Regex RxBiliUrl = new Regex(
            @"https?://(?:[a-zA-Z0-9\-]+\.)*(?:bilibili\.com|b23\.tv)/[^\s""'<>，。！？）】\]]+",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxBvid = new Regex(
            @"(?<![0-9A-Za-z])(BV1[0-9A-Za-z]{9})(?![0-9A-Za-z])",
            RegexOptions.Compiled);

        private static readonly Regex RxAvid = new Regex(
            @"(?:^|/|\b)av(\d{4,16})(?:\b|/|\?|$)",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly int[] MixinKeyEncTab = new int[]
        {
            46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
            27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
            37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
            22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52
        };

        private static readonly object _wbiLock = new object();
        private static string _cachedMixinKey = "";
        private static string _cachedGuestCookie = "";
        private static DateTime _cachedMixinKeyExpiry = DateTime.MinValue;

        public static bool IsBilibiliInput(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return false;
            return RxBiliUrl.IsMatch(raw) ||
                   RxBvid.IsMatch(raw) ||
                   Regex.IsMatch(raw.Trim(), @"^(?:www\.|m\.)?(?:bilibili\.com|b23\.tv)/", RegexOptions.IgnoreCase);
        }

        private static HttpClient CreateDirectClient(int timeoutSec = 25, bool allowRedirect = true)
        {
            ServicePointManager.SecurityProtocol |= SecurityProtocolType.Tls12;
            var handler = new HttpClientHandler
            {
                UseProxy = false,
                Proxy = null,
                AllowAutoRedirect = allowRedirect,
                AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate
            };
            var client = new HttpClient(handler)
            {
                Timeout = TimeSpan.FromSeconds(timeoutSec)
            };
            client.DefaultRequestHeaders.TryAddWithoutValidation("User-Agent", DesktopUa);
            client.DefaultRequestHeaders.TryAddWithoutValidation("Accept-Language", "zh-CN,zh;q=0.9");
            return client;
        }

        private static async Task<string> ResolveInputUrlAsync(string raw, CancellationToken ct)
        {
            if (string.IsNullOrWhiteSpace(raw))
                throw new ArgumentException("请粘贴 B站视频链接、b23.tv 分享文案或 BV 号。");

            string trimmed = raw.Trim();
            Match mUrl = RxBiliUrl.Match(trimmed);
            string url = "";
            if (mUrl.Success)
            {
                url = mUrl.Value.TrimEnd(')', ']', '>', '，', '。', '；', ',', ';');
            }
            else if (Regex.IsMatch(trimmed, @"^(?:www\.|m\.)?(?:bilibili\.com|b23\.tv)/", RegexOptions.IgnoreCase))
            {
                url = "https://" + trimmed;
            }
            else
            {
                Match mBv = RxBvid.Match(trimmed);
                if (mBv.Success)
                    return "https://www.bilibili.com/video/" + mBv.Groups[1].Value;

                Match mAv = RxAvid.Match(trimmed);
                if (mAv.Success)
                    return "https://www.bilibili.com/video/av" + mAv.Groups[1].Value;

                throw new ArgumentException("未识别到有效的 B站链接或 BV 号（例如 BV1xx... 或 https://b23.tv/...）。");
            }

            // Follow b23.tv short link redirect directly without proxy
            if (Uri.TryCreate(url, UriKind.Absolute, out Uri parsed) &&
                (parsed.Host.Equals("b23.tv", StringComparison.OrdinalIgnoreCase) ||
                 parsed.Host.EndsWith(".b23.tv", StringComparison.OrdinalIgnoreCase)))
            {
                using (var client = CreateDirectClient(15, allowRedirect: false))
                {
                    string cur = url;
                    for (int hop = 0; hop < 5; hop++)
                    {
                        using (var req = new HttpRequestMessage(HttpMethod.Get, cur))
                        using (var resp = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                        {
                            int code = (int)resp.StatusCode;
                            if (code >= 300 && code < 400 && resp.Headers.Location != null)
                            {
                                Uri next = resp.Headers.Location.IsAbsoluteUri
                                    ? resp.Headers.Location
                                    : new Uri(new Uri(cur), resp.Headers.Location);
                                cur = next.ToString();
                                if (cur.IndexOf("bilibili.com", StringComparison.OrdinalIgnoreCase) >= 0)
                                    return cur;
                            }
                            else
                            {
                                break;
                            }
                        }
                    }
                    url = cur;
                }
            }

            return url;
        }

        public static async Task<DramaCatalog> ReadCatalogAsync(string rawInput, CancellationToken ct)
        {
            string resolvedUrl = await ResolveInputUrlAsync(rawInput, ct).ConfigureAwait(false);
            int requestedPart = 1;
            if (Uri.TryCreate(resolvedUrl, UriKind.Absolute, out Uri uri))
            {
                var q = HttpUtility.ParseQueryString(uri.Query ?? "");
                if (int.TryParse(q["p"], out int p) && p >= 1)
                    requestedPart = p;
            }

            string bvid = "";
            string aid = "";
            Match mBv = RxBvid.Match(resolvedUrl);
            if (mBv.Success)
            {
                bvid = mBv.Groups[1].Value;
            }
            else
            {
                Match mAv = RxAvid.Match(resolvedUrl);
                if (mAv.Success) aid = mAv.Groups[1].Value;
            }

            // Primary Fast Path: Native Bilibili x/web-interface/view API (~150ms, supports single, 分P, and 合集 ugc_season!)
            if (!string.IsNullOrEmpty(bvid) || !string.IsNullOrEmpty(aid))
            {
                string apiUrl = !string.IsNullOrEmpty(bvid)
                    ? ("https://api.bilibili.com/x/web-interface/view?bvid=" + Uri.EscapeDataString(bvid))
                    : ("https://api.bilibili.com/x/web-interface/view?aid=" + Uri.EscapeDataString(aid));

                string rawJson;
                using (var client = CreateDirectClient(20))
                {
                    using (var req = new HttpRequestMessage(HttpMethod.Get, apiUrl))
                    {
                        req.Headers.Referrer = new Uri("https://www.bilibili.com/");
                        using (var resp = await client.SendAsync(req, ct).ConfigureAwait(false))
                        {
                            rawJson = await resp.Content.ReadAsStringAsync().ConfigureAwait(false);
                        }
                    }
                }

                var root = JsonUtil.ParseObject(rawJson);
                if (root != null && JsonUtil.GetInt(root, "code", -1) == 0 &&
                    root.TryGetValue("data", out object dataObj) && dataObj is Dictionary<string, object> data)
                {
                    return BuildCatalogFromViewData(data, resolvedUrl, requestedPart);
                }
            }

            // Fallback Path for Bangumi / Medialist / Space Lists via bundled yt-dlp (direct domestic connection)
            return await ReadCatalogViaYtDlpFallbackAsync(resolvedUrl, ct).ConfigureAwait(false);
        }

        private static DramaCatalog BuildCatalogFromViewData(Dictionary<string, object> data, string sourceUrl, int requestedPart)
        {
            string bvid = JsonUtil.GetString(data, "bvid");
            long aid = JsonUtil.GetLong(data, "aid", 0);
            string mainTitle = JsonUtil.GetString(data, "title", "B站视频");
            string desc = JsonUtil.GetString(data, "desc", "");
            string cover = NormalizeCoverUrl(JsonUtil.GetString(data, "pic", ""));
            double mainDuration = JsonUtil.GetDouble(data, "duration", 0);

            string ownerName = "UP主";
            string ownerMid = "";
            if (data.TryGetValue("owner", out object ownerObj) && ownerObj is Dictionary<string, object> owner)
            {
                ownerName = JsonUtil.GetString(owner, "name", "UP主");
                ownerMid = JsonUtil.GetString(owner, "mid", "");
            }

            long viewCnt = 0;
            if (data.TryGetValue("stat", out object statObj) && statObj is Dictionary<string, object> stat)
            {
                viewCnt = JsonUtil.GetLong(stat, "view", 0);
            }

            // Case 1: Multi-part 分P video (pages.Count > 1)
            var pages = new List<Dictionary<string, object>>();
            if (data.TryGetValue("pages", out object pagesObj) && pagesObj is IEnumerable pEnum)
            {
                foreach (object item in pEnum)
                {
                    if (item is Dictionary<string, object> pd) pages.Add(pd);
                }
            }

            if (pages.Count > 1)
            {
                var multiCatalog = new DramaCatalog
                {
                    Platform = PlatformNames.Bilibili,
                    PlatformBadge = string.Format("📺 B站多P合集 · 免登录国内直连 (共 {0} P)", pages.Count),
                    IsSingleVideo = false,
                    SourceLink = "https://www.bilibili.com/video/" + bvid,
                    DramaId = bvid,
                    StartEpisode = Math.Max(1, Math.Min(pages.Count, requestedPart)),
                    Title = mainTitle,
                    Description = string.IsNullOrWhiteSpace(desc) ? string.Format("UP主：{0} · 共 {1} 个分P视频，支持免登录并发高速下载。", ownerName, pages.Count) : desc,
                    CoverUrl = cover,
                    AuthorNickname = ownerName,
                    AuthorUniqueId = ownerMid,
                    TotalEpisodes = pages.Count
                };

                double sumDur = 0;
                for (int i = 0; i < pages.Count; i++)
                {
                    var pd = pages[i];
                    int pageNum = i + 1;
                    long cid = JsonUtil.GetLong(pd, "cid", 0);
                    string partTitle = JsonUtil.GetString(pd, "part", "P" + pageNum);
                    double dur = JsonUtil.GetDouble(pd, "duration", 0);
                    sumDur += dur;

                    multiCatalog.Episodes[pageNum] = new DramaEpisodeInfo
                    {
                        Number = pageNum,
                        ItemId = bvid + "_p" + pageNum,
                        Bvid = bvid,
                        Cid = cid,
                        Title = partTitle,
                        PageUrl = string.Format("https://www.bilibili.com/video/{0}?p={1}", bvid, pageNum),
                        Duration = dur,
                        Author = ownerName,
                        CoverUrl = cover,
                        PlayCount = viewCnt
                    };
                }
                multiCatalog.TotalDurationSec = (int)Math.Round(sumDur);
                return multiCatalog;
            }

            // Case 2: Video belongs to a multi-episode Bilibili UGC Collection / 合集 (ugc_season)
            if (data.TryGetValue("ugc_season", out object seasonObj) && seasonObj is Dictionary<string, object> season)
            {
                var seasonEps = new List<Dictionary<string, object>>();
                if (season.TryGetValue("sections", out object secsObj) && secsObj is IEnumerable secsEnum)
                {
                    foreach (object secItem in secsEnum)
                    {
                        if (secItem is Dictionary<string, object> secDict &&
                            secDict.TryGetValue("episodes", out object epsObj) && epsObj is IEnumerable epsEnum)
                        {
                            foreach (object epItem in epsEnum)
                            {
                                if (epItem is Dictionary<string, object> epDict)
                                    seasonEps.Add(epDict);
                            }
                        }
                    }
                }

                if (seasonEps.Count > 1)
                {
                    string seasonId = JsonUtil.GetString(season, "id", bvid);
                    string seasonTitle = JsonUtil.GetString(season, "title", mainTitle);
                    string seasonCover = NormalizeCoverUrl(JsonUtil.GetString(season, "cover", cover));

                    var seasonCatalog = new DramaCatalog
                    {
                        Platform = PlatformNames.Bilibili,
                        PlatformBadge = string.Format("📺 B站视频合集 · 免登录国内直连 (共 {0} 集)", seasonEps.Count),
                        IsSingleVideo = false,
                        NoticeMessage = string.Format("已自动展开该视频所属的 B站合集（共 {0} 集）：默认已为您勾选当前视频，点击「全选」即可一键整套下载！", seasonEps.Count),
                        SourceLink = "https://www.bilibili.com/video/" + bvid,
                        DramaId = bvid,
                        StartEpisode = 1,
                        Title = seasonTitle,
                        Description = string.IsNullOrWhiteSpace(desc) ? string.Format("UP主：{0} · 合集共 {1} 集，免登录国内直连满速下载。", ownerName, seasonEps.Count) : desc,
                        CoverUrl = string.IsNullOrEmpty(seasonCover) ? cover : seasonCover,
                        AuthorNickname = ownerName,
                        AuthorUniqueId = ownerMid,
                        TotalEpisodes = seasonEps.Count
                    };

                    double sumDur = 0;
                    int matchedEpNumber = 0;
                    for (int i = 0; i < seasonEps.Count; i++)
                    {
                        var ed = seasonEps[i];
                        int epNum = i + 1;
                        string epBvid = JsonUtil.GetString(ed, "bvid");
                        long epCid = JsonUtil.GetLong(ed, "cid", 0);
                        string epTitle = JsonUtil.GetString(ed, "title", "第 " + epNum + " 集");

                        double epDur = 0;
                        string epCover = seasonCatalog.CoverUrl;
                        if (ed.TryGetValue("arc", out object arcObj) && arcObj is Dictionary<string, object> arc)
                        {
                            epDur = JsonUtil.GetDouble(arc, "duration", 0);
                            string pic = NormalizeCoverUrl(JsonUtil.GetString(arc, "pic", ""));
                            if (!string.IsNullOrEmpty(pic)) epCover = pic;
                        }
                        if (epDur <= 0 && ed.TryGetValue("page", out object pgObj) && pgObj is Dictionary<string, object> pg)
                        {
                            epDur = JsonUtil.GetDouble(pg, "duration", 0);
                        }
                        sumDur += epDur;

                        if (string.Equals(epBvid, bvid, StringComparison.OrdinalIgnoreCase))
                            matchedEpNumber = epNum;

                        seasonCatalog.Episodes[epNum] = new DramaEpisodeInfo
                        {
                            Number = epNum,
                            ItemId = string.IsNullOrEmpty(epBvid) ? ("ep" + epNum) : epBvid,
                            Bvid = epBvid,
                            Cid = epCid,
                            Title = epTitle,
                            PageUrl = "https://www.bilibili.com/video/" + epBvid,
                            Duration = epDur,
                            Author = ownerName,
                            CoverUrl = epCover
                        };
                    }

                    seasonCatalog.TotalDurationSec = (int)Math.Round(sumDur);
                    if (matchedEpNumber >= 1)
                    {
                        seasonCatalog.StartEpisode = matchedEpNumber;
                        seasonCatalog.DefaultSelectedEpisodes.Add(matchedEpNumber);
                    }
                    return seasonCatalog;
                }
            }

            // Case 3: Single 1P Video
            long singleCid = pages.Count > 0 ? JsonUtil.GetLong(pages[0], "cid", 0) : JsonUtil.GetLong(data, "cid", 0);
            var single = new DramaCatalog
            {
                Platform = PlatformNames.Bilibili,
                PlatformBadge = "📺 哔哩哔哩 B站 · 免登录 1080P 国内直连",
                IsSingleVideo = true,
                SourceLink = "https://www.bilibili.com/video/" + (string.IsNullOrEmpty(bvid) ? ("av" + aid) : bvid),
                DramaId = string.IsNullOrEmpty(bvid) ? ("av" + aid) : bvid,
                StartEpisode = 1,
                Title = mainTitle,
                Description = string.IsNullOrWhiteSpace(desc) ? string.Format("UP主：{0} · 免登录国内高速直连下载。", ownerName) : desc,
                CoverUrl = cover,
                AuthorNickname = ownerName,
                AuthorUniqueId = ownerMid,
                TotalEpisodes = 1,
                TotalDurationSec = (int)Math.Round(mainDuration)
            };

            single.Episodes[1] = new DramaEpisodeInfo
            {
                Number = 1,
                ItemId = single.DramaId,
                Bvid = bvid,
                Cid = singleCid,
                Title = mainTitle,
                PageUrl = single.SourceLink,
                Duration = mainDuration,
                Author = ownerName,
                CoverUrl = cover,
                PlayCount = viewCnt
            };

            return single;
        }

        private static async Task<DramaCatalog> ReadCatalogViaYtDlpFallbackAsync(string url, CancellationToken ct)
        {
            string json = await YtDlpRunner.DumpJsonAsync(
                url,
                proxyUrl: null,
                bypassProxy: true,
                flatPlaylist: false,
                maxPlaylistItems: 100,
                cookiesFilePath: null,
                timeoutMs: 40000,
                ct: ct).ConfigureAwait(false);

            var root = JsonUtil.ParseObject(json);
            if (root == null)
                throw new InvalidOperationException("无法解析该 B站链接。");

            string id = JsonUtil.GetString(root, "id", "BiliVideo");
            string title = JsonUtil.GetString(root, "title", "B站视频");
            double dur = JsonUtil.GetDouble(root, "duration", 0);
            string uploader = JsonUtil.GetString(root, "uploader", "Bilibili");
            string thumb = NormalizeCoverUrl(JsonUtil.GetString(root, "thumbnail", ""));

            var cat = new DramaCatalog
            {
                Platform = PlatformNames.Bilibili,
                PlatformBadge = "📺 哔哩哔哩 B站 · 免登录国内直连",
                IsSingleVideo = true,
                SourceLink = url,
                DramaId = id,
                StartEpisode = 1,
                Title = title,
                Description = JsonUtil.GetString(root, "description", ""),
                CoverUrl = thumb,
                AuthorNickname = uploader,
                TotalEpisodes = 1,
                TotalDurationSec = (int)Math.Round(dur)
            };
            cat.Episodes[1] = new DramaEpisodeInfo
            {
                Number = 1,
                ItemId = id,
                Title = title,
                PageUrl = url,
                Duration = dur,
                Author = uploader,
                CoverUrl = thumb
            };
            return cat;
        }

        public static async Task<string> DownloadEpisodeAsync(
            DramaCatalog catalog,
            DramaEpisodeInfo episode,
            string targetFolder,
            string outputFileName,
            string videoQuality,
            bool exportMp3,
            Func<CancellationToken, Task> waitPause,
            Action<YtDlpProgressInfo> onProgress,
            CancellationToken ct)
        {
            Directory.CreateDirectory(targetFolder);
            string finalMp4 = Path.Combine(targetFolder, outputFileName);
            string referer = !string.IsNullOrWhiteSpace(episode.PageUrl) ? episode.PageUrl : "https://www.bilibili.com/";

            string pageUrl = !string.IsNullOrWhiteSpace(episode.PageUrl) ? episode.PageUrl : catalog.SourceLink;
            string fmt = YouTubeEngine.BuildFormatSelector(videoQuality);
            bool downloaded = false;
            Exception primaryErr = null;

            // Primary Engine: Bundled yt-dlp (--proxy= --legacy-server-connect --concurrent-fragments 4)
            // Automatically generates bili_ticket + buvid3 to unlock TRUE 1920x1080 1080P + 30280 high-bitrate audio 100% LOGIN-FREE!
            try
            {
                await YtDlpRunner.DownloadVideoToMp4Async(
                    url: pageUrl,
                    outputMp4Path: finalMp4,
                    formatSelector: fmt,
                    proxyUrl: null,
                    bypassProxy: true,
                    referer: "https://www.bilibili.com/",
                    cookiesFilePath: null,
                    waitPause: waitPause,
                    onProgress: onProgress,
                    ct: ct).ConfigureAwait(false);
                downloaded = true;
            }
            catch (OperationCanceledException)
            {
                throw;
            }
            catch (Exception ex)
            {
                primaryErr = ex;
            }

            // Secondary Fallback: Native C# Login-Free WBI DASH + 4-Connection Domestic Direct Range Download
            if (!downloaded)
            {
                if (!string.IsNullOrWhiteSpace(episode.Bvid) && episode.Cid > 0)
                {
                    try
                    {
                        await DownloadViaNativeWbiDashAsync(
                            episode.Bvid,
                            episode.Cid,
                            referer,
                            finalMp4,
                            videoQuality,
                            episode.Duration,
                            waitPause,
                            onProgress,
                            ct).ConfigureAwait(false);
                        downloaded = true;
                    }
                    catch (OperationCanceledException)
                    {
                        throw;
                    }
                    catch
                    {
                        throw new InvalidOperationException(primaryErr != null ? primaryErr.Message : "B站视频下载失败。");
                    }
                }
                else if (primaryErr != null)
                {
                    throw primaryErr;
                }
            }

            if (exportMp3)
            {
                onProgress?.Invoke(new YtDlpProgressInfo { Stage = "同步提取 MP3 音频…", Percent = 98 });
                string mp3Path = Path.Combine(targetFolder, "MP3", Path.GetFileNameWithoutExtension(outputFileName) + ".mp3");
                await FfmpegProcessor.ExtractMp3Async(finalMp4, mp3Path, ct).ConfigureAwait(false);
            }

            return finalMp4;
        }

        private static async Task DownloadViaNativeWbiDashAsync(
            string bvid,
            long cid,
            string referer,
            string outputMp4Path,
            string videoQuality,
            double expectedDuration,
            Func<CancellationToken, Task> waitPause,
            Action<YtDlpProgressInfo> onProgress,
            CancellationToken ct)
        {
            string q = (videoQuality ?? "1080p").Trim().ToLowerInvariant();
            int targetQn = q == "480p" ? 32 : (q == "720p" ? 64 : (q == "best" || q == "4k" ? 120 : (q == "1440p" ? 116 : 80)));
            int maxHeight = QualityTierHelper.GetTargetShortSide(q);

            string mixinKey = await GetWbiMixinKeyAsync(ct).ConfigureAwait(false);
            string guestCookie = await GetAnonymousBuvidCookieAsync(ct).ConfigureAwait(false);
            long wts = DateTimeOffset.UtcNow.ToUnixTimeSeconds();

            var queryParams = new SortedDictionary<string, string>(StringComparer.Ordinal)
            {
                ["bvid"] = bvid,
                ["cid"] = cid.ToString(CultureInfo.InvariantCulture),
                ["fnval"] = "4048",
                ["fnver"] = "0",
                ["fourk"] = "1",
                ["gaia_source"] = "pre-load",
                ["qn"] = targetQn.ToString(CultureInfo.InvariantCulture),
                ["try_look"] = "1",
                ["wts"] = wts.ToString(CultureInfo.InvariantCulture)
            };

            string signedQuery = BuildWbiSignedQuery(queryParams, mixinKey);
            string playApi = "https://api.bilibili.com/x/player/wbi/playurl?" + signedQuery;

            string rawJson;
            using (var client = CreateDirectClient(20))
            using (var req = new HttpRequestMessage(HttpMethod.Get, playApi))
            {
                req.Headers.Referrer = new Uri(referer);
                if (!string.IsNullOrEmpty(guestCookie))
                    req.Headers.TryAddWithoutValidation("Cookie", guestCookie);
                using (var resp = await client.SendAsync(req, ct).ConfigureAwait(false))
                {
                    rawJson = await resp.Content.ReadAsStringAsync().ConfigureAwait(false);
                }
            }

            var root = JsonUtil.ParseObject(rawJson);
            if (root == null || JsonUtil.GetInt(root, "code", -1) != 0 ||
                !(root.TryGetValue("data", out object dataObj) && dataObj is Dictionary<string, object> data))
            {
                string msg = root != null ? JsonUtil.GetString(root, "message", "playurl 接口未返回数据") : "playurl 空响应";
                throw new InvalidOperationException("B站视频流获取失败：" + msg);
            }

            string runId = Guid.NewGuid().ToString("N").Substring(0, 8);
            string dir = Path.GetDirectoryName(outputMp4Path) ?? Path.GetTempPath();
            string tmpVideo = Path.Combine(dir, ".bili_v_" + runId + ".m4s");
            string tmpAudio = Path.Combine(dir, ".bili_a_" + runId + ".m4s");
            string tmpMuxed = Path.Combine(dir, ".bili_mux_" + runId + ".mp4");

            try
            {
                if (data.TryGetValue("dash", out object dashObj) && dashObj is Dictionary<string, object> dash)
                {
                    string videoUrl = PickBestDashVideoUrl(dash, maxHeight);
                    string audioUrl = PickBestDashAudioUrl(dash);
                    if (string.IsNullOrEmpty(videoUrl))
                        throw new InvalidOperationException("未提取到可用的 DASH 画面流。");

                    long vTotal = 0;
                    long aTotal = 0;
                    long vRecv = 0;
                    long aRecv = 0;

                    onProgress?.Invoke(new YtDlpProgressInfo { Stage = "国内直连高速拉流…", Percent = 6 });

                    var vTask = DirectRangeDownloadToFileAsync(
                        videoUrl,
                        referer,
                        tmpVideo,
                        waitPause,
                        (rec, tot, spd) =>
                        {
                            Interlocked.Exchange(ref vRecv, rec);
                            if (tot.HasValue) Interlocked.Exchange(ref vTotal, tot.Value);
                            long sumRec = Interlocked.Read(ref vRecv) + Interlocked.Read(ref aRecv);
                            long sumTot = Interlocked.Read(ref vTotal) + Interlocked.Read(ref aTotal);
                            double pct = sumTot > 0 ? Math.Min(94.0, (sumRec * 100.0) / sumTot) : 35.0;
                            onProgress?.Invoke(new YtDlpProgressInfo
                            {
                                Stage = string.Format("下载中 {0:F0}%", pct),
                                Percent = pct,
                                BytesReceived = sumRec,
                                TotalBytes = sumTot > 0 ? (long?)sumTot : null,
                                SpeedBytesPerSec = spd
                            });
                        },
                        ct);

                    if (!string.IsNullOrEmpty(audioUrl))
                    {
                        var aTask = DirectRangeDownloadToFileAsync(
                            audioUrl,
                            referer,
                            tmpAudio,
                            waitPause,
                            (rec, tot, spd) =>
                            {
                                Interlocked.Exchange(ref aRecv, rec);
                                if (tot.HasValue) Interlocked.Exchange(ref aTotal, tot.Value);
                            },
                            ct);
                        await Task.WhenAll(vTask, aTask).ConfigureAwait(false);
                    }
                    else
                    {
                        await vTask.ConfigureAwait(false);
                    }

                    onProgress?.Invoke(new YtDlpProgressInfo { Stage = "FFmpeg 无损合成音画…", Percent = 96 });
                    await FfmpegProcessor.MuxToMp4Async(
                        tmpVideo,
                        File.Exists(tmpAudio) ? tmpAudio : null,
                        tmpMuxed,
                        ct).ConfigureAwait(false);
                }
                else if (data.TryGetValue("durl", out object durlObj) && durlObj is IEnumerable durlEnum)
                {
                    string progUrl = "";
                    foreach (object item in durlEnum)
                    {
                        if (item is Dictionary<string, object> dd)
                        {
                            progUrl = JsonUtil.GetString(dd, "url");
                            if (!string.IsNullOrEmpty(progUrl)) break;
                        }
                    }
                    if (string.IsNullOrEmpty(progUrl))
                        throw new InvalidOperationException("未找到可用的 B站 MP4 直链流。");

                    await DirectRangeDownloadToFileAsync(
                        progUrl,
                        referer,
                        tmpVideo,
                        waitPause,
                        (rec, tot, spd) =>
                        {
                            double pct = tot.HasValue && tot.Value > 0 ? Math.Min(94.0, (rec * 100.0) / tot.Value) : 40.0;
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

                    onProgress?.Invoke(new YtDlpProgressInfo { Stage = "FFmpeg 封装校验…", Percent = 96 });
                    await FfmpegProcessor.MuxToMp4Async(tmpVideo, null, tmpMuxed, ct).ConfigureAwait(false);
                }
                else
                {
                    throw new InvalidOperationException("该视频无公开免登录流（可能受大会员或地区限制）。");
                }

                await FfmpegProcessor.VerifyMp4Async(tmpMuxed, expectedDuration, allowLonger: true, ct).ConfigureAwait(false);
                if (File.Exists(outputMp4Path)) File.Delete(outputMp4Path);
                File.Move(tmpMuxed, outputMp4Path);
            }
            finally
            {
                try { if (File.Exists(tmpVideo)) File.Delete(tmpVideo); } catch { }
                try { if (File.Exists(tmpAudio)) File.Delete(tmpAudio); } catch { }
                try { if (File.Exists(tmpMuxed)) File.Delete(tmpMuxed); } catch { }
            }
        }

        internal static async Task DirectRangeDownloadToFileAsync(
            string mediaUrl,
            string referer,
            string targetFile,
            Func<CancellationToken, Task> waitPause,
            Action<long, long?, double> onProgress,
            CancellationToken ct)
        {
            using (var client = CreateDirectClient(60))
            {
                // Probe total length & range support
                long? contentLen = null;
                bool supportsRanges = false;
                try
                {
                    using (var probeReq = new HttpRequestMessage(HttpMethod.Get, mediaUrl))
                    {
                        if (!string.IsNullOrEmpty(referer)) probeReq.Headers.Referrer = new Uri(referer);
                        probeReq.Headers.Range = new RangeHeaderValue(0, 0);
                        using (var probeResp = await client.SendAsync(probeReq, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                        {
                            if (probeResp.StatusCode == HttpStatusCode.PartialContent &&
                                probeResp.Content.Headers.ContentRange != null &&
                                probeResp.Content.Headers.ContentRange.Length.HasValue)
                            {
                                supportsRanges = true;
                                contentLen = probeResp.Content.Headers.ContentRange.Length.Value;
                            }
                            else if (probeResp.IsSuccessStatusCode && probeResp.Content.Headers.ContentLength.HasValue)
                            {
                                contentLen = probeResp.Content.Headers.ContentLength.Value;
                            }
                        }
                    }
                }
                catch { }

                var sw = System.Diagnostics.Stopwatch.StartNew();
                long monotonicReported = 0;
                long lastProgressTick = 0;
                object emitLock = new object();

                Action<long, long?, bool> reportSmooth = (curBytes, totBytes, forceEmit) =>
                {
                    if (onProgress == null) return;
                    long nowTick = Environment.TickCount;
                    if (!forceEmit && (nowTick - Interlocked.Read(ref lastProgressTick)) < 105)
                        return;

                    lock (emitLock)
                    {
                        if (!forceEmit && (nowTick - lastProgressTick) < 105)
                            return;
                        lastProgressTick = nowTick;
                        if (curBytes > monotonicReported)
                            monotonicReported = curBytes;
                        double sec = Math.Max(0.1, sw.Elapsed.TotalSeconds);
                        onProgress(monotonicReported, totBytes, monotonicReported / sec);
                    }
                };

                // Use 4-connection parallel HTTP Range download for files >= 2.5 MB
                if (supportsRanges && contentLen.HasValue && contentLen.Value >= 2621440)
                {
                    long total = contentLen.Value;
                    const int parts = 4;
                    using (var preAlloc = new FileStream(targetFile, FileMode.Create, FileAccess.Write, FileShare.ReadWrite))
                    {
                        preAlloc.SetLength(total);
                    }

                    long downloaded = 0;
                    long chunkSize = total / parts;
                    var tasks = new List<Task>(parts);

                    for (int idx = 0; idx < parts; idx++)
                    {
                        long start = idx * chunkSize;
                        long end = (idx == parts - 1) ? (total - 1) : (start + chunkSize - 1);
                        tasks.Add(Task.Run(async () =>
                        {
                            using (var req = new HttpRequestMessage(HttpMethod.Get, mediaUrl))
                            {
                                if (!string.IsNullOrEmpty(referer)) req.Headers.Referrer = new Uri(referer);
                                req.Headers.Range = new RangeHeaderValue(start, end);
                                using (var resp = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                                {
                                    resp.EnsureSuccessStatusCode();
                                    using (var net = await resp.Content.ReadAsStreamAsync().ConfigureAwait(false))
                                    using (var fs = new FileStream(targetFile, FileMode.Open, FileAccess.Write, FileShare.ReadWrite, 65536, useAsync: true))
                                    {
                                        fs.Seek(start, SeekOrigin.Begin);
                                        byte[] buf = new byte[65536];
                                        int read;
                                        while ((read = await net.ReadAsync(buf, 0, buf.Length, ct).ConfigureAwait(false)) > 0)
                                        {
                                            if (waitPause != null) await waitPause(ct).ConfigureAwait(false);
                                            await fs.WriteAsync(buf, 0, read, ct).ConfigureAwait(false);
                                            long cur = Interlocked.Add(ref downloaded, read);
                                            reportSmooth(cur, total, cur >= total);
                                        }
                                    }
                                }
                            }
                        }, ct));
                    }

                    await Task.WhenAll(tasks).ConfigureAwait(false);
                    reportSmooth(total, total, true);
                    return;
                }

                // Single-stream fallback
                using (var req = new HttpRequestMessage(HttpMethod.Get, mediaUrl))
                {
                    if (!string.IsNullOrEmpty(referer)) req.Headers.Referrer = new Uri(referer);
                    using (var resp = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                    {
                        resp.EnsureSuccessStatusCode();
                        long? total = resp.Content.Headers.ContentLength ?? contentLen;
                        using (var net = await resp.Content.ReadAsStreamAsync().ConfigureAwait(false))
                        using (var fs = new FileStream(targetFile, FileMode.Create, FileAccess.Write, FileShare.Read, 65536, useAsync: true))
                        {
                            byte[] buf = new byte[65536];
                            long cur = 0;
                            int read;
                            while ((read = await net.ReadAsync(buf, 0, buf.Length, ct).ConfigureAwait(false)) > 0)
                            {
                                if (waitPause != null) await waitPause(ct).ConfigureAwait(false);
                                await fs.WriteAsync(buf, 0, read, ct).ConfigureAwait(false);
                                cur += read;
                                reportSmooth(cur, total, total.HasValue && cur >= total.Value);
                            }
                            reportSmooth(cur, total ?? cur, true);
                        }
                    }
                }
            }
        }

        private static string PickBestDashVideoUrl(Dictionary<string, object> dash, int maxHeight)
        {
            if (!dash.TryGetValue("video", out object vObj) || !(vObj is IEnumerable list))
                return "";

            string bestUrl = "";
            long bestScore = -1;

            foreach (object item in list)
            {
                if (!(item is Dictionary<string, object> vd)) continue;
                string url = JsonUtil.GetString(vd, "baseUrl", JsonUtil.GetString(vd, "base_url", ""));
                if (string.IsNullOrWhiteSpace(url)) continue;

                int h = JsonUtil.GetInt(vd, "height", 0);
                int w = JsonUtil.GetInt(vd, "width", 0);
                int shortSide = (h > 0 && w > 0) ? Math.Min(h, w) : h;
                long bw = JsonUtil.GetLong(vd, "bandwidth", 0);
                string codecs = JsonUtil.GetString(vd, "codecs", "").ToLowerInvariant();
                bool isAvc = codecs.StartsWith("avc");

                // Score: prefer resolutions <= maxHeight, prefer H.264 (avc1) for universal CapCut/player compatibility, then higher height & bitrate
                long fitPenalty = (shortSide > maxHeight && maxHeight > 0) ? -500000000L : 0L;
                long avcBonus = isAvc ? 5000000L : 0L;
                long score = fitPenalty + (long)shortSide * 100000L + avcBonus + (bw / 1000L);

                if (score > bestScore)
                {
                    bestScore = score;
                    bestUrl = url;
                }
            }
            return bestUrl;
        }

        private static string PickBestDashAudioUrl(Dictionary<string, object> dash)
        {
            if (!dash.TryGetValue("audio", out object aObj) || !(aObj is IEnumerable list))
                return "";

            string bestUrl = "";
            long bestBw = -1;
            foreach (object item in list)
            {
                if (!(item is Dictionary<string, object> ad)) continue;
                string url = JsonUtil.GetString(ad, "baseUrl", JsonUtil.GetString(ad, "base_url", ""));
                if (string.IsNullOrWhiteSpace(url)) continue;
                long bw = JsonUtil.GetLong(ad, "bandwidth", 0);
                if (bw > bestBw)
                {
                    bestBw = bw;
                    bestUrl = url;
                }
            }
            return bestUrl;
        }

        private static async Task<string> GetAnonymousBuvidCookieAsync(CancellationToken ct)
        {
            lock (_wbiLock)
            {
                if (!string.IsNullOrEmpty(_cachedGuestCookie) && DateTime.UtcNow < _cachedMixinKeyExpiry)
                    return _cachedGuestCookie;
            }

            try
            {
                string raw;
                using (var client = CreateDirectClient(12))
                {
                    raw = await client.GetStringAsync("https://api.bilibili.com/x/frontend/finger/spi").ConfigureAwait(false);
                }
                var root = JsonUtil.ParseObject(raw);
                if (root != null && root.TryGetValue("data", out object dObj) && dObj is Dictionary<string, object> d)
                {
                    string b3 = JsonUtil.GetString(d, "b_3");
                    string b4 = JsonUtil.GetString(d, "b_4");
                    if (!string.IsNullOrEmpty(b3))
                    {
                        long nut = DateTimeOffset.UtcNow.ToUnixTimeSeconds();
                        string ck = string.Format("buvid3={0}; buvid4={1}; b_nut={2}; CURRENT_FNVAL=4048; CURRENT_QUALITY=80", b3, b4 ?? "", nut);
                        lock (_wbiLock)
                        {
                            _cachedGuestCookie = ck;
                        }
                        return ck;
                    }
                }
            }
            catch { }
            return "";
        }

        private static async Task<string> GetWbiMixinKeyAsync(CancellationToken ct)
        {
            lock (_wbiLock)
            {
                if (!string.IsNullOrEmpty(_cachedMixinKey) && DateTime.UtcNow < _cachedMixinKeyExpiry)
                    return _cachedMixinKey;
            }

            string raw;
            using (var client = CreateDirectClient(15))
            {
                raw = await client.GetStringAsync("https://api.bilibili.com/x/web-interface/nav").ConfigureAwait(false);
            }

            var root = JsonUtil.ParseObject(raw);
            Dictionary<string, object> wbiImg = null;
            if (root != null && root.TryGetValue("data", out object dObj) && dObj is Dictionary<string, object> d &&
                d.TryGetValue("wbi_img", out object wObj) && wObj is Dictionary<string, object> w)
            {
                wbiImg = w;
            }
            if (wbiImg == null)
                throw new InvalidOperationException("未能读取 B站 WBI 签名参数。");

            string imgUrl = JsonUtil.GetString(wbiImg, "img_url");
            string subUrl = JsonUtil.GetString(wbiImg, "sub_url");
            string imgKey = Path.GetFileNameWithoutExtension(imgUrl);
            string subKey = Path.GetFileNameWithoutExtension(subUrl);
            string combined = imgKey + subKey;
            if (combined.Length < 64)
                throw new InvalidOperationException("B站 WBI 密钥长度无效。");

            var sb = new StringBuilder(32);
            for (int i = 0; i < 32; i++)
            {
                sb.Append(combined[MixinKeyEncTab[i]]);
            }
            string mixin = sb.ToString();

            lock (_wbiLock)
            {
                _cachedMixinKey = mixin;
                _cachedMixinKeyExpiry = DateTime.UtcNow.AddMinutes(30);
            }
            return mixin;
        }

        private static string BuildWbiSignedQuery(SortedDictionary<string, string> parameters, string mixinKey)
        {
            var pairs = new List<string>(parameters.Count);
            foreach (var kv in parameters)
            {
                string cleanVal = Regex.Replace(kv.Value ?? "", @"[!'()*]", "");
                pairs.Add(EncodeRfc3986(kv.Key) + "=" + EncodeRfc3986(cleanVal));
            }
            string query = string.Join("&", pairs);
            string wRid;
            using (var md5 = MD5.Create())
            {
                byte[] hash = md5.ComputeHash(Encoding.UTF8.GetBytes(query + mixinKey));
                var hex = new StringBuilder(32);
                foreach (byte b in hash) hex.Append(b.ToString("x2"));
                wRid = hex.ToString();
            }
            return query + "&w_rid=" + wRid;
        }

        private static string EncodeRfc3986(string s)
        {
            string esc = Uri.EscapeDataString(s ?? "");
            // Uri.EscapeDataString already uses uppercase %XX in .NET 4.8
            return esc;
        }

        private static string NormalizeCoverUrl(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return "";
            string u = url.Trim();
            if (u.StartsWith("//")) return "https:" + u;
            if (u.StartsWith("http://", StringComparison.OrdinalIgnoreCase))
                return "https://" + u.Substring(7);
            return u;
        }
    }
}
