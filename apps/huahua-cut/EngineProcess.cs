using System;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Threading.Tasks;

namespace HuahuaCut;

/// <summary>
/// 拉起 cut-engine.exe。保持标准输入管道 + --watch-stdin：本程序无论正常退出还是被强杀，
/// 管道断开后引擎自动退出，不留孤儿进程。
/// </summary>
internal sealed class EngineProcess : IDisposable
{
    private Process proc;
    public string Url { get; private set; } = "";
    public string Token { get; private set; } = "";

    public Task<string> StartAsync()
    {
        var tcs = new TaskCompletionSource<string>();
        string exe = Program.ResolveEngineExe();
        if (!File.Exists(exe)) { tcs.SetException(new FileNotFoundException("未找到剪辑引擎 cut-engine.exe，请重新安装花花工具箱。")); return tcs.Task; }

        var psi = new ProcessStartInfo(exe)
        {
            Arguments = $"--data \"{Program.DataDir}\" --ui \"{Program.ResolveUiDir()}\" --watch-stdin",
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            StandardOutputEncoding = Encoding.UTF8,
            WorkingDirectory = Path.GetDirectoryName(exe),
        };
        // 让引擎优先使用工具箱自带的 FFmpeg
        string ff = Path.Combine(Program.ExeDir, "tools", "ffmpeg");
        if (Directory.Exists(ff)) psi.EnvironmentVariables["HUAHUA_FFMPEG_DIR"] = ff;

        proc = new Process { StartInfo = psi, EnableRaisingEvents = true };
        var log = new StringBuilder();
        proc.OutputDataReceived += (_, e) =>
        {
            if (e.Data == null) return;
            if (e.Data.StartsWith("HUAHUA_CUT_READY ", StringComparison.Ordinal))
            {
                Url = e.Data.Substring("HUAHUA_CUT_READY ".Length).Trim();
                Token = ReadToken();
                tcs.TrySetResult(Url);
            }
        };
        proc.ErrorDataReceived += (_, e) => { if (e.Data != null) lock (log) log.AppendLine(e.Data); };
        proc.Exited += (_, _) => tcs.TrySetException(new Exception("剪辑引擎启动失败：\n" + log));
        proc.Start();
        proc.BeginOutputReadLine();
        proc.BeginErrorReadLine();
        Task.Delay(30000).ContinueWith(_ => tcs.TrySetException(new TimeoutException("剪辑引擎启动超时")));
        return tcs.Task;
    }

    private static string ReadToken()
    {
        try { return File.ReadAllText(Path.Combine(Program.DataDir, "mcp-token")).Trim(); } catch { return ""; }
    }

    public void Dispose()
    {
        try
        {
            if (proc != null && !proc.HasExited)
            {
                proc.StandardInput.Close(); // 触发引擎 --watch-stdin 优雅退出
                if (!proc.WaitForExit(3000)) proc.Kill();
            }
        }
        catch { }
    }
}
