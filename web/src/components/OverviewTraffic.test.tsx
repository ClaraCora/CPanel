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
    fireEvent.click(within(nodeTable).getByRole("button", { name: "查看 东京节点 使用此节点的用户" }));
    const userDetails = await screen.findByRole("table", { name: "东京节点 使用此节点的用户" });
    expect(within(userDetails).getByText("演示账号")).toBeTruthy();
    expect(within(userDetails).getByText("136 B")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "收起明细" }));
    expect(screen.queryByRole("region", { name: /流量明细/ })).toBeNull();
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
});
