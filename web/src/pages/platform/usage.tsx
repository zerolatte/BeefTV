import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Select, Table } from "antd";
import { PaginationBar } from "@/components/layout/workspace-page";
import { EmptyState } from "@/components/ui/product/empty-state/empty-state";
import { StatusBadge } from "@/components/ui/base/badges/status-badge";
import { ListChecks, RefreshCw } from "lucide-react";
import { PlatformPanel } from "./platform-panel";
import { getCreditUsage } from "@/services/api/platform";

export function UsageAdmin() {
    const [page, setPage] = useState(1);
    const [state, setState] = useState("");
    const usage = useQuery({ queryKey: ["platform-usage", page, state], queryFn: () => getCreditUsage(page, state), refetchInterval: 10000 });
    return <>
        <PlatformPanel pagination={<PaginationBar current={page} pageSize={30} pageSizeOptions={[30]} total={usage.data?.total ?? 0} onChange={setPage} />}>
        <div className="platform-toolbar"><div className="platform-toolbar-main"><Select aria-label="用量状态" value={state} onChange={(value) => { setState(value); setPage(1); }} options={[{ value: "", label: "全部状态" }, { value: "reserved", label: "待自动结算" }, { value: "settled", label: "已结算" }]} /></div><Button icon={<RefreshCw size={16} />} onClick={() => void usage.refetch()}>刷新</Button></div>
        {usage.error && <Alert type="error" title={usage.error.message} />}
        <Table className="platform-table" rowKey="id" loading={usage.isPending} dataSource={usage.data?.items} pagination={false} scroll={{ x: 900 }} locale={{ emptyText: <EmptyState className="platform-empty" icon={ListChecks} title={usage.error ? "用量读取失败" : "暂无用量记录"} description={usage.error ? "请刷新重试" : "生成任务产生的积分用量会显示在这里"} /> }} columns={[
            { title: "用户标识", dataIndex: "userId", ellipsis: true, className: "platform-identifier" }, { title: "任务标识", dataIndex: "taskId", ellipsis: true, className: "platform-identifier" },
            { title: "预占", dataIndex: "reserved", align: "right", className: "platform-number" }, { title: "扣除", dataIndex: "charged", align: "right", className: "platform-number" }, { title: "退回", dataIndex: "refunded", align: "right", className: "platform-number" },
            { title: "状态", dataIndex: "state", render: (value: string) => <StatusBadge tone={value === "settled" ? "success" : "neutral"} label={({ reserved: "待自动结算", review: "待自动结算", settled: "已结算" })[value] || value} /> },
            { title: "结算说明", dataIndex: "settlementReason", render: (value?: string) => value || "—" },
            { title: "结算时间", dataIndex: "settledAt", className: "platform-number", render: (value?: string) => value ? new Date(value).toLocaleString("zh-CN") : "—" },
        ]} />
        </PlatformPanel>
    </>;
}
