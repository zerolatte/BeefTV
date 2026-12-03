import type { ModalFuncWithPromise } from "antd/es/modal/useModal";
import { Callout } from "@/components/ui/product/callout/callout";

type Confirm = (...args: Parameters<ModalFuncWithPromise>) => Pick<ReturnType<ModalFuncWithPromise>, "update" | "then">;

function ShotDeleteContent({ dirty, error }: { dirty: boolean; error?: string }) {
    return <div className="flex flex-col gap-3">
        <p>删除后，该镜头的脚本版本和资产引用将无法恢复。{dirty ? "当前未保存修改也将丢弃。" : ""}</p>
        <p>已有产物、定稿、剪辑或交付引用，或者生成任务仍在执行、可继续取回结果时，无法删除。已明确失败且无结果的任务不阻止删除。</p>
        {error ? <Callout tone="error" title="删除未完成" role="alert" className="whitespace-pre-wrap [overflow-wrap:anywhere]">{error}</Callout> : null}
    </div>;
}

export function confirmShotDeletion(confirm: Confirm, { title, dirty, onDelete }: { title: string; dirty: boolean; onDelete: () => Promise<unknown> }) {
    let open = true;
    const dialog = confirm({
        title: `删除镜头“${title}”？`,
        content: <ShotDeleteContent dirty={dirty} />,
        okText: "删除镜头",
        okButtonProps: { danger: true },
        cancelText: "取消",
        centered: true,
        onCancel: () => { open = false; },
        onOk: async () => {
            dialog.update({ content: <ShotDeleteContent dirty={dirty} /> });
            try {
                await onDelete();
            } catch (error) {
                if (open) dialog.update({ content: <ShotDeleteContent dirty={dirty} error={error instanceof Error ? error.message : "镜头删除失败，请重试"} /> });
                // 保持确认框打开，由服务端决定能否删除，页面不重新推断引用状态。
                throw error;
            }
        },
    });
    // 使用 Hook 弹窗的公开 Promise 合同，避免已展示的业务失败再次成为未处理拒绝。
    void dialog.then(() => { open = false; }, () => { open = false; });
}
