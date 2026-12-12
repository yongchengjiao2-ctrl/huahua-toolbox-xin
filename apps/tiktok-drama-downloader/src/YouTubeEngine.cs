using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;
using System.Web;

namespace TikTokDramaDownloader
{
    internal static class YouTubeEngine
    {
        private static readonly Regex RxYouTubeUrl = new Regex(
            @"https?://(?:[a-zA-Z0-9\-]+\.)*(?:youtube\.com|youtu\.be)/[^\s""'<>，。！？）】\]]+",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        public static bool IsYouTubeInput(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return false;
            return RxYouTubeUrl.IsMatch(raw) ||
                   Regex.IsMatch(raw.Trim(), @"^(?:www\.|m\.|music\.)?(?:youtube\.com|youtu\.be)/", RegexOptions.IgnoreCase);
        }

        public static string ExtractAndNormalizeUrl(string raw, out bool isPlaylist)
        {
            isPlaylist = false;
            if (string.IsNullOrWhiteSpace(raw))
                throw new ArgumentException("请粘贴 YouTube 视频、Shorts 短视频或播放列表链接。");

            string candidate = raw.Trim();
            Match m = RxYouTubeUrl.Match(candidate);
            if (m.Success)
            {
                candidate = m.Value;
            }
            else if (Regex.IsMatch(candidate, @"^(?:www\.|m\.|music\.)?(?:youtube\.com|youtu\.be)/", RegexOptions.IgnoreCase))
            {
                candidate = "https://" + candidate;
            }
            candidate = candidate.TrimEnd(')', ']', '>', '，', '。', '；', ',', ';');

            if (!Uri.TryCreate(candidate, UriKind.Absolute, out Uri uri) ||
                (uri.Scheme != Uri.UriSchemeHttp && uri.Scheme != Uri.UriSchemeHttps))
            {
                throw new ArgumentException("无效的 YouTube 链接格式，请粘贴完整的 https://www.youtube.com/... 或 https://youtu.be/... 链接。");
            }

            string host = uri.Host.ToLowerInvariant();
            if (host == "youtu.be" || host.EndsWith(".youtu.be"))
            {
                string vid = uri.AbsolutePath.Trim('/');
                if (string.IsNullOrWhiteSpace(vid))
                    throw new ArgumentException("youtu.be 短链缺少视频 ID。");
                return "https://www.youtube.com/watch?v=" + vid;
            }

            if (!host.Equals("youtube.com", StringComparison.OrdinalIgnoreCase) &&
                !host.EndsWith(".youtube.com", StringComparison.OrdinalIgnoreCase))
            {
                throw new ArgumentException("非 YouTube 官方域名链接。");
            }

            var q = HttpUtility.ParseQueryString(uri.Query ?? "");
            string path = uri.AbsolutePath ?? "";

            if (path.StartsWith("/playlist", StringComparison.OrdinalIgnoreCase))
            {
                string listId = (q["list"] ?? "").Trim();
                if (string.IsNullOrEmpty(listId))
                    throw new ArgumentException("YouTube 播放列表链接缺少 list 参数。");
                isPlaylist = true;
                return "https://www.youtube.com/playlist?list=" + Uri.EscapeDataString(listId);
            }

            if (path.StartsWith("/shorts/", StringComparison.OrdinalIgnoreCase))
            {
                string[] segs = path.Trim('/').Split('/');
                if (segs.Length >= 2 && !string.IsNullOrWhiteSpace(segs[1]))
                    return "https://www.youtube.com/shorts/" + segs[1];
            }

            string videoId = (q["v"] ?? "").Trim();
            string playlistId = (q["list"] ?? "").Trim();
            if (string.IsNullOrEmpty(videoId) && !string.IsNullOrEmpty(playlistId))
            {
                isPlaylist = true;
                return "https://www.youtube.com/playlist?list=" + Uri.EscapeDataString(playlistId);
            }

            return uri.ToString();
        }

        public static string BuildFormatSelector(string videoQuality)
        {
            string q = (videoQuality ?? "1080p").Trim().ToLowerInvariant();
            switch (q)
            {
                case "best":
                case "4k":
                case "2160p":
                    // Up to 4K/2K highest resolution muxed to MP4
                    return "bv*+ba/b";
                case "1440p":
                case "2k":
                    return "bv*[height<=1440]+ba/bv*[width<=1440]+ba/b[height<=1440]/b";
                case "720p":
                    return "bv*[height<=720][vcodec^=avc1]+ba[acodec^=mp4a]/bv*[width<=720][vcodec^=avc1]+ba[acodec^=mp4a]/bv*[height<=720]+ba/bv*[width<=720]+ba/b[height<=720]/b";
                case "480p":
                    return "bv*[height<=480][vcodec^=avc1]+ba[acodec^=mp4a]/bv*[width<=480][vcodec^=avc1]+ba[acodec^=mp4a]/bv*[height<=480]+ba/b[height<=480]/b";
                default:
                    // 1080p Full HD (supports both 1920x1080 landscape and 1080x1920 vertical short dramas!)
                    return "bv*[height<=1080][vcodec^=avc1]+ba[acodec^=mp4a]/bv*[width<=1080][vcodec^=avc1]+ba[acodec^=mp4a]/bv*[height<=1080]+ba/bv*[width<=1080]+ba/b[height<=1080]/b";
            }
        }

        public static async Task<DramaCatalog> ReadCatalogAsync(
            string rawInput,
            string proxyUrl,
            string cookiesFilePath,
            CancellationToken ct)
        {
            string normalizedUrl = ExtractAndNormalizeUrl(rawInput, out bool isPlaylist);
            string json = await YtDlpRunner.DumpJsonAsync(
                normalizedUrl,
                proxyUrl: proxyUrl,
                bypassProxy: false,
                flatPlaylist: isPlaylist,
                maxPlaylistItems: 200,
                cookiesFilePath: cookiesFilePath,
                timeoutMs: 55000,
                ct: ct).ConfigureAwait(false);

            var root = JsonUtil.ParseObject(json);
            if (root == null)
                throw new InvalidOperationException("YouTube 返回数据为空，无法解析视频信息。");

            string type = JsonUtil.GetString(root, "_type");
            bool hasEntries = string.Equals(type, "playlist", StringComparison.OrdinalIgnoreCase) || root.ContainsKey("entries");

            if (hasEntries && root.TryGetValue("entries", out object entriesObj) && entriesObj is IEnumerable entriesList)
            {
                var catalog = new DramaCatalog
                {
                    Platform = PlatformNames.YouTube,
                    PlatformBadge = "▶ YouTube 播放列表 · 免登录批量直下",
                    IsSingleVideo = false,
                    SourceLink = normalizedUrl,
                    DramaId = JsonUtil.GetString(root, "id", "Playlist"),
                    Title = JsonUtil.GetString(root, "title", "YouTube 播放列表"),
                    Description = JsonUtil.GetString(root, "description", ""),
                    AuthorNickname = JsonUtil.GetString(root, "uploader", JsonUtil.GetString(root, "channel", "YouTube")),
                    AuthorUniqueId = JsonUtil.GetString(root, "channel_id", ""),
                    CoverUrl = PickBestThumbnail(root)
                };

                int idx = 0;
                double totalDur = 0;
                foreach (object item in entriesList)
                {
                    if (!(item is Dictionary<string, object> ed)) continue;
                    string eid = JsonUtil.GetString(ed, "id");
                    string etitle = JsonUtil.GetString(ed, "title");
                    if (string.IsNullOrWhiteSpace(eid) ||
                        string.Equals(etitle, "[Private video]", StringComparison.OrdinalIgnoreCase) ||
                        string.Equals(etitle, "[Deleted video]", StringComparison.OrdinalIgnoreCase))
                    {
                        continue;
                    }

                    idx++;
                    double dur = JsonUtil.GetDouble(ed, "duration", 0);
                    totalDur += dur;
                    string eurl = JsonUtil.GetString(ed, "url");
                    if (string.IsNullOrWhiteSpace(eurl) || !eurl.StartsWith("http", StringComparison.OrdinalIgnoreCase))
                        eurl = "https://www.youtube.com/watch?v=" + eid;

                    string thumb = PickBestThumbnail(ed);
                    if (string.IsNullOrEmpty(catalog.CoverUrl) && !string.IsNullOrEmpty(thumb))
                        catalog.CoverUrl = thumb;

                    catalog.Episodes[idx] = new DramaEpisodeInfo
                    {
                        Number = idx,
                        ItemId = eid,
                        Title = string.IsNullOrWhiteSpace(etitle) ? ("YouTube #" + idx) : etitle,
                        PageUrl = eurl,
                        Duration = dur,
                        Author = JsonUtil.GetString(ed, "uploader", catalog.AuthorNickname),
                        CoverUrl = thumb,
                        PlayCount = JsonUtil.GetLong(ed, "view_count", 0)
                    };
                }

                if (catalog.Episodes.Count == 0)
                    throw new InvalidOperationException("该 YouTube 播放列表没有可公开下载的视频。");

                catalog.TotalEpisodes = catalog.Episodes.Count;
                catalog.TotalDurationSec = (int)Math.Round(totalDur);
                return catalog;
            }

            // Single Video or YouTube Short
            string vidId = JsonUtil.GetString(root, "id", "video");
            string title = JsonUtil.GetString(root, "title", "YouTube 视频");
            double duration = JsonUtil.GetDouble(root, "duration", 0);
            string uploader = JsonUtil.GetString(root, "uploader", JsonUtil.GetString(root, "channel", "YouTube"));
            string uploaderId = JsonUtil.GetString(root, "uploader_id", "").TrimStart('@');
            string cover = PickBestThumbnail(root);
            string resolution = JsonUtil.GetString(root, "resolution", "");
            int width = JsonUtil.GetInt(root, "width", 0);
            int height = JsonUtil.GetInt(root, "height", 0);
            string dimText = (width > 0 && height > 0) ? (width + "×" + height) : resolution;
            int maxSide = Math.Max(width, height);
            string resTag = maxSide >= 3800 || height >= 2160 ? "4K UHD" : (maxSide >= 2500 || height >= 1440 ? "2K QHD" : (maxSide >= 1900 || height >= 1080 ? "1080P HD" : (string.IsNullOrEmpty(dimText) ? "高清" : dimText)));

            string desc = JsonUtil.GetString(root, "description", "");
            if (desc.Length > 240) desc = desc.Substring(0, 240) + "…";
            if (string.IsNullOrWhiteSpace(desc))
                desc = string.Format("免登录最高支持 {0} 音画无损合并下载。", resTag);

            var singleCatalog = new DramaCatalog
            {
                Platform = PlatformNames.YouTube,
                PlatformBadge = "▶ YouTube · 免登录 " + resTag,
                IsSingleVideo = true,
                SourceLink = normalizedUrl,
                DramaId = vidId,
                StartEpisode = 1,
                Title = title,
                Description = desc,
                CoverUrl = cover,
                AuthorNickname = uploader,
                AuthorUniqueId = uploaderId,
                TotalEpisodes = 1,
                TotalDurationSec = (int)Math.Round(duration)
            };

            singleCatalog.Episodes[1] = new DramaEpisodeInfo
            {
                Number = 1,
                ItemId = vidId,
                Title = title,
                PageUrl = string.IsNullOrWhiteSpace(JsonUtil.GetString(root, "webpage_url")) ? normalizedUrl : JsonUtil.GetString(root, "webpage_url"),
                Duration = duration,
                Author = uploader,
                CoverUrl = cover,
                PlayCount = JsonUtil.GetLong(root, "view_count", 0),
                ResolutionText = dimText
            };

            return singleCatalog;
        }

        public static async Task<string> DownloadEpisodeAsync(
            DramaCatalog catalog,
            DramaEpisodeInfo episode,
            string targetFolder,
            string outputFileName,
            string videoQuality,
            bool exportMp3,
            string proxyUrl,
            string cookiesFilePath,
            Func<CancellationToken, Task> waitPause,
            Action<YtDlpProgressInfo> onProgress,
            CancellationToken ct)
        {
            Directory.CreateDirectory(targetFolder);
            string finalMp4 = Path.Combine(targetFolder, outputFileName);
            string targetUrl = !string.IsNullOrWhiteSpace(episode.PageUrl) ? episode.PageUrl : catalog.SourceLink;
            string fmt = BuildFormatSelector(videoQuality);

            await YtDlpRunner.DownloadVideoToMp4Async(
                url: targetUrl,
                outputMp4Path: finalMp4,
                formatSelector: fmt,
                proxyUrl: proxyUrl,
                bypassProxy: false,
                referer: "https://www.youtube.com/",
                cookiesFilePath: cookiesFilePath,
                waitPause: waitPause,
                onProgress: onProgress,
                ct: ct).ConfigureAwait(false);

            if (exportMp3)
            {
                onProgress?.Invoke(new YtDlpProgressInfo { Stage = "同步提取 MP3 音频…", Percent = 98 });
                string mp3Path = Path.Combine(targetFolder, "MP3", Path.GetFileNameWithoutExtension(outputFileName) + ".mp3");
                await FfmpegProcessor.ExtractMp3Async(finalMp4, mp3Path, ct).ConfigureAwait(false);
            }

            return finalMp4;
        }

        private static string PickBestThumbnail(Dictionary<string, object> dict)
        {
            string direct = JsonUtil.GetString(dict, "thumbnail");
            if (!string.IsNullOrWhiteSpace(direct) && direct.StartsWith("http", StringComparison.OrdinalIgnoreCase))
                return direct;

            if (dict.TryGetValue("thumbnails", out object thObj) && thObj is IEnumerable list)
            {
                string best = "";
                foreach (object item in list)
                {
                    if (item is Dictionary<string, object> td)
                    {
                        string u = JsonUtil.GetString(td, "url");
                        if (!string.IsNullOrWhiteSpace(u) && u.StartsWith("http", StringComparison.OrdinalIgnoreCase))
                            best = u;
                    }
                }
                return best;
            }
            return "";
        }
    }
}
