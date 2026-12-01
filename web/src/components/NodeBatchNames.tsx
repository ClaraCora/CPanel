import { useEffect, useRef, useState } from "react";
import { Edit3 } from "lucide-react";
import { ApiError, api } from "../api";
import { requestErrorMessage } from "../resourceModel";
import type { Node } from "../types";
import { Button, DetailDialog } from "./ui";
import "./NodeBatchNames.css";

type DraftTarget = Pick<Node, "id" | "name" | "machine_name"> & { version: number };
type SaveResult = { state: "saving" | "saved" | "failed"; message: string };

export function NodeBatchNames({ nodes, disabled, onSaved }: { nodes: Node[]; disabled: boolean; onSaved: () => Promise<void> }) {
  const [targets, setTargets] = useState<DraftTarget[] | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [prefix, setPrefix] = useState("");
  const [suffix, setSuffix] = useState("");
  const [results, setResults] = useState<Record<string, SaveResult>>({});
  const [saving, setSaving] = useState(false);
  const locked = useRef(false);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);

  function open() {
    const candidates = nodes.flatMap((node) => {
      if (node.status !== "published" && node.status !== "draft") return [];
      if (!Number.isSafeInteger(node.config_version) || !node.config_version || node.config_version <= 0) return [];
      return [{ id: node.id, name: node.name, machine_name: node.machine_name, version: node.config_version }];
    });
    setTargets(candidates);
    setSelected(new Set());
    setResults({});
    setPrefix("");
    setSuffix("");
  }

  const picked = targets?.filter((target) => selected.has(target.id)) ?? [];
  const complete = !saving && Object.keys(results).length > 0;
  const nameAfter = (target: DraftTarget) => (prefix + target.name + suffix).trim();
  const changes = picked.filter((target) => nameAfter(target) !== target.name);
  function toggle(id: string) {
    setSelected((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  async function save() {
    if (locked.current || complete || changes.length === 0) return;
    locked.current = true;
    setSaving(true);
    try {
      for (const target of changes) {
        if (!mounted.current) break;
        setResults((current) => ({ ...current, [target.id]: { state: "saving", message: "正在保存" } }));
        let result: SaveResult;
        try {
          await api.patch(`/nodes/${target.id}`, { name: nameAfter(target) }, { configVersion: target.version });
          result = { state: "saved", message: "草稿已保存" };
        } catch (reason) {
          const conflict = reason instanceof ApiError && ["CONFIG_VERSION_CONFLICT", "EDIT_VERSION_CONFLICT"].includes(reason.code);
          result = { state: "failed", message: conflict ? "版本已变化，请重新预览" : requestErrorMessage(reason, "请刷新后核对草稿") };
        }
        if (mounted.current) setResults((current) => ({ ...current, [target.id]: result }));
      }
      if (mounted.current) await onSaved();
    } finally {
      locked.current = false;
      if (mounted.current) setSaving(false);
    }
  }

  return <>
    <Button disabled={disabled || !nodes.length} onClick={open}><Edit3 size={16} />批量改名</Button>
    <DetailDialog open={targets !== null} title="批量修改节点名称" description="勾选当前筛选中的节点，预览名称后逐项保存草稿。已发布节点继续运行当前版本。" onClose={() => { if (!locked.current) setTargets(null); }}>
      {targets && <div className="node-batch-names">
        <fieldset disabled={saving || complete}>
          <label>名称前缀<input value={prefix} onChange={(event) => setPrefix(event.target.value)} /></label>
          <label>名称后缀<input value={suffix} onChange={(event) => setSuffix(event.target.value)} /></label>
        </fieldset>
        {targets.length ? <div className="table-scroll"><table aria-label="节点改名预览">
          <thead><tr><th scope="col">选择</th><th scope="col">当前名称</th><th scope="col">保存后</th><th scope="col">结果</th></tr></thead>
          <tbody>{targets.map((target) => <tr key={target.id}>
            <td><input type="checkbox" aria-label={`选择 ${target.name}`} checked={selected.has(target.id)} disabled={saving || complete} onChange={() => toggle(target.id)} /></td>
            <td>{target.name}<span className="resource-id">{target.machine_name}</span></td>
            <td>{selected.has(target.id) ? nameAfter(target) : "—"}</td>
            <td className={results[target.id]?.state === "failed" ? "text-warning" : ""}>{results[target.id]?.message ?? "—"}</td>
          </tr>)}</tbody>
        </table></div> : <p>当前筛选中没有可批改的已发布节点或草稿节点。</p>}
        <footer className="dialog-actions"><span role="status">{complete ? `已处理 ${Object.keys(results).length} 个节点` : `已选择 ${selected.size} 个节点`}</span>
          <Button disabled={saving} onClick={() => setTargets(null)}>{complete ? "完成" : "取消"}</Button>
          {!complete && <Button variant="primary" disabled={!changes.length || saving} loading={saving} onClick={() => void save()}>保存 {changes.length} 个草稿</Button>}
        </footer>
      </div>}
    </DetailDialog>
  </>;
}
