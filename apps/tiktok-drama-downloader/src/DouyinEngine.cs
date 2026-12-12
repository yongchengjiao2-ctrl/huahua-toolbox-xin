using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Net;
using System.Net.Http;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using System.Web;

namespace TikTokDramaDownloader
{
    /// <summary>
    /// Login-Free Domestic Direct Douyin (国内抖音) Video & Collection Engine:
    /// - 100% Domestic China Direct Network (UseProxy = false, --no-proxy-server WebView2)
    /// - Supports full Douyin App share copy text ("7.43 复制打开抖音... https://v.douyin.com/xxx/"),
    ///   douyin.com/video/{id}, douyin.com/jingxuan?modal_id={id}, iesdouyin.com/share/video/{id}, or raw 19-digit aweme_id.
    /// - Extracts 4K/1080P watermark-free DASH (media-video-* + media-audio-*) & progressive CDN streams via Domestic Direct WebView2,
    ///   downloads via 4-connection parallel HTTP Range, and losslessly muxes with FFmpeg.
    /// </summary>
    internal static class DouyinEngine
    {
        private const string DesktopUa =
            "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";

        private static readonly Regex RxDouyinUrl = new Regex(
            @"https?://(?:[a-zA-Z0-9\-]+\.)*(?:douyin\.com|iesdouyin\.com)/[^\s""'<>，。！？）】\]]+",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxAwemePathId = new Regex(
            @"/(?:video|note|slides)/(\d{15,22})",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxRawDigitsId = new Regex(
            @"^\d{18,21}$",
            RegexOptions.Compiled);

        private static readonly Regex RxDouyinMediaHost = new Regex(
            @"(?:^|\.)(?:douyinvod\.com|bytevcloudcdn\.com|zjcdn\.com|amemv\.com|snssdk\.com)$",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        public static bool IsDouyinInput(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return false;
            return RxDouyinUrl.IsMatch(raw) ||
                   (raw.IndexOf("复制打开抖音", StringComparison.OrdinalIgnoreCase) >= 0 && raw.IndexOf("http", StringComparison.OrdinalIgnoreCase) >= 0) ||
                   Regex.IsMatch(raw.Trim(), @"^(?:www\.|v\.)?(?:douyin\.com|iesdouyin\.com)/", RegexOptions.IgnoreCase);
        }

        public static bool IsAllowedDouyinMediaUrl(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return false;
            if (!Uri.TryCreate(url.Trim(), UriKind.Absolute, out Uri u)) return false;
            if (u.Scheme != Uri.UriSchemeHttps && u.Scheme != Uri.UriSchemeHttp) return false;

            string full = url.ToLowerInvariant();
            if (full.Contains("uuu_265.mp4") ||
                full.Contains("douyinstatic.com/obj/") ||
                full.Contains("login-guide") ||
                full.Contains("splash"))
            {
                return false;
            }

            if (RxDouyinMediaHost.IsMatch(u.Host))
                return true;

            return u.Host.EndsWith(".douyin.com", StringComparison.OrdinalIgnoreCase) &&
                   full.Contains("/video/tos/");
        }

        private static HttpClient CreateDirectClient(int timeoutSec = 18, bool allowRedirect = false)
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

        public static async Task<(string CanonicalUrl, string AwemeId)> ResolveCanonicalVideoUrlAsync(string raw, CancellationToken ct)
        {
            if (string.IsNullOrWhiteSpace(raw))
                throw new ArgumentException("请粘贴抖音视频分享口令（含 v.douyin.com 链接）或网页版视频链接。");

            string trimmed = raw.Trim();
            if (RxRawDigitsId.IsMatch(trimmed))
            {
                return ("https://www.douyin.com/video/" + trimmed, trimmed);
            }

            string url = "";
            Match m = RxDouyinUrl.Match(trimmed);
            if (m.Success)
            {
                url = m.Value.TrimEnd(')', ']', '>', '，', '。', '；', '！', '？', ',', ';', '"', '\'');
            }
            else if (Regex.IsMatch(trimmed, @"^(?:www\.|v\.)?(?:douyin\.com|iesdouyin\.com)/", RegexOptions.IgnoreCase))
            {
                url = "https://" + trimmed;
            }
            else
            {
                throw new ArgumentException("未识别到有效的抖音链接（支持粘贴抖音 App 分享口令 https://v.douyin.com/... 或网页 https://www.douyin.com/video/...）。");
            }

            // Follow v.douyin.com short link redirect directly over domestic network
            if (Uri.TryCreate(url, UriKind.Absolute, out Uri parsed) &&
                parsed.Host.Equals("v.douyin.com", StringComparison.OrdinalIgnoreCase))
            {
                using (var client = CreateDirectClient(15, allowRedirect: false))
                {
                    string cur = url;
                    for (int hop = 0; hop < 6; hop++)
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
                                string hitId = TryExtractAwemeId(cur);
                                if (!string.IsNullOrEmpty(hitId))
                                    return ("https://www.douyin.com/video/" + hitId, hitId);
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

            string awemeId = TryExtractAwemeId(url);
            if (!string.IsNullOrEmpty(awemeId))
            {
                return ("https://www.douyin.com/video/" + awemeId, awemeId);
            }

            return (url, "");
        }

        public static string TryExtractAwemeId(string url)
        {
            if (string.IsNullOrWhiteSpace(url)) return "";
            Match pm = RxAwemePathId.Match(url);
            if (pm.Success) return pm.Groups[1].Value;

            if (Uri.TryCreate(url, UriKind.Absolute, out Uri u))
            {
                var q = HttpUtility.ParseQueryString(u.Query ?? "");
                string modalId = (q["modal_id"] ?? q["vid"] ?? "").Trim();
                if (Regex.IsMatch(modalId, @"^\d{15,22}$"))
                    return modalId;
            }
            return "";
        }

        public static List<MediaCandidate> BuildCandidatesFromCapturedUrls(IEnumerable<string> rawUrls, bool preferMostRecentIdentity = false)
        {
            var valid = (rawUrls ?? Enumerable.Empty<string>())
                .Where(IsAllowedDouyinMediaUrl)
                .Distinct(StringComparer.Ordinal)
                .ToList();

            var dashVideos = valid.Where(u => u.IndexOf("/media-video-", StringComparison.OrdinalIgnoreCase) >= 0).ToList();
            var dashAudios = valid.Where(u => u.IndexOf("/media-audio-", StringComparison.OrdinalIgnoreCase) >= 0).ToList();
            var progressives = valid.Where(u =>
                u.IndexOf("/media-video-", StringComparison.OrdinalIgnoreCase) < 0 &&
                u.IndexOf("/media-audio-", StringComparison.OrdinalIgnoreCase) < 0).ToList();

            var candidates = new List<MediaCandidate>();

            // 1. Pair DASH high-resolution video (4K/2K/1080P) + DASH audio by rc= video token or highest bitrate
            if (dashVideos.Count > 0 && dashAudios.Count > 0)
            {
                string preferredRc = preferMostRecentIdentity
                    ? (dashVideos.AsEnumerable().Reverse().Select(ExtractDouyinRcIdentity).FirstOrDefault(k => !string.IsNullOrEmpty(k)) ?? "")
                    : (dashVideos.Select(ExtractDouyinRcIdentity).FirstOrDefault(k => !string.IsNullOrEmpty(k)) ?? "");

                var sortedVideos = dashVideos
                    .OrderByDescending(v => !string.IsNullOrEmpty(preferredRc) && string.Equals(ExtractDouyinRcIdentity(v), preferredRc, StringComparison.Ordinal) ? 1 : 0)
                    .ThenByDescending(ExtractBitrateParam)
                    .ToList();
                var sortedAudios = dashAudios.OrderByDescending(ExtractBitrateParam).ToList();

                foreach (string v in sortedVideos)
                {
                    string vRcKey = ExtractDouyinRcIdentity(v);
                    string matchedAudio = sortedAudios.FirstOrDefault(a =>
                        !string.IsNullOrEmpty(vRcKey) && string.Equals(ExtractDouyinRcIdentity(a), vRcKey, StringComparison.Ordinal))
                        ?? sortedAudios[0];

                    candidates.Add(new MediaCandidate
                    {
                        VideoUrl = v,
                        AudioUrl = matchedAudio,
                        BitrateKbps = ExtractBitrateParam(v),
                        CodecLabel = v.IndexOf("hvc1", StringComparison.OrdinalIgnoreCase) >= 0 ? "HEVC" : "H.264"
                    });
                }
            }

            // 2. Progressive muxed MP4 streams
            IEnumerable<string> orderedProg = preferMostRecentIdentity
                ? progressives.AsEnumerable().Reverse()
                : progressives.OrderByDescending(ExtractBitrateParam);
            foreach (string p in orderedProg)
            {
                candidates.Add(new MediaCandidate
                {
                    VideoUrl = p,
                    AudioUrl = "",
                    BitrateKbps = ExtractBitrateParam(p),
                    CodecLabel = "H.264"
                });
            }

            return candidates;
        }

        private static List<MediaCandidate> OrderCandidatesByQualityPreference(List<MediaCandidate> src, string videoQuality)
        {
            if (src == null || src.Count <= 1) return src ?? new List<MediaCandidate>();
            string q = (videoQuality ?? "1080p").Trim().ToLowerInvariant();
            if (q == "best" || q == "4k" || q == "2160p")
                return src;

            // Douyin DASH bt= parameter is in kbps: ~3500-15000 = 4K/2K, ~1200-3200 = 1080P, ~600-1200 = 720P, <600 = 540P/480P
            long targetMaxKbps = q == "1440p" ? 6500 : (q == "720p" ? 1350 : (q == "480p" ? 750 : 3400));
            return src
                .OrderByDescending(c => c.BitrateKbps > 0 && c.BitrateKbps <= targetMaxKbps ? 1 : 0)
                .ThenByDescending(c => c.BitrateKbps > 0 && c.BitrateKbps <= targetMaxKbps ? c.BitrateKbps : -c.BitrateKbps)
                .ToList();
        }

        private static long ExtractBitrateParam(string url)
        {
            Match m = Regex.Match(url ?? "", @"[?&](?:br|bt)=(\d+)");
            if (m.Success && long.TryParse(m.Groups[1].Value, out long br))
                return br;
            return 0;
        }

        private static string ExtractDouyinRcIdentity(string url)
        {
            try
            {
                if (!Uri.TryCreate(url, UriKind.Absolute, out Uri u)) return "";
                var q = HttpUtility.ParseQueryString(u.Query ?? "");
                string rc = q["rc"] ?? "";
                int bp = rc.IndexOf("Bp", StringComparison.Ordinal);
                if (bp >= 0 && bp + 18 <= rc.Length)
                    return rc.Substring(bp + 2, 16);
            }
            catch { }
            return "";
        }

        public static async Task<DramaCatalog> ReadCatalogAsync(
            string rawInput,
            Func<string, CancellationToken, Task<DomesticWebMediaCapture>> resolveViaDomesticWebView,
            CancellationToken ct)
        {
            var (canonicalUrl, awemeId) = await ResolveCanonicalVideoUrlAsync(rawInput, ct).ConfigureAwait(false);
            if (resolveViaDomesticWebView == null)
                throw new InvalidOperationException("国内直连浏览器引擎尚未就绪，请稍候重试。");

            DomesticWebMediaCapture cap = await resolveViaDomesticWebView(canonicalUrl, ct).ConfigureAwait(false);
            if (cap == null || cap.Candidates == null || cap.Candidates.Count == 0)
            {
                throw new InvalidOperationException("未能从该抖音链接捕获到高清视频流：若遇到抖音验证码或登录弹窗，可点击顶部「展开国内浏览器」在右侧面板查看播放后点击「⬇ 提取当前视频」一键下载！");
            }

            string finalId = !string.IsNullOrEmpty(awemeId)
                ? awemeId
                : (!string.IsNullOrEmpty(cap.VideoId) ? cap.VideoId : TryExtractAwemeId(cap.PageUrl));
            if (string.IsNullOrEmpty(finalId))
                finalId = "DY" + Math.Abs(canonicalUrl.GetHashCode());

            string cleanTitle = CleanDouyinTitle(cap.Title);
            if (string.IsNullOrWhiteSpace(cleanTitle))
                cleanTitle = "抖音视频_" + finalId;

            string author = string.IsNullOrWhiteSpace(cap.Author) ? "抖音创作者" : cap.Author.Trim().TrimStart('@');

            var catalog = new DramaCatalog
            {
                Platform = PlatformNames.Douyin,
                PlatformBadge = "🎶 国内抖音 · 免登录无水印 4K/1080P 国内直连",
                IsSingleVideo = true,
                SourceLink = canonicalUrl,
                DramaId = finalId,
                StartEpisode = 1,
                Title = cleanTitle,
                Description = string.IsNullOrWhiteSpace(cap.Description) ? "抖音无水印原画音视频国内宽带满速直连合成" : cap.Description,
                CoverUrl = cap.CoverUrl ?? "",
                AuthorNickname = author,
                TotalEpisodes = 1,
                TotalDurationSec = (int)Math.Round(cap.Duration)
            };

            catalog.Episodes[1] = new DramaEpisodeInfo
            {
                Number = 1,
                ItemId = finalId,
                Title = cleanTitle,
                PageUrl = canonicalUrl,
                Duration = cap.Duration,
                Author = author,
                CoverUrl = cap.CoverUrl ?? "",
                DirectCandidates = cap.Candidates
            };

            return catalog;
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
            List<MediaCandidate> candidates = (episode.DirectCandidates != null && episode.DirectCandidates.Count > 0)
                ? new List<MediaCandidate>(episode.DirectCandidates)
                : new List<MediaCandidate>();

            string pageUrl = !string.IsNullOrWhiteSpace(episode.PageUrl) ? episode.PageUrl : catalog.SourceLink;
            if (candidates.Count == 0 && resolveViaDomesticWebView != null)
            {
                onProgress?.Invoke(new YtDlpProgressInfo { Stage = "正在提取抖音无水印高清流…", Percent = 4, TrackLabel = "解析抖音源" });
                var cap = await resolveViaDomesticWebView(pageUrl, ct).ConfigureAwait(false);
                if (cap != null && cap.Candidates != null)
                    candidates.AddRange(cap.Candidates);
            }

            if (candidates.Count == 0)
                throw new InvalidOperationException("未获取到可用的抖音视频流，请重试或展开右侧国内浏览器播放后提取。");

            candidates = OrderCandidatesByQualityPreference(candidates, videoQuality);

            Directory.CreateDirectory(targetFolder);
            string finalMp4 = Path.Combine(targetFolder, outputFileName);
            string runId = Guid.NewGuid().ToString("N").Substring(0, 8);
            string tmpV = Path.Combine(targetFolder, ".dy_v_" + runId + ".m4s");
            string tmpA = Path.Combine(targetFolder, ".dy_a_" + runId + ".m4s");
            string tmpMux = Path.Combine(targetFolder, ".dy_mux_" + runId + ".mp4");

            Exception lastErr = null;
            try
            {
                for (int attempt = 0; attempt < 2; attempt++)
                {
                    foreach (MediaCandidate cand in candidates)
                    {
                        if (string.IsNullOrWhiteSpace(cand.VideoUrl)) continue;
                        try
                        {
                            try { if (File.Exists(tmpV)) File.Delete(tmpV); } catch { }
                            try { if (File.Exists(tmpA)) File.Delete(tmpA); } catch { }
                            try { if (File.Exists(tmpMux)) File.Delete(tmpMux); } catch { }

                            long vTot = 0, aTot = 0, vRec = 0, aRec = 0;
                            long vSpdBits = 0, aSpdBits = 0;
                            double maxPct = 6.0;
                            object pctLock = new object();
                            bool hasAudioTrack = !string.IsNullOrWhiteSpace(cand.AudioUrl);
                            string resHint = QualityTierHelper.GetShortBadge(videoQuality);

                            onProgress?.Invoke(new YtDlpProgressInfo
                            {
                                Stage = "国内直连 4 线程拉取抖音无水印流…",
                                TrackLabel = hasAudioTrack ? "音画双轨并发" : "无水印原片流",
                                ResolutionLabel = resHint,
                                Percent = 6
                            });

                            Action emitCombined = () =>
                            {
                                if (onProgress == null) return;
                                lock (pctLock)
                                {
                                    long sumRec = Interlocked.Read(ref vRec) + Interlocked.Read(ref aRec);
                                    long vt = Interlocked.Read(ref vTot);
                                    long at = Interlocked.Read(ref aTot);
                                    long sumTot = (hasAudioTrack && (vt <= 0 || at <= 0)) ? 0 : (vt + at);
                                    double spd = BitConverter.Int64BitsToDouble(Interlocked.Read(ref vSpdBits)) +
                                                 BitConverter.Int64BitsToDouble(Interlocked.Read(ref aSpdBits));
                                    if (sumTot > 0)
                                    {
                                        double rawP = 6.0 + ((sumRec * 89.0) / sumTot);
                                        if (rawP > maxPct) maxPct = Math.Min(95.0, rawP);
                                    }
                                    string eta = "";
                                    if (sumTot > sumRec && spd > 20480)
                                    {
                                        int remSec = (int)Math.Ceiling((sumTot - sumRec) / spd);
                                        eta = string.Format("{0:D2}:{1:D2}", remSec / 60, remSec % 60);
                                    }
                                    onProgress(new YtDlpProgressInfo
                                    {
                                        Stage = string.Format("{0} · {1:F1}%", hasAudioTrack ? "音画双轨拉流" : "原片拉流", maxPct),
                                        TrackLabel = hasAudioTrack ? "音画双轨并发" : "无水印原片",
                                        ResolutionLabel = resHint,
                                        Percent = maxPct,
                                        BytesReceived = sumRec,
                                        TotalBytes = sumTot > 0 ? (long?)sumTot : null,
                                        SpeedBytesPerSec = spd,
                                        EtaText = eta
                                    });
                                }
                            };

                            var vTask = BilibiliEngine.DirectRangeDownloadToFileAsync(
                                cand.VideoUrl,
                                "https://www.douyin.com/",
                                tmpV,
                                waitPause,
                                (rec, tot, spd) =>
                                {
                                    Interlocked.Exchange(ref vRec, rec);
                                    if (tot.HasValue) Interlocked.Exchange(ref vTot, tot.Value);
                                    Interlocked.Exchange(ref vSpdBits, BitConverter.DoubleToInt64Bits(spd));
                                    emitCombined();
                                },
                                ct);

                            if (hasAudioTrack)
                            {
                                var aTask = BilibiliEngine.DirectRangeDownloadToFileAsync(
                                    cand.AudioUrl,
                                    "https://www.douyin.com/",
                                    tmpA,
                                    waitPause,
                                    (rec, tot, spd) =>
                                    {
                                        Interlocked.Exchange(ref aRec, rec);
                                        if (tot.HasValue) Interlocked.Exchange(ref aTot, tot.Value);
                                        Interlocked.Exchange(ref aSpdBits, BitConverter.DoubleToInt64Bits(spd));
                                        emitCombined();
                                    },
                                    ct);
                                await Task.WhenAll(vTask, aTask).ConfigureAwait(false);
                            }
                            else
                            {
                                await vTask.ConfigureAwait(false);
                            }

                            onProgress?.Invoke(new YtDlpProgressInfo { Stage = "FFmpeg 无损合成音画…", Percent = 96 });
                            await FfmpegProcessor.MuxToMp4Async(tmpV, hasAudioTrack && File.Exists(tmpA) ? tmpA : null, tmpMux, ct).ConfigureAwait(false);
                            await FfmpegProcessor.VerifyMp4Async(tmpMux, expectedDuration: 0, allowLonger: true, ct).ConfigureAwait(false);

                            if (File.Exists(finalMp4)) File.Delete(finalMp4);
                            File.Move(tmpMux, finalMp4);
                            lastErr = null;
                            goto DownloadOk;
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

                    // Refresh expired CDN URLs once via Domestic WebView2 if needed
                    if (attempt == 0 && resolveViaDomesticWebView != null)
                    {
                        var refreshed = await resolveViaDomesticWebView(pageUrl, ct).ConfigureAwait(false);
                        if (refreshed != null && refreshed.Candidates != null && refreshed.Candidates.Count > 0)
                        {
                            candidates = refreshed.Candidates;
                            continue;
                        }
                    }
                    break;
                }

                throw new InvalidOperationException("抖音视频下载失败：" + (lastErr != null ? lastErr.Message : "流不可用"));

            DownloadOk:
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
                try { if (File.Exists(tmpV)) File.Delete(tmpV); } catch { }
                try { if (File.Exists(tmpA)) File.Delete(tmpA); } catch { }
                try { if (File.Exists(tmpMux)) File.Delete(tmpMux); } catch { }
            }
        }

        internal static string CleanDouyinTitle(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return "";
            string s = raw.Trim();
            if (s.EndsWith("- 抖音", StringComparison.Ordinal))
                s = s.Substring(0, s.Length - 4).Trim();
            int nl = s.IndexOfAny(new[] { '\r', '\n' });
            if (nl > 0) s = s.Substring(0, nl).Trim();
            if (s.Length > 72) s = s.Substring(0, 72).Trim();
            return s;
        }
    }
}
