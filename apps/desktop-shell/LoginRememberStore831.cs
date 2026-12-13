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

        internal static byte[] ProtectDpapi(byte[] plainBytes)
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

        internal static byte[] UnprotectDpapi(byte[] cipherBytes)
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
        /// Generates a bootstrap JS script for w2.831xz.com login pages that:
        /// 1. Automatically captures and DPAPI-encrypts account/password whenever a login form/button is submitted;
        /// 2. On subsequent loads, auto-fills saved credentials into React/Vue/NaiveUI inputs and triggers auto-login seamlessly.
        /// </summary>
        public static string BuildAutoFillBootstrapScript(LoginRememberRecord831 saved)
        {
            LoginRememberRecord831 rec = saved ?? new LoginRememberRecord831();
            var payload = new Dictionary<string, object>();
            payload["account"] = rec.Account ?? "";
            payload["password"] = !string.IsNullOrEmpty(rec.Password) ? rec.Password : "";
            payload["remember"] = !string.IsNullOrEmpty(rec.Password) || rec.Remember;
            string jsonData = JsonHelper.Serialize(payload);

            var sb = new StringBuilder();
            sb.AppendLine("(function(){");
            sb.AppendLine("  'use strict';");
            sb.AppendLine("  if (window.__huahua831LoginBridge) return;");
            sb.AppendLine("  if (!/(^|\\.)831xz\\.com$/i.test(location.hostname)) return;");
            sb.AppendLine("  window.__huahua831LoginBridge = true;");
            sb.AppendLine("  var SAVED = " + jsonData + ";");
            sb.AppendLine("  var filledOnce = false;");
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
            sb.AppendLine("    if (!pw || pw.offsetParent === null && (!pw.getClientRects || pw.getClientRects().length === 0)) return null;");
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
            sb.AppendLine("  function findLoginButton(pair) {");
            sb.AppendLine("    if (!pair) return null;");
            sb.AppendLine("    var scope = pair.form || document;");
            sb.AppendLine("    var btns = Array.prototype.slice.call(scope.querySelectorAll('button,[role=\"button\"],input[type=\"submit\"]'));");
            sb.AppendLine("    for (var i = 0; i < btns.length; i++) {");
            sb.AppendLine("      var b = btns[i];");
            sb.AppendLine("      var txt = String(b.textContent || b.value || '').trim();");
            sb.AppendLine("      if (/^(立即)?登\\s*录$|^Sign\\s*In$|^Login$/i.test(txt)) return b;");
            sb.AppendLine("    }");
            sb.AppendLine("    for (var j = 0; j < btns.length; j++) {");
            sb.AppendLine("      var b2 = btns[j];");
            sb.AppendLine("      var txt2 = String(b2.textContent || b2.value || '');");
            sb.AppendLine("      if (/登\\s*录|Sign\\s*In/i.test(txt2) && !/注册|忘记|找回|退出/i.test(txt2)) return b2;");
            sb.AppendLine("    }");
            sb.AppendLine("    return scope.querySelector ? scope.querySelector('button[type=\"submit\"],input[type=\"submit\"]') : null;");
            sb.AppendLine("  }");
            sb.AppendLine("  function bindCapture(pair) {");
            sb.AppendLine("    if (!pair || !pair.pw || pair.pw.dataset.huahuaBound) return;");
            sb.AppendLine("    pair.pw.dataset.huahuaBound = '1';");
            sb.AppendLine("    function saveNow() {");
            sb.AppendLine("      var a = pair.acc ? String(pair.acc.value || '').trim() : '';");
            sb.AppendLine("      var p = String(pair.pw.value || '');");
            sb.AppendLine("      if (!a) return;");
            sb.AppendLine("      if (p) {");
            sb.AppendLine("        SAVED = { account: a, password: p, remember: true };");
            sb.AppendLine("        postHost({ type: 'SAVE_831_LOGIN', account: a, password: p, remember: true });");
            sb.AppendLine("      } else {");
            sb.AppendLine("        postHost({ type: 'SAVE_831_ACCOUNT', account: a });");
            sb.AppendLine("      }");
            sb.AppendLine("    }");
            sb.AppendLine("    if (pair.form && pair.form.addEventListener) pair.form.addEventListener('submit', saveNow, true);");
            sb.AppendLine("    document.addEventListener('click', function(ev) {");
            sb.AppendLine("      var btn = ev.target && ev.target.closest ? ev.target.closest('button,[role=\"button\"],input[type=\"submit\"]') : null;");
            sb.AppendLine("      if (btn && (/登\\s*录|Sign\\s*In|Login/i.test(btn.textContent || btn.value || '') || btn.type === 'submit')) saveNow();");
            sb.AppendLine("    }, true);");
            sb.AppendLine("    pair.pw.addEventListener('keydown', function(ev) { if (ev.key === 'Enter') saveNow(); }, true);");
            sb.AppendLine("    pair.pw.addEventListener('change', function() { if (pair.acc && pair.acc.value && pair.pw.value) saveNow(); }, true);");
            sb.AppendLine("  }");
            sb.AppendLine("  function tryFillAndAutoLogin() {");
            sb.AppendLine("    var pair = findLoginInputs();");
            sb.AppendLine("    if (!pair) return;");
            sb.AppendLine("    bindCapture(pair);");
            sb.AppendLine("    if (filledOnce) return;");
            sb.AppendLine("    var hasAcc = !!(SAVED.account && pair.acc);");
            sb.AppendLine("    var hasPw = !!(SAVED.password && pair.pw);");
            sb.AppendLine("    var didFill = false;");
            sb.AppendLine("    if (hasAcc && !pair.acc.value) { setNativeValue(pair.acc, SAVED.account); didFill = true; }");
            sb.AppendLine("    if (hasPw && !pair.pw.value) { setNativeValue(pair.pw, SAVED.password); didFill = true; }");
            sb.AppendLine("    if (didFill || (hasAcc && hasPw)) {");
            sb.AppendLine("      filledOnce = true;");
            sb.AppendLine("      if (hasAcc && hasPw) {");
            sb.AppendLine("        var guardKey = '__hh831_autologin_' + String(SAVED.account);");
            sb.AppendLine("        var alreadyTried = false;");
            sb.AppendLine("        try { alreadyTried = sessionStorage.getItem(guardKey) === '1'; } catch (_) {}");
            sb.AppendLine("        if (!alreadyTried) {");
            sb.AppendLine("          try { sessionStorage.setItem(guardKey, '1'); } catch (_) {}");
            sb.AppendLine("          setTimeout(function() {");
            sb.AppendLine("            var curPair = findLoginInputs() || pair;");
            sb.AppendLine("            if (curPair.acc && !curPair.acc.value) setNativeValue(curPair.acc, SAVED.account);");
            sb.AppendLine("            if (curPair.pw && !curPair.pw.value) setNativeValue(curPair.pw, SAVED.password);");
            sb.AppendLine("            var btn = findLoginButton(curPair);");
            sb.AppendLine("            if (btn && typeof btn.click === 'function') { btn.click(); }");
            sb.AppendLine("            else if (curPair.form && typeof curPair.form.requestSubmit === 'function') { curPair.form.requestSubmit(); }");
            sb.AppendLine("          }, 260);");
            sb.AppendLine("        }");
            sb.AppendLine("      }");
            sb.AppendLine("    }");
            sb.AppendLine("  }");
            sb.AppendLine("  var observer = new MutationObserver(function() { tryFillAndAutoLogin(); });");
            sb.AppendLine("  function start() {");
            sb.AppendLine("    tryFillAndAutoLogin();");
            sb.AppendLine("    if (document.body) observer.observe(document.body, { childList: true, subtree: true });");
            sb.AppendLine("    setInterval(tryFillAndAutoLogin, 1200);");
            sb.AppendLine("  }");
            sb.AppendLine("  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start, { once: true }); else start();");
            sb.AppendLine("})();");
            return sb.ToString();
        }
    }
}
