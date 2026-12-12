using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Net;
using System.Net.Http;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    internal sealed class PlatformDecisionResult
    {
        public string Platform = "";
        public string NetworkMode = "";      // "us_proxy" | "overseas_proxy" | "domestic_direct"
        public bool NetworkReady;
        public string NetworkHeadline = "";
        public string NetworkDetail = "";
        public string ExitCountry = "";
        public string ExitIp = "";
        public int LatencyMs;
        public bool RequiresLogin;
        public bool LoginReady;
        public string LoginBadge = "";
        public string LoginPrompt = "";
        public UsRegionStatus UsStatus;

        public Dictionary<string, object> ToDictionary()
        {
            return new Dictionary<string, object>
            {
                ["platform"] = Platform,
                ["networkMode"] = NetworkMode,
                ["networkReady"] = NetworkReady,
                ["networkHeadline"] = NetworkHeadline,
                ["networkDetail"] = NetworkDetail,
                ["exitCountry"] = ExitCountry,
                ["exitIp"] = ExitIp,
                ["latencyMs"] = LatencyMs,
                ["requiresLogin"] = RequiresLogin,
                ["loginReady"] = LoginReady,
                ["loginBadge"] = LoginBadge,
                ["loginPrompt"] = LoginPrompt
            };
        }
    }

    /// <summary>
    /// Decides and verifies the required network routing + upfront login status whenever the user chooses any of the 6 platforms:
    /// - TikTok:      Strict US (loc == US) overseas node + upfront login requirement prompt.
    /// - YouTube:     Overseas proxy node (loc != CN, YouTube reachable) + upfront login-free prompt.
    /// - Douyin:      Domestic China direct network (UseProxy = false, --no-proxy-server) + upfront login-free / viewable-video prompt.
    /// - Xiaohongshu: Domestic China direct network (UseProxy = false, --no-proxy-server) + upfront login-free share-link / viewable-video prompt.
    /// - Bilibili:    Domestic China direct network (UseProxy = false) + upfront login-free 1080P prompt.
    /// - Hongguo:     Domestic China direct network (UseProxy = false) + upfront login-free public episodes prompt.
    /// </summary>
    internal static class PlatformNetworkManager
    {
        public static async Task<PlatformDecisionResult> DecideAndVerifyAsync(
            string platform,
            AppSettings settings,
            LocalUsProxyRelay proxyRelay,
            bool isTikTokEmbeddedLoggedIn,
            CancellationToken ct)
        {
            string plat = (platform ?? PlatformNames.TikTok).Trim().ToLowerInvariant();

            // 1. Domestic Direct Platforms: Douyin (国内抖音), Xiaohongshu (国内小红书), Bilibili (B站), Hongguo (红果短剧)
            if (PlatformRouter.UsesDomesticDirect(plat))
            {
                if (settings.RestoreNodeOnExit && UsTikTokNodeManager.HasPendingRestore)
                {
                    try { UsTikTokNodeManager.RestoreOriginalNodesOnExit(); } catch { }
                }

                string probeUrl;
                string platName;
                string loginBadge;
                string loginPrompt;

                switch (plat)
                {
                    case PlatformNames.Douyin:
                        probeUrl = "https://www.iesdouyin.com/web/api/v2/hotsearch/billboard/word/";
                        platName = "国内抖音";
                        loginBadge = "🔓 免登录 4K 无水印";
                        loginPrompt = "【免登录提前提示】国内抖音视频默认无需登录即可直接下载 4K/1080P 无水印原片！若需下载登录可见或合集内视频，也可点击右上角「展开国内浏览器」浏览播放后一键提取下载。";
                        break;
                    case PlatformNames.Xiaohongshu:
                        probeUrl = "https://www.xiaohongshu.com/favicon.ico";
                        platName = "国内小红书";
                        loginBadge = "🔓 分享口令免登录";
                        loginPrompt = "【免登录提前提示】粘贴小红书「分享 -> 复制链接」生成的口令 (xhslink.com/... 或带 xsec_token 链接) 全程无需登录直接下载无水印原画！也可在右侧「国内直连浏览器」浏览任意可看视频一键提取。";
                        break;
                    case PlatformNames.Bilibili:
                        probeUrl = "https://api.bilibili.com/x/frontend/finger/spi";
                        platName = "B站 (哔哩哔哩)";
                        loginBadge = "🔓 无需登录 (真 1080P)";
                        loginPrompt = "【免登录提前提示】下载 B站普通视频、多P分集与 UP 主合集全程无需登录账号，直接支持真 1080P 高清合成（仅大会员付费专享番剧受平台限制）。";
                        break;
                    default:
                        probeUrl = "https://hongguoduanju.com/";
                        platName = "红果短剧";
                        loginBadge = "🔓 无需登录 (公开源)";
                        loginPrompt = "【免登录提前提示】无需登录红果账号！直接粘贴红果 App 分享文案或官网链接即可免登录提取官方开放的公开剧集流（App 专享加密集会自动标注）。";
                        break;
                }

                var (ok, ms) = await ProbeDomesticDirectLatencyAsync(probeUrl, ct).ConfigureAwait(false);
                return new PlatformDecisionResult
                {
                    Platform = plat,
                    NetworkMode = "domestic_direct",
                    NetworkReady = ok,
                    LatencyMs = ms,
                    ExitCountry = "CN",
                    NetworkHeadline = ok
                        ? string.Format("🇨🇳 国内网络直连 · {0}ms", ms)
                        : "⚠ 国内网络连接异常",
                    NetworkDetail = ok
                        ? string.Format("已自动锁定【国内网络直连下载】（已绕开全部海外梯子代理 · {0}国内节点延迟 {1}ms），满速访问国内 CDN。", platName, ms)
                        : string.Format("检测 {0} 国内直连超时，请检查本机网络连接是否正常。", platName),
                    RequiresLogin = false,
                    LoginReady = true,
                    LoginBadge = loginBadge,
                    LoginPrompt = loginPrompt
                };
            }

            // 2. YouTube: Must use Overseas Proxy Node + Login-Free
            if (plat == PlatformNames.YouTube)
            {
                proxyRelay.RefreshUpstream(settings.ProxyUrl, forceDetect: true);
                var sw = Stopwatch.StartNew();
                UsRegionStatus ov = await UsTikTokNodeManager.EnsureOverseasYouTubeNodeAsync(
                    proxyRelay.LocalProxyUrl,
                    settings.ProxyUrl,
                    ct).ConfigureAwait(false);
                sw.Stop();

                bool ready = string.IsNullOrEmpty(ov.ErrorMessage) &&
                             !string.IsNullOrEmpty(ov.CountryCode) &&
                             !string.Equals(ov.CountryCode, "CN", StringComparison.OrdinalIgnoreCase);

                int ms = Math.Max(18, (int)sw.ElapsedMilliseconds / 2);
                return new PlatformDecisionResult
                {
                    Platform = PlatformNames.YouTube,
                    NetworkMode = "overseas_proxy",
                    NetworkReady = ready,
                    ExitCountry = ov.CountryCode,
                    ExitIp = ov.ExitIp,
                    LatencyMs = ms,
                    NetworkHeadline = ready
                        ? string.Format("🌐 海外节点已连通 · {0}", ov.CountryCode)
                        : "⛔ 未检测到海外节点",
                    NetworkDetail = ready
                        ? string.Format("已自动切换【海外代理节点下载】（当前出口地区: {0} · IP: {1}），YouTube 4K/1080P 高速通道已就绪。", ov.CountryCode, string.IsNullOrEmpty(ov.ExitIp) ? "-" : ov.ExitIp)
                        : ov.ErrorMessage,
                    RequiresLogin = false,
                    LoginReady = true,
                    LoginBadge = "🔓 无需登录 (4K/1080P)",
                    LoginPrompt = "【免登录提前提示】YouTube 公开视频、Shorts 短视频及播放列表全程无需登录 Google 账号即可直接下载 4K / 1080P 高清 MP4（仅极少数 18+ 年龄限制视频需登录）。"
                };
            }

            // 3. TikTok Short Drama: Strict US Proxy Node + Upfront Login Requirement Prompt
            proxyRelay.RefreshUpstream(settings.ProxyUrl, forceDetect: true);
            UsRegionStatus us = await UsTikTokNodeManager.EnsureUsTikTokNodeAsync(
                proxyRelay.LocalProxyUrl,
                settings.ProxyUrl,
                settings.PreferredUsNode,
                ct).ConfigureAwait(false);

            bool useEmbedded = string.Equals(settings.BrowserMode, "embedded", StringComparison.OrdinalIgnoreCase);
            bool loginReady = useEmbedded ? isTikTokEmbeddedLoggedIn : true;
            string ttLoginPrompt;
            if (useEmbedded)
            {
                ttLoginPrompt = isTikTokEmbeddedLoggedIn
                    ? "【登录状态已就绪】TikTok 短剧下载正片需登录账号——已检测到软件内置美区浏览器处于【已登录】状态，可直接 4 集并发下载全集！"
                    : "【需登录提前提示】TikTok 解析目录免登录，但批量下载全集正片【需要登录美区 TikTok 账号】！当前内置浏览器尚未登录，请先点击右侧「打开美区登录」登录一次，或切换为外部已登录浏览器。";
            }
            else
            {
                ttLoginPrompt = "【需登录提前提示】TikTok 下载全集正片需登录账号——当前为「外部浏览器直下」模式，将复用您 Chrome / Edge 中已登录的 TikTok 账号（需加载自带连接扩展）。";
            }

            return new PlatformDecisionResult
            {
                Platform = PlatformNames.TikTok,
                NetworkMode = "us_proxy",
                NetworkReady = us.IsUs,
                ExitCountry = us.CountryCode,
                ExitIp = us.ExitIp,
                UsStatus = us,
                NetworkHeadline = us.SummaryLabel,
                NetworkDetail = us.IsUs
                    ? string.Format("已强制锁定【美国 US 专线节点】：{0}（出口 IP: {1}），彻底解决登录界面打不开与短剧锁区问题。",
                        UsTikTokNodeManager.CleanNodeDisplayName(us.ActiveUsNodeName),
                        string.IsNullOrEmpty(us.ExitIp) ? "US" : us.ExitIp)
                    : us.ErrorMessage,
                RequiresLogin = true,
                LoginReady = loginReady,
                LoginBadge = isTikTokEmbeddedLoggedIn ? "🟢 美区已登录" : "🔑 需登录美区账号",
                LoginPrompt = ttLoginPrompt
            };
        }

        private static async Task<(bool Ok, int LatencyMs)> ProbeDomesticDirectLatencyAsync(string url, CancellationToken ct)
        {
            ServicePointManager.SecurityProtocol |= SecurityProtocolType.Tls12;
            var handler = new HttpClientHandler
            {
                UseProxy = false,
                Proxy = null,
                AllowAutoRedirect = true,
                AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate
            };
            using (var client = new HttpClient(handler) { Timeout = TimeSpan.FromSeconds(8) })
            {
                client.DefaultRequestHeaders.TryAddWithoutValidation("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36");
                var sw = Stopwatch.StartNew();
                try
                {
                    using (var req = new HttpRequestMessage(HttpMethod.Get, url))
                    using (var resp = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct).ConfigureAwait(false))
                    {
                        sw.Stop();
                        int code = (int)resp.StatusCode;
                        return (code >= 200 && code < 500, Math.Max(5, (int)sw.ElapsedMilliseconds));
                    }
                }
                catch
                {
                    sw.Stop();
                    return (false, (int)sw.ElapsedMilliseconds);
                }
            }
        }
    }
}
