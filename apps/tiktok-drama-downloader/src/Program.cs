using System;
using System.IO;
using System.Text;
using System.Threading;
using System.Windows.Forms;

namespace TikTokDramaDownloader
{
    internal static class Program
    {
        [STAThread]
        private static int Main(string[] args)
        {
            AutoVerifyOptions autoVerify = null;
            if (args != null && args.Length > 0)
            {
                for (int i = 0; i < args.Length; i++)
                {
                    if (string.Equals(args[i], "--data-dir", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                    {
                        AppSettings.CustomUserDataRootOverride = args[i + 1];
                        i++;
                    }
                    else if (string.Equals(args[i], "--auto-download-verify", StringComparison.OrdinalIgnoreCase) && i + 3 < args.Length)
                    {
                        autoVerify = new AutoVerifyOptions
                        {
                            DramaUrl = args[i + 1],
                            OutputRootDir = args[i + 2],
                            ReportJsonPath = args[i + 3]
                        };
                        i += 3;
                    }
                    else if (string.Equals(args[i], "--browser-mode", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length && autoVerify != null)
                    {
                        autoVerify.BrowserMode = args[i + 1];
                        i++;
                    }
                    else if (string.Equals(args[i], "--window-size", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                    {
                        string[] parts = (args[i + 1] ?? "").ToLowerInvariant().Split('x');
                        if (parts.Length == 2 && int.TryParse(parts[0], out int ww) && int.TryParse(parts[1], out int wh))
                        {
                            MainForm.StartupWindowSizeOverride = new System.Drawing.Size(ww, wh);
                        }
                        i++;
                    }
                    else if (string.Equals(args[i], "--capture-ui", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                    {
                        MainForm.CaptureUiPngPath = args[i + 1];
                        i++;
                    }
                    else if (string.Equals(args[i], "--capture-parse", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                    {
                        MainForm.CaptureParseUrl = args[i + 1];
                        i++;
                    }
                    else if (string.Equals(args[i], "--capture-input", StringComparison.OrdinalIgnoreCase) && i + 1 < args.Length)
                    {
                        MainForm.CaptureInputOnly = args[i + 1];
                        i++;
                    }
                }
                for (int i = 0; i < args.Length; i++)
                {
                    if (string.Equals(args[i], "--self-test", StringComparison.OrdinalIgnoreCase))
                    {
                        string probeFixture = (i + 1 < args.Length && !args[i + 1].StartsWith("--", StringComparison.Ordinal)) ? args[i + 1] : null;
                        return RunSelfTest(probeFixture);
                    }
                }
            }

            NativeWin32.EnablePerMonitorDpi();
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);

            Application.ThreadException += (s, e) =>
            {
                LogCrash("UIThreadException", e.Exception);
            };
            AppDomain.CurrentDomain.UnhandledException += (s, e) =>
            {
                LogCrash("UnhandledException", e.ExceptionObject as Exception);
            };

            if (Array.IndexOf(args, "--toolbox-worker") >= 0)
            {
                using (var worker = new MainForm()) worker.RunToolboxWorker();
                return 0;
            }

            string mutexName = string.IsNullOrWhiteSpace(AppSettings.CustomUserDataRootOverride)
                ? @"Local\TikTokDramaDownloader_SingleInstance_v1"
                : (@"Local\TikTokDramaDownloader_Isolated_" + Math.Abs(AppSettings.CustomUserDataRootOverride.GetHashCode()));

            bool createdNew;
            using (var mutex = new Mutex(true, mutexName, out createdNew))
            {
                Application.Run(new MainForm(autoVerify));
            }
            if (autoVerify != null && !string.IsNullOrWhiteSpace(autoVerify.ReportJsonPath) && File.Exists(autoVerify.ReportJsonPath))
            {
                try
                {
                    var rep = JsonUtil.ParseObject(File.ReadAllText(autoVerify.ReportJsonPath, Encoding.UTF8));
                    return JsonUtil.GetBool(rep, "allPassed", false) ? 0 : 3;
                }
                catch { return 3; }
            }
            return 0;
        }

        private static int RunSelfTest(string optionalCatalogJsonPath)
        {
            try
            {
                // 1. Verify CLR runtime is .NET Framework 4.x (v4.0.30319)
                string clr = typeof(object).Assembly.ImageRuntimeVersion;
                if (!clr.StartsWith("v4.0", StringComparison.OrdinalIgnoreCase))
                    throw new InvalidOperationException("Unexpected CLR runtime: " + clr);

                // 2. Verify link parser (both full link and share text extraction)
                ParsedDramaLink p1 = TikTokEngine.ParseDramaLink("Check out this drama! https://www.tiktok.com/shortdrama/episode/7693688345075635221/3?is_from_webapp=1");
                if (p1.DramaId != "7693688345075635221" || p1.StartEpisode != 3)
                    throw new InvalidOperationException("Link parser mismatch");

                // 3. Verify CDN whitelist guard & splash exclusion
                if (!TikTokEngine.IsAllowedMediaUrl("https://v16-webapp-prime.tiktok.com/video/tos/alisg/test/?a=1988"))
                    throw new InvalidOperationException("CDN allowlist rejected valid tiktok domain");
                if (TikTokEngine.IsAllowedMediaUrl("https://sf16-website-login.neutral.ttwstatic.com/obj/tiktok_web_login_static/tiktok/webapp/main/webapp-desktop/playback1.mp4"))
                    throw new InvalidOperationException("CDN allowlist failed to reject login splash playback1.mp4");
                if (TikTokEngine.IsAllowedMediaUrl("https://lf16-tiktok-web.tiktokcdn-us.com/obj/tiktok-web-tx/tiktok/webapp/main/webapp-desktop/playback1.mp4"))
                    throw new InvalidOperationException("CDN allowlist failed to reject US login splash on tiktokcdn-us.com");
                if (TikTokEngine.IsAllowedMediaUrl("http://evil.example.com/test.mp4"))
                    throw new InvalidOperationException("CDN allowlist accepted untrusted domain");

                // Verify authenticated US proxy parser
                if (!LocalUsProxyRelay.TryParseAuthenticatedProxy("23.94.10.22:8800:ususer:uspass123", out string pHost, out int pPort, out string pUser, out string pPass) ||
                    pHost != "23.94.10.22" || pPort != 8800 || pUser != "ususer" || pPass != "uspass123")
                    throw new InvalidOperationException("LocalUsProxyRelay failed to parse host:port:user:pass format");

                // 4. Verify Smart Proxy Detector & BrowserDirectStreamServer binary loopback throughput
                DetectedProxyInfo pInfo = ProxyDetector.DetectEffectiveProxy("");
                using (var pipeServer = new BrowserDirectStreamServer())
                {
                    string tmpPipeFile = Path.Combine(Path.GetTempPath(), "ttdl_pipe_test_" + Guid.NewGuid().ToString("N") + ".bin");
                    try
                    {
                        string tok = pipeServer.RegisterPipeTarget(tmpPipeFile, null);
                        byte[] payload = new byte[1024 * 512]; // 512 KB test block
                        for (int k = 0; k < payload.Length; k++) payload[k] = (byte)(k & 0xFF);
                        var req = (System.Net.HttpWebRequest)System.Net.WebRequest.Create(pipeServer.BuildPipeEndpoint(tok) + "?total=" + payload.Length);
                        req.Method = "POST";
                        req.Proxy = null;
                        req.ContentType = "application/octet-stream";
                        req.ContentLength = payload.Length;
                        using (Stream rs = req.GetRequestStream()) { rs.Write(payload, 0, payload.Length); }
                        using (var resp = (System.Net.HttpWebResponse)req.GetResponse())
                        {
                            if ((int)resp.StatusCode != 200) throw new InvalidOperationException("Pipe POST status " + (int)resp.StatusCode);
                        }
                        long written = pipeServer.CompleteAndClosePipe(tok);
                        if (written != payload.Length) throw new InvalidOperationException("Pipe byte mismatch: " + written);
                    }
                    finally
                    {
                        try { if (File.Exists(tmpPipeFile)) File.Delete(tmpPipeFile); } catch { }
                    }
                }

                // 4. Verify FFmpeg resolution
                string ffmpeg = FfmpegProcessor.ResolveFfmpegPath();
                if (!File.Exists(ffmpeg))
                    throw new FileNotFoundException("FFmpeg missing: " + ffmpeg);

                // 5. Verify UI assets & modern browser toolbar exist
                string baseDir = AppDomain.CurrentDomain.BaseDirectory;
                string uiHtml = Path.Combine(baseDir, "ui", "index.html");
                string barHtml = Path.Combine(baseDir, "ui", "browser-bar.html");
                if (!File.Exists(uiHtml))
                    throw new FileNotFoundException("UI index.html missing: " + uiHtml);
                if (!File.Exists(barHtml))
                    throw new FileNotFoundException("UI browser-bar.html missing: " + barHtml);

                // 5b. Verify Built-in Mihomo engine & Mainstream Proxy Clients Toolbox
                string mihomoExe = ProxyToolboxManager.ResolveBundledMihomoExe();
                if (string.IsNullOrEmpty(mihomoExe) || !File.Exists(mihomoExe))
                    throw new FileNotFoundException("Bundled Mihomo engine missing");
                var proxyClients = ProxyToolboxManager.GetMainstreamProxyClients();
                if (proxyClients.Count != 4 || proxyClients.Exists(c => c.IsBundledOffline) || !proxyClients.Exists(c => c.Id == "flclash") || !proxyClients.Exists(c => c.Id == "karing"))
                    throw new InvalidOperationException("Invalid optional client catalog");

                // 5c. Verify Multi-Platform Engines (yt-dlp + QuickJS + 6-platform auto-detector)
                string ytdlpExe = YtDlpRunner.ResolveYtDlpPath();
                if (string.IsNullOrEmpty(ytdlpExe) || !File.Exists(ytdlpExe))
                    throw new FileNotFoundException("Bundled yt-dlp.exe missing");
                string qjsExe = YtDlpRunner.TryResolveQuickJsPath();
                if (string.IsNullOrEmpty(qjsExe) || !File.Exists(qjsExe))
                    throw new FileNotFoundException("Bundled QuickJS qjs.exe missing");
                if (PlatformRouter.DetectPlatform("https://youtu.be/aqz-KE-bpKQ") != PlatformNames.YouTube)
                    throw new InvalidOperationException("YouTube router detection failed");
                if (PlatformRouter.DetectPlatform("7.43 复制打开抖音，看看作品 https://v.douyin.com/iYabcd/") != PlatformNames.Douyin ||
                    PlatformRouter.DetectPlatform("https://www.douyin.com/video/7697555814940282139") != PlatformNames.Douyin)
                    throw new InvalidOperationException("Douyin router detection failed");
                if (PlatformRouter.DetectPlatform("枯白发布了一篇小红书笔记 http://xhslink.com/o/AQdmW7rqPPN") != PlatformNames.Xiaohongshu ||
                    PlatformRouter.DetectPlatform("https://www.xiaohongshu.com/explore/69a123456789012345678901?xsec_token=abc") != PlatformNames.Xiaohongshu)
                    throw new InvalidOperationException("Xiaohongshu router detection failed");
                if (PlatformRouter.DetectPlatform("【B站分享】 https://b23.tv/abc123") != PlatformNames.Bilibili ||
                    PlatformRouter.DetectPlatform("BV1QWkXzdEAe") != PlatformNames.Bilibili)
                    throw new InvalidOperationException("Bilibili router detection failed");
                if (PlatformRouter.DetectPlatform("看短剧《荒岛》 https://novelquickapp.com/s/CjmIWyUZWHw/") != PlatformNames.Hongguo ||
                    PlatformRouter.DetectPlatform("https://hongguoduanju.com/player/7693116491788454974") != PlatformNames.Hongguo)
                    throw new InvalidOperationException("Hongguo router detection failed");
                var chapterIds = new System.Collections.Generic.List<string> { "first", "second", "third" };
                if (HongguoEngine.ResolveShareEpisode(chapterIds, "second", 2) != 2 ||
                    HongguoEngine.ResolveShareEpisode(chapterIds, "first", 2) != 0 ||
                    HongguoEngine.ResolveShareEpisode(chapterIds, "unknown", 1) != 0 ||
                    HongguoEngine.ResolveShareEpisode(chapterIds, "", 0) != 0)
                    throw new InvalidOperationException("Hongguo shared episode identity check failed");
                if (PlatformRouter.DetectPlatform("https://www.tiktok.com/shortdrama/episode/7693688345075635221/1") != PlatformNames.TikTok)
                    throw new InvalidOperationException("TikTok router detection failed");
                if (XiaohongshuEngine.SanitizeJsUndefinedToNull("{\"a\":undefined,\"b\":\"undefined\"}") != "{\"a\":null,\"b\":\"undefined\"}")
                    throw new InvalidOperationException("Xiaohongshu JS undefined sanitizer mismatch");

                // 6. Optional real catalog JSON fixture verification
                if (!string.IsNullOrWhiteSpace(optionalCatalogJsonPath) && File.Exists(optionalCatalogJsonPath))
                {
                    string json = File.ReadAllText(optionalCatalogJsonPath, Encoding.UTF8);
                    var cat = new DramaCatalog { DramaId = "7693688345075635221", StartEpisode = 1 };
                    TikTokEngine.ParseCatalogJsonPage(cat, json, out long nextCursor);
                    if (cat.Episodes.Count == 0 || string.IsNullOrWhiteSpace(cat.Title))
                        throw new InvalidOperationException("Catalog fixture parse failed");
                }

                string reportPath = Path.Combine(AppSettings.GetUserDataRoot(), "self-test-ok.txt");
                File.WriteAllText(reportPath, "PASS|" + clr + "|" + ffmpeg, Encoding.UTF8);
                return 0;
            }
            catch (Exception ex)
            {
                try
                {
                    string errPath = Path.Combine(AppSettings.GetUserDataRoot(), "self-test-error.txt");
                    File.WriteAllText(errPath, ex.ToString(), Encoding.UTF8);
                }
                catch { }
                Console.Error.WriteLine("SELF_TEST_FAILED: " + ex);
                return 2;
            }
        }

        private static void LogCrash(string tag, Exception ex)
        {
            if (ex == null) return;
            try
            {
                string logDir = Path.Combine(AppSettings.GetUserDataRoot(), "logs");
                Directory.CreateDirectory(logDir);
                string file = Path.Combine(logDir, "crash-" + DateTime.Now.ToString("yyyyMMdd") + ".log");
                File.AppendAllText(file, "[" + DateTime.Now.ToString("O") + "] " + tag + ": " + ex + Environment.NewLine, Encoding.UTF8);
            }
            catch { }
        }
    }
}
