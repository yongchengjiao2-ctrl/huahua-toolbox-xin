import { ChevronRight, Clapperboard } from "lucide-react";
import { RoughWizard } from "./RoughWizard";
import { ScriptFlow, useFlow } from "./ScriptFlow";
import { useCut } from "@/lib/store";

export function RoughCutTab() {
  const p = useCut(s => s.project)!;
  const catalog = useCut(s => s.catalog);
  const wizard=useFlow(s=>s.wizard);
  const owner=useCut(s=>s.cloud.loggedIn?s.cloud.user?.id:undefined);
  return <div className="panel-body rc-body">
    {catalog?.release?<RoughWizard key={JSON.stringify([p.id,owner,catalog.release.version])} p={p} owner={owner} catalog={catalog}/>:<button data-cut-entry="right.script" className="sf-start" onClick={()=>useFlow.setState({wizard:true})}><Clapperboard/><b>引用剧本剪辑</b><ChevronRight/><span>导入剧本 · 设置剪辑要求 · 按步骤生成粗剪</span></button>}
    {wizard && !catalog?.release && <ScriptFlow/>}
  </div>
}
