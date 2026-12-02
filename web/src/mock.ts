import { demoFleet, demoMachineUpgradeHistory } from "./demoFleet";
import { ApiError } from "./auth";
import { demoNodeRevisions, recordDemoNodeRevision, restoreDemoNodeRevision } from "./demoNodeHistory";
import type {
  AccessGroup,
  DailyTrafficBreakdown,
  DailyTrafficGroup,
  HistoricalData,
  Machine,
  Node,
  Outbound,
  Overview,
  Plan,
  PortalDashboard,
  PortalSession,
  RoutePolicy,
  Session,
  Setting,
  SubscriptionAccessEvent,
  TrafficAmounts,
  TrafficRank,
  User,
  UserAccessIPAccount,
} from "./types";

const now = new Date().toISOString();

export const demoSession: Session = {
  admin: { id: "adm_demo", email: "admin@cpanel.local", name: "管理员", status: "active" },
  csrf_token: "csrf_demo",
};

export const demoMachines: Machine[] = [
  { id: "mch_hk01", name: "香港边缘 01", region: "香港", host: "hk01.example.net", labels: { tier: "edge" }, status: "online", agent_version: "v2.0.0", latest_agent_version: "v2.0.12", kernel_type: "singbox", last_heartbeat_at: now, metrics: { cpu: 18.4, mem: { total: 17179869184, used: 7214202880 }, disk: { total: 107374182400, used: 42949672960 } }, metrics_sampled_at: now, node_count: 3, created_at: now, updated_at: now },
  { id: "mch_sg02", name: "新加坡边缘 02", region: "新加坡", host: "sg02.example.net", labels: { tier: "edge" }, status: "online", agent_version: "v2.0.0", latest_agent_version: "v2.0.12", kernel_type: "singbox", last_heartbeat_at: now, metrics: { cpu: 32.1, mem: { total: 8589934592, used: 3865470566 }, disk: { total: 53687091200, used: 21474836480 } }, metrics_sampled_at: now, node_count: 2, created_at: now, updated_at: now },
  { id: "mch_jp01", name: "日本边缘 01", region: "日本", host: "jp01.example.net", labels: {}, status: "offline", agent_version: "v1.9.0", latest_agent_version: "v2.0.12", kernel_type: "xray", last_heartbeat_at: "2026-07-29T05:18:00Z", metrics: {}, metrics_sampled_at: "2026-07-29T05:18:00Z", node_count: 1, created_at: now, updated_at: now },
];

export const demoRoutes: RoutePolicy[] = [
  { id: "rte_asia", name: "亚洲流媒体分流", status: "published", current_revision: 12, default_outbound_tag: "", rules: [{ name: "流媒体直连", match: { domain_suffixes: ["netflix.com", "disneyplus.com"] }, action: { type: "direct" } }], node_count: 4, created_at: now, updated_at: now },
  { id: "rte_direct", name: "默认直连", status: "published", current_revision: 3, default_outbound_tag: "", rules: [{ name: "内网直连", match: { ip_cidrs: ["10.0.0.0/8", "192.168.0.0/16"] }, action: { type: "direct" } }], node_count: 2, created_at: now, updated_at: now },
];

export const demoNodes: Node[] = [
  { id: "nod_1042", agent_id: 1042, machine_id: "mch_hk01", machine_name: "香港边缘 01", route_policy_id: "rte_asia", name: "香港 VLESS 主入口", protocol: "vless", listen_ip: "0.0.0.0", server_port: 443, kernel_type: "singbox", config: { transport: "tcp", tls: { enabled: true, mode: "reality" } }, endpoints: [{ name: "香港 VLESS 主入口", host: "hk01.example.net", port: 443, status: "active", access_scope: "default", sort_order: 0 }], status: "published", current_revision: 31, applied_revision: 31, last_report_at: now, created_at: now, updated_at: now },
  { id: "nod_1046", agent_id: 1046, machine_id: "mch_hk01", machine_name: "香港边缘 01", route_policy_id: "rte_direct", name: "香港 Hysteria2", protocol: "hysteria2", listen_ip: "0.0.0.0", server_port: 8443, kernel_type: "singbox", config: { up_mbps: 1000, down_mbps: 1000 }, endpoints: [], status: "draft", current_revision: 18, applied_revision: 17, last_report_at: now, created_at: now, updated_at: now },
  { id: "nod_1088", agent_id: 1088, machine_id: "mch_sg02", machine_name: "新加坡边缘 02", route_policy_id: "rte_asia", name: "新加坡 AnyTLS", protocol: "anytls", listen_ip: "0.0.0.0", server_port: 443, kernel_type: "singbox", config: { padding_scheme: [] }, endpoints: [], status: "published", current_revision: 9, applied_revision: 9, last_report_at: now, created_at: now, updated_at: now },
  { id: "nod_1112", agent_id: 1112, machine_id: "mch_jp01", machine_name: "日本边缘 01", route_policy_id: null, name: "日本 Trojan 备用", protocol: "trojan", listen_ip: "0.0.0.0", server_port: 9443, kernel_type: "xray", config: { transport: "tcp", tls: { enabled: true } }, endpoints: [], status: "error", current_revision: 7, applied_revision: 6, last_report_at: "2026-07-29T05:18:00Z", last_error: "Agent 离线，配置尚未应用", created_at: now, updated_at: now },
];

export const demoGroups: AccessGroup[] = [
  { id: "grp_standard", name: "标准线路", status: "active", node_count: 3, user_count: 842, node_ids: ["nod_1042", "nod_1046", "nod_1088"], created_at: now, updated_at: now },
  { id: "grp_fast", name: "高速线路", status: "active", node_count: 4, user_count: 462, node_ids: ["nod_1042", "nod_1046", "nod_1088", "nod_1112"], created_at: now, updated_at: now },
];

export const demoPlans: Plan[] = [
  { id: "pln_standard", access_group_id: "grp_standard", access_group_name: "标准线路", name: "标准套餐", status: "active", traffic_limit_bytes: 536870912000, speed_limit_mbps: 100, device_limit: 3, reset_strategy: "calendar_month", default_valid_days: 30, user_count: 611, created_at: now, updated_at: now },
  { id: "pln_friend", access_group_id: "grp_fast", access_group_name: "高速线路", name: "朋友共享", status: "active", traffic_limit_bytes: 1099511627776, speed_limit_mbps: 300, device_limit: 5, reset_strategy: "calendar_month", default_valid_days: 365, user_count: 28, created_at: now, updated_at: now },
];

export const demoUsers: User[] = [
  { id: "usr_1001", agent_id: 1001, role: "user", plan_id: "pln_standard", plan_name: "标准套餐", name: "li.ming", email: "li.ming@example.com", uuid: "45f62d12-5322-48e8-81df-16e9523b88f4", subscription_token_prefix: "cps_v9k3", subscription_available: true, portal_login: "li.ming@example.com", portal_enabled: true, status: "active", traffic_used_bytes: 12884901888, traffic_limit_bytes: 536870912000, expires_at: "2026-12-31T16:00:00Z", created_at: now, updated_at: now },
  { id: "usr_1002", agent_id: 1002, role: "friend", plan_id: "pln_friend", plan_name: "朋友共享", name: "chen", email: null, uuid: "4da0948c-b38f-4685-a055-57cb67da55c5", subscription_token_prefix: "cps_m2c8", subscription_available: true, portal_login: "chen", portal_enabled: true, status: "active", traffic_used_bytes: 4294967296, traffic_limit_bytes: 1099511627776, expires_at: null, created_at: now, updated_at: now },
];

export const demoOutbounds: Outbound[] = [
  { id: "out_sg", name: "新加坡代理", tag: "sg-proxy", protocol: "vless", settings: { vnext: [{ address: "10.4.2.12", port: 443, users: [{ id: "c6b6f019-0523-43ab-980b-30a251bac363", encryption: "none" }] }] }, proxy_tag: "", kernel_support: ["xray"], status: "active", created_at: now, updated_at: now },
];

const demoTrafficDay = new Date().toLocaleDateString("sv-SE", { timeZone: "Asia/Shanghai" });
const demoTrafficLedger = [0, 1, 2, 6, 9, 10, 13, 18].map((offset) => ({
  day: new Date(Date.parse(demoTrafficDay) - offset * 86_400_000).toISOString().slice(0, 10),
  upload_bytes: 1546188226560 / (2 ** offset),
  download_bytes: 5690821996544 / (2 ** offset),
}));
const demoTrafficWeek = demoTrafficLedger.slice(0, 4);
export const demoOverview: Overview = { traffic_day: demoTrafficDay, traffic_week: demoTrafficWeek, machines_total: 3, machines_online: 2, machines_offline: 1, nodes_total: 4, nodes_published: 2, nodes_draft: 1, nodes_pending: 0, nodes_failed: 1, nodes_disabled: 0, admins_active: 1, users_active: 1284, friends_active: 28, traffic_today_bytes: 7237010223104, traffic_today_upload_bytes: 1546188226560, traffic_today_download_bytes: 5690821996544, node_traffic_ranking: [{ id: "nod_1042", name: "香港 VLESS 主入口", upload_bytes: 824633720832, download_bytes: 2748779069440, total_bytes: 3573412790272 }], user_traffic_ranking: [{ id: "usr_1001", name: "li.ming", upload_bytes: 5368709120, download_bytes: 7516192768, total_bytes: 12884901888 }] };

export const demoHistory: HistoricalData = {
  retention: { devices_days: 30, traffic_days: 90 },
  traffic: [{ day: now, upload_bytes: 1546188226560, download_bytes: 5690821996544 }],
  machine_metrics: [{ resource_id: "mch_hk01", resource_name: "香港边缘 01", sampled_at: now, metrics: { cpu_percent: 18.4, memory_percent: 42.1, load_1: 0.82 } }],
  node_metrics: [{ resource_id: "nod_1042", resource_name: "香港 VLESS 主入口", sampled_at: now, metrics: { connections: 126, upload_bytes: 824633720832, download_bytes: 2748779069440 } }],
  devices: [{ id: "dev_demo", user_id: "usr_1001", user_name: "li.ming", node_id: "nod_1042", node_name: "香港 VLESS 主入口", ip_address: "203.0.113.8", first_seen_at: now, last_seen_at: now, online: true }],
};

export const demoSettings: Record<string, Setting[]> = {
  site: [
    { key: "platform_name", value: "CPanel", sensitive: false, version: 1, updated_at: now },
    { key: "site_url", value: "https://panel.example.com", sensitive: false, version: 1, updated_at: now },
    { key: "timezone", value: "Asia/Shanghai", sensitive: false, version: 1, updated_at: now },
  ],
  agent: [
    { key: "heartbeat_seconds", value: 60, sensitive: false, version: 1, updated_at: now },
    { key: "offline_threshold_seconds", value: 180, sensitive: false, version: 1, updated_at: now },
  ],
  security: [{ key: "password_min_length", value: 8, sensitive: false, version: 1, updated_at: now }], node_defaults: [], certificate: [],
  subscription: [
    { key: "block_browser_access", value: true, sensitive: false, version: 1, updated_at: now },
    { key: "ua_whitelist", value: "Clash\nShadowrocket\nsing-box", sensitive: false, version: 1, updated_at: now },
  ],
  tgbot: [
    { key: "enabled", value: false, sensitive: false, version: 1, updated_at: now },
    { key: "admin_telegram_id", value: "123456789", sensitive: false, version: 1, updated_at: now },
    { key: "daily_report_enabled", value: true, sensitive: false, version: 1, updated_at: now },
    { key: "daily_report_time", value: "09:00", sensitive: false, version: 1, updated_at: now },
  ], retention: [],
};

export const demoSubscriptionAccess: SubscriptionAccessEvent[] = [
  { id: "sac_demo_01", user_id: "usr_1001", user_name: "li.ming", ip_address: "203.0.113.8", user_agent: "ClashMetaForAndroid/2.11.13.Meta", outcome: "allowed", status_code: 200, created_at: now },
  { id: "sac_demo_02", user_id: "usr_1001", user_name: "li.ming", ip_address: "203.0.113.8", user_agent: "ClashMetaForAndroid/2.11.13.Meta", outcome: "allowed", status_code: 200, created_at: new Date(Date.now() - 14_000).toISOString() },
  { id: "sac_demo_03", user_id: "usr_1001", user_name: "li.ming", ip_address: "203.0.113.8", user_agent: "ClashMetaForAndroid/2.11.13.Meta", outcome: "allowed", status_code: 200, created_at: new Date(Date.now() - 31_000).toISOString() },
  { id: "sac_demo_04", user_id: "usr_1002", user_name: "chen", ip_address: "198.51.100.24", user_agent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/18.5 Safari/605.1.15", outcome: "blocked", status_code: 404, created_at: "2026-07-31T06:31:00Z" },
];

export const demoUserAccessIPs: UserAccessIPAccount[] = [
  {
    user_id: "usr_1001", user_name: "li.ming", role: "user", status: "active", last_seen_at: now,
    addresses: [
      { ip_address: "203.0.113.8", first_seen_at: "2026-08-18T01:22:36Z", last_seen_at: now, last_node_id: "nod_1042", last_node_name: "香港 VLESS 主入口", location: { scope: "public", country_code: "CN", country: "中国", province: "浙江省", city: "绍兴", isp: "CHINATELECOM ZHEJIANG province HANGZHOU 5GC network", resolved_at: now } },
      { ip_address: "2001:db8:18::25", first_seen_at: "2026-08-17T08:14:09Z", last_seen_at: "2026-08-22T16:41:18Z", last_node_id: "nod_1088", last_node_name: "新加坡 AnyTLS" },
      { ip_address: "198.51.100.42", first_seen_at: "2026-08-10T03:07:51Z", last_seen_at: "2026-08-20T09:18:02Z", last_node_id: "nod_1042", last_node_name: "香港 VLESS 主入口" },
    ],
  },
  {
    user_id: "usr_1002", user_name: "chen", role: "friend", status: "active", last_seen_at: "2026-08-23T01:35:12Z",
    addresses: [
      { ip_address: "198.51.100.24", first_seen_at: "2026-08-21T04:16:33Z", last_seen_at: "2026-08-23T01:35:12Z", last_node_id: "nod_1088", last_node_name: "新加坡 AnyTLS" },
    ],
  },
];

export const demoAuditEvents = [
  { id: "aud_01", admin_id: "adm_demo", admin_name: "管理员", action: "node.publish", resource_type: "node", resource_id: "nod_1042", changes: { revision: 31 }, ip_address: "127.0.0.1", request_id: "req_demo_01", created_at: now },
  { id: "aud_02", admin_id: "adm_demo", admin_name: "管理员", action: "node.update", resource_type: "node", resource_id: "nod_1046", changes: { server_port: 8443 }, ip_address: "127.0.0.1", request_id: "req_demo_02", created_at: "2026-07-29T06:42:00Z" },
  { id: "aud_03", admin_id: "adm_demo", admin_name: "管理员", action: "admin.login", resource_type: "admin", resource_id: "adm_demo", changes: {}, ip_address: "127.0.0.1", request_id: "req_demo_03", created_at: "2026-07-29T06:31:00Z" },
];

function demoImpact(kind: string, id: string) {
  const groups = demoGroups.filter(g => g.id === id);
  const plan = demoPlans.find(p => p.id === id);
  const inheritedGroup = (u: User) => u.access_group_override_id ?? demoPlans.find(p => p.id === u.plan_id)?.access_group_id;
  const linked = (type: string, records: { id: string; name: string }[]) =>
    records.slice(0, 10).map(({id, name}) => ({kind: type, id, name, total: records.length}));
  if (kind === "plans") return [
    ...linked("users", demoUsers.filter(u => u.plan_id === id && u.status !== "archived")),
    ...linked("access-groups", demoGroups.filter(g => g.id === plan?.access_group_id)),
  ];
  return [
    ...linked("users", demoUsers.filter(u => u.status !== "archived" && inheritedGroup(u) === id)),
    ...linked("plans", demoPlans.filter(p => p.status !== "archived" && p.access_group_id === id)),
    ...linked("nodes", demoNodes.filter(n => n.status === "published" && groups.some(g => g.node_ids?.includes(n.id)))),
  ];
}

function demoAccountStatement(id: string) {
  const user = demoUsers.find(item => item.id === id);
  if (!user) throw new ApiError(404, {code: "NOT_FOUND", message: "账号不存在"});
  const pull = demoSubscriptionAccess.find(event => event.user_id === id);
  const connection = demoUserAccessIPs.find(record => record.user_id === id)?.addresses[0];
  const used = user.traffic_used_bytes;
  const upload = Math.floor(used / 4);
  const monthStart = demoTrafficDay.slice(0, 8) + "01";
  return {
    timezone: "Asia/Shanghai", strategy: demoPlans.find(p => p.id === user.plan_id)?.reset_strategy || "never",
    from: monthStart, until: demoTrafficDay, period_start: monthStart, used, month_total: used,
    local_upload: upload, local_download: used - upload, imported_upload: 0, imported_download: 0,
    last_pull: pull?.created_at ?? null, last_http: pull?.status_code ?? null,
    last_connection: connection?.last_seen_at ?? null, last_node: connection?.last_node_name || "",
    days: used ? [{day: demoTrafficDay, upload, download: used-upload, imported_upload: 0, imported_download: 0}] : [],
    has_more: false, cycles: [],
  };
}

export function demoResource(path: string): unknown {
	path = path.split("?", 1)[0];
  const [, kind, id, operation] = path.split("/");
  if (kind === "users" && operation === "statement") return demoAccountStatement(id);
  if ((kind === "access-groups" || kind === "plans") && operation === "impact") return demoImpact(kind, id);
  if (kind === "machines" && operation === "upgrade-history") return demoMachineUpgradeHistory(id);
  if (path === "/history/reconciliation") return {last_success: now, last_failure: null, changed: 0, skipped: 0, oldest_pending: null, last_error: ""};
  if (path === "/session") return demoSession;
  if (path === "/overview") {
    const nodes = demoNodes.filter(n => n.status !== "archived");
    const failed = (n: Node) => n.apply_status === "failed" && n.attempted_revision === n.current_revision;
    return { ...demoOverview, nodes_total: nodes.length,
      nodes_published: nodes.filter(n => n.status === "published").length,
      nodes_disabled: nodes.filter(n => n.status === "disabled").length,
      nodes_draft: nodes.filter(n => n.status === "draft" || (n.status === "published" && n.has_draft)).length,
      nodes_pending: nodes.filter(n => n.status === "published" && n.current_revision !== n.applied_revision && !failed(n)).length,
      nodes_failed: nodes.filter(n => n.status === "error" || (n.status === "published" && failed(n))).length,
    };
  }
  if (path === "/history") return demoHistory;
  if (path === "/machines") return demoMachines;
  if (path === "/nodes") return [...demoNodes];
  if (path.startsWith("/nodes/")) return demoNodes.find((item) => item.id === path.split("/")[2]);
  if (path === "/access-groups") return demoGroups;
  if (path === "/plans") return demoPlans;
  if (path === "/users") return demoUsers;
  if (kind === "users" && id && !operation) {
    const user = demoUsers.find(item => item.id === id && item.status !== "archived");
    if (!user) throw new ApiError(404, { code: "NOT_FOUND", message: "账号不存在" });
    return user;
  }
  if (path === "/route-policies") return demoRoutes;
  if (path === "/outbounds") return demoOutbounds;
  if (path === "/settings/subscription/access-log") return demoSubscriptionAccess;
  if (path === "/user-access-ips") return demoUserAccessIPs;
  if (path.startsWith("/settings/")) return demoSettings[path.split("/")[2]] ?? [];
  if (path === "/audit-events") return demoAuditEvents;
  return null;
}

// Demo records use the same optimistic edit contract as real resources.
for (const records of [demoMachines, demoNodes, demoGroups, demoPlans, demoUsers, demoRoutes, demoOutbounds]) {
  for (const record of records) record.config_version ??= 1;
}

export const demoPortalSession: PortalSession = {
  user: { id: "usr_1001", name: "li.ming", email: "li.ming@example.com", role: "user", status: "active" },
  csrf_token: "csrf_portal_demo",
  expires_at: new Date(Date.now() + 86_400_000).toISOString(),
  read_only: false,
};

export const demoPortalDashboard: PortalDashboard = {
  id: "usr_1001", name: "li.ming", role: "user", email: "li.ming@example.com", plan_name: "标准套餐", status: "active",
  traffic_used_bytes: 1_792_000_000, traffic_limit_bytes: 1_099_511_627_776, traffic_reset_at: "2026-09-01T00:00:00+08:00", expires_at: "2030-12-31T16:00:00Z",
  speed_limit_mbps: 0, device_limit: 0, subscription_url: "https://cpanel.example/ca/x/cps_demo_subscription_token",
  nodes: [
    { name: "Neburst-HK", entry_name: "香港入口", protocol: "vless", status: "online", uri: "vless://demo-user@hk.example.com:443?encryption=none&security=reality&type=tcp#Neburst-HK" },
    { name: "V.PS-JP", entry_name: "东京入口", protocol: "vless", status: "online", uri: "vless://demo-user@jp.example.com:443?encryption=none&security=reality&type=tcp#V.PS-JP" },
    { name: "BAGE-SG", entry_name: "新加坡入口", protocol: "shadowsocks", status: "online", uri: "ss://demo@sg.example.com:443#BAGE-SG" },
  ],
};

export function demoUserPage(users: User[], path: string) {
  const params = new URL(path, "https://example.invalid").searchParams;
  const page = Math.max(1, Number(params.get("page")) || 1);
  const pageSize = Math.min(100, Math.max(1, Number(params.get("page_size")) || 50));
  const search = (params.get("q") || "").toLowerCase();
  const roleCounts: Record<string, number> = { all: users.length, user: 0, friend: 0, admin: 0 };
  const now = Date.now();
  const matches = users.filter((user) => {
    roleCounts[user.role]++;
    if (params.get("role") && params.get("role") !== user.role) return false;
    if (params.get("status") && params.get("status") !== user.status) return false;
    if (params.get("plan") && params.get("plan") !== (user.plan_name || "未分配")) return false;
    if (params.get("condition") === "expiring") {
      const expiry = Date.parse(user.expires_at || "");
      if (!(expiry > now && expiry <= now + 7 * 86400000)) return false;
    }
    if (params.get("condition") === "exhausted" && !(user.traffic_limit_bytes > 0 && user.traffic_used_bytes >= user.traffic_limit_bytes)) return false;
    return Object.values(user).join("\n").toLowerCase().includes(search);
  });
  const offset = (page - 1) * pageSize;
  return { items: matches.slice(offset, offset + pageSize), total: matches.length, page, page_size: pageSize, has_more: offset + pageSize < matches.length, role_counts: roleCounts };
}

function demoDailyTraffic(path: string): DailyTrafficBreakdown {
  const query = new URLSearchParams(path.split("?")[1]);
  const day = query.get("day") ?? "";
  const byNode = query.get("dimension") === "node";
  const parent = query.get("parent");
  const page = Number(query.get("page")) || 1;
  const pageSize = Number(query.get("page_size")) || 15;
  const detailPage = Number(query.get("detail_page")) || 1;
  const sample = demoTrafficLedger.find((row) => row.day === day);
  const amounts = (upload: number, download: number): TrafficAmounts => ({
    upload_bytes: upload, download_bytes: download, total_bytes: upload + download,
  });
  const zero = amounts(0, 0);
  const chart = sample ? amounts(sample.upload_bytes, sample.download_bytes) : null;
  const users = demoUsers.slice(0, 2);
  const nodes = demoNodes.slice(0, 2);
  const pairs = chart ? [
    { user: users[0], node: nodes[0], ...amounts(chart.upload_bytes / 2, chart.download_bytes / 2) },
    { user: users[0], node: nodes[1], ...amounts(chart.upload_bytes / 4, chart.download_bytes / 4) },
    { user: users[1], node: nodes[0], ...amounts(chart.upload_bytes / 4, chart.download_bytes / 4) },
  ] : [];
  const groups = byNode ? nodes : users;
  const getGroup = (pair: typeof pairs[number]) => byNode ? pair.node : pair.user;
  const groupItems: DailyTrafficGroup[] = sample ? groups.map(({ id, name }) => {
    const matches = pairs.filter((pair) => getGroup(pair).id === id);
    const upload = matches.reduce((sum, pair) => sum + pair.upload_bytes, 0);
    const download = matches.reduce((sum, pair) => sum + pair.download_bytes, 0);
    return { id, name, ...amounts(upload, download), imported: zero };
  }).sort((a, b) => b.total_bytes - a.total_bytes) : [];
  const paginate = <T,>(items: T[], currentPage: number) => ({
    items: items.slice((currentPage - 1) * pageSize, currentPage * pageSize),
    page: currentPage, page_size: pageSize, total: items.length, has_more: currentPage * pageSize < items.length,
  });
  const result = paginate(groupItems, page);
  const details = result.items.some(({ id }) => id === parent) ? paginate(pairs
    .filter((pair) => getGroup(pair).id === parent)
    .map(({ user, node, ...usage }): TrafficRank => {
      const { id, name } = byNode ? user : node;
      return { id, name, ...usage };
    }).sort((a, b) => b.total_bytes - a.total_bytes), detailPage) : undefined;
  return { ...result, day, chart, dimension_total: chart ?? zero, imported: zero, details };
}

export async function demoRequest<T>(path: string, init: RequestInit): Promise<T> {
  await new Promise((resolve) => window.setTimeout(resolve, 120));
  const method = init.method ?? "GET";
  const cleanPath = path.split("?", 1)[0];
  if (/^\/machines\/[^/]+\/installation$/.test(cleanPath) && method === "POST") {
    const machineID = cleanPath.split("/")[2];
    return { command: `# 演示安装命令
corade-install --machine-id ${machineID} --control-url https://panel.example.invalid`, expires_at: new Date(Date.now() + 1_800_000).toISOString() } as T;
  }
  if (cleanPath.startsWith("/agent-upgrade-batches")) return demoFleet(cleanPath, init, demoMachines) as T;
  if (cleanPath === "/sessions" && method === "POST") return demoSession as T;
  if (cleanPath === "/sessions/current" && method === "DELETE") return { logged_out: true } as T;
  if (cleanPath === "/account/profile" && method === "PATCH") {
    const input = JSON.parse(String(init.body));
    demoSession.admin = { ...demoSession.admin, ...input };
    return demoSession.admin as T;
  }
	if (cleanPath === "/account/password" && method === "PATCH") return { password_updated: true, other_sessions_revoked: 0 } as T;
	if (cleanPath === "/settings/tgbot/test" && method === "POST") return { sent: true } as T;
	if (cleanPath === "/user-access-ips/location" && method === "POST") {
		const input = JSON.parse(String(init.body));
		return { ip_address: input.ip_address, cached: false, location: { scope: "public", country_code: "CN", country: "中国", province: "广东省", city: "深圳", isp: "中国电信", resolved_at: new Date().toISOString() } } as T;
	}
	if (cleanPath.startsWith("/users/") && cleanPath.endsWith("/portal") && method === "POST") return { grant: "demo-portal-grant", expires_at: new Date(Date.now() + 90_000).toISOString() } as T;
  const revisionMatch = cleanPath.match(/^\/nodes\/([^/]+)\/(revisions|restore)$/);
  if (revisionMatch) {
    const index = demoNodes.findIndex((node) => node.id === decodeURIComponent(revisionMatch[1]));
    if (index < 0) throw new ApiError(404, { code: "NOT_FOUND", message: "节点不存在" });
    const node = demoNodes[index];
    if (method === "GET" && revisionMatch[2] === "revisions") return demoNodeRevisions(node) as T;
    if (method === "POST" && revisionMatch[2] === "restore") {
      if (new Headers(init.headers).get("If-Match") !== `"${node.config_version}"`) throw new ApiError(409, { code: "CONFIG_VERSION_CONFLICT", message: "配置已被修改，请重新加载后再恢复" });
      const restored = restoreDemoNodeRevision(node, Number(JSON.parse(String(init.body)).revision));
      if (!restored) throw new ApiError(409, { code: "NODE_REVISION_INCOMPLETE", message: "此版本缺少完整快照，只能查看" });
      demoNodes[index] = restored;
      return restored as T;
    }
  }
	if (method === "GET") {
		if (cleanPath === "/overview/traffic") return demoDailyTraffic(path) as T;
		if (cleanPath === "/overview/traffic/week") {
			const endDay = new URLSearchParams(path.split("?")[1]).get("end_day") ?? "";
			const startDay = new Date(Date.parse(endDay) - 6 * 86_400_000).toISOString().slice(0, 10);
			return demoTrafficLedger.filter(({ day }) => day >= startDay && day <= endDay) as T;
		}
		if (cleanPath === "/users" && path.includes("?")) return demoUserPage(demoUsers,path) as T;
		const viewMatch = path.match(/^\/history\?view=(traffic|machines|nodes|devices)/);
		if (viewMatch) {
			const history = demoResource("/history") as { traffic?: unknown[]; machine_metrics?: unknown[]; node_metrics?: unknown[]; devices?: unknown[] };
			const source = viewMatch[1] === "traffic" ? history.traffic : viewMatch[1] === "machines" ? history.machine_metrics : viewMatch[1] === "nodes" ? history.node_metrics : history.devices;
			const items = Array.isArray(source) ? source : [];
			return { view: viewMatch[1], items, page: 1, page_size: items.length || 50, total: items.length, has_more: false } as T;
		}
		return demoResource(cleanPath) as T;
	}
  if (cleanPath === "/nodes" && method === "POST") {
    const input = JSON.parse(String(init.body));
    const item = { ...demoNodes[0], ...input, id: `nod_demo_${Date.now()}`, agent_id: Date.now() % 100000, machine_name: "演示服务器", status: "draft", current_revision: 0, applied_revision: 0, config_version: 1, has_draft: false, apply_status: "", apply_stage: "", last_error: "" };
    demoNodes.unshift(item);
    return item as T;
  }
  if (cleanPath.startsWith("/nodes/") && method === "PATCH") {
    const id = cleanPath.split("/")[2];
    const index = demoNodes.findIndex((item) => item.id === id);
    if (index < 0) throw new ApiError(404, { code: "NOT_FOUND", message: "节点不存在" });
    demoNodeRevisions(demoNodes[index]);
    const input = JSON.parse(String(init.body));
    demoNodes[index] = { ...demoNodes[index], ...input, status: input.status ?? (demoNodes[index].status === "published" ? "published" : "draft"), has_draft: !input.status, config_version: (demoNodes[index].config_version ?? 1) + 1, updated_at: new Date().toISOString() };
    return demoNodes[index] as T;
  }
  if ((cleanPath.endsWith("/publish") || cleanPath.endsWith("/retry-apply")) && method === "POST") {
    const id = cleanPath.split("/")[2];
    const item = demoNodes.find((node) => node.id === id);
    if (!item) throw new ApiError(404, { code: "NOT_FOUND", message: "节点不存在" });
    const retry = cleanPath.endsWith("/retry-apply");
    const revision = item.current_revision;
    if (retry && (item.status !== "published" || item.apply_status !== "failed" || item.attempted_revision !== revision || JSON.parse(String(init.body)).revision !== revision)) {
      throw new ApiError(409, { code: "EDIT_VERSION_CONFLICT", message: "请刷新并检查最新应用状态" });
    }
    if (!retry && item.status === "published" && !item.has_draft) return item as T;
    demoNodeRevisions(item);
    item.status = "published";
    item.current_revision += 1;
    item.config_version = (item.config_version ?? 1) + 1;
    if (!retry) item.has_draft = false;
    item.apply_status = ""; item.apply_stage = ""; item.last_error = "";
    item.updated_at = new Date().toISOString();
    recordDemoNodeRevision(item, retry ? revision : undefined);
    return item as T;
  }
  const resource = cleanPath.split("/")[1];
  const input = init.body ? JSON.parse(String(init.body)) : {};
  return { ...input, id: `${resource}_${Date.now()}`, status: "active", created_at: new Date().toISOString(), updated_at: new Date().toISOString() } as T;
}
