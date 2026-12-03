import { resourceFileUrl, resourceStorageKey, uploadResourceFile } from "@/services/api/resources";
import type { NewAsset } from "@/stores/use-asset-store";

export async function uploadProjectCover(
    file: File,
    upload: typeof uploadResourceFile = uploadResourceFile,
    readMeta: (file: Blob) => Promise<{ width: number; height: number }> = readCoverDimensions,
): Promise<NewAsset> {
    if (!file.type.startsWith("image/")) throw new Error("请选择图片文件");
    const metadata = await readMeta(file);
    // 项目主图必须引用服务端资源，不能使用只保存在浏览器中的图片身份。
    const resource = await upload(file, "image", { fileName: file.name, width: metadata.width, height: metadata.height });
    if (!resource.id?.trim()) throw new Error("图片上传未返回有效的资源标识，请重试");
    const url = resource.publicUrl || resourceFileUrl(resource.id);
    return {
        kind: "image",
        title: file.name.replace(/\.[^.]+$/, "") || "项目主图",
        coverUrl: url,
        tags: ["项目主图"],
        status: "confirmed",
        source: "项目设置",
        data: {
            dataUrl: url,
            storageKey: resourceStorageKey(resource.id),
            width: resource.width || metadata.width,
            height: resource.height || metadata.height,
            bytes: resource.size,
            mimeType: resource.mimeType || file.type,
        },
    };
}

async function readCoverDimensions(file: Blob) {
    const image = await createImageBitmap(file);
    try {
        return { width: image.width, height: image.height };
    } finally {
        image.close();
    }
}
