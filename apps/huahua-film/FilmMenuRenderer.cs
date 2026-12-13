using System.Drawing;
using System.Drawing.Drawing2D;
using System.Windows.Forms;

namespace MeowToolbox;
internal sealed class FilmMenuRenderer : ToolStripProfessionalRenderer
{
    private static readonly Color Panel=Color.FromArgb(22,22,26),Accent=Color.FromArgb(255,138,61);
    internal FilmMenuRenderer(){RoundedEdges=false;}
    protected override void OnRenderToolStripBackground(ToolStripRenderEventArgs e){e.Graphics.Clear(Panel);}
    protected override void OnRenderToolStripBorder(ToolStripRenderEventArgs e){using var pen=new Pen(Color.FromArgb(55,55,62));e.Graphics.DrawRectangle(pen,0,0,e.ToolStrip.Width-1,e.ToolStrip.Height-1);}
    protected override void OnRenderImageMargin(ToolStripRenderEventArgs e){}
    protected override void OnRenderMenuItemBackground(ToolStripItemRenderEventArgs e)
    {
        if(!e.Item.Selected||!e.Item.Enabled)return;
        var rect=new Rectangle(2,1,e.Item.Width-4,e.Item.Height-2);e.Graphics.SmoothingMode=SmoothingMode.AntiAlias;
        using var path=new GraphicsPath();int d=10;path.AddArc(rect.Left,rect.Top,d,d,180,90);path.AddArc(rect.Right-d,rect.Top,d,d,270,90);path.AddArc(rect.Right-d,rect.Bottom-d,d,d,0,90);path.AddArc(rect.Left,rect.Bottom-d,d,d,90,90);path.CloseFigure();
        using var fill=new SolidBrush(Color.FromArgb(66,42,30));e.Graphics.FillPath(fill,path);
    }
    protected override void OnRenderItemText(ToolStripItemTextRenderEventArgs e){e.TextColor=!e.Item.Enabled?Color.FromArgb(100,108,119):e.Item.Selected?Accent:Color.FromArgb(222,229,236);TextRenderer.DrawText(e.Graphics,e.Text,e.TextFont,new Rectangle(16,0,e.Item.Width-34,e.Item.Height),e.TextColor,TextFormatFlags.VerticalCenter|TextFormatFlags.Left|TextFormatFlags.SingleLine|TextFormatFlags.NoPrefix);}
    protected override void OnRenderArrow(ToolStripArrowRenderEventArgs e){e.ArrowColor=e.Item.Selected?Accent:Color.FromArgb(137,149,161);base.OnRenderArrow(e);}
    protected override void OnRenderSeparator(ToolStripSeparatorRenderEventArgs e){using var pen=new Pen(Color.FromArgb(51,57,65));e.Graphics.DrawLine(pen,10,e.Item.Height/2,e.Item.Width-10,e.Item.Height/2);}
    protected override void OnRenderItemCheck(ToolStripItemImageRenderEventArgs e){using var pen=new Pen(Accent,2);int x=e.ImageRectangle.Left,y=e.ImageRectangle.Top;e.Graphics.DrawLines(pen,new[]{new Point(x+3,y+8),new Point(x+6,y+11),new Point(x+13,y+4)});}
}
