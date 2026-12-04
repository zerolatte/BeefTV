import { afterAll, beforeAll, expect, test } from "bun:test";
import { spawn, type ChildProcess } from "node:child_process";
import { readdir, readFile } from "node:fs/promises";

let endpoint:string;
let server:ReturnType<typeof Bun.serve>;
const timelines:Record<string,{revision:number;timeline:unknown}>={};
let rejectSave=false;
let assetLinkRequests=0;
let browserHost:ChildProcess;

beforeAll(async()=>{
    console.log("构建制作编辑器测试页面");
    const build=await Bun.build({entrypoints:[import.meta.dir+"/fixtures/production-editor-harness.tsx"],target:"browser",plugins:[{name:"source-alias",setup(builder){
        builder.onResolve({filter:/\?url$/},args=>({path:args.path,namespace:"test-media-url"}));
        builder.onLoad({filter:/.*/,namespace:"test-media-url"},()=>({contents:"export default ''",loader:"js"}));
        builder.onResolve({filter:/^@\//},args=>({path:Bun.resolveSync("../src/"+args.path.slice(2),import.meta.dir)}));
        builder.onLoad({filter:/\.(css|svg|png|jpe?g|woff2?)$/},()=>({contents:"export default ''",loader:"js"}));
    }}],define:{"process.env.NODE_ENV":'"production"',"import.meta.env.DEV":"false","import.meta.env.PROD":"true","import.meta.env.MODE":'"production"',"import.meta.env.VITE_CANVAS_BACKEND_URL":'"/api"'}});
    if(!build.success) throw new Error(build.logs.join("\n"));
    console.log("制作编辑器测试页面已构建");
    const script=await build.outputs[0].text();
    const staticPath = import.meta.dir + "/../dist/static";
    const stylesheet = (await readdir(staticPath)).find(name => /^index-.*\.css$/.test(name));
    if (!stylesheet) throw new Error("请先执行 bun run build，浏览器验收需要真实产品样式");
    const css = await readFile(staticPath + "/" + stylesheet, "utf8");
    server=Bun.serve({port:0,async fetch(request){
        const path=new URL(request.url).pathname;
        if(path==="/harness.js") return new Response(script,{headers:{"Content-Type":"text/javascript"}});
        if(path==="/style.css") return new Response(css,{headers:{"Content-Type":"text/css"}});
        if(path==="/test/state") return Response.json(timelines);
        if(path==="/test/asset-links") return Response.json({ count:assetLinkRequests });
        if(path==="/api/projects/project/assets"){
            if(request.method==="POST"){ assetLinkRequests++; return Response.json({code:0,data:{asset:{}}}); }
            // 模拟完整列表迟于章节快照到达，生成素材已使用不同资产 ID 归档。
            await Bun.sleep(400);
            return Response.json({code:0,data:{assets:[{id:"generated-asset",title:"已归档镜头",kind:"video",mediaType:"video",storageKey:"resource:existing-video",category:"material",status:"confirmed",versionCount:1,usages:[]}]}});
        }
        if(path==="/test/conflict" && request.method==="POST") { rejectSave = true; return Response.json({ok:true}); }
        if(path.endsWith("/timeline")){
            const unit=path.split("/").at(-2)!;
            if(request.method==="PUT"){
                if(rejectSave) return Response.json({code:409,reason:"timeline_revision_conflict",msg:"服务端剪辑已更新"},{status:409});
                const body=await request.json() as {expectedRevision:number;timeline:unknown};
                timelines[unit]={revision:body.expectedRevision+1,timeline:body.timeline};
            }
            return Response.json({code:0,data:{unitId:unit,projectId:"project",...(timelines[unit]||{revision:0,timeline:null})}});
        }
        if(path.startsWith("/api/")) return Response.json({code:0,data:path.endsWith("/deliveries")?{deliveries:[]}:{assets:[]}});
        return new Response('<meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/style.css"><div id="root"></div><script type="module" src="/harness.js"></script>',{headers:{"Content-Type":"text/html"}});
    }});
    browserHost=spawn("node",[import.meta.dir+"/fixtures/production-browser-server.mjs"],{windowsHide:true,stdio:["ignore","pipe","pipe"]});
    endpoint=await new Promise<string>((resolve,reject)=>{
        browserHost.stdout!.once("data",data=>resolve(String(data).trim()));
        browserHost.once("error",reject);
        browserHost.once("exit",code=>reject(new Error(`浏览器宿主退出：${code}`)));
        browserHost.stderr!.on("data",data=>console.error(String(data)));
    });
    console.log("测试浏览器已启动");
},120000);
afterAll(()=>{browserHost?.kill();server?.stop(true);});

test("逐集字幕保存、重新打开、冲突草稿与主题切换",async()=>{
    // Playwright 在 Node 下处理协议，Bun 仅承载测试服务器，避免 Windows WebSocket 兼容问题。
    const child = Bun.spawn(["node", import.meta.dir+"/fixtures/production-browser-check.mjs", endpoint, server.url.toString()], { stdout:"inherit", stderr:"inherit" });
    expect(await child.exited).toBe(0);
},90000);
