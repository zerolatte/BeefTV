import { AudioLines, Bot, Box, FolderOpen, Image, Video } from "lucide-react";

export const beefTVCapabilityItems = [
    { id: "image", label: "图片生成", detail: "探索角色与场景画面", to: "/canvas?mode=new&add=image", icon: Image },
    { id: "video", label: "视频生成", detail: "让分镜画面动起来", to: "/canvas?mode=new&add=video", icon: Video },
    // 音频入口创建配置完整的音频节点，沿用画布的生成流程。
    { id: "audio", label: "音频生成", detail: "制作配音与声音素材", to: "/canvas?mode=new&add=audio", icon: AudioLines },
    { id: "director", label: "3D 导演台", detail: "设计机位与镜头构图", to: "/canvas?mode=new&start=director", icon: Box },
    { id: "agent", label: "Beef Agent", detail: "与助手一起推进创作", to: "/canvas?mode=new&start=agent", icon: Bot },
    { id: "assets", label: "资产库", detail: "管理与复用创作素材", to: "/assets", icon: FolderOpen },
] as const;
