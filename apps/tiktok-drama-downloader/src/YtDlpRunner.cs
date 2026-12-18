using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace TikTokDramaDownloader
{
    internal sealed class YtDlpProgressInfo
    {
        public string Stage = "";
        public double Percent;
        public long BytesReceived;
        public long? TotalBytes;
        public double SpeedBytesPerSec;
        public string EtaText = "";
        public string TrackLabel = "";
        public string ResolutionLabel = "";
    }

    internal static class YtDlpRunner
    {
        // Matches: [download]  45.2% of   82.10MiB at   12.40MiB/s ETA 00:03
        // or:      [download]  45.2% of ~  82.10MiB at   12.40MiB/s
        private static readonly Regex RxProgress = new Regex(
            @"\[download\]\s+(?<pct>\d+(?:\.\d+)?)%\s+of\s+~?\s*(?<size>\d+(?:\.\d+)?)(?<sunit>[KMGTP]i?B)(?:\s+at\s+(?<spd>\d+(?:\.\d+)?)(?<spunit>[KMGTP]i?B)/s)?(?:\s+ETA\s+(?<eta>[0-9:]+))?",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxFormatLine = new Regex(
            @"Downloading\s+\d+\s+format\(s\):\s*(?<fmt>\S+)",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxDestLine = new Regex(
            @"\[download\]\s+Destination:\s+(?<dest>.+)$",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        private static readonly Regex RxMerger = new Regex(
            @"\[Merger\]|Merging formats into",
            RegexOptions.Compiled | RegexOptions.IgnoreCase);

        public static string ResolveYtDlpPath()
        {
            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "runtime", "yt-dlp", "yt-dlp.exe"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "yt-dlp", "yt-dlp.exe")),
                Path.Combine(baseDir, "yt-dlp.exe"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "vendor", "yt-dlp", "yt-dlp.exe")),
                @"D:\花花工具箱重构\vendor\yt-dlp\yt-dlp.exe"
            };
            foreach (string c in candidates)
            {
                try
                {
                    if (!string.IsNullOrWhiteSpace(c) && File.Exists(c))
                        return c;
                }
                catch { }
            }

            string pathEnv = Environment.GetEnvironmentVariable("PATH") ?? "";
            foreach (string seg in pathEnv.Split(Path.PathSeparator))
            {
                try
                {
                    if (string.IsNullOrWhiteSpace(seg)) continue;
                    string p = Path.Combine(seg.Trim(), "yt-dlp.exe");
                    if (File.Exists(p)) return p;
                }
                catch { }
            }
            throw new FileNotFoundException("未找到内置 yt-dlp.exe 多平台解析核心，请重新运行安装包修复程序目录。");
        }

        public static string TryResolveQuickJsPath()
        {
            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "runtime", "yt-dlp", "qjs.exe"),
                Path.Combine(baseDir, "qjs.exe"),
                Path.GetFullPath(Path.Combine(baseDir, "..", "..", "..", "..", "..", "vendor", "yt-dlp", "qjs.exe")),
                @"D:\花花工具箱重构\vendor\yt-dlp\qjs.exe"
            };
            foreach (string c in candidates)
            {
                try
                {
                    if (!string.IsNullOrWhiteSpace(c) && File.Exists(c))
                        return c;
                }
                catch { }
            }
            return "";
        }

        private static void AppendCommonArgs(List<string> args, string proxyUrl, bool bypassProxy)
        {
            args.Add("--no-config");
            args.Add("--no-warnings");
            args.Add("--encoding");
            args.Add("utf-8");
            args.Add("--socket-timeout");
            args.Add("20");

            try
            {
                string ffmpeg = FfmpegProcessor.ResolveFfmpegPath();
                if (!string.IsNullOrWhiteSpace(ffmpeg) && File.Exists(ffmpeg))
                {
                    args.Add("--ffmpeg-location");
                    args.Add(ffmpeg);
                }
            }
            catch { }

            string qjs = TryResolveQuickJsPath();
            if (!string.IsNullOrWhiteSpace(qjs))
            {
                args.Add("--js-runtimes");
                args.Add("quickjs:" + qjs);
            }

            if (bypassProxy)
            {
                // Explicitly pass empty proxy value via --proxy= so yt-dlp bypasses Windows System Proxy
                args.Add("--proxy=");
                args.Add("--legacy-server-connect");
            }
            else if (!string.IsNullOrWhiteSpace(proxyUrl))
            {
                args.Add("--proxy");
                args.Add(proxyUrl.Trim());
            }
        }

        public static async Task<string> DumpJsonAsync(
            string url,
            string proxyUrl,
            bool bypassProxy,
            bool flatPlaylist,
            int maxPlaylistItems,
            string cookiesFilePath,
            int timeoutMs,
            CancellationToken ct)
        {
            string exe = ResolveYtDlpPath();
            var args = new List<string>();
            AppendCommonArgs(args, proxyUrl, bypassProxy);

            if (flatPlaylist)
            {
                args.Add("--flat-playlist");
                args.Add("--yes-playlist");
                if (maxPlaylistItems > 0)
                {
                    args.Add("--playlist-end");
                    args.Add(maxPlaylistItems.ToString(CultureInfo.InvariantCulture));
                }
            }
            else
            {
                args.Add("--no-playlist");
            }

            if (!string.IsNullOrWhiteSpace(cookiesFilePath) && File.Exists(cookiesFilePath))
            {
                args.Add("--cookies");
                args.Add(cookiesFilePath);
            }

            args.Add("--dump-single-json");
            args.Add(url);

            var res = await RunProcessCaptureAsync(exe, args, null, timeoutMs, ct).ConfigureAwait(false);
            if (res.ExitCode != 0 || string.IsNullOrWhiteSpace(res.StdOut))
            {
                throw new InvalidOperationException(TranslateYtDlpError(res.StdErr, bypassProxy));
            }
            return res.StdOut.Trim();
        }

        public static async Task DownloadVideoToMp4Async(
            string url,
            string outputMp4Path,
            string formatSelector,
            string proxyUrl,
            bool bypassProxy,
            string referer,
            string cookiesFilePath,
            Func<CancellationToken, Task> waitPause,
            Action<YtDlpProgressInfo> onProgress,
            CancellationToken ct)
        {
            string exe = ResolveYtDlpPath();
            string dir = Path.GetDirectoryName(outputMp4Path);
            if (!string.IsNullOrWhiteSpace(dir)) Directory.CreateDirectory(dir);

            string runId = Guid.NewGuid().ToString("N").Substring(0, 8);
            string tempWorkDir = Path.Combine(dir ?? Path.GetTempPath(), ".ytdlp_" + runId);
            Directory.CreateDirectory(tempWorkDir);
            string tempTemplate = Path.Combine(tempWorkDir, "out.%(ext)s");

            try
            {
                if (waitPause != null) await waitPause(ct).ConfigureAwait(false);

                var args = new List<string>();
                AppendCommonArgs(args, proxyUrl, bypassProxy);
                args.Add("--no-playlist");
                args.Add("--newline");
                args.Add("--progress");
                args.Add("--no-part");
                args.Add("--concurrent-fragments");
                args.Add("4");
                args.Add("--retries");
                args.Add("3");
                args.Add("--fragment-retries");
                args.Add("3");

                if (!string.IsNullOrWhiteSpace(referer))
                {
                    args.Add("--referer");
                    args.Add(referer);
                }

                if (!string.IsNullOrWhiteSpace(cookiesFilePath) && File.Exists(cookiesFilePath))
                {
                    args.Add("--cookies");
                    args.Add(cookiesFilePath);
                }

                args.Add("-f");
                args.Add(string.IsNullOrWhiteSpace(formatSelector) ? "bv*+ba/b" : formatSelector);
                args.Add("--merge-output-format");
                args.Add("mp4");
                args.Add("-o");
                args.Add(tempTemplate);
                args.Add(url);

                // Do NOT remove "--no-warnings" earlier without allowing [info] format lines: add "-v" is too noisy, yt-dlp prints [info] and [download] Destination by default on stdout!
                onProgress?.Invoke(new YtDlpProgressInfo { Stage = "正在请求高清音视频流…", Percent = 2, TrackLabel = "请求媒体源" });

                object progLock = new object();
                int totalTracks = formatSelector != null && formatSelector.Contains("+") ? 2 : 1;
                int currentTrackIdx = 0;
                long completedTracksBytes = 0;
                long lastTrackMaxTotal = 0;
                double monotonicPct = 2.0;
                long lastEmitTick = 0;
                string currentTrackLabel = totalTracks == 2 ? "视频画面轨 (1/2)" : "高清音视频流";

                var res = await RunProcessCaptureAsync(
                    exe,
                    args,
                    line =>
                    {
                        if (string.IsNullOrWhiteSpace(line)) return;
                        lock (progLock)
                        {
                            Match mf = RxFormatLine.Match(line);
                            if (mf.Success)
                            {
                                string fmtStr = mf.Groups["fmt"].Value;
                                totalTracks = fmtStr.Contains("+") ? 2 : 1;
                                currentTrackLabel = totalTracks == 2 ? "视频画面轨 (1/2)" : "音画一体流 (1/1)";
                                return;
                            }

                            Match md = RxDestLine.Match(line);
                            if (md.Success)
                            {
                                if (currentTrackIdx >= 1 && lastTrackMaxTotal > 0)
                                {
                                    completedTracksBytes += lastTrackMaxTotal;
                                    lastTrackMaxTotal = 0;
                                }
                                currentTrackIdx++;
                                string dest = md.Groups["dest"].Value.Trim().ToLowerInvariant();
                                bool looksAudio = dest.EndsWith(".m4a") || dest.EndsWith(".aac") || dest.EndsWith(".opus") || dest.EndsWith(".mp3") || (currentTrackIdx >= 2 && totalTracks >= 2);
                                if (totalTracks >= 2)
                                {
                                    currentTrackLabel = looksAudio
                                        ? string.Format("独立音频轨 ({0}/{1})", Math.Min(currentTrackIdx, totalTracks), totalTracks)
                                        : string.Format("视频画面轨 ({0}/{1})", Math.Min(currentTrackIdx, totalTracks), totalTracks);
                                }
                                else
                                {
                                    currentTrackLabel = "高清音视频流";
                                }
                                return;
                            }

                            if (RxMerger.IsMatch(line))
                            {
                                monotonicPct = Math.Max(monotonicPct, 97.0);
                                onProgress?.Invoke(new YtDlpProgressInfo
                                {
                                    Stage = "FFmpeg 无损合成音画…",
                                    TrackLabel = "音画无损封装",
                                    Percent = monotonicPct,
                                    BytesReceived = completedTracksBytes + lastTrackMaxTotal,
                                    TotalBytes = (completedTracksBytes + lastTrackMaxTotal) > 0 ? (long?)(completedTracksBytes + lastTrackMaxTotal) : null
                                });
                                return;
                            }

                            Match m = RxProgress.Match(line);
                            if (m.Success)
                            {
                                double rawTrackPct = 0;
                                double.TryParse(m.Groups["pct"].Value, NumberStyles.Any, CultureInfo.InvariantCulture, out rawTrackPct);
                                rawTrackPct = Math.Max(0.0, Math.Min(100.0, rawTrackPct));

                                long trackTotal = ParseUnitSize(m.Groups["size"].Value, m.Groups["sunit"].Value);
                                if (trackTotal > lastTrackMaxTotal) lastTrackMaxTotal = trackTotal;
                                long trackRec = lastTrackMaxTotal > 0 ? (long)Math.Round(lastTrackMaxTotal * (rawTrackPct / 100.0)) : 0;

                                double spd = 0;
                                if (m.Groups["spd"].Success)
                                    spd = ParseUnitSize(m.Groups["spd"].Value, m.Groups["spunit"].Value);
                                string eta = m.Groups["eta"].Success ? m.Groups["eta"].Value.Trim() : "";

                                // Map multi-track DASH download (Video 2%..82%, Audio 82%..96%) so overall progress NEVER jumps backward!
                                double mappedPct;
                                if (totalTracks >= 2)
                                {
                                    if (currentTrackIdx <= 1)
                                        mappedPct = 2.0 + (rawTrackPct * 0.80); // 2% -> 82%
                                    else
                                        mappedPct = 82.0 + (rawTrackPct * 0.14); // 82% -> 96%
                                }
                                else
                                {
                                    mappedPct = 2.0 + (rawTrackPct * 0.94); // 2% -> 96%
                                }

                                if (mappedPct > monotonicPct) monotonicPct = mappedPct;

                                long nowTick = Environment.TickCount;
                                if (rawTrackPct < 99.9 && (nowTick - lastEmitTick) < 110)
                                    return;
                                lastEmitTick = nowTick;

                                long cumulativeRec = completedTracksBytes + trackRec;
                                // For Track 1 of 2, estimate combined total (~1.14x video size) until Track 2 exact size arrives so denominator never shrinks!
                                long? dispTotal = null;
                                if (lastTrackMaxTotal > 0)
                                {
                                    if (totalTracks >= 2 && currentTrackIdx <= 1)
                                        dispTotal = (long)Math.Round(lastTrackMaxTotal * 1.12);
                                    else
                                        dispTotal = Math.Max(cumulativeRec, completedTracksBytes + lastTrackMaxTotal);
                                }

                                onProgress?.Invoke(new YtDlpProgressInfo
                                {
                                    Stage = string.Format("{0} · {1:F1}%", currentTrackLabel, monotonicPct),
                                    TrackLabel = currentTrackLabel,
                                    Percent = monotonicPct,
                                    BytesReceived = cumulativeRec,
                                    TotalBytes = dispTotal,
                                    SpeedBytesPerSec = spd,
                                    EtaText = eta
                                });
                            }
                        }
                    },
                    timeoutMs: 900000,
                    ct: ct).ConfigureAwait(false);

                string producedMp4 = Path.Combine(tempWorkDir, "out.mp4");
                if (!File.Exists(producedMp4))
                {
                    string[] anyFiles = Directory.GetFiles(tempWorkDir, "out.*");
                    foreach (string f in anyFiles)
                    {
                        if (f.EndsWith(".mp4", StringComparison.OrdinalIgnoreCase) ||
                            f.EndsWith(".mkv", StringComparison.OrdinalIgnoreCase) ||
                            f.EndsWith(".webm", StringComparison.OrdinalIgnoreCase))
                        {
                            producedMp4 = f;
                            break;
                        }
                    }
                }

                if (res.ExitCode != 0 || !File.Exists(producedMp4) || new FileInfo(producedMp4).Length < 2048)
                {
                    throw new InvalidOperationException(TranslateYtDlpError(res.StdErr, bypassProxy));
                }

                // If container ended up non-mp4, remux cleanly into faststart MP4
                if (!producedMp4.EndsWith(".mp4", StringComparison.OrdinalIgnoreCase))
                {
                    string remuxed = Path.Combine(tempWorkDir, "remuxed.mp4");
                    await FfmpegProcessor.MuxToMp4Async(producedMp4, null, remuxed, ct).ConfigureAwait(false);
                    producedMp4 = remuxed;
                }

                MediaProbeResult probe = await FfmpegProcessor.ProbeFileAsync(producedMp4, ct).ConfigureAwait(false);
                if (!probe.HasVideo || probe.DurationSec <= 0.2)
                {
                    throw new InvalidOperationException("下载的视频流缺少有效画面或已损坏。");
                }

                if (File.Exists(outputMp4Path)) File.Delete(outputMp4Path);
                File.Move(producedMp4, outputMp4Path);
            }
            finally
            {
                try { if (Directory.Exists(tempWorkDir)) Directory.Delete(tempWorkDir, true); } catch { }
            }
        }

        private static long ParseUnitSize(string numRaw, string unitRaw)
        {
            if (!double.TryParse(numRaw, NumberStyles.Any, CultureInfo.InvariantCulture, out double val))
                return 0;
            string u = (unitRaw ?? "").ToUpperInvariant();
            if (u.StartsWith("K")) return (long)(val * 1024.0);
            if (u.StartsWith("M")) return (long)(val * 1048576.0);
            if (u.StartsWith("G")) return (long)(val * 1073741824.0);
            return (long)val;
        }

        private static string TranslateYtDlpError(string stderr, bool bypassProxy)
        {
            string s = (stderr ?? "").Trim();
            if (string.IsNullOrEmpty(s))
                return "解析或下载视频流失败，请检查链接是否有效。";

            if (s.IndexOf("Sign in to confirm your age", StringComparison.OrdinalIgnoreCase) >= 0)
                return "该视频被平台标记为年龄限制内容，需登录账号后才能观看。";
            if (s.IndexOf("Sign in to confirm you", StringComparison.OrdinalIgnoreCase) >= 0 ||
                s.IndexOf("bot", StringComparison.OrdinalIgnoreCase) >= 0 && s.IndexOf("confirm", StringComparison.OrdinalIgnoreCase) >= 0)
                return "当前代理节点 IP 被 YouTube 风控限制，请在「🧭 节点与梯子工具」切换其他海外/美国节点后重试。";
            if (s.IndexOf("Private video", StringComparison.OrdinalIgnoreCase) >= 0)
                return "该视频为私享视频，无法公开免登录下载。";
            if (s.IndexOf("Video unavailable", StringComparison.OrdinalIgnoreCase) >= 0)
                return "该视频已下架、不存在或受地区版权限制。";
            if (s.IndexOf("DRM", StringComparison.OrdinalIgnoreCase) >= 0)
                return "该视频受平台 DRM 数字版权加密保护，不支持下载。";
            if (s.IndexOf("members-only", StringComparison.OrdinalIgnoreCase) >= 0 ||
                s.IndexOf("付费", StringComparison.OrdinalIgnoreCase) >= 0 ||
                s.IndexOf("大会员", StringComparison.OrdinalIgnoreCase) >= 0)
                return "该视频为平台付费/会员专享内容，不支持免登录下载。";
            if (!bypassProxy && (s.IndexOf("timed out", StringComparison.OrdinalIgnoreCase) >= 0 ||
                                 s.IndexOf("Unable to connect to proxy", StringComparison.OrdinalIgnoreCase) >= 0 ||
                                 s.IndexOf("Connection refused", StringComparison.OrdinalIgnoreCase) >= 0))
            {
                return "连接 YouTube 超时：请确认已开启代理梯子，或点击顶部「🧭 节点与梯子工具」导入节点。";
            }

            // Return last meaningful ERROR line
            string[] lines = s.Split(new[] { '\r', '\n' }, StringSplitOptions.RemoveEmptyEntries);
            for (int i = lines.Length - 1; i >= 0; i--)
            {
                string ln = lines[i].Trim();
                if (ln.StartsWith("ERROR:", StringComparison.OrdinalIgnoreCase))
                {
                    ln = ln.Substring(6).Trim();
                    return ln.Length > 160 ? ln.Substring(0, 160) + "…" : ln;
                }
            }
            string tail = lines[lines.Length - 1].Trim();
            return tail.Length > 160 ? tail.Substring(0, 160) + "…" : tail;
        }

        private sealed class ProcResult
        {
            public int ExitCode;
            public string StdOut = "";
            public string StdErr = "";
        }

        private static async Task<ProcResult> RunProcessCaptureAsync(
            string exePath,
            IReadOnlyList<string> args,
            Action<string> onLine,
            int timeoutMs,
            CancellationToken ct)
        {
            var psi = new ProcessStartInfo
            {
                FileName = exePath,
                Arguments = BuildArguments(args),
                UseShellExecute = false,
                CreateNoWindow = true,
                RedirectStandardInput = false,
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                StandardOutputEncoding = Encoding.UTF8,
                StandardErrorEncoding = Encoding.UTF8
            };

            using (var proc = new Process { StartInfo = psi, EnableRaisingEvents = true })
            {
                var tcs = new TaskCompletionSource<int>(TaskCreationOptions.RunContinuationsAsynchronously);
                var outSb = new StringBuilder();
                var errSb = new StringBuilder();
                object sync = new object();

                proc.OutputDataReceived += (s, e) =>
                {
                    if (e.Data == null) return;
                    lock (sync)
                    {
                        outSb.AppendLine(e.Data);
                    }
                    try { onLine?.Invoke(e.Data); } catch { }
                };
                proc.ErrorDataReceived += (s, e) =>
                {
                    if (e.Data == null) return;
                    lock (sync)
                    {
                        if (errSb.Length < 65536) errSb.AppendLine(e.Data);
                    }
                    try { onLine?.Invoke(e.Data); } catch { }
                };
                proc.Exited += (s, e) =>
                {
                    try { tcs.TrySetResult(proc.ExitCode); }
                    catch { tcs.TrySetResult(-1); }
                };

                if (!proc.Start())
                    throw new InvalidOperationException("无法启动 yt-dlp 多平台下载引擎。");

                proc.BeginOutputReadLine();
                proc.BeginErrorReadLine();

                using (var timeoutCts = new CancellationTokenSource(timeoutMs))
                using (var linked = CancellationTokenSource.CreateLinkedTokenSource(ct, timeoutCts.Token))
                using (linked.Token.Register(() =>
                {
                    KillProcessTreeSafe(proc);
                    if (ct.IsCancellationRequested)
                        tcs.TrySetCanceled(ct);
                    else
                        tcs.TrySetException(new TimeoutException("视频解析或下载请求超时。"));
                }))
                {
                    int exitCode = await tcs.Task.ConfigureAwait(false);
                    try { proc.WaitForExit(1500); } catch { }
                    lock (sync)
                    {
                        return new ProcResult
                        {
                            ExitCode = exitCode,
                            StdOut = outSb.ToString(),
                            StdErr = errSb.ToString()
                        };
                    }
                }
            }
        }

        private static void KillProcessTreeSafe(Process proc)
        {
            try
            {
                if (proc == null || proc.HasExited) return;
                try
                {
                    using (var tk = Process.Start(new ProcessStartInfo
                    {
                        FileName = "taskkill.exe",
                        Arguments = "/PID " + proc.Id + " /T /F",
                        UseShellExecute = false,
                        CreateNoWindow = true
                    }))
                    {
                        tk?.WaitForExit(1500);
                    }
                }
                catch { }
                if (!proc.HasExited) proc.Kill();
            }
            catch { }
        }

        private static string BuildArguments(IReadOnlyList<string> args)
        {
            var sb = new StringBuilder();
            foreach (string arg in args)
            {
                if (sb.Length > 0) sb.Append(' ');
                sb.Append(QuoteArgument(arg ?? ""));
            }
            return sb.ToString();
        }

        private static string QuoteArgument(string arg)
        {
            if (arg.Length > 0 && arg.IndexOfAny(new[] { ' ', '\t', '\n', '\v', '"' }) < 0)
                return arg;

            var sb = new StringBuilder();
            sb.Append('"');
            for (int i = 0; i < arg.Length; i++)
            {
                int backslashes = 0;
                while (i < arg.Length && arg[i] == '\\')
                {
                    backslashes++;
                    i++;
                }
                if (i == arg.Length)
                {
                    sb.Append('\\', backslashes * 2);
                    break;
                }
                else if (arg[i] == '"')
                {
                    sb.Append('\\', backslashes * 2 + 1);
                    sb.Append('"');
                }
                else
                {
                    sb.Append('\\', backslashes);
                    sb.Append(arg[i]);
                }
            }
            sb.Append('"');
            return sb.ToString();
        }
    }
}
