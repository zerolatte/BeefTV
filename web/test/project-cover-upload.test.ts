import { describe, expect, test } from "bun:test";
import { uploadProjectCover } from "@/pages/projects/detail/project-cover-upload";
import { resourceIdFromStorageKey, type RemoteResource } from "@/services/api/resources";

const uploadedResource: RemoteResource = {
    id: "cover-resource", userId: "owner", kind: "image", status: "ready", provider: "local",
    endpoint: "", bucket: "", objectKey: "cover.png", publicUrl: "", mimeType: "image/png",
    size: 24, width: 360, height: 640, createdAt: "", updatedAt: "",
};
const readImageMetadata = async () => ({ width: 360, height: 640, mimeType: "image/png" });

describe("项目封面上传", () => {
    test("使用服务端资源上传并返回可确认的封面候选", async () => {
        const file = new File(["cover"], "封面.png", { type: "image/png" });
        const asset = await uploadProjectCover(file, async (input, kind, meta) => {
            expect(input).toBe(file);
            expect(kind).toBe("image");
            expect(meta?.fileName).toBe("封面.png");
            expect(meta?.width).toBe(360);
            expect(meta?.height).toBe(640);
            return uploadedResource;
        }, readImageMetadata);
        expect(asset.kind).toBe("image");
        if (asset.kind !== "image") throw new Error("候选类型错误");
        expect(resourceIdFromStorageKey(asset.data.storageKey)).toBe("cover-resource");
        expect(asset.data.width).toBe(360);
        expect(asset.data.height).toBe(640);
        expect(asset.title).toBe("封面");
        expect(asset.coverUrl).toContain("/resources/cover-resource/file");
    });

    test("服务端失败向上抛出，不退回本地图片候选", async () => {
        const failure = new Error("上传连接中断");
        const file = new File(["cover"], "封面.png", { type: "image/png" });
        await expect(uploadProjectCover(file, async () => { throw failure; }, readImageMetadata)).rejects.toBe(failure);
    });

    test("缺少资源标识时阻止生成可确认候选", async () => {
        const file = new File(["cover"], "封面.png", { type: "image/png" });
        await expect(uploadProjectCover(file, async () => ({ ...uploadedResource, id: "" }), readImageMetadata)).rejects.toThrow("资源标识");
    });

    test("上传回执不带尺寸时保留本地读取的真实尺寸", async () => {
        const file = new File(["cover"], "封面.png", { type: "image/png" });
        const asset = await uploadProjectCover(file, async () => ({ ...uploadedResource, width: undefined, height: undefined }), readImageMetadata);
        expect(asset.kind).toBe("image");
        if (asset.kind !== "image") throw new Error("候选类型错误");
        expect(asset.data.width).toBe(360);
        expect(asset.data.height).toBe(640);
    });

    test("图片解码失败不会伪造尺寸继续上传", async () => {
        let uploaded = false;
        const failure = new Error("图片无法解码");
        const file = new File(["invalid"], "损坏图片.png", { type: "image/png" });
        await expect(uploadProjectCover(file, async () => { uploaded = true; return uploadedResource; }, async () => { throw failure; })).rejects.toBe(failure);
        expect(uploaded).toBe(false);
    });
});
