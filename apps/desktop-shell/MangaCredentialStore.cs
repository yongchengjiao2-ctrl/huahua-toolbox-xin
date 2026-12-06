using System;
using System.Collections.Generic;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Web.Script.Serialization;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Per-platform AI Manga credential entry (stored strictly encrypted on local machine via Windows DPAPI).
    /// </summary>
    internal sealed class MangaCredential
    {
        public string Service { get; set; }
        public string UserName { get; set; }
        public string Password { get; set; }

        public MangaCredential()
        {
            Service = "";
            UserName = "";
            Password = "";
        }
    }

    /// <summary>
    /// 1:1 port of original MeowToolbox.MangaCredentialStore using Win32 crypt32.dll DPAPI
    /// (CurrentUser scope, binary-compatible with ProtectedData.Protect/Unprotect while requiring
    /// zero extra assembly references). Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal static class MangaCredentialStore
    {
        private static readonly object SyncRoot = new object();
        private static readonly byte[] EntropyBytes = Encoding.UTF8.GetBytes("HuahuaToolbox.AIManga.LocalAccount.v1");

        private const int CRYPTPROTECT_UI_FORBIDDEN = 0x1;

        [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
        private struct DATA_BLOB
        {
            public int cbData;
            public IntPtr pbData;
        }

        [DllImport("crypt32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
        private static extern bool CryptProtectData(
            ref DATA_BLOB pDataIn,
            string szDataDescr,
            ref DATA_BLOB pOptionalEntropy,
            IntPtr pvReserved,
            IntPtr pPromptStruct,
            int dwFlags,
            out DATA_BLOB pDataOut);

        [DllImport("crypt32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
        private static extern bool CryptUnprotectData(
            ref DATA_BLOB pDataIn,
            IntPtr ppszDataDescr,
            ref DATA_BLOB pOptionalEntropy,
            IntPtr pvReserved,
            IntPtr pPromptStruct,
            int dwFlags,
            out DATA_BLOB pDataOut);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern IntPtr LocalFree(IntPtr hMem);

        public static string RootDirectory
        {
            get
            {
                return Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolbox", "AIMangaWorkspace");
            }
        }

        public static string BrowserProfileDirectory
        {
            get { return Path.Combine(RootDirectory, "BrowserProfile"); }
        }

        public static string CredentialDirectory
        {
            get { return Path.Combine(RootDirectory, "LocalAccount"); }
        }

        private static string CredentialFile
        {
            get { return Path.Combine(CredentialDirectory, "credentials.dat"); }
        }

        public static MangaCredential Load(string service)
        {
            string target = service ?? "";
            lock (SyncRoot)
            {
                List<MangaCredential> all = LoadAllCore();
                for (int i = 0; i < all.Count; i++)
                {
                    if (string.Equals(all[i].Service, target, StringComparison.OrdinalIgnoreCase))
                    {
                        return all[i];
                    }
                }
            }
            return new MangaCredential { Service = target };
        }

        public static List<string> ListSavedServices()
        {
            var result = new List<string>();
            lock (SyncRoot)
            {
                List<MangaCredential> all = LoadAllCore();
                for (int i = 0; i < all.Count; i++)
                {
                    if (!string.IsNullOrWhiteSpace(all[i].Service) && !string.IsNullOrWhiteSpace(all[i].UserName))
                    {
                        result.Add(all[i].Service);
                    }
                }
            }
            return result;
        }

        public static void Save(string service, string userName, string password)
        {
            if (string.IsNullOrWhiteSpace(service))
            {
                throw new ArgumentException("请选择平台。", "service");
            }
            if (string.IsNullOrWhiteSpace(userName) || string.IsNullOrEmpty(password))
            {
                throw new ArgumentException("账号和密码都不能为空。");
            }

            lock (SyncRoot)
            {
                List<MangaCredential> all = LoadAllCore();
                for (int i = all.Count - 1; i >= 0; i--)
                {
                    if (string.Equals(all[i].Service, service, StringComparison.OrdinalIgnoreCase))
                    {
                        all.RemoveAt(i);
                    }
                }
                all.Add(new MangaCredential
                {
                    Service = service.Trim(),
                    UserName = userName.Trim(),
                    Password = password
                });
                WriteAllCore(all);
            }
        }

        public static void Clear(string service)
        {
            string target = service ?? "";
            lock (SyncRoot)
            {
                List<MangaCredential> all = LoadAllCore();
                for (int i = all.Count - 1; i >= 0; i--)
                {
                    if (string.Equals(all[i].Service, target, StringComparison.OrdinalIgnoreCase))
                    {
                        all.RemoveAt(i);
                    }
                }
                WriteAllCore(all);
            }
        }

        /// <summary>
        /// Builds the React/Vue controlled-input auto-fill JavaScript snippet for the target platform login page.
        /// Only fills username and password; never auto-clicks login.
        /// </summary>
        public static string BuildAutoFillScript(string userName, string password)
        {
            var serializer = new JavaScriptSerializer();
            string userJson = serializer.Serialize(userName ?? "");
            string passJson = serializer.Serialize(password ?? "");
            return @"(() => {
const user = " + userJson + @", pass = " + passJson + @";
const visible = el => el && !el.disabled && el.getClientRects().length > 0;
const setValue = (el, value) => {
  if (!el || !value || el.value) return;
  const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  const desc = Object.getOwnPropertyDescriptor(proto, 'value');
  const setter = desc ? desc.set : null;
  if (setter) setter.call(el, value); else el.value = value;
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
};
const fill = () => {
  const inputs = Array.prototype.slice.call(document.querySelectorAll('input')).filter(visible);
  const account = inputs.find(el => /email|text|tel/.test((el.type || '').toLowerCase()) && /account|user|email|phone|mobile|login|账号|邮箱|手机|用户名/i.test([el.name, el.id, el.placeholder, el.autocomplete, el.getAttribute('aria-label')].join(' ')))
    || inputs.find(el => /email|text|tel/.test((el.type || '').toLowerCase()));
  const pwd = inputs.find(el => (el.type || '').toLowerCase() === 'password');
  setValue(account, user);
  setValue(pwd, pass);
};
fill();
let count = 0;
const timer = setInterval(() => { fill(); if (++count >= 20) clearInterval(timer); }, 500);
})();";
        }

        private static List<MangaCredential> LoadAllCore()
        {
            try
            {
                if (!File.Exists(CredentialFile))
                {
                    return new List<MangaCredential>();
                }
                string encoded = File.ReadAllText(CredentialFile, Encoding.UTF8).Trim();
                if (string.IsNullOrEmpty(encoded))
                {
                    return new List<MangaCredential>();
                }
                byte[] encrypted = Convert.FromBase64String(encoded);
                byte[] plain = UnprotectDpapi(encrypted);
                if (plain == null || plain.Length == 0)
                {
                    return new List<MangaCredential>();
                }
                var serializer = new JavaScriptSerializer();
                List<MangaCredential> parsed = serializer.Deserialize<List<MangaCredential>>(Encoding.UTF8.GetString(plain));
                var clean = new List<MangaCredential>();
                if (parsed != null)
                {
                    for (int i = 0; i < parsed.Count; i++)
                    {
                        if (parsed[i] != null && !string.IsNullOrWhiteSpace(parsed[i].Service))
                        {
                            clean.Add(parsed[i]);
                        }
                    }
                }
                return clean;
            }
            catch
            {
                return new List<MangaCredential>();
            }
        }

        private static void WriteAllCore(List<MangaCredential> values)
        {
            Directory.CreateDirectory(CredentialDirectory);
            string pending = CredentialFile + ".pending";
            var serializer = new JavaScriptSerializer();
            byte[] plain = Encoding.UTF8.GetBytes(serializer.Serialize(values ?? new List<MangaCredential>()));
            byte[] encrypted = ProtectDpapi(plain);
            File.WriteAllText(pending, Convert.ToBase64String(encrypted), new UTF8Encoding(false));
            if (File.Exists(CredentialFile))
            {
                File.Replace(pending, CredentialFile, null);
            }
            else
            {
                File.Move(pending, CredentialFile);
            }
        }

        private static byte[] ProtectDpapi(byte[] plainBytes)
        {
            if (plainBytes == null || plainBytes.Length == 0) return new byte[0];
            DATA_BLOB inBlob = new DATA_BLOB();
            DATA_BLOB entropyBlob = new DATA_BLOB();
            DATA_BLOB outBlob = new DATA_BLOB();
            try
            {
                inBlob.cbData = plainBytes.Length;
                inBlob.pbData = Marshal.AllocHGlobal(plainBytes.Length);
                Marshal.Copy(plainBytes, 0, inBlob.pbData, plainBytes.Length);

                entropyBlob.cbData = EntropyBytes.Length;
                entropyBlob.pbData = Marshal.AllocHGlobal(EntropyBytes.Length);
                Marshal.Copy(EntropyBytes, 0, entropyBlob.pbData, EntropyBytes.Length);

                bool ok = CryptProtectData(
                    ref inBlob,
                    null,
                    ref entropyBlob,
                    IntPtr.Zero,
                    IntPtr.Zero,
                    CRYPTPROTECT_UI_FORBIDDEN,
                    out outBlob);
                if (!ok || outBlob.pbData == IntPtr.Zero || outBlob.cbData <= 0)
                {
                    throw new IOException("Windows DPAPI 加密失败，错误码：" + Marshal.GetLastWin32Error());
                }
                byte[] result = new byte[outBlob.cbData];
                Marshal.Copy(outBlob.pbData, result, 0, outBlob.cbData);
                return result;
            }
            finally
            {
                if (inBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(inBlob.pbData);
                if (entropyBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(entropyBlob.pbData);
                if (outBlob.pbData != IntPtr.Zero) LocalFree(outBlob.pbData);
            }
        }

        private static byte[] UnprotectDpapi(byte[] encryptedBytes)
        {
            if (encryptedBytes == null || encryptedBytes.Length == 0) return new byte[0];
            DATA_BLOB inBlob = new DATA_BLOB();
            DATA_BLOB entropyBlob = new DATA_BLOB();
            DATA_BLOB outBlob = new DATA_BLOB();
            try
            {
                inBlob.cbData = encryptedBytes.Length;
                inBlob.pbData = Marshal.AllocHGlobal(encryptedBytes.Length);
                Marshal.Copy(encryptedBytes, 0, inBlob.pbData, encryptedBytes.Length);

                entropyBlob.cbData = EntropyBytes.Length;
                entropyBlob.pbData = Marshal.AllocHGlobal(EntropyBytes.Length);
                Marshal.Copy(EntropyBytes, 0, entropyBlob.pbData, EntropyBytes.Length);

                bool ok = CryptUnprotectData(
                    ref inBlob,
                    IntPtr.Zero,
                    ref entropyBlob,
                    IntPtr.Zero,
                    IntPtr.Zero,
                    CRYPTPROTECT_UI_FORBIDDEN,
                    out outBlob);
                if (!ok || outBlob.pbData == IntPtr.Zero || outBlob.cbData <= 0)
                {
                    return new byte[0];
                }
                byte[] result = new byte[outBlob.cbData];
                Marshal.Copy(outBlob.pbData, result, 0, outBlob.cbData);
                return result;
            }
            finally
            {
                if (inBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(inBlob.pbData);
                if (entropyBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(entropyBlob.pbData);
                if (outBlob.pbData != IntPtr.Zero) LocalFree(outBlob.pbData);
            }
        }
    }
}
