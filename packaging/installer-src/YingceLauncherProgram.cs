using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Text;
using System.Windows.Forms;

[assembly: AssemblyTitle("花花画布 · AI 漫剧与影视无限画布")]
[assembly: AssemblyDescription("花花画布独立桌面客户端（与花花工具箱统一账号、积分计费及 API 节点无缝联动）")]
[assembly: AssemblyCompany("Huahua Studio")]
[assembly: AssemblyProduct("花花画布")]
[assembly: AssemblyVersion("6.9.32.0")]
[assembly: AssemblyFileVersion("6.9.32.0")]

namespace HuahuaYingceLauncher
{
    internal static class Program
    {
        [STAThread]
        private static int Main(string[] args)
        {
            try
            {
                string baseDir = AppDomain.CurrentDomain.BaseDirectory;
                string shellExe = Path.Combine(baseDir, "HuahuaToolbox.exe");
                if (!File.Exists(shellExe))
                {
                    MessageBox.Show(
                        "未在同一目录下找到核心运行时程序 HuahuaToolbox.exe，请重新安装或保持目录完整。",
                        "花花画布启动提示",
                        MessageBoxButtons.OK,
                        MessageBoxIcon.Warning);
                    return 1;
                }

                var argList = new List<string>();
                argList.Add("--canvas");
                if (args != null)
                {
                    for (int i = 0; i < args.Length; i++)
                    {
                        string a = args[i];
                        if (string.IsNullOrWhiteSpace(a)) continue;
                        if (string.Equals(a, "--canvas", StringComparison.OrdinalIgnoreCase) ||
                            string.Equals(a, "--huahua-canvas", StringComparison.OrdinalIgnoreCase) ||
                            string.Equals(a, "--yingce-only", StringComparison.OrdinalIgnoreCase))
                        {
                            continue;
                        }
                        argList.Add(QuoteArgIfNeeded(a));
                    }
                }

                var psi = new ProcessStartInfo(shellExe)
                {
                    Arguments = string.Join(" ", argList.ToArray()),
                    WorkingDirectory = baseDir,
                    UseShellExecute = false
                };
                Process.Start(psi);
                return 0;
            }
            catch (Exception ex)
            {
                MessageBox.Show(
                    "启动独立版《花花画布》失败：" + ex.Message,
                    "花花画布",
                    MessageBoxButtons.OK,
                    MessageBoxIcon.Error);
                return 1;
            }
        }

        private static string QuoteArgIfNeeded(string arg)
        {
            if (string.IsNullOrEmpty(arg)) return "\"\"";
            if (arg.IndexOf(' ') < 0 && arg.IndexOf('\t') < 0 && arg.IndexOf('"') < 0)
            {
                return arg;
            }
            var sb = new StringBuilder();
            sb.Append('"');
            sb.Append(arg.Replace("\"", "\\\""));
            sb.Append('"');
            return sb.ToString();
        }
    }
}
