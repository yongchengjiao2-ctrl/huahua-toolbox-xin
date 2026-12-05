using System;
using System.Collections.Generic;
using System.IO;
using System.Windows.Forms;

namespace MeowToolbox;
internal static class FilmLocalPlayback {
    internal static FilmPlayerWindow Open(string path,string title,IWin32Window owner=null) {
        var player=Create(path,title);if(owner is Form form)player.Show(form);else player.Show();return player;
    }
    internal static FilmPlayerWindow OpenAt(string path,string title,double seconds,IWin32Window owner=null) {
        var player=Create(path,title);player.ResumePosition=(long)Math.Max(1,seconds*1000);if(owner is Form form)player.Show(form);else player.Show();return player;
    }
    internal static FilmPlayerWindow Create(string path,string title) {
        string full=Path.GetFullPath(path);if(!File.Exists(full))throw new FileNotFoundException("视频文件不存在或已被移动。",full);
        var film=new FilmItem{Id="local:"+full,Name=string.IsNullOrWhiteSpace(title)?Path.GetFileName(full):title,Category="本机视频",Area="本地播放",Description="使用花花影视播放器查看本机视频，不提交影视片源，也不上传素材。",Lines=new List<FilmLine>{new FilmLine{Name="本机视频",Episodes=new List<FilmEpisode>{new FilmEpisode{Name="播放视频",Url=new Uri(full).AbsoluteUri}}}}};
        return new FilmPlayerWindow(film,0,0);
    }
}
