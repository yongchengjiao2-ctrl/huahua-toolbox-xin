using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using System.Net.Http;
using System.Threading;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace MeowToolbox;
internal sealed class FilmWindow : Form
{
    private readonly string sharedPath;
    private readonly Func<bool> isAdmin;
    private readonly Action settings;
    private readonly WebView2 browser = new WebView2 { Dock = DockStyle.Fill, DefaultBackgroundColor = Color.FromArgb(15, 15, 15) };
    private readonly Label pageCover = new Label { Dock = DockStyle.Fill, BackColor = Color.FromArgb(15, 15, 15), ForeColor = Color.FromArgb(214, 217, 225), Text = "正在准备影视页面…", TextAlign = ContentAlignment.MiddleCenter };
    private readonly FilmLibraryService service = new FilmLibraryService();
    private readonly JavaScriptSerializer json = new JavaScriptSerializer { MaxJsonLength = 24 * 1024 * 1024 };
    private List<FilmSource> sources = new List<FilmSource>();
    private readonly Dictionary<string, FilmItem> details = new Dictionary<string, FilmItem>();
    private FilmPlayerWindow player;
    private readonly FilmHistoryStore history;
    private bool loading, initialized, closing;
    private CancellationTokenSource searchCancellation;
    private string profileCache;
    private static string FilmVersion => typeof(FilmWindow).Assembly.GetName().Version.ToString(3);
    private readonly HashSet<string> posterUrls = new HashSet<string>(StringComparer.Ordinal);
    private readonly HttpClient posterHttp = new HttpClient { Timeout = TimeSpan.FromSeconds(18), MaxResponseContentBufferSize = 8 * 1024 * 1024 };
    private readonly SemaphoreSlim posterGate = new SemaphoreSlim(5);
    private string FilmDirectory => FilmRuntimePaths.ResolveFilmAssetsDirectory();
    private string CachePath => profileCache ?? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "HuahuaToolbox", "Film", "sources-v114.json");
    [System.Runtime.InteropServices.DllImport("dwmapi.dll")]
    private static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int value, int size);

    // 6.9.6：系统标题栏改为与页面一致的深色（去掉顶部白边）
    protected override void OnHandleCreated(EventArgs e)
    {
        base.OnHandleCreated(e);
        try
        {
            int dark = 1; DwmSetWindowAttribute(Handle, 20, ref dark, sizeof(int));
            int caption = 0x000F0F0F; DwmSetWindowAttribute(Handle, 35, ref caption, sizeof(int));
            int text = 0x00F1F1F1; DwmSetWindowAttribute(Handle, 36, ref text, sizeof(int));
            int border = 0x000F0F0F; DwmSetWindowAttribute(Handle, 34, ref border, sizeof(int));
        }
        catch { }
    }

    internal FilmWindow(string shared, Func<bool> admin, Action configure)
        : this(shared, admin, configure, null) { }
    internal FilmWindow(string shared, Func<bool> admin, Action configure, string profileDirectory)
    {
        sharedPath = shared; isAdmin = admin; settings = configure;
        if(profileDirectory!=null)profileCache=Path.Combine(profileDirectory,"sources-cache.json");
        history = new FilmHistoryStore(Path.Combine(Path.GetDirectoryName(CachePath), "watch-history.json"));
        Text = "花花影视"; Size = new Size(1380, 900); MinimumSize = new Size(1000, 660); StartPosition = FormStartPosition.CenterScreen;
        BackColor = Color.FromArgb(15, 15, 15); BrandAssets.ApplyWindowIcon(this); Controls.Add(browser); Controls.Add(pageCover); pageCover.BringToFront();
        new TaskbarWindowRecovery(this, () => browser.Refresh());
        Shown += async delegate {
            if (initialized) return; initialized = true;
            try {
                await browser.EnsureCoreWebView2Async(await CoreWebView2Environment.CreateAsync(null, profileDirectory ?? Path.Combine(Path.GetDirectoryName(CachePath), "LibraryProfile")));
                if (IsDisposed) return;
                var core = browser.CoreWebView2;
                // Preserve cookies and viewing history; discard only stale HTTP page assets.
                try { await core.Profile.ClearBrowsingDataAsync(CoreWebView2BrowsingDataKinds.DiskCache); }
                catch (Exception ex) { System.Diagnostics.Debug.WriteLine(ex); } // Older WebView2 versions may not support this optional step.
                if(IsDisposed)return;
                core.Settings.AreDevToolsEnabled = false; core.Settings.AreHostObjectsAllowed = false; core.Settings.AreDefaultContextMenusEnabled = false;
                core.SetVirtualHostNameToFolderMapping("film.huahua.local", FilmDirectory, CoreWebView2HostResourceAccessKind.DenyCors);
                core.NavigationStarting += (s, e) => { if (!IsLibrary(e.Uri)) e.Cancel = true; };
                core.NavigationCompleted += async (s, e) => {
                    MemoKnowledgePanel.EnsureUiContext();
                    if (!e.IsSuccess) { pageCover.Text = "影视页面加载失败，请关闭后重新打开"; return; }
                    try { await core.ExecuteScriptAsync("document.documentElement.getBoundingClientRect().height"); if (!IsDisposed) { browser.Update(); pageCover.Hide(); } }
                    catch (Exception ex) { if (!IsDisposed) pageCover.Text = "影视页面未准备完成：" + ex.Message; }
                };
                core.NewWindowRequested += (s, e) => e.Handled = true;
                core.PermissionRequested += (s, e) => e.State = CoreWebView2PermissionState.Deny;
                core.DownloadStarting += (s, e) => e.Cancel = true;
                core.WebMessageReceived += Receive;
                core.AddWebResourceRequestedFilter("https://posters.huahua.local/poster?*", CoreWebView2WebResourceContext.Image);
                core.WebResourceRequested += LoadPoster;
                core.Navigate("https://film.huahua.local/index.html?v="+FilmVersion);
            } catch (WebView2RuntimeNotFoundException) {
                if (!IsDisposed) pageCover.Text = "未检测到 Microsoft Edge WebView2 运行时，请安装后重新打开花花影视。";
            } catch (Exception ex) {
                if (!IsDisposed) pageCover.Text = "影视页加载失败：" + ex.GetBaseException().Message;
            }
        };
        FormClosing += delegate { closing=true; searchCancellation?.Cancel(); };
        FormClosed += delegate { player?.Close(); service.Dispose(); posterHttp.Dispose(); };
    }
    private static bool IsLibrary(string url) => Uri.TryCreate(url, UriKind.Absolute, out var uri) && uri.Scheme == "https" && uri.Host == "film.huahua.local";
    private void Post(object message) { if (!IsDisposed && browser.CoreWebView2 != null) browser.CoreWebView2.PostWebMessageAsJson(json.Serialize(message)); }
    internal async Task ReloadSourcesAsync()
    {
        if (loading) return; loading = true;
        try {
            string cache = CachePath;
            var loaded = await Task.Run(() => {
                string managed = Path.Combine(FilmRuntimePaths.DataRoot,"MediaSources","film.json");
                if(File.Exists(managed)) {
                    try {
                        var configured = FilmSourceCatalog.Parse(File.ReadAllText(managed)).Where(FilmSourceCatalog.IsPlaybackSource).ToList();
                        if(configured.Count>0) return Tuple.Create(configured,"管理员片源");
                    } catch(Exception ex) { System.Diagnostics.Debug.WriteLine(ex.Message); }
                }
                try {
                    var result = FilmSourceCatalog.Parse(File.ReadAllText(sharedPath));
                    try { Directory.CreateDirectory(Path.GetDirectoryName(cache)); File.WriteAllText(cache, FilmSourceCatalog.Serialize(result)); } catch (IOException) { }
                    return Tuple.Create(result, "团队片源已同步");
                } catch {
                    try { return Tuple.Create(FilmSourceCatalog.Parse(File.ReadAllText(cache)), "使用上次同步的片源"); } catch { }
                    try { return Tuple.Create(FilmSourceCatalog.Parse(File.ReadAllText(Path.Combine(FilmDirectory, "sources.json"))), "内置精选片源"); }
                    catch { return Tuple.Create(FilmSourceCatalog.BuiltInPlaybackSources(), "内置精选片源"); }
                }
            });
            sources = loaded.Item2=="管理员片源" ? loaded.Item1 : FilmSourceCatalog.MergePlaybackSources(loaded.Item1);
            if (sources.Count == 0) throw new InvalidDataException("影视源中没有兼容的影视库接口，请管理员导入 CMS 片源。");
            Post(new { type = "catalog", sources, status = "v"+FilmVersion+" · "+sources.Count+" 组片源 · "+loaded.Item2, admin = isAdmin() });
        } finally { loading = false; }
    }
    private async void Receive(object sender, CoreWebView2WebMessageReceivedEventArgs e)
    {
        if (!IsLibrary(e.Source)) return;
        string id = "";
        try {
            var request = json.Deserialize<Dictionary<string, object>>(e.WebMessageAsJson);
            string Get(string key) => FilmLibraryService.Text(request, key);
            id = Get("requestId"); string command = Get("type");
            if (command == "ready" || command == "sync") { await ReloadSourcesAsync(); Post(new { type = "result", requestId = id, data = true }); return; }
            if (command == "manage") { if (!isAdmin()) throw new UnauthorizedAccessException("只有管理员可以维护影视源。"); settings(); return; }
            if (command == "copyWex") { Clipboard.SetText(FilmSourceCatalog.WexUrl); Post(new {type="result",requestId=id,data=true});return; }
            if (command == "wex") {
                using var http=new HttpClient {Timeout=TimeSpan.FromSeconds(25),MaxResponseContentBufferSize=FilmSourceCatalog.MaxBytes};
                var parsed=FilmSourceCatalog.FromJsonSubscription(await http.GetStringAsync(FilmSourceCatalog.WexUrl),FilmSourceCatalog.WexUrl);
                var playable=parsed.Where(FilmSourceCatalog.IsPlaybackSource).ToList();
                // Plugin metadata is never treated as a playable CMS endpoint or executed.
                sources=FilmSourceCatalog.MergePlaybackSources(sources.Concat(playable));
                Post(new {type="result",requestId=id,data=new {url=FilmSourceCatalog.WexUrl,playable=playable.Count,plugins=parsed.Where(x=>x.Kind=="tvbox").Sum(x=>x.PluginCount),sources}});return;
            }
            if (command == "hot") { var hot = await service.Hot(Get("kind")); RegisterPosters(hot); Post(new { type = "result", requestId = id, data = hot }); return; }
            if (command == "searchAll") {
                searchCancellation?.Cancel();
                var cancellation = searchCancellation = new CancellationTokenSource();
                string title=Get("search"); int.TryParse(Get("page"), out int searchPage);
                var catalog=sources.Where(x=>x.IsCatalog).ToArray(); int completed=0;
                using var gate=new SemaphoreSlim(6);
                try {
                    var results=await Task.WhenAll(catalog.Select(async x=>{
                        await gate.WaitAsync(cancellation.Token);
                        try {
                            FilmPage page=null;string error="";
                            try {page=await service.Browse(x,title,page:searchPage,cancellation:cancellation.Token);}
                            catch(OperationCanceledException) when(cancellation.IsCancellationRequested){throw;}
                            catch(Exception ex){error=ex is OperationCanceledException?"连接超时":ex.Message;}
                            var result=new {x.Name,x.Url,Items=page?.Items??new List<FilmItem>(),Pages=page?.Pages??1,Error=error};
                            cancellation.Token.ThrowIfCancellationRequested();
                            RegisterPosters(result.Items);
                            Post(new {type="searchProgress",requestId=id,data=result,completed=++completed,total=catalog.Length});
                            return result;
                        } finally {gate.Release();}
                    }));
                    Post(new {type="result",requestId=id,data=results});
                } catch(OperationCanceledException){Post(new {type="result",requestId=id,error="搜索已取消"});}
                finally {if(searchCancellation==cancellation)searchCancellation=null;cancellation.Dispose();}
                return;
            }
            if(command == "history") {
                var legacy = request.TryGetValue("entries", out var raw) ? json.ConvertToType<List<FilmHistoryEntry>>(raw) : null;
                var records = history.Import(legacy);
                RegisterPosters(records.Select(x=>x.film));
                Post(new {type="result",requestId=id,data=records});return;
            }
            var source = sources.FirstOrDefault(x => x.Url == Get("source"));
            if (source == null) throw new InvalidOperationException("片源已更新，请同步片源后重试。");
            if(command=="openSource") { System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(source.Url){UseShellExecute=true});Post(new {type="result",requestId=id,data=true});return; }
            if(command=="copySource") { Clipboard.SetText(source.Url);Post(new {type="result",requestId=id,data=true});return; }
            if(!source.IsCatalog)throw new InvalidOperationException("该订阅的 "+source.PluginCount+" 个接口依赖 TVBox csp 插件，当前 Windows 播放器不兼容。可切换到其他播放接口；管理员可刷新订阅。");
            if (command == "categories") { Post(new { type = "result", requestId = id, data = await service.Categories(source) }); return; }
            if (command == "browse" || command == "detail") {
                int.TryParse(Get("page"), out int page);
                var data = await service.Browse(source, Get("search"), Get("category"), page, command == "detail" ? Get("id") : "");
                RegisterPosters(data.Items);
                if (command == "detail") foreach (var item in data.Items) details[source.Url + "|" + item.Id] = item;
                Post(new { type = "result", requestId = id, data }); return;
            }
            if (command == "play") {
                if (!details.TryGetValue(source.Url + "|" + Get("id"), out var film)) throw new InvalidOperationException("请先打开影片详情。");
                int.TryParse(Get("line"), out int line); int.TryParse(Get("episode"), out int episode);
                if (line < 0 || line >= film.Lines.Count || episode < 0 || episode >= film.Lines[line].Episodes.Count) throw new InvalidOperationException("剧集不存在，请刷新影片详情。");
                player?.Close(); player = new FilmPlayerWindow(film, line, episode);
                player.FindAlternative = (index, failed) => FindAlternativeAsync(source, film, line, index, failed);
                long.TryParse(Get("position"), out long resume); player.ResumePosition = Math.Max(0,resume);
                player.WatchProgress += (index, position, duration) => {
                    try { history.Record(film, source.Url, line, index, position, duration); }
                    catch(Exception ex) { Post(new {type="historyError",error="观看进度保存失败："+ex.Message}); }
                };
                player.PrivacyRequested += Hide;
                var current=player;
                current.FormClosed += delegate {
                    if(closing || IsDisposed || player!=current)return;
                    player=null; Show(); WindowState=FormWindowState.Normal; Activate();
                    Post(new {type="playerClosed"});
                };
                player.Show(); Post(new { type = "result", requestId = id, data = true }); return;
            }
        } catch (Exception ex) { Post(new { type = "result", requestId = id, error = ex.Message }); }
    }

    private async Task<string> FindAlternativeAsync(FilmSource original, FilmItem film, int lineIndex, int index, HashSet<string> failed)
    {
        var selected = film.Lines[lineIndex].Episodes;
        string Match(FilmItem item)
        {
            foreach (var group in item.Lines) {
                var candidates = group.Episodes;
                if (candidates.Count != selected.Count || index >= candidates.Count) continue;
                if (selected.Count > 1 && candidates[index].Name.Trim() != selected[index].Name.Trim()) continue;
                if (!failed.Contains(candidates[index].Url)) return candidates[index].Url;
            }
            return null;
        }
        var sameSite = Match(film);
        if (sameSite != null || string.IsNullOrWhiteSpace(film.Year) || string.IsNullOrWhiteSpace(film.Name)) return sameSite;
        using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(12));
        var tasks = sources.Where(site => site.Url != original.Url && site.IsCatalog).Take(6).Select(async site => {
            try {
                var page = await service.Browse(site,film.Name,cancellation:timeout.Token);
                var item = page.Items.FirstOrDefault(entry => entry.Name == film.Name && entry.Year == film.Year);
                if (item != null && item.Lines.Count == 0 && !string.IsNullOrEmpty(item.Id)) {
                    var details = await service.Browse(site,id:item.Id,cancellation:timeout.Token);
                    item = details.Items.FirstOrDefault(entry => entry.Name == film.Name && entry.Year == film.Year);
                }
                var url = item == null ? null : Match(item);
                return url != null && await service.CanOpenPlaylist(url,timeout.Token) ? url : null;
            } catch (Exception) { return null; }
        }).ToList();
        while (tasks.Count > 0) {
            var task = await Task.WhenAny(tasks);
            tasks.Remove(task);
            string url = await task;
            if (url != null) { timeout.Cancel(); return url; }
        }
        return null;
    }
    private void RegisterPosters(IEnumerable<FilmItem> films) { foreach (var film in films) if (FilmSourceCatalog.IsWebUrl(film.Poster)) posterUrls.Add(film.Poster); }
    internal bool RestoreConcealedPlayer() { if (player == null || player.IsDisposed || !player.IsConcealed) return false; player.Reveal(); return true; }
    private async void LoadPoster(object sender, CoreWebView2WebResourceRequestedEventArgs e)
    {
        string url = System.Web.HttpUtility.ParseQueryString(new Uri(e.Request.Uri).Query)["url"];
        if (url == null || !posterUrls.Contains(url)) { e.Response = browser.CoreWebView2.Environment.CreateWebResourceResponse(null, 403, "Forbidden", ""); return; }
        var deferral = e.GetDeferral();
        try {
            await posterGate.WaitAsync();
            try {
                using var request = new HttpRequestMessage(HttpMethod.Get, url);
                request.Headers.UserAgent.ParseAdd("Mozilla/5.0");
                request.Headers.Referrer = new Uri(new Uri(url).Host.EndsWith("doubanio.com", StringComparison.OrdinalIgnoreCase) ? "https://movie.douban.com/" : new Uri(url).GetLeftPart(UriPartial.Authority) + "/");
                using var response = await posterHttp.SendAsync(request);
                response.EnsureSuccessStatusCode();
                byte[] bytes = await response.Content.ReadAsByteArrayAsync();
                if (!IsDisposed) e.Response = browser.CoreWebView2.Environment.CreateWebResourceResponse(new MemoryStream(bytes), 200, "OK", "Content-Type: " + (response.Content.Headers.ContentType?.MediaType ?? "image/jpeg") + "\r\nCache-Control: private, max-age=3600");
            } finally { posterGate.Release(); }
        } catch { try { if (!IsDisposed) e.Response = browser.CoreWebView2.Environment.CreateWebResourceResponse(null, 404, "Not Found", ""); } catch { } }
        finally { try { deferral.Complete(); } catch (InvalidOperationException) { } }
    }
}
