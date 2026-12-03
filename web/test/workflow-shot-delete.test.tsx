import { afterEach, expect, test } from "bun:test";
import type { ModalFuncProps } from "antd";
import { renderToStaticMarkup } from "react-dom/server";
import { confirmShotDeletion } from "@/pages/projects/detail/confirm-shot-deletion";
import { deleteProjectShot } from "@/services/api/projects";
import { apiClient, ApiError } from "@/services/api/request";

const originalAdapter = apiClient.defaults.adapter;
afterEach(() => { apiClient.defaults.adapter = originalAdapter; });

function openConfirmation(onDelete: () => Promise<unknown>, dirty = false) {
    let current: ModalFuncProps = {};
    let observed = false;
    confirmShotDeletion((props) => {
        current = props;
        return {
            update: (next) => { current = { ...current, ...(typeof next === "function" ? next(current) : next) }; },
            then: () => { observed = true; return new Promise<never>(() => {}); },
        };
    }, { title: "镜头一", dirty, onDelete });
    return {
        content: () => renderToStaticMarkup(<>{current.content}</>),
        confirm: () => current.onOk?.(),
        cancel: () => current.onCancel?.(),
        observed: () => observed,
    };
}

test("删除确认保留未保存提示，并明确制作引用的删除限制", async () => {
    let calls = 0;
    const dialog = openConfirmation(async () => { calls++; }, true);
    expect(calls).toBe(0);
    expect(dialog.observed()).toBe(true);
    expect(dialog.content()).toContain("当前未保存修改也将丢弃");
    expect(dialog.content()).toContain("已明确失败且无结果的任务不阻止删除");
    expect(dialog.content()).toContain("剪辑或交付引用");
    await dialog.confirm();
    expect(calls).toBe(1);
});

test("删除失败完整显示服务端引用来源，保持拒绝状态且不自动重试", async () => {
    let calls = 0;
    const failure = new ApiError("引用来源：可继续取回结果的生成任务（1 条）", { status: 409, reason: "production_referenced" });
    const dialog = openConfirmation(async () => { calls++; throw failure; });
    await expect(dialog.confirm()).rejects.toBe(failure);
    expect(calls).toBe(1);
    expect(dialog.content()).toContain('role="alert"');
    expect(dialog.content()).toContain(failure.message);
    expect(dialog.content()).not.toContain("当前未保存修改");
});

test("用户关闭确认框后，迟到错误不重新更新已关闭的内容", async () => {
    let reject!: (error: Error) => void;
    const dialog = openConfirmation(() => new Promise((_, fail) => { reject = fail; }));
    const pending = dialog.confirm();
    dialog.cancel();
    const failure = new Error("迟到的错误");
    reject(failure);
    await expect(pending).rejects.toBe(failure);
    expect(dialog.content()).not.toContain(failure.message);
});

test("镜头删除 API 发送正确作用域并保留业务错误", async () => {
    const requests: { method?: string; url?: string }[] = [];
    apiClient.defaults.adapter = async (config) => {
        requests.push({ method: config.method, url: config.url });
        return { data: { code: 409, data: null, msg: "存在剪辑引用", reason: "production_referenced" }, status: 409, statusText: "Conflict", headers: {}, config };
    };
    await expect(deleteProjectShot("project/a", "shot b")).rejects.toMatchObject({ message: "存在剪辑引用", reason: "production_referenced", status: 409 });
    expect(requests).toEqual([{ method: "delete", url: "/projects/project%2Fa/shots/shot%20b" }]);
});
