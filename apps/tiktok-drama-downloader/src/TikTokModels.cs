using System;
using System.Collections.Generic;
using System.IO;
using System.Text;
using System.Text.RegularExpressions;
using System.Web.Script.Serialization;

namespace TikTokDramaDownloader
{
    internal sealed class ParsedDramaLink
    {
        public string DramaId = "";
        public int StartEpisode = 1;
        public string NormalizedUrl = "";
    }

    internal sealed class MediaCandidate
    {
        public string VideoUrl = "";
        public string AudioUrl = "";
        public int Width;
        public int Height;
        public long BitrateKbps;
        public string CodecLabel = "";
    }

    internal static class QualityTierHelper
    {
        public static int GetTargetShortSide(string videoQuality)
        {
            switch ((videoQuality ?? "1080p").Trim().ToLowerInvariant())
            {
                case "best":
                case "4k":
                case "2160p":
                    return 4320;
                case "1440p":
                case "2k":
                    return 1440;
                case "720p":
                    return 720;
                case "480p":
                    return 540;
                default:
                    return 1080;
            }
        }

        public static string GetShortBadge(string videoQuality)
        {
            switch ((videoQuality ?? "1080p").Trim().ToLowerInvariant())
            {
                case "best":
                case "4k":
                case "2160p":
                    return "4K/原画最高尺寸";
                case "1440p":
                case "2k":
                    return "2K (2560×1440)";
                case "720p":
                    return "720P (1280×720)";
                case "480p":
                    return "480P (854×480)";
                default:
                    return "1080P (1920×1080)";
            }
        }
    }

    internal sealed class EpisodeMediaSource
    {
        public double Duration;
        public string UserAgent = "";
        public string CookieHeader = "";
        public List<MediaCandidate> Candidates = new List<MediaCandidate>();
    }

    internal static class PlatformNames
    {
        public const string Auto = "auto";
        public const string TikTok = "tiktok";
        public const string Hongguo = "hongguo";
        public const string YouTube = "youtube";
        public const string Bilibili = "bilibili";
        public const string Douyin = "douyin";
        public const string Xiaohongshu = "xiaohongshu";

        public static string GetDisplayLabel(string platform)
        {
            switch ((platform ?? "").Trim().ToLowerInvariant())
            {
                case Hongguo: return "红果短剧";
                case YouTube: return "YouTube";
                case Bilibili: return "B站 Bilibili";
                case Douyin: return "国内抖音";
                case Xiaohongshu: return "国内小红书";
                default: return "TikTok 短剧";
            }
        }
    }

    internal sealed class DramaEpisodeInfo
    {
        public int Number;
        public string ItemId = "";
        public string Title = "";
        public string PageUrl = "";
        public string Bvid = "";
        public long Cid;
        public double Duration;
        public string Author = "";
        public bool IsPreview;
        public bool IsLocked = false;
        public string LockReason = "";
        public string CoverUrl = "";
        public long PlayCount;
        public string ResolutionText = "";
        public List<MediaCandidate> DirectCandidates = new List<MediaCandidate>();
    }

    internal sealed class DramaCatalog
    {
        public string Platform = PlatformNames.TikTok;
        public string PlatformBadge = "";
        public bool IsSingleVideo;
        public string NoticeMessage = "";
        public string Token = "";
        public string SourceLink = "";
        public string DramaId = "";
        public int StartEpisode = 1;
        public string Title = "";
        public string Description = "";
        public string CoverUrl = "";
        public string AuthorUniqueId = "";
        public string AuthorNickname = "";
        public int TotalEpisodes;
        public int TotalDurationSec;
        public List<int> DefaultSelectedEpisodes = new List<int>();
        public SortedDictionary<int, DramaEpisodeInfo> Episodes = new SortedDictionary<int, DramaEpisodeInfo>();
    }

    internal sealed class AppSettings
    {
        public string DownloadRoot = "";
        public string BrowserMode = ""; // auto-selected on first run: "chrome" if extension detected, else "embedded"
        public string FolderNaming = "title_id"; // title_id | yingce_id
        public string FileNaming = "zh_pad3";    // zh_pad3 | ep_pad3
        public bool ExportMp3 = false;
        public string ProxyUrl = "";
        public bool PlayerMuted = true;
        public bool BrowserPaneExpanded = false; // collapsed by default for clean full-studio UI!
        public int Concurrency = 4;              // 4 parallel high-speed download workers
        public string PreferredUsNode = "";      // preferred US Clash node name (empty = auto-fastest US node)
        public bool RestoreNodeOnExit = true;    // restore user's previous Clash node on app exit
        public bool StrictUsOnly = true;         // hard-enforce US-only exit IP for TikTok login & drama access
        public string BuiltInNodeInput = "";     // subscription URL, share links (vless/vmess/trojan/ss/hy2), or YAML
        public bool BuiltInNodeEnabled = false;  // whether built-in Mihomo direct node engine is active
        public string VideoQuality = "1080p";    // "best" (4K/2K), "1080p" (HD H.264), "720p"

        public static string CustomUserDataRootOverride = "";

        public static string GetUserDataRoot()
        {
            if (!string.IsNullOrWhiteSpace(CustomUserDataRootOverride))
            {
                Directory.CreateDirectory(CustomUserDataRootOverride);
                return CustomUserDataRootOverride;
            }
            string localAppData = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            if (string.IsNullOrWhiteSpace(localAppData))
            {
                localAppData = AppDomain.CurrentDomain.BaseDirectory;
            }
            string dir = Path.Combine(localAppData, "TikTokDramaDownloader");
            Directory.CreateDirectory(dir);
            return dir;
        }

        public static string GetDefaultDownloadRoot()
        {
            string videos = Environment.GetFolderPath(Environment.SpecialFolder.MyVideos);
            if (string.IsNullOrWhiteSpace(videos) || !Directory.Exists(videos))
            {
                string profile = Environment.GetFolderPath(Environment.SpecialFolder.UserProfile);
                string downloads = string.IsNullOrWhiteSpace(profile) ? "" : Path.Combine(profile, "Downloads");
                videos = (!string.IsNullOrWhiteSpace(downloads) && Directory.Exists(downloads))
                    ? downloads
                    : Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory);
            }
            return Path.Combine(videos, "TikTok短剧下载");
        }

        public static string FindBrowserProfileWithExtension(string browserKind)
        {
            try
            {
                string local = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
                string userDataDir = string.Equals(browserKind, "edge", StringComparison.OrdinalIgnoreCase)
                    ? Path.Combine(local, "Microsoft", "Edge", "User Data")
                    : Path.Combine(local, "Google", "Chrome", "User Data");

                if (!Directory.Exists(userDataDir)) return "";

                var candidates = new List<string>();
                string defDir = Path.Combine(userDataDir, "Default");
                if (Directory.Exists(defDir)) candidates.Add(defDir);
                foreach (string sub in Directory.GetDirectories(userDataDir, "Profile *"))
                {
                    candidates.Add(sub);
                }

                string bestProfileName = "";
                long bestCookieBytes = -1;

                foreach (string dir in candidates)
                {
                    bool found = false;
                    foreach (string prefName in new[] { "Secure Preferences", "Preferences" })
                    {
                        string prefFile = Path.Combine(dir, prefName);
                        if (!File.Exists(prefFile)) continue;
                        string txt = File.ReadAllText(prefFile, Encoding.UTF8);
                        if (txt.IndexOf("shot_worker", StringComparison.OrdinalIgnoreCase) >= 0 ||
                            txt.IndexOf("AsrTools", StringComparison.OrdinalIgnoreCase) >= 0 ||
                            txt.IndexOf("TikTok 短剧下载器", StringComparison.OrdinalIgnoreCase) >= 0)
                        {
                            found = true;
                            break;
                        }
                    }
                    if (!found) continue;

                    string ckPath = Path.Combine(dir, "Network", "Cookies");
                    long ckLen = File.Exists(ckPath) ? new FileInfo(ckPath).Length : 0;
                    if (ckLen > bestCookieBytes)
                    {
                        bestCookieBytes = ckLen;
                        bestProfileName = Path.GetFileName(dir);
                    }
                }
                return bestProfileName;
            }
            catch
            {
                return "";
            }
        }

        public static string DetectDefaultBrowserMode()
        {
            // Default to the US-locked built-in Chromium engine: works out-of-the-box on 100% of Windows PCs
            // with zero browser extension required, strictly enforces US TikTok routing, and is immune to
            // third-party Chrome proxy extensions (such as SwitchyOmega/ZeroOmega) hijacking 127.0.0.1.
            return "embedded";
        }

        public static AppSettings Load()
        {
            var cfg = new AppSettings
            {
                DownloadRoot = GetDefaultDownloadRoot(),
                BrowserMode = DetectDefaultBrowserMode(),
                BrowserPaneExpanded = false,
                Concurrency = 4
            };
            try
            {
                string path = Path.Combine(GetUserDataRoot(), "settings.json");
                if (!File.Exists(path)) return cfg;
                string raw = File.ReadAllText(path, Encoding.UTF8);
                var ser = JsonUtil.CreateSerializer();
                var dict = ser.DeserializeObject(raw) as Dictionary<string, object>;
                if (dict == null) return cfg;

                string dl = JsonUtil.GetString(dict, "downloadRoot");
                if (!string.IsNullOrWhiteSpace(dl)) cfg.DownloadRoot = dl;

                string bm = JsonUtil.GetString(dict, "browserMode");
                if (!string.IsNullOrWhiteSpace(bm)) cfg.BrowserMode = bm;

                string fn = JsonUtil.GetString(dict, "folderNaming");
                if (!string.IsNullOrWhiteSpace(fn)) cfg.FolderNaming = fn;

                string epn = JsonUtil.GetString(dict, "fileNaming");
                if (!string.IsNullOrWhiteSpace(epn)) cfg.FileNaming = epn;

                cfg.ExportMp3 = JsonUtil.GetBool(dict, "exportMp3", false);
                cfg.ProxyUrl = JsonUtil.GetString(dict, "proxyUrl") ?? "";
                cfg.PlayerMuted = JsonUtil.GetBool(dict, "playerMuted", true);
                cfg.BrowserPaneExpanded = JsonUtil.GetBool(dict, "browserPaneExpanded", false);
                int conc = JsonUtil.GetInt(dict, "concurrency", 4);
                cfg.Concurrency = Math.Max(1, Math.Min(8, conc));
                cfg.PreferredUsNode = JsonUtil.GetString(dict, "preferredUsNode") ?? "";
                cfg.RestoreNodeOnExit = JsonUtil.GetBool(dict, "restoreNodeOnExit", true);
                cfg.StrictUsOnly = JsonUtil.GetBool(dict, "strictUsOnly", true);
                cfg.BuiltInNodeInput = JsonUtil.GetString(dict, "builtInNodeInput") ?? "";
                cfg.BuiltInNodeEnabled = JsonUtil.GetBool(dict, "builtInNodeEnabled", false);
                string vq = JsonUtil.GetString(dict, "videoQuality");
                if (!string.IsNullOrWhiteSpace(vq)) cfg.VideoQuality = vq;
            }
            catch { }
            return cfg;
        }

        public void Save()
        {
            try
            {
                string path = Path.Combine(GetUserDataRoot(), "settings.json");
                var payload = new Dictionary<string, object>
                {
                    ["downloadRoot"] = DownloadRoot ?? "",
                    ["browserMode"] = string.IsNullOrWhiteSpace(BrowserMode) ? "chrome" : BrowserMode,
                    ["folderNaming"] = FolderNaming ?? "title_id",
                    ["fileNaming"] = FileNaming ?? "zh_pad3",
                    ["exportMp3"] = ExportMp3,
                    ["proxyUrl"] = ProxyUrl ?? "",
                    ["playerMuted"] = PlayerMuted,
                    ["browserPaneExpanded"] = BrowserPaneExpanded,
                    ["concurrency"] = Math.Max(1, Math.Min(8, Concurrency)),
                    ["preferredUsNode"] = PreferredUsNode ?? "",
                    ["restoreNodeOnExit"] = RestoreNodeOnExit,
                    ["strictUsOnly"] = StrictUsOnly,
                    ["builtInNodeInput"] = BuiltInNodeInput ?? "",
                    ["builtInNodeEnabled"] = BuiltInNodeEnabled,
                    ["videoQuality"] = string.IsNullOrWhiteSpace(VideoQuality) ? "1080p" : VideoQuality
                };
                string json = JsonUtil.Serialize(payload);
                string tmp = path + ".tmp";
                File.WriteAllText(tmp, json, new UTF8Encoding(false));
                if (File.Exists(path)) File.Delete(path);
                File.Move(tmp, path);
            }
            catch { }
        }

        public string ResolveDramaFolder(DramaCatalog catalog)
        {
            string root = string.IsNullOrWhiteSpace(DownloadRoot) ? GetDefaultDownloadRoot() : DownloadRoot;
            if (catalog == null) return root;

            string platform = (catalog.Platform ?? PlatformNames.TikTok).Trim().ToLowerInvariant();
            if (platform == PlatformNames.YouTube)
            {
                if (catalog.IsSingleVideo)
                    return Path.Combine(root, "YouTube视频");
                string ytTitle = SanitizeFileName(catalog.Title);
                if (string.IsNullOrWhiteSpace(ytTitle)) ytTitle = "YouTube播放列表";
                if (ytTitle.Length > 48) ytTitle = ytTitle.Substring(0, 48).Trim();
                return Path.Combine(root, ytTitle + " - YouTube-" + SanitizeFileName(catalog.DramaId));
            }
            if (platform == PlatformNames.Bilibili)
            {
                if (catalog.IsSingleVideo)
                    return Path.Combine(root, "B站视频");
                string biliTitle = SanitizeFileName(catalog.Title);
                if (string.IsNullOrWhiteSpace(biliTitle)) biliTitle = "B站合集";
                if (biliTitle.Length > 48) biliTitle = biliTitle.Substring(0, 48).Trim();
                return Path.Combine(root, biliTitle + " - B站-" + SanitizeFileName(catalog.DramaId));
            }
            if (platform == PlatformNames.Douyin)
            {
                if (catalog.IsSingleVideo)
                    return Path.Combine(root, "抖音视频");
                string dyTitle = SanitizeFileName(catalog.Title);
                if (string.IsNullOrWhiteSpace(dyTitle)) dyTitle = "抖音短剧合集";
                if (dyTitle.Length > 48) dyTitle = dyTitle.Substring(0, 48).Trim();
                return Path.Combine(root, dyTitle + " - 抖音-" + SanitizeFileName(catalog.DramaId));
            }
            if (platform == PlatformNames.Xiaohongshu)
            {
                if (catalog.IsSingleVideo)
                    return Path.Combine(root, "小红书视频");
                string xhsTitle = SanitizeFileName(catalog.Title);
                if (string.IsNullOrWhiteSpace(xhsTitle)) xhsTitle = "小红书合集";
                if (xhsTitle.Length > 48) xhsTitle = xhsTitle.Substring(0, 48).Trim();
                return Path.Combine(root, xhsTitle + " - 小红书-" + SanitizeFileName(catalog.DramaId));
            }
            if (platform == PlatformNames.Hongguo)
            {
                string hgTitle = SanitizeFileName(catalog.Title);
                if (string.IsNullOrWhiteSpace(hgTitle)) hgTitle = "红果短剧";
                if (hgTitle.Length > 48) hgTitle = hgTitle.Substring(0, 48).Trim();
                return Path.Combine(root, hgTitle + " - 红果-" + SanitizeFileName(catalog.DramaId));
            }

            if (string.Equals(FolderNaming, "yingce_id", StringComparison.OrdinalIgnoreCase))
            {
                return Path.Combine(root, "TikTok-" + catalog.DramaId);
            }
            string safeTitle = SanitizeFileName(catalog.Title);
            if (string.IsNullOrWhiteSpace(safeTitle) || safeTitle.StartsWith("TikTok 短剧", StringComparison.OrdinalIgnoreCase))
            {
                return Path.Combine(root, "TikTok-" + catalog.DramaId);
            }
            if (safeTitle.Length > 48) safeTitle = safeTitle.Substring(0, 48).Trim();
            return Path.Combine(root, safeTitle + " - TikTok-" + catalog.DramaId);
        }

        public string ResolveEpisodeFileName(int episodeNumber)
        {
            if (string.Equals(FileNaming, "ep_pad3", StringComparison.OrdinalIgnoreCase))
            {
                return string.Format("EP{0:D3}.mp4", episodeNumber);
            }
            return string.Format("第{0:D3}集.mp4", episodeNumber);
        }

        public string ResolveEpisodeFileName(DramaCatalog catalog, int episodeNumber)
        {
            if (catalog == null) return ResolveEpisodeFileName(episodeNumber);
            string platform = (catalog.Platform ?? PlatformNames.TikTok).Trim().ToLowerInvariant();
            catalog.Episodes.TryGetValue(episodeNumber, out DramaEpisodeInfo ep);
            string epTitle = SanitizeFileName(ep != null ? ep.Title : "");
            if (epTitle.Length > 56) epTitle = epTitle.Substring(0, 56).Trim();

            if (platform == PlatformNames.YouTube ||
                platform == PlatformNames.Bilibili ||
                platform == PlatformNames.Douyin ||
                platform == PlatformNames.Xiaohongshu)
            {
                if (catalog.IsSingleVideo)
                {
                    string baseTitle = !string.IsNullOrWhiteSpace(epTitle) ? epTitle : SanitizeFileName(catalog.Title);
                    if (string.IsNullOrWhiteSpace(baseTitle)) baseTitle = platform.ToUpperInvariant() + "_Video";
                    if (baseTitle.Length > 60) baseTitle = baseTitle.Substring(0, 60).Trim();
                    string idTag = SanitizeFileName(!string.IsNullOrWhiteSpace(ep?.ItemId) ? ep.ItemId : catalog.DramaId);
                    return string.IsNullOrWhiteSpace(idTag)
                        ? (baseTitle + ".mp4")
                        : string.Format("{0} [{1}].mp4", baseTitle, idTag);
                }

                string prefix = string.Equals(FileNaming, "ep_pad3", StringComparison.OrdinalIgnoreCase)
                    ? string.Format("EP{0:D3}", episodeNumber)
                    : string.Format("P{0:D3}", episodeNumber);
                return string.IsNullOrWhiteSpace(epTitle)
                    ? (prefix + ".mp4")
                    : string.Format("{0} - {1}.mp4", prefix, epTitle);
            }

            if (platform == PlatformNames.Hongguo && !string.IsNullOrWhiteSpace(epTitle))
            {
                string hgPrefix = string.Equals(FileNaming, "ep_pad3", StringComparison.OrdinalIgnoreCase)
                    ? string.Format("EP{0:D3}", episodeNumber)
                    : string.Format("第{0:D3}集", episodeNumber);
                return string.Format("{0} - {1}.mp4", hgPrefix, epTitle);
            }

            return ResolveEpisodeFileName(episodeNumber);
        }

        public static string SanitizeFileName(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return "";
            char[] invalid = Path.GetInvalidFileNameChars();
            var sb = new StringBuilder(raw.Length);
            foreach (char c in raw.Trim())
            {
                if (c < 32 || Array.IndexOf(invalid, c) >= 0 || c == '/' || c == '\\' || c == ':' || c == '*' || c == '?' || c == '"' || c == '<' || c == '>' || c == '|')
                {
                    sb.Append(' ');
                }
                else
                {
                    sb.Append(c);
                }
            }
            string cleaned = Regex.Replace(sb.ToString(), @"\s+", " ").Trim().TrimEnd('.');
            return cleaned;
        }
    }

    internal static class JsonUtil
    {
        public static JavaScriptSerializer CreateSerializer()
        {
            return new JavaScriptSerializer { MaxJsonLength = int.MaxValue, RecursionLimit = 128 };
        }

        public static string Serialize(object obj)
        {
            return CreateSerializer().Serialize(obj);
        }

        public static Dictionary<string, object> ParseObject(string json)
        {
            if (string.IsNullOrWhiteSpace(json)) return null;
            return CreateSerializer().DeserializeObject(json) as Dictionary<string, object>;
        }

        public static string GetString(Dictionary<string, object> dict, string key, string fallback = "")
        {
            if (dict == null || !dict.TryGetValue(key, out object val) || val == null) return fallback;
            return Convert.ToString(val);
        }

        public static int GetInt(Dictionary<string, object> dict, string key, int fallback = 0)
        {
            if (dict == null || !dict.TryGetValue(key, out object val) || val == null) return fallback;
            if (val is int i) return i;
            if (val is long l) return (int)l;
            if (int.TryParse(Convert.ToString(val), out int parsed)) return parsed;
            return fallback;
        }

        public static long GetLong(Dictionary<string, object> dict, string key, long fallback = 0)
        {
            if (dict == null || !dict.TryGetValue(key, out object val) || val == null) return fallback;
            if (val is long l) return l;
            if (val is int i) return i;
            if (long.TryParse(Convert.ToString(val), out long parsed)) return parsed;
            return fallback;
        }

        public static double GetDouble(Dictionary<string, object> dict, string key, double fallback = 0)
        {
            if (dict == null || !dict.TryGetValue(key, out object val) || val == null) return fallback;
            if (val is double d) return d;
            if (val is decimal dec) return (double)dec;
            if (val is int i) return i;
            if (val is long l) return l;
            if (double.TryParse(Convert.ToString(val), System.Globalization.NumberStyles.Any, System.Globalization.CultureInfo.InvariantCulture, out double parsed))
                return parsed;
            return fallback;
        }

        public static bool GetBool(Dictionary<string, object> dict, string key, bool fallback = false)
        {
            if (dict == null || !dict.TryGetValue(key, out object val) || val == null) return fallback;
            if (val is bool b) return b;
            if (bool.TryParse(Convert.ToString(val), out bool parsed)) return parsed;
            return fallback;
        }
    }
}
