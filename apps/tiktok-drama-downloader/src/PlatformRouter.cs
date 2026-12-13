using System;
using System.Text.RegularExpressions;

namespace TikTokDramaDownloader
{
    /// <summary>
    /// Auto-detects target platform from any pasted link, share text, or ID across 6 platforms:
    /// - Overseas Nodes: TikTok (US-only), YouTube (Overseas proxy)
    /// - Domestic Direct Network: Douyin (国内抖音), Xiaohongshu (国内小红书), Bilibili (B站), Hongguo (红果短剧)
    /// </summary>
    internal static class PlatformRouter
    {
        private static readonly Regex RxDouyinHost = new Regex(
            @"(?:https?://)?(?:[a-zA-Z0-9\-]+\.)*(?:douyin\.com|iesdouyin\.com)/",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxXiaohongshuHost = new Regex(
            @"(?:https?://)?(?:[a-zA-Z0-9\-]+\.)*(?:xiaohongshu\.com|xhslink\.com|xhslink\.cn)/",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        public static string DetectPlatform(string rawInput, string preferredPlatformHint = "auto")
        {
            string s = (rawInput ?? "").Trim();
            if (!string.IsNullOrEmpty(s))
            {
                if (YouTubeEngine.IsYouTubeInput(s))
                    return PlatformNames.YouTube;
                if (BilibiliEngine.IsBilibiliInput(s))
                    return PlatformNames.Bilibili;
                if (RxXiaohongshuHost.IsMatch(s) || (s.IndexOf("小红书", StringComparison.OrdinalIgnoreCase) >= 0 && s.IndexOf("http", StringComparison.OrdinalIgnoreCase) >= 0))
                    return PlatformNames.Xiaohongshu;
                if (RxDouyinHost.IsMatch(s) || (s.IndexOf("复制打开抖音", StringComparison.OrdinalIgnoreCase) >= 0 && s.IndexOf("http", StringComparison.OrdinalIgnoreCase) >= 0))
                    return PlatformNames.Douyin;
                if (HongguoEngine.IsHongguoInput(s))
                    return PlatformNames.Hongguo;
                if (s.IndexOf("tiktok.com", StringComparison.OrdinalIgnoreCase) >= 0)
                    return PlatformNames.TikTok;
            }

            string hint = (preferredPlatformHint ?? PlatformNames.Auto).Trim().ToLowerInvariant();
            if (hint == PlatformNames.YouTube ||
                hint == PlatformNames.Bilibili ||
                hint == PlatformNames.Hongguo ||
                hint == PlatformNames.Douyin ||
                hint == PlatformNames.Xiaohongshu ||
                hint == PlatformNames.TikTok)
            {
                return hint;
            }

            return PlatformNames.TikTok;
        }

        public static bool RequiresStrictUsProxy(string platform)
        {
            return string.Equals(platform, PlatformNames.TikTok, StringComparison.OrdinalIgnoreCase);
        }

        public static bool RequiresOverseasProxy(string platform)
        {
            return string.Equals(platform, PlatformNames.TikTok, StringComparison.OrdinalIgnoreCase) ||
                   string.Equals(platform, PlatformNames.YouTube, StringComparison.OrdinalIgnoreCase);
        }

        public static bool UsesDomesticDirect(string platform)
        {
            return string.Equals(platform, PlatformNames.Bilibili, StringComparison.OrdinalIgnoreCase) ||
                   string.Equals(platform, PlatformNames.Hongguo, StringComparison.OrdinalIgnoreCase) ||
                   string.Equals(platform, PlatformNames.Douyin, StringComparison.OrdinalIgnoreCase) ||
                   string.Equals(platform, PlatformNames.Xiaohongshu, StringComparison.OrdinalIgnoreCase);
        }
    }
}
