import type { ReactNode } from "react";
import { ArrowRight, Clapperboard, Plus, RefreshCw } from "lucide-react";
import { Link } from "react-router";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { ProjectPreview } from "@/components/canvas/canvas-project-card";
import { projectSummaryCompletion, projectSummaryStage } from "@/lib/project-workbench";
import type { ProjectSummary } from "@/services/api/projects";
import { resourceFileUrl } from "@/services/api/resources";
import type { CanvasLibrarySummary } from "@/services/api/workspace-data";

export type HomeCollection<T> = { items: T[]; loading: boolean; error: boolean; onRetry: () => void };
const dateFormatter = new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" });

function UpdatedAt({ value }: { value: string }) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return <span>更新时间未知</span>;
    return <time dateTime={value}>{dateFormatter.format(date).replaceAll("/", "-")} 更新</time>;
}

export function HomeRecentSection<T>({
    title,
    id,
    to,
    note,
    collection,
    emptyTitle,
    emptyDetail,
    createTo,
    createLabel,
    renderItem,
}: {
    title: string;
    id: string;
    to: string;
    note?: string;
    collection: HomeCollection<T>;
    emptyTitle: string;
    emptyDetail: string;
    createTo: string;
    createLabel: string;
    renderItem: (item: T) => ReactNode;
}) {
    const { items, loading, error, onRetry } = collection;
    return (
        <section className="beeftv-home-section" aria-labelledby={id}>
            <header className="beeftv-section-heading">
                <div>
                    <h2 id={id}>{title}</h2>
                    {note && <span>{note}</span>}
                </div>
                <Link to={to} aria-label={"查看全部" + title.replace("最近", "")}>
                    查看全部
                    <ArrowRight aria-hidden="true" />
                </Link>
            </header>
            {error ? (
                <div className="beeftv-home-state" role="alert">
                    <p>{title}读取失败，请重试。</p>
                    <button type="button" className="beeftv-home-action" onClick={onRetry}>
                        <RefreshCw aria-hidden="true" />
                        重新加载
                    </button>
                </div>
            ) : loading ? (
                <div className="beeftv-recent-grid" role="status" aria-label={"正在加载" + title} aria-busy="true">
                    {Array.from({ length: 4 }, (_, index) => (
                        <div className="beeftv-recent-card is-loading" key={index} aria-hidden="true">
                            <div className="beeftv-recent-preview" />
                            <div className="beeftv-recent-body">
                                <span />
                                <span />
                            </div>
                        </div>
                    ))}
                </div>
            ) : items.length ? (
                <div className="beeftv-recent-grid">{items.map(renderItem)}</div>
            ) : (
                <div className="beeftv-home-state">
                    <span className="beeftv-entry-icon">
                        <Plus aria-hidden="true" />
                    </span>
                    <div>
                        <h3>{emptyTitle}</h3>
                        <p>{emptyDetail}</p>
                    </div>
                    <Link className="beeftv-home-action" to={createTo}>
                        {createLabel}
                        <ArrowRight aria-hidden="true" />
                    </Link>
                </div>
            )}
        </section>
    );
}

function DramaPlaceholder({ failed = false }: { failed?: boolean }) {
    return (
        <span className="beeftv-cover-placeholder">
            <Clapperboard aria-hidden="true" />
            <span>{failed ? "封面暂不可用" : "故事待映"}</span>
        </span>
    );
}

export function HomeDramaCard({ row }: { row: ProjectSummary }) {
    const { project } = row;
    const stage = projectSummaryStage(row);
    const completion = projectSummaryCompletion(row);
    return (
        <Link to={"/projects/" + encodeURIComponent(project.id) + "/overview"} className="beeftv-recent-card">
            <div className="beeftv-recent-preview">
                {project.coverResourceId ? <CachedResourceImage src={resourceFileUrl(project.coverResourceId)} previewSize={512} alt="" loadingFallback={<DramaPlaceholder />} fallback={<DramaPlaceholder failed />} /> : <DramaPlaceholder />}
                {project.aspectRatio && <span className="beeftv-cover-tag">{project.aspectRatio}</span>}
            </div>
            <div className="beeftv-recent-body">
                <div className="beeftv-recent-title">
                    <strong title={project.name || "未命名项目"}>{project.name || "未命名项目"}</strong>
                    <ArrowRight aria-hidden="true" />
                </div>
                <div className="beeftv-recent-meta">
                    <span title={stage.detail}>{stage.label}</span>
                    <UpdatedAt value={project.updatedAt} />
                </div>
                <div className="beeftv-recent-progress">
                    <span>
                        章节完成 {row.completedUnitCount}/{row.unitCount}
                    </span>
                    <span>{completion}%</span>
                </div>
                <progress max={100} value={completion} aria-label={(project.name || "未命名项目") + "章节完成进度"} />
            </div>
        </Link>
    );
}

export function HomeCanvasCard({ canvas }: { canvas: CanvasLibrarySummary }) {
    return (
        <Link to={"/canvas/" + encodeURIComponent(canvas.id)} className="beeftv-recent-card">
            <div className="beeftv-recent-preview">
                <ProjectPreview project={{ id: canvas.id, nodes: canvas.previewNodes }} emptyVariant="libtv" />
            </div>
            <div className="beeftv-recent-body">
                <div className="beeftv-recent-title">
                    <strong title={canvas.title || "未命名画布"}>{canvas.title || "未命名画布"}</strong>
                    <ArrowRight aria-hidden="true" />
                </div>
                <div className="beeftv-recent-meta">
                    <span>{canvas.nodeCount} 个节点</span>
                    <UpdatedAt value={canvas.updatedAt} />
                </div>
            </div>
        </Link>
    );
}
