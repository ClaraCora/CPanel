import { useState } from "react";
import { useResource } from "../hooks";
import { Link } from "wouter";
import { editorHref } from "../navigation";
import { fleetStatusLabels } from "./FleetUpgrade";
import type { Machine, MachineUpgradeRecord } from "../types";
import { Button, formatBytes, formatPreciseDate } from "./ui";

type Statement = {
  timezone: string;
  strategy: string;
  from: string;
  until: string;
  period_start: string;
  used: number;
  month_total: number;
  local_upload: number;
  local_download: number;
  imported_upload: number;
  imported_download: number;
  last_pull: string | null;
  last_http: number | null;
  last_connection: string | null;
  last_node: string;
  days: { day: string; upload: number; download: number; imported_upload: number; imported_download: number }[];
  cycles: { at: string; before: number; after: number; source: string }[];
  has_more: boolean;
};

export function AccountOperations({ id }: { id: string }) {
  const [open, setOpen] = useState(false);
  return <section className="table-surface operations-detail"><details open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary>账号流量对账与访问记录</summary>
    {open && <AccountStatement id={id} />}
  </details></section>;
}

function AccountStatement({ id }: { id: string }) {
  const [page, setPage] = useState(1);
  const { data, loading, error, reload } = useResource<Statement | null>(`/users/${id}/statement?page=${page}`, null);
  if (loading) return <p role="status">正在读取对账明细…</p>;
  if (error || !data) return <p role="alert">对账明细读取失败。<Button onClick={() => void reload()}>重试</Button></p>;
  const source: Record<string, string> = { telemetry: "Agent 入账", reconciliation: "流量对账", account_update: "账号或套餐变更" };
  return <>
    <dl>
      <dt>配额用量</dt><dd>{formatBytes(data.used)} · {data.strategy === "calendar_month" ? "按自然月重置" : "持续累计"}</dd>
      <dt>本月明细合计</dt><dd>{formatBytes(data.month_total)} · 自 {data.period_start} 起（{data.timezone}）</dd>
      <dt>最近订阅拉取</dt><dd>{data.last_pull ? `${formatPreciseDate(data.last_pull)} · HTTP ${data.last_http}` : "暂无拉取记录"}</dd>
      <dt>最近节点连接</dt><dd>{data.last_connection ? `${formatPreciseDate(data.last_connection)} · ${data.last_node || "节点名称未记录"}` : "暂无节点连接记录"}</dd>
    </dl>
    <h3>每日流量</h3>
    <p>{data.from} 至 {data.until} · 节点上报 {formatBytes(data.local_upload + data.local_download)} · 历史导入 {formatBytes(data.imported_upload + data.imported_download)}。{data.strategy !== "calendar_month" && "持续累计可能包含保留期前的流量。"}</p>
    {data.days.length > 0 ? <div className="table-scroll"><table aria-label="账号每日流量"><thead><tr>{["日期", "上报上传", "上报下载", "导入上传", "导入下载"].map((label) => <th key={label} scope="col">{label}</th>)}</tr></thead>
      <tbody>{data.days.map((day) => <tr key={day.day}><th scope="row">{day.day}</th><td>{formatBytes(day.upload)}</td><td>{formatBytes(day.download)}</td><td>{formatBytes(day.imported_upload)}</td><td>{formatBytes(day.imported_download)}</td></tr>)}</tbody>
    </table></div> : <p>此页没有流量明细。</p>}
    {(page > 1 || data.has_more) && <div className="toolbar"><Button disabled={page === 1} onClick={() => setPage(page - 1)}>上一页</Button><span>第 {page} 页</span><Button disabled={!data.has_more} onClick={() => setPage(page + 1)}>下一页</Button></div>}
    <h3>最近配额周期变更</h3>
    {data.cycles.length ? <ul>{data.cycles.map((cycle, index) => <li key={cycle.at + index}>{formatPreciseDate(cycle.at)} · {source[cycle.source] || "账号变更"} · {formatBytes(cycle.before)} → {formatBytes(cycle.after)}</li>)}</ul> : <p>暂无已记录的周期变更。</p>}
  </>;
}

export function MachineOperations({ machine }: { machine: Machine }) {
  const [open, setOpen] = useState(false);
  const events = [
    ["请求升级", machine.agent_upgrade_requested_at],
    ["下发升级", machine.agent_upgrade_dispatched_at],
    ["Agent 确认", machine.agent_upgrade_acknowledged_at],
    ["升级成功", machine.agent_upgrade_completed_at],
    [machine.agent_upgrade_status === "timed_out" ? "升级超时" : "升级失败", machine.agent_upgrade_failed_at],
  ].filter((event) => event[1]);
  return <section className="table-surface operations-detail"><details open={open} onToggle={(event) => setOpen(event.currentTarget.open)}><summary>Agent 心跳与最近升级</summary>
    <dl><dt>当前版本</dt><dd>{machine.agent_version || "暂无上报"}</dd><dt>最后心跳</dt><dd>{formatPreciseDate(machine.last_heartbeat_at)}</dd>
      {machine.agent_upgrade_target_version && <><dt>目标版本</dt><dd>{machine.agent_upgrade_target_version}</dd></>}
    </dl>
    {events.length ? <ol>{events.map(([name, at]) => <li key={name}>{name} · {formatPreciseDate(at)}</li>)}</ol> : <p>暂无单机升级记录。</p>}
    {open && <MachineBatchHistory id={machine.id} />}
    {machine.agent_upgrade_error && <p className="text-danger">{machine.agent_upgrade_error}</p>}
  </details></section>;
}

type Maintenance = { last_success: string | null; last_failure: string | null; last_error: string; changed: number; skipped?: number; oldest_pending?: string | null };

export function ReconciliationStatus() {
  const { data, loading, error, reload } = useResource<Maintenance | null>("/history/reconciliation", null, 60_000);
  return <section className="operations-detail" aria-label="自动流量对账"><h3>自动流量对账</h3>
    {loading ? <p role="status">正在读取任务状态…</p> : error || !data ? <p role="alert">任务状态读取失败。<Button onClick={() => void reload()}>重试</Button></p> :
      <dl><dt>本次启动后最近成功</dt><dd>{data.last_success ? formatPreciseDate(data.last_success) : "尚无成功记录"}</dd>
        {data.last_success && <><dt>本轮调整账号</dt><dd>{data.changed}</dd></>}
        {data.last_success && data.skipped !== undefined && <><dt>待补算账号</dt><dd>{data.skipped}</dd></>}
        {data.oldest_pending && <><dt>最早等待补算</dt><dd>{formatPreciseDate(data.oldest_pending)}</dd></>}
        {data.last_failure && <><dt>最近失败</dt><dd>{formatPreciseDate(data.last_failure)} · {data.last_error}</dd></>}
      </dl>}
  </section>;
}

function MachineBatchHistory({ id }: { id: string }) {
  const { data, loading, error, reload } = useResource<MachineUpgradeRecord[]>(`/machines/${id}/upgrade-history`, []);
  if (loading) return <p>正在读取批次记录…</p>;
  if (error) return <p role="alert">升级批次加载失败。<Button onClick={() => void reload()}>重试</Button></p>;
  return <>
    <h3>最近升级批次</h3>
    {data?.length ? <ul>{data.map((item, index) => <li key={index}>
      {formatPreciseDate(item.updated)} · {item.agent_version ? `${item.agent_version} → ` : ""}{item.target} ·
      {" "}{item.previous && "重试前"}{fleetStatusLabels[item.status] || item.status} {item.error}
    </li>)}</ul> : <p>暂无升级批次记录。</p>}
  </>;
}

type ImpactItem = { kind: string; id: string; name: string; total: number };

export function EntitlementImpact({ endpoint, id }: { endpoint: string; id: string }) {
  const { data, loading, error, reload } = useResource<ImpactItem[]>(`${endpoint}/${id}/impact`, []);
  if (loading) return <p role="status">正在读取关联范围…</p>;
  if (error) return <p role="alert">关联范围读取失败。<Button onClick={() => void reload()}>重试</Button></p>;
  const kinds: Record<string,string> = { users: "关联账号", nodes: "已发布节点", plans: "关联套餐", "access-groups": "默认权限组" };
  if (!data?.length) return <p>没有关联记录。</p>;
  return <div className="impact-list">{Object.entries(kinds).map(([kind,label]) => {
    const items = data.filter((item) => item.kind === kind);
    if (!items.length) return null;
    return <p key={kind}><strong>{label}（{items[0].total}）</strong> {items.map((item) => <Link key={item.id} to={editorHref("/"+kind,item.id)}>{item.name} </Link>)}{items[0].total > items.length && "仅列前 10 项"}</p>;
  })}</div>;
}
