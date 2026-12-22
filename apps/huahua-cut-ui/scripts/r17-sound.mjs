// Browser fixture for TestR17SoundDesign. Build in memory, never overwrite dist.
import path from "node:path";
import fs from "node:fs";
import react from "@vitejs/plugin-react";
import {build} from "vite";
const result=await build({
  configFile:false,resolve:{alias:{"@":path.resolve("src"),"@hh/ui":path.resolve("../../packages/huahua-ui/src")},dedupe:["react","react-dom","lucide-react"]},
  plugins:[react(),{
    name:"design-fixture",
    resolveId(id){if(id==="r17.tsx")return path.resolve(id)},
    load(id){if(id===path.resolve("r17.tsx"))return `
      import "@/styles.css";
      import "@/adaptive.css";
      import {createRoot} from "react-dom/client";
      import {Player} from "@/editor/Player";
      import {MusicTab} from "@/editor/MusicTab";
      import {useCut} from "@/lib/store";
      import {api} from "@/lib/api";
      async function mount(){
        const {catalog,pid}=await (await fetch("/fixture")).json();
        const cloud=await api.cloud();
        const data=await api.project(pid);
        useCut.setState({...data,view:"editor",settings:{soundMode:"cloud"},cloud,catalog});
        createRoot(document.querySelector("main")).render(<MusicTab/>);
        const player=document.createElement("div")
        player.style.cssText="position:fixed;top:0;left:360px;width:600px;height:400px;display:flex;flex-direction:column"
        document.body.appendChild(player)
        createRoot(player).render(<Player/>)
      }
      mount()
    `}
  }],
  build:{write:false,cssCodeSplit:false,rollupOptions:{input:"r17.tsx",output:{entryFileNames:"design.js",assetFileNames:"[name][extname]"}}}
});
for(const f of result.output){fs.mkdirSync(path.dirname(path.join(process.argv[2],f.fileName)),{recursive:true});fs.writeFileSync(path.join(process.argv[2],f.fileName),f.code||f.source,{flag:"wx"});
}
