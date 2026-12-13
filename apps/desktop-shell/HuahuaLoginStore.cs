using System;
using System.Collections.Generic;
using System.IO;
using System.Text;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// 花花工具箱自身登录的「记住账号 / 保存密码」：用 Windows DPAPI（当前用户）加密后保存在本机，
    /// 只有同一台电脑上的同一个 Windows 用户能解开。
    /// </summary>
    internal static class HuahuaLoginStore
    {
        private static readonly object SyncRoot = new object();

        private static string GetStoreFilePath()
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string dir = Path.Combine(localApp, "HuahuaToolboxV6");
            try { Directory.CreateDirectory(dir); } catch { }
            return Path.Combine(dir, "huahua-login-remember.dpapi");
        }

        public static Dictionary<string, object> Load()
        {
            var result = new Dictionary<string, object>();
            result["account"] = "";
            result["password"] = "";
            result["rememberPassword"] = false;
            lock (SyncRoot)
            {
                try
                {
                    string path = GetStoreFilePath();
                    if (!File.Exists(path)) return result;
                    byte[] plain = LoginRememberStore831.UnprotectDpapi(File.ReadAllBytes(path));
                    if (plain == null || plain.Length == 0) return result;
                    Dictionary<string, object> dict = JsonHelper.ParseObject(Encoding.UTF8.GetString(plain));
                    if (dict == null) return result;
                    bool remember = JsonHelper.GetBool(dict, "rememberPassword", false);
                    result["account"] = JsonHelper.GetString(dict, "account", "");
                    result["password"] = remember ? JsonHelper.GetString(dict, "password", "") : "";
                    result["rememberPassword"] = remember;
                }
                catch
                {
                }
            }
            return result;
        }

        public static void Save(string account, string password, bool rememberPassword)
        {
            lock (SyncRoot)
            {
                try
                {
                    string path = GetStoreFilePath();
                    string cleanAccount = (account ?? "").Trim();
                    if (string.IsNullOrEmpty(cleanAccount))
                    {
                        if (File.Exists(path)) File.Delete(path);
                        return;
                    }
                    var map = new Dictionary<string, object>();
                    map["account"] = cleanAccount;
                    map["password"] = rememberPassword ? (password ?? "") : "";
                    map["rememberPassword"] = rememberPassword;
                    map["updatedAt"] = DateTime.UtcNow.ToString("o");
                    byte[] cipher = LoginRememberStore831.ProtectDpapi(Encoding.UTF8.GetBytes(JsonHelper.Serialize(map)));
                    string tmp = path + ".tmp";
                    File.WriteAllBytes(tmp, cipher);
                    if (File.Exists(path)) File.Delete(path);
                    File.Move(tmp, path);
                }
                catch
                {
                }
            }
        }
    }
}
