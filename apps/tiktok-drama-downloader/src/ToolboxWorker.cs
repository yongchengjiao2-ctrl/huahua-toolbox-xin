using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;

namespace TikTokDramaDownloader
{
    internal sealed partial class MainForm
    {
        private bool _toolboxWorker;
        private string _workerFile, _workerError, _workerCode;
        private bool _workerSentSession, _workerLoginApplied, _workerLoginChanged;
        private readonly Dictionary<string, DramaCatalog> _catalogs = new Dictionary<string, DramaCatalog>();
        private readonly Queue<string> _catalogOrder = new Queue<string>();

        internal void RunToolboxWorker()
        {
            _toolboxWorker = true;
            _settings.BrowserMode = "embedded";
            _settings.PlayerMuted = true;
            _settings.BuiltInNodeEnabled = false;
            var originalProxy = _settings.ProxyUrl;
            _ = Handle;
            BeginInvoke(new Action(async () =>
            {
                using var input = new StreamReader(Console.OpenStandardInput(), Encoding.UTF8);
                using var output = new StreamWriter(Console.OpenStandardOutput(), new UTF8Encoding(false)) { AutoFlush = true };
                try
                {
                    string line;
                    while ((line = await Task.Run(input.ReadLine)) != null)
                    {
                        try
                        {
                            var request = JsonUtil.ParseObject(line);
                            _settings.ProxyUrl = JsonUtil.GetString(request, "proxy", originalProxy);
                            var response = await HandleWorkerRequestAsync(request);
                            output.WriteLine(JsonUtil.Serialize(response));
                        }
                        catch (WorkerFailureException ex) { output.WriteLine(JsonUtil.Serialize(new { error = ex.Message, code = ex.Code })); }
                        catch (Exception ex) { output.WriteLine(JsonUtil.Serialize(new { error = ex.GetBaseException().Message })); }
                    }
                }
                finally { Close(); Application.ExitThread(); }
            }));
            Application.Run();
        }

        private async Task<object> HandleWorkerRequestAsync(Dictionary<string, object> request)
        {
            string link = JsonUtil.GetString(request, "url");
            string platform = JsonUtil.GetString(request, "platform");
            if (platform == "" || PlatformRouter.DetectPlatform(link) != platform)
                throw new InvalidDataException("平台与分享链接不匹配");
            if (_domesticExtractorWebView.CoreWebView2 == null)
            {
                await InitializeWebViewsAsync();
                if (_domesticExtractorWebView.CoreWebView2 == null) throw new InvalidOperationException("WebView2 未就绪");
            }
            var browser = PlatformRouter.UsesDomesticDirect(platform) ? _domesticWebView : _tiktokWebView;
            var manager = browser.CoreWebView2.CookieManager;
            var hosts = request.TryGetValue("domains", out var domains) && domains is object[] names ? names.Cast<string>().ToArray() : null;
            var saved = request.TryGetValue("cookies", out var cookies) && cookies is object[] items
                ? items.OfType<Dictionary<string, object>>().ToList() : new List<Dictionary<string, object>>();
            await ApplyWorkerCookiesAsync(manager, hosts, saved, platform == PlatformNames.TikTok);
            _workerFile = _workerError = _workerCode = "";
            int number = JsonUtil.GetInt(request, "episode");
            if (!_catalogs.TryGetValue(link, out var catalog) || number == 0 ||
                (platform == PlatformNames.Hongguo && (!catalog.Episodes.TryGetValue(number, out var cached) || cached.IsLocked)))
            {
                catalog = await ReadCatalogFlowAsync(link, platform);
                if (catalog == null || catalog.Episodes.Count == 0)
                    throw WorkerError("没有找到可下载的剧集");
                if (!_catalogs.ContainsKey(link)) _catalogOrder.Enqueue(link);
                _catalogs[link] = catalog;
                while (_catalogOrder.Count > 200) _catalogs.Remove(_catalogOrder.Dequeue());
            }
            if (number == 0)
                return new { title = catalog.Title, episodes = catalog.Episodes.Select(pair => new {
                    index = pair.Key, title = pair.Value.Title, unavailableReason = pair.Value.IsLocked ? pair.Value.LockReason : "", durationSec = pair.Value.Duration, thumbnail = pair.Value.CoverUrl
                }).ToArray() };
            if (!catalog.Episodes.TryGetValue(number, out var episode) || episode.IsLocked)
                throw new InvalidOperationException(episode?.LockReason ?? "分集不可用，请重新扫描");
            _currentCatalog = catalog;
            _settings.DownloadRoot = JsonUtil.GetString(request, "directory");
            _settings.ExportMp3 = false;
            SwitchRightBrowserChannel(platform);
            var result = await RunBatchDownloadAsync(new List<int> { number });
            if (result.SavedCount != 1 || !File.Exists(_workerFile))
                throw WorkerError("分集下载失败");
            if (JsonUtil.GetBool(request, "audioOnly"))
            {
                string audio = Path.ChangeExtension(_workerFile, ".mp3");
                await FfmpegProcessor.ExtractMp3Async(_workerFile, audio, CancellationToken.None);
                _workerFile = audio;
            }
            return new { file = _workerFile };
        }

        private Exception WorkerError(string fallback)
        {
            string message = string.IsNullOrWhiteSpace(_workerError) ? fallback : _workerError;
            return string.IsNullOrEmpty(_workerCode) ? new InvalidOperationException(message) : new WorkerFailureException(_workerCode, message);
        }

        /// <summary>写入工具箱保存的登录信息；TikTok 写完要读回核对，读不到就重写。</summary>
        private async Task ApplyWorkerCookiesAsync(CoreWebView2CookieManager manager, string[] hosts, List<Dictionary<string, object>> saved, bool verify)
        {
            async Task<List<KeyValuePair<string, string>>> ReadBackAsync() =>
                (await manager.GetCookiesAsync(TikTokEngine.SiteOrigin)).Select(c => new KeyValuePair<string, string>(c.Name, c.Value)).ToList();

            if (verify)
            {
                var wanted = saved.Select(c => new KeyValuePair<string, string>(JsonUtil.GetString(c, "name"), JsonUtil.GetString(c, "value"))).ToList();
                var current = await ReadBackAsync();
                _workerSentSession = WorkerLogin.HasSession(wanted);
                _workerLoginApplied = WorkerLogin.SameSession(wanted, current);
                if (_workerLoginApplied) return;
                if (_workerSentSession || WorkerLogin.HasSession(current)) _workerLoginChanged = true;
            }
            for (int attempt = 0; attempt < 3; attempt++)
            {
                if (hosts != null)
                {
                    foreach (var cookie in await manager.GetCookiesAsync(null))
                    {
                        string domain = cookie.Domain.TrimStart('.');
                        if (hosts.Any(host => domain.Equals(host, StringComparison.OrdinalIgnoreCase) ||
                            domain.EndsWith("." + host, StringComparison.OrdinalIgnoreCase))) manager.DeleteCookie(cookie);
                    }
                }
                foreach (var item in saved)
                {
                    // 个别 cookie 不合规不能拖垮整次登录，会话凭证是否写入由下面核对
                    try
                    {
                        var cookie = manager.CreateCookie(JsonUtil.GetString(item, "name"), JsonUtil.GetString(item, "value"),
                            JsonUtil.GetString(item, "domain"), JsonUtil.GetString(item, "path", "/"));
                        cookie.IsSecure = JsonUtil.GetBool(item, "secure");
                        cookie.IsHttpOnly = JsonUtil.GetBool(item, "httpOnly");
                        manager.AddOrUpdateCookie(cookie);
                    }
                    catch (Exception ex) when (ex is ArgumentException || ex is System.Runtime.InteropServices.COMException) { }
                }
                if (!verify || !_workerSentSession) return;
                _workerLoginApplied = WorkerLogin.HasSession(await ReadBackAsync());
                if (_workerLoginApplied) return;
                await Task.Delay(300);
            }
        }
    }
}
