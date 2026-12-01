import { ReconciliationStatus } from "../components/ResourceOperations";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { ChevronDown, ChevronUp, Globe, Database, Server, Network, FileKey2, Eye, EyeOff, KeyRound, LockKeyhole, RefreshCw, Save, ScrollText, Send, ShieldCheck, UserRound } from "lucide-react";
import { useSearchParams } from "wouter";
import { ApiError, api } from "../api";
import { Button, EmptyState, Field, PageHeader, Pagination, RequestFailure, TableSkeleton, formatPreciseDate, useToast } from "../components/ui";
import "../editor-layout.css";
import { ConfigSummary, type SummaryGroup } from "../components/ConfigSummary";
import { VersionConflict } from "../components/VersionConflict";
import { useUnsavedChanges } from "../components/AdminNavigation";
import { sameFormValues } from "../resourceModel";
import { ResourceListNote } from "../components/ResourceList";
import { usePagedResource, useResource } from "../hooks";
import type { Admin, Setting, SubscriptionAccessEvent } from "../types";

type SettingField = { key: string; label: string; type?: "text" | "number" | "select" | "password" | "textarea" | "toggle" | "time"; helper?: string; sensitive?: boolean; generate?: boolean; options?: { value: string; label: string }[]; defaultValue?: string; min?: number; max?: number };
type SettingSection = { id: string; label: string; description: string; fields?: SettingField[] };

const subscriptionSection: SettingSection = { id: "subscription", label: "订阅设置", description: "Clash Meta 输出、浏览器拦截和拉取记录", fields: [{ key: "base_url", label: "订阅基础地址" }, { key: "cache_seconds", label: "缓存时间（秒）", type: "number", defaultValue: "60" }, { key: "format", label: "输出格式", type: "select", options: [{ value: "clash-meta", label: "Clash Meta" }], defaultValue: "clash-meta" }, { key: "block_browser_access", label: "拦截常规浏览器", type: "toggle", defaultValue: "false" }, { key: "ua_whitelist", label: "UA 白名单", type: "textarea", helper: "每行一个 UA 关键字，不区分大小写" }] };

const sections: SettingSection[] = [
  { id: "account", label: "管理员账户", description: "登录资料、邮箱和密码" },
  { id: "site", label: "站点", description: "平台名称、外部地址、语言和时区", fields: [{ key: "platform_name", label: "平台名称", defaultValue: "CPanel" }, { key: "site_url", label: "站点 URL", helper: "用于生成 Agent 和订阅地址" }, { key: "timezone", label: "时区", defaultValue: "Asia/Shanghai" }, { key: "default_language", label: "默认语言", type: "select", options: [{ value: "zh-CN", label: "简体中文" }, { value: "en", label: "English" }], defaultValue: "zh-CN" }, { key: "footer_text", label: "页脚文本", type: "textarea" }] },
  { id: "agent", label: "Agent 接入", description: "Corade 通讯密钥、心跳与同步参数", fields: [{ key: "external_url", label: "外部控制地址", defaultValue: window.location.origin }, { key: "communication_key", label: "统一通讯密钥", type: "password", sensitive: true, generate: true, helper: "仅供仍需兼容的旧协议使用；V2 安装改为自动签发机器独立、30 分钟有效的一次性凭据" }, { key: "heartbeat_seconds", label: "心跳间隔（秒）", type: "number", defaultValue: "60" }, { key: "offline_threshold_seconds", label: "离线阈值（秒）", type: "number", defaultValue: "180" }, { key: "fallback_pull_seconds", label: "REST 兜底间隔（秒）", type: "number", defaultValue: "60" }, { key: "max_message_bytes", label: "最大消息大小（字节）", type: "number", defaultValue: "2097152" }, { key: "allow_legacy_protocol", label: "允许旧通讯", type: "toggle", defaultValue: "false", helper: "关闭前必须所有未归档服务器都显示 V2 加密；关闭后旧 Agent 将返回 404" }] },
  { id: "security", label: "安全", description: "管理员会话和登录保护", fields: [{ key: "session_ttl_minutes", label: "会话有效期（分钟）", type: "number", defaultValue: "720" }, { key: "password_min_length", label: "密码最小长度", type: "number", defaultValue: "8", min: 8, max: 128 }, { key: "max_login_failures", label: "登录失败锁定次数", type: "number", defaultValue: "8", min: 3, max: 100, helper: "同一来源与账号连续失败达到此次数后，锁定 15 分钟" }, { key: "trusted_proxy_cidrs", label: "可信代理 CIDR", type: "textarea", helper: "每行一个 CIDR" }] },
  { id: "node_defaults", label: "节点默认值", description: "新建节点时使用的内核、监听与上报参数", fields: [{ key: "default_kernel", label: "默认内核", type: "select", options: [{ value: "xray", label: "Xray" }, { value: "singbox", label: "sing-box" }], defaultValue: "xray" }, { key: "listen_ip", label: "默认监听地址", defaultValue: "0.0.0.0" }, { key: "telemetry_seconds", label: "遥测上报间隔（秒）", type: "number", defaultValue: "60" }, { key: "certificate_mode", label: "证书模式", type: "select", options: [{ value: "manual", label: "手动配置" }, { value: "acme", label: "ACME 自动申请" }], defaultValue: "manual" }] },
  { id: "certificate", label: "证书与 DNS", description: "ACME 账号和 DNS Provider 凭据", fields: [{ key: "acme_email", label: "ACME 邮箱" }, { key: "dns_provider", label: "DNS Provider" }, { key: "dns_api_token", label: "DNS API Token", type: "password", sensitive: true, helper: "保存后不再显示明文" }, { key: "http01_port", label: "HTTP-01 端口", type: "number", defaultValue: "80" }] },
  { id: "tgbot", label: "TG Bot", description: "管理员查询与昨日流量排行推送", fields: [{ key: "enabled", label: "启用 TG Bot", type: "toggle", defaultValue: "false", helper: "启用后通过长轮询接收命令，不需要配置 Webhook" }, { key: "bot_token", label: "BotFather 密钥", type: "password", sensitive: true, helper: "填写 @BotFather 提供的完整密钥，保存后不再显示明文" }, { key: "admin_telegram_id", label: "管理员 Telegram ID", helper: "先私聊 Bot 发送 /id，再将返回的数字填写到这里" }, { key: "daily_report_enabled", label: "推送昨日排行榜", type: "toggle", defaultValue: "true" }, { key: "daily_report_time", label: "日报推送时间", type: "time", defaultValue: "09:00", helper: "使用站点设置中的时区；内容包含昨日上传、下载及节点和用户 Top 5" }] },
  { id: "retention", label: "数据保留", description: "在线设备、流量和审计日志保留时间；服务器与节点指标仅保留最新值", fields: [{ key: "devices_days", label: "在线设备保留天数", type: "number", defaultValue: "30" }, { key: "traffic_days", label: "流量明细保留天数", type: "number", defaultValue: "90" }, { key: "audit_days", label: "审计日志保留天数", type: "number", defaultValue: "180" }, { key: "subscription_access_days", label: "订阅拉取记录保留天数", type: "number", defaultValue: "30" }] },
];

// Review only administrative display fields. Signed URLs and credentials never enter the summary.
const reviewFields: Record<string, string[]> = {
  site: ["platform_name", "site_url", "timezone", "default_language"],
  agent: ["external_url", "communication_key", "heartbeat_seconds", "offline_threshold_seconds", "fallback_pull_seconds", "max_message_bytes", "allow_legacy_protocol"],
  security: ["session_ttl_minutes", "password_min_length", "max_login_failures", "trusted_proxy_cidrs"],
  node_defaults: ["default_kernel", "listen_ip", "telemetry_seconds", "certificate_mode"],
  certificate: ["acme_email", "dns_provider", "dns_api_token", "http01_port"],
  tgbot: ["enabled", "bot_token", "daily_report_enabled", "daily_report_time"],
  retention: ["devices_days", "traffic_days", "audit_days", "subscription_access_days"],
};

function settingReview(section: SettingSection, values: Record<string, string>): SummaryGroup[] {
  const rows: [string, string][] = [];
  for (const field of section.fields ?? []) {
    if (!reviewFields[section.id]?.includes(field.key)) continue;
    const value = values[field.key] || "";
    let display = value;
    if (field.sensitive) display = value ? "保存时更新" : "保持原设置";
    else if (field.type === "toggle") display = value === "true" ? "启用" : "关闭";
    else if (field.type === "select") display = field.options?.find((option) => option.value === value)?.label || value;
    else if (field.type === "textarea") display = `${value.split(/\r?\n/).filter((line) => line.trim()).length} 项`;
    else if (value && (field.key === "site_url" || field.key === "external_url")) {
      try {
        const url = new URL(value);
        display = ["http:", "https:"].includes(url.protocol) ? url.origin : "请核对地址";
      } catch { display = "请核对地址"; }
    }
    rows.push([field.label, display]);
  }
  return [{ title: section.label, rows }];
}

export function SettingsPage({ admin, onAdminChange }: { admin: Admin; onAdminChange: (admin: Admin) => void }) {
  const [params, setParams] = useSearchParams();
  const active = sections.some((item) => item.id === params.get("section")) ? params.get("section")! : "account";
  // Keep visited forms mounted so switching sections preserves drafts and pending saves.
  const [visited, setVisited] = useState<string[]>([active]);
  useEffect(() => {
    setVisited((previous) => previous.includes(active) ? previous : [...previous, active]);
  }, [active]);
  const setActive = (value: string) => setParams((current) => { const next = new URLSearchParams(current); next.set("section", value); return next; }, { replace: true });
  const icons = [UserRound, Globe, Server, ShieldCheck, Network, FileKey2, Send, Database];
  return <div className="page resource-page operations-page admin-settings settings-review">
    <PageHeader title="系统设置" description="维护管理员账户、站点与运行参数" />
    <div className="settings-layout">
      <nav className="settings-nav" aria-label="设置分区">
        <label className="settings-section-picker">设置分区
          <select name="settings-section" value={active} onChange={(event) => setActive(event.target.value)}>
            {sections.map((item) => <option value={item.id} key={item.id}>{item.label}</option>)}
          </select>
        </label>
        {sections.map((item, index) => {
          const Icon = icons[index];
          return <button type="button" key={item.id} aria-pressed={item.id === active}
            className={item.id === active ? "active" : ""} onClick={() => setActive(item.id)}>
            <Icon size={16} aria-hidden="true" /><strong>{item.label}</strong>
          </button>;
        })}
        <p className="settings-context">修改配置后，请保存当前分区。切换分类会保留未保存的输入。</p>
      </nav>
      <div className="settings-panels">
        {sections.filter((section) => section.id === active || visited.includes(section.id)).map((section) =>
          <section className="settings-content" key={section.id} hidden={section.id !== active}>
            <header>
              <div><h2>{section.label}</h2><p>{section.description}</p></div>
              {section.fields?.some((field) => field.sensitive) &&
                <span className="security-note"><KeyRound size={15} aria-hidden="true" />敏感值加密存储</span>}
            </header>
            {section.id === "account"
              ? <AccountSettings admin={admin} onAdminChange={onAdminChange} review={section.id === active} />
              : <SystemSettingForm section={section} review={section.id === active} />}
            {section.id === "retention" && active === section.id && <ReconciliationStatus />}
          </section>)}
      </div>
    </div>
    <ResourceListNote>所有变更都会记录到审计日志，敏感值留空时保留原值。</ResourceListNote>
  </div>;
}

export function SubscriptionPage() {
  const [expanded, setExpanded] = useState(() => !window.matchMedia("(max-width: 700px)").matches);
  return <div className="page resource-page operations-page admin-subscription"><PageHeader title="订阅" description="管理订阅输出、访问策略与客户端拉取记录" /><div className="operation-stack"><section className="settings-content"><header><div><h2>{subscriptionSection.label}</h2><p>{subscriptionSection.description}</p></div><Button type="button" aria-expanded={expanded} aria-controls="subscription-settings" onClick={() => setExpanded((value) => !value)}>{expanded ? <ChevronUp size={15} /> : <ChevronDown size={15} />}{expanded ? "收起设置" : "展开设置"}</Button></header><div id="subscription-settings" hidden={!expanded}><SystemSettingForm section={subscriptionSection} /></div></section><SubscriptionAccessLog /></div></div>;
}

function focusInvalidSetting(form: HTMLFormElement) {
  requestAnimationFrame(() => {
    if (form.isConnected && !form.closest("[hidden]")) {
      form.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus();
    }
  });
}

function AccountSettings({ admin, onAdminChange, review }: { admin: Admin; onAdminChange: (admin: Admin) => void; review: boolean }) {
  const { data: securitySettings } = useResource<Setting[]>("/settings/security", []);
  const [profile, setProfile] = useState({ name: admin.name, email: admin.email });
  const [password, setPassword] = useState({ current_password: "", new_password: "", confirm_password: "" });
  const [profileErrors, setProfileErrors] = useState<Record<string, string>>({});
  const [passwordErrors, setPasswordErrors] = useState<Record<string, string>>({});
  const [profileSaving, setProfileSaving] = useState(false);
  const [passwordSaving, setPasswordSaving] = useState(false);
  const [showPassword, setShowPassword] = useState(false);
  const toast = useToast();
  const locks = useRef(new Set<string>());
  useUnsavedChanges(profile.name !== admin.name || profile.email !== admin.email || Object.values(password).some(Boolean), profileSaving || passwordSaving);
  const configuredMinimum = Number(securitySettings.find((item) => item.key === "password_min_length")?.value ?? 8);
  const passwordMinimum = Number.isInteger(configuredMinimum) && configuredMinimum >= 8 ? configuredMinimum : 8;
  useEffect(() => setProfile({ name: admin.name, email: admin.email }), [admin.email, admin.name]);

  async function saveProfile(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    if (locks.current.has("profile")) return;
    const errors: Record<string, string> = {};
    if (!profile.name.trim()) errors.name = "请填写管理员名称";
    if (!/^\S+@\S+\.\S+$/.test(profile.email.trim())) errors.email = "请填写有效的管理员邮箱";
    setProfileErrors(errors);
    if (Object.keys(errors).length) { focusInvalidSetting(form); return; }
    locks.current.add("profile"); setProfileSaving(true);
    try {
      const updated = await api.patch<Admin>("/account/profile", { name: profile.name.trim(), email: profile.email.trim() });
      onAdminChange(updated);
      toast("管理员资料已保存");
    } catch (reason) {
      if (reason instanceof ApiError) { setProfileErrors(reason.fields); focusInvalidSetting(form); }
      toast(reason instanceof ApiError ? reason.message : "管理员资料保存失败", "error");
    } finally { locks.current.delete("profile"); setProfileSaving(false); }
  }

  async function savePassword(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    if (locks.current.has("password")) return;
    const errors: Record<string, string> = {};
    if (!password.current_password) errors.current_password = "请输入当前密码";
    if (Array.from(password.new_password).length < passwordMinimum) errors.new_password = `新密码至少需要 ${passwordMinimum} 个字符`;
    if (password.new_password !== password.confirm_password) errors.confirm_password = "两次输入的新密码不一致";
    setPasswordErrors(errors);
    if (Object.keys(errors).length) { focusInvalidSetting(form); return; }
    locks.current.add("password"); setPasswordSaving(true);
    try {
      await api.patch("/account/password", password);
      setPassword({ current_password: "", new_password: "", confirm_password: "" });
      toast("密码已更新，其他管理会话已退出");
    } catch (reason) {
      if (reason instanceof ApiError) { setPasswordErrors(reason.fields); focusInvalidSetting(form); }
      toast(reason instanceof ApiError ? reason.message : "密码修改失败", "error");
    } finally { locks.current.delete("password"); setPasswordSaving(false); }
  }

  function updateProfile(key: keyof typeof profile, value: string) {
    setProfile((current) => ({ ...current, [key]: value }));
    setProfileErrors((current) => ({ ...current, [key]: "" }));
  }

  function updatePassword(key: keyof typeof password, value: string) {
    setPassword((current) => ({ ...current, [key]: value }));
    setPasswordErrors((current) => ({ ...current, [key]: "" }));
  }

  const passwordType = showPassword ? "text" : "password";
  return <>
    <div className="account-settings">
      <form className="settings-form account-form" onSubmit={saveProfile}>
        <fieldset disabled={profileSaving} className="settings-fields">
          <div className="account-form__heading"><UserRound size={18} /><div><h3>账户资料</h3><p>用于登录后台、管理员菜单和审计记录。</p></div></div>
          <Field label="管理员名称" required error={profileErrors.name}>
            <input name="name" value={profile.name} onChange={(event) => updateProfile("name", event.target.value)} autoComplete="name" />
          </Field>
          <Field label="登录邮箱" required error={profileErrors.email}>
            <input type="email" name="email" autoCapitalize="none" spellCheck={false} value={profile.email} onChange={(event) => updateProfile("email", event.target.value)} autoComplete="username" />
          </Field>
          <footer><span><ShieldCheck size={15} />修改会写入管理员审计日志</span><Button type="submit" variant="primary" loading={profileSaving}><Save size={16} />保存账户资料</Button></footer>
        </fieldset>
      </form>
      <form className="settings-form account-form account-form--password" onSubmit={savePassword}>
        <fieldset disabled={passwordSaving} className="settings-fields">
          <div className="account-form__heading"><LockKeyhole size={18} /><div><h3>修改密码</h3><p>修改前必须验证当前密码，新密码至少 {passwordMinimum} 个字符。</p></div><button type="button" className="icon-button account-password-toggle" aria-label={showPassword ? "隐藏密码" : "显示密码"} title={showPassword ? "隐藏密码" : "显示密码"} onClick={() => setShowPassword((value) => !value)}>{showPassword ? <EyeOff size={17} /> : <Eye size={17} />}</button></div>
          <Field label="当前密码" required error={passwordErrors.current_password}>
            <input name="current_password" type={passwordType} autoComplete="current-password" value={password.current_password} onChange={(event) => updatePassword("current_password", event.target.value)} />
          </Field>
          <Field label="新密码" required error={passwordErrors.new_password}>
            <input name="new_password" type={passwordType} minLength={passwordMinimum} autoComplete="new-password" value={password.new_password} onChange={(event) => updatePassword("new_password", event.target.value)} />
          </Field>
          <Field label="确认新密码" required error={passwordErrors.confirm_password}>
            <input name="confirm_password" type={passwordType} minLength={passwordMinimum} autoComplete="new-password" value={password.confirm_password} onChange={(event) => updatePassword("confirm_password", event.target.value)} />
          </Field>
          <footer><span><ShieldCheck size={15} />保存后当前设备保持登录，其他会话将退出</span><Button type="submit" variant="primary" loading={passwordSaving}><KeyRound size={16} />更新密码</Button></footer>
        </fieldset>
      </form>
    </div>
    {review && <ConfigSummary groups={[{ title: "登录身份", rows: [["管理员名称", profile.name], ["登录邮箱", profile.email]] },
      { title: "密码保护", rows: [["长度要求", `至少 ${passwordMinimum} 个字符`], ["密码修改", password.new_password ? "待提交" : "未修改"]] }]} />}
  </>;
}

function SystemSettingForm({ section, review = false }: { section: SettingSection; review?: boolean }) {
  const fields = section.fields ?? [];
  const { data, loading, error, reload, configVersion } = useResource<Setting[]>(`/settings/${section.id}`, [], 0, true);
  const initial = useMemo(() => {
    const stored = new Map(data.map((item) => [item.key, item.value]));
    return Object.fromEntries(fields.map((field) => {
      const value = stored.has(field.key) ? String(stored.get(field.key) ?? "") : field.defaultValue ?? "";
      return [field.key, field.sensitive ? "" : value];
    }));
  }, [data, fields]);
  const [draft, setDraft] = useState<Record<string, string> | null>(null);
  const values = draft ?? initial;
  const [discardAfterReload, setDiscardAfterReload] = useState(false);
  useLayoutEffect(() => {
    if (discardAfterReload && !loading && !error) {
      setDraft(null);
      setDiscardAfterReload(false);
    }
  }, [discardAfterReload, loading, error]);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [saveError, setSaveError] = useState("");
  const [saveFailure, setSaveFailure] = useState<unknown>(null);
  const locks = useRef(new Set<string>());
  const dirty = !sameFormValues(values, initial);
  useUnsavedChanges(dirty, saving || testing);
  const toast = useToast();
  function updateValue(key: string, value: string) {
    setDraft((current) => ({ ...(current ?? initial), [key]: value }));
    setFieldErrors((current) => ({ ...current, [key]: "" }));
  }

  function generateKey(field: SettingField) {
    const bytes = crypto.getRandomValues(new Uint8Array(32));
    const value = btoa(String.fromCharCode(...bytes)).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");
    updateValue(field.key, `cpa_${value}`);
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    if (locks.current.has("save") || locks.current.has("test")) return;
    if (configVersion === undefined) { setSaveError("服务未返回配置版本，请重新加载设置后再保存。"); return; }
    locks.current.add("save"); setSaving(true); setSaveError(""); setFieldErrors({});
    const payload: Record<string, unknown> = {};
    fields.forEach((field) => { const raw = values[field.key] ?? ""; if (field.sensitive && !raw) return; payload[field.key] = field.type === "number" ? Number(raw || 0) : field.type === "toggle" ? raw === "true" : raw; });
    try {
      await api.patch(`/settings/${section.id}`, { values: payload, sensitive_keys: fields.filter((field) => field.sensitive && values[field.key]).map((field) => field.key) }, { configVersion });
      toast(`${section.label}设置已保存`);
      setDraft(null);
      setSaveFailure(null);
      await reload();
    }
    catch (reason) { if (reason instanceof ApiError) { setFieldErrors(reason.fields); focusInvalidSetting(form); } setSaveFailure(reason); setSaveError(reason instanceof ApiError ? reason.message : "设置保存失败，请检查网络后重试"); }
    finally { locks.current.delete("save"); setSaving(false); }
  }

  async function sendTestMessage() {
    if (locks.current.has("test") || locks.current.has("save")) return;
    locks.current.add("test"); setTesting(true);
    try {
      await api.post("/settings/tgbot/test");
      toast("测试消息已发送到绑定的 Telegram 账号");
    } catch (reason) {
      toast(reason instanceof ApiError ? reason : "测试消息发送失败", "error");
    } finally { locks.current.delete("test"); setTesting(false); }
  }

  if (loading) return <div className="settings-loading"><TableSkeleton columns={2} rows={5} /></div>;
  if (error) return <EmptyState title="设置加载失败" description={error} action={<Button onClick={() => void reload()}>重新加载</Button>} />;
  return <><form onSubmit={save} className="settings-form">
    {saveError && <RequestFailure message={saveError} error={saveFailure} />}
    {(configVersion === undefined || (saveFailure instanceof ApiError && ["CONFIG_VERSION_CONFLICT", "EDIT_VERSION_CONFLICT"].includes(saveFailure.code))) && <VersionConflict version={configVersion} missing={configVersion === undefined} onReload={() => { setDiscardAfterReload(true); setSaveFailure(null); setSaveError(""); setFieldErrors({}); void reload(); }} />}
    <fieldset disabled={saving || testing} className="settings-fields">
    {fields.map((field) => <div className={field.type === "textarea" ? "setting-field setting-field--full" : "setting-field"} key={field.key}><Field group={field.generate || field.type === "toggle"} label={field.label} helper={field.helper} error={fieldErrors[field.key]}>{field.type === "toggle" ? <label className="settings-toggle"><input type="checkbox" aria-label={field.label} checked={(values[field.key] ?? "true") === "true"} onChange={(event) => updateValue(field.key, String(event.target.checked))} /><span>{(values[field.key] ?? "true") === "true" ? "启用" : "关闭"}</span></label> : field.type === "textarea" ? <textarea rows={4} value={values[field.key] ?? ""} onChange={(event) => updateValue(field.key, event.target.value)} /> : field.type === "select" ? <select value={values[field.key] ?? ""} onChange={(event) => updateValue(field.key, event.target.value)}>{field.options?.map((option) => <option value={option.value} key={option.value}>{option.label}</option>)}</select> : field.generate ? <div className="input-with-action"><input aria-label={field.label} type={field.type ?? "text"} min={field.min} max={field.max} value={values[field.key] ?? ""} autoComplete="new-password" placeholder="留空表示不修改" onChange={(event) => updateValue(field.key, event.target.value)} /><Button type="button" onClick={() => { generateKey(field); }}><RefreshCw size={15} />生成</Button></div> : <input aria-label={field.label} type={field.type ?? "text"} min={field.min} max={field.max} value={values[field.key] ?? ""} autoComplete={field.sensitive ? "new-password" : undefined} placeholder={field.sensitive ? "留空表示不修改" : undefined} onChange={(event) => updateValue(field.key, event.target.value)} />}</Field></div>)}
    </fieldset>
    <footer><span><ShieldCheck size={15} />{dirty ? "有未保存修改" : "已保存 · 修改会写入管理员审计日志"}</span><div className="settings-form__actions">{section.id === "tgbot" && <Button type="button" loading={testing} disabled={saving || dirty} title={dirty ? "请先保存 TG Bot 设置" : undefined} onClick={() => void sendTestMessage()}><Send size={16} />发送测试消息</Button>}<Button type="submit" variant="primary" loading={saving} disabled={testing || !dirty}><Save size={16} />保存设置</Button></div></footer>
  </form>
    {review && <ConfigSummary groups={settingReview(section, values)} />}
  </>;
}

const accessOutcome = {
  allowed: { label: "已放行", tone: "success" },
  blocked: { label: "已拦截", tone: "warning" },
  not_found: { label: "无效令牌", tone: "neutral" },
  failed: { label: "拉取失败", tone: "danger" },
} as const;

type SubscriptionAccessDisplayRow = SubscriptionAccessEvent & {
  access_count: number;
  first_seen_at: string;
  last_seen_at: string;
};

function groupedSubscriptionAccess(items: SubscriptionAccessEvent[]): SubscriptionAccessDisplayRow[] {
  const rows = new Map<string, SubscriptionAccessDisplayRow>();
  const latestRows = new Map<string, SubscriptionAccessDisplayRow>();
  const ordered = [...items].sort((left, right) => new Date(right.created_at).getTime() - new Date(left.created_at).getTime());
  for (const item of ordered) {
    const timestamp = new Date(item.created_at).getTime();
    const isMergeable = item.outcome === "allowed" && item.status_code === 200 && Number.isFinite(timestamp);
    if (!isMergeable) {
      rows.set(`raw\u0000${item.id}`, { ...item, access_count: 1, first_seen_at: item.created_at, last_seen_at: item.created_at });
      continue;
    }
    const fingerprint = [item.user_id ?? "", item.user_name, item.ip_address, item.user_agent, item.outcome, item.status_code].join("\u0000");
    const existing = latestRows.get(fingerprint);
    if (!existing || new Date(existing.first_seen_at).getTime() - timestamp > 60_000) {
      const row = { ...item, access_count: 1, first_seen_at: item.created_at, last_seen_at: item.created_at };
      rows.set(`grouped\u0000${fingerprint}\u0000${item.id}`, row);
      latestRows.set(fingerprint, row);
      continue;
    }
    existing.access_count += 1;
    existing.first_seen_at = item.created_at;
  }
  return [...rows.values()].sort((left, right) => new Date(right.last_seen_at).getTime() - new Date(left.last_seen_at).getTime());
}

function SubscriptionAccessLog() {
  const { data, loading, error, reload, page, pageSize, total, hasMore, setPage } = usePagedResource<SubscriptionAccessEvent>("/settings/subscription/access-log");
  const [view, setView] = useState<"grouped" | "raw">("grouped");
  const rows = useMemo<SubscriptionAccessDisplayRow[]>(() => view === "grouped" ? groupedSubscriptionAccess(data) : data.map((item) => ({ ...item, access_count: 1, first_seen_at: item.created_at, last_seen_at: item.created_at })), [data, view]);
  const summary = view === "grouped" ? `最近 ${data.length} 条原始记录，合并显示为 ${rows.length} 项` : `最近 ${data.length} 条原始记录`;
  return <section className="subscription-access" aria-labelledby="subscription-access-title"><header><div><ScrollText size={18} /><div><h3 id="subscription-access-title">订阅拉取记录</h3><p>{summary} · 共 {total} 条</p></div></div><div className="subscription-access__actions"><div className="subscription-access__view-switch" role="group" aria-label="记录显示方式"><button type="button" className={view === "grouped" ? "active" : ""} aria-pressed={view === "grouped"} onClick={() => setView("grouped")}>合并显示</button><button type="button" className={view === "raw" ? "active" : ""} aria-pressed={view === "raw"} onClick={() => setView("raw")}>原始记录</button></div><Button type="button" onClick={() => void reload()} disabled={loading}><RefreshCw size={15} />刷新</Button></div></header>{loading ? <div className="subscription-access__loading"><TableSkeleton columns={6} rows={5} /></div> : error ? <EmptyState title="拉取记录加载失败" description={error} action={<Button type="button" onClick={() => void reload()}>重新加载</Button>} /> : rows.length === 0 ? <EmptyState title="暂无拉取记录" description="新的订阅请求会显示在这里。" /> : <><div className="table-scroll subscription-access__table"><table><thead><tr><th>账号</th><th>结果</th><th>IP 地址</th><th>User-Agent</th><th>次数</th><th>拉取时间</th></tr></thead><tbody>{rows.map((item) => { const outcome = accessOutcome[item.outcome] ?? accessOutcome.failed; const merged = item.access_count > 1; return <tr key={item.id}><td data-label="账号"><strong className="cell-primary">{item.user_name || "未知账号"}</strong><span className="resource-id">{item.user_id || "未匹配账号"}</span></td><td data-label="结果"><span className={`status status--${outcome.tone}`}><span className="status__dot" aria-hidden="true" />{outcome.label}</span><span className="subscription-access__code">HTTP {item.status_code}</span></td><td data-label="IP 地址" className="mono">{item.ip_address || "未知"}</td><td data-label="User-Agent"><code title={item.user_agent}>{item.user_agent || "未提供"}</code></td><td data-label="次数" className="mono"><span className={`subscription-access__count${merged ? " subscription-access__count--merged" : ""}`}>{item.access_count}</span></td><td data-label="拉取时间" className="mono subscription-access__time"><strong>{formatPreciseDate(item.last_seen_at)}</strong>{merged && <span>{formatPreciseDate(item.first_seen_at)} 至 {formatPreciseDate(item.last_seen_at)}</span>}</td></tr>; })}</tbody></table></div></>}{!loading && !error && <Pagination page={page} pageSize={pageSize} total={total} hasMore={hasMore} onPageChange={setPage} />}</section>;
}
