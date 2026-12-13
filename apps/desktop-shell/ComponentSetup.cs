using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace HuahuaToolboxV6
{
    // Silent updates and portable copies do not run the interactive installer.
    internal static class ComponentSetup
    {
        static readonly string[] Keys = { "ffmpeg", "drama-roughcut", "tts1", "tts2", "huahua-edit", "lx-music", "libvlc" };
        static readonly string[] Names = { "FFmpeg 音视频工具", "语音识别与剧集粗剪", "配音 1 · Index-TTS2", "配音 2 · VoxCPM2", "花花剪辑 AI 运行包", "洛雪音乐", "花花影视解码器" };

        public static bool Ensure(string home)
        {
            string dir = Path.Combine(home, "data");
            string queue = Path.Combine(dir, "runtime-install-queue.json");
            string marker = queue + ".6911.done";
            string pending = queue + ".pending";
            if (File.Exists(marker) && !File.Exists(pending)) return true;
            bool busy = false;
            try
            {
                Directory.CreateDirectory(dir);
                using (var guard = new FileStream(queue + ".lock", FileMode.OpenOrCreate, FileAccess.Write, FileShare.None))
                using (var form = new Form { Text = "花花工具箱 · 组件检查", ClientSize = new Size(480, 420),
                    StartPosition = FormStartPosition.CenterScreen, MaximizeBox = false, FormBorderStyle = FormBorderStyle.FixedDialog,
                    Font = new Font("Microsoft YaHei UI", 10), BackColor = Color.FloralWhite, AutoScaleMode = AutoScaleMode.Dpi })
                {
                    var info = new Label { Left = 22, Top = 18, Width = 435, Height = 55,
                        Text = "选择要安装的组件，已就绪的组件将复用。全选约需下载 25 GB，请预留至少 65 GB。未选组件可在运行库中心补装。" };
                    var options = new CheckedListBox { Left = 22, Top = 78, Width = 435, Height = 180, CheckOnClick = true, BorderStyle = BorderStyle.None };
                    var progress = new ProgressBar { Left = 22, Top = 270, Width = 435, Height = 8 };
                    var status = new Label { Left = 22, Top = 288, Width = 435, Height = 58, AutoEllipsis = true };
                    var install = new Button { Left = 262, Top = 355, Width = 195, Height = 42, Text = "安装所选并继续", BackColor = Color.DarkOrange, ForeColor = Color.White, FlatStyle = FlatStyle.Flat };
                    form.Controls.AddRange(new Control[] { info, options, progress, status, install });
                    var previous = File.Exists(pending) && File.Exists(queue) ? File.ReadAllText(queue) : null;
                    for (int i = 0; i < Keys.Length; ++i)
                        options.Items.Add(Names[i], previous == null || previous.Contains("\"" + Keys[i] + "\""));
                    form.FormClosing += (sender, e) => { if (busy) e.Cancel = true; };
                    install.Click += async (sender, e) =>
                    {
                        busy = true;
                        install.Enabled = options.Enabled = false;
                        try
                        {
                            var keys = options.CheckedIndices.Cast<int>().Select(i => "\"" + Keys[i] + "\"").ToArray();
                            File.WriteAllText(pending, "6.9.11");
                            File.WriteAllText(queue, "{\"components\":[" + string.Join(",", keys) + "]}");
                            status.Text = "正在检查本机组件…";
                            if (keys.Length > 0)
                                await Task.Run(() => Prepare(home, dir, (value, message) => form.BeginInvoke((Action)(() =>
                                {
                                    progress.Value = Math.Max(0, Math.Min(100, value));
                                    status.Text = message;
                                }))));
                            else File.Delete(queue);
                            if (File.Exists(queue)) throw new IOException("组件尚未完成校验");
                            File.WriteAllText(marker, "6.9.11");
                            File.Delete(pending);
                            busy = false;
                            form.DialogResult = DialogResult.OK;
                        }
                        catch (Exception err)
                        {
                            busy = false;
                            status.Text = err.Message;
                            install.Text = "重试安装";
                            install.Enabled = options.Enabled = true;
                            MessageBox.Show(form, err.Message, "组件未就绪");
                        }
                    };
                    return form.ShowDialog() == DialogResult.OK;
                }
            }
            catch (Exception ex) { MessageBox.Show(ex.Message, "无法启动组件检查"); return false; }
        }

        static void Prepare(string home, string dir, Action<int, string> update)
        {
            string root = Path.Combine(home, "runtimes");
            if (!Directory.Exists(root) && new DriveInfo(Path.GetPathRoot(root)).AvailableFreeSpace < (65L << 30))
            {
                foreach (DriveInfo drive in DriveInfo.GetDrives())
                    if (drive.DriveType == DriveType.Fixed && drive.IsReady && drive.AvailableFreeSpace >= (65L << 30))
                    {
                        root = Path.Combine(drive.RootDirectory.FullName, "HuahuaToolboxCache", Environment.UserName, "runtimes");
                        break;
                    }
            }
            string app = AppDomain.CurrentDomain.BaseDirectory;
            var start = new ProcessStartInfo(Path.Combine(app, "core-engine.exe"), "--prepare-components \"" + dir + "\" \"" + root + "\"")
            {
                WorkingDirectory = app, CreateNoWindow = true, UseShellExecute = false,
                RedirectStandardOutput = true, StandardOutputEncoding = Encoding.UTF8
            };
            using (var proc = Process.Start(start))
            {
                string line, error = "组件安装中断，请检查网络和磁盘空间。";
                while ((line = proc.StandardOutput.ReadLine()) != null)
                {
                    int bar = line.IndexOf('|'), pct;
                    if (line.StartsWith("ERROR|")) error = line.Substring(6);
                    else if (bar > 0 && int.TryParse(line.Substring(0,bar), out pct)) update(pct, line.Substring(bar+1));
                }
                proc.WaitForExit();
                if (proc.ExitCode != 0) throw new IOException(error);
            }
        }
    }
}
