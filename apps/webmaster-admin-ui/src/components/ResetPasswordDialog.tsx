/* 站长重置用户密码：POST admin/users/reset-password。临时密码只在这次响应里出现，只放在组件状态里，关闭即丢弃 */
import { useState } from "react";
import { Check, Copy, Eye, EyeOff, KeyRound, TriangleAlert } from "lucide-react";
import { Button, Dialog, Field, IconButton, Input, Seg } from "@hh/ui";
import { api } from "@/api/endpoints";

export function ResetPasswordDialog({ userId, label, onClose, onDone }: { userId: string; label: string; onClose: () => void; onDone: () => void }) {
  const [mode, setMode] = useState<"auto" | "own">("auto");
  const [text, setText] = useState("");
  const [show, setShow] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  /** null：还没重置；空字符串：用了自己填的密码；其余是临时密码 */
  const [result, setResult] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [warn, setWarn] = useState("");
  const size = [...text].length;

  const run = async () => {
    if (mode === "own" && (size < 6 || size > 128)) return setError("密码长度需为 6–128 位");
    setBusy(true);
    setError("");
    try {
      const r = await api.resetPassword(userId, mode === "own" ? text : undefined);
      setText("");
      setResult(r.password || "");
      onDone();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  // 临时密码只显示这一次：没复制时，点空白处或按 Esc 不会直接关掉
  const close = () => {
    if (busy) return;
    if (result && !copied && !warn) return setWarn("还没复制。关闭后就看不到了，忘记的话只能再重置一次。");
    onClose();
  };

  if (result !== null)
    return (
      <Dialog
        open
        onClose={close}
        width={480}
        title="密码已重置"
        description={label}
        footer={
          <Button variant="primary" onClick={onClose}>
            {result ? "我已记下，关闭" : "关闭"}
          </Button>
        }
      >
        {result ? (
          <div className="u6-temp">
            <span id="tempPasswordLabel">临时密码</span>
            <div className="u6-temp__row">
              <code aria-labelledby="tempPasswordLabel">{result}</code>
              <Button
                variant="secondary"
                icon={copied ? <Check /> : <Copy />}
                onClick={async () => {
                  const ok = (await navigator.clipboard?.writeText(result).then(
                    () => true,
                    () => false,
                  )) ?? false;
                  setCopied(ok);
                  setWarn(ok ? "" : "浏览器不让自动复制，请选中上面的密码手动复制。");
                }}
              >
                {copied ? "已复制" : "复制"}
              </Button>
            </div>
            <p className="adm-dialog__text">请把这个密码转告用户，提醒对方登录后马上改成自己的密码。关闭后这里不再显示。</p>
            {warn && (
              <p className="u6-callout is-warning" role="alert">
                <TriangleAlert /> {warn}
              </p>
            )}
          </div>
        ) : (
          <p className="adm-dialog__text">新密码已经生效，请转告用户。旧密码已失效，该用户在所有设备上都需要重新登录。</p>
        )}
      </Dialog>
    );

  return (
    <Dialog
      open
      onClose={close}
      width={480}
      title="重置密码"
      description={label}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            取消
          </Button>
          <Button variant="danger" icon={<KeyRound />} loading={busy} disabled={mode === "own" && !text} onClick={run}>
            确认重置
          </Button>
        </>
      }
    >
      <p className="adm-dialog__text">旧密码立即失效，该用户在网页和客户端的登录会全部下线，需要用新密码重新登录。余额、会员和订单不受影响。</p>
      <Seg
        block
        aria-label="新密码从哪来"
        value={mode}
        onChange={(v) => {
          setMode(v);
          setError("");
        }}
        options={[
          { value: "auto", label: "自动生成" },
          { value: "own", label: "自己填" },
        ]}
      />
      {mode === "auto" ? (
        <p className="hh-muted u6-mt">会生成一个 14 位临时密码，只显示一次。</p>
      ) : (
        <div className="u6-mt">
          <Field label="新密码" hint="6–128 位" error={error || undefined}>
            <Input
              type={show ? "text" : "password"}
              value={text}
              maxLength={128}
              autoComplete="new-password"
              autoFocus
              onChange={(e) => {
                setText(e.target.value);
                setError("");
              }}
              onKeyDown={(e) => e.key === "Enter" && text && !busy && run()}
              suffix={<IconButton size="sm" label={show ? "隐藏密码" : "显示密码"} icon={show ? <EyeOff /> : <Eye />} onClick={() => setShow(!show)} />}
            />
          </Field>
        </div>
      )}
      {error && mode === "auto" && (
        <p className="u6-callout is-danger" role="alert">
          <TriangleAlert /> {error}
        </p>
      )}
    </Dialog>
  );
}
