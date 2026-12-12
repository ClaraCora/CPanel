import { Children, cloneElement, isValidElement, createContext, useCallback, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type ButtonHTMLAttributes, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { AlertCircle, CheckCircle2, Copy, Info, LoaderCircle, X } from "lucide-react";
import { ApiError } from "../auth";
import { writeClipboard } from "../resourceModel";
import type { StatusTone } from "../types";

type ButtonVariant = "primary" | "secondary" | "ghost" | "danger";

function overlayRoot() { return document.getElementById("admin-overlays") ?? document.body; }

export function Button({ variant = "secondary", loading, disabled, children, className = "", ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: ButtonVariant; loading?: boolean }) {
  return <button className={`button button--${variant} ${className}`} {...props} aria-busy={loading || props["aria-busy"]} disabled={loading || disabled}>{loading && <LoaderCircle className="spin" size={16} aria-hidden="true" />}{children}</button>;
}

const statusMap: Record<string, { label: string; tone: StatusTone }> = {
  active: { label: "启用", tone: "success" }, online: { label: "在线", tone: "success" }, published: { label: "已发布", tone: "success" },
  pending: { label: "待接入", tone: "warning" }, draft: { label: "待发布", tone: "warning" }, disabled: { label: "已停用", tone: "neutral" },
  paused: { label: "已暂停", tone: "warning" }, expired: { label: "已到期", tone: "danger" },
  offline: { label: "离线", tone: "danger" }, error: { label: "异常", tone: "danger" }, archived: { label: "已归档", tone: "neutral" },
  queued: { label: "等待执行", tone: "warning" }, running: { label: "执行中", tone: "info" }, acknowledged: { label: "已确认", tone: "info" },
  succeeded: { label: "已完成", tone: "success" }, failed: { label: "失败", tone: "danger" }, timed_out: { label: "已超时", tone: "danger" },
};

export function StatusBadge({ status }: { status: string }) {
  const item = statusMap[status] ?? { label: status || "未知", tone: "neutral" as StatusTone };
  return <span className={`status status--${item.tone}`}><span className="status__dot" aria-hidden="true" />{item.label}</span>;
}

export function PageHeader({ title, description, actions, children }: { title: string; description?: string; actions?: ReactNode; children?: ReactNode }) {
  const headingRef = useRef<HTMLHeadingElement>(null);
  useEffect(() => { headingRef.current?.focus({ preventScroll: true }); }, [title]);
  return <><header className="page-header"><div><h1 ref={headingRef} tabIndex={-1}>{title}</h1>{description && <p>{description}</p>}</div>{actions && <div className="page-header__actions">{actions}</div>}</header>{children}</>;
}

export function EmptyState({ title, description, action }: { title: string; description: string; action?: ReactNode }) {
  return <div className="empty-state"><div className="empty-state__icon"><Info size={20} /></div><strong>{title}</strong><p>{description}</p>{action}</div>;
}

export function TableSkeleton({ columns = 6, rows = 6 }: { columns?: number; rows?: number }) {
  return <div className="table-skeleton" aria-label="正在加载"><div className="skeleton-row" style={{ gridTemplateColumns: `repeat(${columns}, 1fr)` }}>{Array.from({ length: columns }).map((_, i) => <i key={i} />)}</div>{Array.from({ length: rows }).map((_, row) => <div className="skeleton-row" style={{ gridTemplateColumns: `repeat(${columns}, 1fr)` }} key={row}>{Array.from({ length: columns }).map((_, col) => <i key={col} />)}</div>)}</div>;
}

export function Pagination({ page, pageSize, total, hasMore, onPageChange }: { page: number; pageSize: number; total: number; hasMore: boolean; onPageChange: (page: number) => void }) {
  const pages = Math.max(1, Math.ceil(total / pageSize));
  if (page <= 1 && total <= pageSize && !hasMore) return null;
  return <nav className="pagination" aria-label="分页"><span>第 {page} 页 · 共 {total.toLocaleString("zh-CN")} 条</span><div><button type="button" disabled={page <= 1} onClick={() => onPageChange(page - 1)}>上一页</button><span className="pagination__current" aria-current="page">{page}</span><button type="button" disabled={!hasMore && page >= pages} onClick={() => onPageChange(page + 1)}>下一页</button></div></nav>;
}

export function DataFreshness({ lastSuccessAt, stale = false, refreshing = false, error = "" }: { lastSuccessAt: number | null; stale?: boolean; refreshing?: boolean; error?: string }) {
  if (!lastSuccessAt) return refreshing ? <span className="data-freshness" role="status">正在更新…</span> : null;
  const time = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" }).format(lastSuccessAt);
  return <span className={`data-freshness ${stale ? "data-freshness--stale" : ""}`} role={stale ? "alert" : "status"} title={stale && error ? error : undefined}>{stale ? `更新失败，上次成功 ${time}` : refreshing ? `正在更新 · 上次 ${time}` : `更新于 ${time}`}</span>;
}

export function DetailDialog({ open, command = false, title, description, children, onClose, className = "" }: { open: boolean; command?: boolean; title: string; description?: string; children: ReactNode; onClose: () => void; className?: string }) {
  const titleID = useId();
  const descriptionID = useId();
  const dialogRef = useRef<HTMLElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const onCloseRef = useRef(onClose);
  const restoreFocusRef = useRef<HTMLElement | null>(null);
  onCloseRef.current = onClose;
  useEffect(() => {
    if (!open) return;
    restoreFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const onKey = (event: KeyboardEvent) => {
      if (!isTopmostModal(dialogRef.current)) return;
      if (event.key === "Escape") {
        event.preventDefault();
        onCloseRef.current();
        return;
      }
      if (event.key !== "Tab") return;
      trapFocus(event, dialogRef.current);
    };
    document.addEventListener("keydown", onKey);
    closeRef.current?.focus();
    const unlockScroll = lockDocumentScroll();
    return () => {
      document.removeEventListener("keydown", onKey);
      unlockScroll();
      if (restoreFocusRef.current?.isConnected) restoreFocusRef.current.focus();
      restoreFocusRef.current = null;
    };
  }, [open]);
  if (!open) return null;
  return createPortal(<div className={`detail-layer ${className}`.trim()}><button type="button" className="detail-backdrop" aria-label="关闭对话框背景" onClick={() => onCloseRef.current()} /><section ref={dialogRef} data-modal-root className={`detail-dialog ${command ? "detail-dialog--command" : ""}`} role="dialog" aria-modal="true" aria-labelledby={titleID} aria-describedby={description ? descriptionID : undefined} tabIndex={-1}><header className="detail-dialog__header"><div><h2 id={titleID}>{title}</h2>{description && <p id={descriptionID}>{description}</p>}</div><button ref={closeRef} type="button" className="icon-button" aria-label="关闭对话框" title="关闭" onClick={() => onCloseRef.current()}><X size={19} /></button></header><div className="detail-dialog__body">{children}</div></section></div>, overlayRoot());
}


export function RowMenu({ label, children, className = "", trigger, triggerClassName = "" }: { label: string; children: ReactNode; className?: string; trigger?: ReactNode; triggerClassName?: string }) {
  const menuID = useId();
  const anchorRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [position, setPosition] = useState<{ left: number; top: number } | null>(null);
  const close = useCallback(() => setOpen(false), []);

  const place = useCallback(() => {
    if (!anchorRef.current || !panelRef.current) return;
    const anchor = anchorRef.current.getBoundingClientRect();
    const panel = panelRef.current.getBoundingClientRect();
    const left = Math.max(8, Math.min(anchor.right - panel.width, window.innerWidth - panel.width - 8));
    const above = anchor.top - panel.height - 4;
    const below = anchor.bottom + 4;
    const top = below + panel.height <= window.innerHeight - 8 ? below : Math.max(8, Math.min(above, window.innerHeight - panel.height - 8));
    setPosition({ left, top });
  }, []);

  useLayoutEffect(() => { if (open) place(); }, [open, place]);
  const positioned = position !== null;
  useEffect(() => {
    if (!open || !positioned) return;
    const frame = window.requestAnimationFrame(() => panelRef.current?.querySelector<HTMLElement>("button:not(:disabled), a[href]")?.focus({ preventScroll: true }));
    return () => window.cancelAnimationFrame(frame);
  }, [open, positioned]);
  useEffect(() => {
    if (!open) return;
    const onPointer = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!anchorRef.current?.contains(target) && !panelRef.current?.contains(target)) close();
    };
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") { close(); anchorRef.current?.focus({ preventScroll: true }); } };
    document.addEventListener("pointerdown", onPointer);
    document.addEventListener("keydown", onKey);
    let frame = 0;
    function onScroll(event: Event) {
      if (event.target instanceof Node && panelRef.current?.contains(event.target)) return;
      if (frame) return;
      frame = window.requestAnimationFrame(() => {
        frame = 0;
        const anchor = anchorRef.current?.getBoundingClientRect();
        if (!anchor || anchor.bottom < 0 || anchor.top >= window.innerHeight || anchor.right < 0 || anchor.left >= window.innerWidth) close();
        else place();
      });
    }
    function onResize() {
      if (anchorRef.current?.getClientRects().length) { place(); return; }
      close();
    }
    window.addEventListener("resize", onResize);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      document.removeEventListener("pointerdown", onPointer);
      document.removeEventListener("keydown", onKey);
      window.cancelAnimationFrame(frame);
      window.removeEventListener("resize", onResize);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [close, open, place]);

  function navigateMenu(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (!panelRef.current) return;
    const items = Array.from(panelRef.current.querySelectorAll<HTMLElement>("button:not(:disabled), a[href]"));
    if (!items.length) return;
    const current = items.indexOf(document.activeElement as HTMLElement);
    if (event.key === "ArrowDown" || event.key === "ArrowUp" || event.key === "Home" || event.key === "End") {
      event.preventDefault();
      const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1 : (current + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
      items[next].focus();
    }
  }

  return <>
    <button ref={anchorRef} type="button" className={triggerClassName || "icon-button"} aria-label={label} title={trigger ? undefined : "更多操作"} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? menuID : undefined} onClick={() => { setPosition(null); setOpen((value) => !value); }}>
      {trigger ?? <MoreHorizontalIcon />}
    </button>
    {open && createPortal(<div ref={panelRef} id={menuID} role="menu" aria-label={label} className={`row-menu__panel row-menu__panel--portal ${className}`.trim()} style={{ left: position?.left ?? 0, top: position?.top ?? 0, visibility: position ? "visible" : "hidden" }} onKeyDown={navigateMenu} onClick={(event) => { if ((event.target as Element).closest("button, a")) { anchorRef.current?.focus({ preventScroll: true }); close(); } }}>{Children.map(children, (child) => isValidElement<Record<string, unknown>>(child) ? cloneElement(child, { role: "menuitem" }) : child)}</div>, overlayRoot())}
  </>;
}

function MoreHorizontalIcon() {
  return <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><circle cx="12" cy="12" r="1" /><circle cx="19" cy="12" r="1" /><circle cx="5" cy="12" r="1" /></svg>;
}

export function ConfirmDialog({ open, title, description, children, confirmLabel = "确认", confirmVariant = "danger", cancelLabel = "取消", loading = false, onConfirm, onClose }: { open: boolean; title: string; description: string; children?: ReactNode; confirmLabel?: string; cancelLabel?: string; confirmVariant?: ButtonVariant; loading?: boolean; onConfirm: () => void; onClose: () => void }) {
  const titleID = useId();
  const descriptionID = useId();
  const dialogRef = useRef<HTMLElement>(null);
  const cancelRef = useRef<HTMLButtonElement>(null);
  const onCloseRef = useRef(onClose);
  const loadingRef = useRef(loading);
  const restoreFocusRef = useRef<HTMLElement | null>(null);
  onCloseRef.current = onClose;
  loadingRef.current = loading;
  useEffect(() => {
    if (!open) return;
    restoreFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (cancelRef.current && !cancelRef.current.disabled) cancelRef.current.focus();
    else dialogRef.current?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (!isTopmostModal(dialogRef.current)) return;
      if (event.key === "Escape" && !loadingRef.current) {
        event.preventDefault();
        onCloseRef.current();
        return;
      }
      if (event.key === "Tab") trapFocus(event, dialogRef.current);
    };
    document.addEventListener("keydown", onKey);
    const unlockScroll = lockDocumentScroll();
    return () => {
      document.removeEventListener("keydown", onKey);
      unlockScroll();
      if (restoreFocusRef.current?.isConnected) restoreFocusRef.current.focus();
      restoreFocusRef.current = null;
    };
  }, [open]);
  if (!open) return null;
  return createPortal(<div className="confirm-layer"><button type="button" className="confirm-backdrop" aria-label="取消并关闭" onClick={() => { if (!loading) onCloseRef.current(); }} /><section ref={dialogRef} data-modal-root className="confirm-dialog" role="alertdialog" aria-modal="true" aria-labelledby={titleID} aria-describedby={descriptionID} tabIndex={-1}><h2 id={titleID}>{title}</h2><p id={descriptionID}>{description}</p>{children}<footer><button ref={cancelRef} type="button" className="button button--secondary" onClick={() => onCloseRef.current()} disabled={loading}>{cancelLabel}</button><Button type="button" variant={confirmVariant} loading={loading} onClick={onConfirm}>{confirmLabel}</Button></footer></section></div>, overlayRoot());
}

const focusableSelector = [
  "a[href]",
  "area[href]",
  "button:not([disabled])",
  "input:not([disabled]):not([type=hidden])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[contenteditable=true]",
  "[tabindex]:not([tabindex='-1'])",
].join(",");

function trapFocus(event: KeyboardEvent, root: HTMLElement | null) {
  if (!root) return;
  const elements = Array.from(root.querySelectorAll<HTMLElement>(focusableSelector)).filter((element) => !element.hidden && element.getAttribute("aria-hidden") !== "true");
  if (elements.length === 0) {
    event.preventDefault();
    root.focus();
    return;
  }
  const first = elements[0];
  const last = elements[elements.length - 1];
  const active = document.activeElement;
  if (event.shiftKey && (active === first || !root.contains(active))) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && (active === last || !root.contains(active))) {
    event.preventDefault();
    first.focus();
  }
}

function isTopmostModal(root: HTMLElement | null) {
  if (!root) return false;
  const modals = document.querySelectorAll<HTMLElement>("[data-modal-root]");
  return modals.length > 0 && modals[modals.length - 1] === root;
}

let documentScrollLocks = 0;
let documentOverflowBeforeLock = "";

function lockDocumentScroll() {
  if (documentScrollLocks === 0) documentOverflowBeforeLock = document.body.style.overflow;
  documentScrollLocks += 1;
  document.body.style.overflow = "hidden";
  return () => {
    documentScrollLocks = Math.max(0, documentScrollLocks - 1);
    if (documentScrollLocks === 0) document.body.style.overflow = documentOverflowBeforeLock;
  };
}

export function Field({ label, required, error, helper, group = false, controlId, children }: { label: string; required?: boolean; error?: string; helper?: string; group?: boolean; controlId?: string; children: ReactNode }) {
  const id = useId();
  const resolvedControlId = controlId ?? `${id}-control`;
  const description = error || helper ? `${id}-description` : undefined;
  const [controls, actualControlId] = enhanceFieldControls(children, resolvedControlId, error, description);
  const labelNode = <span id={`${id}-label`} className="field__label">{label}{required && <b aria-hidden="true"> *</b>}</span>;
  const content = <>{group ? labelNode : <label className="field__label" htmlFor={actualControlId}>{label}{required && <b aria-hidden="true"> *</b>}</label>}{controls}{error ? <span id={description} className="field__error" role="alert">{error}</span> : helper ? <span id={description} className="field__helper">{helper}</span> : null}</>;
  return <div role={group ? "group" : undefined} aria-labelledby={group ? `${id}-label` : undefined} aria-describedby={description} className={`field ${error ? "field--error" : ""}`}>{content}</div>;
}

function enhanceFieldControls(children: ReactNode, controlId: string, error?: string, description?: string): [ReactNode, string] {
  let controlFound = false;
  let actualControlId = controlId;
  function visit(child: ReactNode): ReactNode {
    if (!isValidElement<Record<string, unknown>>(child)) return child;
    const elementType = String(child.type);
    if (["input", "select", "textarea"].includes(elementType)) {
      controlFound = true;
      if (actualControlId === controlId) actualControlId = String(child.props.id ?? controlId);
      return cloneElement(child, {
        id: child.props.id ?? controlId,
        "aria-invalid": error ? true : undefined,
        "aria-describedby": [child.props["aria-describedby"], description].filter(Boolean).join(" ") || undefined,
      });
    }
    if (child.props.children === undefined) return child;
    return cloneElement(child, undefined, Children.map(child.props.children as ReactNode, visit));
  }
  const result = Children.map(children, visit);
  return [controlFound ? result : children, actualControlId];
}

export function ErrorDiagnostic({ error }: { error: unknown }) {
  const [copyState, setCopyState] = useState("");
  if (!(error instanceof ApiError) || !error.requestId) return null;
  async function copy() {
    if (!(error instanceof ApiError)) return;
    try {
      await writeClipboard(`时间：${error.occurredAt}\n请求 ID：${error.requestId}\nHTTP：${error.status}\n错误码：${error.code}`);
      setCopyState("诊断信息已复制");
    } catch { setCopyState("复制失败，请手动复制请求 ID"); }
  }
  return <span className="error-diagnostic"><span>请求 ID：<code>{error.requestId}</code></span><button type="button" className="clear-row-edit" onClick={() => void copy()}><Copy size={14} aria-hidden="true" />复制诊断信息</button>{copyState && <span role="status">{copyState}</span>}</span>;
}

export function RequestFailure({ message, error }: { message: string; error?: unknown }) {
  return <div className="form-alert" role="alert"><span>{message}</span><ErrorDiagnostic error={error} /></div>;
}

type ToastItem = { id: number; tone: "success" | "error"; message: string | Error };
const ToastContext = createContext<(message: string | Error, tone?: "success" | "error") => void>(() => undefined);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const show = useCallback((message: string | Error, tone: "success" | "error" = "success") => {
    const id = Date.now() + Math.random();
    setItems((value) => [...value, { id, tone, message }]);
    if (tone !== "error") window.setTimeout(() => setItems((value) => value.filter((item) => item.id !== id)), 4000);
  }, []);
  return <ToastContext.Provider value={show}>{children}{createPortal(<div className="toast-region" role="region" aria-label="通知">{items.map((item) => <div className={`toast toast--${item.tone}`} key={item.id}>{item.tone === "success" ? <CheckCircle2 size={17} aria-hidden="true" /> : <AlertCircle size={17} aria-hidden="true" />}<div><span role={item.tone === "error" ? "alert" : "status"}>{item.message instanceof Error ? item.message.message : item.message}</span><ErrorDiagnostic error={item.message} /></div><button type="button" aria-label="关闭通知" onClick={() => setItems((value) => value.filter((entry) => entry.id !== item.id))}><X size={15} aria-hidden="true" /></button></div>)}</div>, overlayRoot())}</ToastContext.Provider>;
}

export const useToast = () => useContext(ToastContext);

// Lists format the same units and date styles for every row and on each poll.
let byteFormatter: Intl.NumberFormat | undefined;
let largeByteFormatter: Intl.NumberFormat | undefined;
let shortDate: Intl.DateTimeFormat | undefined;
let preciseDate: Intl.DateTimeFormat | undefined;
let fullDate: Intl.DateTimeFormat | undefined;
let businessDate: Intl.DateTimeFormat | undefined;

export function formatExactBytes(value: number | null | undefined) {
  return value == null || !Number.isFinite(value) ? undefined : `${value.toLocaleString("zh-CN")} B`;
}

export function formatBytes(value: number | null | undefined) {
  if (value == null || !Number.isFinite(value)) return "—";
  if (value <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  const formatter = index > 2
    ? (largeByteFormatter ??= new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 }))
    : (byteFormatter ??= new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 }));
  return `${formatter.format(value / 1024 ** index)} ${units[index]}`;
}

export function formatDate(value: string | null | undefined) {
  shortDate ??= new Intl.DateTimeFormat("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
  return formatDateValue(value, shortDate);
}

export function formatPreciseDate(value: string | null | undefined) {
  preciseDate ??= new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });
  return formatDateValue(value, preciseDate);
}

export function formatDateWithYear(value: string | null | undefined) {
  fullDate ??= new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
  return formatDateValue(value, fullDate);
}

export function formatBusinessDate(value: string | null | undefined) {
  businessDate ??= new Intl.DateTimeFormat("zh-CN", { timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit", day: "2-digit" });
  return formatDateValue(value ? `${value.slice(0, 10)}T00:00:00+08:00` : value, businessDate);
}

function formatDateValue(value: string | null | undefined, formatter: Intl.DateTimeFormat) {
  if (!value) return "从未";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "时间无效";
  return formatter.format(date);
}
