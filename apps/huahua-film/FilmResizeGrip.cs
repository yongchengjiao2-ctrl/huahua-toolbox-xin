using System;
using System.Drawing;
using System.Windows.Forms;

namespace MeowToolbox;
// Owned corner windows stay above the native video surface without recreating its HWND.
internal sealed class FilmResizeGrip : Form
{
    private readonly Form player;
    private readonly int corner;
    private readonly Action<bool> resizing;
    private Point origin;
    private Rectangle original;
    private bool dragging;
    internal FilmResizeGrip(Form player,int corner,Action<bool> resizing)
    {
        this.player=player;this.corner=corner;this.resizing=resizing;
        FormBorderStyle=FormBorderStyle.None;ShowInTaskbar=false;StartPosition=FormStartPosition.Manual;
        AutoScaleMode=AutoScaleMode.None;MinimumSize=MaximumSize=Size=new Size(22,22);BackColor=Color.FromArgb(26,34,30);Opacity=.01;DoubleBuffered=true;
        Cursor=corner==0||corner==3?Cursors.SizeNWSE:Cursors.SizeNESW;
        AccessibleName="拖动调整画面大小";
    }
    protected override bool ShowWithoutActivation=>true;
    internal void Align(){Location=new Point((corner&1)==0?player.Left:player.Right-Width,(corner&2)==0?player.Top:player.Bottom-Height);if(!Visible){Show(player);BringToFront();}}
    protected override void OnPaint(PaintEventArgs e){e.Graphics.Clear(Color.Black);}
    protected override void OnMouseDown(MouseEventArgs e){base.OnMouseDown(e);if(e.Button!=MouseButtons.Left)return;origin=Cursor.Position;original=player.Bounds;dragging=true;resizing(true);Capture=true;}
    internal static Rectangle ResizeBounds(Rectangle rect,int corner,Point delta,Size minimum,Rectangle screen)
    {
        bool left=(corner&1)==0,top=(corner&2)==0;
        double ratio=rect.Width/(double)rect.Height;
        double dx=left?-delta.X:delta.X,dy=top?-delta.Y:delta.Y;
        double width=rect.Width+(Math.Abs(dx)>=Math.Abs(dy*ratio)?dx:dy*ratio);
        double minWidth=Math.Max(minimum.Width,minimum.Height*ratio);
        double maxWidth=Math.Min(left?rect.Right-screen.Left:screen.Right-rect.Left,(top?rect.Bottom-screen.Top:screen.Bottom-rect.Top)*ratio);
        int w=(int)Math.Round(Math.Max(minWidth,Math.Min(maxWidth,width)));
        int h=(int)Math.Round(w/ratio);
        return new Rectangle(left?rect.Right-w:rect.Left,top?rect.Bottom-h:rect.Top,w,h);
    }
    protected override void OnMouseMove(MouseEventArgs e){base.OnMouseMove(e);if(!dragging)return;var p=Cursor.Position;player.Bounds=ResizeBounds(original,corner,new Point(p.X-origin.X,p.Y-origin.Y),player.MinimumSize,Screen.FromRectangle(original).WorkingArea);}
    protected override void OnMouseUp(MouseEventArgs e){base.OnMouseUp(e);if(e.Button==MouseButtons.Left)Finish();}
    protected override void OnMouseCaptureChanged(EventArgs e){base.OnMouseCaptureChanged(e);if(!Capture)Finish();}
    private void Finish(){if(!dragging)return;dragging=false;Capture=false;resizing(false);if(player.Visible)Align();}
}
