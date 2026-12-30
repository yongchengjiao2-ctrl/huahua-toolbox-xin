using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Text;
using System.Windows.Forms;

[assembly: AssemblyTitle("花花剪辑")]
[assembly: AssemblyDescription("花花剪辑独立桌面客户端（AI 智能短剧与漫剧剪辑工作台）")]
[assembly: AssemblyCompany("Huahua Studio")]
[assembly: AssemblyProduct("花花剪辑")]
[assembly: AssemblyCopyright("Copyright © 2026 Huahua Studio")]
[assembly: AssemblyVersion("6.9.34.0")]
[assembly: AssemblyFileVersion("6.9.34.0")]

namespace HuahuaEditLauncher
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
                        "未在同一目录下找到核心宿主程序 HuahuaToolbox.exe，请保持安装目录完整。",
                        "花花剪辑",
                        MessageBoxButtons.OK,
                        MessageBoxIcon.Warning);
                    return 1;
                }

                var argList = new List<string>();
                argList.Add("--huahua-edit-only");
                if (args != null)
                {
                    for (int i = 0; i < args.Length; i++)
                    {
                        string a = args[i];
                        if (string.IsNullOrWhiteSpace(a)) continue;
                        if (string.Equals(a, "--huahua-edit-only", StringComparison.OrdinalIgnoreCase)) continue;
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
                    "启动花花剪辑失败：" + ex.Message,
                    "花花剪辑",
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
