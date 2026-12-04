import { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { App, Button, ConfigProvider, theme } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import ProjectEditorView from "@/pages/projects/detail/editor";
import "@/lib/plugins/builtin";
import { syncActiveClientPlugins } from "@/lib/plugins/plugin-client-loader";
import { setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";
import { usePluginStore } from "@/stores/use-plugin-store";
import type { ProjectDetail } from "@/services/api/projects";

const client = new QueryClient({ defaultOptions: { queries: { retry:false } } });
// 模拟真实平台冷启动：没有插件安装表，仍须保留逐集剪辑的基础面板。
setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "platform", capabilities: { localAssets: true, providerCalls: true } });
usePluginStore.setState({ installations: [], runtimeStatuses: {}, pluginStates: {} });
syncActiveClientPlugins();
const detail = {
    project:{id:"project",name:"两集制作验收",aspectRatio:"16:9"},
    units:[{id:"episode-a",title:"第一集"},{id:"episode-b",title:"第二集"}],
    assets:[],shots:[],shotArtifacts:[{id:"existing-artifact",shotId:"existing-shot",type:"video",selected:true,resourceId:"existing-video"}],shotRevisions:[],shotReferences:[],workflows:[],tasks:[],
} as unknown as ProjectDetail;

function Harness() {
    const [dark,setDark] = useState(false);
    const [unit,setUnit] = useState("episode-a");
    const [mount,setMount] = useState(0);
    useEffect(() => {
        document.documentElement.classList.toggle("dark", dark);
        document.documentElement.dataset.theme = dark ? "dark" : "light";
    }, [dark]);
    return <ConfigProvider theme={{ algorithm:dark?theme.darkAlgorithm:theme.defaultAlgorithm }}><App>
        <div style={{height:"100vh",display:"flex",flexDirection:"column",color:dark?"#eee":"#222",background:dark?"#171717":"#fafafa"}}>
            <div><Button onClick={()=>setDark(v=>!v)}>切换主题</Button><Button onClick={()=>setUnit(v=>v==="episode-a"?"episode-b":"episode-a")}>切换测试集</Button><Button onClick={()=>setMount(v=>v+1)}>重开编辑器</Button></div>
            <div style={{flex:1,minHeight:0}}><ProjectEditorView key={`${unit}:${mount}`} detail={detail} unitId={unit}/></div>
        </div>
    </App></ConfigProvider>;
}
createRoot(document.getElementById("root")!).render(<QueryClientProvider client={client}><MemoryRouter><Harness/></MemoryRouter></QueryClientProvider>);
