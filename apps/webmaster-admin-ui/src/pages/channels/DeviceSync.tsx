/* 设备同步：旧版 showDevices —— GET webmaster/sync-devices；展开时读取，页面可见时每 15 秒刷新 */
import { useCallback, useEffect, useRef, useState } from "react";
import { MonitorSmartphone, RefreshCw } from "lucide-react";
import { Button, Card, Chip, Table, type Column } from "@hh/ui";
import { request } from "@/api/client";
import { fmtTime } from "@/lib/format";

interface Device {
  device: string;
  client: string;
  version?: string;
  revision?: number;
  target?: number;
  online: boolean;
  failure?: string;
  lastFailure?: string;
  seen?: string;
}
const REASONS: Record<string, string> = { network: "连接中断", server: "配置服务不可用", auth: "登录失效", cache: "缓存写入失败", invalid: "配置校验失败" };

export function DeviceSync({ defaultOpen = false }: { defaultOpen?: boolean }) {
  const [open, setOpen] = useState(defaultOpen);
  const [items, setItems] = useState<Device[] | null>(null);
  const [summary, setSummary] = useState("");
  const seq = useRef(0);
  const refresh = useCallback(async () => {
    const t = ++seq.current;
    setSummary("读取回执…");
    try {
      const { items } = await request<{ items: Device[] }>("/api/v1/webmaster/sync-devices");
      if (t !== seq.current) return;
      const list = items || [];
      setItems(list);
      setSummary(list.length ? `${list.filter((d) => d.online).length} 台在线 · 最近 24 小时 ${list.length} 台` : "最近 24 小时没有设备回执：客户端登录并同步剪辑配置后会出现");
    } catch (e) {
      if (t === seq.current) {
        setItems([]);
        setSummary((e as Error).message);
      }
    }
  }, []);
  useEffect(() => {
    if (!open) return;
    refresh();
    const timer = setInterval(() => !document.hidden && refresh(), 15000);
    return () => clearInterval(timer);
  }, [open, refresh]);

  const columns: Column<Device>[] = [
    { key: "device", title: "设备", mono: true, render: (d) => d.device.slice(0, 10) },
    { key: "client", title: "客户端" },
    { key: "rev", title: "修订 / 摘要", mono: true, render: (d) => (d.version ? `v${d.revision} · ${d.version.slice(0, 10)}` : "未记录") },
    {
      key: "state",
      title: "同步状态",
      render: (d) => {
        const r = REASONS[d.failure || ""] || (!d.version ? "待同步" : d.target !== d.revision ? `版本落后 · 目标 v${d.target}` : "已同步");
        return (
          <Chip size="sm" dot tone={d.failure ? "danger" : r === "已同步" ? "success" : "warning"}>
            {d.online ? "在线" : "离线"} · {r}
          </Chip>
        );
      },
    },
    { key: "seen", title: "最近回执", muted: true, render: (d) => fmtTime(d.seen) },
    { key: "fail", title: "最近失败", render: (d) => REASONS[d.lastFailure || ""] || "无" },
  ];
  return (
    <Card
      padding="none"
      title="设备同步"
      icon={<MonitorSmartphone />}
      subtitle={open ? summary : "展开后读取各客户端的配置同步回执"}
      actions={
        <>
          {open && (
            <Button size="sm" variant="ghost" icon={<RefreshCw />} onClick={refresh}>
              刷新设备状态
            </Button>
          )}
          <Button size="sm" variant="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>
            {open ? "收起" : "展开"}
          </Button>
        </>
      }
    >
      {open && items && items.length > 0 && <Table columns={columns} rows={items} rowKey={(d) => d.device} minWidth={720} dense aria-label="设备同步" />}
    </Card>
  );
}
