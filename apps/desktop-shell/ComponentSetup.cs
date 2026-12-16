using System;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.IO;
using System.Linq;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;

namespace HuahuaToolboxV6
{
    internal sealed class ComponentSetup : Form
    {
        static readonly string[] Keys = { "ffmpeg", "drama-roughcut", "tts1", "tts2", "huahua-edit", "lx-music", "libvlc" };
        static readonly string[] Names = { "音视频工具", "语音识别与粗剪", "配音 1", "配音 2", "旧工程兼容包", "洛雪音乐", "花花影视" };
        static readonly string[] Details = { "FFmpeg", "FunASR / Whisper", "Index-TTS2", "VoxCPM2", "AI 剪辑运行包", "桌面客户端", "LibVLC 解码器" };
        static readonly double[] Sizes = { 68,3025,12652,8520,388,181,50 };
        static readonly Color Ink = Color.FromArgb(58,42,29), Muted = Color.FromArgb(125,104,85),
            Orange = Color.FromArgb(221,99,6), Green = Color.FromArgb(10,133,91);
        readonly string home, dir, queue, marker, pending;
        readonly Row[] rows = new Row[Keys.Length];
        readonly Label summary, status;
        readonly Button install, toggle, rescan;
        readonly Panel bar;
        readonly ToolTip tips = new ToolTip();
        bool busy, scanning, scanned;
        int percent;
        readonly Font bold = new Font("Microsoft YaHei UI", 10, FontStyle.Bold);
        readonly Font heading = new Font("Microsoft YaHei UI", 16, FontStyle.Bold);

        static string SizeText(double mb)
        {
            return mb >= 1000 ? (mb / 1000).ToString("0.##") + " GB" : mb + " MB";
        }

        static GraphicsPath Round(Rectangle r,int radius)
        {
            var p = new GraphicsPath();
            int d = radius*2;
            p.AddArc(r.X,r.Y,d,d,180,90);
            p.AddArc(r.Right-d,r.Y,d,d,270,90);
            p.AddArc(r.Right-d,r.Bottom-d,d,d,0,90);
            p.AddArc(r.X,r.Bottom-d,d,d,90,90);
            p.CloseFigure();
            return p;
        }

        sealed class Row : CheckBox
        {
            readonly int index;
            public string State = "scan";
            public Row(int i)
            {
                index = i;
                AccessibleName = Names[i] + " " + Details[i];
                AutoSize = false;
                DoubleBuffered = true;
                SetStyle(ControlStyles.UserPaint | ControlStyles.ResizeRedraw, true);
            }
            protected override void OnPaint(PaintEventArgs e)
            {
                var g=e.Graphics;
                g.SmoothingMode=SmoothingMode.AntiAlias;
                bool ready=State=="ready", waiting=State=="scan";
                int unit=Math.Max(1,Height/42), side=Height*2/5, y=(Height-side)/2;
                var edge=Focused ? Orange : Color.FromArgb(239,226,211);
                using(var path=Round(new Rectangle(1,1,Width-3,Height-3),Height/5))
                using(var border=new Pen(edge,unit))
                {
                    g.FillPath(Brushes.White,path);
                    g.DrawPath(border,path);
                }
                var tint=ready ? Green : waiting ? Muted : Orange;
                var rect=new Rectangle(y,y,side,side);
                using(var box=Round(rect,side/4))
                using(var fill=new SolidBrush(tint))
                using(var pen=new Pen(Checked||ready ? Color.White : Color.FromArgb(210,192,172),Math.Max(1,side/9)))
                {
                    if(Checked||ready) {
                        if(ready)g.FillEllipse(fill,rect);else g.FillPath(fill,box);
                        g.DrawLines(pen,new Point[]{new Point(y+side/5,y+side/2),new Point(y+side*2/5,y+side*7/10),new Point(y+side*4/5,y+side/4)});
                    } else g.DrawPath(pen,box);
                }
                var flags=TextFormatFlags.VerticalCenter|TextFormatFlags.SingleLine|TextFormatFlags.EndEllipsis|TextFormatFlags.NoPrefix;
                TextRenderer.DrawText(g,Names[index],Font,new Rectangle(Height,0,Width*35/100-Height,Height),Ink,flags);
                TextRenderer.DrawText(g,Details[index],Parent.Font,new Rectangle(Width*35/100,0,Width*35/100,Height),Muted,flags);
                string tag=ready ? "已就绪" : waiting ? "检测中" : (State=="repair"?"修复  ":"")+SizeText(Sizes[index]);
                var badge=new Rectangle(Width*71/100,y/2,Width*29/100-y,Height-y);
                using(var path=Round(badge,badge.Height/3))
                using(var fill=new SolidBrush(ready?Color.FromArgb(229,248,239):Color.FromArgb(255,245,228)))
                    g.FillPath(fill,path);
                TextRenderer.DrawText(g,tag,Parent.Font,badge,tint,flags|TextFormatFlags.HorizontalCenter);
            }
        }

        public static bool Ensure(string home)
        {
            string dir=Path.Combine(home,"data"), queue=Path.Combine(dir,"runtime-install-queue.json");
            if (File.Exists(queue+".6912.done") && !File.Exists(queue+".pending")) return true;
            try
            {
                Directory.CreateDirectory(dir);
                using(var guard=new FileStream(queue+".lock",FileMode.OpenOrCreate,FileAccess.Write,FileShare.None))
                using(var form=new ComponentSetup(home))
                    return form.ShowDialog()==DialogResult.OK;
            }
            catch(Exception ex) { MessageBox.Show(ex.Message,"无法启动组件检查");return false; }
        }

        Label Caption(string text,int top,int width,int height,Font font,Color color)
        {
            var label=new Label {Text=text, Left=24,Top=top,Width=width,Height=height,Font=font,ForeColor=color,
                AutoEllipsis=true,TextAlign=ContentAlignment.MiddleLeft};
            Controls.Add(label);
            return label;
        }

        Button ActionButton(string text,int x,int y,int w,int h,bool primary)
        {
            var button=new Button {Text=text,Left=x,Top=y,Width=w,Height=h,FlatStyle=FlatStyle.Flat,
                ForeColor=primary?Color.White:Orange,BackColor=primary?Color.FromArgb(234,109,12):BackColor,
                Cursor=Cursors.Hand,Font=primary?bold:Font};
            button.FlatAppearance.BorderSize=0;
            button.FlatAppearance.MouseOverBackColor=primary?Color.FromArgb(208,90,5):Color.FromArgb(255,235,206);
            button.Resize+=(o,e)=> {
                using(var path=Round(button.ClientRectangle,9)) button.Region=new Region(path);
            };
            using(var path=Round(button.ClientRectangle,9)) button.Region=new Region(path);
            Controls.Add(button);
            return button;
        }

        ComponentSetup(string home)
        {
            this.home=home;
            dir=Path.Combine(home,"data");
            queue=Path.Combine(dir,"runtime-install-queue.json");
            pending=queue+".pending";
            marker=queue+".6912.done";
            Text="花花工具箱  ·  组件检查";
            StartPosition=FormStartPosition.CenterScreen;
            MaximizeBox=false;
            FormBorderStyle=FormBorderStyle.FixedDialog;
            Font=new Font("Microsoft YaHei UI",9);
            BackColor=Color.FromArgb(255,250,242);
            AutoScaleDimensions=new SizeF(96,96);
            AutoScaleMode=AutoScaleMode.Dpi;
            AutoScroll=true;
            ClientSize=new Size(580,560);
            Caption("准备你的创作工具",16,350,36,heading,Ink);
            summary=Caption("正在识别本机模型和运行库…",53,524,26,Font,Muted);
            rescan=ActionButton("重新检测",378,21,90,30,false);
            toggle=ActionButton("取消全选",470,21,90,30,false);
            var previous=File.Exists(pending)&&File.Exists(queue)?File.ReadAllText(queue):null;
            for(int i=0;i<Keys.Length;i++)
            {
                var row=rows[i]=new Row(i){Left=22,Top=90+i*49,Width=536,Height=45,Font=bold,Enabled=false,
                    Checked=previous==null||previous.Contains("\""+Keys[i]+"\"")};
                row.CheckedChanged+=(o,e)=>RefreshChoices();
                Controls.Add(row);
            }
            bar=new Panel{Left=24,Top=450,Width=532,Height=5,BackColor=Color.FromArgb(243,230,212)};
            bar.Paint+=(o,e)=>{using(var b=new SolidBrush(Orange))e.Graphics.FillRectangle(b,0,0,bar.Width*percent/100,bar.Height);};
            Controls.Add(bar);
            status=Caption("已安装且校验通过的组件将自动复用",460,532,28,Font,Muted);
            install=ActionButton("正在检测…",356,500,200,42,true);
            Caption("未选组件可稍后在运行库中心补装",500,322,42,Font,Muted);
            install.Enabled=toggle.Enabled=rescan.Enabled=false;
            toggle.Click+=(o,e)=>{
                bool select=rows.Any(r=>r.Enabled&&!r.Checked);
                foreach(var row in rows)if(row.Enabled)row.Checked=select;
            };
            rescan.Click+=async(o,e)=>await Scan();
            install.Click+=async(o,e)=>await Install();
            FormClosing+=(o,e)=>{if(busy)e.Cancel=true;};
            Shown+=async(o,e)=>{
                var screen=Screen.FromControl(this).WorkingArea;
                if(Height>screen.Height) {Height=screen.Height; Width=Math.Min(screen.Width,Width+SystemInformation.VerticalScrollBarWidth);CenterToScreen();}
                await Scan();
            };
        }

        void RefreshChoices()
        {
            if(scanning||busy||!scanned)return;
            int ready=rows.Count(r=>r.State=="ready");
            var selected=Enumerable.Range(0,Keys.Length).Where(i=>rows[i].Enabled&&rows[i].Checked).ToArray();
            toggle.Enabled=ready<Keys.Length;
            toggle.Text=rows.Any(r=>r.Enabled&&!r.Checked)?"全选缺失":"取消全选";
            summary.Text=string.Format("已就绪 {0} 项   ·   已选 {1} 项   ·   预计下载 {2}",ready,selected.Length,SizeText(selected.Sum(i=>Sizes[i])));
            install.Text=selected.Length>0?"安装所选并继续":"进入工具箱";
            status.Text=selected.Length==0?"已就绪的组件会自动复用。":"仅安装勾选项，全部安装建议预留 65 GB 空间。";
        }

        async Task Scan()
        {
            scanning=true;
            scanned=false;
            rescan.Enabled=toggle.Enabled=install.Enabled=false;
            install.Text="正在检测…";
            summary.Text="正在识别本机模型和运行库…";
            foreach(var row in rows){row.Enabled=false;row.State="scan";row.Invalidate();}
            var states=new string[Keys.Length];
            var paths=new string[Keys.Length];
            try
            {
                await Task.Run(()=>RunEngine(home,dir,true,(i,s)=>{},line=>{
                    var parts=line.Split(new[]{'|'},4);
                    if(parts.Length!=4)return;
                    int n=Array.IndexOf(Keys,parts[1]);
                    if(n<0)return;
                    states[n]=parts[2];paths[n]=parts[3];
                }));
                if(IsDisposed)return;
                if(states.Any(s=>s!="ready"&&s!="repair"&&s!="missing"))throw new IOException("检测结果不完整，请确认主程序与引擎版本一致。");
                for(int i=0;i<rows.Length;i++)
                {
                    var row=rows[i];
                    row.State=states[i];
                    row.Enabled=row.State!="ready";
                    if(!row.Enabled)row.Checked=false;
                    else if(row.AccessibleDescription=="已就绪")row.Checked=true;
                    row.Cursor=row.Enabled?Cursors.Hand:Cursors.Default;
                    row.AccessibleDescription=row.Enabled?(row.State=="repair"?"需要修复":"未安装"):"已就绪";
                    tips.SetToolTip(row,paths[i]);
                    row.Invalidate();
                }
                scanned=true;
            }
            catch(Exception ex)
            {
                if(IsDisposed)return;
                summary.Text="未能完成检测，请点击右上角重新检测";
                status.Text=ex.Message;
                install.Text="等待检测";
            }
            finally
            {
                scanning=false;
                if(!IsDisposed){rescan.Enabled=true;install.Enabled=scanned;}
            }
            if(!scanned||IsDisposed)return;
            RefreshChoices();
            if(rows.All(r=>r.State=="ready")){
                try {
                    if(File.Exists(pending)){File.Delete(queue); File.Delete(pending);}
                    File.WriteAllText(marker,"6.9.14");
                    DialogResult=DialogResult.OK;
                } catch(IOException ex){ status.Text=ex.Message; }
            }
        }

        async Task Install()
        {
            if(busy||!scanned)return;
            var keys=Enumerable.Range(0,rows.Length).Where(i=>rows[i].Enabled&&rows[i].Checked)
                .Select(i=>"\""+Keys[i]+"\"").ToArray();
            busy=true;
            install.Enabled=rescan.Enabled=toggle.Enabled=false;
            foreach(var row in rows)row.Enabled=false;
            install.Text="正在安装…";
            try
            {
                File.WriteAllText(pending,"6.9.14");
                File.WriteAllText(queue,"{\"components\":["+string.Join(",",keys)+"]}");
                if(keys.Length>0)
                {
                    status.Text="正在复核组件和可用空间…";
                    await Task.Run(()=>RunEngine(home,dir,false,(value,message)=>BeginInvoke((Action)(()=>{
                        percent=Math.Max(0,Math.Min(100,value));
                        bar.Invalidate();
                        for(int i=0;i<Keys.Length;i++)message=message.Replace(" "+Keys[i]+" "," "+Names[i]+" ");
                        status.Text=message;
                        install.Text="正在安装  "+percent+"%";
                    })),s=>{}));
                }
                else File.Delete(queue);
                if(File.Exists(queue))throw new IOException("组件尚未完成校验");
                File.WriteAllText(marker,"6.9.14");
                File.Delete(pending);
                busy=false;
                DialogResult=DialogResult.OK;
                return;
            }
            catch(Exception ex)
            {
                busy=false;
                MessageBox.Show(this,ex.Message,"组件未就绪");
                percent=0;bar.Invalidate();
            }
            await Scan();
        }

        protected override void Dispose(bool disposing)
        {
            if(disposing){tips.Dispose();bold.Dispose();heading.Dispose();}
            base.Dispose(disposing);
        }
        static void RunEngine(string home, string dir, bool inspect, Action<int, string> update, Action<string> scan)
        {
            string root = Path.Combine(home, "runtimes");
            if (!Directory.Exists(root) && new DriveInfo(Path.GetPathRoot(root)).AvailableFreeSpace < (65L << 30))
            {
                foreach (DriveInfo drive in DriveInfo.GetDrives())
                    if (drive.DriveType == DriveType.Fixed && drive.IsReady && drive.AvailableFreeSpace >= (65L << 30))
                    {
                        root = Path.Combine(drive.RootDirectory.FullName, "HuahuaToolboxCache", Environment.UserName, "runtimes");
                        break;
                    }
            }
            string app = AppDomain.CurrentDomain.BaseDirectory;
            var start = new ProcessStartInfo(Path.Combine(app, "core-engine.exe"), (inspect?"--inspect-components":"--prepare-components")+" \"" + dir + "\" \"" + root + "\"")
            {
                WorkingDirectory = app, CreateNoWindow = true, UseShellExecute = false,
                RedirectStandardOutput = true, StandardOutputEncoding = Encoding.UTF8
            };
            using (var proc = Process.Start(start))
            {
                string line, error = "组件安装中断，请检查网络和磁盘空间。";
                while ((line = proc.StandardOutput.ReadLine()) != null)
                {
                    int bar = line.IndexOf('|'), pct;
                    if(line.StartsWith("SCAN|"))scan(line);
                    else if (line.StartsWith("ERROR|")) error = line.Substring(6);
                    else if (bar > 0 && int.TryParse(line.Substring(0,bar), out pct)) update(pct, line.Substring(bar+1));
                }
                proc.WaitForExit();
                if (proc.ExitCode != 0) throw new IOException(error);
            }
        }
    }
}
