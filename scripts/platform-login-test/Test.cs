using System;
using System.Collections.Generic;
using System.Linq;
using HuahuaToolboxV6;
using TikTokDramaDownloader;

int bad = 0, count = 0;
void Check(string name, object got, object want)
{
    count++;
    if (Equals(got, want)) return;
    bad++;
    Console.WriteLine($"失败 {name}：得到 {got ?? "null"}，应为 {want ?? "null"}");
}
static Dictionary<string, object> C(string name, string value, double expires = 0) =>
    new() { ["name"] = name, ["value"] = value, ["expires"] = expires };
static KeyValuePair<string, string> P(string name, string value) => new(name, value);
string State(string platform, params Dictionary<string, object>[] cookies) => PlatformLoginRules.State(platform, cookies, 1000);

// 登录窗口
Check("只有访客 cookie", State("tiktok", C("ttwid", "v"), C("msToken", "v")), "missing");
Check("空凭证", State("tiktok", C("sessionid", " ")), "missing");
Check("过期凭证", State("tiktok", C("sessionid", "v", 999)), "expired");
Check("会话级凭证", State("tiktok", C("sessionid", "v")), "valid");
Check("另一个凭证有效", State("tiktok", C("sessionid", "v", 1), C("sessionid_ss", "v", 2000)), "valid");
Check("抖音", State("douyin", C("sessionid", "v", 2000)), "valid");
Check("B 站访客", State("bilibili", C("buvid3", "v")), "missing");
Check("B 站登录", State("bilibili", C("SESSDATA", "v")), "valid");
Check("小红书", State("xiaohongshu", C("web_session", "v")), "valid");
Check("小红书不自动关窗", PlatformLoginRules.CanAutoFinish("xiaohongshu"), false);
Check("红果不强制登录", PlatformLoginRules.SessionRequired("hongguo"), false);
Check("凭证没变", PlatformLoginRules.Fingerprint("tiktok", new[] { C("a", "1"), C("sessionid", "x") }) == PlatformLoginRules.Fingerprint("tiktok", new[] { C("sessionid", "x"), C("a", "2") }), true);
Check("凭证换新", PlatformLoginRules.Fingerprint("tiktok", new[] { C("sessionid", "x") }) == PlatformLoginRules.Fingerprint("tiktok", new[] { C("sessionid", "y") }), false);

static string Proxy(string address) => PlatformLoginRules.TryProxyAddress(address, out var proxy) ? proxy : "invalid";
Check("未设代理保持系统网络", Proxy(""), "");
Check("HTTP 默认端口", Proxy("127.0.0.1:80"), "http://127.0.0.1:80");
Check("明确的 SOCKS5", Proxy("socks5://localhost:1080/"), "socks5://localhost:1080");
Check("IPv6 地址", Proxy("http://[::1]:7890"), "http://[::1]:7890");
Check("无端口", Proxy("http://localhost"), "invalid");
Check("不能带账号", Proxy("socks5://x:y@localhost:8080"), "invalid");
Check("不能带路径", Proxy("http://localhost:8080/conf"), "invalid");
Check("不接收额外参数", Proxy("http://localhost:8080 --test"), "invalid");
Check("无效端口", Proxy("127.0.0.1:70000"), "invalid");
Check("不能拼接第二个地址", Proxy("a:81,b:82"), "invalid");
Check("支持登录中间页", PlatformLoginRules.AllowLoginNavigation("about:blank"), true);
Check("支持第三方验证页", PlatformLoginRules.AllowLoginNavigation("https://accounts.example.org/verify"), true);
Check("不加载本地文件", PlatformLoginRules.AllowLoginNavigation("file:///C:/test"), false);
Check("拒绝明文导航", PlatformLoginRules.AllowLoginNavigation("http://example.org/"), false);

// 写入核对
Check("同一登录不重写", WorkerLogin.SameSession(new[] { P("sessionid", "x"), P("a", "1") }, new[] { P("sessionid", "x"), P("b", "2") }), true);
Check("换了账号要重写", WorkerLogin.SameSession(new[] { P("sessionid", "y") }, new[] { P("sessionid", "x") }), false);
Check("都没登录不算同一登录", WorkerLogin.SameSession(new[] { P("a", "1") }, new[] { P("a", "1") }), false);
Check("旧凭证残留要重写", WorkerLogin.SameSession(new[] { P("sessionid", "x") }, new[] { P("sessionid", "x"), P("sessionid", "old") }), false);

// 失败分类
string Kind(PageGate g, bool sent = true, bool applied = true, bool present = true) => GateTracker.Classify(g, sent, applied, present);
Check("没被拦", Kind(new PageGate()), null);
Check("没登录", Kind(new PageGate { Login = true }, false, false, false), "login_required");
Check("没登录时看到解锁", Kind(new PageGate { Unlock = true }, false, false, false), "login_required");
Check("没写进去", Kind(new PageGate { Login = true }, true, false, false), "login_apply");
Check("平台清掉了凭证", Kind(new PageGate { Login = true }, true, true, false), "login_expired");
Check("页面不认这个登录", Kind(new PageGate { Login = true, PageLoggedIn = false }), "login_expired");
Check("已登录，需要解锁", Kind(new PageGate { Unlock = true, PageLoggedIn = true }), "locked");
Check("看不出登录状态，需要解锁", Kind(new PageGate { Unlock = true }), "locked");
Check("已登录却有登录提示，按误判处理", Kind(new PageGate { Login = true, PageLoggedIn = true }), null);
Check("地区优先于登录", Kind(new PageGate { Login = true, Region = true }, false), "region");
Check("不可用", Kind(new PageGate { Unavailable = true }), "unavailable");

// 先刷新，仍被拦才报错
GateStep Step(GateTracker t, long ms, PageGate g) => t.Next(g, ms, false, false, false);
PageGate Gate(double page) => new() { Login = true, Page = page };
var flash = new GateTracker();
Check("弹层刚出现", Step(flash, 0, Gate(1)), GateStep.Wait);
Check("弹层消失", Step(flash, 1000, new PageGate { Page = 1 }), GateStep.Wait);
Check("再次出现重新计时", Step(flash, 3000, Gate(1)), GateStep.Wait);
var t = new GateTracker();
Step(t, 0, Gate(1));
Check("持续被拦先刷新", Step(t, 2500, Gate(1)), GateStep.Reload);
Check("旧页面还没换掉", Step(t, 9000, Gate(1)), GateStep.Wait);
Check("新页面开始计时", Step(t, 10000, Gate(2)), GateStep.Wait);
Check("新页面仍被拦", Step(t, 12500, Gate(2)), GateStep.Fail);
Check("失败原因", t.FailCode, "login_required");
Check("超时继续自愈", new WorkerFailureException(WorkerFail.Timeout, "").IsFinal, false);

Console.WriteLine(bad == 0 ? $"全部通过，共 {count} 项" : $"{bad}/{count} 项失败");
return bad == 0 ? 0 : 1;
