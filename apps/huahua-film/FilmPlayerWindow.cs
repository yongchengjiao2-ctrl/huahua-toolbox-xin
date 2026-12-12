using System;
using System.Drawing;
using System.Collections.Generic;
using System.IO;
using System.Runtime.InteropServices;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;
using LibVLCSharp.Shared;
using LibVLCSharp.WinForms;

namespace MeowToolbox;
internal sealed class FilmPlayerWindow : Form
{
    private static readonly Color Ink = FilmTheme.Ink, Surface = FilmTheme.Surface, Accent = FilmTheme.Accent, Muted = FilmTheme.Muted;
    private readonly FilmItem film;
    private readonly FilmLine line;
    private int episode;
    private LibVLC vlc;
    private MediaPlayer player;
    private readonly VideoView view = new VideoView { BackColor = Color.Black };
    private readonly Panel header = new Panel { BackColor = Ink }, sidebar = new Panel { BackColor = Surface }, controls = new Panel { BackColor = Ink }, compactBar = new Panel { BackColor = Ink };
    private readonly Label status = new Label { ForeColor = Muted, AutoEllipsis = true,Font=new Font("Microsoft YaHei UI",8) };
    private readonly Label title = new Label { ForeColor = Color.White, AutoEllipsis = true, Font = new Font("Microsoft YaHei UI", 17f, FontStyle.Bold) };
    private readonly Label volumeLabel = new Label {Text="音量",ForeColor=Muted,TextAlign=ContentAlignment.MiddleCenter};
    private long snapshotTime,snapshotLength;
    private int sampling;
    private bool snapshotSeekable;
    private long pendingSeek=-1;
    private int seekRevision;
    private DateTime seekRequestedAt;
    private bool seekIssued;
    private FilmTimelinePreview timelinePreview;
    private int hoverPaintTicks;
    private int decodedFrames,lostFrames;
    private Task initialization;
    private readonly Label time = new Label { ForeColor = Muted, Text = "00:00 / 00:00", TextAlign = ContentAlignment.MiddleLeft };
    private readonly FlowLayoutPanel episodes = new FlowLayoutPanel { AutoScroll = false, BackColor = Surface, Padding = new Padding(0, 4, 0, 0) };
    private readonly Label episodePageLabel = new Label { ForeColor = Muted, TextAlign = ContentAlignment.MiddleCenter };
    private readonly Button episodePrevious, episodeNext;
    private int episodePage, episodePageSize = 12, speedIndex = 1;
    private volatile int desiredVolume = 80;
    private readonly FilmSlider seek = new FilmSlider {CommitOnRelease=true,Timeline=true,Enabled=false}, volume = new FilmSlider { Value = .8f };
    private readonly Button pause, boss, mini, full, close, minimize, previous, next, retry;
    private readonly Label compactHint = new Label { ForeColor = Muted, Font = new Font("Microsoft YaHei UI", 8) };
    private readonly Button speed;
    private readonly ToolTip transportTips=new ToolTip();
    private readonly System.Windows.Forms.Timer timer = new System.Windows.Forms.Timer { Interval = 50 };
    private readonly SemaphoreSlim playbackGate = new SemaphoreSlim(1);
    private readonly Panel fullscreenActions = new Panel { BackColor = Ink };
    private bool escapeDown, fullscreenKeyDown, spaceDown;
    private FilmLoadingOverlay loadingOverlay;
    private float bufferPercent;
    private bool firstFrame;
    private long receivedBytes;
    private DateTime sampledAt;
    private double bytesPerSecond;
    private volatile string nativeError = "";
    private bool closeReady;
    private DateTime playbackStarted;
    private bool playbackFailed;
    private bool playbackEnded;
    private FilmHoverControls hoverControls;
    private Point lastCursorPosition;
    private DateTime cursorMovedAt = DateTime.UtcNow;
    private bool cursorHidden;
    private readonly ContextMenuStrip videoMenu = new ContextMenuStrip { BackColor = Surface, ForeColor = Color.White, ShowImageMargin = false, Renderer=new FilmMenuRenderer(),Padding=new Padding(3),Font=new Font("Microsoft YaHei UI",9) };
    private bool initialized, clickHeld, clickDragged;
    private Point clickOrigin, windowOrigin;
    private MouseButtons clickButton;
    private bool dismissClick;
    private FilmResizeGrip[] resizeGrips;
    private volatile bool closing, pointerInside = true, manuallyPaused, mediaLoaded;
    private bool bossMode, miniMode, concealed, changingMode, fullScreen, hoverSuspended;
    private Rectangle normalBounds, standardBounds;
    private int playGeneration, ticks;
    internal event Action PrivacyRequested;
    internal event Action<int,long,long> WatchProgress;
    internal long ResumePosition { get; set; }
    private int playingEpisode = -1;
    private CancellationTokenSource previewWarm;
    private DateTime historySavedAt;
    private void SaveWatchProgress(bool force = false) {
        if (playingEpisode < 0 || snapshotTime <= 0 || ResumePosition > 0 || pendingSeek >= 0) return;
        if (!force && (DateTime.UtcNow-historySavedAt).TotalSeconds < 5) return;
        WatchProgress?.Invoke(playingEpisode,snapshotTime,snapshotLength); historySavedAt=DateTime.UtcNow;
    }
    internal bool IsConcealed => concealed;

    internal FilmPlayerWindow(FilmItem item, int sourceLine, int episodeIndex)
    {
        film = item; line = item.Lines[sourceLine]; episode = episodeIndex;
        Text = "花花影视"; FormBorderStyle = FormBorderStyle.None; Size = new Size(1220, 770); MinimumSize = new Size(960, 600);
        StartPosition = FormStartPosition.CenterScreen; BackColor = Ink; ForeColor = Color.White; Font = new Font("Microsoft YaHei UI", 9f); KeyPreview = true;
        BrandAssets.ApplyWindowIcon(this); Controls.AddRange(new Control[] { view, sidebar, controls, header, compactBar });
        var logo = new PictureBox { Image = FilmTheme.Logo, SizeMode = PictureBoxSizeMode.Zoom, BackColor = Ink }; logo.SetBounds(22, 17, 34, 34); header.Controls.Add(logo);
        var brand = MakeLabel("花花影视", 14, Color.White, true); brand.SetBounds(64, 15, 120, 24); header.Controls.Add(brand);
        var caption = MakeLabel(film.Name, 8.5f, Muted); caption.AutoEllipsis = true; caption.SetBounds(65, 39, 360, 18); header.Controls.Add(caption);
        header.Paint += (s, e) => { using var line = new Pen(FilmTheme.Line); e.Graphics.DrawLine(line, 0, header.Height - 1, header.Width, header.Height - 1); };
        logo.MouseDown += Drag;
        boss = MakeButton("◈  防老板模式", () => SetBossMode(!bossMode)); boss.Size = new Size(130, 34); header.Controls.Add(boss);
        mini = MakeButton("▣  小窗播放", () => SetMiniMode()); header.Controls.Add(mini);
        minimize = MakeButton("—", () => WindowState = FormWindowState.Minimized); close = MakeButton("×", Close); header.Controls.Add(minimize); header.Controls.Add(close);
        header.MouseDown += Drag; brand.MouseDown += Drag; caption.MouseDown += Drag;
        compactHint.SetBounds(12, 5, 325, 20); compactBar.Controls.Add(compactHint); compactHint.MouseDown += Drag; compactBar.MouseDown += Drag;
        var switchMode = MakeButton("切换模式", () => { if(bossMode) SetMiniMode(); else SetBossMode(true); }); switchMode.SetBounds(384, 1, 86, 28); switchMode.Anchor = AnchorStyles.Top | AnchorStyles.Right;
        var back = MakeButton("还原", () => SetBossMode(false)); back.SetBounds(480, 1, 64, 28); back.Anchor = AnchorStyles.Top | AnchorStyles.Right;
        var dismiss = MakeButton("×", Close); dismiss.SetBounds(550, 1, 40, 28); dismiss.Anchor = AnchorStyles.Top | AnchorStyles.Right;
        compactBar.Size = new Size(600, 30); compactBar.Controls.AddRange(new Control[] { switchMode, back, dismiss });
        title.Text = film.Name; sidebar.Controls.Add(title);
        var meta = MakeLabel(string.Join(" · ", new[] { film.Year, film.Area, film.Category }), 9, Muted); meta.SetBounds(24, 80, 245, 28); meta.AutoEllipsis = true; sidebar.Controls.Add(meta);
        var badge = MakeLabel("线路 · " + line.Name, 8.5f, FilmTheme.AccentText); badge.SetBounds(24, 119, 245, 22); sidebar.Controls.Add(badge);
        var summary = MakeLabel(film.Description ?? "", 9, Muted); summary.SetBounds(24, 158, 245, 66); summary.AutoEllipsis = true; sidebar.Controls.Add(summary);
        var section = MakeLabel("选集", 12, Color.White, true); section.SetBounds(24, 248, 140, 30); sidebar.Controls.Add(section);
        var count = MakeLabel(line.Episodes.Count + " 集", 9, Muted); count.SetBounds(200, 253, 72, 24); sidebar.Controls.Add(count); sidebar.Controls.Add(episodes);
        for (int n = 0; n < line.Episodes.Count; n++) { int index = n; var b = MakeButton(line.Episodes[n].Name, () => { episode = index; Play(); }); b.Size = new Size(113, 40); b.Margin = new Padding(0, 0, 9, 9); b.Tag = n; episodes.Controls.Add(b); }
        episodePrevious = MakeButton("‹", () => { episodePage--; RefreshEpisodePage(); }); episodeNext = MakeButton("›", () => { episodePage++; RefreshEpisodePage(); }); sidebar.Controls.AddRange(new Control[] { episodePrevious, episodePageLabel, episodeNext });
        pause = MakeTransportButton("pause", "暂停 / 继续", TogglePause);
        previous = MakeTransportButton("previous", "上一集", () => { if (episode > 0) { episode--; Play(); } }); next = MakeTransportButton("next", "下一集", () => { if (episode + 1 < line.Episodes.Count) { episode++; Play(); } });
        retry = MakeTransportButton("retry", "重新加载", () => Play()); full = MakeTransportButton("fullscreen", "全屏", ToggleFullScreen);
        speed = MakeButton("1×", ChangeSpeed); speed.BackColor=Ink;speed.AccessibleName="倍速";
        foreach(var button in new[]{pause,previous,next,speed,retry,full})transportTips.SetToolTip(button,button.AccessibleName);
        volume.Changed += delegate { SetVolume(volume.Value); };
        seek.Changed += delegate { SeekToMilliseconds(seek.TargetMilliseconds); };
        WirePreview(seek);
        controls.Controls.AddRange(new Control[] { status, seek, pause, previous, next, time, volumeLabel, volume, speed, retry, full });
        var exitFull = MakeButton("退出全屏", () => { if(fullScreen) ToggleFullScreen(); }); exitFull.SetBounds(8, 7, 104, 34);
        var fullMin = MakeButton("最小化", () => { if(fullScreen) ToggleFullScreen(); WindowState=FormWindowState.Minimized; }); fullMin.SetBounds(120,7,80,34);
        var fullClose = MakeButton("关闭", Close); fullClose.SetBounds(208,7,70,34);
        fullscreenActions.Controls.AddRange(new Control[]{exitFull,fullMin,fullClose}); Controls.Add(fullscreenActions);
        videoMenu.Items.Add("还原正常模式", null, (s,e) => SetBossMode(false));
        videoMenu.Items.Add("无边框小窗播放", null, (s,e) => SetMiniMode());
        videoMenu.Items.Add("防老板模式", null, (s,e) => SetBossMode(true));
        videoMenu.Items.Add(new ToolStripSeparator());
        var opacityMenu = new ToolStripMenuItem("不透明度");
        foreach(int percent in new[]{100,85,70,50,30}) { int value=percent; var choice=new ToolStripMenuItem(percent+"%") { Checked=percent==100 }; choice.Click+=(s,e)=>{ Opacity=value/100d; foreach(ToolStripMenuItem item in opacityMenu.DropDownItems)item.Checked=item==choice; }; opacityMenu.DropDownItems.Add(choice); }
        videoMenu.Items.Add(opacityMenu);
        videoMenu.Items.Add("暂停 / 继续", null, (s,e)=>{manuallyPaused=!manuallyPaused;pause.Text=manuallyPaused?"▶ 继续":"Ⅱ 暂停";ApplyPlaybackState();});
        videoMenu.Items.Add("关闭播放器", null, (s,e)=>Close());
        videoMenu.Items.Add("返回选片 / 换源", null, (s,e)=>Close());
        foreach(ToolStripItem menuEntry in videoMenu.Items)if(!(menuEntry is ToolStripSeparator))menuEntry.Padding=new Padding(4,2,8,2);
        opacityMenu.DropDown.Renderer=videoMenu.Renderer;opacityMenu.DropDown.BackColor=Surface;opacityMenu.DropDown.ForeColor=Color.White;
        foreach(ToolStripItem menuEntry in opacityMenu.DropDownItems){menuEntry.Padding=new Padding(4,2,8,2);menuEntry.ForeColor=Color.White;}
        videoMenu.Closed+=(sender,e)=>{if(e.CloseReason==ToolStripDropDownCloseReason.AppClicked){dismissClick=true;clickHeld=false;}};
        videoMenu.Opening+=delegate{DismissPreview();videoMenu.Items[0].Enabled=bossMode||miniMode;videoMenu.Items[5].Text=manuallyPaused?"继续播放":"暂停播放";};
        Resize += delegate { DismissPreview();LayoutPlayer(); if (bossMode && WindowState == FormWindowState.Minimized) { hoverSuspended = true; Conceal(); } };
        KeyDown += (s, e) => { if(e.KeyCode==Keys.Space){if(!spaceDown)TogglePause();spaceDown=true;e.Handled=e.SuppressKeyPress=true;return;} if (e.KeyCode == Keys.F11) { fullscreenKeyDown=true;ToggleFullScreen(); } if (e.KeyCode == Keys.Escape) { escapeDown=true;HandleEscape(); } if (e.KeyCode == Keys.F11 || e.KeyCode == Keys.Escape) e.Handled = e.SuppressKeyPress = true; };
        Shown += async delegate {
            if (initialized) return; initialized = true;
            try {
                string libvlcDir = FilmRuntimePaths.ResolveLibVlcDirectory();
                if (string.IsNullOrEmpty(libvlcDir)) libvlcDir = LibVlcInstaller.InstallWithDialog(this);
                if (string.IsNullOrEmpty(libvlcDir)) {
                    string currentUrl = (episode >= 0 && episode < line.Episodes.Count) ? line.Episodes[episode].Url : "";
                    if (!FilmRuntimePaths.ShowLibVlcMissingDialog(this, currentUrl, film.Name, out libvlcDir)) {
                        if (!closing) PlaybackError("未检测到 LibVLC 视频解码组件（libvlc.dll），请先指定本地 VLC/libvlc 目录");
                        return;
                    }
                }
                timer.Start();playbackStarted=DateTime.UtcNow;UpdateLoadingOverlay();
                initialization=Task.Run(()=>{
                    Core.Initialize(libvlcDir);
                    vlc=new LibVLC(FilmAudioProfile.PlayerOptions);
                    player=new MediaPlayer(vlc){EnableHardwareDecoding=true,EnableMouseInput=false,EnableKeyInput=false};player.Volume=desiredVolume;
                });
                await initialization;if(closing)return;VlcViewBinding.Attach(view,player);
                vlc.Log += (sender,e) => { if(e.Level==LogLevel.Error)nativeError=e.Message; };
                player.Buffering += (sender,e) => { int generation=playGeneration;float value=e.Cache;Ui(()=>{if(generation==playGeneration&&!playbackFailed)bufferPercent=Math.Max(0,Math.Min(100,value));}); };
                player.Playing += delegate { Ui(()=>{QueuePlayer(ApplyAudioSettings);if (!pointerInside || manuallyPaused) ApplyPlaybackState();}); };
                player.EncounteredError += delegate { Ui(() => PlaybackError(ConnectionFailure(nativeError))); };
                player.EndReached += delegate { Ui(() => { if(pendingSeek>=0)return; if (episode + 1 < line.Episodes.Count) { episode++; Play(); } else { playbackEnded=true;snapshotTime=snapshotLength;snapshotSeekable=snapshotLength>0;pause.Text="▶ 重播";status.Text = "本片已播放完毕，可拖动时间线重新观看"; } }); };
                Play();
            } catch (Exception ex) { if(!closing)PlaybackError("播放器初始化失败：" + ex.Message); }
        };
        timer.Tick += delegate {
            PollPlayerKeys();
            UpdateBossControls(Cursor.Position,DateTime.UtcNow);
            if (Visible) PollVideoClick();
            UpdateResizeGrips();
            if (bossMode && !changingMode && !hoverSuspended && !videoMenu.Visible && !clickHeld) UpdateHover(Cursor.Position);
            if (++ticks % 10 != 0) return;
            UpdateLoadingStatus();
            if (!playbackFailed && pointerInside && !manuallyPaused && playbackStarted != default && !firstFrame && (DateTime.UtcNow-playbackStarted).TotalSeconds>25) PlaybackError("当前线路长时间没有返回画面");

        };
        FormClosing += async (s,e) => {
            if(closeReady)return;
            e.Cancel=true;
            if(closing)return;
            SaveWatchProgress(true); previewWarm?.Cancel(); previewWarm?.Dispose(); previewWarm=null; closing=true; ++playGeneration; timer.Stop(); RestoreCursor(); hoverControls?.Close(); loadingOverlay?.Close(); timelinePreview?.Close(); if(resizeGrips!=null)foreach(var grip in resizeGrips)grip.Close(); Hide();
            // The video HWND must stay alive until native output has completely stopped.
            if(initialization!=null)try{await initialization;}catch{}
            await playbackGate.WaitAsync();
            try {
                await Task.Run(()=>player?.Stop());
                VlcViewBinding.Detach(view);
                await Task.Run(()=>{player?.Dispose();vlc?.Dispose();});
            } finally { playbackGate.Release(); closeReady=true; Close(); }
        };
        FormClosed += delegate { timer.Dispose(); videoMenu.Dispose();transportTips.Dispose(); };
        VisibleChanged += delegate { if(!Visible){RestoreCursor();hoverControls?.Hide();loadingOverlay?.Hide();DismissPreview();if(resizeGrips!=null)foreach(var grip in resizeGrips)grip.Hide();}else UpdateLoadingOverlay(); };
        LocationChanged += delegate { PositionLoadingOverlay();DismissPreview(); };
        LayoutPlayer();
    }
    private static string Clock(long ms) => TimeSpan.FromMilliseconds(Math.Max(0, ms)).ToString(ms >= 3600000 ? @"hh\:mm\:ss" : @"mm\:ss");
    internal Func<int,HashSet<string>,Task<string>> FindAlternative;
    private readonly HashSet<string> failedUrls = new HashSet<string>();
    private string activeUrl;
    private async void PlaybackError(string message)
    {
        if(playbackFailed || closing)return;
        if (FindAlternative != null && !firstFrame && activeUrl != null && failedUrls.Count < 3 && failedUrls.Add(activeUrl)) {
            playbackFailed = true;
            int generation = playGeneration;
            status.Text = "当前线路不可用，正在查找同一集的其他片源…";
            UpdateLoadingOverlay();
            string alternate = null;
            try { alternate = await FindAlternative(episode, new HashSet<string>(failedUrls)); }
            catch (Exception ex) { System.Diagnostics.Debug.WriteLine(ex.Message); }
            if (closing || IsDisposed || generation != playGeneration) return;
            if (alternate != null) { Play(true, alternate); return; }
        }
        playbackFailed=true; status.Text=message+" · 可重新加载或更换片源";
        pause.Text="播放失败"; UpdateLoadingOverlay();
        if((bossMode || miniMode) && Visible) { SetBossMode(false); Reveal(); }
    }
    private static Label MakeLabel(string text, float size, Color color, bool bold = false) => new Label { Text = text, ForeColor = color, Font = new Font("Microsoft YaHei UI", size, bold ? FontStyle.Bold : FontStyle.Regular) };
    private static Button MakeTransportButton(string icon,string name,Action action){var b=new FilmTransportButton(icon){AccessibleName=name,Text=name,BackColor=Ink,ForeColor=Color.FromArgb(241,241,241)};b.Click+=delegate{action();};return b;}
    private static Button MakeButton(string text, Action action) { var b = new RoundedButton { Text = text, BackColor = FilmTheme.Raised, ForeColor = Color.FromArgb(236, 236, 240), Radius = 12, Cursor = Cursors.Hand, Size = new Size(88, 34) }; b.FlatAppearance.MouseOverBackColor = FilmTheme.RaisedHover; b.Click += delegate { action(); }; return b; }
    private void LayoutPlayer()
    {
        if (header == null) return;
        SuspendLayout(); int w = ClientSize.Width, h = ClientSize.Height;
        bool compact = bossMode || miniMode; header.Visible = sidebar.Visible = controls.Visible = !compact && !fullScreen; compactBar.Visible = false;
        if (compact) view.Bounds = ClientRectangle;
        else if (fullScreen) view.SetBounds(0,48,w,Math.Max(1,h-48));
        else {
            header.SetBounds(0, 0, w, 68); mini?.SetBounds(w - 375, 17, 115, 34); boss?.SetBounds(w - 250, 17, 138, 34); minimize?.SetBounds(w - 99, 17, 40, 34); close?.SetBounds(w - 53, 17, 40, 34);
            sidebar.SetBounds(w - 294, 68, 294, Math.Max(1, h - 68)); title.SetBounds(24, 23, 246, 52); episodes.SetBounds(24, 291, 258, Math.Max(49, sidebar.Height - 350));
            episodePageSize = Math.Max(2, (episodes.Height - 4) / 49 * 2); RefreshEpisodePage();
            episodePrevious?.SetBounds(24, sidebar.Height - 48, 50, 30); episodePageLabel.SetBounds(86, sidebar.Height - 48, 112, 30); episodeNext?.SetBounds(211, sidebar.Height - 48, 50, 30);
            int stage = w - 294; view.SetBounds(0, 68, stage, Math.Max(1, h - 162)); controls.SetBounds(0, h - 94, stage, 94);
            seek.SetBounds(20,0,stage-40,18);pause?.SetBounds(16,24,40,38);previous?.SetBounds(62,26,32,34);next?.SetBounds(100,26,32,34);
            time.SetBounds(148,31,150,26);volumeLabel.SetBounds(stage-292,31,36,24);volume.SetBounds(stage-252,35,64,18);
            speed?.SetBounds(stage-178,26,76,34);retry?.SetBounds(stage-96,26,36,34);full?.SetBounds(stage-52,26,36,34);
            status.SetBounds(24,72,stage-48,18);

        }
        fullscreenActions.Visible = fullScreen; fullscreenActions.SetBounds(0,0,w,48); if(fullScreen)fullscreenActions.BringToFront();
        ResumeLayout(); PositionLoadingOverlay();
    }
    [DllImport("user32.dll")] private static extern short GetAsyncKeyState(int key);
    [DllImport("user32.dll")] private static extern IntPtr GetForegroundWindow();
    private void HandleEscape(){if(fullScreen)ToggleFullScreen();else{hoverSuspended=true;Conceal();}}
    private Keys repeatingArrow;
    private DateTime nextArrowAt;
    private bool CanUseArrowKeys => Visible && !concealed && !closing && !videoMenu.Visible;
    private void ApplyArrowKey(Keys key) {
        if(key==Keys.Up || key==Keys.Down) SetVolume(Math.Max(0,Math.Min(1,desiredVolume/100f+(key==Keys.Up?.05f:-.05f))));
        else if(snapshotSeekable && snapshotLength>0) SeekToMilliseconds(TimelineTime+(key==Keys.Right?5000:-5000));
    }
    private void RepeatArrow(Keys key, DateTime now) {
        if(key==Keys.None || !CanUseArrowKeys){repeatingArrow=Keys.None;return;}
        if(key!=repeatingArrow){repeatingArrow=key;nextArrowAt=now.AddMilliseconds(350);ApplyArrowKey(key);}
        else if(now>=nextArrowAt){nextArrowAt=now.AddMilliseconds(150);ApplyArrowKey(key);}
    }
    private void PollPlayerKeys()
    {
        bool esc=(GetAsyncKeyState(27)&0x8000)!=0,f11=(GetAsyncKeyState(122)&0x8000)!=0,space=(GetAsyncKeyState(32)&0x8000)!=0;
        if(Visible&&(GetForegroundWindow()==Handle || (hoverControls?.Visible==true&&GetForegroundWindow()==hoverControls.Handle))){if(space&&!spaceDown)TogglePause();if(esc&&!escapeDown)HandleEscape();if(f11&&!fullscreenKeyDown)ToggleFullScreen();}
        bool foreground=GetForegroundWindow()==Handle || (hoverControls?.Visible==true&&GetForegroundWindow()==hoverControls.Handle);
        Keys arrow=Keys.None;
        if(foreground && (ModifierKeys&(Keys.Control|Keys.Alt|Keys.Shift))==0)
            foreach(Keys key in new[]{Keys.Left,Keys.Right,Keys.Up,Keys.Down})if((GetAsyncKeyState((int)key)&0x8000)!=0){arrow=key;break;}
        RepeatArrow(arrow,DateTime.UtcNow);
        escapeDown=esc;fullscreenKeyDown=f11;spaceDown=space;
    }
    [DllImport("user32.dll")] private static extern IntPtr WindowFromPoint(Point point);
    [DllImport("user32.dll")] private static extern IntPtr GetAncestor(IntPtr window,uint flags);
    private void PollVideoClick()
    {
        MouseButtons button=(GetAsyncKeyState(2)&0x8000)!=0?MouseButtons.Right:(GetAsyncKeyState(1)&0x8000)!=0?MouseButtons.Left:MouseButtons.None;
        if(button!=MouseButtons.None&&!clickHeld&&!videoMenu.Visible&&GetAncestor(WindowFromPoint(Cursor.Position),2)!=Handle)return;
        HandleVideoPointer(Cursor.Position,button);
    }
    private void HandleVideoPointer(Point point,MouseButtons button)
    {
        bool down=button!=MouseButtons.None;
        if(dismissClick){if(!down)dismissClick=false;return;}
        if(videoMenu.Visible){
            if(button==MouseButtons.Left&&!videoMenu.Bounds.Contains(point)){videoMenu.Close();clickHeld=false;dismissClick=true;}
            return;
        }
        if(!Visible||changingMode)return;
        if(hoverControls?.Visible==true&&hoverControls.Bounds.Contains(point) || resizeGrips!=null&&Array.Exists(resizeGrips,g=>g.Visible&&g.Bounds.Contains(point))){clickHeld=false;return;}
        if(!view.RectangleToScreen(view.ClientRectangle).Contains(point)&&!clickHeld)return;
        if(down&&!clickHeld){clickHeld=true;clickDragged=false;clickButton=button;clickOrigin=point;windowOrigin=Location;}
        else if(down&&clickHeld){
            if(Math.Abs(point.X-clickOrigin.X)+Math.Abs(point.Y-clickOrigin.Y)>5)clickDragged=true;
            if(clickDragged&&clickButton==MouseButtons.Left&&!fullScreen&&(bossMode||miniMode))Location=new Point(windowOrigin.X+point.X-clickOrigin.X,windowOrigin.Y+point.Y-clickOrigin.Y);
        }else if(!down&&clickHeld){clickHeld=false;if(!clickDragged&&Bounds.Contains(point)){if(clickButton==MouseButtons.Right)videoMenu.Show(point);else if(clickButton==MouseButtons.Left)TogglePause();}}
    }
    private void UpdateResizeGrips()
    {
        bool show=(bossMode||miniMode)&&Visible&&!concealed&&!fullScreen&&!closing;
        if(!show){if(resizeGrips!=null)foreach(var grip in resizeGrips)grip.Hide();return;}
        if(resizeGrips==null){resizeGrips=new FilmResizeGrip[4];for(int i=0;i<4;i++)resizeGrips[i]=new FilmResizeGrip(this,i,active=>{changingMode=active;clickHeld=false;if(active){DismissPreview();videoMenu.Close();}else{pointerInside=true;}});}
        foreach(var grip in resizeGrips)grip.Align();
    }
    private void RefreshEpisodePage()
    {
        int pages = Math.Max(1, (line.Episodes.Count + episodePageSize - 1) / episodePageSize); episodePage = Math.Max(0, Math.Min(pages - 1, episodePage));
        episodes.SuspendLayout(); foreach (Control b in episodes.Controls) b.Visible = (int)b.Tag / episodePageSize == episodePage; episodes.ResumeLayout();
        episodePageLabel.Text = (episodePage + 1) + " / " + pages;
        if (episodePrevious != null) episodePrevious.Enabled = episodePage > 0; if (episodeNext != null) episodeNext.Enabled = episodePage + 1 < pages;
    }
    private void SetBossMode(bool enabled)
    {
        DismissPreview();RestoreCursor(); hoverControls?.Hide(); cursorMovedAt=DateTime.UtcNow;lastCursorPosition=Cursor.Position;
        changingMode = true;
        try {
        if (fullScreen) ToggleFullScreen();
            bool wasCompact = bossMode || miniMode;
            bossMode = enabled; miniMode = false; hoverSuspended = false;
            if (enabled) {
                if (!wasCompact) standardBounds = Bounds; MinimumSize = new Size(360, 240); Size = new Size(600, 368);
                var area = Screen.FromPoint(Cursor.Position).WorkingArea;
                Location = new Point(Math.Max(area.Left, Math.Min(area.Right - Width, Cursor.Position.X - Width / 2)), Math.Max(area.Top, Math.Min(area.Bottom - Height, Cursor.Position.Y - 50)));
                SetTaskbarPresence(false); TopMost = true; pointerInside = true; compactHint.Text = "防老板 · 移出隐藏，移回原位续播"; PrivacyRequested?.Invoke();
            } else { TopMost = false; MinimumSize = new Size(960, 600); if(wasCompact && standardBounds.Width>0)Bounds = standardBounds; SetTaskbarPresence(true); pointerInside = true; }
            LayoutPlayer(); ApplyPlaybackState();
        } finally { changingMode = false; }
    }
    private void SetMiniMode()
    {
        DismissPreview();RestoreCursor();hoverControls?.Hide();
        changingMode = true;
        try {
            if(fullScreen) ToggleFullScreen(); if (!bossMode && !miniMode) standardBounds = Bounds;
            bossMode = false; miniMode = true; hoverSuspended = false; concealed = false; pointerInside = true;
            MinimumSize = new Size(360, 240); Size = new Size(600, 368); SetTaskbarPresence(true); TopMost = true;
            compactHint.Text = "小窗播放 · 拖动此处移动窗口"; Show(); LayoutPlayer(); ApplyPlaybackState();
        } finally { changingMode = false; }
    }
    private void UpdateHover(Point point)
    {
        if (!bossMode || hoverSuspended || changingMode || closing) return;
        if (Bounds.Contains(point)) { if (concealed) Reveal(); else SetPointerPresence(true); }
        else SetPointerPresence(false);
    }
    protected override bool ShowWithoutActivation => bossMode;
    internal void Reveal()
    {
        changingMode = true;
        try {
            concealed = false; hoverSuspended = false; pointerInside = true;
            Show(); WindowState = FormWindowState.Normal; if (!bossMode) { BringToFront(); Activate(); } if(!mediaLoaded)Play(false);else ApplyPlaybackState();
        }
        finally { changingMode = false; }
    }
    private void Conceal()
    {
        if (closing || concealed) return;
        RestoreCursor();hoverControls?.Hide();
        concealed = true; pointerInside = false; Hide(); ApplyPlaybackState(); PrivacyRequested?.Invoke();
    }
    private void SetPointerPresence(bool inside)
    {
        if (closing) return;
        if (!inside && bossMode) { Conceal(); return; }
        if (pointerInside == inside) return;
        pointerInside = inside;
        if (inside && !mediaLoaded) Play(false); else ApplyPlaybackState();
    }
    private void Ui(Action action) { try { if (!closing && IsHandleCreated) BeginInvoke(new Action(() => { if (!closing) action(); })); } catch (InvalidOperationException) { } }
    private async void ApplyPlaybackState()
    {
        try { await Task.Run(async () => { await playbackGate.WaitAsync(); try { if (!closing && player != null && mediaLoaded) { player.Mute = !pointerInside; player.SetPause(!pointerInside || manuallyPaused); } } finally { playbackGate.Release(); } }); }
        catch (Exception ex) { if (!closing) status.Text = "播放状态切换失败：" + ex.Message; }
    }
    private async void Play(bool resetManual = true, string alternate = null)
    {
        if (player == null) return;
        if (!resetManual && playingEpisode == episode) alternate = activeUrl;
        if (alternate == null) failedUrls.Clear();
        activeUrl = alternate ?? line.Episodes[episode].Url;
        playbackEnded=false;
        SaveWatchProgress(true);
        if (playingEpisode >= 0 && playingEpisode != episode) ResumePosition=0;
        playingEpisode=episode; historySavedAt=DateTime.MinValue;
        previewWarm?.Cancel();previewWarm?.Dispose();previewWarm=new CancellationTokenSource();
        _ = FilmPreviewInput.WarmManifest(activeUrl,previewWarm.Token);
        DismissPreview();pendingSeek=-1;seekIssued=false;++seekRevision;mediaLoaded = false;snapshotSeekable=false;snapshotTime=snapshotLength=0;seek.SetTimeline(0,0,false); playbackFailed=false; firstFrame=false;bufferPercent=0;receivedBytes=0;bytesPerSecond=0;sampledAt=DateTime.UtcNow;nativeError=""; playbackStarted=DateTime.UtcNow; if (resetManual) manuallyPaused = false; pause.Text = manuallyPaused ? "▶ 继续" : "Ⅱ 暂停"; seek.Value = 0;
        status.Text = film.Name + "  /  " + line.Episodes[episode].Name; UpdateLoadingOverlay();
        episodePage = episode / episodePageSize; RefreshEpisodePage();
        foreach (Control b in episodes.Controls) { bool selected = (int)b.Tag == episode; b.BackColor = selected ? Accent : FilmTheme.Raised; b.ForeColor = selected ? Color.White : Color.FromArgb(200, 200, 208); if (b is RoundedButton rb) rb.FlatAppearance.MouseOverBackColor = selected ? FilmTheme.AccentHover : FilmTheme.RaisedHover; }
        string url = activeUrl; int generation = ++playGeneration;
        try { await Task.Run(async () => {
            await playbackGate.WaitAsync();
            try {
                if (closing || !pointerInside || generation != playGeneration) return;
                using var media = new Media(vlc, new Uri(url)); media.AddOption(":network-caching=4000"); media.AddOption(":http-user-agent=Mozilla/5.0"); media.AddOption(":http-connect-timeout=10000"); media.AddOption(":avcodec-hw=any"); media.AddOption(":avcodec-skip-frame=0");
                player.Mute = !pointerInside; mediaLoaded = player.Play(media); if(mediaLoaded)ApplyAudioSettings(player); player.Mute = !pointerInside; player.SetPause(!pointerInside || manuallyPaused);
            } finally { playbackGate.Release(); }
        }); if(!closing&&generation==playGeneration&&!mediaLoaded&&pointerInside)PlaybackError("播放器未能打开该视频地址"); } catch (Exception ex) { if (!closing&&generation==playGeneration) PlaybackError("播放失败：" + ex.Message); }
    }
    protected override bool ProcessCmdKey(ref Message message,Keys keyData)
    {
        if(CanUseArrowKeys && (keyData==Keys.Left || keyData==Keys.Right || keyData==Keys.Up || keyData==Keys.Down)) { RepeatArrow(keyData,DateTime.UtcNow);return true; }
        if(keyData==Keys.Space){if(!spaceDown)TogglePause();spaceDown=true;return true;}
        return base.ProcessCmdKey(ref message,keyData);
    }
    private static string ConnectionFailure(string reason)
    {
        string text=(reason??"").ToLowerInvariant();
        if(text.Contains("403")||text.Contains("401"))return "片源拒绝访问，可能需要授权或已限制外部播放";
        if(text.Contains("404"))return "视频地址已失效（HTTP 404）";
        if(text.Contains("resolve")||text.Contains("dns"))return "无法解析片源域名，请检查网络或更换片源";
        if(text.Contains("tls")||text.Contains("ssl")||text.Contains("certificate"))return "片源的安全连接建立失败";
        if(text.Contains("timeout")||text.Contains("timed out"))return "连接片源超时";
        if(text.Contains("codec")||text.Contains("decode"))return "无法解码当前视频格式";
        return "片源连接或媒体读取失败，未获得具体服务器原因";
    }
    private long TimelineTime=>pendingSeek>=0?pendingSeek:snapshotTime;
    private void WirePreview(FilmSlider slider){slider.PreviewRequested+=(ms,anchor)=>ShowPreview(ms,anchor);slider.PreviewEnded+=DismissPreview;}
    private void ShowPreview(long milliseconds,Point anchor)
    {
        if(closing||!Visible||concealed||!snapshotSeekable)return;
        if(timelinePreview==null)timelinePreview=new FilmTimelinePreview();
        timelinePreview.Present(this,activeUrl,milliseconds,anchor,view.RectangleToScreen(view.ClientRectangle));
        time.Text=Clock(milliseconds)+" / "+Clock(snapshotLength);
    }
    private void DismissPreview(){timelinePreview?.Dismiss();}
    private void SeekTo(float fraction){SeekToMilliseconds((long)Math.Round(snapshotLength*Math.Max(0,Math.Min(1,(double)fraction))));}
    private async void SeekToMilliseconds(long target)
    {
        if((!snapshotSeekable&&!playbackEnded)||snapshotLength<=0){status.Text="当前片源尚不支持时间定位";return;}
        target=Math.Max(0,Math.Min(snapshotLength-1,target));pendingSeek=target;seekIssued=false;seekRequestedAt=DateTime.UtcNow;
        int request=++seekRevision,generation=playGeneration;
        seek.SetTimeline(target,snapshotLength,true);time.Text=Clock(target)+" / "+Clock(snapshotLength);status.Text="正在定位到 "+Clock(target)+"…";
        try {
            bool issued=await Task.Run(async()=>{await playbackGate.WaitAsync();try{
                if(closing||generation!=playGeneration||request!=seekRevision||!mediaLoaded)return false;
                if(playbackEnded||player.State==VLCState.Ended||player.State==VLCState.Stopped){
                    player.Stop();using var restart=new Media(vlc,new Uri(activeUrl));
                    restart.AddOption(":start-time="+(target/1000d).ToString("0.###",System.Globalization.CultureInfo.InvariantCulture));restart.AddOption(":network-caching=1000");restart.AddOption(":file-caching=300");
                    playbackEnded=false;manuallyPaused=false;mediaLoaded=player.Play(restart);if(mediaLoaded){ApplyAudioSettings(player);player.SetPause(!pointerInside);}return mediaLoaded;
                }
                if(!player.IsSeekable)return false;
                // Always use milliseconds, not a stale floating-point position; only the latest queued seek is applied.
                player.Time=target;return true;
            }finally{playbackGate.Release();}});
            if(closing||generation!=playGeneration||request!=seekRevision)return;
            if(!issued){pendingSeek=-1;status.Text="该片源无法定位到所选时间";}else {seekIssued=true;seekRequestedAt=DateTime.UtcNow;}
        }catch(Exception ex){if(!closing&&generation==playGeneration&&request==seekRevision){pendingSeek=-1;status.Text="定位失败："+ex.Message;}}
    }
    private async void QueuePlayer(Action<MediaPlayer> action)
    {
        int generation=playGeneration;
        try{await Task.Run(async()=>{await playbackGate.WaitAsync();try{if(!closing&&mediaLoaded&&generation==playGeneration)action(player);}finally{playbackGate.Release();}});}
        catch(Exception ex){if(!closing)status.Text="操作未完成："+ex.Message;}
    }
    private async void UpdateLoadingStatus()
    {
        if(closing||playbackFailed)return;
        if(playbackEnded){seek.SetTimeline(snapshotLength,snapshotLength,snapshotLength>0);time.Text=Clock(snapshotLength)+" / "+Clock(snapshotLength);return;}
        UpdateLoadingOverlay();
        if(player==null)return;
        if(!mediaLoaded||Interlocked.CompareExchange(ref sampling,1,0)!=0)return;
        int generation=playGeneration,request=seekRevision;
        try {
            var sample=await Task.Run(async()=>{
                if(!await playbackGate.WaitAsync(0))return (Valid:false,Time:0L,Length:0L,Bytes:0L,Frames:0L,Seekable:false,Decoded:0,Lost:0);
                try {
                    if(closing||!mediaLoaded||generation!=playGeneration)return (Valid:false,Time:0L,Length:0L,Bytes:0L,Frames:0L,Seekable:false,Decoded:0,Lost:0);
                    using var media=player.Media;var stats=media?.Statistics??default;
                    return (Valid:true,Time:player.Time,Length:player.Length,Bytes:(long)Math.Max(0,stats.ReadBytes),Frames:(long)stats.DisplayedPictures,Seekable:player.IsSeekable,Decoded:stats.DecodedVideo,Lost:stats.LostPictures);
                } finally {playbackGate.Release();}
            });
            if(closing||generation!=playGeneration||!sample.Valid)return;
            snapshotTime=sample.Time;snapshotLength=sample.Length;snapshotSeekable=sample.Seekable;decodedFrames=sample.Decoded;lostFrames=sample.Lost;var now=DateTime.UtcNow;double seconds=(now-sampledAt).TotalSeconds;
            if(seconds>0)bytesPerSecond=Math.Max(0,sample.Bytes-receivedBytes)/seconds;receivedBytes=sample.Bytes;sampledAt=now;
            if(sample.Frames>0)firstFrame=true;
            if(pendingSeek>=0&&request==seekRevision&&seekIssued){
                if(Math.Abs(sample.Time-pendingSeek)<=1200){pendingSeek=-1;status.Text=film.Name+" / "+line.Episodes[episode].Name;}
                else if((DateTime.UtcNow-seekRequestedAt).TotalSeconds>15){pendingSeek=-1;status.Text="片源未到达所选时间，请重试或更换线路";}
            }
            if(ResumePosition>0 && snapshotSeekable && snapshotLength>0) {
                long resume=ResumePosition; ResumePosition=0; SeekToMilliseconds(resume);
            } else SaveWatchProgress();
            seek.SetTimeline(TimelineTime,snapshotLength,snapshotSeekable);
            if(!seek.Dragging)time.Text=Clock(TimelineTime)+" / "+Clock(snapshotLength);UpdateLoadingOverlay();
        }catch(Exception ex){if(!closing&&generation==playGeneration)status.Text="读取播放状态失败："+ex.Message;}
        finally {Interlocked.Exchange(ref sampling,0);}
    }
    private void PositionLoadingOverlay()
    {
        if(loadingOverlay==null||loadingOverlay.IsDisposed||!IsHandleCreated)return;
        var stage=view.RectangleToScreen(view.ClientRectangle);
        loadingOverlay.Bounds=stage;
    }
    private void UpdateLoadingOverlay()
    {
        if(closing||!Visible||WindowState==FormWindowState.Minimized||concealed||(firstFrame&&!playbackFailed)){loadingOverlay?.Hide();return;}
        if(loadingOverlay==null){loadingOverlay=new FilmLoadingOverlay(()=>Play(),Close);}
        string speedText=bytesPerSecond>=1048576?(bytesPerSecond/1048576).ToString("F2")+" MB/s":(bytesPerSecond/1024).ToString("F1")+" KB/s";
        string stage=playbackFailed?"播放失败":manuallyPaused?"已暂停，等待继续":bufferPercent>=100?"正在解码，等待首帧":receivedBytes>0?"正在缓冲视频":"正在连接片源";
        string detail=playbackFailed?status.Text.Split(new[]{" · 关闭播放器"},StringSplitOptions.None)[0]:$"{speedText}  ·  已接收 {receivedBytes/1024d:F0} KB  ·  等待 {(playbackStarted==default?0:Math.Max(0,(DateTime.UtcNow-playbackStarted).TotalSeconds)):F0} 秒";
        loadingOverlay.Present(stage,detail,bufferPercent,playbackFailed);
        PositionLoadingOverlay();if(!loadingOverlay.Visible)loadingOverlay.Show(this);
    }
    private void ToggleFullScreen()
    {
        if (bossMode || miniMode) return;
        if (!fullScreen) { normalBounds = Bounds; Bounds = Screen.FromControl(this).Bounds; } else Bounds = normalBounds;
        fullScreen = !fullScreen; LayoutPlayer();
    }
    private void UpdateBossControls(Point point,DateTime now)
    {
        bool inside=bossMode && Visible && !closing && !concealed && Bounds.Contains(point);
        if(!inside){RestoreCursor();hoverControls?.Hide();cursorMovedAt=now;lastCursorPosition=point;return;}
        bool moved=point!=lastCursorPosition;
        if(moved){RestoreCursor();cursorMovedAt=now;lastCursorPosition=point;}
        bool inControls=hoverControls?.Visible==true && (hoverControls.Bounds.Contains(point)||hoverControls.IsDragging);
        bool bottom=point.Y>=Bottom-24;
        if(bottom || inControls){
            RestoreCursor();cursorMovedAt=now;
            if(hoverControls==null){
                hoverControls=new FilmHoverControls(line, index=>{episode=index;Play();},
                    value=>SeekToMilliseconds(value),
                    value=>{volume.Value=value;SetVolume(value);},
                    ChangeSpeed,TogglePause,
                    value=>{Opacity=value;});
                hoverControls.ArrowKey = key => { if(!CanUseArrowKeys)return false;RepeatArrow(key,DateTime.UtcNow);return true; };
                WirePreview(hoverControls.Progress);
                hoverControls.KeyPreview=true;
                hoverControls.KeyDown+=(sender,e)=>{if(e.KeyCode==Keys.Space){if(!spaceDown)TogglePause();spaceDown=true;e.Handled=e.SuppressKeyPress=true;}if(e.KeyCode==Keys.Escape){HandleEscape();e.Handled=e.SuppressKeyPress=true;}};
            }
            hoverControls.Bounds=new Rectangle(Left,Bottom-hoverControls.Height,Width,hoverControls.Height);
            if(!hoverControls.Visible){hoverControls.Show(this);if(resizeGrips!=null)foreach(var grip in resizeGrips)grip.BringToFront();}
            if(++hoverPaintTicks%4==0)hoverControls.UpdateState(episode,TimelineTime,snapshotLength,volume.Value,speed.Text,manuallyPaused,(float)Opacity,snapshotSeekable);
        } else if(hoverControls?.Visible==true){hoverControls.Hide();DismissPreview();}
        if(!bottom&&!inControls&&!videoMenu.Visible&&!clickHeld&&!moved&&(now-cursorMovedAt).TotalSeconds>=5&&!cursorHidden){Cursor.Hide();cursorHidden=true;}
        if(videoMenu.Visible){RestoreCursor();cursorMovedAt=now;}
    }
    private void TogglePause(){if(playbackEnded){SeekToMilliseconds(0);return;}manuallyPaused=!manuallyPaused;pause.Text=manuallyPaused?"▶ 继续":"Ⅱ 暂停";ApplyPlaybackState();}
    private void SetVolume(float value)
    {
        desiredVolume=Math.Max(0,Math.Min(100,(int)(value*100)));
        QueuePlayer(ApplyAudioSettings);
    }
    private void ApplyAudioSettings(MediaPlayer target)
    {
        // Read the latest selection after acquiring playbackGate: rapid clicks
        // must not leave an older queued speed/volume applied last.
        float rate=FilmAudioProfile.Rates[Volatile.Read(ref speedIndex)];
        if(Math.Abs(target.Rate-rate)>.001f && target.SetRate(rate)!=0)
            throw new InvalidOperationException("当前片源不支持所选倍速");
        if(target.Volume!=desiredVolume)target.Volume=desiredVolume;
    }
    private void ChangeSpeed(){speedIndex=(speedIndex+1)%FilmAudioProfile.Rates.Length;speed.Text=FilmAudioProfile.Rates[speedIndex]+"×";QueuePlayer(ApplyAudioSettings);}
    private void RestoreCursor(){if(!cursorHidden)return;Cursor.Show();cursorHidden=false;}
    [DllImport("user32.dll", EntryPoint="GetWindowLongW")] private static extern int GetWindowLong(IntPtr hwnd,int index);
    [DllImport("user32.dll", EntryPoint="SetWindowLongW")] private static extern int SetWindowLong(IntPtr hwnd,int index,int value);
    [DllImport("user32.dll")] private static extern bool SetWindowPos(IntPtr hwnd,IntPtr after,int x,int y,int w,int h,uint flags);
    private void SetTaskbarPresence(bool visible)
    {
        // Form.ShowInTaskbar recreates the Form and VideoView HWNDs, invalidating VLC's target.
        int style=GetWindowLong(Handle,-20);
        SetWindowLong(Handle,-20,visible ? (style|0x40000)&~0x80 : (style|0x80)&~0x40000);
        SetWindowPos(Handle,IntPtr.Zero,0,0,0,0,0x37);
    }
    [DllImport("user32.dll")] private static extern bool ReleaseCapture();
    [DllImport("user32.dll")] private static extern IntPtr SendMessage(IntPtr h, int m, IntPtr w, IntPtr l);
    private void Drag(object sender, MouseEventArgs e) { if (e.Button == MouseButtons.Left && !fullScreen) { changingMode = true; try { ReleaseCapture(); SendMessage(Handle, 0xA1, new IntPtr(2), IntPtr.Zero); } finally { changingMode = false; } } }
    protected override void WndProc(ref Message m)
    {
        base.WndProc(ref m);
        if (m.Msg != 0x84 || fullScreen || bossMode || m.Result.ToInt32() != 1) return;
        Point p = PointToClient(Cursor.Position); bool left = p.X < 6, right = p.X > Width - 7, top = p.Y < 6, bottom = p.Y > Height - 7;
        int hit = top ? (left ? 13 : right ? 14 : 12) : bottom ? (left ? 16 : right ? 17 : 15) : left ? 10 : right ? 11 : 1; m.Result = new IntPtr(hit);
    }
}

internal sealed class FilmSlider : Control
{
    private float value;private bool hovered;private long duration,dragDuration;
    internal float Value {get=>value;set{float next=Math.Max(0,Math.Min(1,value));if(Math.Abs(this.value-next)<.000001f)return;this.value=next;Invalidate();}}
    internal bool Dragging {get;private set;}
    internal bool CommitOnRelease {get;set;}
    internal bool Timeline {get;set;}
    internal long TargetMilliseconds {get;private set;}
    internal long DurationMilliseconds=>Dragging?dragDuration:duration;
    internal event Action Changed;
    internal event Action<long,Point> PreviewRequested;
    internal event Action PreviewEnded;
    internal FilmSlider(){DoubleBuffered=true;Cursor=Cursors.Hand;BackColor=FilmTheme.Ink;TabStop=true;SetStyle(ControlStyles.Selectable,true);AccessibleName="播放进度";}
    internal void SetTimeline(long position,long length,bool seekable)
    {
        duration=Math.Max(0,length);Enabled=seekable&&duration>0;
        if(!Dragging){Value=duration>0?(float)((double)Math.Max(0,position)/duration):0;TargetMilliseconds=Math.Max(0,position);}
    }
    internal long TimeAt(int x){long length=DurationMilliseconds;double fraction=Math.Max(0,Math.Min(1,(x-8d)/Math.Max(1,Width-16)));return Math.Min(Math.Max(0,length-1),(long)Math.Round(length*fraction));}
    protected override void OnPaint(PaintEventArgs e)
    {
        var g=e.Graphics;g.SmoothingMode=System.Drawing.Drawing2D.SmoothingMode.AntiAlias;float y=Height/2f,left=8,right=Math.Max(left,Width-8),x=left+(right-left)*Value;float thickness=hovered||Dragging?5:Timeline?2:3;
        using var track=new Pen(Color.FromArgb(62,62,70),thickness){StartCap=System.Drawing.Drawing2D.LineCap.Round,EndCap=System.Drawing.Drawing2D.LineCap.Round};
        using var played=new Pen(Enabled?FilmTheme.Accent:Color.FromArgb(110,110,110),thickness){StartCap=System.Drawing.Drawing2D.LineCap.Round,EndCap=System.Drawing.Drawing2D.LineCap.Round};
        g.DrawLine(track,left,y,right,y);if(Value>0)g.DrawLine(played,left,y,x,y);
        if(hovered||Dragging||!Timeline){float radius=Dragging?6:5;using var halo=new SolidBrush(Color.FromArgb(56,FilmTheme.Accent));using var dot=new SolidBrush(Color.White);g.FillEllipse(halo,x-radius-3,y-radius-3,(radius+3)*2,(radius+3)*2);g.FillEllipse(dot,x-radius,y-radius,radius*2,radius*2);}
        if(Focused&&ShowFocusCues)ControlPaint.DrawFocusRectangle(g,Rectangle.Inflate(ClientRectangle,-1,-1));
    }
    private void Preview(int x){if(Timeline&&Enabled)PreviewRequested?.Invoke(TimeAt(x),PointToScreen(new Point(Math.Max(8,Math.Min(Width-8,x)),0)));}
    private void Change(int x){Value=(float)Math.Max(0,Math.Min(1,(x-8d)/Math.Max(1,Width-16)));TargetMilliseconds=TimeAt(x);if(!CommitOnRelease)Changed?.Invoke();}
    protected override void OnMouseEnter(EventArgs e){hovered=true;Invalidate();base.OnMouseEnter(e);}
    protected override void OnMouseLeave(EventArgs e){hovered=false;Invalidate();if(!Dragging)PreviewEnded?.Invoke();base.OnMouseLeave(e);}
    protected override void OnMouseDown(MouseEventArgs e){base.OnMouseDown(e);if(e.Button!=MouseButtons.Left||!Enabled)return;Focus();dragDuration=duration;Dragging=true;Capture=true;Change(e.X);Preview(e.X);}
    protected override void OnMouseMove(MouseEventArgs e){base.OnMouseMove(e);if(Dragging)Change(e.X);Preview(e.X);}
    protected override void OnMouseUp(MouseEventArgs e){base.OnMouseUp(e);if(e.Button!=MouseButtons.Left||!Dragging)return;Change(e.X);Dragging=false;Capture=false;PreviewEnded?.Invoke();if(CommitOnRelease)Changed?.Invoke();Invalidate();}
    protected override void OnMouseCaptureChanged(EventArgs e){base.OnMouseCaptureChanged(e);if(Dragging&&!Capture){Dragging=false;PreviewEnded?.Invoke();Invalidate();}}
    protected override void OnVisibleChanged(EventArgs e){base.OnVisibleChanged(e);if(!Visible){Dragging=false;Capture=false;PreviewEnded?.Invoke();}}
    protected override bool IsInputKey(Keys keyData)=>Timeline&&(keyData==Keys.Left||keyData==Keys.Right||keyData==Keys.Home||keyData==Keys.End)||base.IsInputKey(keyData);
    protected override void OnKeyDown(KeyEventArgs e){if(Timeline&&Enabled&&(e.KeyCode==Keys.Left||e.KeyCode==Keys.Right||e.KeyCode==Keys.Home||e.KeyCode==Keys.End)){long target=e.KeyCode==Keys.Home?0:e.KeyCode==Keys.End?duration-1:TargetMilliseconds+(e.KeyCode==Keys.Left?-5000:5000);TargetMilliseconds=Math.Max(0,Math.Min(duration-1,target));Value=(float)((double)TargetMilliseconds/duration);Changed?.Invoke();e.Handled=e.SuppressKeyPress=true;}base.OnKeyDown(e);}
}

// Separate owned layered window keeps controls above the native VLC child without recreating its HWND.
internal sealed class FilmHoverControls : Form
{
    private readonly FilmSlider progress=new FilmSlider{CommitOnRelease=true,Timeline=true,Enabled=false}, sound=new FilmSlider(), transparency=new FilmSlider();
    private readonly Label clock=new Label{ForeColor=Color.Gainsboro,AutoSize=false};
    private readonly Button select=new RoundedButton{Radius=6},rate=new RoundedButton{Radius=6},pause=new FilmTransportButton("pause");
    private readonly ListBox list=new ListBox{Visible=false,BackColor=FilmTheme.Surface,ForeColor=Color.White,BorderStyle=BorderStyle.None,DrawMode=DrawMode.OwnerDrawFixed,ItemHeight=32};
    private readonly Action<int> choose;
    private int currentEpisode;
    internal FilmHoverControls(FilmLine line,Action<int> choose,Action<long> seek,Action<float> volume,Action speed,Action togglePause,Action<float> opacity)
    {
        this.choose=choose;FormBorderStyle=FormBorderStyle.None;ShowInTaskbar=false;TopMost=true;StartPosition=FormStartPosition.Manual;BackColor=FilmTheme.Ink;Opacity=.94;Height=104;Width=600;Font=new Font("Microsoft YaHei UI",9);
        foreach(var e in line.Episodes)list.Items.Add(e.Name);
        select.Text="选集 ▴";rate.Text="1×";pause.Text="Ⅱ";
        list.DrawItem+=(sender,e)=>{if(e.Index<0)return;bool active=(e.State&DrawItemState.Selected)!=0;using var fill=new SolidBrush(active?Color.FromArgb(70,40,22):FilmTheme.Surface);e.Graphics.FillRectangle(fill,e.Bounds);TextRenderer.DrawText(e.Graphics,Convert.ToString(list.Items[e.Index]),Font,Rectangle.Inflate(e.Bounds,-12,0),active?FilmTheme.AccentText:Color.Gainsboro,TextFormatFlags.VerticalCenter|TextFormatFlags.NoPrefix);};
        foreach(var b in new[]{select,rate,pause}){b.FlatStyle=FlatStyle.Flat;b.FlatAppearance.BorderSize=0;b.BackColor=FilmTheme.Ink;b.ForeColor=Color.FromArgb(241,241,241);b.FlatAppearance.MouseOverBackColor=FilmTheme.RaisedHover;b.Cursor=Cursors.Hand;}
        Controls.AddRange(new Control[]{progress,sound,transparency,clock,select,rate,pause,list});
        var volumeLabel=new Label{Text="音量",ForeColor=Color.Silver,AutoSize=true};var opacityLabel=new Label{Text="透明度",ForeColor=Color.Silver,AutoSize=true};Controls.Add(volumeLabel);Controls.Add(opacityLabel);
        void LayoutBar(){int y=Height-104;progress.SetBounds(24,y+4,Width-48,18);pause.SetBounds(20,y+30,30,34);clock.SetBounds(54,y+38,120,24);select.SetBounds(176,y+30,80,34);rate.SetBounds(260,y+30,48,34);volumeLabel.SetBounds(220,y+78,32,22);sound.SetBounds(258,y+79,Math.Max(60,Width-286),18);opacityLabel.SetBounds(14,y+78,55,22);transparency.SetBounds(76,y+79,120,18);list.SetBounds(14,8,Width-28,Math.Max(1,y-16));}
        Resize+=delegate{LayoutBar();};LayoutBar();
        select.Click+=delegate{int bottom=Bottom;list.Visible=!list.Visible;Height=list.Visible?260:104;Top=bottom-Height;list.SelectedIndex=currentEpisode;};
        list.MouseClick+=delegate{if(list.SelectedIndex<0)return;int index=list.SelectedIndex;list.Visible=false;int bottom=Bottom;Height=104;Top=bottom-Height;choose(index);};
        list.KeyDown+=(s,e)=>{if(e.KeyCode==Keys.Enter&&list.SelectedIndex>=0){choose(list.SelectedIndex);list.Visible=false;int bottom=Bottom;Height=104;Top=bottom-Height;e.Handled=true;}};
        rate.Click+=delegate{speed();};pause.Click+=delegate{togglePause();};progress.Changed+=delegate{seek(progress.TargetMilliseconds);};sound.Changed+=delegate{volume(sound.Value);};transparency.Changed+=delegate{opacity(.3f+.7f*transparency.Value);};
        VisibleChanged+=delegate{if(!Visible){list.Visible=false;Height=104;}};
    }
    internal Func<Keys,bool> ArrowKey;
    protected override bool ProcessCmdKey(ref Message message,Keys keyData) {
        if((keyData==Keys.Left||keyData==Keys.Right||keyData==Keys.Up||keyData==Keys.Down) && ArrowKey?.Invoke(keyData)==true)return true;
        return base.ProcessCmdKey(ref message,keyData);
    }
    internal FilmSlider Progress=>progress;
    internal bool IsDragging=>progress.Dragging||sound.Dragging||transparency.Dragging;
    protected override bool ShowWithoutActivation=>true;
    internal void UpdateState(int episode,long time,long length,float volume,string speed,bool paused,float opacity,bool seekable=true)
    {
        currentEpisode=episode;select.Text="选集 · "+(episode+1);rate.Text=speed;pause.Text=paused?"▶":"Ⅱ";
        string format=length>=3600000?@"hh\:mm\:ss":@"mm\:ss";clock.Text=TimeSpan.FromMilliseconds(Math.Max(0,progress.Dragging?progress.TargetMilliseconds:time)).ToString(format)+" / "+TimeSpan.FromMilliseconds(Math.Max(0,length)).ToString(format);
        progress.SetTimeline(time,length,seekable);
        if(!sound.Dragging)sound.Value=volume;if(!transparency.Dragging)transparency.Value=(opacity-.3f)/.7f;
    }
}

internal sealed class FilmLoadingOverlay : Form
{
    private readonly Button retry,changeSource;
    private readonly System.Windows.Forms.Timer animation=new System.Windows.Forms.Timer{Interval=30};
    private string heading="正在连接片源",detail="";
    private float progress,angle,tick;
    private bool failed;
    internal FilmLoadingOverlay(Action reload,Action change)
    {
        FormBorderStyle=FormBorderStyle.None;ShowInTaskbar=false;StartPosition=FormStartPosition.Manual;BackColor=FilmTheme.Stage;DoubleBuffered=true;
        retry=new RoundedButton{Text="重新加载",Size=new Size(120,38),BackColor=FilmTheme.Accent,ForeColor=Color.White,Radius=19,Font=new Font("Microsoft YaHei UI",10,FontStyle.Bold),Cursor=Cursors.Hand};
        retry.FlatAppearance.MouseOverBackColor=FilmTheme.AccentHover;
        changeSource=new RoundedButton{Text="返回换片",Size=new Size(120,38),BackColor=FilmTheme.Raised,ForeColor=Color.FromArgb(226,226,232),Radius=19,Font=new Font("Microsoft YaHei UI",10),Cursor=Cursors.Hand};
        changeSource.FlatAppearance.MouseOverBackColor=FilmTheme.RaisedHover;
        retry.Click+=delegate{reload();};changeSource.Click+=delegate{change();};Controls.AddRange(new Control[]{retry,changeSource});
        animation.Tick+=delegate{angle=(angle+4.5f)%360;tick+=1;Invalidate();};VisibleChanged+=delegate{if(Visible&&!failed)animation.Start();else animation.Stop();};
        Resize+=delegate{LayoutActions();Invalidate();};FormClosed+=delegate{animation.Dispose();};
    }
    protected override bool ShowWithoutActivation=>true;
    protected override CreateParams CreateParams {get{var p=base.CreateParams;p.ExStyle|=0x08000000;return p;}}
    private void LayoutActions(){int y=Height/2+128;retry.Location=new Point(Width/2-128,y);changeSource.Location=new Point(Width/2+8,y);}
    internal void Present(string title,string text,float percent,bool error)
    {
        heading=title;detail=text;progress=Math.Max(0,Math.Min(100,percent));failed=error;retry.Visible=changeSource.Visible=error;
        if(Visible&&!failed)animation.Start();else animation.Stop();LayoutActions();Invalidate();
    }
    protected override void OnPaint(PaintEventArgs e)
    {
        base.OnPaint(e);var g=e.Graphics;g.SmoothingMode=System.Drawing.Drawing2D.SmoothingMode.AntiAlias;g.InterpolationMode=System.Drawing.Drawing2D.InterpolationMode.HighQualityBicubic;
        int cx=Width/2,cy=Height/2-40;const int R=58;
        // 柔和光晕
        using(var glowPath=new System.Drawing.Drawing2D.GraphicsPath()){glowPath.AddEllipse(cx-150,cy-150,300,300);using var glow=new System.Drawing.Drawing2D.PathGradientBrush(glowPath){CenterColor=Color.FromArgb(failed?26:40,FilmTheme.Accent),SurroundColors=new[]{Color.FromArgb(0,FilmTheme.Accent)}};g.FillEllipse(glow,cx-150,cy-150,300,300);}
        var ring=new RectangleF(cx-R,cy-R,R*2,R*2);
        using(var track=new Pen(Color.FromArgb(48,255,255,255),2f){DashStyle=System.Drawing.Drawing2D.DashStyle.Dot})g.DrawEllipse(track,ring);
        if(failed){
            using var warn=new Pen(Color.FromArgb(242,185,93),3f);g.DrawEllipse(warn,ring);
            DrawLogo(g,cx,cy,64,0,true);
            using var badge=new SolidBrush(Color.FromArgb(242,185,93));g.FillEllipse(badge,cx+20,cy+16,26,26);
            using var bang=new Font("Segoe UI",12,FontStyle.Bold);TextRenderer.DrawText(g,"!",bang,new Rectangle(cx+20,cy+16,26,26),FilmTheme.Ink,TextFormatFlags.HorizontalCenter|TextFormatFlags.VerticalCenter|TextFormatFlags.NoPadding);
        } else {
            // 缓冲进度（渐变弧）+ 小猫沿圆环转圈
            float sweep=progress<=0?70:Math.Max(14,progress*3.6f);
            using(var arcBrush=new System.Drawing.Drawing2D.LinearGradientBrush(ring,FilmTheme.Accent,FilmTheme.AccentEnd,45f))
            using(var arc=new Pen(arcBrush,4f){StartCap=System.Drawing.Drawing2D.LineCap.Round,EndCap=System.Drawing.Drawing2D.LineCap.Round})
                g.DrawArc(arc,ring,progress<=0?angle-90:-90,sweep);
            float breathe=1+0.05f*(float)Math.Sin(tick/9.0);
            DrawLogo(g,cx,cy,(int)(60*breathe),0,false);
            double rad=(angle-90)*Math.PI/180;float rx=cx+(float)(Math.Cos(rad)*R),ry=cy+(float)(Math.Sin(rad)*R);
            float hop=(float)Math.Sin(tick/2.5)*8f;
            DrawLogo(g,rx,ry,30,angle+hop,false);
            string value=progress>0?progress.ToString("F0")+"%":"";
            if(value.Length>0){using var valueFont=new Font("Segoe UI",9.5f,FontStyle.Bold);TextRenderer.DrawText(g,value,valueFont,new Rectangle(cx-40,cy+R+8,80,20),FilmTheme.AccentText,TextFormatFlags.HorizontalCenter|TextFormatFlags.VerticalCenter|TextFormatFlags.NoPadding);}
        }
        using var titleFont=new Font("Microsoft YaHei UI",13.5f,FontStyle.Bold);
        TextRenderer.DrawText(g,heading,titleFont,new Rectangle(20,cy+R+32,Math.Max(1,Width-40),30),Color.FromArgb(240,240,244),TextFormatFlags.HorizontalCenter|TextFormatFlags.VerticalCenter|TextFormatFlags.NoPrefix);
        using var detailFont=new Font("Microsoft YaHei UI",9);
        TextRenderer.DrawText(g,detail,detailFont,new Rectangle(40,cy+R+64,Math.Max(1,Width-80),36),Color.FromArgb(150,150,160),TextFormatFlags.HorizontalCenter|TextFormatFlags.WordBreak|TextFormatFlags.NoPrefix);
    }
    private static void DrawLogo(Graphics g,float x,float y,int size,float rotation,bool dim)
    {
        var logo=FilmTheme.Logo;if(logo==null)return;
        var state=g.Save();g.TranslateTransform(x,y);if(rotation!=0)g.RotateTransform(rotation);
        var rect=new RectangleF(-size/2f,-size/2f,size,size);
        using(var clip=FilmTheme.RoundRect(rect,size*0.28f)){
            using(var shadow=new SolidBrush(Color.FromArgb(70,0,0,0)))using(var shadowPath=FilmTheme.RoundRect(new RectangleF(rect.X+1,rect.Y+3,rect.Width,rect.Height),size*0.28f))g.FillPath(shadow,shadowPath);
            g.SetClip(clip);
            if(dim){using var attrs=new System.Drawing.Imaging.ImageAttributes();var m=new System.Drawing.Imaging.ColorMatrix{Matrix33=0.55f};attrs.SetColorMatrix(m);g.DrawImage(logo,Rectangle.Round(rect),0,0,logo.Width,logo.Height,GraphicsUnit.Pixel,attrs);}
            else g.DrawImage(logo,rect);
            g.ResetClip();
        }
        g.Restore(state);
    }
}

/// <summary>花花影视播放器配色与 logo（与片库页面一致：暖橙 → 玫红）</summary>
internal static class FilmTheme
{
    internal static readonly Color Ink=Color.FromArgb(14,14,17), Stage=Color.FromArgb(10,10,12), Surface=Color.FromArgb(22,22,26), Raised=Color.FromArgb(36,36,42), RaisedHover=Color.FromArgb(52,52,60),
        Line=Color.FromArgb(34,34,40), Muted=Color.FromArgb(160,160,170), Accent=Color.FromArgb(255,138,61), AccentHover=Color.FromArgb(255,156,88), AccentEnd=Color.FromArgb(255,79,123), AccentText=Color.FromArgb(255,170,110);
    private static Image logo;private static bool loaded;
    internal static Image Logo{get{
        if(loaded)return logo;loaded=true;
        try{using var stream=typeof(FilmTheme).Assembly.GetManifestResourceStream("HuahuaFilm.Logo.png");if(stream!=null){using var raw=Image.FromStream(stream);logo=new Bitmap(raw);}}catch{logo=null;}
        return logo;}}
    internal static System.Drawing.Drawing2D.GraphicsPath RoundRect(RectangleF r,float radius)
    {
        var path=new System.Drawing.Drawing2D.GraphicsPath();float d=Math.Max(1,Math.Min(radius*2,Math.Min(r.Width,r.Height)));
        path.AddArc(r.X,r.Y,d,d,180,90);path.AddArc(r.Right-d,r.Y,d,d,270,90);path.AddArc(r.Right-d,r.Bottom-d,d,d,0,90);path.AddArc(r.X,r.Bottom-d,d,d,90,90);path.CloseFigure();return path;
    }
}

internal sealed class FilmTransportButton : Button
{
    private readonly string icon;private bool hover;
    internal FilmTransportButton(string icon){this.icon=icon;FlatStyle=FlatStyle.Flat;FlatAppearance.BorderSize=0;Cursor=Cursors.Hand;DoubleBuffered=true;SetStyle(ControlStyles.UserPaint|ControlStyles.AllPaintingInWmPaint|ControlStyles.OptimizedDoubleBuffer,true);}
    protected override void OnMouseEnter(EventArgs e){hover=true;Invalidate();base.OnMouseEnter(e);}
    protected override void OnMouseLeave(EventArgs e){hover=false;Invalidate();base.OnMouseLeave(e);}
    protected override void OnPaint(PaintEventArgs e){
        var g=e.Graphics;g.Clear(BackColor);g.SmoothingMode=System.Drawing.Drawing2D.SmoothingMode.AntiAlias;var c=hover?Color.White:ForeColor;
        using var pen=new Pen(c,2){StartCap=System.Drawing.Drawing2D.LineCap.Round,EndCap=System.Drawing.Drawing2D.LineCap.Round};using var brush=new SolidBrush(c);float x=Width/2f,y=Height/2f;
        if(icon=="pause") {if(Text.Contains("继续")||Text.Contains("失败")||Text=="▶")g.FillPolygon(brush,new[]{new PointF(x-5,y-8),new PointF(x-5,y+8),new PointF(x+8,y)});else{g.FillRectangle(brush,x-6,y-8,4,16);g.FillRectangle(brush,x+2,y-8,4,16);}}
        else if(icon=="previous"||icon=="next"){float sign=icon=="next"?1:-1;g.FillPolygon(brush,new[]{new PointF(x-6*sign,y-7),new PointF(x-6*sign,y+7),new PointF(x+4*sign,y)});g.DrawLine(pen,x+7*sign,y-7,x+7*sign,y+7);}
        else if(icon=="retry"){g.DrawArc(pen,x-8,y-8,16,16,-35,290);g.DrawLines(pen,new[]{new PointF(x+4,y-9),new PointF(x+9,y-5),new PointF(x+9,y-11)});}
        else {foreach(int dx in new[]{-1,1})foreach(int dy in new[]{-1,1})g.DrawLines(pen,new[]{new PointF(x+dx*3,y+dy*8),new PointF(x+dx*9,y+dy*8),new PointF(x+dx*9,y+dy*3)});}
        if(Focused&&ShowFocusCues)ControlPaint.DrawFocusRectangle(g,Rectangle.Inflate(ClientRectangle,-3,-3));
    }
}
