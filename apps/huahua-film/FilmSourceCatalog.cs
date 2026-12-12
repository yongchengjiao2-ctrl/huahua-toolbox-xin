using System;
using System.Collections.Generic;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Text;
using System.Web.Script.Serialization;

namespace MeowToolbox;

internal sealed class FilmSource
{
    public string Name { get; set; }
    public string Url { get; set; }
    public string Kind { get; set; }
    public int PluginCount { get; set; }
    public string[] PluginNames { get; set; }
    public bool IsCatalog => string.Equals(Kind,"cms-xml",StringComparison.OrdinalIgnoreCase) || string.Equals(Kind, "cms", StringComparison.OrdinalIgnoreCase) || (Url ?? "").IndexOf("/provide/vod", StringComparison.OrdinalIgnoreCase) >= 0;
    public override string ToString() => Name;
}

internal static class FilmSourceCatalog
{
    internal const string SubscriptionUrl = "https://github.com/YYDS678/uzVideo-extensions/releases/download/uzVideo-Extensions-main/uzAio.zip";
    internal const string WexUrl = "https://9280.kstore.space/newwex.json";
    internal const int MaxBytes = 16 * 1024 * 1024;
    internal static List<FilmSource> BuiltInPlaybackSources() => new List<FilmSource> {
        new FilmSource {Name="电影天堂",Url="http://dyttzyw.com/api.php/provide/vod/",Kind="cms"},
        new FilmSource {Name="非凡资源",Url="https://ffzy5.tv/api.php/provide/vod/",Kind="cms"},
        new FilmSource {Name="360资源",Url="https://360zy.com/api.php/provide/vod/",Kind="cms"},
        new FilmSource {Name="柚子资源 · 俊于线路",Url="https://api.yzzy-api.com/inc/api.php",Kind="cms-xml"},
        new FilmSource {Name="360资源 · 东篱线路",Url="https://360zy.com/api.php/seaxml/vod/",Kind="cms"},
        new FilmSource {Name="暴风资源",Url="https://bfzyapi.com/api.php/provide/vod/",Kind="cms"}
    };
    internal static List<FilmSource> MergePlaybackSources(IEnumerable<FilmSource> configured) =>
        (configured ?? Enumerable.Empty<FilmSource>()).Where(IsPlaybackSource)
        .Concat(BuiltInPlaybackSources()).GroupBy(x=>x.Url.TrimEnd('/'),StringComparer.OrdinalIgnoreCase)
        .Select(x=>x.First()).OrderByDescending(x=>x.Url.TrimEnd('/').Equals("https://360zy.com/api.php/provide/vod",StringComparison.OrdinalIgnoreCase)).ToList();
    internal static bool IsPlaybackSource(FilmSource source)
    {
        if(source==null || !source.IsCatalog || source.Kind=="tvbox" || !Uri.TryCreate(source.Url,UriKind.Absolute,out var uri))return false;
        return !uri.Host.Equals("zy.jinchancaiji.com",StringComparison.OrdinalIgnoreCase)
            && !uri.Host.Equals("cj.rycjapi.com",StringComparison.OrdinalIgnoreCase)
            && !source.Url.TrimEnd('/').Equals(WexUrl,StringComparison.OrdinalIgnoreCase);
    }
    private static JavaScriptSerializer Serializer() => new JavaScriptSerializer { MaxJsonLength = MaxBytes };

    internal static bool IsWebUrl(string value)
    {
        if (!Uri.TryCreate(value, UriKind.Absolute, out var uri) || (uri.Scheme != "https" && uri.Scheme != "http") || uri.IsLoopback || !string.IsNullOrEmpty(uri.UserInfo)) return false;
        return true;
    }

    internal static List<FilmSource> Parse(string json)
    {
        if (json == null || json.Length > MaxBytes) throw new InvalidDataException("片源清单过大。");
        var sources = Serializer().Deserialize<List<FilmSource>>(json);
        if (sources == null || sources.Count == 0 || sources.Count > 1000 || sources.Any(x => x == null || string.IsNullOrWhiteSpace(x.Name) || x.Name.Length > 160 || !IsWebUrl(x.Url)))
            throw new InvalidDataException("片源清单无效：需要名称和有效的 HTTP/HTTPS 站点地址。");
        return sources.GroupBy(x => x.Url.TrimEnd('/'), StringComparer.OrdinalIgnoreCase).Select(x => x.First()).ToList();
    }

    internal static List<FilmSource> FromSubscription(byte[] data)
    {
        if (data == null || data.Length > MaxBytes) throw new InvalidDataException("订阅包不能超过 16MB。");
        using var input = new MemoryStream(data);
        using var archive = new ZipArchive(input, ZipArchiveMode.Read);
        var entry = archive.GetEntry("local.json");
        if (entry == null || entry.Length > MaxBytes) throw new InvalidDataException("订阅包缺少有效的 local.json。");
        string json;
        using (var reader = new StreamReader(entry.Open(), Encoding.UTF8)) json = reader.ReadToEnd();
        var rows = Serializer().Deserialize<List<Dictionary<string, object>>>(json);
        var result = new List<FilmSource>();
        foreach (var row in rows ?? new List<Dictionary<string, object>>()) {
            string Get(string key) => row.TryGetValue(key, out object value) ? Convert.ToString(value) : "";
            if (Get("type") != "101" && Get("type") != "100") continue;
            if (Get("deprecated") == "1" || Get("isAV") == "1" || Get("name").StartsWith("[荐]")) continue;
            if (IsWebUrl(Get("webSite"))) result.Add(new FilmSource { Name = Get("name"), Url = Get("webSite") });
        }
        var cms = archive.GetEntry("cms/cms.json");
        if (cms != null && cms.Length < MaxBytes) {
            using var reader = new StreamReader(cms.Open(), Encoding.UTF8);
            var feeds = Serializer().Deserialize<List<Dictionary<string, object>>>(reader.ReadToEnd());
            foreach (var feed in feeds ?? new List<Dictionary<string, object>>()) {
                string url = feed.TryGetValue("api", out var api) ? Convert.ToString(api) : "";
                if (IsWebUrl(url)) result.Add(new FilmSource { Name = Convert.ToString(feed["name"]), Url = url, Kind = "cms" });
            }
        }
        return Parse(Serializer().Serialize(result));
    }

    internal static string Serialize(List<FilmSource> sources) => Serializer().Serialize(sources);
    internal static List<FilmSource> FromJsonSubscription(string data, string url)
    {
        if (!IsWebUrl(url) || data == null || data.Length > MaxBytes) throw new InvalidDataException("订阅地址或内容无效。");
        if (data.TrimStart().StartsWith("[")) return Parse(data);
        var root = Serializer().Deserialize<Dictionary<string,object>>(data);
        if (!root.TryGetValue("sites",out var raw) || !(raw is System.Collections.IEnumerable rows)) throw new InvalidDataException("订阅缺少 sites 列表。");
        var result=new List<FilmSource>();var plugins=new List<string>();
        foreach(var row in rows) if(row is Dictionary<string,object> site) {
            string Get(string key)=>site.TryGetValue(key,out var value)?Convert.ToString(value):""; string name=Get("name"),api=Get("api"),type=Get("type");
            if((type=="1"||type=="0") && IsWebUrl(api)) result.Add(new FilmSource{Name=name,Url=api,Kind=type=="0"?"cms-xml":"cms"});
            else if(type=="3") plugins.Add(name);
        }
        result.Add(new FilmSource{Name=url.Equals(WexUrl,StringComparison.OrdinalIgnoreCase)?"王二小 · TVBox 订阅":"TVBox 订阅",Url=url,Kind="tvbox",PluginCount=plugins.Count,PluginNames=plugins.ToArray()});
        return Parse(Serialize(result));
    }

    internal static void Save(string path, List<FilmSource> sources, Func<bool> isAdmin)
    {
        if (!isAdmin()) throw new UnauthorizedAccessException("只有管理员可以更新影视源。");
        string data = Serialize(Parse(Serialize(sources)));
        Directory.CreateDirectory(Path.GetDirectoryName(path));
        string temp = path + "." + Guid.NewGuid().ToString("N") + ".tmp";
        try {
            File.WriteAllText(temp, data, new UTF8Encoding(false));
            if (!isAdmin()) throw new UnauthorizedAccessException("管理员权限已失效，片源未保存。");
            if (File.Exists(path)) File.Replace(temp, path, path + ".bak"); else File.Move(temp, path);
        } finally { if (File.Exists(temp)) File.Delete(temp); }
    }
}
