using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Net.Http;
using System.Text.RegularExpressions;
using System.Threading;
using System.Threading.Tasks;

namespace MeowToolbox;
internal sealed class FilmPreviewInput : IDisposable
{
    internal string Url;
    internal long Milliseconds;
    private string temporary;
    private readonly List<string> temporaryAssets=new List<string>();
    private static readonly HttpClient http=new HttpClient {Timeout=TimeSpan.FromSeconds(6),MaxResponseContentBufferSize=2*1024*1024};
    private static readonly object cacheSync = new object();
    private static readonly Dictionary<string,Tuple<DateTime,Uri,byte[]>> downloads = new Dictionary<string,Tuple<DateTime,Uri,byte[]>>();
    private static readonly LinkedList<string> downloadOrder = new LinkedList<string>();
    private static long cacheBytes;
    private static async Task<Tuple<Uri,byte[]>> Fetch(string url, bool manifest, CancellationToken token) {
        token.ThrowIfCancellationRequested();
        lock(cacheSync) {
            if(downloads.TryGetValue(url,out var hit) && (DateTime.UtcNow-hit.Item1).TotalMinutes<5) {
                downloadOrder.Remove(url);downloadOrder.AddLast(url);return Tuple.Create(hit.Item2,hit.Item3);
            }
        }
        using var request=new HttpRequestMessage(HttpMethod.Get,url);request.Headers.TryAddWithoutValidation("User-Agent","Mozilla/5.0");
        using var response=await http.SendAsync(request,HttpCompletionOption.ResponseHeadersRead,token);response.EnsureSuccessStatusCode();
        using var input=await response.Content.ReadAsStreamAsync();using var output=new MemoryStream();
        byte[] buffer=new byte[16384];int read;int limit=(manifest?2:12)*1024*1024;
        while((read=await input.ReadAsync(buffer,0,buffer.Length,token))>0){if(output.Length+read>limit)throw new InvalidDataException("预览资源过大");output.Write(buffer,0,read);}
        token.ThrowIfCancellationRequested();var bytes=output.ToArray();var uri=response.RequestMessage.RequestUri;
        string text=manifest?System.Text.Encoding.UTF8.GetString(bytes):"";
        // Live playlists must always be fetched; VOD and immutable segments can be reused.
        if(!manifest || text.Contains("#EXT-X-ENDLIST") || text.Contains("#EXT-X-STREAM-INF:")) lock(cacheSync) {
            if(downloads.TryGetValue(url,out var old))cacheBytes-=old.Item3.Length;
            downloads[url]=Tuple.Create(DateTime.UtcNow,uri,bytes);cacheBytes+=bytes.Length;downloadOrder.Remove(url);downloadOrder.AddLast(url);
            while(cacheBytes>48*1024*1024 || downloads.Count>128){string key=downloadOrder.First.Value;downloadOrder.RemoveFirst();cacheBytes-=downloads[key].Item3.Length;downloads.Remove(key);}
        }
        return Tuple.Create(uri,bytes);
    }
    internal static async Task WarmManifest(string url,CancellationToken token) {
        try {
            if(!Uri.TryCreate(url,UriKind.Absolute,out var uri) || !(uri.Scheme=="http"||uri.Scheme=="https") || !uri.AbsolutePath.EndsWith(".m3u8",StringComparison.OrdinalIgnoreCase))return;
            for(int depth=0;depth<3;depth++) {
                var fetched=await Fetch(uri.AbsoluteUri,true,token);uri=fetched.Item1;
                var lines=System.Text.Encoding.UTF8.GetString(fetched.Item2).Split(new[]{'\r','\n'},StringSplitOptions.RemoveEmptyEntries).Select(x=>x.Trim()).ToArray();
                var variants=new List<Tuple<long,string>>();
                for(int i=0;i<lines.Length-1;i++)if(lines[i].StartsWith("#EXT-X-STREAM-INF:")){var match=Regex.Match(lines[i],@"[:,]BANDWIDTH=(\d+)");long.TryParse(match.Groups[1].Value,out long rate);if(!lines[i+1].StartsWith("#"))variants.Add(Tuple.Create(rate,lines[i+1]));}
                if(variants.Count==0)return;uri=WebUri(uri,variants.OrderBy(x=>x.Item1).First().Item2);
            }
        } catch { /* Preview warming must never interrupt playback. */ }
    }
    internal static async Task<FilmPreviewInput> Prepare(string url,long ms,CancellationToken token)
    {
        var result=new FilmPreviewInput{Url=url,Milliseconds=ms};
        if(!Uri.TryCreate(url,UriKind.Absolute,out var uri)||!(uri.Scheme=="http"||uri.Scheme=="https")||!uri.AbsolutePath.EndsWith(".m3u8",StringComparison.OrdinalIgnoreCase))return result;
        for(int depth=0;depth<3;depth++){
            var fetched=await Fetch(uri.AbsoluteUri,true,token);
            uri=fetched.Item1;string content=System.Text.Encoding.UTF8.GetString(fetched.Item2);token.ThrowIfCancellationRequested();
            var lines=content.Split(new[]{'\r','\n'},StringSplitOptions.RemoveEmptyEntries).Select(x=>x.Trim()).ToArray();
            var variants=new List<Tuple<long,string>>();
            for(int i=0;i<lines.Length-1;i++)if(lines[i].StartsWith("#EXT-X-STREAM-INF:")){var match=Regex.Match(lines[i],@"[:,]BANDWIDTH=(\d+)");long.TryParse(match.Groups[1].Value,out long bitrate);if(!lines[i+1].StartsWith("#"))variants.Add(Tuple.Create(bitrate,lines[i+1]));}
            if(variants.Count>0){uri=WebUri(uri,variants.OrderBy(x=>x.Item1).First().Item2);continue;}
            // Live windows and implicit byte ranges require their original timeline.
            if(!lines.Contains("#EXT-X-ENDLIST")||lines.Any(x=>x.StartsWith("#EXT-X-BYTERANGE")))return result;
            var segments=new List<Tuple<double,double,string,string,string,int>>();double elapsed=0,duration=0;string key="",map="";int discontinuity=0;long sequence=0;
            foreach(string line in lines){
                if(line.StartsWith("#EXT-X-MEDIA-SEQUENCE:"))long.TryParse(line.Substring(22),out sequence);
                else if(line.StartsWith("#EXT-X-DISCONTINUITY-SEQUENCE:"))int.TryParse(line.Substring(30),out discontinuity);
                else if(line=="#EXT-X-DISCONTINUITY")discontinuity++;
                else if(line.StartsWith("#EXT-X-KEY:"))key=AbsoluteUris(line,uri);
                else if(line.StartsWith("#EXT-X-MAP:"))map=AbsoluteUris(line,uri);
                else if(line.StartsWith("#EXTINF:"))double.TryParse(line.Substring(8).Split(',')[0],NumberStyles.Float,CultureInfo.InvariantCulture,out duration);
                else if(!line.StartsWith("#")&&duration>0){segments.Add(Tuple.Create(elapsed,duration,WebUri(uri,line).AbsoluteUri,key,map,discontinuity));elapsed+=duration;duration=0;}
            }
            int selected=segments.FindIndex(x=>ms/1000d>=x.Item1&&ms/1000d<x.Item1+x.Item2);
            if(selected<0)return result;int start=Math.Max(0,selected-1),end=Math.Min(segments.Count-1,selected+1);
            var output=new List<string>{"#EXTM3U","#EXT-X-VERSION:7","#EXT-X-TARGETDURATION:"+Math.Ceiling(segments.Max(x=>x.Item2)).ToString(CultureInfo.InvariantCulture),"#EXT-X-MEDIA-SEQUENCE:"+(sequence+start),"#EXT-X-DISCONTINUITY-SEQUENCE:"+segments[start].Item6};
            key=map="";discontinuity=segments[start].Item6;
            for(int i=start;i<=end;i++){var segment=segments[i];if(segment.Item6!=discontinuity){output.Add("#EXT-X-DISCONTINUITY");discontinuity=segment.Item6;}if(segment.Item4!=key){key=segment.Item4;if(key.Length>0)output.Add(key);}if(segment.Item5!=map){map=segment.Item5;if(map.Length>0)output.Add(map);}output.Add("#EXTINF:"+segment.Item2.ToString("R",CultureInfo.InvariantCulture)+",");output.Add(segment.Item3);}
            output.Add("#EXT-X-ENDLIST");token.ThrowIfCancellationRequested();
            result.temporary=Path.Combine(Path.GetTempPath(),"huahua-preview-"+Guid.NewGuid().ToString("N")+".m3u8");
            try{
                // Fetch only this small preview window through the same HTTP stack as the
                // manifests (proxy, TLS, cookies, UA). FFmpeg never opens a second remote connection.
                var assets=new Dictionary<string,string>();
                foreach(string line in output){
                    string remote=null,extension=".ts";
                    if(!line.StartsWith("#"))remote=line;
                    else if(line.StartsWith("#EXT-X-KEY:")||line.StartsWith("#EXT-X-MAP:")){remote=Regex.Match(line,"URI=\"([^\"]+)\"").Groups[1].Value;extension=line.StartsWith("#EXT-X-MAP:")?".mp4":".key";}
                    if(string.IsNullOrEmpty(remote)||assets.ContainsKey(remote))continue;
                    if(extension==".ts"&&new Uri(remote).AbsolutePath.EndsWith(".m4s",StringComparison.OrdinalIgnoreCase))extension=".m4s";
                    string local=Path.Combine(Path.GetTempPath(),"huahua-preview-"+Guid.NewGuid().ToString("N")+extension);
                    assets.Add(remote,local);result.temporaryAssets.Add(local);
                }
                if(assets.Count>10)throw new InvalidDataException("预览分段数量过多");
                await Task.WhenAll(assets.Select(x=>Download(x.Key,x.Value,token)));
                for(int i=0;i<output.Count;i++){
                    if(assets.TryGetValue(output[i],out string local))output[i]=Path.GetFileName(local);
                    else if(output[i].StartsWith("#EXT-X-KEY:")||output[i].StartsWith("#EXT-X-MAP:"))output[i]=Regex.Replace(output[i],"URI=\"([^\"]+)\"",m=>"URI=\""+Path.GetFileName(assets[m.Groups[1].Value])+"\"");
                }
                token.ThrowIfCancellationRequested();File.WriteAllLines(result.temporary,output);result.Url=new Uri(result.temporary).AbsoluteUri;result.Milliseconds=Math.Max(0,ms-(long)Math.Round(segments[start].Item1*1000));return result;
            }catch{result.Dispose();throw;}
        }
        return result;
    }
    private static Uri WebUri(Uri root,string value){var uri=new Uri(root,value);if(uri.Scheme!="https"&&uri.Scheme!="http")throw new InvalidDataException("预览分段不是 HTTP 视频地址");return uri;}
    private static string AbsoluteUris(string line,Uri root)=>Regex.Replace(line,"URI=\"([^\"]+)\"",m=>"URI=\""+WebUri(root,m.Groups[1].Value).AbsoluteUri+"\"");
    private static async Task Download(string url,string local,CancellationToken token)
    {
        var fetched=await Fetch(url,false,token);token.ThrowIfCancellationRequested();
        using var output=new FileStream(local,FileMode.CreateNew,FileAccess.Write,FileShare.None,16384,true);
        await output.WriteAsync(fetched.Item2,0,fetched.Item2.Length,token);
    }
    public void Dispose(){foreach(string path in temporaryAssets.Concat(new[]{temporary}).Where(x=>x!=null))try{File.Delete(path);}catch(IOException){} }
}
