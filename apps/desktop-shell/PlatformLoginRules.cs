using System;
using System.Collections.Generic;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// 判断登录窗口里拿到的信息算不算登录成功。只有纯计算，测试在 scripts/platform-login-test。
    /// 凭证名称与 services/core-engine 的 video_login.go 保持一致。
    /// </summary>
    internal static class PlatformLoginRules
    {
        public const string Valid = "valid";
        public const string Expired = "expired";
        public const string Missing = "missing";

        // 与桌面下载器一致，只允许一个带端口、不带凭据和路径的 HTTP 或 SOCKS5 地址。
        // 重建参数，不把配置文件原文拼进 WebView2 命令行。
        public static bool TryProxyAddress(string address, out string proxy)
        {
            proxy = "";
            var raw = (address ?? "").Trim();
            if (raw.Length == 0) return true;
            if (!raw.Contains("://")) raw = "http://" + raw;
            Uri uri;
            if (raw.Length > 1024 || !Uri.TryCreate(raw, UriKind.Absolute, out uri) ||
                (uri.Scheme != "http" && uri.Scheme != "socks5") || uri.UserInfo.Length != 0 ||
                uri.AbsolutePath != "/" || uri.Query.Length != 0 || uri.Fragment.Length != 0 ||
                (uri.HostNameType != UriHostNameType.Dns && uri.HostNameType != UriHostNameType.IPv4 &&
                 uri.HostNameType != UriHostNameType.IPv6) || uri.Port <= 0) return false;
            string authority = raw.Substring(raw.IndexOf("://", StringComparison.Ordinal) + 3);
            if (authority.EndsWith("/", StringComparison.Ordinal)) authority = authority.Substring(0, authority.Length - 1);
            string canonical = uri.Host + ":" + uri.Port.ToString(System.Globalization.CultureInfo.InvariantCulture);
            if (!string.Equals(authority, canonical, StringComparison.OrdinalIgnoreCase)) return false;
            proxy = uri.Scheme + "://" + canonical;
            return true;
        }

        public static bool AllowLoginNavigation(string target)
        {
            if (string.Equals(target, "about:blank", StringComparison.OrdinalIgnoreCase)) return true;
            Uri uri;
            return Uri.TryCreate(target, UriKind.Absolute, out uri) && uri.Scheme == "https" &&
                uri.IsDefaultPort && uri.UserInfo.Length == 0;
        }

        public static string[] SessionCookies(string platform)
        {
            switch ((platform ?? "").ToLowerInvariant())
            {
                case "tiktok":
                case "douyin":
                case "hongguo": return new[] { "sessionid", "sessionid_ss" };
                case "bilibili": return new[] { "SESSDATA" };
                case "xiaohongshu": return new[] { "web_session" };
                default: return new string[0];
            }
        }

        /// <summary>重新登录前要清掉的旧凭证。抖音和 TikTok 同一次登录会写好几个。</summary>
        public static string[] RenewCookies(string platform)
        {
            string p = (platform ?? "").ToLowerInvariant();
            if (p != "tiktok" && p != "douyin") return SessionCookies(platform);
            return new[] { "sessionid", "sessionid_ss", "sid_tt", "sid_guard", "uid_tt", "uid_tt_ss", "sid_ucp_v1", "ssid_ucp_v1" };
        }

        /// <summary>红果不登录也能下载，窗口里有网页信息就可以带回。</summary>
        public static bool SessionRequired(string platform)
        {
            return !string.Equals(platform, "hongguo", StringComparison.OrdinalIgnoreCase);
        }

        /// <summary>
        /// 出现新凭证就能自动完成的平台。小红书给访客也发 web_session，
        /// 自动完成会在扫码前就关窗，所以要用户自己点。
        /// </summary>
        public static bool CanAutoFinish(string platform)
        {
            string p = (platform ?? "").ToLowerInvariant();
            return p == "tiktok" || p == "douyin" || p == "bilibili";
        }

        /// <summary>cookie 用回传给页面的字典：name / value / expires（秒，0 表示会话级）。</summary>
        public static string State(string platform, IEnumerable<Dictionary<string, object>> cookies, double nowSeconds)
        {
            string state = Missing;
            foreach (Dictionary<string, object> c in cookies)
            {
                if (!IsSession(platform, c)) continue;
                double expires = Convert.ToDouble(c["expires"]);
                if (expires <= 0 || expires > nowSeconds) return Valid;
                state = Expired;
            }
            return state;
        }

        /// <summary>当前凭证的内容，用来判断是不是新登录的；只在内存里比较。</summary>
        public static string Fingerprint(string platform, IEnumerable<Dictionary<string, object>> cookies)
        {
            var parts = new List<string>();
            foreach (Dictionary<string, object> c in cookies)
                if (IsSession(platform, c)) parts.Add(c["name"] + "=" + c["value"]);
            parts.Sort(StringComparer.Ordinal);
            return string.Join(";", parts.ToArray());
        }

        private static bool IsSession(string platform, Dictionary<string, object> c)
        {
            return Array.IndexOf(SessionCookies(platform), Convert.ToString(c["name"])) >= 0 &&
                !string.IsNullOrWhiteSpace(Convert.ToString(c["value"]));
        }
    }
}
