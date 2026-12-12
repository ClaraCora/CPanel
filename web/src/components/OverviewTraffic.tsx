import { ArrowDown, ArrowUp, Boxes, ChevronDown, Server, UsersRound } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { useId, useRef, useState } from "react";
import { useResource } from "../hooks";
import type { DailyTraffic, DailyTrafficBreakdown, Overview } from "../types";
import { DailyTrafficDetails, type TrafficDetailSelection } from "./DailyTrafficDetails";
import { Button, formatBytes, formatExactBytes } from "./ui";

type OverviewMetric = {
  label: string;
  icon: LucideIcon;
  total: number;
  initiallyOpen?: boolean;
  details: { label: string; value: number; tone?: "online" | "offline" }[];
};

export function OverviewTraffic({ data }: { data: Overview }) {
  const metrics: OverviewMetric[] = [
    {
      label: "服务器",
      icon: Server,
      total: data.machines_total,
      initiallyOpen: true,
      details: [
        { label: "在线", value: data.machines_online, tone: "online" },
        { label: "离线", value: data.machines_offline, tone: data.machines_offline > 0 ? "offline" : undefined },
      ],
    },
    {
      label: "节点",
      icon: Boxes,
      total: data.nodes_total,
      details: [{ label: "已发布", value: data.nodes_published }, { label: "已停用", value: data.nodes_disabled }],
    },
    {
      label: "订阅账号",
      icon: UsersRound,
      total: data.admins_active + data.users_active + data.friends_active,
      details: [
        { label: "管理员", value: data.admins_active },
        { label: "用户", value: data.users_active },
        { label: "朋友", value: data.friends_active },
      ],
    },
  ];

  return (
    <section className="overview-report" aria-label="流量与运行指标">
      <TrafficReport data={data} />
      <div className="overview-index">
        <h2>运行指标</h2>
        <div className="overview-index__rows">
          {metrics.map(({ label, icon: Icon, total, initiallyOpen, details }) => (
            <details key={label} open={initiallyOpen}>
              <summary>
                <Icon size={18} className="overview-index__icon" aria-hidden="true" />
                <span>{label}</span>
                <strong>{total}</strong>
                <ChevronDown size={16} className="overview-index__chevron" aria-hidden="true" />
              </summary>
              <dl className="overview-index__breakdown">
                {details.map(({ label, value, tone }) => (
                  <div key={label} data-tone={tone}>
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                  </div>
                ))}
              </dl>
            </details>
          ))}
        </div>
      </div>
    </section>
  );
}

const firstTrafficDate = "0001-01-01";

function trafficDates(endDay: string | undefined) {
  if (!endDay) return [];
  const end = Date.parse(`${endDay}T00:00:00Z`);
  if (!Number.isFinite(end)) return [];
  return Array.from({ length: 7 }, (_, index) =>
    new Date(end - (6 - index) * 86_400_000).toISOString().slice(0, 10)
  ).filter((day) => day >= firstTrafficDate);
}

function TrafficReport({ data }: { data: Overview }) {
  const trafficDay = data.traffic_day?.slice(0, 10);
  const detailsID = useId();
  const dateErrorID = useId();
  const dateInput = useRef<HTMLInputElement>(null);
  const [selectedDay, setSelectedDay] = useState("");
  const [windowEnd, setWindowEnd] = useState("");
  const [draftDate, setDraftDate] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const [selection, setSelection] = useState<TrafficDetailSelection>({ dimension: "user", page: 1, parent: "", detailPage: 1 });

  const recentDates = trafficDates(trafficDay);
  const shownDate = selectedDay || recentDates.at(-1);
  // Keep a selected date available if the current seven-day window advances.
  const historicalEnd = windowEnd || (selectedDay && !recentDates.includes(selectedDay) ? selectedDay : "");
  const dates = historicalEnd ? trafficDates(historicalEnd) : recentDates;
  const weekPath = historicalEnd ? `/overview/traffic/week?end_day=${historicalEnd}` : null;
  const week = useResource<DailyTraffic[]>(weekPath, []);
  const weekReady = !weekPath || week.lastSuccessPath === weekPath;
  const weekError = weekPath && !week.loading ? week.error : "";
  const today = shownDate !== undefined && shownDate === trafficDay;
  const { dimension, page, parent, detailPage } = selection;
  const baseQuery = shownDate ? `/overview/traffic?day=${shownDate}&dimension=${dimension}&page=${page}&page_size=15` : null;
  const path = open && baseQuery ? `${baseQuery}${parent ? `&parent=${encodeURIComponent(parent)}&detail_page=${detailPage}` : ""}` : null;
  const details = useResource<DailyTrafficBreakdown | null>(path, null, today ? 60_000 : 0);
  const sameRequest = path !== null && details.lastSuccessPath === path;
  const samePage = baseQuery !== null && (
    details.lastSuccessPath === baseQuery || details.lastSuccessPath?.startsWith(`${baseQuery}&`)
  );
  const snapshot = details.data && details.data.day === shownDate ? details.data : undefined;
  const weekSamples = weekPath ? (weekReady ? week.data : []) : data.traffic_week;
  const samples = new Map(weekSamples?.map((row) => [row.day.slice(0, 10), row]));
  // Show the selected bar and its breakdown using the same ledger snapshot.
  if (open && snapshot) {
    if (snapshot.chart) samples.set(snapshot.day, { day: snapshot.day, ...snapshot.chart });
    else samples.delete(snapshot.day);
  }
  const days = dates.map((day) => {
    const sample = samples.get(day);
    return { day, sample, total: sample ? sample.upload_bytes + sample.download_bytes : 0 };
  });
  const sample = shownDate ? samples.get(shownDate) : undefined;
  const showOverviewToday = today && !(open && snapshot);
  const upload = showOverviewToday ? data.traffic_today_upload_bytes : sample?.upload_bytes;
  const download = showOverviewToday ? data.traffic_today_download_bytes : sample?.download_bytes;
  const total = showOverviewToday ? data.traffic_today_bytes : sample && sample.upload_bytes + sample.download_bytes;
  const unavailableTotal = weekReady || (open && snapshot)
    ? "无采样"
    : weekError ? "暂不可用" : "加载中…";
  const peak = Math.max(0, ...days.map((day) => day.total));

  function resetDetails() {
    setSelection((previous) => ({ ...previous, page: 1, parent: "", detailPage: 1 }));
  }

  function selectDate(day: string) {
    if (day !== shownDate) resetDetails();
    setDraftDate(null);
    setSelectedDay(day);
    setOpen(true);
  }

  return (
    <div className="traffic-report">
      <div className="traffic-report__canvas">
        <header className="traffic-report__header">
          <h2>每日流量</h2>
          <div className="traffic-report__actions">
            {shownDate && <>
              <label className="traffic-report__date">
                <span>流量日期</span>
                <input
                  ref={dateInput}
                  type="date"
                  value={draftDate ?? shownDate}
                  min={firstTrafficDate}
                  max={trafficDay}
                  aria-invalid={draftDate ? true : undefined}
                  aria-describedby={draftDate ? dateErrorID : undefined}
                  onChange={(event) => {
                    const { value, validity } = event.currentTarget;
                    if (!value || !validity.valid) {
                      setDraftDate(value);
                      return;
                    }
                    setWindowEnd(recentDates.includes(value) ? "" : value);
                    selectDate(value);
                  }}
                  onBlur={() => {
                    if (draftDate === "") setDraftDate(null);
                  }}
                />
              </label>
              <Button aria-expanded={open} aria-controls={open ? detailsID : undefined} onClick={() => {
                if (open) setOpen(false);
                else selectDate(shownDate);
              }}>
                {open ? "收起明细" : "查看明细"}
              </Button>
              {(historicalEnd || !today) && (
                <Button variant="ghost" onClick={() => {
                  setWindowEnd("");
                  setSelectedDay("");
                  setDraftDate(null);
                  resetDetails();
                  setOpen(false);
                  dateInput.current?.focus();
                }}>
                  返回近七天
                </Button>
              )}
            </>}
          </div>
        </header>
        {draftDate && <p id={dateErrorID} className="traffic-report__date-error" role="alert">请选择 {trafficDay} 或更早的有效日期。</p>}
        <div className="traffic-report__body">
          <dl className="traffic-report__summary" aria-live="polite">
            <div className="traffic-report__total">
              <dt>合计流量</dt>
              <dd title={formatExactBytes(total)}>{total === undefined ? unavailableTotal : formatBytes(total)}</dd>
            </div>
            <div className="traffic-report__transfer">
              <div className="traffic-report__upload">
                <dt><ArrowUp size={14} aria-hidden="true" />{today ? "今日上传" : "上传"}</dt>
                <dd title={formatExactBytes(upload)}>{upload === undefined ? "—" : formatBytes(upload)}</dd>
              </div>
              <div className="traffic-report__download">
                <dt><ArrowDown size={14} aria-hidden="true" />{today ? "今日下载" : "下载"}</dt>
                <dd title={formatExactBytes(download)}>{download === undefined ? "—" : formatBytes(download)}</dd>
              </div>
            </div>
          </dl>
          {!weekReady ? (
            <div className="traffic-chart__pending">
              {weekError ? <>
                <p role="alert">历史图表加载失败。{weekError}</p>
                <Button onClick={() => void week.reload()}>重试图表</Button>
              </> : <p role="status">正在加载历史图表…</p>}
            </div>
          ) : days.length > 0 ? (
            <figure className="traffic-chart" aria-label={historicalEnd
              ? `${dates[0]} 至 ${historicalEnd} 上传与下载流量`
              : "近七日上传与下载流量"}>
              <div className="traffic-chart__axis" aria-hidden="true">
                <span>{peak > 0 && formatBytes(peak)}</span>
                <span>{peak >= 2 && formatBytes(peak / 2)}</span>
                <span>0 B</span>
              </div>
              <div className="traffic-chart__days">
                {days.map(({ day, total, sample }) => {
                  const repeatMonth = day !== dates[0] && !day.endsWith("-01");
                  const label = sample
                    ? `${day} 上传 ${formatBytes(sample.upload_bytes)}，下载 ${formatBytes(sample.download_bytes)}`
                    : `${day} 无采样`;
                  return (
                    <button
                      type="button"
                      className="traffic-chart__day"
                      key={day}
                      aria-pressed={day === shownDate}
                      aria-label={label}
                      title={label}
                      aria-controls={open ? detailsID : undefined}
                      onClick={() => selectDate(day)}
                    >
                      <span className="traffic-chart__plot" aria-hidden="true">
                        {sample && total > 0 ? (
                          <span className="traffic-chart__stack" style={{ height: `${100 * total / peak}%` }}>
                            <i style={{ flexGrow: sample.upload_bytes }} />
                            <i style={{ flexGrow: sample.download_bytes }} />
                          </span>
                        ) : <span className="traffic-chart__empty-mark">{sample ? "0" : "—"}</span>}
                      </span>
                      <span className="traffic-chart__date">
                        <span className={repeatMonth ? "traffic-chart__repeat-month" : undefined}>{Number(day.slice(5, 7))}/</span>
                        {Number(day.slice(8, 10))}
                      </span>
                    </button>
                  );
                })}
              </div>
              <figcaption className="traffic-chart__legend">
                <span className="traffic-report__upload">上传</span>
                <span className="traffic-report__download">下载</span>
                <span>— 无采样</span>
              </figcaption>
            </figure>
          ) : <p className="traffic-chart__empty">暂无近七日流量数据</p>}
        </div>
      </div>
      {open && shownDate && <DailyTrafficDetails
        id={detailsID}
        day={shownDate}
        today={today}
        selection={selection}
        update={(next) => {
          setSelectedDay(shownDate);
          setSelection(next);
        }}
        data={samePage ? snapshot : undefined}
        detailsCurrent={sameRequest}
        loading={details.loading || !sameRequest}
        error={details.error || details.refreshError}
        retry={() => void details.reload()}
      />}
    </div>
  );
}
