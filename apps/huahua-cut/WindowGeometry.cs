using System;
using System.Drawing;

namespace HuahuaCut;

/// <summary>窗口位置的纯计算，不碰系统接口，scripts/window-geometry-test 直接编译它来测试。</summary>
internal static class WindowGeometry
{
    /// <summary>
    /// WM_GETMINMAXINFO 要的最大化位置：相对窗口所在显示器的左上角，不是桌面坐标。
    /// 左侧副屏的桌面坐标是负数，直接交给系统，窗口会跑到屏幕外面。
    /// </summary>
    internal static Rectangle Maximized(Rectangle monitor, Rectangle work) =>
        new Rectangle(work.X - monitor.X, work.Y - monitor.Y, work.Width, work.Height);

    /// <summary>最小尺寸不能超过工作区，否则小屏或高缩放时最大化后有一部分在屏幕外。</summary>
    internal static Size MinTrack(Size min, Rectangle work) =>
        new Size(Math.Min(min.Width, work.Width), Math.Min(min.Height, work.Height));

    /// <summary>鼠标消息里的屏幕坐标是两个有符号 16 位数，左侧或上方的副屏是负数。</summary>
    internal static Point ScreenPoint(long lParam) =>
        new Point(unchecked((short)(lParam & 0xFFFF)), unchecked((short)((lParam >> 16) & 0xFFFF)));

    /// <summary>边缘缩放的命中结果（HTLEFT 等），0 表示不在边缘。</summary>
    internal static int EdgeHit(Point p, Size client, int grip)
    {
        bool l = p.X <= grip, r = p.X >= client.Width - grip, t = p.Y <= grip, b = p.Y >= client.Height - grip;
        if (t && l) return 13;
        if (t && r) return 14;
        if (b && l) return 16;
        if (b && r) return 17;
        if (l) return 10;
        if (r) return 11;
        if (t) return 12;
        return b ? 15 : 0;
    }
}
