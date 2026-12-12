using System;
using System.Collections;
using System.Linq;
using System.Xml;
using System.IO;
using System.Collections.Generic;
using System.Net;
using System.Net.Http;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Web.Script.Serialization;

namespace MeowToolbox;
internal sealed class FilmEpisode { public string Name { get; set; } public string Url { get; set; } }
internal sealed class FilmLine { public string Name { get; set; } public System.Collections.Generic.List<FilmEpisode> Episodes { get; set; } = new System.Collections.Generic.List<FilmEpisode>(); }
internal sealed class FilmItem
{
    public string Id { get; set; } public string Name { get; set; } public string Poster { get; set; }
    public string Remark { get; set; } public string Year { get; set; } public string Area { get; set; }
    public string Category { get; set; } public string Actor { get; set; } public string Description { get; set; }
    public string Score { get; set; } public List<FilmLine> Lines { get; set; } = new List<FilmLine>();
}
internal sealed class FilmPage { public List<FilmItem> Items { get; set; } = new List<FilmItem>(); public int Pages { get; set; } }
internal sealed class FilmLibraryService : IDisposable
{
    private readonly HttpClient http = new HttpClient { Timeout = TimeSpan.FromSeconds(22), MaxResponseContentBufferSize = 16 * 1024 * 1024 };
    internal FilmLibraryService() { http.DefaultRequestHeaders.UserAgent.ParseAdd("Mozilla/5.0 HuahuaFilm/5.4.114"); }
    internal static string Text(Dictionary<string, object> data, string key) => data.TryGetValue(key, out object value) ? Convert.ToString(value) : "";
    private async Task<Dictionary<string, object>> Json(string url, System.Threading.CancellationToken cancellation = default)
    {
        using var response = await http.GetAsync(url,cancellation);
        response.EnsureSuccessStatusCode();
        string body = await response.Content.ReadAsStringAsync();
        return new JavaScriptSerializer { MaxJsonLength = 16 * 1024 * 1024 }.Deserialize<Dictionary<string, object>>(body);
    }
    internal async Task<FilmPage> Browse(FilmSource source, string search = "", string category = "", int page = 1, string id = "", System.Threading.CancellationToken cancellation = default)
    {
        if (!source.IsCatalog) throw new InvalidOperationException("该片源不提供统一影视库接口。");
        if(source.Kind=="cms-xml")return await BrowseXml(source,search,category,page,id,cancellation);
        string url = source.Url + (source.Url.Contains("?") ? "&" : "?") + "ac=detail&pg=" + Math.Max(1, Math.Min(10000, page));
        if (!string.IsNullOrWhiteSpace(search)) url += "&wd=" + Uri.EscapeDataString(search.Substring(0, Math.Min(search.Length, 100)));
        if (Regex.IsMatch(category ?? "", @"^\d+$")) url += "&t=" + category;
        if (Regex.IsMatch(id ?? "", @"^\d+$")) url += "&ids=" + id;
        return ParsePage(await Json(url,cancellation));
    }
    internal async Task<bool> CanOpenPlaylist(string url, System.Threading.CancellationToken token)
    {
        if (!new Uri(url).AbsolutePath.EndsWith(".m3u8",StringComparison.OrdinalIgnoreCase)) return true;
        using var request = new HttpRequestMessage(HttpMethod.Get,url);
        request.Headers.UserAgent.ParseAdd("Mozilla/5.0");
        using var response = await http.SendAsync(request,HttpCompletionOption.ResponseHeadersRead,token);
        if (!response.IsSuccessStatusCode) return false;
        using var stream = await response.Content.ReadAsStreamAsync();
        using var registration = token.Register(stream.Dispose);
        var prefix = new byte[16];
        int count = 0;
        while (count < prefix.Length) {
            int n = await stream.ReadAsync(prefix,count,prefix.Length-count,token);
            if (n == 0) break;
            count += n;
        }
        return System.Text.Encoding.UTF8.GetString(prefix,0,count).TrimStart('\uFEFF',' ','\r','\n').StartsWith("#EXTM3U",StringComparison.Ordinal);
    }
    internal static FilmPage ParsePage(Dictionary<string, object> data)
    {
        var result = new FilmPage();
        if (data == null || !data.TryGetValue("list", out object rows) || !(rows is IEnumerable items)) throw new InvalidOperationException("影视源返回了无效的影片列表。");
        int.TryParse(Text(data, "pagecount"), out int pages); result.Pages = Math.Max(1, pages);
        foreach (object raw in items) if (raw is Dictionary<string, object> item) {
            var film = new FilmItem { Id = Text(item, "vod_id"), Name = Text(item, "vod_name"), Poster = Text(item, "vod_pic"), Remark = Text(item, "vod_remarks"), Year = Text(item, "vod_year"), Area = Text(item, "vod_area"), Category = Text(item, "type_name"), Actor = Text(item, "vod_actor"), Score = Text(item, "vod_score"), Description = WebUtility.HtmlDecode(Regex.Replace(Text(item, "vod_content"), "<[^>]+>", "")) };
            if (!FilmSourceCatalog.IsWebUrl(film.Poster)) film.Poster = "";
            string[] names = Text(item, "vod_play_from").Split(new[] { "$$$" }, StringSplitOptions.None);
            string[] groups = Text(item, "vod_play_url").Split(new[] { "$$$" }, StringSplitOptions.None);
            for (int n = 0; n < groups.Length; n++) {
                var line = new FilmLine { Name = n < names.Length ? names[n] : "线路 " + (n + 1) };
                foreach (string entry in groups[n].Split('#')) {
                    int split = entry.IndexOf('$'); if (split < 0) continue;
                    string address = entry.Substring(split + 1);
                    if (FilmSourceCatalog.IsWebUrl(address) && Regex.IsMatch(new Uri(address).AbsolutePath, @"\.(m3u8|mp4|mkv|flv|mpd|ts)$", RegexOptions.IgnoreCase))
                        line.Episodes.Add(new FilmEpisode { Name = entry.Substring(0, split), Url = address });
                }
                if (line.Episodes.Count > 0) film.Lines.Add(line);
            }
            result.Items.Add(film);
        }
        return result;
    }
    private async Task<XmlDocument> Xml(string url,System.Threading.CancellationToken cancellation=default)
    {
        using var response=await http.GetAsync(url,cancellation);response.EnsureSuccessStatusCode();
        string body=await response.Content.ReadAsStringAsync();
        var settings=new XmlReaderSettings{DtdProcessing=DtdProcessing.Prohibit,XmlResolver=null,MaxCharactersInDocument=16*1024*1024};
        using var reader=XmlReader.Create(new StringReader(body),settings);var document=new XmlDocument{XmlResolver=null};document.Load(reader);return document;
    }
    internal static FilmPage ParseXmlPage(XmlDocument document)
    {
        var list=document.SelectSingleNode("/rss/list");if(list==null)throw new InvalidOperationException("影视源返回了无效的 XML 影片列表。");
        var rows=new List<Dictionary<string,object>>();
        foreach(XmlNode video in list.SelectNodes("video")){
            string Get(string key)=>video.SelectSingleNode(key)?.InnerText??"";
            var row=new Dictionary<string,object>{{"vod_id",Get("id")},{"vod_name",Get("name")},{"vod_pic",Get("pic")},{"vod_remarks",Get("note")},{"vod_year",Get("year")},{"vod_area",Get("area")},{"type_name",Get("type")},{"vod_actor",Get("actor")},{"vod_content",Get("des")}};
            var lines=video.SelectNodes("dl/dd").Cast<XmlNode>().ToArray();row["vod_play_from"]=string.Join("$$$",lines.Select(x=>x.Attributes?["flag"]?.Value??"播放线路"));row["vod_play_url"]=string.Join("$$$",lines.Select(x=>x.InnerText));rows.Add(row);
        }
        return ParsePage(new Dictionary<string,object>{{"list",rows},{"pagecount",list.Attributes?["pagecount"]?.Value??"1"}});
    }
    private async Task<FilmPage> BrowseXml(FilmSource source,string search,string category,int page,string id,System.Threading.CancellationToken cancellation)
    {
        string prefix=source.Url+(source.Url.Contains("?")?"&":"?");
        string filter="&pg="+Math.Max(1,Math.Min(10000,page));if(Regex.IsMatch(category??"",@"^\d+$"))filter+="&t="+category;
        if(Regex.IsMatch(id??"",@"^\d+$"))return ParseXmlPage(await Xml(prefix+"ac=videolist&ids="+id,cancellation));
        if(string.IsNullOrWhiteSpace(search))return ParseXmlPage(await Xml(prefix+"ac=videolist"+filter,cancellation));
        var matches=ParseXmlPage(await Xml(prefix+"ac=list"+filter+"&wd="+Uri.EscapeDataString(search.Substring(0,Math.Min(search.Length,100))),cancellation));
        string ids=string.Join(",",matches.Items.Select(x=>x.Id).Where(x=>Regex.IsMatch(x??"",@"^\d+$")).Take(100));
        if(ids.Length==0)return matches;
        var details=ParseXmlPage(await Xml(prefix+"ac=videolist&ids="+ids,cancellation));
        var selected=new HashSet<string>(matches.Items.Select(x=>x.Id));details.Items=details.Items.Where(x=>selected.Contains(x.Id)).ToList();details.Pages=matches.Pages;return details;
    }
    internal async Task<object> Categories(FilmSource source)
    {
        if(source.Kind=="cms-xml"){
            var doc=await Xml(source.Url+(source.Url.Contains("?")?"&":"?")+"ac=list");
            return doc.SelectNodes("/rss/class/ty").Cast<XmlNode>().Select(x=>new{type_id=x.Attributes?["id"]?.Value??"",type_name=x.InnerText}).ToArray();
        }
        var data = await Json(source.Url + (source.Url.Contains("?") ? "&" : "?") + "ac=list");
        return data.TryGetValue("class", out var categories) ? categories : new object[0];
    }
    internal async Task<List<FilmItem>> Hot(string type)
    {
        var data = await Json("https://movie.douban.com/j/search_subjects?type=" + (type == "tv" ? "tv" : "movie") + "&tag=%E7%83%AD%E9%97%A8&sort=recommend&page_limit=18&page_start=0");
        var result = new List<FilmItem>();
        if (data.TryGetValue("subjects", out object rows) && rows is IEnumerable items)
            foreach (object raw in items) if (raw is Dictionary<string, object> item)
                result.Add(new FilmItem { Id = "", Name = Text(item, "title"), Poster = Text(item, "cover"), Score = Text(item, "rate"), Remark = "热门推荐 · 查找片源" });
        return result;
    }
    public void Dispose() => http.Dispose();
}
