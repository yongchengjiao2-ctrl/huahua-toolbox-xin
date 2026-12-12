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
    internal sealed class MediaProbeResult
    {
        public bool HasVideo;
        public bool HasAudio;
        public double DurationSec;
        public int Width;
        public int Height;
        public string VideoCodec = "";
        public string AudioCodec = "";
        public string RawError = "";

        public string ResolutionLabel => (Width > 0 && Height > 0) ? (Width + "×" + Height) : "";
    }

    internal static class FfmpegProcessor
    {
        private static readonly Regex RxDuration = new Regex(@"Duration:\s*(\d{2,}):(\d{2}):(\d{2}(?:\.\d+)?)", RegexOptions.Compiled);
        private static readonly Regex RxVideoStream = new Regex(@"Stream\s+#\d+:\d+.*:\s+Video:\s+(?<vcodec>[a-zA-Z0-9_]+)", RegexOptions.Compiled);
        private static readonly Regex RxVideoDim = new Regex(@"Stream\s+#\d+:\d+.*:\s+Video:[^\r\n]*?\b(?<w>\d{2,5})x(?<h>\d{2,5})\b", RegexOptions.Compiled);
        private static readonly Regex RxAudioStream = new Regex(@"Stream\s+#\d+:\d+.*:\s+Audio:\s+(?<acodec>[a-zA-Z0-9_]+)", RegexOptions.Compiled);

        public static string ResolveFfmpegPath()
        {
            string baseDir = AppDomain.CurrentDomain.BaseDirectory;
            string[] candidates = new[]
            {
                Path.Combine(baseDir, "runtime", "ffmpeg", "ffmpeg.exe"),
                Path.Combine(baseDir, "ffmpeg.exe"),
                @"D:\字字动画_8_0_139\AsrTools-v1.1.0文案提取(1) (1)\AsrTools-v1.1.0文案提取\ffmpeg.exe",
                @"D:\YingceCanvas\versions\1.3.23\runtime\ffmpeg\ffmpeg.exe",
                @"D:\ffmpeg\bin\ffmpeg.exe"
            };
            foreach (string c in candidates)
            {
                if (!string.IsNullOrWhiteSpace(c) && File.Exists(c)) return c;
            }

            string pathEnv = Environment.GetEnvironmentVariable("PATH") ?? "";
            foreach (string seg in pathEnv.Split(Path.PathSeparator))
            {
                try
                {
                    if (string.IsNullOrWhiteSpace(seg)) continue;
                    string p = Path.Combine(seg.Trim(), "ffmpeg.exe");
                    if (File.Exists(p)) return p;
                }
                catch { }
            }
            throw new FileNotFoundException("未找到内置 ffmpeg.exe 音视频引擎，请重新运行安装包修复程序目录。");
        }

        public static async Task<MediaProbeResult> ProbeFileAsync(string filePath, CancellationToken ct)
        {
            string ffmpeg = ResolveFfmpegPath();
            var run = await RunProcessAsync(ffmpeg, new[]
            {
                "-hide_banner", "-nostdin", "-i", filePath
            }, 20000, ct).ConfigureAwait(false);

            string info = (run.StdErr ?? "") + "\n" + (run.StdOut ?? "");
            Match mv = RxVideoStream.Match(info);
            Match ma = RxAudioStream.Match(info);
            var result = new MediaProbeResult
            {
                HasVideo = mv.Success,
                HasAudio = ma.Success,
                VideoCodec = mv.Success ? mv.Groups["vcodec"].Value.ToUpperInvariant() : "",
                AudioCodec = ma.Success ? ma.Groups["acodec"].Value.ToUpperInvariant() : "",
                RawError = info
            };
            Match md = RxVideoDim.Match(info);
            if (md.Success)
            {
                int.TryParse(md.Groups["w"].Value, NumberStyles.Integer, CultureInfo.InvariantCulture, out result.Width);
                int.TryParse(md.Groups["h"].Value, NumberStyles.Integer, CultureInfo.InvariantCulture, out result.Height);
            }
            Match m = RxDuration.Match(info);
            if (m.Success)
            {
                int hh = int.Parse(m.Groups[1].Value, CultureInfo.InvariantCulture);
                int mm = int.Parse(m.Groups[2].Value, CultureInfo.InvariantCulture);
                double ss = double.Parse(m.Groups[3].Value, CultureInfo.InvariantCulture);
                result.DurationSec = hh * 3600.0 + mm * 60.0 + ss;
            }
            return result;
        }

        public static async Task VerifyMp4Async(string filePath, double expectedDuration, bool allowLonger, CancellationToken ct, bool allowSilentVideo = false)
        {
            if (!File.Exists(filePath))
                throw new InvalidOperationException("视频文件不存在。");

            var info = new FileInfo(filePath);
            if (info.Length < 1024)
                throw new InvalidOperationException("视频文件为空或体积异常。");

            MediaProbeResult probe = await ProbeFileAsync(filePath, ct).ConfigureAwait(false);
            if (!probe.HasVideo || (!allowSilentVideo && !probe.HasAudio))
                throw new InvalidOperationException("媒体缺少音轨或画面（已拦截无声/残缺流）。");

            if (double.IsNaN(probe.DurationSec) || probe.DurationSec <= 0.3 || probe.DurationSec > 7200)
                throw new InvalidOperationException("媒体时长无效。");

            if (expectedDuration > 0)
            {
                double diff = allowLonger
                    ? (expectedDuration - probe.DurationSec)
                    : Math.Abs(expectedDuration - probe.DurationSec);
                double tolerance = Math.Max(3.5, expectedDuration * 0.14);
                if (diff > tolerance)
                {
                    throw new InvalidOperationException(string.Format(
                        "媒体时长（{0:F1}s）与本集预期时长（{1:F1}s）不符。", probe.DurationSec, expectedDuration));
                }
            }

            // Fast head decode check (1.5s sample verifies both video & audio codecs decode cleanly in <90ms without CPU bottleneck!)
            string ffmpeg = ResolveFfmpegPath();
            var decodeArgs = new List<string>
            {
                "-nostdin", "-v", "error", "-xerror",
                "-t", "1.5",
                "-i", filePath,
                "-map", "0:v:0"
            };
            if (probe.HasAudio)
            {
                decodeArgs.Add("-map");
                decodeArgs.Add("0:a:0");
            }
            decodeArgs.Add("-f");
            decodeArgs.Add("null");
            decodeArgs.Add("-");
            var decode = await RunProcessAsync(ffmpeg, decodeArgs, 30000, ct).ConfigureAwait(false);

            if (decode.ExitCode != 0)
            {
                throw new InvalidOperationException("媒体流解码校验未通过，文件可能已损坏。");
            }
        }

        public static async Task MuxToMp4Async(string videoPath, string audioPath, string outputMp4Path, CancellationToken ct, bool allowSilentVideo = false)
        {
            string ffmpeg = ResolveFfmpegPath();
            var args = new List<string>
            {
                "-nostdin", "-v", "error", "-y",
                "-i", videoPath
            };

            bool useSeparateAudio = !string.IsNullOrWhiteSpace(audioPath) && File.Exists(audioPath);
            bool sourceHasAudio = true;
            if (!useSeparateAudio)
            {
                // Verify raw video stream already contains audio (unless silent video explicitly permitted)
                var probe = await ProbeFileAsync(videoPath, ct).ConfigureAwait(false);
                if (!probe.HasVideo)
                    throw new InvalidOperationException("下载的画面流不包含有效视频轨。");
                sourceHasAudio = probe.HasAudio;
                if (!probe.HasAudio && !allowSilentVideo)
                    throw new InvalidOperationException("该视频源为音画分离流，但缺少匹配的音轨地址。");
            }

            if (useSeparateAudio)
            {
                args.Add("-i");
                args.Add(audioPath);
                args.Add("-map");
                args.Add("0:v:0");
                args.Add("-map");
                args.Add("1:a:0");
            }
            else
            {
                args.Add("-map");
                args.Add("0:v:0");
                if (sourceHasAudio)
                {
                    args.Add("-map");
                    args.Add("0:a:0");
                }
            }

            args.Add("-c");
            args.Add("copy");
            args.Add("-movflags");
            args.Add("+faststart");
            args.Add(outputMp4Path);

            var res = await RunProcessAsync(ffmpeg, args, 90000, ct).ConfigureAwait(false);
            if (res.ExitCode != 0 || !File.Exists(outputMp4Path))
            {
                string detail = (res.StdErr ?? "").Trim();
                if (Regex.IsMatch(detail, "matches no streams", RegexOptions.IgnoreCase))
                    throw new InvalidOperationException("缺少所需的音轨或画面");
                if (Regex.IsMatch(detail, "moov atom not found|Invalid data found", RegexOptions.IgnoreCase))
                    throw new InvalidOperationException("数据无法解码为 MP4");
                throw new InvalidOperationException("封装 MP4 失败" + (detail.Length > 0 ? ("：" + Shorten(detail, 120)) : ""));
            }
        }

        public static async Task ExtractMp3Async(string mp4Path, string outputMp3Path, CancellationToken ct)
        {
            string ffmpeg = ResolveFfmpegPath();
            string dir = Path.GetDirectoryName(outputMp3Path);
            if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
            string tempMp3 = outputMp3Path + "." + Guid.NewGuid().ToString("N").Substring(0, 8) + ".part.mp3";
            try
            {
                var res = await RunProcessAsync(ffmpeg, new[]
                {
                    "-nostdin", "-v", "error", "-y",
                    "-i", mp4Path,
                    "-map", "0:a:0", "-vn",
                    "-c:a", "libmp3lame", "-b:a", "160k",
                    tempMp3
                }, 120000, ct).ConfigureAwait(false);

                if (res.ExitCode != 0 || !File.Exists(tempMp3) || new FileInfo(tempMp3).Length < 512)
                {
                    throw new InvalidOperationException("提取 MP3 音频失败。");
                }
                if (File.Exists(outputMp3Path)) File.Delete(outputMp3Path);
                File.Move(tempMp3, outputMp3Path);
            }
            finally
            {
                try { if (File.Exists(tempMp3)) File.Delete(tempMp3); } catch { }
            }
        }

        private static string Shorten(string s, int max)
        {
            if (string.IsNullOrEmpty(s) || s.Length <= max) return s ?? "";
            return s.Substring(0, max) + "…";
        }

        private sealed class ProcessRunResult
        {
            public int ExitCode;
            public string StdOut = "";
            public string StdErr = "";
        }

        private static async Task<ProcessRunResult> RunProcessAsync(string exePath, IEnumerable<string> arguments, int timeoutMs, CancellationToken ct)
        {
            var psi = new ProcessStartInfo
            {
                FileName = exePath,
                Arguments = BuildArguments(arguments),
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
                var stdoutSb = new StringBuilder();
                var stderrSb = new StringBuilder();

                proc.OutputDataReceived += (s, e) =>
                {
                    if (e.Data != null && stdoutSb.Length < 32768) stdoutSb.AppendLine(e.Data);
                };
                proc.ErrorDataReceived += (s, e) =>
                {
                    if (e.Data != null && stderrSb.Length < 32768) stderrSb.AppendLine(e.Data);
                };
                proc.Exited += (s, e) =>
                {
                    try { tcs.TrySetResult(proc.ExitCode); }
                    catch { tcs.TrySetResult(-1); }
                };

                if (!proc.Start())
                    throw new InvalidOperationException("无法启动音视频处理子进程。");

                proc.BeginOutputReadLine();
                proc.BeginErrorReadLine();

                using (var timeoutCts = new CancellationTokenSource(timeoutMs))
                using (var linked = CancellationTokenSource.CreateLinkedTokenSource(ct, timeoutCts.Token))
                using (linked.Token.Register(() =>
                {
                    try { if (!proc.HasExited) proc.Kill(); } catch { }
                    if (ct.IsCancellationRequested)
                        tcs.TrySetCanceled(ct);
                    else
                        tcs.TrySetException(new TimeoutException("音视频处理超时。"));
                }))
                {
                    int code = await tcs.Task.ConfigureAwait(false);
                    try { proc.WaitForExit(1500); } catch { }
                    return new ProcessRunResult
                    {
                        ExitCode = code,
                        StdOut = stdoutSb.ToString(),
                        StdErr = stderrSb.ToString()
                    };
                }
            }
        }

        private static string BuildArguments(IEnumerable<string> args)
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
