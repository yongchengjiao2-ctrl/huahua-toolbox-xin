using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Web.Script.Serialization;
namespace MeowToolbox;
internal sealed class FilmHistoryEntry
{
    public FilmItem film { get; set; }
    public string source { get; set; }
    public int line { get; set; } = -1;
    public int episode { get; set; } = -1;
    public string lineName { get; set; }
    public string episodeName { get; set; }
    public long position { get; set; }
    public long duration { get; set; }
}
internal sealed class FilmHistoryStore
{
    private readonly string path;
    private readonly JavaScriptSerializer json = new JavaScriptSerializer { MaxJsonLength = 4 * 1024 * 1024 };
    private List<FilmHistoryEntry> entries;
    internal FilmHistoryStore(string file) {
        path = file;
        try { entries = json.Deserialize<List<FilmHistoryEntry>>(File.ReadAllText(path)); } catch { }
        entries = (entries ?? new List<FilmHistoryEntry>()).Where(Valid).Take(60).ToList();
    }
    private static bool Valid(FilmHistoryEntry e) => e?.film != null && !string.IsNullOrWhiteSpace(e.film.Id) && FilmSourceCatalog.IsWebUrl(e.source);
    internal List<FilmHistoryEntry> Import(IEnumerable<FilmHistoryEntry> legacy) {
        bool changed = false;
        foreach(var e in (legacy ?? Enumerable.Empty<FilmHistoryEntry>()).Where(Valid).Take(60)) {
            if(entries.Any(x=>x.source==e.source && x.film.Id==e.film.Id)) continue;
            e.film.Lines = new List<FilmLine>(); entries.Add(e); changed = true;
        }
        entries = entries.Take(60).ToList(); if(changed) Save(); return entries;
    }
    internal void Record(FilmItem film, string source, int line, int episode, long position, long duration) {
        var compact = json.Deserialize<FilmItem>(json.Serialize(film)); compact.Lines = new List<FilmLine>();
        string name=film.Lines[line].Episodes[episode].Name; compact.Remark=name;
        entries.RemoveAll(x=>x.source==source && x.film.Id==film.Id);
        entries.Insert(0,new FilmHistoryEntry { film=compact,source=source,line=line,episode=episode,lineName=film.Lines[line].Name,episodeName=name,position=Math.Max(0,position),duration=Math.Max(0,duration) });
        entries=entries.Take(60).ToList(); Save();
    }
    private void Save() {
        Directory.CreateDirectory(Path.GetDirectoryName(path)); string temp=path+".tmp";
        File.WriteAllText(temp,json.Serialize(entries));
        if(File.Exists(path)) File.Replace(temp,path,null); else File.Move(temp,path);
    }
}
