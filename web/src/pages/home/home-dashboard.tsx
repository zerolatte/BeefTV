import { ArrowRight } from "lucide-react";
import { Link } from "react-router";
import { isEmbeddedRuntime } from "@/lib/embedded-runtime";
import { isPlatformWorkspaceMode } from "@/services/workspace-mode";
import type { CanvasLibrarySummary } from "@/services/api/workspace-data";
import type { ProjectSummary } from "@/services/api/projects";
import { instituteBrand } from "@/components/brand/institute-brand";
import { PageHeader } from "@/components/layout/workspace-page";
import { beefTVCapabilityItems } from "./home-data";
import { HomeCreationEntries } from "./home-creation-entries";
import { HomeCanvasCard, HomeDramaCard, HomeRecentSection, type HomeCollection } from "./home-recent-section";

export function HomeDashboard({ dramas, canvases, localCanvases }: { dramas: HomeCollection<ProjectSummary>; canvases: HomeCollection<CanvasLibrarySummary>; localCanvases: boolean }) {
    const institute = isPlatformWorkspaceMode();
    return (
        <main className="beeftv-home" aria-label={institute ? instituteBrand.name + "首页" : "BeefTV 首页"}>
            <div className="beeftv-home-content">
                <PageHeader title={institute ? instituteBrand.name + " · " + instituteBrand.workbench : "创作工作台"} />
                <HomeCreationEntries />
                <section className="beeftv-home-section" aria-labelledby="home-tools-title">
                    <header className="beeftv-section-heading">
                        <h2 id="home-tools-title">常用工具</h2>
                        <span>从一个画面、一段声音开始</span>
                    </header>
                    <nav className="beeftv-capabilities" aria-label="创作能力">
                        {beefTVCapabilityItems
                            .filter((item) => item.id !== "agent" || (!isEmbeddedRuntime() && !institute))
                            .map(({ id, label, detail, to, icon: Icon }) => (
                                <Link key={id} to={to} className="beeftv-capability" title={detail}>
                                    <span className="beeftv-capability-icon">
                                        <Icon aria-hidden="true" />
                                    </span>
                                    <span className="beeftv-capability-copy">
                                        <strong>{label}</strong>
                                        <small>{detail}</small>
                                    </span>
                                    <ArrowRight className="beeftv-capability-arrow" aria-hidden="true" />
                                </Link>
                            ))}
                    </nav>
                </section>
                <HomeRecentSection
                    title="最近短剧项目"
                    id="home-dramas"
                    to="/projects"
                    collection={dramas}
                    emptyTitle="开始你的第一部短剧"
                    emptyDetail="从故事出发，逐步完成角色、分镜与镜头制作。"
                    createTo="/projects?create=1"
                    createLabel="创建短剧项目"
                    renderItem={(row) => <HomeDramaCard key={row.project.id} row={row} />}
                />
                <HomeRecentSection
                    title="最近画布"
                    id="home-canvases"
                    to="/canvas"
                    collection={canvases}
                    note={localCanvases ? "来自本地工作区" : undefined}
                    emptyTitle="给灵感一张自由画布"
                    emptyDetail="自由连接图片、视频与音频，探索你的创作方式。"
                    createTo="/canvas?mode=new"
                    createLabel="新建画布"
                    renderItem={(canvas) => <HomeCanvasCard key={canvas.id} canvas={canvas} />}
                />
            </div>
        </main>
    );
}
