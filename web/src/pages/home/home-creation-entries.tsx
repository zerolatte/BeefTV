import { ArrowRight, BookOpenText, Clapperboard, Image, Layers3, LayoutGrid, Plus, Users, Video, Workflow } from "lucide-react";
import { Link } from "react-router";
import { SHORT_DRAMA_WORKFLOW_LABEL } from "@/constant/project-navigation";

const steps = [
    { title: "故事", detail: "梳理剧情章节", icon: BookOpenText },
    { title: "角色与场景", detail: "建立视觉资产", icon: Users },
    { title: "分镜", detail: "规划镜头语言", icon: LayoutGrid },
    { title: "成片", detail: "制作与交付", icon: Clapperboard },
];

export function HomeCreationEntries() {
    return (
        <section className="beeftv-home-entries" aria-label="开始创作">
            <article className="beeftv-home-hero">
                <div className="beeftv-entry-heading">
                    <span className="beeftv-entry-icon">
                        <Workflow aria-hidden="true" />
                    </span>
                    <h2>{SHORT_DRAMA_WORKFLOW_LABEL}</h2>
                </div>
                <p>从一个故事到一部短剧，让每一步创作有序衔接。</p>
                <ol className="beeftv-workflow-steps" aria-label="短剧制作流程">
                    {steps.map(({ title, detail, icon: Icon }) => (
                        <li key={title}>
                            <Icon aria-hidden="true" />
                            <span>
                                <strong>{title}</strong>
                                <small>{detail}</small>
                            </span>
                        </li>
                    ))}
                </ol>
                <div className="beeftv-entry-actions">
                    <Link className="beeftv-home-action is-primary" to="/projects?create=1">
                        <Plus aria-hidden="true" />
                        创建短剧项目
                    </Link>
                    <Link className="beeftv-home-text-link" to="/projects">
                        进入工作流
                        <ArrowRight aria-hidden="true" />
                    </Link>
                </div>
            </article>
            <article className="beeftv-home-canvas-entry">
                <div className="beeftv-entry-heading">
                    <span className="beeftv-entry-icon">
                        <Layers3 aria-hidden="true" />
                    </span>
                    <h2>自由画布</h2>
                </div>
                <p>连接灵感与素材，自由探索画面、声音和镜头。</p>
                <div className="beeftv-canvas-diagram" aria-hidden="true">
                    <span>
                        <Image />
                    </span>
                    <i />
                    <span>
                        <Video />
                    </span>
                    <i />
                    <span>
                        <Clapperboard />
                    </span>
                </div>
                <div className="beeftv-entry-actions">
                    <Link className="beeftv-home-action" to="/canvas?mode=new" aria-label="新建画布创作">
                        <Plus aria-hidden="true" />
                        新建画布
                    </Link>
                </div>
            </article>
        </section>
    );
}
