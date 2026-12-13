using System;
using System.Runtime.InteropServices;
using System.Threading;
using System.Windows.Forms;
using Microsoft.Win32;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// huahua-toolbox:// 链接：浏览器里完成 Google 登录后，点「打开花花工具箱」回到桌面端。
    /// 只在当前用户下登记（HKCU，无需管理员）；已在运行时把已有窗口带到最前，不会再开第二个。
    /// </summary>
    internal static class AppProtocol
    {
        internal const string Scheme = "huahua-toolbox";
        private const string ActivateEventName = "Local\\HuahuaToolboxV6.MainStudio.Activate";
        private const int ASFW_ANY = -1;

        [DllImport("user32.dll")]
        private static extern bool AllowSetForegroundWindow(int dwProcessId);

        private static EventWaitHandle activateEvent;
        private static Thread listener;

        internal static bool IsProtocolLaunch(string[] args)
        {
            if (args == null) return false;
            foreach (string a in args)
            {
                if (!string.IsNullOrEmpty(a) && a.StartsWith(Scheme + ":", StringComparison.OrdinalIgnoreCase))
                {
                    return true;
                }
            }
            return false;
        }

        /// <summary>已有花花工具箱在运行：通知它显示到最前，返回 true（本进程随即退出）。</summary>
        internal static bool TrySignalRunningInstance()
        {
            EventWaitHandle existing;
            try
            {
                if (!EventWaitHandle.TryOpenExisting(ActivateEventName, out existing)) return false;
            }
            catch
            {
                return false;
            }
            using (existing)
            {
                try { AllowSetForegroundWindow(ASFW_ANY); } catch { }
                existing.Set();
            }
            return true;
        }

        /// <summary>登记 huahua-toolbox:// 指向当前程序（路径变了才重写）。</summary>
        internal static void RegisterForCurrentUser()
        {
            try
            {
                string exe = Application.ExecutablePath;
                string command = "\"" + exe + "\" \"%1\"";
                using (RegistryKey root = Registry.CurrentUser.CreateSubKey("Software\\Classes\\" + Scheme))
                {
                    if (root == null) return;
                    using (RegistryKey cmd = root.CreateSubKey("shell\\open\\command"))
                    {
                        if (cmd != null && string.Equals(cmd.GetValue("") as string, command, StringComparison.OrdinalIgnoreCase))
                        {
                            return;
                        }
                        root.SetValue("", "URL:花花工具箱");
                        root.SetValue("URL Protocol", "");
                        using (RegistryKey icon = root.CreateSubKey("DefaultIcon"))
                        {
                            if (icon != null) icon.SetValue("", "\"" + exe + "\",0");
                        }
                        if (cmd != null) cmd.SetValue("", command);
                    }
                }
            }
            catch
            {
                // 登记失败不影响使用：登录页仍会提示手动切回花花工具箱
            }
        }

        /// <summary>主窗口启动后等待唤醒信号。</summary>
        internal static void StartActivationListener(Form form, Action activate)
        {
            if (listener != null || form == null || activate == null) return;
            try
            {
                activateEvent = new EventWaitHandle(false, EventResetMode.AutoReset, ActivateEventName);
            }
            catch
            {
                return;
            }
            listener = new Thread(delegate ()
            {
                while (true)
                {
                    try
                    {
                        activateEvent.WaitOne();
                    }
                    catch
                    {
                        return;
                    }
                    if (form.IsDisposed) return;
                    try
                    {
                        form.BeginInvoke(activate);
                    }
                    catch
                    {
                        return;
                    }
                }
            });
            listener.IsBackground = true;
            listener.Name = "HuahuaProtocolActivate";
            listener.Start();
        }
    }
}
