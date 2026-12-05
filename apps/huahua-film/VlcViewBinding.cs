using System;
using System.Reflection;

namespace MeowToolbox;
internal static class VlcViewBinding {
    // Resolve the installed view API before calling it. A stale/mismatched DLL must
    // produce a recoverable player error, not a JIT MissingMethodException outside
    // the async event handler's try/catch.
    internal static void Attach(object view,object player) {
        if(view==null)return;
        var property=view.GetType().GetProperty("MediaPlayer",BindingFlags.Public|BindingFlags.Instance);
        if(property==null||!property.CanWrite||player!=null&&!property.PropertyType.IsInstanceOfType(player))throw new InvalidOperationException("播放器组件版本不一致，请使用本机完整版本重新打开花花工具箱。");
        try{property.SetValue(view,player,null);}catch(TargetInvocationException ex){throw new InvalidOperationException("播放器画面连接失败："+(ex.InnerException?.Message??ex.Message),ex.InnerException??ex);}
    }
    internal static void Detach(object view){try{Attach(view,null);}catch(Exception ex){System.Diagnostics.Trace.WriteLine("Detach VLC view: "+ex.Message);}}
}
