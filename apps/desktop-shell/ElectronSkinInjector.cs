using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Net.WebSockets;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// 给内嵌的第三方 Electron 客户端（全能短剧视频下载器）套上花花暖白外观。
    /// 启动时附加仅监听本机回环地址的 --remote-debugging-port，再通过 Chrome DevTools 协议注入样式：
    /// 浅色模式下把原深色界面整体反相为暖白（图片 / 视频 / 内嵌网页再反相回原色），深色模式下保持原样。
    /// 任何一步失败都只是保持原外观，不影响下载器本身。
    /// </summary>
    internal static class ElectronSkinInjector
    {
        private const string StyleId = "huahua-warm-skin";

        private const string LightCss =
            "html{filter:invert(1) hue-rotate(180deg) sepia(.32) saturate(1.15)!important;background:#14100a!important}" +
            "img,video,canvas,picture,svg image,webview,iframe,[style*='background-image']{filter:invert(1) hue-rotate(180deg)!important}" +
            "::-webkit-scrollbar{width:8px;height:8px}::-webkit-scrollbar-thumb{background:rgba(120,110,100,.45);border-radius:8px}";

        public static int PickFreePort()
        {
            var listener = new TcpListener(IPAddress.Loopback, 0);
            try
            {
                listener.Start();
                return ((IPEndPoint)listener.LocalEndpoint).Port;
            }
            finally
            {
                listener.Stop();
            }
        }

        public static string DebugArguments(int port)
        {
            return "--remote-debugging-address=127.0.0.1 --remote-debugging-port=" + port.ToString();
        }

        /// <summary>注入或移除暖白皮肤；会在页面重新加载后自动保持。</summary>
        public static Task ApplyAsync(int port, bool dark)
        {
            if (port <= 0) return Task.FromResult(0);
            return Task.Run(async delegate
            {
                for (int attempt = 0; attempt < 20; attempt++)
                {
                    try
                    {
                        List<string> targets = ListPageTargets(port);
                        if (targets.Count > 0)
                        {
                            foreach (string wsUrl in targets)
                            {
                                await InjectAsync(wsUrl, dark).ConfigureAwait(false);
                            }
                            return;
                        }
                    }
                    catch
                    {
                        /* 下载器还在启动，稍后重试 */
                    }
                    await Task.Delay(500).ConfigureAwait(false);
                }
            });
        }

        private static List<string> ListPageTargets(int port)
        {
            var result = new List<string>();
            var req = (HttpWebRequest)WebRequest.Create("http://127.0.0.1:" + port.ToString() + "/json/list");
            req.Timeout = 1500;
            req.Proxy = null;
            string body;
            using (var resp = (HttpWebResponse)req.GetResponse())
            using (var reader = new StreamReader(resp.GetResponseStream(), Encoding.UTF8))
            {
                body = reader.ReadToEnd();
            }
            var list = new JavaScriptSerializer().DeserializeObject(body) as object[];
            if (list == null) return result;
            foreach (object item in list)
            {
                var dict = item as IDictionary;
                if (dict == null) continue;
                string type = Convert.ToString(dict["type"]);
                string ws = dict.Contains("webSocketDebuggerUrl") ? Convert.ToString(dict["webSocketDebuggerUrl"]) : "";
                if (string.Equals(type, "page", StringComparison.OrdinalIgnoreCase) && !string.IsNullOrEmpty(ws))
                {
                    result.Add(ws);
                }
            }
            return result;
        }

        private static string BuildScript(bool dark)
        {
            var ser = new JavaScriptSerializer();
            string css = dark ? "" : LightCss;
            return "(function(){var id=" + ser.Serialize(StyleId) + ",css=" + ser.Serialize(css) + ";" +
                   "function put(){var el=document.getElementById(id);" +
                   "if(!css){if(el)el.remove();return;}" +
                   "if(!el){el=document.createElement('style');el.id=id;(document.head||document.documentElement).appendChild(el);}" +
                   "el.textContent=css;}" +
                   "if(document.readyState==='loading'){document.addEventListener('DOMContentLoaded',put);}else{put();}})();";
        }

        private static async Task InjectAsync(string wsUrl, bool dark)
        {
            using (var ws = new ClientWebSocket())
            using (var cts = new CancellationTokenSource(TimeSpan.FromSeconds(5)))
            {
                await ws.ConnectAsync(new Uri(wsUrl), cts.Token).ConfigureAwait(false);
                string script = BuildScript(dark);
                var ser = new JavaScriptSerializer();
                var persist = new Dictionary<string, object>
                {
                    { "id", 1 },
                    { "method", "Page.addScriptToEvaluateOnNewDocument" },
                    { "params", new Dictionary<string, object> { { "source", script } } }
                };
                var now = new Dictionary<string, object>
                {
                    { "id", 2 },
                    { "method", "Runtime.evaluate" },
                    { "params", new Dictionary<string, object> { { "expression", script } } }
                };
                await SendAsync(ws, ser.Serialize(persist), cts.Token).ConfigureAwait(false);
                await SendAsync(ws, ser.Serialize(now), cts.Token).ConfigureAwait(false);
                var buffer = new ArraySegment<byte>(new byte[8192]);
                for (int i = 0; i < 2; i++)
                {
                    await ws.ReceiveAsync(buffer, cts.Token).ConfigureAwait(false);
                }
                await ws.CloseAsync(WebSocketCloseStatus.NormalClosure, "done", cts.Token).ConfigureAwait(false);
            }
        }

        private static Task SendAsync(ClientWebSocket ws, string text, CancellationToken token)
        {
            byte[] bytes = Encoding.UTF8.GetBytes(text);
            return ws.SendAsync(new ArraySegment<byte>(bytes), WebSocketMessageType.Text, true, token);
        }
    }
}
