using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace MeowToolbox;

// Independent, bounded thumbnail decoder: never seeks the active playback instance.
internal sealed class FilmTimelinePreview : Form
{
    private readonly PictureBox picture=new PictureBox{Location=new Point(4,4),Size=new Size(256,144),SizeMode=PictureBoxSizeMode.Zoom,BackColor=Color.FromArgb(12,14,17)};
    private readonly Label caption=new Label{Location=new Point(4,150),Size=new Size(256,25),TextAlign=ContentAlignment.MiddleCenter,ForeColor=Color.White};
    private readonly Label hint=new Label{Location=new Point(4,61),Size=new Size(256,30),TextAlign=ContentAlignment.MiddleCenter,ForeColor=Color.Silver,BackColor=Color.FromArgb(12,14,17)};
    private readonly System.Windows.Forms.Timer debounce=new System.Windows.Forms.Timer{Interval=140};
    private readonly SemaphoreSlim decoderGate=new SemaphoreSlim(1);
    private readonly Dictionary<long,byte[]> cache=new Dictionary<long,byte[]>();
    private readonly Queue<long> cacheOrder=new Queue<long>();
    private CancellationTokenSource request;
    private string source="";
    private long target=-1,frameTarget=-1;
    private readonly System.Windows.Forms.Timer watchdog=new System.Windows.Forms.Timer{Interval=250};
    private DateTime requestedAt;
    private int revision;
    internal long TargetMilliseconds=>target;
    internal bool HasFrame=>picture.Image!=null;
    internal FilmTimelinePreview()
    {
        FormBorderStyle=FormBorderStyle.None;ShowInTaskbar=false;StartPosition=FormStartPosition.Manual;Size=new Size(264,181);BackColor=Color.FromArgb(45,51,57);Font=new Font("Segoe UI",10,FontStyle.Bold);
        Controls.AddRange(new Control[]{picture,caption,hint});hint.BringToFront();debounce.Tick+=delegate{debounce.Stop();Decode();};
        watchdog.Tick+=delegate{if((DateTime.UtcNow-requestedAt).TotalSeconds>=9){Cancel();hint.Text="预览连接超时，可按时间定位";hint.Visible=true;}};
        FormClosed+=delegate{Cancel();watchdog.Dispose();debounce.Dispose();picture.Image?.Dispose();picture.Image=null;cache.Clear();};
    }
    protected override bool ShowWithoutActivation=>true;
    protected override CreateParams CreateParams {get{var p=base.CreateParams;p.ExStyle|=0x08000000;return p;}}
    internal void Present(Form owner,string url,long milliseconds,Point anchor,Rectangle videoBounds)
    {
        milliseconds=Math.Max(0,milliseconds);
        long frame=milliseconds/250*250;
        bool changed=source!=url||frameTarget!=frame;
        if(source!=url){cache.Clear();cacheOrder.Clear();}
        source=url;target=milliseconds;frameTarget=frame;
        caption.Text=TimeSpan.FromMilliseconds(target).ToString(@"hh\:mm\:ss\.fff");
        int left=Math.Max(videoBounds.Left,Math.Min(videoBounds.Right-Width,anchor.X-Width/2));
        int top=Math.Max(videoBounds.Top,Math.Min(videoBounds.Bottom-Height,anchor.Y-Height-10));Location=new Point(left,top);
        if(!Visible)Show(owner);
        if(!changed)return;
        Cancel();picture.Image?.Dispose();picture.Image=null;hint.Visible=true;hint.Text="正在生成预览…";
        if(cache.TryGetValue(frameTarget,out var bytes)){Display(bytes);return;}
        requestedAt=DateTime.UtcNow;watchdog.Start();debounce.Start();
    }
    internal void Dismiss(){Cancel();Hide();target=frameTarget=-1;}
    private void Cancel(){++revision;watchdog.Stop();debounce.Stop();request?.Cancel();}
    private void Display(byte[] bytes)
    {
        using var stream=new MemoryStream(bytes);using var image=Image.FromStream(stream);
        var old=picture.Image;picture.Image=new Bitmap(image);old?.Dispose();hint.Visible=false;
    }
    private async void Decode()
    {
        int ticket=revision;long ms=frameTarget;string url=source;
        var cancellation=request=new CancellationTokenSource();cancellation.CancelAfter(8500);
        try {
            await decoderGate.WaitAsync(cancellation.Token);
            byte[] bytes;
            try{bytes=await Task.Run(async()=>{using var input=await FilmPreviewInput.Prepare(url,ms,cancellation.Token);return await ExtractFrame(input.Url,input.Milliseconds,cancellation.Token);},cancellation.Token);}finally{decoderGate.Release();}
            if(IsDisposed||ticket!=revision||cancellation.IsCancellationRequested)return;
            if(!cache.ContainsKey(ms)){cache[ms]=bytes;cacheOrder.Enqueue(ms);while(cacheOrder.Count>96)cache.Remove(cacheOrder.Dequeue());}
            watchdog.Stop();Display(bytes);
        }catch(Exception ex){if(!IsDisposed&&ticket==revision){watchdog.Stop();hint.Text=ex is OperationCanceledException?"预览超时，可按时间定位":ex is System.Net.Http.HttpRequestException?"片源拒绝预览请求":"该位置暂时无法预览";hint.Visible=true;}}
        finally{if(request==cancellation)request=null;cancellation.Dispose();}
    }
    internal static async Task<byte[]> ExtractFrame(string url,long milliseconds,CancellationToken cancellation)
    {
        string exe=FilmRuntimePaths.ResolveFfmpegExecutable();
        if(string.IsNullOrEmpty(exe)||!File.Exists(exe))throw new FileNotFoundException("预览组件缺失",exe??"ffmpeg.exe");
        if(!Uri.TryCreate(url,UriKind.Absolute,out var uri)||!(uri.Scheme=="http"||uri.Scheme=="https"||uri.IsFile))throw new InvalidDataException("不支持的预览地址");
        string input=uri.IsFile?uri.LocalPath:uri.AbsoluteUri;
        string network=uri.IsFile?"":"-rw_timeout 6000000 -user_agent Mozilla/5.0 ";
        if(uri.IsFile&&uri.LocalPath.EndsWith(".m3u8",StringComparison.OrdinalIgnoreCase))network+="-protocol_whitelist file,http,https,tcp,tls,crypto -allowed_extensions ALL ";
        // Input seeking with transcoding keeps ffmpeg's accurate_seek enabled: decode/discard to the chosen timestamp.
        var info=new ProcessStartInfo(exe,"-nostdin -hide_banner -loglevel error -threads 1 "+network+"-ss "+(milliseconds/1000d).ToString("F3",CultureInfo.InvariantCulture)+" -i "+Quote(input)+" -frames:v 1 -an -sn -vf \"scale=256:144:force_original_aspect_ratio=decrease,pad=256:144:(ow-iw)/2:(oh-ih)/2\" -filter_threads 1 -threads 1 -f image2pipe -vcodec png pipe:1") {UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,RedirectStandardError=true};
        using var process=new Process{StartInfo=info};cancellation.ThrowIfCancellationRequested();process.Start();
        try {
        try{process.PriorityClass=ProcessPriorityClass.BelowNormal;}catch{}
        using var registration=cancellation.Register(()=>{try{if(!process.HasExited)process.Kill();}catch{}});
        var errors=process.StandardError.ReadToEndAsync();
        using var output=new MemoryStream();byte[] buffer=new byte[16384];int read;
        while((read=await process.StandardOutput.BaseStream.ReadAsync(buffer,0,buffer.Length,cancellation))>0){output.Write(buffer,0,read);if(output.Length>2*1024*1024){try{process.Kill();}catch{}throw new InvalidDataException("预览图过大");}}
        await Task.Run(()=>process.WaitForExit());string decodeErrors=await errors;cancellation.ThrowIfCancellationRequested();
        if(process.ExitCode!=0||output.Length==0)throw new InvalidDataException("片源未提供该时间点的画面",new Exception(decodeErrors));
        return output.ToArray();
        }finally{try{if(!process.HasExited)process.Kill();}catch{}}
    }
    private static string Quote(string value)
    {
        var result=new System.Text.StringBuilder("\"");int slashes=0;
        foreach(char c in value){if(c=='\\'){slashes++;continue;}result.Append('\\',c=='"'?slashes*2+1:slashes);result.Append(c);slashes=0;}
        result.Append('\\',slashes*2);return result.Append('"').ToString();
    }
}
