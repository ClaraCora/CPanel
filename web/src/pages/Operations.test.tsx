import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Profiler, StrictMode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { renderResource } from "../test/renderResource";
import { api } from "../api";
import { portalApi } from "../portalApi";
import { demoPortalDashboard, demoOutbounds, demoRoutes, demoSettings } from "../mock";
import PortalDashboardPage from "../PortalDashboardPage";
import PortalApp from "../PortalApp";
import { OutboundsPage, RoutesPage } from "./ResourcePages";
import { SettingsPage, SubscriptionPage } from "./SettingsPage";

beforeEach(() => {
  window.history.replaceState({}, "", "/?demo=1");
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.spyOn(api, "getWithMeta").mockImplementation(async (path) => ({ data: demoSettings[path.split("/")[2]] ?? [], meta: { request_id: "test", config_version: 1 } }) as never);
  vi.spyOn(api, "get").mockImplementation(async (path) => {
    if (path === "/outbounds") return demoOutbounds as never;
    if (path === "/route-policies") return demoRoutes as never;
    if (path.startsWith("/settings/subscription/access-log")) return { items: [], total: 0, page: 1, page_size: 50, has_more: false } as never;
    if (path.startsWith("/settings/")) return (demoSettings[path.split("/")[2]] ?? []) as never;
    return [] as never;
  });
});

describe("Clear A operations safeguards", () => {
  it("creates a route copy with the selected scope, ordered rules and no node bindings", async () => {
    const outbound = demoOutbounds[0];
    const source = { ...demoRoutes[1], scope: "member", notes: "原备注", default_outbound_tag: outbound.tag,
      rules: [demoRoutes[1].rules[0], { ...demoRoutes[0].rules[0], disabled: true, action: { type: "route", target: outbound.tag } }] };
    vi.mocked(api.get).mockImplementation(async path => (path === "/outbounds" ? [outbound] : [demoRoutes[0], source]) as never);
    const post = vi.spyOn(api, "post").mockResolvedValue({});
    const patch = vi.spyOn(api, "patch");
    window.history.replaceState({}, "", "/routes?scope=member");
    renderResource(RoutesPage, "/routes");
    fireEvent.click(await screen.findByRole("button", { name: source.name + " 更多操作" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "复制路由策略" }));
    const form = await screen.findByRole("form", { name: "复制路由策略" });
    expect(within(form).getByDisplayValue(source.name + " 副本")).toBeTruthy();
    expect(post).not.toHaveBeenCalled();
    fireEvent.change(within(form).getByLabelText(/策略备注/), { target: { value: "副本备注" } });
    fireEvent.click(within(form).getByRole("button", { name: "创建" }));
    await screen.findByRole("table");
    expect(post).toHaveBeenCalledExactlyOnceWith("/route-policies", { name: source.name + " 副本", scope: "member", notes: "副本备注", default_outbound_tag: outbound.tag, rules: source.rules }, { idempotencyKey: expect.any(String) });
    expect(patch).not.toHaveBeenCalled();
    expect(new URLSearchParams(location.search).get("scope")).toBe("member");
  });

  it("copies an outbound's upstream, kernel support and connection settings under an available tag", async () => {
    const upstream = demoOutbounds[0];
    const source = { ...upstream, id: "out_branch", name: "分支", tag: "branch", proxy_tag: upstream.tag, kernel_support: ["singbox", "xray"] };
    const previousCopy = { ...source, id: "out_old_copy", name: "分支 副本", tag: "branch-copy" };
    vi.mocked(api.get).mockResolvedValue([upstream, source, previousCopy]);
    const post = vi.spyOn(api, "post").mockResolvedValue({});
    const patch = vi.spyOn(api, "patch");
    renderResource(OutboundsPage, "/outbounds");
    fireEvent.click(await screen.findByRole("button", { name: "分支 更多操作" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "复制出站" }));
    const form = await screen.findByRole("form", { name: "复制出站" });
    expect(within(form).getByDisplayValue("分支 副本 2")).toBeTruthy();
    expect(within(form).getByDisplayValue("branch-copy-2")).toBeTruthy();
    expect(post).not.toHaveBeenCalled();
    fireEvent.change(within(form).getByLabelText(/唯一标记/), { target: { value: "branch-west" } });
    fireEvent.click(within(form).getByRole("button", { name: "创建" }));
    await screen.findByRole("table");
    expect(post).toHaveBeenCalledExactlyOnceWith("/outbounds", { name: "分支 副本 2", tag: "branch-west", protocol: source.protocol, settings: source.settings, proxy_tag: upstream.tag, kernel_support: source.kernel_support }, { idempotencyKey: expect.any(String) });
    expect(patch).not.toHaveBeenCalled();
  });

  it("discards a changed copy without writing either record", async () => {
    const post = vi.spyOn(api, "post");
    const patch = vi.spyOn(api, "patch");
    renderResource(OutboundsPage, "/outbounds");
    fireEvent.click(await screen.findByRole("button", { name: demoOutbounds[0].name + " 更多操作" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "复制出站" }));
    const form = await screen.findByRole("form", { name: "复制出站" });
    fireEvent.change(within(form).getByLabelText(/出站名称/), { target: { value: "临时草稿" } });
    fireEvent.click(within(form).getByRole("button", { name: "取消" }));
    fireEvent.click(await screen.findByRole("button", { name: "放弃修改并离开" }));
    await screen.findByRole("table");
    expect(post).not.toHaveBeenCalled();
    expect(patch).not.toHaveBeenCalled();
  });

  it("opens each route from its own rules without contaminating another record", async () => {
    renderResource(RoutesPage, "/routes");
    await screen.findByRole("table");
    fireEvent.click(screen.getByRole("button", { name: `编辑 ${demoRoutes[0].name}` }));
    let dialog = await screen.findByRole("form", { name: "编辑路由策略" });
    expect((within(dialog).getByLabelText(/策略名称/) as HTMLInputElement).value).toBe(demoRoutes[0].name);
    expect(within(dialog).getByDisplayValue("流媒体直连")).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("button", { name: "取消" }));
    await screen.findByRole("table");
    fireEvent.click(screen.getByRole("button", { name: `编辑 ${demoRoutes[1].name}` }));
    dialog = await screen.findByRole("form", { name: "编辑路由策略" });
    expect(within(dialog).getByDisplayValue("内网直连")).toBeTruthy();
    expect(within(dialog).queryByDisplayValue("流媒体直连")).toBeNull();
  });

  it("opens the selected outbound's real server and upstream settings", async () => {
    const records = [0, 1].map((index) => ({ ...demoOutbounds[0], id: `out-${index}`, tag: `tag-${index}`, protocol: "socks", proxy_tag: index ? "tag-0" : "", name: `出站${index}`, settings: { servers: [{ address: `server-${index}.example.com`, port: 1080 + index }] } }));
    vi.mocked(api.get).mockImplementation(async () => records as never);
    renderResource(OutboundsPage, "/outbounds");
    await screen.findByRole("table");
    fireEvent.click(screen.getByRole("button", { name: `编辑 ${records[1].name}` }));
    const dialog = await screen.findByRole("form", { name: "编辑出站" });
    expect((within(dialog).getByLabelText(/服务器地址/) as HTMLInputElement).value).toBe("server-1.example.com");
    expect((within(dialog).getByLabelText(/服务器端口/) as HTMLInputElement).value).toBe("1081");
    expect((within(dialog).getByLabelText("上游出站") as HTMLSelectElement).value).toBe("tag-0");
    const summary = screen.getByRole("complementary", { name: "配置摘要" });
    expect(within(summary).getByText("server-1.example.com:1081")).toBeTruthy();
    fireEvent.change(within(dialog).getByLabelText(/服务器地址/), { target: { value: "operator:private@server.example.com" } });
    expect(within(summary).getByText("请核对连接地址")).toBeTruthy();
    expect(summary.innerHTML).not.toContain("private");

  });

  it("retains unsaved subscription settings when collapsed and expanded", async () => {
    render(<SubscriptionPage />);
    const input = await screen.findByLabelText("订阅基础地址");
    fireEvent.change(input, { target: { value: "https://draft.example.com" } });
    fireEvent.click(screen.getByRole("button", { name: "收起设置" }));
    expect(screen.queryByRole("textbox", { name: "订阅基础地址" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "展开设置" }));
    expect((screen.getByLabelText("订阅基础地址") as HTMLInputElement).value).toBe("https://draft.example.com");
    expect((screen.getByRole("button", { name: "保存设置" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("reviews the live Agent configuration without exposing credentials or private URL components", async () => {
    render(<SettingsPage admin={{ id: "adm", name: "管理", email: "admin@example.com", status: "active" }} onAdminChange={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Agent 接入" }));
    fireEvent.change(await screen.findByLabelText("外部控制地址"), { target: { value: "https://operator:secret@example.com/private?token=query-secret#private-fragment" } });
    fireEvent.change(screen.getByLabelText("统一通讯密钥", { selector: "input" }), { target: { value: "private-communication-key" } });
    const summary = screen.getByRole("complementary", { name: "配置摘要" });
    expect(within(summary).getByText("https://example.com")).toBeTruthy();
    expect(within(summary).getByText("保存时更新")).toBeTruthy();
    expect(summary.innerHTML).not.toMatch(/operator|private|secret/);
  });

  it("loads settings sections on first visit and keeps drafts across compact picker changes", async () => {
    history.replaceState({}, "", "/settings?section=site");
    render(<SettingsPage admin={{ id: "adm", name: "管理", email: "admin@example.com", status: "active" }} onAdminChange={() => undefined} />);
    const title = await screen.findByLabelText("平台名称");
    expect(vi.mocked(api.getWithMeta).mock.calls.map(([path]) => path)).toEqual(["/settings/site"]);
    fireEvent.change(title, { target: { value: "草稿" } });
    const picker = screen.getByRole("combobox", { name: "设置分区" });
    fireEvent.change(picker, { target: { value: "security" } });
    await screen.findByRole("spinbutton", { name: "密码最小长度" });
    fireEvent.change(picker, { target: { value: "site" } });
    expect((screen.getByLabelText("平台名称") as HTMLInputElement).value).toBe("草稿");
    expect(vi.mocked(api.getWithMeta).mock.calls.map(([path]) => path)).toEqual(["/settings/site", "/settings/security"]);
  });

  it("focuses the first invalid password and clears its error when edited", async () => {
    render(<SettingsPage admin={{ id: "adm", name: "管理", email: "admin@example.com", status: "active" }} onAdminChange={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "更新密码" }));
    const current = screen.getByLabelText(/当前密码/);
    await waitFor(() => expect(document.activeElement).toBe(current));
    expect(current.getAttribute("aria-invalid")).toBe("true");
    fireEvent.change(current, { target: { value: "previous" } });
    expect(current.hasAttribute("aria-invalid")).toBe(false);
    expect(screen.getByLabelText(/^新密码/).getAttribute("aria-invalid")).toBe("true");
  });

  it("retains a settings draft across category switches", async () => {
    let finishSiteRequest!: () => void;
    const getWithMeta = vi.mocked(api.getWithMeta).getMockImplementation()!;
    vi.mocked(api.getWithMeta).mockImplementation((path, signal) => {
      if (path !== "/settings/site") return getWithMeta(path, signal);
      return new Promise((resolve) => {
        finishSiteRequest = () => resolve({ data: [{ key: "platform_name", value: "已保存的站点" }], meta: { config_version: 7 } } as never);
      });
    });
    let firstEditableValue: string | undefined;
    render(<Profiler id="settings" onRender={() => {
      firstEditableValue ??= document.querySelector<HTMLInputElement>('input[aria-label="平台名称"]')?.value;
    }}><SettingsPage admin={{ id: "adm", name: "管理", email: "admin@example.com", status: "active" }} onAdminChange={() => undefined} /></Profiler>);
    fireEvent.click(screen.getByRole("button", { name: "站点" }));
    expect(screen.queryByLabelText("平台名称")).toBeNull();
    await act(async () => finishSiteRequest());
    expect(firstEditableValue).toBe("已保存的站点");
    const input = screen.getByLabelText("平台名称");
    fireEvent.change(input, { target: { value: "未保存草稿" } });
    fireEvent.click(screen.getByRole("button", { name: "安全" }));
    fireEvent.click(screen.getByRole("button", { name: "站点" }));
    expect((screen.getByLabelText("平台名称") as HTMLInputElement).value).toBe("未保存草稿");
  });

  it.each(["/edu#grant=single-use", "/edu?grant=single-use"])("redeems the grant in %s once across StrictMode effect replays", async (url) => {
    history.replaceState({}, "", url);
    const redeem = vi.spyOn(portalApi, "redeem").mockResolvedValue({
      user: { id: "u", name: "user", email: null, role: "user", status: "active" },
      csrf_token: "test", expires_at: "2030-01-01", read_only: true,
    });
    vi.spyOn(portalApi, "dashboard").mockResolvedValue(demoPortalDashboard);
    render(<StrictMode><PortalApp /></StrictMode>);
    expect(location.search).toBe("");
    expect(location.hash).toBe("");
    await screen.findByRole("heading", { name: "账户中心" });
    expect(redeem).toHaveBeenCalledExactlyOnceWith("single-use");
  });

  it("keeps delegated portal access read only while retaining copy actions", async () => {
    vi.spyOn(portalApi, "dashboard").mockResolvedValue(demoPortalDashboard);
    render(<PortalDashboardPage session={{ user: { id: "u", name: "user", email: null, role: "user", status: "active" }, csrf_token: "test", expires_at: "2030-01-01", read_only: true }} onLogout={() => undefined} />);
    await screen.findByRole("heading", { name: "账户中心" });
    expect(screen.getByRole("button", { name: "复制" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Clash \/ Mihomo/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /重置订阅/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /更新密码/ })).toBeNull();
    expect(screen.queryByLabelText("当前密码")).toBeNull();
    expect(screen.getAllByRole("button", { name: /复制链接/ })).toHaveLength(demoPortalDashboard.nodes.length);
  });
  it("keeps the portal open for retry when logout fails", async () => {
    vi.spyOn(portalApi, "dashboard").mockResolvedValue(demoPortalDashboard);
    vi.spyOn(portalApi, "logout").mockRejectedValue(new Error("offline"));
    const loggedOut = vi.fn();
    render(<PortalDashboardPage session={{ user: { id: "u", name: "user", email: null, role: "user", status: "active" }, csrf_token: "test", expires_at: "2030-01-01", read_only: false }} onLogout={loggedOut} />);
    fireEvent.click(await screen.findByRole("button", { name: "退出登录" }));
    expect((await screen.findByRole("alert")).textContent).toContain("请重试");
    expect(loggedOut).not.toHaveBeenCalled();
  });
  it("restores focus to the reset action after closing its password dialog", async () => {
    vi.spyOn(portalApi, "dashboard").mockResolvedValue(demoPortalDashboard);
    render(<PortalDashboardPage session={{ user: { id: "u", name: "user", email: null, role: "user", status: "active" }, csrf_token: "test", expires_at: "2030-01-01", read_only: false }} onLogout={() => undefined} />);
    const trigger = await screen.findByRole("button", { name: "重置订阅地址" });
    trigger.focus();
    fireEvent.click(trigger);
    const dialog = screen.getByRole("dialog", { name: "重置订阅地址" });
    const input = within(dialog).getByLabelText("当前密码");
    expect(document.activeElement).toBe(input);
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });

});
