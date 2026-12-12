using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Net;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;

namespace HuahuaToolboxV6
{
    internal static class MediaSources
    {
        private static string local, remote;
        private static readonly object gate = new object();
        private static string Folder { get { return Path.Combine(RuntimeLinksStore.GetDataRoot(), "MediaSources"); } }

        internal static void Initialize(string origin, string preset)
        {
            local = origin;
            remote = string.IsNullOrWhiteSpace(preset) ? "https://huahua-toolbox.duckdns.org" : preset.TrimEnd('/');
            Task.Run((Action)Refresh);
        }

        private static Dictionary<string,object> ReadSite(string origin)
        {
            Uri uri;
            if (!Uri.TryCreate(origin + "/api/v1/portal/site-info", UriKind.Absolute, out uri) ||
                (!uri.IsLoopback && uri.Scheme != Uri.UriSchemeHttps)) return null;
            try
            {
                var req = (HttpWebRequest)WebRequest.Create(uri);
                req.Timeout = req.ReadWriteTimeout = uri.IsLoopback ? 1200 : 5000;
                req.AllowAutoRedirect = false;
                if (uri.IsLoopback) req.Proxy = null;
                using (var response = req.GetResponse())
                using (var reader = new StreamReader(response.GetResponseStream()))
                {
                    var buffer = new char[262144];
                    int count = reader.ReadBlock(buffer,0,buffer.Length);
                    if (count == buffer.Length) return null;
                    var data = new JavaScriptSerializer().Deserialize<Dictionary<string,object>>(new string(buffer,0,count));
                    return data["siteConfig"] as Dictionary<string,object>;
                }
            }
            catch { return null; }
        }

        internal static void Refresh()
        {
            if (local == null) return;
            lock (gate)
            {
                try
                {
                    var cfg = ReadSite(local);
                    if (cfg == null || (JsonHelper.GetString(cfg,"filmSources","")=="" && JsonHelper.GetString(cfg,"musicSources","")==""))
                    {
                        var cloud = ReadSite(remote);
                        if (cloud != null && cloud.ContainsKey("filmSources")) cfg = cloud;
                        else if (cloud == null) return;
                    }
                    if (cfg == null || !cfg.ContainsKey("filmSources")) return;
                    Directory.CreateDirectory(Folder);
                    Save("film.json", JsonHelper.GetString(cfg,"filmSources",""));
                    Save("music.txt", JsonHelper.GetString(cfg,"musicSources",""));
                }
                catch (Exception ex) { System.Diagnostics.Debug.WriteLine(ex.Message); }
            }
        }

        private static void Save(string name, string value)
        {
            string file = Path.Combine(Folder,name);
            if (string.IsNullOrWhiteSpace(value)) { File.Delete(file); return; }
            if (File.Exists(file) && File.ReadAllText(file)==value) return;
            string tmp = file+"."+Guid.NewGuid().ToString("N");
            File.WriteAllText(tmp,value,new UTF8Encoding(false));
            if (File.Exists(file)) File.Replace(tmp,file,null);
            else File.Move(tmp,file);
        }

        internal static string MusicFile(string exe, string fallback)
        {
            try
            {
                string setting = Path.Combine(Folder,"music.txt");
                if (!File.Exists(setting)) return fallback;
                var ids = File.ReadAllText(setting).Split(',');
                var json = new JavaScriptSerializer { MaxJsonLength = 16*1024*1024 };
                string archive = Path.Combine(Path.GetDirectoryName(exe),"resources","app.asar");
                using (var reader = new BinaryReader(File.OpenRead(archive)))
                {
                    reader.ReadUInt32();
                    long start = 8L+reader.ReadUInt32();
                    reader.ReadUInt32();
                    int length = reader.ReadInt32();
                    if (length<1 || length>json.MaxJsonLength) return fallback;
                    var header=json.Deserialize<Dictionary<string,object>>(Encoding.UTF8.GetString(reader.ReadBytes(length)));
                    var files=(Dictionary<string,object>)header["files"];
                    var entry=(Dictionary<string,object>)files["sources.json"];
                    int size=Convert.ToInt32(entry["size"]);
                    if(size<1 || size>json.MaxJsonLength) return fallback;
                    reader.BaseStream.Position=start+Convert.ToInt64(entry["offset"]);
                    var bundle=(Dictionary<string,object>)json.DeserializeObject(Encoding.UTF8.GetString(reader.ReadBytes(size)));
                    var pool=((object[])bundle["sources"]).OfType<Dictionary<string,object>>().ToList();
                    var selected=ids.SelectMany(id=>pool.Where(row=>JsonHelper.GetString(row,"id","")==id)).ToArray();
                    if(selected.Length==0) return fallback;
                    Save("lx.json",json.Serialize(new { sources=selected }));
                    return Path.Combine(Folder,"lx.json");
                }
            }
            catch (Exception ex) { System.Diagnostics.Debug.WriteLine(ex.Message); return fallback; }
        }
    }
}
