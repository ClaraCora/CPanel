import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { demoOverview } from "../mock";
import type { DailyTrafficBreakdown } from "../types";
import { OverviewTraffic } from "./OverviewTraffic";

const recent = "2026-11-25";
const earlier = "2026-11-24";
const overview = {
  ...demoOverview,
  traffic_day: recent,
  traffic_week: [{ day: recent, upload_bytes: 1, download_bytes: 2 }],
};
const amounts = (up: number, down: number) => ({ upload_bytes: up, download_bytes: down, total_bytes: up + down });
const chart = amounts(50, 100);
const page = { page: 1, page_size: 15, total: 1, has_more: false };
const user = { id: "usr_one", name: "演示账号", ...chart, imported: amounts(5, 9) };
const node = { id: "nod_one", name: "东京节点", ...amounts(45, 91), imported: amounts(0, 0) };
const byUser: DailyTrafficBreakdown = { ...page, day: recent, chart, dimension_total: chart, imported: user.imported, items: [user] };
const byNode: DailyTrafficBreakdown = { ...page, day: recent, chart, dimension_total: amounts(45, 91), imported: node.imported, items: [node] };

afterEach(() => vi.restoreAllMocks());

describe("daily traffic breakdown", () => {
  it("opens from a bar, shows both drill-down directions, and uses the detail snapshot for the selected bar", async () => {
    const get = vi.spyOn(api, "get").mockImplementation(async (path) => {
      const query = new URLSearchParams(path.split("?")[1]);
      expect(query.get("day")).toBe(recent);
      if (query.get("dimension") === "node") {
        return query.get("parent") === "nod_one"
          ? { ...byNode, details: { ...page, items: [{ ...user, ...amounts(45, 91) }] } }
          : byNode;
      }
      return query.get("parent") === "usr_one"
        ? { ...byUser, details: { ...page, items: [node] } }
        : byUser;
    });
    render(<OverviewTraffic data={overview} />);
    expect(get).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: `${recent} 上传 1 B，下载 2 B` }));
    const userTable = await screen.findByRole("table", { name: "按用户统计的当日流量" });
    expect(screen.getByRole("button", { name: `${recent} 上传 50 B，下载 100 B` }).getAttribute("aria-pressed")).toBe("true");
    expect(within(within(userTable).getByRole("row", { name: /当日合计/ })).getByText("150 B")).toBeTruthy();
    const userRow = within(userTable).getByRole("button", { name: "查看 演示账号 使用的节点" });
    fireEvent.click(userRow);
    const nodeDetails = await screen.findByRole("table", { name: "演示账号 使用的节点" });
    expect(userRow.getAttribute("aria-expanded")).toBe("true");
    expect(within(nodeDetails).getByText("136 B")).toBeTruthy();
    await screen.findByText(/合计 14 B/);

    fireEvent.click(screen.getByRole("button", { name: "按节点" }));
    const nodeTable = await screen.findByRole("table", { name: "按节点统计的当日流量" });
    expect(screen.queryByRole("table", { name: "演示账号 使用的节点" })).toBeNull();
    expect(screen.getByText(/图表按用户账本统计/)).toBeTruthy();
    expect(within(within(nodeTable).getByRole("row", { name: /当日合计/ })).getByText("136 B")).toBeTruthy();
    expect(within(nodeTable).getByTitle("占当日流量 100%")).toBeTruthy();
    fireEvent.click(within(nodeTable).getByRole("button", { name: "查看 东京节点 使用此节点的用户" }));
    const userDetails = await screen.findByRole("table", { name: "东京节点 使用此节点的用户" });
    expect(within(userDetails).getByText("演示账号")).toBeTruthy();
    expect(within(userDetails).getByText("136 B")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "收起明细" }));
    expect(screen.queryByRole("region", { name: /流量明细/ })).toBeNull();
  });

  it("uses the whole day's bytes for shares across pages and keeps tiny amounts visible", async () => {
    const total = amounts(10_000, 30_000);
    const result = { ...byUser, chart: total, dimension_total: total, page_size: 1, total: 2 };
    const last = { ...user, id: "usr_two", name: "小流量账号", ...amounts(1, 2), imported: amounts(0, 0) };
    const get = vi.spyOn(api, "get")
      .mockResolvedValueOnce({ ...result, has_more: true, items: [{ ...user, ...amounts(9_999, 29_998) }] })
      .mockResolvedValueOnce({ ...result, page: 2, items: [last] });
    render(<OverviewTraffic data={overview} />);
    fireEvent.click(screen.getByRole("button", { name: "查看明细" }));
    await screen.findByTitle("占当日流量 >99.9%");
    expect(screen.getByText("合计流量").nextElementSibling?.getAttribute("title")).toBe("40,000 B");
    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    const row = await screen.findByRole("row", { name: /小流量账号/ });
    expect(get.mock.calls.at(-1)?.[0]).toContain("&page=2&");
    expect(within(row).getByTitle("占当日流量 <0.1%")).toBeTruthy();
    expect(within(row).getByTitle("3 B")).toBeTruthy();
    expect(within(screen.getByRole("row", { name: /当日合计/ })).getByTitle("40,000 B")).toBeTruthy();
  });

  it("omits the percentage when the ledger contains a zero-byte sample", async () => {
    const zero = amounts(0, 0);
    vi.spyOn(api, "get").mockResolvedValue({
      ...byUser, chart: zero, dimension_total: zero, imported: zero, items: [{ ...user, ...zero, imported: zero }],
    });
    render(<OverviewTraffic data={overview} />);
    fireEvent.click(screen.getByRole("button", { name: "查看明细" }));
    const row = await screen.findByRole("row", { name: /演示账号/ });
    expect(within(row).getAllByTitle("0 B")).toHaveLength(3);
    expect(within(row).queryByTitle(/占当日流量/)).toBeNull();
  });

  it("keeps late results off a different date and supports retrying the requested date", async () => {
    let resolveRecent!: (value: DailyTrafficBreakdown) => void;
    const get = vi.spyOn(api, "get")
      .mockImplementationOnce(() => new Promise((resolve) => { resolveRecent = resolve; }))
      .mockRejectedValueOnce(new Error("连接中断"))
      .mockResolvedValueOnce({ ...byUser, day: earlier, chart: null, dimension_total: amounts(0, 0), imported: amounts(0, 0), items: [], total: 0 });
    render(<OverviewTraffic data={overview} />);
    fireEvent.click(screen.getByRole("button", { name: "查看明细" }));
    fireEvent.click(screen.getByRole("button", { name: `${earlier} 无采样` }));
    await screen.findByRole("alert");
    expect(get.mock.calls[0][1]?.aborted).toBe(true);
    await act(async () => resolveRecent(byUser));
    expect(screen.queryByText("演示账号")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    await screen.findByText("这一天暂无流量记录。");
    expect(screen.getByRole("region", { name: `${earlier} 流量明细` })).toBeTruthy();
    expect(get.mock.calls[2][0]).toContain(`day=${earlier}`);
  });

  it("selects an older week, reconciles the selected bar, and keeps the dimension across days", async () => {
    const historical = "2026-10-31";
    const otherDay = "2026-10-25";
    const get = vi.spyOn(api, "get").mockImplementation(async (path) => {
      const query = new URLSearchParams(path.split("?")[1]);
      if (query.get("end_day") === historical) {
        return [{ day: historical, ...amounts(4, 6) }, { day: otherDay, ...amounts(0, 0) }];
      }
      const result = query.get("dimension") === "node" ? byNode : byUser;
      if (query.get("day") === otherDay) {
        return { ...result, day: otherDay, chart: amounts(0, 0), dimension_total: amounts(0, 0), imported: amounts(0, 0), items: [], total: 0 };
      }
      return { ...result, day: historical };
    });
    render(<OverviewTraffic data={overview} />);
    const dateInput = screen.getByLabelText<HTMLInputElement>("流量日期");
    expect(dateInput.value).toBe(recent);
    expect(dateInput.max).toBe(recent);
    expect(within(screen.getByRole("figure", { name: "近七日上传与下载流量" })).getAllByRole("button")).toHaveLength(7);

    fireEvent.change(dateInput, { target: { value: "2026-11-26" } });
    expect(screen.getByRole("alert").textContent).toContain("或更早");
    expect(get).not.toHaveBeenCalled();
    fireEvent.change(dateInput, { target: { value: historical } });
    const week = await screen.findByRole("figure", { name: `${otherDay} 至 ${historical} 上传与下载流量` });
    await screen.findByRole("table", { name: "按用户统计的当日流量" });
    expect(within(week).getByRole("button", { name: `${historical} 上传 50 B，下载 100 B` }).getAttribute("aria-pressed")).toBe("true");
    expect(get.mock.calls.filter(([path]) => path.includes("/week?"))).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "按节点" }));
    const nodeTable = await screen.findByRole("table", { name: "按节点统计的当日流量" });
    fireEvent.click(within(nodeTable).getByRole("button", { name: "查看 东京节点 使用此节点的用户" }));
    fireEvent.click(within(week).getByRole("button", { name: `${otherDay} 上传 0 B，下载 0 B` }));
    expect(dateInput.value).toBe(otherDay);
    expect(get.mock.calls.at(-1)?.[0]).toBe(`/overview/traffic?day=${otherDay}&dimension=node&page=1&page_size=15`);
    expect(get.mock.calls.filter(([path]) => path.includes("/week?"))).toHaveLength(1);
    await screen.findByText("这一天暂无节点流量记录。");

    fireEvent.click(screen.getByRole("button", { name: "返回近七天" }));
    expect(dateInput.value).toBe(recent);
    expect(document.activeElement).toBe(dateInput);
    expect(screen.getByRole("figure", { name: "近七日上传与下载流量" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: /流量明细/ })).toBeNull();
  });

  it("retries a historical chart independently and never shows pending days as unsampled", async () => {
    const historical = "2026-10-31";
    let rejectWeek!: (reason: Error) => void;
    const get = vi.spyOn(api, "get").mockImplementation((path) => {
      if (!path.includes("/week?")) return Promise.resolve({ ...byUser, day: historical });
      return new Promise((_, reject) => { rejectWeek = reject; });
    });
    render(<OverviewTraffic data={overview} />);
    fireEvent.change(screen.getByLabelText("流量日期"), { target: { value: historical } });
    expect(screen.getByText("正在加载历史图表…").getAttribute("role")).toBe("status");
    expect(screen.queryByRole("figure")).toBeNull();
    await screen.findByRole("table", { name: "按用户统计的当日流量" });
    await act(async () => rejectWeek(new Error("超时")));
    expect(screen.getByRole("alert").textContent).toContain("历史图表加载失败");
    get.mockResolvedValueOnce([{ day: historical, ...chart }]);
    fireEvent.click(screen.getByRole("button", { name: "重试图表" }));
    expect(await screen.findByRole("figure")).toBeTruthy();
  });
});
