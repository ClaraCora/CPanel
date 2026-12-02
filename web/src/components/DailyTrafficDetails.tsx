import { ChevronDown } from "lucide-react";
import { useId } from "react";
import type { DailyTrafficBreakdown, TrafficAmounts, TrafficDimension, TrafficRank } from "../types";
import { Button, Pagination, formatBytes } from "./ui";

export type TrafficDetailSelection = {
  dimension: TrafficDimension;
  page: number;
  parent: string;
  detailPage: number;
};

export function DailyTrafficDetails({ id, day, today, selection, update, data, detailsCurrent, loading, error, retry }: {
  id: string;
  day: string;
  today: boolean;
  selection: TrafficDetailSelection;
  update: (selection: TrafficDetailSelection) => void;
  data?: DailyTrafficBreakdown;
  detailsCurrent: boolean;
  loading: boolean;
  error: string;
  retry: () => void;
}) {
  const titleID = useId();
  const byUser = selection.dimension === "user";
  const childLabel = byUser ? "使用的节点" : "使用此节点的用户";
  const groupLabel = byUser ? "用户" : "节点";
  const chartDiffers = data && (
    data.chart?.upload_bytes !== data.dimension_total.upload_bytes ||
    data.chart?.download_bytes !== data.dimension_total.download_bytes
  );
  return (
    <section className="daily-traffic-details" id={id} aria-labelledby={titleID}>
      <header className="daily-traffic-details__header">
        <h3 id={titleID}><time dateTime={day}>{day}</time> 流量明细</h3>
        {today && <span>今日持续累积</span>}
      </header>
      <div className="ranking-period daily-traffic-details__switch" role="group" aria-label="流量明细分组">
        {(["user", "node"] as const).map((dimension) => (
          <button type="button" key={dimension} aria-pressed={selection.dimension === dimension} onClick={() => {
            if (selection.dimension !== dimension) update({ dimension, page: 1, parent: "", detailPage: 1 });
          }}>
            {dimension === "user" ? "按用户" : "按节点"}
          </button>
        ))}
      </div>
      {error && (
        <div className="daily-traffic-details__error">
          <span role="alert">流量明细加载失败</span>
          <Button onClick={retry}>重试</Button>
        </div>
      )}
      {!data && loading && !error && <p role="status">正在加载当日流量…</p>}
      {data && <>
        {data.imported.total_bytes > 0 && (
          <p>含 XBoard 导入汇总 {formatBytes(data.imported.total_bytes)}，导入记录仅含{groupLabel}汇总。</p>
        )}
        {!byUser && chartDiffers && (data.chart || data.total > 0) && (
          <p>图表按用户账本统计。XBoard 的用户与节点汇总存在差异，表中为节点账本用量。</p>
        )}
        {data.total === 0 && <p>{data.chart ? `这一天暂无${groupLabel}流量记录。` : "这一天暂无流量记录。"}</p>}
        {data.total > 0 && <>
          {data.items.length === 0 && <p>这一页暂无流量记录。</p>}
          {data.items.length > 0 && (
            <table className="daily-traffic-table" aria-label={`按${groupLabel}统计的当日流量`}>
              <TrafficColumns />
              <TrafficHeader name={groupLabel} />
              {data.items.map((item, index) => {
                const expanded = selection.parent === item.id;
                const rowID = `${id}-row-${index}`;
                return (
                  <tbody key={item.id}>
                    <tr>
                      <th scope="row">
                        <button
                          className="daily-traffic-table__toggle"
                          type="button"
                          aria-expanded={expanded}
                          aria-controls={expanded ? rowID : undefined}
                          aria-label={`${expanded ? "收起" : "查看"} ${item.name} ${childLabel}`}
                          onClick={() => update({ ...selection, parent: expanded ? "" : item.id, detailPage: 1 })}
                        >
                          <ChevronDown size={16} aria-hidden="true" />
                          <span>{item.name}</span>
                        </button>
                      </th>
                      <AmountCells amounts={item} />
                    </tr>
                    {expanded && (
                      <tr className="daily-traffic-table__expanded">
                        <td colSpan={4} id={rowID}>
                          {!detailsCurrent && loading && !error && <p role="status">正在加载{byUser ? "节点" : "用户"}用量…</p>}
                          {detailsCurrent && data.details && <>
                            {data.details.items.length > 0 && (
                              <table className="daily-traffic-table" aria-label={`${item.name} ${childLabel}`}>
                                <TrafficColumns />
                                <TrafficHeader name={byUser ? "节点" : "用户"} />
                                <tbody>
                                  {data.details.items.map((detail: TrafficRank) => (
                                    <tr key={detail.id}><th scope="row">{detail.name}</th><AmountCells amounts={detail} /></tr>
                                  ))}
                                </tbody>
                              </table>
                            )}
                            {data.details.total === 0 && item.imported.total_bytes === 0 && <p>暂无逐{byUser ? "节点" : "用户"}记录。</p>}
                            {data.details.total > 0 && data.details.items.length === 0 && <p>这一页暂无流量记录。</p>}
                            {item.imported.total_bytes > 0 && (
                              <p>另含 XBoard 导入汇总，上传 {formatBytes(item.imported.upload_bytes)}，下载 {formatBytes(item.imported.download_bytes)}，合计 {formatBytes(item.imported.total_bytes)}。</p>
                            )}
                            <Pagination page={data.details.page} pageSize={data.details.page_size} total={data.details.total} hasMore={data.details.has_more} onPageChange={(detailPage) => update({ ...selection, detailPage })} />
                          </>}
                        </td>
                      </tr>
                    )}
                  </tbody>
                );
              })}
              <tfoot><tr><th scope="row">当日合计</th><AmountCells amounts={data.dimension_total} /></tr></tfoot>
            </table>
          )}
          <Pagination page={data.page} pageSize={data.page_size} total={data.total} hasMore={data.has_more} onPageChange={(page) => update({ ...selection, page, parent: "", detailPage: 1 })} />
        </>}
      </>}
    </section>
  );
}

function TrafficColumns() {
  return <colgroup><col className="daily-traffic-table__name" /><col span={3} /></colgroup>;
}

function TrafficHeader({ name }: { name: string }) {
  return <thead><tr><th scope="col">{name}</th><th scope="col">上传</th><th scope="col">下载</th><th scope="col">合计</th></tr></thead>;
}

function AmountCells({ amounts }: { amounts: TrafficAmounts }) {
  return <>
    {[amounts.upload_bytes, amounts.download_bytes, amounts.total_bytes].map((bytes, index) => (
      <td key={index} title={`${bytes.toLocaleString("zh-CN")} B`}>{formatBytes(bytes)}</td>
    ))}
  </>;
}
