using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    internal sealed class DomesticWebMediaCapture
    {
        public string PageUrl = "";
        public string VideoId = "";
        public string Title = "";
        public string Description = "";
        public string Author = "";
        public string CoverUrl = "";
        public double Duration;
        public bool RedirectedToLogin;
        public List<MediaCandidate> Candidates = new List<MediaCandidate>();
    }

    /// <summary>
    /// Login-Free Domestic Direct Xiaohongshu (国内小红书) Video Engine:
    /// - 100% Domestic China Direct Network (UseProxy = false, bypasses overseas proxy)
    /// - Supports full App share copy text ("...发布了一篇小红书笔记 http://xhslink.com/o/..."),
    ///   xhslink.cn short links, and xiaohongshu.com/explore/... or /discovery/item/... links (preserving xsec_token!).
    /// - Primary fast path: Mobile iPhone H5 SSR window.__INITIAL_STATE__.noteData.data.noteData + originVideoKey (2160x2880 60fps master watermark-free MP4!)
    /// - Secondary live path: Built-in Domestic Direct WebView2 live DOM/network extraction ("只要能查看的视频都能下载").
    /// </summary>
    internal static class XiaohongshuEngine
    {
        private const string MobileIphoneUa =
            "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1";

        private static readonly Regex RxXhsUrl = new Regex(
            @"https?://(?:[a-zA-Z0-9\-]+\.)*(?:xiaohongshu\.com|xhslink\.com|xhslink\.cn)/[^\s""'<>，。！？）】\]]+",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxNoteId = new Regex(
            @"/(?:explore|discovery/item|item)/([0-9a-fA-F]{24})",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxInitialState = new Regex(
            @"window\.__INITIAL_STATE__\s*=\s*\{",
            RegexOptions.Compiled);

        public static bool IsXiaohongshuInput(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return false;
            return RxXhsUrl.IsMatch(raw) ||
                   Regex.IsMatch(raw.Trim(), @"^(?:www\.)?(?:xiaohongshu\.com|xhslink\.com|xhslink\.cn)/", RegexOptions.IgnoreCase);
        }

        public static bool IsAllowedXhsMediaUrl(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return false;
            if (!Uri.TryCreate(url.Trim(), UriKind.Absolute, out Uri u)) return false;
            string h = u.Host.ToLowerInvariant();
            return (h.EndsWith(".xhscdn.com") || h.EndsWith(".xiaohongshu.com")) &&
                   (h.Contains("video") || h.Contains("bak") || u.AbsolutePath.EndsWith(".mp4", StringComparison.OrdinalIgnoreCase) || u.AbsolutePath.Contains("/stream/") || u.AbsolutePath.Contains("/spectrum/"));
        }

        private static HttpClient CreateDirectMobileClient(int timeoutSec = 22, bool allowRedirect = true)
        {
            ServicePointManager.SecurityProtocol |= SecurityProtocolType.Tls12;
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
            client.DefaultRequestHeaders.TryAddWithoutValidation("User-Agent", MobileIphoneUa);
            client.DefaultRequestHeaders.TryAddWithoutValidation("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8");
            client.DefaultRequestHeaders.TryAddWithoutValidation("Accept-Language", "zh-CN,zh-Hans;q=0.9");
            return client;
        }

        public static string ExtractRawUrl(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw))
                throw new ArgumentException("请粘贴小红书分享文案（含 xhslink.com 链接）或小红书视频笔记链接。");

            string trimmed = raw.Trim();
            Match m = RxXhsUrl.Match(trimmed);
            if (m.Success)
            {
                return m.Value.TrimEnd(')', ']', '>', '，', '。', '；', '！', '？', ',', ';', '"', '\'');
            }
            if (Regex.IsMatch(trimmed, @"^(?:www\.)?(?:xiaohongshu\.com|xhslink\.com|xhslink\.cn)/", RegexOptions.IgnoreCase))
            {
                return "https://" + trimmed;
            }
            throw new ArgumentException("未识别到有效的小红书链接（支持直接粘贴小红书 App 整段分享口令 xhslink.com/... 或网页带 xsec_token 链接）。");
        }

        public static async Task<DramaCatalog> ReadCatalogAsync(
            string rawInput,
            Func<string, CancellationToken, Task<DomesticWebMediaCapture>> resolveViaDomesticWebView,
            CancellationToken ct)
        {
            string entryUrl = ExtractRawUrl(rawInput);

            // Layer 1: Fast Mobile iPhone H5 SSR (__INITIAL_STATE__ -> noteData.data.noteData + originVideoKey 4K/master无水印直取!)
            DramaCatalog ssrCatalog = await TryReadViaMobileSsrAsync(entryUrl, ct).ConfigureAwait(false);
            if (ssrCatalog != null && ssrCatalog.Episodes.Count > 0)
            {
                return ssrCatalog;
            }

            // Layer 2: Built-in Domestic Direct WebView2 (supports logged-in browsing or live DOM/network capture!)
            if (resolveViaDomesticWebView != null)
            {
                DomesticWebMediaCapture cap = await resolveViaDomesticWebView(entryUrl, ct).ConfigureAwait(false);
                if (cap != null && cap.Candidates != null && cap.Candidates.Count > 0)
                {
                    string vid = !string.IsNullOrWhiteSpace(cap.VideoId) ? cap.VideoId : ExtractNoteIdFromUrl(cap.PageUrl, "xhs_video");
                    string title = !string.IsNullOrWhiteSpace(cap.Title) ? cap.Title : ("小红书视频 " + vid);
                    var cat = new DramaCatalog
                    {
                        Platform = PlatformNames.Xiaohongshu,
                        PlatformBadge = "📕 国内小红书 · 国内直连无水印高清",
                        IsSingleVideo = true,
                        SourceLink = !string.IsNullOrWhiteSpace(cap.PageUrl) ? cap.PageUrl : entryUrl,
                        DramaId = vid,
                        StartEpisode = 1,
                        Title = title,
                        Description = string.IsNullOrWhiteSpace(cap.Description) ? "小红书高清无水印视频直下" : cap.Description,
                        CoverUrl = NormalizeUrl(cap.CoverUrl),
                        AuthorNickname = string.IsNullOrWhiteSpace(cap.Author) ? "小红书创作者" : cap.Author,
                        TotalEpisodes = 1,
                        TotalDurationSec = (int)Math.Round(cap.Duration)
                    };
                    cat.Episodes[1] = new DramaEpisodeInfo
                    {
                        Number = 1,
                        ItemId = vid,
                        Title = title,
                        PageUrl = cat.SourceLink,
                        Duration = cap.Duration,
                        Author = cat.AuthorNickname,
                        CoverUrl = cat.CoverUrl,
                        DirectCandidates = cap.Candidates
                    };
                    return cat;
                }

                if (cap != null && cap.RedirectedToLogin)
                {
                    throw new InvalidOperationException("该小红书链接缺少分享访问令牌 (xsec_token) 或令牌已过期：请从小红书点击「分享 -> 复制链接」粘贴最新分享口令，或在右侧已打开的【国内直连浏览器】扫码登录小红书（登录后任意可查看视频均可直接下载）！");
                }
            }

            throw new InvalidOperationException("未能从该小红书笔记中提取到视频流（请确认该笔记为【视频笔记】而非纯图文笔记，或复制最新的分享口令重试）。");
        }

        private static async Task<DramaCatalog> TryReadViaMobileSsrAsync(string entryUrl, CancellationToken ct)
        {
            try
            {
                using (var client = CreateDirectMobileClient(20, allowRedirect: true))
                {
                    var urlsToTry = new List<string> { entryUrl };

                    // If user pasted desktop /explore/{id}?xsec_token=..., also prepare mobile /discovery/item/{id}?xsec_token=...
                    Match nm = RxNoteId.Match(entryUrl);
                    if (nm.Success && entryUrl.IndexOf("/explore/", StringComparison.OrdinalIgnoreCase) >= 0 &&
                        Uri.TryCreate(entryUrl, UriKind.Absolute, out Uri eu))
                    {
                        string mobileVariant = "https://www.xiaohongshu.com/discovery/item/" + nm.Groups[1].Value + (eu.Query ?? "");
                        urlsToTry.Insert(0, mobileVariant);
                    }

                    foreach (string tryUrl in urlsToTry)
                    {
                        using (var req = new HttpRequestMessage(HttpMethod.Get, tryUrl))
                        using (var resp = await client.SendAsync(req, ct).ConfigureAwait(false))
                        {
                            if (!resp.IsSuccessStatusCode) continue;
                            Uri finalUri = resp.RequestMessage != null ? resp.RequestMessage.RequestUri : new Uri(tryUrl);
                            if (finalUri != null && finalUri.AbsolutePath.StartsWith("/login", StringComparison.OrdinalIgnoreCase))
                                continue;

                            byte[] bytes = await resp.Content.ReadAsByteArrayAsync().ConfigureAwait(false);
                            string html = Encoding.UTF8.GetString(bytes);
                            DramaCatalog parsed = TryParseInitialStateHtml(html, finalUri != null ? finalUri.ToString() : tryUrl);
                            if (parsed != null)
                                return parsed;
                        }
                    }
                }
            }
            catch { }
            return null;
        }

        internal static DramaCatalog TryParseInitialStateHtml(string html, string resolvedUrl)
        {
            if (string.IsNullOrWhiteSpace(html)) return null;
            Match m = RxInitialState.Match(html);
            if (!m.Success) return null;

            int braceStart = html.IndexOf('{', m.Index);
            if (braceStart < 0) return null;

            string rawJsObj = ExtractBalancedObject(html, braceStart);
            if (string.IsNullOrEmpty(rawJsObj)) return null;

            string cleanJson = SanitizeJsUndefinedToNull(rawJsObj);
            Dictionary<string, object> root = JsonUtil.ParseObject(cleanJson);
            if (root == null) return null;

            string noteId = ExtractNoteIdFromUrl(resolvedUrl, "");
            Dictionary<string, object> note = null;

            // Schema A (Mobile H5 /discovery/item/...): root.noteData.data.noteData
            if (root.TryGetValue("noteData", out object ndOuterObj) && ndOuterObj is Dictionary<string, object> ndOuter &&
                ndOuter.TryGetValue("data", out object ndMidObj) && ndMidObj is Dictionary<string, object> ndMid &&
                ndMid.TryGetValue("noteData", out object ndInnerObj) && ndInnerObj is Dictionary<string, object> ndInner &&
                ndInner.Count > 0)
            {
                note = ndInner;
            }

            // Schema B (Desktop /explore/...): root.note.noteDetailMap[noteId].note
            if (note == null &&
                root.TryGetValue("note", out object noteRootObj) && noteRootObj is Dictionary<string, object> noteRoot &&
                noteRoot.TryGetValue("noteDetailMap", out object mapObj) && mapObj is Dictionary<string, object> detailMap)
            {
                if (!string.IsNullOrEmpty(noteId) &&
                    detailMap.TryGetValue(noteId, out object entryObj) && entryObj is Dictionary<string, object> entryDict &&
                    entryDict.TryGetValue("note", out object nObj) && nObj is Dictionary<string, object> nDict)
                {
                    note = nDict;
                }
                else
                {
                    foreach (var kv in detailMap)
                    {
                        if (kv.Value is Dictionary<string, object> ed &&
                            ed.TryGetValue("note", out object n2) && n2 is Dictionary<string, object> nd2 &&
                            nd2.Count > 0)
                        {
                            note = nd2;
                            if (string.IsNullOrEmpty(noteId)) noteId = kv.Key;
                            break;
                        }
                    }
                }
            }

            if (note == null || note.Count == 0) return null;

            if (string.IsNullOrEmpty(noteId))
                noteId = FirstNonEmpty(JsonUtil.GetString(note, "noteId"), JsonUtil.GetString(note, "id"), "xhs_note");

            string title = FirstNonEmpty(JsonUtil.GetString(note, "title"), JsonUtil.GetString(note, "desc"));
            if (!string.IsNullOrEmpty(title))
            {
                int nl = title.IndexOfAny(new[] { '\r', '\n' });
                if (nl > 0) title = title.Substring(0, nl).Trim();
                if (title.Length > 72) title = title.Substring(0, 72).Trim();
            }
            if (string.IsNullOrWhiteSpace(title)) title = "小红书视频_" + noteId;

            string desc = JsonUtil.GetString(note, "desc", "");
            string author = "小红书创作者";
            string authorId = "";
            if (note.TryGetValue("user", out object uObj) && uObj is Dictionary<string, object> userDict)
            {
                author = FirstNonEmpty(JsonUtil.GetString(userDict, "nickName"), JsonUtil.GetString(userDict, "nickname"), author);
                authorId = JsonUtil.GetString(userDict, "userId", "");
            }

            string cover = "";
            if (note.TryGetValue("imageList", out object imgObj) && imgObj is IEnumerable imgList)
            {
                foreach (object item in imgList)
                {
                    if (item is Dictionary<string, object> idict)
                    {
                        cover = NormalizeUrl(FirstNonEmpty(JsonUtil.GetString(idict, "urlDefault"), JsonUtil.GetString(idict, "url"), JsonUtil.GetString(idict, "urlPre")));
                        if (!string.IsNullOrEmpty(cover)) break;
                    }
                }
            }

            var candidates = ExtractVideoCandidatesFromNote(note, out double durationSec, out bool hasOriginMaster, out string bestResText);
            if (candidates.Count == 0) return null;

            var catalog = new DramaCatalog
            {
                Platform = PlatformNames.Xiaohongshu,
                PlatformBadge = hasOriginMaster
                    ? ("📕 国内小红书 · 免登录无水印原画" + (string.IsNullOrEmpty(bestResText) ? "" : (" " + bestResText)))
                    : "📕 国内小红书 · 免登录高清直连",
                IsSingleVideo = true,
                SourceLink = resolvedUrl,
                DramaId = noteId,
                StartEpisode = 1,
                Title = title,
                Description = string.IsNullOrWhiteSpace(desc) ? "小红书无水印原画视频国内直连下载" : desc,
                CoverUrl = cover,
                AuthorNickname = author,
                AuthorUniqueId = authorId,
                TotalEpisodes = 1,
                TotalDurationSec = (int)Math.Round(durationSec)
            };

            catalog.Episodes[1] = new DramaEpisodeInfo
            {
                Number = 1,
                ItemId = noteId,
                Title = title,
                PageUrl = resolvedUrl,
                Duration = durationSec,
                Author = author,
                CoverUrl = cover,
                ResolutionText = bestResText,
                DirectCandidates = candidates
            };
            return catalog;
        }

        internal static List<MediaCandidate> ExtractVideoCandidatesFromNote(
            Dictionary<string, object> note,
            out double durationSec,
            out bool hasOriginMaster,
            out string bestResText)
        {
            durationSec = 0;
            hasOriginMaster = false;
            bestResText = "";
            var rawCandidates = new List<MediaCandidate>();

            if (!(note.TryGetValue("video", out object vidObj) && vidObj is Dictionary<string, object> videoDict))
                return new List<MediaCandidate>();

            if (videoDict.TryGetValue("capa", out object capaObj) && capaObj is Dictionary<string, object> capa)
            {
                durationSec = JsonUtil.GetDouble(capa, "duration", 0);
            }

            // 1. Original uncompressed watermark-free upload master key (up to 4K 60fps!)
            if (videoDict.TryGetValue("consumer", out object consObj) && consObj is Dictionary<string, object> cons)
            {
                string originKey = JsonUtil.GetString(cons, "originVideoKey").Trim().TrimStart('/');
                if (!string.IsNullOrEmpty(originKey))
                {
                    hasOriginMaster = true;
                    bestResText = "原画母片";
                    foreach (string host in new[] { "https://sns-video-bd.xhscdn.com/", "https://sns-video-qc.xhscdn.com/", "https://sns-video-hw.xhscdn.com/" })
                    {
                        rawCandidates.Add(new MediaCandidate
                        {
                            VideoUrl = host + originKey,
                            Width = 2160,
                            Height = 2880,
                            BitrateKbps = 12000,
                            CodecLabel = "原画母片"
                        });
                    }
                }
            }

            // 2. H.264 & H.265 CDN stream URLs sorted by resolution & bitrate
            if (videoDict.TryGetValue("media", out object mediaObj) && mediaObj is Dictionary<string, object> media)
            {
                if (durationSec <= 0 && media.TryGetValue("video", out object mvObj) && mvObj is Dictionary<string, object> mv)
                {
                    durationSec = JsonUtil.GetDouble(mv, "duration", 0);
                }

                if (media.TryGetValue("stream", out object stObj) && stObj is Dictionary<string, object> streamDict)
                {
                    AppendSortedStreamCandidates(streamDict, "h264", rawCandidates, ref durationSec, ref bestResText);
                    AppendSortedStreamCandidates(streamDict, "h265", rawCandidates, ref durationSec, ref bestResText);
                }
            }

            // 3. Fallback: mediaV2 JSON string
            if (rawCandidates.Count == 0)
            {
                string mv2Raw = JsonUtil.GetString(videoDict, "mediaV2");
                if (!string.IsNullOrWhiteSpace(mv2Raw))
                {
                    var mv2 = JsonUtil.ParseObject(mv2Raw);
                    if (mv2 != null && mv2.TryGetValue("stream", out object st2Obj) && st2Obj is Dictionary<string, object> st2)
                    {
                        AppendSortedStreamCandidates(st2, "h264", rawCandidates, ref durationSec, ref bestResText);
                        AppendSortedStreamCandidates(st2, "h265", rawCandidates, ref durationSec, ref bestResText);
                    }
                }
            }

            var result = new List<MediaCandidate>();
            var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            foreach (MediaCandidate c in rawCandidates)
            {
                if (!string.IsNullOrWhiteSpace(c.VideoUrl) && seen.Add(c.VideoUrl))
                {
                    result.Add(c);
                }
            }
            return result;
        }

        private static void AppendSortedStreamCandidates(
            Dictionary<string, object> streamDict,
            string codecKey,
            List<MediaCandidate> targetList,
            ref double durationSec,
            ref string bestResText)
        {
            if (!streamDict.TryGetValue(codecKey, out object arrObj) || !(arrObj is IEnumerable arr))
                return;

            var items = new List<Tuple<long, List<MediaCandidate>, double, string>>();
            foreach (object item in arr)
            {
                if (!(item is Dictionary<string, object> sd)) continue;
                int h = JsonUtil.GetInt(sd, "height", 0);
                int w = JsonUtil.GetInt(sd, "width", 0);
                long br = JsonUtil.GetLong(sd, "avgBitrate", JsonUtil.GetLong(sd, "avg_bitrate", 0));
                double durMs = JsonUtil.GetDouble(sd, "duration", 0);
                double dur = durMs > 500 ? (durMs / 1000.0) : durMs;
                string dim = (w > 0 && h > 0) ? (w + "×" + h) : "";

                var itemUrls = new List<string>();
                string master = FirstNonEmpty(JsonUtil.GetString(sd, "masterUrl"), JsonUtil.GetString(sd, "master_url"));
                if (!string.IsNullOrEmpty(master)) itemUrls.Add(NormalizeMediaUrl(master));

                foreach (string bkKey in new[] { "backupUrls", "backup_urls" })
                {
                    if (sd.TryGetValue(bkKey, out object bkObj) && bkObj is IEnumerable bkList)
                    {
                        foreach (object b in bkList)
                        {
                            string bu = NormalizeMediaUrl(Convert.ToString(b ?? ""));
                            if (!string.IsNullOrEmpty(bu)) itemUrls.Add(bu);
                        }
                    }
                }

                if (itemUrls.Count > 0)
                {
                    var cands = itemUrls.Select(u => new MediaCandidate
                    {
                        VideoUrl = u,
                        Width = w,
                        Height = h,
                        BitrateKbps = br > 10000 ? (br / 1000L) : br,
                        CodecLabel = codecKey.ToUpperInvariant()
                    }).ToList();
                    long score = (long)Math.Max(h, w) * 100000L + (br / 1000L);
                    items.Add(Tuple.Create(score, cands, dur, dim));
                }
            }

            foreach (var entry in items.OrderByDescending(x => x.Item1))
            {
                if (durationSec <= 0 && entry.Item3 > 0)
                    durationSec = entry.Item3;
                if (string.IsNullOrEmpty(bestResText) && !string.IsNullOrEmpty(entry.Item4))
                    bestResText = entry.Item4;
                targetList.AddRange(entry.Item2);
            }
        }

        public static async Task<string> DownloadEpisodeAsync(
            DramaCatalog catalog,
            DramaEpisodeInfo episode,
            string targetFolder,
            string outputFileName,
            string videoQuality,
            bool exportMp3,
            Func<string, CancellationToken, Task<DomesticWebMediaCapture>> resolveViaDomesticWebView,
            Func<CancellationToken, Task> waitPause,
            Action<YtDlpProgressInfo> onProgress,
            CancellationToken ct)
        {
            List<MediaCandidate> candidates = episode.DirectCandidates != null
                ? new List<MediaCandidate>(episode.DirectCandidates)
                : new List<MediaCandidate>();

            if (candidates.Count == 0 && resolveViaDomesticWebView != null)
            {
                string pageUrl = !string.IsNullOrWhiteSpace(episode.PageUrl) ? episode.PageUrl : catalog.SourceLink;
                var cap = await resolveViaDomesticWebView(pageUrl, ct).ConfigureAwait(false);
                if (cap != null && cap.Candidates != null)
                    candidates.AddRange(cap.Candidates);
            }

            if (candidates.Count == 0)
                throw new InvalidOperationException("未获取到小红书视频直链，请重新复制最新分享链接后重试。");

            // Order candidates according to user's selected resolution tier!
            string q = (videoQuality ?? "1080p").Trim().ToLowerInvariant();
            if (q != "best" && q != "4k" && q != "2160p" && candidates.Count > 1)
            {
                int targetShort = QualityTierHelper.GetTargetShortSide(q);
                candidates = candidates
                    .OrderByDescending(c =>
                    {
                        int shortSide = (c.Width > 0 && c.Height > 0) ? Math.Min(c.Width, c.Height) : 0;
                        if (shortSide > 0 && shortSide <= targetShort + 40) return 10000 + shortSide;
                        return shortSide > 0 ? (5000 - shortSide) : 0;
                    })
                    .ToList();
            }

            Directory.CreateDirectory(targetFolder);
            string finalMp4 = Path.Combine(targetFolder, outputFileName);
            string runId = Guid.NewGuid().ToString("N").Substring(0, 8);
            string tmpRaw = Path.Combine(targetFolder, ".xhs_raw_" + runId + ".mp4");
            string tmpMux = Path.Combine(targetFolder, ".xhs_mux_" + runId + ".mp4");

            Exception lastErr = null;
            try
            {
                foreach (MediaCandidate cand in candidates)
                {
                    if (string.IsNullOrWhiteSpace(cand.VideoUrl)) continue;
                    try
                    {
                        try { if (File.Exists(tmpRaw)) File.Delete(tmpRaw); } catch { }
                        try { if (File.Exists(tmpMux)) File.Delete(tmpMux); } catch { }

                        string resBadge = (cand.Width > 0 && cand.Height > 0) ? (cand.Width + "×" + cand.Height) : QualityTierHelper.GetShortBadge(videoQuality);
                        double maxPct = 6.0;
                        onProgress?.Invoke(new YtDlpProgressInfo
                        {
                            Stage = "国内直连高速拉取小红书无水印原片…",
                            TrackLabel = cand.CodecLabel ?? "无水印原片",
                            ResolutionLabel = resBadge,
                            Percent = 6
                        });

                        await BilibiliEngine.DirectRangeDownloadToFileAsync(
                            cand.VideoUrl,
                            "https://www.xiaohongshu.com/",
                            tmpRaw,
                            waitPause,
                            (rec, tot, spd) =>
                            {
                                double rawP = (tot.HasValue && tot.Value > 0)
                                    ? 6.0 + ((rec * 89.0) / tot.Value)
                                    : 45.0;
                                if (rawP > maxPct) maxPct = Math.Min(95.0, rawP);
                                string eta = "";
                                if (tot.HasValue && tot.Value > rec && spd > 20480)
                                {
                                    int remSec = (int)Math.Ceiling((tot.Value - rec) / spd);
                                    eta = string.Format("{0:D2}:{1:D2}", remSec / 60, remSec % 60);
                                }
                                onProgress?.Invoke(new YtDlpProgressInfo
                                {
                                    Stage = string.Format("无水印原片 · {0:F1}%", maxPct),
                                    TrackLabel = string.IsNullOrEmpty(cand.CodecLabel) ? "无水印直链" : cand.CodecLabel,
                                    ResolutionLabel = resBadge,
                                    Percent = maxPct,
                                    BytesReceived = rec,
                                    TotalBytes = tot,
                                    SpeedBytesPerSec = spd,
                                    EtaText = eta
                                });
                            },
                            ct).ConfigureAwait(false);

                        onProgress?.Invoke(new YtDlpProgressInfo { Stage = "FFmpeg 无损封装校验…", Percent = 96 });
                        await FfmpegProcessor.MuxToMp4Async(tmpRaw, null, tmpMux, ct, allowSilentVideo: true).ConfigureAwait(false);
                        await FfmpegProcessor.VerifyMp4Async(tmpMux, expectedDuration: 0, allowLonger: true, ct, allowSilentVideo: true).ConfigureAwait(false);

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
                    throw new InvalidOperationException("小红书视频下载失败：" + (lastErr != null ? lastErr.Message : "无可用视频源"));

                if (exportMp3)
                {
                    var probe = await FfmpegProcessor.ProbeFileAsync(finalMp4, ct).ConfigureAwait(false);
                    if (probe.HasAudio)
                    {
                        onProgress?.Invoke(new YtDlpProgressInfo { Stage = "同步提取 MP3 音频…", Percent = 98 });
                        string mp3Path = Path.Combine(targetFolder, "MP3", Path.GetFileNameWithoutExtension(outputFileName) + ".mp3");
                        await FfmpegProcessor.ExtractMp3Async(finalMp4, mp3Path, ct).ConfigureAwait(false);
                    }
                }

                return finalMp4;
            }
            finally
            {
                try { if (File.Exists(tmpRaw)) File.Delete(tmpRaw); } catch { }
                try { if (File.Exists(tmpMux)) File.Delete(tmpMux); } catch { }
            }
        }

        internal static string SanitizeJsUndefinedToNull(string src)
        {
            if (string.IsNullOrEmpty(src)) return "";
            var sb = new StringBuilder(src.Length);
            bool inStr = false;
            bool esc = false;
            int n = src.Length;

            for (int i = 0; i < n; i++)
            {
                char c = src[i];
                if (inStr)
                {
                    sb.Append(c);
                    if (esc) { esc = false; continue; }
                    if (c == '\\') esc = true;
                    else if (c == '"') inStr = false;
                    continue;
                }
                if (c == '"')
                {
                    inStr = true;
                    sb.Append(c);
                    continue;
                }
                if (c == 'u' && i + 9 <= n && string.CompareOrdinal(src, i, "undefined", 0, 9) == 0)
                {
                    bool prevBoundary = (i == 0) || (!char.IsLetterOrDigit(src[i - 1]) && src[i - 1] != '_' && src[i - 1] != '$');
                    bool nextBoundary = (i + 9 == n) || (!char.IsLetterOrDigit(src[i + 9]) && src[i + 9] != '_' && src[i + 9] != '$');
                    if (prevBoundary && nextBoundary)
                    {
                        sb.Append("null");
                        i += 8;
                        continue;
                    }
                }
                sb.Append(c);
            }
            return sb.ToString();
        }

        private static string ExtractBalancedObject(string src, int start)
        {
            if (start < 0 || start >= src.Length || src[start] != '{') return "";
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

        private static string ExtractNoteIdFromUrl(string url, string fallback)
        {
            if (!string.IsNullOrEmpty(url))
            {
                Match m = RxNoteId.Match(url);
                if (m.Success) return m.Groups[1].Value;
            }
            return fallback;
        }

        private static string NormalizeUrl(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return "";
            string u = url.Trim();
            if (u.StartsWith("//")) return "https:" + u;
            if (u.StartsWith("http://", StringComparison.OrdinalIgnoreCase))
                return "https://" + u.Substring(7);
            return u;
        }

        private static string NormalizeMediaUrl(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return "";
            string u = url.Trim();
            if (u.StartsWith("//")) return "https:" + u;
            return u;
        }

        private static string FirstNonEmpty(params string[] vals)
        {
            foreach (string v in vals)
            {
                if (!string.IsNullOrWhiteSpace(v)) return v.Trim();
            }
            return "";
        }
    }
}
