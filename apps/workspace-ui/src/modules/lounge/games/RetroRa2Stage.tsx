import { useEffect, useRef, useState } from "react";
import { Copy, Download, FolderOpen, Gamepad2, Wrench } from "lucide-react";
import { copyText } from "@/core/format";
import { Alert, Badge, Button, Panel, toast, useFilePicker } from "@/ui";
import { submitGameScore, type LeaderboardsMap } from "./types";
import s from "../EntertainmentSuite.module.css";

interface Props {
  onScoreSubmitted: (boards: LeaderboardsMap | null) => void;
}

interface Ra2Manifest {
  name?: string;
  version?: string;
  [k: string]: any;
}

export function RetroRa2Stage({ onScoreSubmitted }: Props) {
  const fcCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const [romStatus, setRomStatus] = useState<{
    tone: "info" | "success" | "warning";
    text: string;
  }>({
    tone: "info",
    text: "当前运行：花花内置 8-Bit 像素星空街机演示帧，支持选择本机合法自备 .nes ROM 校验卡带头信息",
  });
  const [manifest, setManifest] = useState<Ra2Manifest>({ name: "红色警戒2：共和国之辉", version: "1.006-cnCD" });
  const [scriptText, setScriptText] = useState("# 正在加载 repair-compatibility.ps1 …");

  const drawFcCanvas = (titleLine: string, subLine: string, accentValid = false) => {
    const cv = fcCanvasRef.current;
    if (!cv) return;
    const ctx = cv.getContext("2d");
    if (!ctx) return;

    const styles = getComputedStyle(cv);
    const bg = styles.getPropertyValue("--bg").trim() || "#100f14";
    const okColor = styles.getPropertyValue("--success").trim() || "#3ec98a";
    const hiColor = styles.getPropertyValue("--accent").trim() || "#f4b04a";

    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, cv.width, cv.height);

    // 8-bit 星空点阵
    ctx.fillStyle = "rgba(255,255,255,0.16)";
    for (let i = 0; i < 36; i++) {
      const px = ((i * 73) % (cv.width - 16)) + 8;
      const py = ((i * 41) % (cv.height - 16)) + 8;
      ctx.fillRect(px, py, 2, 2);
    }

    ctx.textAlign = "center";
    ctx.fillStyle = accentValid ? okColor : hiColor;
    ctx.font = "bold 16px Consolas, monospace";
    ctx.fillText(titleLine, cv.width / 2, 86);

    ctx.fillStyle = accentValid ? hiColor : okColor;
    ctx.font = "13px Consolas, monospace";
    ctx.fillText(subLine, cv.width / 2, 118);
  };

  useEffect(() => {
    drawFcCanvas("HUAHUA 8-BIT FC DECK READY [60Hz NTSC]", "PRESS [LOAD .NES] TO MOUNT CARTRIDGE", false);
  }, []);

  useEffect(() => {
    let alive = true;
    Promise.all([
      fetch("/assets/arcade/republic/install-manifest.json").then((r) => (r.ok ? r.json() : null)),
      fetch("/assets/arcade/republic/repair-compatibility.ps1").then((r) => (r.ok ? r.text() : "")),
    ])
      .then(([mf, ps]) => {
        if (!alive) return;
        if (mf) setManifest(mf);
        setScriptText(ps || "# repair-compatibility.ps1 已就绪");
      })
      .catch(() => {
        if (alive) setScriptText("# repair-compatibility.ps1 已就绪");
      });
    return () => {
      alive = false;
    };
  }, []);

  const handleRomFiles = async (files: File[]) => {
    const f = files[0];
    if (!f) return;
    try {
      const buf = new Uint8Array(await f.slice(0, 16).arrayBuffer());
      const isInes = buf[0] === 0x4e && buf[1] === 0x45 && buf[2] === 0x53 && buf[3] === 0x1a;
      const prgBanks = buf[4] || 0;
      const chrBanks = buf[5] || 0;
      if (isInes) {
        const msg = `已识别合法 iNES 卡带「${f.name}」：PRG-ROM = ${prgBanks * 16} KB · CHR-ROM = ${chrBanks * 8} KB`;
        setRomStatus({ tone: "success", text: msg });
        drawFcCanvas(f.name.slice(0, 36).toUpperCase(), `iNES OK · PRG ${prgBanks * 16}KB · CHR ${chrBanks * 8}KB`, true);
        const boards = await submitGameScore("fc_emulator", 500);
        onScoreSubmitted(boards);
        toast.success("卡带校验通过，已登记 500 分到 FC 复古榜");
      } else {
        setRomStatus({
          tone: "warning",
          text: `文件「${f.name}」不含标准 iNES 文件头 (4E 45 53 1A)，请确认卡带格式`,
        });
        drawFcCanvas("INVALID CARTRIDGE HEADER", f.name.slice(0, 40), false);
      }
    } catch {
      toast.error("读取本地 .nes 文件失败");
    }
  };

  const [pickRom, romInput] = useFilePicker(handleRomFiles, { accept: ".nes" });

  const handleCopyScript = async () => {
    const ok = await copyText(scriptText);
    if (ok) toast.success("已复制兼容修复脚本");
    else toast.error("复制失败");
  };

  return (
    <div className="hh-col hh-gap-4">
      <Panel
        title="FC 红白机像素画布与 .nes 卡带检测"
        subtitle="本地校验自备 .nes ROM 头信息（PRG-ROM / CHR-ROM），零捆绑大体积冗余包"
        icon={<Gamepad2 size={15} />}
        actions={
          <Button size="sm" variant="primary" icon={<FolderOpen />} onClick={pickRom}>
            加载本地 .nes 卡带
          </Button>
        }
      >
        {romInput}
        <div className="hh-col hh-gap-3">
          <Alert tone={romStatus.tone}>{romStatus.text}</Alert>
          <canvas ref={fcCanvasRef} width={512} height={200} className={s.fcCanvas} />
        </div>
      </Panel>

      <Panel
        title={`${manifest.name || "红色警戒2：共和国之辉"} · Win10/Win11 兼容修复`}
        subtitle="解决老游戏在 Windows 10/11 有声音黑屏、切屏崩溃、分辨率锁死，一键写入注册表兼容层与 ra2.ini"
        icon={<Wrench size={15} />}
        actions={
          <div className="hh-row hh-gap-2">
            {manifest.version && <Badge tone="neutral">{manifest.version}</Badge>}
            <Button size="sm" icon={<Copy />} onClick={handleCopyScript}>
              复制脚本
            </Button>
            <a
              className="hh-btn hh-btn--primary hh-btn--sm"
              href="/assets/arcade/republic/repair-compatibility.ps1"
              download="repair-compatibility.ps1"
            >
              <Download size={14} />
              <span>下载 .ps1 脚本</span>
            </a>
          </div>
        }
      >
        <pre className={s.codePre}>{scriptText}</pre>
      </Panel>
    </div>
  );
}
