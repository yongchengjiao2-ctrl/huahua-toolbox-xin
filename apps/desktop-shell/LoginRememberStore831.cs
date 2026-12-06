using System;
using System.Collections.Generic;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;

namespace HuahuaToolboxV6
{
    internal sealed class LoginRememberRecord831
    {
        public string Account { get; set; }
        public string Password { get; set; }
        public bool Remember { get; set; }
        public string UpdatedAt { get; set; }

        public LoginRememberRecord831()
        {
            Account = "";
            Password = "";
            Remember = false;
            UpdatedAt = "";
        }
    }

    /// <summary>
    /// DPAPI-encrypted 831 login credential store (CurrentUser scope via Win32 crypt32.dll CryptProtectData /
    /// CryptUnprotectData, avoiding extra assembly references) plus React/Vue controlled-input auto-fill bootstrapper.
    /// Strict C# 5.0 syntax for .NET Framework 4.8.
    /// </summary>
    internal static class LoginRememberStore831
    {
        private static readonly object SyncRoot = new object();
        private static readonly byte[] EntropyBytes = Encoding.UTF8.GetBytes("HuahuaToolbox.831Login.DPAPI.v1");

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

        public static string GetStoreFilePath()
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string legacyDir = Path.Combine(localApp, "HuahuaToolbox");
            try { Directory.CreateDirectory(legacyDir); } catch { }
            return Path.Combine(legacyDir, "831-login-remember.dpapi");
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
                    "Huahua831Login",
                    ref entropyBlob,
                    IntPtr.Zero,
                    IntPtr.Zero,
                    CRYPTPROTECT_UI_FORBIDDEN,
                    out outBlob);
                if (!ok || outBlob.pbData == IntPtr.Zero || outBlob.cbData <= 0)
                {
                    throw new InvalidOperationException("DPAPI CryptProtectData failed: " + Marshal.GetLastWin32Error());
                }
                byte[] cipher = new byte[outBlob.cbData];
                Marshal.Copy(outBlob.pbData, cipher, 0, outBlob.cbData);
                return cipher;
            }
            finally
            {
                if (inBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(inBlob.pbData);
                if (entropyBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(entropyBlob.pbData);
                if (outBlob.pbData != IntPtr.Zero) LocalFree(outBlob.pbData);
            }
        }

        private static byte[] UnprotectDpapi(byte[] cipherBytes)
        {
            if (cipherBytes == null || cipherBytes.Length == 0) return new byte[0];
            DATA_BLOB inBlob = new DATA_BLOB();
            DATA_BLOB entropyBlob = new DATA_BLOB();
            DATA_BLOB outBlob = new DATA_BLOB();
            try
            {
                inBlob.cbData = cipherBytes.Length;
                inBlob.pbData = Marshal.AllocHGlobal(cipherBytes.Length);
                Marshal.Copy(cipherBytes, 0, inBlob.pbData, cipherBytes.Length);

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
                    return null;
                }
                byte[] plain = new byte[outBlob.cbData];
                Marshal.Copy(outBlob.pbData, plain, 0, outBlob.cbData);
                return plain;
            }
            finally
            {
                if (inBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(inBlob.pbData);
                if (entropyBlob.pbData != IntPtr.Zero) Marshal.FreeHGlobal(entropyBlob.pbData);
                if (outBlob.pbData != IntPtr.Zero) LocalFree(outBlob.pbData);
            }
        }

        public static LoginRememberRecord831 Load()
        {
            lock (SyncRoot)
            {
                try
                {
                    string path = GetStoreFilePath();
                    if (!File.Exists(path)) return new LoginRememberRecord831();
                    byte[] cipher = File.ReadAllBytes(path);
                    if (cipher == null || cipher.Length == 0) return new LoginRememberRecord831();
                    byte[] plain = UnprotectDpapi(cipher);
                    if (plain == null || plain.Length == 0) return new LoginRememberRecord831();
                    string json = Encoding.UTF8.GetString(plain);
                    Dictionary<string, object> dict = JsonHelper.ParseObject(json);
                    if (dict == null) return new LoginRememberRecord831();
                    return new LoginRememberRecord831
                    {
                        Account = JsonHelper.GetString(dict, "account", ""),
                        Password = JsonHelper.GetString(dict, "password", ""),
                        Remember = JsonHelper.GetBool(dict, "remember", false),
                        UpdatedAt = JsonHelper.GetString(dict, "updatedAt", "")
                    };
                }
                catch
                {
                    return new LoginRememberRecord831();
                }
            }
        }

        public static void SaveLogin(string account, string password, bool remember)
        {
            lock (SyncRoot)
            {
                try
                {
                    string cleanAccount = (account ?? "").Trim();
                    string cleanPassword = remember ? (password ?? "") : "";
                    if (string.IsNullOrEmpty(cleanAccount) && string.IsNullOrEmpty(cleanPassword))
                    {
                        Clear();
                        return;
                    }
                    var map = new Dictionary<string, object>();
                    map["account"] = cleanAccount;
                    map["password"] = cleanPassword;
                    map["remember"] = remember;
                    map["updatedAt"] = DateTime.UtcNow.ToString("o");
                    WriteEncrypted(map);
                }
                catch
                {
                    // Do not interrupt browser workflow on local DPAPI IO errors
                }
            }
        }

        public static void SaveAccount(string account)
        {
            lock (SyncRoot)
            {
                try
                {
                    string cleanAccount = (account ?? "").Trim();
                    if (string.IsNullOrEmpty(cleanAccount)) return;
                    LoginRememberRecord831 existing = Load();
                    var map = new Dictionary<string, object>();
                    map["account"] = cleanAccount;
                    map["password"] = string.Equals(existing.Account, cleanAccount, StringComparison.Ordinal) && existing.Remember
                        ? existing.Password
                        : "";
                    map["remember"] = string.Equals(existing.Account, cleanAccount, StringComparison.Ordinal) && existing.Remember;
                    map["updatedAt"] = DateTime.UtcNow.ToString("o");
                    WriteEncrypted(map);
                }
                catch
                {
                }
            }
        }

        public static void Clear()
        {
            lock (SyncRoot)
            {
                try
                {
                    string path = GetStoreFilePath();
                    if (File.Exists(path)) File.Delete(path);
                }
                catch
                {
                }
            }
        }

        private static void WriteEncrypted(Dictionary<string, object> map)
        {
            string path = GetStoreFilePath();
            string dir = Path.GetDirectoryName(path);
            if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
            byte[] plain = Encoding.UTF8.GetBytes(JsonHelper.Serialize(map));
            byte[] cipher = ProtectDpapi(plain);
            string tmp = path + "." + Guid.NewGuid().ToString("N").Substring(0, 6) + ".tmp";
            File.WriteAllBytes(tmp, cipher);
            if (File.Exists(path))
            {
                try
                {
                    File.Replace(tmp, path, null);
                    return;
                }
                catch
                {
                    try { File.Delete(path); } catch { }
                }
            }
            File.Move(tmp, path);
        }

        /// <summary>
        /// Generates a bootstrap JS script for 831xz.com login pages that:
        /// 1. Auto-fills remembered account/password into React/Vue/NaiveUI controlled inputs;
        /// 2. Injects a subtle "记住831账密(本机DPAPI加密)" bar and persists via SAVE_831_LOGIN / SAVE_831_ACCOUNT / CLEAR_831_LOGIN.
        /// </summary>
        public static string BuildAutoFillBootstrapScript(LoginRememberRecord831 saved)
        {
            LoginRememberRecord831 rec = saved ?? new LoginRememberRecord831();
            var payload = new Dictionary<string, object>();
            payload["account"] = rec.Account ?? "";
            payload["password"] = rec.Remember ? (rec.Password ?? "") : "";
            payload["remember"] = rec.Remember;
            string jsonData = JsonHelper.Serialize(payload);

            var sb = new StringBuilder();
            sb.AppendLine("(function(){");
            sb.AppendLine("  'use strict';");
            sb.AppendLine("  if (window.__huahua831LoginBridge) return;");
            sb.AppendLine("  if (!/(^|\\.)831xz\\.com$/i.test(location.hostname)) return;");
            sb.AppendLine("  window.__huahua831LoginBridge = true;");
            sb.AppendLine("  var SAVED = " + jsonData + ";");
            sb.AppendLine("  var filledOnce = false;");
            sb.AppendLine("  var rememberChecked = !!SAVED.remember || !SAVED.account;");
            sb.AppendLine("  function postHost(msg) {");
            sb.AppendLine("    try { if (window.chrome && window.chrome.webview) window.chrome.webview.postMessage(msg); } catch (_) {}");
            sb.AppendLine("  }");
            sb.AppendLine("  function setNativeValue(input, val) {");
            sb.AppendLine("    if (!input || val == null) return;");
            sb.AppendLine("    var proto = window.HTMLInputElement && window.HTMLInputElement.prototype;");
            sb.AppendLine("    var desc = proto && Object.getOwnPropertyDescriptor(proto, 'value');");
            sb.AppendLine("    if (desc && desc.set) desc.set.call(input, val); else input.value = val;");
            sb.AppendLine("    input.dispatchEvent(new Event('input', { bubbles: true }));");
            sb.AppendLine("    input.dispatchEvent(new Event('change', { bubbles: true }));");
            sb.AppendLine("  }");
            sb.AppendLine("  function findLoginInputs() {");
            sb.AppendLine("    var pw = document.querySelector('input[type=\"password\"]');");
            sb.AppendLine("    if (!pw) return null;");
            sb.AppendLine("    var form = pw.closest('form') || pw.parentElement && pw.parentElement.parentElement && pw.parentElement.parentElement.parentElement || document;");
            sb.AppendLine("    var inputs = Array.prototype.slice.call(form.querySelectorAll('input'));");
            sb.AppendLine("    var acc = null;");
            sb.AppendLine("    for (var i = 0; i < inputs.length; i++) {");
            sb.AppendLine("      var el = inputs[i];");
            sb.AppendLine("      if (el === pw) break;");
            sb.AppendLine("      var t = (el.type || 'text').toLowerCase();");
            sb.AppendLine("      if (t === 'text' || t === 'tel' || t === 'email') acc = el;");
            sb.AppendLine("    }");
            sb.AppendLine("    return { acc: acc, pw: pw, form: form };");
            sb.AppendLine("  }");
            sb.AppendLine("  function mountRememberToggle(pair) {");
            sb.AppendLine("    if (!pair || !pair.pw || document.getElementById('huahua-831-remember-bar')) return;");
            sb.AppendLine("    var host = pair.pw.closest('.n-form-item') || pair.pw.parentElement;");
            sb.AppendLine("    if (!host || !host.parentElement) return;");
            sb.AppendLine("    var bar = document.createElement('div');");
            sb.AppendLine("    bar.id = 'huahua-831-remember-bar';");
            sb.AppendLine("    bar.style.cssText = 'display:flex;align-items:center;justify-content:space-between;gap:8px;margin:6px 0 10px;padding:6px 10px;border-radius:8px;background:#eef8f2;border:1px solid #cce7d6;font-size:12px;color:#1e5638;';");
            sb.AppendLine("    var lbl = document.createElement('label');");
            sb.AppendLine("    lbl.style.cssText = 'display:inline-flex;align-items:center;gap:6px;cursor:pointer;user-select:none;';");
            sb.AppendLine("    var cb = document.createElement('input');");
            sb.AppendLine("    cb.type = 'checkbox'; cb.checked = rememberChecked;");
            sb.AppendLine("    cb.onchange = function() { rememberChecked = cb.checked; if (!cb.checked) postHost({ type: 'CLEAR_831_LOGIN' }); };");
            sb.AppendLine("    lbl.appendChild(cb);");
            sb.AppendLine("    lbl.appendChild(document.createTextNode('花花安全记住 831 账密（Windows DPAPI 本机加密）'));");
            sb.AppendLine("    var clr = document.createElement('button');");
            sb.AppendLine("    clr.type = 'button'; clr.textContent = '清除记忆';");
            sb.AppendLine("    clr.style.cssText = 'border:1px solid #c3dccd;background:#fff;color:#4a6b59;border-radius:5px;padding:2px 8px;font-size:11px;cursor:pointer;';");
            sb.AppendLine("    clr.onclick = function() { SAVED = { account: '', password: '', remember: false }; cb.checked = false; rememberChecked = false; postHost({ type: 'CLEAR_831_LOGIN' }); };");
            sb.AppendLine("    bar.appendChild(lbl); bar.appendChild(clr);");
            sb.AppendLine("    host.parentElement.insertBefore(bar, host.nextSibling);");
            sb.AppendLine("  }");
            sb.AppendLine("  function bindCapture(pair) {");
            sb.AppendLine("    if (!pair || !pair.pw || pair.pw.dataset.huahuaBound) return;");
            sb.AppendLine("    pair.pw.dataset.huahuaBound = '1';");
            sb.AppendLine("    function saveNow() {");
            sb.AppendLine("      var a = pair.acc ? String(pair.acc.value || '').trim() : '';");
            sb.AppendLine("      var p = String(pair.pw.value || '');");
            sb.AppendLine("      if (!a) return;");
            sb.AppendLine("      if (rememberChecked && p) postHost({ type: 'SAVE_831_LOGIN', account: a, password: p, remember: true });");
            sb.AppendLine("      else postHost({ type: 'SAVE_831_ACCOUNT', account: a });");
            sb.AppendLine("    }");
            sb.AppendLine("    if (pair.form && pair.form.addEventListener) pair.form.addEventListener('submit', saveNow, true);");
            sb.AppendLine("    document.addEventListener('click', function(ev) {");
            sb.AppendLine("      var btn = ev.target && ev.target.closest ? ev.target.closest('button,[role=\"button\"]') : null;");
            sb.AppendLine("      if (btn && /登\\s*录|Sign\\s*In/i.test(btn.textContent || '')) saveNow();");
            sb.AppendLine("    }, true);");
            sb.AppendLine("    pair.pw.addEventListener('keydown', function(ev) { if (ev.key === 'Enter') saveNow(); }, true);");
            sb.AppendLine("  }");
            sb.AppendLine("  function tryFill() {");
            sb.AppendLine("    var pair = findLoginInputs();");
            sb.AppendLine("    if (!pair) return;");
            sb.AppendLine("    mountRememberToggle(pair);");
            sb.AppendLine("    bindCapture(pair);");
            sb.AppendLine("    if (filledOnce) return;");
            sb.AppendLine("    var didFill = false;");
            sb.AppendLine("    if (SAVED.account && pair.acc && !pair.acc.value) { setNativeValue(pair.acc, SAVED.account); didFill = true; }");
            sb.AppendLine("    if (SAVED.remember && SAVED.password && pair.pw && !pair.pw.value) { setNativeValue(pair.pw, SAVED.password); didFill = true; }");
            sb.AppendLine("    if (didFill) filledOnce = true;");
            sb.AppendLine("  }");
            sb.AppendLine("  var observer = new MutationObserver(function() { tryFill(); });");
            sb.AppendLine("  function start() {");
            sb.AppendLine("    tryFill();");
            sb.AppendLine("    if (document.body) observer.observe(document.body, { childList: true, subtree: true });");
            sb.AppendLine("    setInterval(tryFill, 1200);");
            sb.AppendLine("  }");
            sb.AppendLine("  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start, { once: true }); else start();");
            sb.AppendLine("})();");
            return sb.ToString();
        }
    }
}
