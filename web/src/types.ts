export type StatusTone = "success" | "warning" | "danger" | "info" | "neutral";

export interface Admin {
  id: string;
  email: string;
  name: string;
  status: string;
}

export interface Session {
  admin: Admin;
  csrf_token: string;
  expires_at?: string;
}

export type FleetStatus = "waiting_online" | "queued" | "dispatched" | "acknowledged" | "succeeded" | "already_current" | "failed" | "timed_out";
export interface FleetItem {
  machine_id: string;
  machine_name: string;
  agent_version: string;
  status: FleetStatus;
  task_id?: string;
  error?: string;
  updated_at: string;
}
export interface FleetBatch {
  id: string;
  target_version: string;
  created_at: string;
  items: FleetItem[];
}
export interface MachineUpgradeRecord {
  target: string;
  status: FleetStatus;
  updated: string;
  error: string;
  agent_version?: string;
  task_id?: string;
  previous?: boolean;
}

export interface Machine {
  config_version?: number;
  id: string;
  name: string;
  region: string;
  host: string;
  labels: Record<string, string>;
  notes?: string;
  status: string;
  agent_version: string;
  latest_agent_version: string;
  agent_ahead_of_release?: boolean;
  kernel_type: string;
  last_heartbeat_at: string | null;
  metrics: {
    cpu?: number;
    mem?: { total?: number; used?: number };
    disk?: { total?: number; used?: number };
    [key: string]: unknown;
  };
  metrics_sampled_at: string | null;
  agent_upgrade_task_id?: string;
  agent_upgrade_requested_at?: string | null;
  agent_upgrade_dispatched_at?: string | null;
  agent_upgrade_target_version?: string;
  agent_upgrade_status?: "queued" | "dispatched" | "acknowledged" | "succeeded" | "failed" | "timed_out" | "";
  agent_upgrade_acknowledged_at?: string | null;
  agent_upgrade_completed_at?: string | null;
  agent_upgrade_failed_at?: string | null;
  agent_upgrade_error?: string;
  agent_protocol?: "legacy" | "v2";
  agent_v2_last_seen_at?: string | null;
  node_count: number;
  created_at: string;
  updated_at: string;
}

export interface Node {
  config_version?: number;
  has_draft?: boolean;
  restored_from_revision?: number;
  received_revision?: number;
  attempted_revision?: number;
  apply_status?: "received" | "applied" | "failed" | "";
  apply_stage?: string;
  id: string;
  agent_id: number;
  machine_id: string;
  machine_name: string;
  route_policy_id: string | null;
  admin_route_policy_id?: string | null;
  member_route_policy_id?: string | null;
  name: string;
  protocol: string;
  listen_ip: string;
  server_port: number;
  kernel_type: string;
  config: Record<string, unknown>;
  status: string;
  current_revision: number;
  applied_revision: number;
  last_report_at: string | null;
  last_error?: string;
  created_at: string;
  updated_at: string;
  endpoints: NodeEndpoint[];
}

export interface NodeEndpoint {
  id?: string;
  name: string;
  host: string;
  port: number;
  status: "active" | "disabled";
  access_scope: "default" | "admin";
  sort_order: number;
}

export interface AccessGroup {
  config_version?: number;
  id: string;
  name: string;
  status: string;
  notes?: string;
  node_count: number;
  user_count: number;
  node_ids: string[];
  created_at: string;
  updated_at: string;
}

export interface Plan {
  config_version?: number;
  id: string;
  access_group_id: string;
  access_group_name: string;
  name: string;
  status: string;
  traffic_limit_bytes: number;
  speed_limit_mbps: number;
  device_limit: number;
  reset_strategy: "calendar_month" | "never";
  default_valid_days: number;
  notes?: string;
  user_count: number;
  created_at: string;
  updated_at: string;
}

export interface User {
  config_version?: number;
  access_group_override_id?: string | null;
  id: string;
  agent_id: number;
  role: "admin" | "user" | "friend";
  plan_id: string | null;
  plan_name: string | null;
  name: string;
  email: string | null;
  uuid: string;
  subscription_token_prefix: string;
  subscription_available: boolean;
	portal_login: string;
	portal_enabled: boolean;
  status: string;
  traffic_used_bytes: number;
  traffic_limit_bytes: number;
  expires_at: string | null;
  notes?: string;
  created_at: string;
  updated_at: string;
}

export interface PortalSession {
	user: {
		id: string;
		name: string;
		email: string | null;
		role: "admin" | "user" | "friend";
		status: string;
	};
	csrf_token: string;
	expires_at: string;
	read_only: boolean;
	delegated_by_name?: string;
}

export interface PortalNode {
	name: string;
	entry_name: string;
	protocol: string;
	status: "online" | "offline";
	uri?: string;
	error?: string;
}

export interface PortalDashboard {
  access_unavailable_reason?: string;
	id: string;
	name: string;
	role: "admin" | "user" | "friend";
	email: string | null;
	plan_name: string | null;
	status: string;
	traffic_used_bytes: number;
	traffic_limit_bytes: number;
	traffic_reset_at: string | null;
	expires_at: string | null;
	speed_limit_mbps: number;
	device_limit: number;
	subscription_url: string;
	nodes: PortalNode[];
}

export interface RoutePolicy {
  config_version?: number;
  id: string;
  name: string;
  status: string;
  scope?: "default" | "admin" | "member";
  current_revision: number;
  default_outbound_tag?: string;
  rules: RoutePolicyRule[];
  notes?: string;
  node_count: number;
  created_at: string;
  updated_at: string;
}

export interface RoutePolicyRule {
  name?: string;
  disabled?: boolean;
  match: {
    domains?: string[];
    domain_suffixes?: string[];
    domain_regexes?: string[];
    geo_ips?: string[];
    ip_cidrs?: string[];
    ports?: string[];
    networks?: string[];
    source_cidrs?: string[];
    source_ports?: string[];
  };
  action: {
    type: "direct" | "block" | "route";
    target?: string;
  };
}

export interface Outbound {
  config_version?: number;
  id: string;
  name: string;
  tag: string;
  protocol: string;
  settings: Record<string, unknown>;
  proxy_tag: string;
  kernel_support: string[];
  status: string;
  created_at: string;
  updated_at: string;
}

export interface Overview {
  traffic_day?: string;
  traffic_week?: DailyTraffic[];
  machines_total: number;
  machines_online: number;
  machines_offline: number;
  nodes_total: number;
  nodes_published: number;
  nodes_draft: number;
  nodes_pending: number;
  nodes_failed: number;
  nodes_disabled: number;
  admins_active: number;
  users_active: number;
  friends_active: number;
  traffic_today_bytes: number;
  traffic_today_upload_bytes: number;
  traffic_today_download_bytes: number;
  node_traffic_ranking: TrafficRank[];
  user_traffic_ranking: TrafficRank[];
}

export interface TrafficRank extends TrafficAmounts {
  id: string;
  name: string;
}

export interface TrafficAmounts {
  upload_bytes: number;
  download_bytes: number;
  total_bytes: number;
}

export type TrafficDimension = "user" | "node";

export interface DailyTrafficGroup extends TrafficRank {
  imported: TrafficAmounts;
}

export interface DailyTrafficBreakdown extends PageResult<DailyTrafficGroup> {
  day: string;
  chart: TrafficAmounts | null;
  dimension_total: TrafficAmounts;
  imported: TrafficAmounts;
  details?: PageResult<TrafficRank>;
}

export interface HistoricalData {
  retention: {
    devices_days: number;
    traffic_days: number;
  };
  traffic: DailyTraffic[];
  machine_metrics: MetricSample[];
  node_metrics: MetricSample[];
  devices: DeviceHistory[];
}

export interface DailyTraffic {
  day: string;
  upload_bytes: number;
  download_bytes: number;
}

export interface MetricSample {
  resource_id: string;
  resource_name: string;
  sampled_at: string;
  metrics: Record<string, unknown>;
}

export interface DeviceHistory {
  id: string;
  user_id: string;
  user_name: string;
  node_id: string;
  node_name: string;
  ip_address: string;
  first_seen_at: string;
  last_seen_at: string;
  online: boolean;
}

export interface UserAccessIPAddress {
  ip_address: string;
  first_seen_at: string;
  last_seen_at: string;
  last_node_id: string | null;
  last_node_name: string;
  location?: UserAccessIPLocation | null;
}

export interface UserAccessIPLocation {
  scope: "public" | "private";
  country_code: string;
  country: string;
  province: string;
  city: string;
  isp: string;
  resolved_at: string;
}

export interface UserAccessIPLocationResult {
  ip_address: string;
  location: UserAccessIPLocation;
  cached: boolean;
}

export interface UserAccessIPAccount {
  user_id: string;
  user_name: string;
  role: "admin" | "user" | "friend";
  status: string;
  last_seen_at: string;
  addresses: UserAccessIPAddress[];
}

export interface Setting {
  key: string;
  value: unknown;
  sensitive: boolean;
  version: number;
  updated_at: string;
}

export interface SubscriptionAccessEvent {
  id: string;
  user_id: string | null;
  user_name: string;
  ip_address: string;
  user_agent: string;
  outcome: "allowed" | "blocked" | "not_found" | "failed";
  status_code: number;
  created_at: string;
}

export interface ApiErrorBody {
  code: string;
  message: string;
  fields?: Record<string, string>;
}

export interface Envelope<T> {
  data: T;
  meta: { request_id: string; config_version?: number };
  error: ApiErrorBody | null;
}

export interface PageResult<T> {
  items: T[];
  page: number;
  page_size: number;
  total: number;
  has_more: boolean;
}
