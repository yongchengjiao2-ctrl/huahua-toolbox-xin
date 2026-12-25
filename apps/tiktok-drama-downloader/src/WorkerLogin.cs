using System;
using System.Collections.Generic;
using System.Linq;

namespace TikTokDramaDownloader
{
    /// <summary>
    /// 工具箱后台模式的登录与失败判断。只有纯计算，不碰浏览器，
    /// 测试在 scripts/platform-login-test。
    /// </summary>
    internal static class WorkerFail
    {
        // 与 services/core-engine 的 video_login.go 一致，给用户看的文案由那边统一生成
        public const string LoginRequired = "login_required";
        public const string LoginExpired = "login_expired";
        public const string LoginApply = "login_apply";
        public const string Region = "region";
        public const string Locked = "locked";
        public const string Unavailable = "unavailable";
        public const string Timeout = "timeout";
    }

    internal sealed class WorkerFailureException : InvalidOperationException
    {
        public readonly string Code;
        /// <summary>再重试也不会变的失败，不必跑完剩下的自愈轮次。</summary>
        public bool IsFinal { get { return Code != WorkerFail.Timeout; } }
        public WorkerFailureException(string code, string message) : base(message) { Code = code; }
    }

    internal static class WorkerLogin
    {
        private static readonly string[] SessionNames = { "sessionid", "sessionid_ss" };

        public static bool IsSessionCookie(string name) { return SessionNames.Contains(name); }

        private static HashSet<string> Sessions(IEnumerable<KeyValuePair<string, string>> cookies)
        {
            return new HashSet<string>(cookies
                .Where(c => IsSessionCookie(c.Key) && !string.IsNullOrWhiteSpace(c.Value))
                .Select(c => c.Key + "=" + c.Value), StringComparer.Ordinal);
        }

        public static bool HasSession(IEnumerable<KeyValuePair<string, string>> cookies)
        {
            return Sessions(cookies).Count > 0;
        }

        /// <summary>浏览器里已经是同一个登录时不再删写，避免页面正开着时短暂掉登录。</summary>
        public static bool SameSession(IEnumerable<KeyValuePair<string, string>> saved, IEnumerable<KeyValuePair<string, string>> browser)
        {
            var want = Sessions(saved);
            return want.Count > 0 && want.SetEquals(Sessions(browser));
        }
    }

    /// <summary>页面探测脚本看到的拦截情况。</summary>
    internal sealed class PageGate
    {
        public bool Login, Unlock, Region, Unavailable;
        /// <summary>页面自己认为是否已登录；null 表示看不出来。</summary>
        public bool? PageLoggedIn;
        /// <summary>这一次页面加载的标记，刷新后会变。</summary>
        public double Page;
        public bool Any { get { return Login || Unlock || Region || Unavailable; } }
    }

    internal enum GateStep { Wait, Reload, Fail }

    /// <summary>
    /// 弹层持续出现才算被拦：先刷新页面一次，仍被拦才给出具体原因。
    /// 刚打开页面时登录弹层可能一闪而过，不能当成没登录。
    /// </summary>
    internal sealed class GateTracker
    {
        public const long SettleMs = 2500;
        public const long SlowLoadMs = 15000;
        private long _since = -1, _reloadedAt;
        private bool _reloaded;
        private double _oldPage;
        public string FailCode { get; private set; }

        /// <param name="sentSession">工具箱给了有效的登录凭证</param>
        /// <param name="applied">写入后曾在浏览器里读到它</param>
        /// <param name="present">现在浏览器里还有它（平台会清掉不认的凭证）</param>
        public GateStep Next(PageGate gate, long nowMs, bool sentSession, bool applied, bool present)
        {
            string code = Classify(gate, sentSession, applied, present);
            if (code == null) { _since = -1; return GateStep.Wait; }
            // 代理慢时刷新后旧页面还会停留一阵，不能拿旧页面下结论
            if (_reloaded && gate.Page == _oldPage && nowMs - _reloadedAt < SlowLoadMs) return GateStep.Wait;
            if (_since < 0) _since = nowMs;
            if (nowMs - _since < SettleMs) return GateStep.Wait;
            if (!_reloaded)
            {
                _reloaded = true;
                _reloadedAt = nowMs;
                _oldPage = gate.Page;
                _since = -1;
                return GateStep.Reload;
            }
            FailCode = code;
            return GateStep.Fail;
        }

        /// <summary>被什么拦住；没被拦或像是误判时返回 null，继续等播放器。</summary>
        public static string Classify(PageGate gate, bool sentSession, bool applied, bool present)
        {
            if (gate == null || !gate.Any) return null;
            if (gate.Region) return WorkerFail.Region;
            if (gate.Unavailable) return WorkerFail.Unavailable;
            if (!sentSession) return WorkerFail.LoginRequired;
            if (!present) return applied ? WorkerFail.LoginExpired : WorkerFail.LoginApply;
            if (gate.PageLoggedIn == false) return WorkerFail.LoginExpired;
            if (gate.Unlock) return WorkerFail.Locked;
            return gate.PageLoggedIn == true ? null : WorkerFail.LoginExpired;
        }
    }
}
