import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Route, Switch } from "wouter";
import { ApiError, api } from "../api";
import { AdminNavigation } from "../components/AdminNavigation";
import { demoGroups, demoMachines, demoNodes, demoOutbounds, demoPlans, demoResource, demoRoutes, demoSettings, demoUsers } from "../mock";
import { AccessGroupsPage, MachinesPage, OutboundsPage, PlansPage, RoutesPage, UsersPage } from "./ResourcePages";
import { NodeEditorPage } from "./NodeEditorPage";

const resources: Record<string, unknown> = { "/machines": demoMachines, "/nodes": demoNodes, "/access-groups": demoGroups, "/plans": demoPlans, "/users": demoUsers, "/route-policies": demoRoutes, "/outbounds": demoOutbounds };
beforeEach(() => {
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  vi.spyOn(api, "get").mockImplementation(async (path) => {
    if (path.startsWith("/users/") || path.includes("/statement?") || path.endsWith("/upgrade-history")) return demoResource(path) as never;
    if (path.startsWith("/settings/")) return (demoSettings[path.split("/")[2]] ?? []) as never;
    if (path.startsWith("/nodes/")) return demoNodes.find((node) => node.id === path.split("/")[2]) as never;
    return resources[path.split("?")[0]] as never;
  });
});

function open(Component: typeof MachinesPage, base: string, suffix: string) {
  history.replaceState({}, "", base + suffix);
  return render(<AdminNavigation><Switch><Route path={`${base}/new`} component={Component} /><Route path={`${base}/:id/edit`} component={Component} /><Route path={base}><h1>返回的列表</h1></Route></Switch></AdminNavigation>);
}

describe("standalone resource editors", () => {
  it.each([
    [MachinesPage, "/machines", demoMachines[0].id, "编辑服务器", "服务器名称", demoMachines[0].name],
    [AccessGroupsPage, "/access-groups", demoGroups[0].id, "编辑权限组", "权限组名称", demoGroups[0].name],
    [PlansPage, "/plans", demoPlans[0].id, "编辑套餐", "套餐名称", demoPlans[0].name],
    [UsersPage, "/users", demoUsers[0].id, "编辑订阅账号", "账号名称", demoUsers[0].name],
    [RoutesPage, "/routes", demoRoutes[0].id, "编辑路由策略", "策略名称", demoRoutes[0].name],
    [OutboundsPage, "/outbounds", demoOutbounds[0].id, "编辑出站", "出站名称", demoOutbounds[0].name],
  ] as const)("loads the selected resource using its available read API", async (Component, base, id, title, label, value) => {
    open(Component, base, `/${id}/edit`);
    const form = await screen.findByRole("form", { name: title });
    expect((within(form).getByLabelText(new RegExp(label)) as HTMLInputElement).value).toBe(value);
    expect(screen.queryByRole("dialog")).toBeNull();
    if (base === "/users") {
      expect(api.get).toHaveBeenCalledWith(`${base}/${id}`, expect.anything());
      expect(api.get).not.toHaveBeenCalledWith(base, expect.anything());
    } else {
      expect(api.get).not.toHaveBeenCalledWith(`${base}/${id}`, expect.anything());
    }
  });

  it("never turns a missing record into a create form", async () => {
    open(MachinesPage, "/machines", "/missing/edit");
    await screen.findByText("服务器不存在");
    expect(screen.queryByRole("form")).toBeNull();
  });

  it.each([[RoutesPage, "/routes", "路由策略"], [OutboundsPage, "/outbounds", "出站"]] as const)(
    "blocks creation when the source of a copy is gone", async (Component, base, title) => {
      open(Component, base, "/new?copy=deleted");
      await screen.findByText(title + "不存在");
      expect(screen.queryByRole("form")).toBeNull();
    });

  it("preserves input and field errors after a failed save", async () => {
    vi.spyOn(api, "patch").mockRejectedValue(new ApiError(422, { code: "VALIDATION_ERROR", message: "名称重复", fields: { name: "请换一个名称" } }));
    open(MachinesPage, "/machines", `/${demoMachines[0].id}/edit`);
    const form = await screen.findByRole("form");
    fireEvent.change(within(form).getByLabelText(/服务器名称/), { target: { value: "新的服务器名称" } });
    fireEvent.submit(form);
    await screen.findByText("名称重复");
    expect((screen.getByLabelText(/服务器名称/) as HTMLInputElement).value).toBe("新的服务器名称");
    expect(screen.getByLabelText(/服务器名称/).getAttribute("aria-invalid")).toBe("true");
  });

  it("converts plan GB with 1024 and restores the encoded list query", async () => {
    vi.spyOn(api, "patch").mockResolvedValue(demoPlans[0]);
    open(PlansPage, "/plans", `/${demoPlans[0].id}/edit?returnTo=${encodeURIComponent("/plans?q=标准&status=active")}`);
    const form = await screen.findByRole("form");
    fireEvent.change(within(form).getByLabelText(/套餐流量/), { target: { value: "12" } });
    fireEvent.submit(form);
    await screen.findByText("返回的列表");
    expect(api.patch).toHaveBeenCalledWith(`/plans/${demoPlans[0].id}`, expect.objectContaining({ traffic_limit_bytes: 12 * 1024 ** 3 }), { configVersion: demoPlans[0].config_version });
    expect(new URLSearchParams(location.search).get("q")).toBe("标准");
  });

  it("loads the account statement only on expansion and distinguishes pulls from connections", async () => {
    const account = demoUsers[0];
    open(UsersPage, "/users", `/${account.id}/edit`);
    const summary = await screen.findByText("账号流量对账与访问记录");
    const path = `/users/${account.id}/statement?page=1`;
    expect(api.get).not.toHaveBeenCalledWith(path, expect.anything());
    fireEvent.click(summary);
    await screen.findByText("最近订阅拉取");
    expect(screen.getByText("最近节点连接")).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith(path, expect.anything());
  });

  it("loads the selected machine's upgrade history only on expansion", async () => {
    const machine = demoMachines[0];
    const path = `/machines/${machine.id}/upgrade-history`;
    vi.mocked(api.get).mockImplementation(async url => (url === path ? [
      { target: "v2.0.16", agent_version: "v2.0.15", status: "queued", error: "", updated: "2026-12-01T10:02:00Z" },
      { target: "v2.0.16", agent_version: "v2.0.15", status: "failed", previous: true, error: "下载超时", updated: "2026-12-01T10:00:00Z" },
    ] : resources[url]) as never);
    open(MachinesPage, "/machines", `/${machine.id}/edit`);
    const summary = await screen.findByText("Agent 心跳与最近升级");
    expect(api.get).not.toHaveBeenCalledWith(path, expect.anything());
    fireEvent.click(summary);
    await screen.findByText("最近升级批次");
    expect(screen.getByText(/v2.0.15 → v2.0.16.*等待下发/)).toBeTruthy();
    expect(screen.getByText(/重试前升级失败.*下载超时/)).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith(path, expect.anything());
  });

  it("updates the account review without mirroring the portal password or subscription identity", async () => {
    open(UsersPage, "/users", `/${demoUsers[0].id}/edit`);
    const form = await screen.findByRole("form");
    fireEvent.change(within(form).getByLabelText(/账号名称/), { target: { value: "当前草稿" } });
    fireEvent.change(within(form).getByLabelText(/门户密码/), { target: { value: "private-portal-value" } });
    const summary = screen.getByRole("complementary", { name: "配置摘要" });
    expect(within(summary).getByText("当前草稿")).toBeTruthy();
    expect(summary.innerHTML).not.toContain("private-portal-value");
    expect(summary.innerHTML).not.toContain(demoUsers[0].uuid);
  });

  it("creates a user without requiring the edit-only UUID", async () => {
    vi.spyOn(api, "post").mockResolvedValue(demoUsers[0]);
    open(UsersPage, "/users", "/new");
    const form = await screen.findByRole("form");
    fireEvent.change(within(form).getByLabelText(/账号名称/), { target: { value: "新用户" } });
    fireEvent.submit(form);
    await screen.findByText("返回的列表");
    expect(api.post).toHaveBeenCalledWith("/users", expect.objectContaining({ name: "新用户", role: "user", expires_mode: "default" }), expect.objectContaining({ idempotencyKey: expect.any(String) }));
  });

  it("keeps a newly saved node after publish failure and retries only publication", async () => {
    const saved = { ...demoNodes[1], id: "created-node", name: "测试节点", config_version: 7 };
    vi.mocked(api.get).mockImplementation(async (path) => path === "/nodes/created-node" ? { ...saved, config_version: 8 } as never : (path === "/machines" ? demoMachines : path === "/route-policies" ? demoRoutes : []) as never);
    const post = vi.spyOn(api, "post").mockImplementation(async (path) => {
      if (path === "/nodes") return saved as never;
      throw new Error("Agent 暂不可用");
    });
    const patch = vi.spyOn(api, "patch");
    open(NodeEditorPage, "/nodes", "/new");
    const form = await screen.findByRole("form", { name: "添加节点" });
    fireEvent.change(within(form).getByLabelText(/节点名称/), { target: { value: "测试节点" } });
    fireEvent.click(within(form).getByRole("button", { name: "保存并发布" }));
    await screen.findByRole("form", { name: "编辑节点" });
    await screen.findByText(/配置已保存，发布失败/);
    fireEvent.click(screen.getByRole("button", { name: "重试发布" }));
    await waitFor(() => expect(post.mock.calls.filter(([path]) => path.endsWith("/publish"))).toHaveLength(2));
    const publications = post.mock.calls.filter(([path]) => path.endsWith("/publish"));
    expect(publications[0][2]?.idempotencyKey).toBeTruthy();
    expect(publications[1][2]?.idempotencyKey).toBe(publications[0][2]?.idempotencyKey);
    expect(post.mock.calls.filter(([path]) => path === "/nodes")).toHaveLength(1);
    expect(patch).not.toHaveBeenCalled();
    expect(location.pathname).toBe("/nodes/created-node/edit");
  });

  it("keeps a created node without publishing when the save response omits its config version", async () => {
    const saved = { ...demoNodes[1], id: "created-without-version", name: "缺失版本的节点", config_version: undefined };
    vi.mocked(api.get).mockImplementation(async (path) => path === `/nodes/${saved.id}` ? saved as never : (path === "/machines" ? demoMachines : path === "/route-policies" ? demoRoutes : []) as never);
    const post = vi.spyOn(api, "post").mockResolvedValue(saved);
    open(NodeEditorPage, "/nodes", "/new");
    const form = await screen.findByRole("form", { name: "添加节点" });
    fireEvent.change(within(form).getByLabelText(/节点名称/), { target: { value: saved.name } });
    fireEvent.click(within(form).getByRole("button", { name: "保存并发布" }));
    await screen.findByRole("form", { name: "编辑节点" });
    await screen.findByText("服务未返回配置版本，暂时无法安全保存。当前输入已保留。");
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0][0]).toBe("/nodes");
    expect(location.pathname).toBe(`/nodes/${saved.id}/edit`);
  });

  it("moves keyboard focus to a chapter and marks the section containing the focused field", async () => {
    open(NodeEditorPage, "/nodes", "/new");
    const form = await screen.findByRole("form", { name: "添加节点" });
    const chapter = screen.getByRole("button", { name: "协议配置" });
    const destination = document.getElementById(chapter.getAttribute("aria-controls")!)!;
    destination.scrollIntoView = vi.fn();
    fireEvent.click(chapter);
    expect(document.activeElement).toBe(within(form).getByRole("heading", { name: "节点类型与协议配置" }));
    fireEvent.focus(within(form).getByLabelText(/节点名称/));
    expect(screen.getByRole("button", { name: "基础信息" }).getAttribute("aria-current")).toBe("location");
  });

  it("focuses and describes the invalid node endpoint without dropping other input", async () => {
    open(NodeEditorPage, "/nodes", "/new");
    const form = await screen.findByRole("form", { name: "添加节点" });
    fireEvent.change(within(form).getByLabelText(/节点名称/), { target: { value: "保留的节点名称" } });
    fireEvent.click(within(form).getByRole("button", { name: "添加第一个入口" }));
    fireEvent.change(screen.getByLabelText("入口 1 地址"), { target: { value: "" } });
    fireEvent.submit(form);
    const field = screen.getByLabelText("入口 1 地址");
    await waitFor(() => expect(document.activeElement).toBe(field));
    expect(field.getAttribute("aria-invalid")).toBe("true");
    expect(document.getElementById(field.getAttribute("aria-describedby")!)?.textContent).toBe("请填写入口地址");
    expect((screen.getByRole("textbox", { name: /^节点名称/ }) as HTMLInputElement).value).toBe("保留的节点名称");
  });

  it("focuses the protocol error summary for invalid certificate configuration", async () => {
    open(NodeEditorPage, "/nodes", "/new");
    const form = await screen.findByRole("form", { name: "添加节点" });
    fireEvent.change(within(form).getByLabelText(/节点名称/), { target: { value: "证书测试节点" } });
    fireEvent.change(within(form).getByLabelText(/证书方式/), { target: { value: "file" } });
    fireEvent.submit(form);
    await waitFor(() => expect(document.activeElement?.id).toBe("node-config-error"));
    expect(document.activeElement?.textContent).toContain("证书文件");
  });

  it("focuses server-reported node field errors and keeps the form", async () => {
    vi.spyOn(api, "patch").mockRejectedValue(new ApiError(422, { code: "VALIDATION_ERROR", message: "端口被占用", fields: { server_port: "请使用其他端口" } }));
    open(NodeEditorPage, "/nodes", `/${demoNodes[0].id}/edit`);
    const form = await screen.findByRole("form", { name: "编辑节点" });
    fireEvent.submit(form);
    await screen.findByText("端口被占用");
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("spinbutton", { name: /^端口/ })));
    expect(screen.getByRole("form", { name: "编辑节点" })).toBeTruthy();
  });
});
