using System;
using System.Drawing;
using HuahuaCut;

int bad = 0, count = 0;
void Check(string name, object got, object want)
{
    count++;
    if (Equals(got, want)) return;
    bad++;
    Console.WriteLine($"失败 {name}：得到 {got}，应为 {want}");
}
// 系统把 WM_GETMINMAXINFO 里的位置加上显示器左上角，得到窗口在桌面上的位置
static Rectangle OnDesktop(Rectangle monitor, Rectangle answer) => new(monitor.X + answer.X, monitor.Y + answer.Y, answer.Width, answer.Height);

var screens = new (string Name, Rectangle R)[]
{
    ("主屏 1920×1080", new(0, 0, 1920, 1080)),
    ("左侧副屏", new(-1920, 0, 1920, 1080)),
    ("左侧副屏，偏下，2560×1440", new(-2560, 200, 2560, 1440)),
    ("右侧副屏 3840×2160", new(1920, 0, 3840, 2160)),
    ("右侧副屏，偏上，竖放", new(1920, -400, 1080, 1920)),
    ("上方副屏", new(0, -1440, 2560, 1440)),
    ("小屏 1366×768", new(0, 0, 1366, 768)),
};
// 任务栏在四边或没有任务栏；厚度对应 100% / 125% / 150% / 200% 缩放
int offscreen = 0;
foreach (var (name, m) in screens)
    foreach (int bar in new[] { 40, 50, 60, 80 })
        foreach (var (edge, work) in new (string, Rectangle)[]
        {
            ("下", new(m.X, m.Y, m.Width, m.Height - bar)),
            ("上", new(m.X, m.Y + bar, m.Width, m.Height - bar)),
            ("左", new(m.X + bar, m.Y, m.Width - bar, m.Height)),
            ("右", new(m.X, m.Y, m.Width - bar, m.Height)),
            ("无", m),
        })
        {
            Check($"{name} 任务栏{edge} {bar}", OnDesktop(m, WindowGeometry.Maximized(m, work)), work);
            if (OnDesktop(m, work) != work) offscreen++; // 6.9.22 的写法：把工作区的桌面坐标直接当答案
        }
Check("旧写法确实会摆错", offscreen > 0, true);
Check("旧写法在左侧副屏上完全看不见", OnDesktop(new(-1920, 0, 1920, 1080), new(-1920, 0, 1920, 1040)).Right <= -1920, true);

Check("最小尺寸不变", WindowGeometry.MinTrack(new(820, 520), new(0, 0, 1920, 1040)), new Size(820, 520));
Check("200% 缩放的小屏", WindowGeometry.MinTrack(new(1640, 1040), new(0, 0, 1366, 688)), new Size(1366, 688));

static long LParam(int x, int y) => (int)((ushort)(short)y << 16 | (ushort)(short)x);
foreach (var p in new Point[] { new(0, 0), new(1919, 1079), new(-1900, 30), new(-5, -1200), new(5700, 2100) })
    Check($"鼠标坐标 {p}", WindowGeometry.ScreenPoint(LParam(p.X, p.Y)), p);

var size = new Size(1000, 700);
foreach (var (x, y, want) in new[] { (500, 300, 0), (0, 300, 10), (999, 300, 11), (500, 0, 12), (500, 699, 15), (0, 0, 13), (999, 0, 14), (0, 699, 16), (999, 699, 17), (7, 7, 0) })
    Check($"边缘 {x},{y}", WindowGeometry.EdgeHit(new(x, y), size, 6), want);

Console.WriteLine($"{count - bad}/{count} 通过；同样的屏幕里，旧写法有 {offscreen} 种摆放会偏离工作区");
return bad == 0 ? 0 : 1;
