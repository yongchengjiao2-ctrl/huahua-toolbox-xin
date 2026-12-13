using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Net;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Web.Script.Serialization;
using System.Windows.Forms;

[assembly: AssemblyTitle("花花后台 · 站长桌面直登中心")]
[assembly: AssemblyDescription("花花工具箱站长独立后台桌面直登工具（DPAPI本机加密免输密码 · 一键查看全站数据）")]
[assembly: AssemblyCompany("Huahua Studio")]
[assembly: AssemblyProduct("花花后台")]
[assembly: AssemblyCopyright("Copyright © 2026 Huahua Studio")]
[assembly: AssemblyVersion("6.9.12.0")]
[assembly: AssemblyFileVersion("6.9.12.0")]

namespace HuahuaAdminDesktop
{
    internal sealed class SavedAdminConfig
    {
        public string ServerUrl = "https://huahua-toolbox.duckdns.org";
        public string Username = "admin";
        public string Password = "";
        public bool AutoOpenDirect = true;
    }

    internal static class AdminCredStore
    {
        private static readonly byte[] Entropy = Encoding.UTF8.GetBytes("HuahuaToolbox.AdminDesktop.v65");

        private static string GetStoreFilePath()
        {
            string root = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "HuahuaToolboxV6");
            Directory.CreateDirectory(root);
            return Path.Combine(root, "admin-desktop-cred.dpapi");
        }

        public static SavedAdminConfig Load()
        {
            try
            {
                string path = GetStoreFilePath();
                if (!File.Exists(path)) return new SavedAdminConfig();
                byte[] enc = File.ReadAllBytes(path);
                byte[] plain = ProtectedData.Unprotect(enc, Entropy, DataProtectionScope.CurrentUser);
                string json = Encoding.UTF8.GetString(plain);
                var ser = new JavaScriptSerializer();
                var cfg = ser.Deserialize<SavedAdminConfig>(json);
                return cfg ?? new SavedAdminConfig();
            }
            catch
            {
                return new SavedAdminConfig();
            }
        }

        public static void Save(SavedAdminConfig cfg)
        {
            string path = GetStoreFilePath();
            var ser = new JavaScriptSerializer();
            byte[] plain = Encoding.UTF8.GetBytes(ser.Serialize(cfg));
            byte[] enc = ProtectedData.Protect(plain, Entropy, DataProtectionScope.CurrentUser);
            File.WriteAllBytes(path, enc);
        }

        public static void Clear()
        {
            try
            {
                string path = GetStoreFilePath();
                if (File.Exists(path)) File.Delete(path);
            }
            catch { }
        }
    }

    internal static class AdminHttpClient
    {
        static AdminHttpClient()
        {
            ServicePointManager.SecurityProtocol = SecurityProtocolType.Tls12 | SecurityProtocolType.Tls11 | SecurityProtocolType.Tls;
        }

        public static string ExchangeAdminToken(string serverUrl, string username, string password, out string errorMessage)
        {
            errorMessage = "";
            string baseUrl = (serverUrl ?? "").Trim().TrimEnd('/');
            if (string.IsNullOrEmpty(baseUrl))
            {
                errorMessage = "请填写花花后台服务器地址";
                return null;
            }

            string[] endpoints = new[] { "/api/v1/auth/login", "/api/v1/portal/auth/login" };
            var ser = new JavaScriptSerializer();
            foreach (string ep in endpoints)
            {
                try
                {
                    var req = (HttpWebRequest)WebRequest.Create(baseUrl + ep);
                    req.Method = "POST";
                    req.ContentType = "application/json; charset=utf-8";
                    req.Timeout = 15000;
                    req.ReadWriteTimeout = 15000;

                    var payload = new Dictionary<string, object>();
                    payload["username"] = username;
                    payload["account"] = username;
                    payload["password"] = password;
                    byte[] body = Encoding.UTF8.GetBytes(ser.Serialize(payload));
                    req.ContentLength = body.Length;
                    using (Stream rs = req.GetRequestStream())
                    {
                        rs.Write(body, 0, body.Length);
                    }

                    using (var resp = (HttpWebResponse)req.GetResponse())
                    using (var sr = new StreamReader(resp.GetResponseStream(), Encoding.UTF8))
                    {
                        string raw = sr.ReadToEnd();
                        var obj = ser.DeserializeObject(raw) as Dictionary<string, object>;
                        if (obj != null)
                        {
                            string tok = obj.ContainsKey("token") && obj["token"] != null ? obj["token"].ToString() : "";
                            if (string.IsNullOrEmpty(tok) && obj.ContainsKey("accessToken") && obj["accessToken"] != null)
                                tok = obj["accessToken"].ToString();
                            if (!string.IsNullOrEmpty(tok))
                                return tok;
                        }
                    }
                }
                catch (WebException wex)
                {
                    if (wex.Response != null)
                    {
                        try
                        {
                            using (var sr = new StreamReader(wex.Response.GetResponseStream(), Encoding.UTF8))
                            {
                                string errRaw = sr.ReadToEnd();
                                errorMessage = "登录校验未通过：" + errRaw;
                            }
                        }
                        catch
                        {
                            errorMessage = wex.Message;
                        }
                    }
                    else
                    {
                        errorMessage = "无法连接到服务器：" + wex.Message;
                    }
                }
                catch (Exception ex)
                {
                    errorMessage = ex.Message;
                }
            }
            if (string.IsNullOrEmpty(errorMessage))
                errorMessage = "账号或密码不正确，或该账号无管理员权限";
            return null;
        }

        public static void OpenStandaloneAdminAppWindow(string serverUrl, string token)
        {
            string baseUrl = (serverUrl ?? "").Trim().TrimEnd('/');
            string targetUrl = baseUrl + "/admin/?token=" + Uri.EscapeDataString(token ?? "");

            // Prefer launching Microsoft Edge or Chrome in standalone borderless --app window mode so it feels like a native desktop app!
            string[] appBrowsers = new[]
            {
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86), @"Microsoft\Edge\Application\msedge.exe"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), @"Microsoft\Edge\Application\msedge.exe"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), @"Google\Chrome\Application\chrome.exe"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), @"Google\Chrome\Application\chrome.exe")
            };

            foreach (string browserExe in appBrowsers)
            {
                if (!string.IsNullOrEmpty(browserExe) && File.Exists(browserExe))
                {
                    try
                    {
                        var psi = new ProcessStartInfo(browserExe)
                        {
                            Arguments = "--app=\"" + targetUrl + "\" --window-size=1360,860",
                            UseShellExecute = false
                        };
                        Process.Start(psi);
                        return;
                    }
                    catch { }
                }
            }

            Process.Start(new ProcessStartInfo(targetUrl) { UseShellExecute = true });
        }
    }

    internal sealed class AdminLauncherForm : Form
    {
        private readonly TextBox txtServer;
        private readonly TextBox txtUser;
        private readonly TextBox txtPass;
        private readonly CheckBox chkAutoDirect;
        private readonly Label lblStatus;
        private readonly Button btnLoginOpen;

        public AdminLauncherForm(SavedAdminConfig initial, string initialError)
        {
            Text = "花花后台 — 站长桌面直登工具";
            StartPosition = FormStartPosition.CenterScreen;
            FormBorderStyle = FormBorderStyle.FixedDialog;
            MaximizeBox = false;
            ClientSize = new Size(460, 385);
            BackColor = Color.FromArgb(250, 248, 244);
            Font = new Font("Microsoft YaHei UI", 9.5f, FontStyle.Regular);

            try
            {
                Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
            }
            catch { }

            var lblTitle = new Label
            {
                Text = "花花后台 · 站长总控直登",
                Font = new Font("Microsoft YaHei UI", 14f, FontStyle.Bold),
                ForeColor = Color.FromArgb(31, 28, 24),
                Location = new Point(28, 22),
                AutoSize = true
            };
            var lblSub = new Label
            {
                Text = "首次保存密码后，下次双击桌面「花花后台」将直接免密进入数据大盘",
                Font = new Font("Microsoft YaHei UI", 8.5f, FontStyle.Regular),
                ForeColor = Color.FromArgb(120, 110, 98),
                Location = new Point(28, 52),
                AutoSize = true
            };

            var l1 = new Label { Text = "后台服务器地址", Location = new Point(28, 86), AutoSize = true, ForeColor = Color.FromArgb(70, 62, 54) };
            txtServer = new TextBox
            {
                Location = new Point(28, 108),
                Width = 404,
                Text = string.IsNullOrWhiteSpace(initial.ServerUrl) ? "https://huahua-toolbox.duckdns.org" : initial.ServerUrl
            };

            var l2 = new Label { Text = "站长管理员账号", Location = new Point(28, 146), AutoSize = true, ForeColor = Color.FromArgb(70, 62, 54) };
            txtUser = new TextBox
            {
                Location = new Point(28, 168),
                Width = 192,
                Text = string.IsNullOrWhiteSpace(initial.Username) ? "admin" : initial.Username
            };

            var l3 = new Label { Text = "管理员密码（本机加密保存）", Location = new Point(240, 146), AutoSize = true, ForeColor = Color.FromArgb(70, 62, 54) };
            txtPass = new TextBox
            {
                Location = new Point(240, 168),
                Width = 192,
                UseSystemPasswordChar = true,
                Text = initial.Password ?? ""
            };

            chkAutoDirect = new CheckBox
            {
                Text = "下次双击桌面图标直接自动登录打开后台（无需再弹此框）",
                Location = new Point(28, 208),
                AutoSize = true,
                Checked = initial.AutoOpenDirect,
                ForeColor = Color.FromArgb(55, 48, 40)
            };

            lblStatus = new Label
            {
                Text = initialError ?? "",
                Location = new Point(28, 238),
                Size = new Size(404, 38),
                ForeColor = Color.FromArgb(196, 62, 44)
            };

            btnLoginOpen = new Button
            {
                Text = "立即登录并打开花花后台数据中心",
                Location = new Point(28, 282),
                Size = new Size(404, 42),
                BackColor = Color.FromArgb(217, 119, 6),
                ForeColor = Color.White,
                FlatStyle = FlatStyle.Flat,
                Font = new Font("Microsoft YaHei UI", 10f, FontStyle.Bold),
                Cursor = Cursors.Hand
            };
            btnLoginOpen.FlatAppearance.BorderSize = 0;
            btnLoginOpen.Click += OnLoginClick;

            var btnPinDesktop = new Button
            {
                Text = "📌 在桌面创建「花花后台」快捷图标",
                Location = new Point(28, 334),
                Size = new Size(250, 32),
                BackColor = Color.White,
                ForeColor = Color.FromArgb(65, 56, 46),
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand
            };
            btnPinDesktop.FlatAppearance.BorderColor = Color.FromArgb(226, 216, 202);
            btnPinDesktop.Click += OnPinDesktopClick;

            var btnClear = new Button
            {
                Text = "清除已存密码",
                Location = new Point(290, 334),
                Size = new Size(142, 32),
                BackColor = Color.White,
                ForeColor = Color.FromArgb(130, 120, 108),
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand
            };
            btnClear.FlatAppearance.BorderColor = Color.FromArgb(226, 216, 202);
            btnClear.Click += (s, e) =>
            {
                AdminCredStore.Clear();
                txtPass.Text = "";
                lblStatus.ForeColor = Color.FromArgb(22, 130, 76);
                lblStatus.Text = "已清除本机保存的管理员密码。";
            };

            Controls.AddRange(new Control[]
            {
                lblTitle, lblSub, l1, txtServer, l2, txtUser, l3, txtPass,
                chkAutoDirect, lblStatus, btnLoginOpen, btnPinDesktop, btnClear
            });
            AcceptButton = btnLoginOpen;
        }

        private void OnLoginClick(object sender, EventArgs e)
        {
            string srv = txtServer.Text.Trim();
            string usr = txtUser.Text.Trim();
            string pwd = txtPass.Text;
            if (string.IsNullOrEmpty(usr) || string.IsNullOrEmpty(pwd))
            {
                lblStatus.ForeColor = Color.FromArgb(196, 62, 44);
                lblStatus.Text = "请输入站长管理员账号与密码。";
                return;
            }

            btnLoginOpen.Enabled = false;
            btnLoginOpen.Text = "正在验证管理员身份并直连后台…";
            Application.DoEvents();

            string err;
            string token = AdminHttpClient.ExchangeAdminToken(srv, usr, pwd, out err);
            if (string.IsNullOrEmpty(token))
            {
                btnLoginOpen.Enabled = true;
                btnLoginOpen.Text = "立即登录并打开花花后台数据中心";
                lblStatus.ForeColor = Color.FromArgb(196, 62, 44);
                lblStatus.Text = err;
                return;
            }

            AdminCredStore.Save(new SavedAdminConfig
            {
                ServerUrl = srv,
                Username = usr,
                Password = pwd,
                AutoOpenDirect = chkAutoDirect.Checked
            });

            AdminHttpClient.OpenStandaloneAdminAppWindow(srv, token);
            Close();
        }

        private void OnPinDesktopClick(object sender, EventArgs e)
        {
            try
            {
                string desktop = Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory);
                string lnkPath = Path.Combine(desktop, "花花后台.lnk");
                CreateDesktopShortcut(lnkPath, Application.ExecutablePath, AppDomain.CurrentDomain.BaseDirectory);
                lblStatus.ForeColor = Color.FromArgb(22, 130, 76);
                lblStatus.Text = "✅ 已在电脑桌面生成「花花后台」图标，双击即可随时直登后台！";
            }
            catch (Exception ex)
            {
                lblStatus.ForeColor = Color.FromArgb(196, 62, 44);
                lblStatus.Text = "创建桌面图标失败：" + ex.Message;
            }
        }

        private static void CreateDesktopShortcut(string lnkPath, string targetExe, string workDir)
        {
            Type shellType = Type.GetTypeFromProgID("WScript.Shell");
            if (shellType == null) throw new InvalidOperationException("系统不支持 WScript.Shell");
            object shell = Activator.CreateInstance(shellType);
            object shortcut = null;
            try
            {
                shortcut = shellType.InvokeMember("CreateShortcut", BindingFlags.InvokeMethod, null, shell, new object[] { lnkPath });
                Type scType = shortcut.GetType();
                scType.InvokeMember("TargetPath", BindingFlags.SetProperty, null, shortcut, new object[] { targetExe });
                scType.InvokeMember("WorkingDirectory", BindingFlags.SetProperty, null, shortcut, new object[] { workDir });
                scType.InvokeMember("IconLocation", BindingFlags.SetProperty, null, shortcut, new object[] { targetExe + ",0" });
                scType.InvokeMember("Description", BindingFlags.SetProperty, null, shortcut, new object[] { "花花后台 · 一键登录站长管理与数据总控中心" });
                scType.InvokeMember("Save", BindingFlags.InvokeMethod, null, shortcut, null);
            }
            finally
            {
                if (shortcut != null && Marshal.IsComObject(shortcut)) Marshal.FinalReleaseComObject(shortcut);
                if (shell != null && Marshal.IsComObject(shell)) Marshal.FinalReleaseComObject(shell);
            }
        }
    }

    internal static class Program
    {
        [STAThread]
        private static int Main(string[] args)
        {
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);

            bool forceConfig = false;
            if (args != null)
            {
                for (int i = 0; i < args.Length; i++)
                {
                    if (string.Equals(args[i], "--config", StringComparison.OrdinalIgnoreCase))
                        forceConfig = true;
                }
            }

            SavedAdminConfig saved = AdminCredStore.Load();
            string startupError = "";
            if (!forceConfig && saved.AutoOpenDirect && !string.IsNullOrEmpty(saved.Username) && !string.IsNullOrEmpty(saved.Password))
            {
                string tok = AdminHttpClient.ExchangeAdminToken(saved.ServerUrl, saved.Username, saved.Password, out startupError);
                if (!string.IsNullOrEmpty(tok))
                {
                    AdminHttpClient.OpenStandaloneAdminAppWindow(saved.ServerUrl, tok);
                    return 0;
                }
            }

            Application.Run(new AdminLauncherForm(saved, startupError));
            return 0;
        }
    }
}
