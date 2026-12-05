using System;
using System.Drawing;
using System.Runtime.CompilerServices;
using System.Runtime.InteropServices;
using System.Windows.Forms;

namespace MeowToolbox;

// Remember the real pre-minimize state. Setting WindowState=Normal from a
// shortcut discards maximized state; repainting alone cannot repair that.
internal sealed class TaskbarWindowRecovery : NativeWindow
{
    private static readonly ConditionalWeakTable<Form, TaskbarWindowRecovery> windows = new ConditionalWeakTable<Form, TaskbarWindowRecovery>();
    private readonly Form form;
    private readonly Action layout;
    private FormWindowState lastState = FormWindowState.Normal;
    private bool minimized, queued, repairing;
    internal TaskbarWindowRecovery(Form target, Action restoreLayout)
    {
        form = target; layout = restoreLayout; windows.Add(target, this);
        if (form.WindowState != FormWindowState.Minimized) lastState = form.WindowState;
        form.HandleCreated += delegate { AssignHandle(form.Handle); };
        form.HandleDestroyed += delegate { ReleaseHandle(); };
        if (form.IsHandleCreated) AssignHandle(form.Handle);
    }
    protected override void WndProc(ref Message m)
    {
        bool restored = false;
        if (m.Msg == 5 && !repairing) {
            int state = m.WParam.ToInt32();
            if (state == 1) minimized = true;
            else if (state == 0 || state == 2) {
                restored = minimized; minimized = false;
                if (!restored) lastState = state == 2 ? FormWindowState.Maximized : FormWindowState.Normal;
            }
        }
        base.WndProc(ref m);
        if (restored) QueueRecovery();
    }
    private void QueueRecovery()
    {
        if (queued || !form.IsHandleCreated || form.IsDisposed) return;
        queued = true;
        form.BeginInvoke((Action)(() => {
            queued = false;
            if (form.IsDisposed || !form.Visible || form.WindowState == FormWindowState.Minimized) return;
            repairing = true;
            try {
                if (lastState == FormWindowState.Maximized) form.WindowState = FormWindowState.Maximized;
                if (form.WindowState == FormWindowState.Normal) {
                    Rectangle bounds = form.Bounds;
                    bool visible = false;
                    foreach (Screen screen in Screen.AllScreens) {
                        var overlap = Rectangle.Intersect(screen.WorkingArea, bounds);
                        if (overlap.Width >= Math.Min(160, bounds.Width) && overlap.Height >= Math.Min(80, bounds.Height)) visible = true;
                    }
                    if (!visible) {
                        var area = Screen.FromControl(form).WorkingArea;
                        form.Bounds = new Rectangle(area.Left, area.Top, Math.Min(bounds.Width, area.Width), Math.Min(bounds.Height, area.Height));
                    }
                }
                form.PerformLayout(); layout?.Invoke(); form.Invalidate();
            } finally { repairing = false; }
        }));
    }
    internal static void Restore(Form target)
    {
        if (target == null || target.IsDisposed) return;
        if(Program.IsDesignV3 && target is ChatTaskbarWindow chat)chat.PreparePresentation();
        bool fastChat=Program.IsDesignV3;
        if (target.WindowState == FormWindowState.Minimized) {
            if(fastChat) {
                ShowWindowAsync(target.Handle,windows.TryGetValue(target,out var saved)&&saved.lastState==FormWindowState.Maximized?3:9);
                if(windows.TryGetValue(target,out var pending))pending.QueueRecovery();
                return;
            }
            if(!Program.IsDesignV3) target.Hide();
            target.WindowState = windows.TryGetValue(target, out var tracked) ? tracked.lastState : FormWindowState.Normal;
        }
        if (!target.Visible) {
            target.PerformLayout();
            if (windows.TryGetValue(target, out var preparing)) preparing.layout?.Invoke();
            target.Show();
        }
        if (windows.TryGetValue(target, out var recovery)) recovery.QueueRecovery();
        if(!fastChat){target.BringToFront(); target.Activate();}
    }
    [DllImport("user32.dll")]private static extern bool ShowWindowAsync(IntPtr handle,int command);
}
