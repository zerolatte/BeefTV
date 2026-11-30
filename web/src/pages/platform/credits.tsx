import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, App, Button, Dropdown, Form, Input, Table, Tag } from "antd";
import { MoreHorizontal, ReceiptText } from "lucide-react";
import { EmptyState } from "@/components/ui/product/empty-state/empty-state";
import { PageHeader, PaginationBar } from "@/components/layout/workspace-page";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { changePlatformPassword, getCredits, getCreditLedger, platformLogout, type CreditLedger } from "@/services/api/platform";
import "./platform.css";

const kinds = { adjust: "管理员调整", generation: "生成任务" };
export default function CreditsPage() {
    const [page, setPage] = useState(1);
    const [passwordOpen, setPasswordOpen] = useState(false);
    const [saving, setSaving] = useState(false);
    const [form] = Form.useForm();
    const { message } = App.useApp();
    const account = useQuery({ queryKey: ["platform-credits"], queryFn: ({ signal }) => getCredits({ signal }), refetchInterval: 10000 });
    const ledger = useQuery({ queryKey: ["platform-ledger", page], queryFn: ({ signal }) => getCreditLedger(page, { signal }), refetchInterval: 10000 });
    async function savePassword() {
        if (saving) return;
        try { const value = await form.validateFields(); setSaving(true); await changePlatformPassword(value.oldPassword, value.newPassword); window.location.reload(); }
        catch (error) { if (error instanceof Error) void message.error(error.message); }
        finally { setSaving(false); }
    }
    return <main className="platform-page">
        <PageHeader title="我的积分" actions={<Dropdown menu={{ items: [{ key: "password", label: "修改密码", onClick: () => setPasswordOpen(true) }, { key: "logout", label: "退出登录", onClick: () => { void platformLogout().catch((error: Error) => message.error(error.message)); } }] }}><Button aria-label="账号操作" icon={<MoreHorizontal size={16} />} /></Dropdown>} />
        <div className="platform-content">
            {(account.error || ledger.error) && <Alert type="error" showIcon title={(account.error || ledger.error)?.message} action={<Button onClick={() => { void account.refetch(); void ledger.refetch(); }}>重试</Button>} />}
            <div className="platform-balance-grid"><section className="platform-balance-card"><p>可用积分</p><strong>{account.data?.available ?? "—"}</strong></section><section className="platform-balance-card"><p>冻结积分</p><strong>{account.data?.frozen ?? "—"}</strong></section></div>
            <p className="platform-note">每次生成只显示一条记录：处理中显示预占积分，完成后更新为最终扣除和退回结果。结果无法确认时全额退回；退款后不能继续取回原任务。管理员发放或收回积分单独记录。</p>
            <h2 className="platform-section-title">积分流水</h2>
            <Table<CreditLedger> className="platform-table" rowKey="id" loading={ledger.isPending} dataSource={ledger.data?.items} pagination={false} scroll={{ x: 760 }} columns={[
                { title: "时间", dataIndex: "createdAt", render: (value: string) => new Date(value).toLocaleString() },
                { title: "类型", dataIndex: "kind", render: (value: CreditLedger["kind"]) => kinds[value] },
                { title: "状态", dataIndex: "state", render: (_, row) => <Tag color={row.state === "reserved" ? "processing" : "success"}>{row.state === "reserved" ? "待自动结算" : row.kind === "adjust" ? "已入账" : "已结算"}</Tag> },
                { title: "积分", dataIndex: "amount", align: "right", className: "platform-number", render: (value: number, row) => row.state === "reserved" ? `预占 ${row.reserved}` : value > 0 ? `+${value}` : value },
                { title: "说明", dataIndex: "reason", render: (value: string, row) => row.state === "reserved" ? "任务处理完成后自动结算" : <>{value || "—"}{row.kind === "generation" && row.refunded > 0 && <div>预占 {row.reserved}，退回 {row.refunded}</div>}</> },
            ]} locale={{ emptyText: <EmptyState className="platform-empty" icon={ReceiptText} title={ledger.error ? "流水读取失败" : "暂无积分流水"} description={ledger.error ? "请重试加载积分流水" : "积分发放、冻结与结算记录会显示在这里"} /> }} />
        </div>
        <PaginationBar current={page} pageSize={30} pageSizeOptions={[30]} total={ledger.data?.total ?? 0} onChange={setPage} />
        <AppModal flush scrollBody className="platform-dialog" open={passwordOpen} title="修改密码" onCancel={() => { if (!saving) setPasswordOpen(false); }} onOk={() => void savePassword()} confirmLoading={saving} destroyOnHidden>
            <Form form={form} layout="vertical" className="platform-form" preserve={false}>
                <Form.Item name="oldPassword" label="当前密码" rules={[{ required: true }]}><Input.Password autoComplete="current-password" /></Form.Item>
                <Form.Item name="newPassword" label="新密码" rules={[{ required: true, min: 12, max: 512 }]}><Input.Password autoComplete="new-password" /></Form.Item>
                <Form.Item name="confirm" label="确认新密码" dependencies={["newPassword"]} rules={[{ required: true }, ({ getFieldValue }) => ({ validator: (_, value) => value === getFieldValue("newPassword") ? Promise.resolve() : Promise.reject(new Error("两次密码不一致")) })]}><Input.Password autoComplete="new-password" /></Form.Item>
            </Form>
        </AppModal>
    </main>;
}
