import { expect, test } from "bun:test";
import { apiClient } from "../src/services/api/request";
import { uploadResourceFile } from "../src/services/api/resources";

test("媒体上传等待服务端探测超过普通请求时限后仍能确认成功", async () => {
    const server = Bun.serve({
        hostname: "127.0.0.1",
        port: 0,
        async fetch(request) {
            const data = await request.formData();
            const file = data.get("file") as File;
            // 实际等待超过默认四秒，验证请求不会在文件传完后被提前取消。
            await Bun.sleep(4_200);
            return Response.json({ code: 0, data: { resource: { id: "slow-upload", kind: data.get("kind"), size: file.size, status: "ready" } } });
        },
    });
    const baseURL = apiClient.defaults.baseURL;
    const adapter = apiClient.defaults.adapter;
    try {
        apiClient.defaults.baseURL = server.url.toString();
        apiClient.defaults.adapter = "http";
        const resource = await uploadResourceFile(new File(["音频测试"], "music.wav", { type: "audio/wav" }), "audio");
        expect(resource).toMatchObject({ id: "slow-upload", kind: "audio", status: "ready", size: 12 });
        expect(apiClient.defaults.timeout).toBe(4_000);
    } finally {
        apiClient.defaults.baseURL = baseURL;
        apiClient.defaults.adapter = adapter;
        await server.stop(true);
    }
}, 10_000);
