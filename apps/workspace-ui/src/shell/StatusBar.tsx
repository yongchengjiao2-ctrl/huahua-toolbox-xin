import { useState } from "react";
import { Cloud, HardDrive, ShieldCheck, ShieldAlert, Folder } from "lucide-react";
import { fmtClock } from "@/core/format";
import { useInterval } from "@/core/hooks";
import { useSession } from "@/core/session";
import { useConn, apiBase } from "@/core/conn";
import { useUi } from "@/core/ui-store";
import { Tooltip } from "@/ui";

function Clock() {
  const [now, setNow] = useState(() => new Date());
  useInterval(() => setNow(new Date()), 1000);
  return <span className="hh-statusbar__clock">{fmtClock(now)}</span>;
}

function licenseSummary(st: any): { text: string; tone: "ok" | "warn" | "err" } {
  if (!st) return { text: "授权待核验", tone: "warn" };
  if (st.machine && st.machine.status === "frozen") return { text: "设备已冻结", tone: "err" };
  if (st.activated) return { text: st.accessLabel || "已激活 · 一机一码", tone: "ok" };
  if (st.accessLabel && String(st.accessLabel).startsWith("会员畅享")) return { text: st.accessLabel, tone: "ok" };
  const rem = Number(st.freeRemaining ?? 0);
  const tot = Number(st.freeTotal ?? 10);
  return { text: `免费试用剩余 ${rem}/${tot} 次`, tone: rem > 3 ? "ok" : rem > 0 ? "warn" : "err" };
}

export function StatusBar() {
  const health = useSession((s) => s.health);
  const phase = useSession((s) => s.phase);
  const license = useSession((s) => s.license);
  const mode = useConn((s) => s.mode);
  const openLicense = useUi((s) => s.openLicense);
  const openLogin = useUi((s) => s.openLogin);

  const isServer = health?.mode === "server";
  const isRemote = mode === "remote" || isServer;
  const online = Boolean(health) && phase !== "error";
  const lic = licenseSummary(license);

  return (
    <footer className="hh-statusbar">
      <button className="hh-statusbar__item" onClick={() => openLogin()}>
        <span className={online ? "hh-statusbar__dot" : "hh-statusbar__dot hh-statusbar__dot--err"} />
        {isRemote ? <Cloud /> : <HardDrive />}
        {!online
          ? "内核连接中…"
          : isRemote
            ? `云端服务在线 · ${(apiBase() || location.origin).replace(/^https?:\/\//, "")}`
            : "本机微内核在线 · 离线可用"}
      </button>
      {health?.dataDir && !isServer && (
        <Tooltip content={health.dataDir} side="top">
          <span className="hh-statusbar__item">
            <Folder />
            <span className="hh-ellipsis" style={{ maxWidth: 280 }}>
              {health.dataDir}
            </span>
          </span>
        </Tooltip>
      )}
      <span className="hh-statusbar__spacer" />
      <button className="hh-statusbar__item" onClick={() => openLicense()}>
        <span className={lic.tone === "ok" ? "hh-statusbar__dot" : lic.tone === "warn" ? "hh-statusbar__dot hh-statusbar__dot--warn" : "hh-statusbar__dot hh-statusbar__dot--err"} />
        {lic.tone === "ok" ? <ShieldCheck /> : <ShieldAlert />}
        {lic.text}
      </button>
      <Clock />
    </footer>
  );
}
