package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func sameOutboundKernels(before, after outboundReference) bool {
	for _, kernel := range []string{"xray", "singbox"} {
		if kernelSupported(before.KernelSupport, kernel) != kernelSupported(after.KernelSupport, kernel) {
			return false
		}
	}
	return true
}

// kernel_support and status affect inclusion, but are not sent to the Agent.
func outboundChangedKernels(before, after outboundReference, settingsChanged bool) []string {
	var kernels []string
	for _, kernel := range []string{"xray", "singbox"} {
		visible := func(o outboundReference) bool {
			return o.Status == "active" && o.Protocol != "direct" && o.Protocol != "block" && kernelSupported(o.KernelSupport, kernel)
		}
		oldVisible, newVisible := visible(before), visible(after)
		if oldVisible != newVisible || newVisible && (settingsChanged || before.Tag != after.Tag || before.Protocol != after.Protocol || before.ProxyTag != after.ProxyTag) {
			kernels = append(kernels, kernel)
		}
	}
	return kernels
}

// Walk active dependents of the changed outbound separately for each affected
// kernel. All three live policy slots participate. UNION breaks imported cycles
// and EXISTS makes nodes with several matching policies receive one event.
func notifyOutboundNodes(ctx context.Context, tx pgx.Tx, oldTag, newTag string, kernels []string) error {
	rows, err := tx.Query(ctx, `WITH RECURSIVE affected_tags(kernel,tag) AS (
    SELECT k,t FROM unnest($1::text[]) k CROSS JOIN unnest(ARRAY[$2::text,$3::text]) t
    UNION
    SELECT a.kernel,lower(o.tag) FROM affected_tags a JOIN outbounds o ON lower(o.proxy_tag)=a.tag
      WHERE o.status='active' AND o.protocol NOT IN ('direct','block') AND a.kernel=ANY(o.kernel_support)
  ), affected_policies AS (
    SELECT DISTINCT r.id,a.kernel FROM route_policies r
    LEFT JOIN LATERAL (SELECT rules FROM route_policy_revisions rr WHERE rr.route_policy_id=r.id ORDER BY revision DESC LIMIT 1) latest ON true
    CROSS JOIN LATERAL (
      SELECT lower(r.default_outbound_tag) AS tag
      UNION ALL
      SELECT lower(rule->'action'->>'target') FROM jsonb_array_elements(
         CASE WHEN jsonb_typeof(latest.rules)='array' THEN latest.rules ELSE '[]'::jsonb END) rule
        WHERE NOT COALESCE((rule->>'disabled')::boolean,false) AND rule->'action'->>'type'='route'
    ) target
    JOIN affected_tags a ON target.tag=a.tag
    WHERE r.status='published'
  ), changed AS (
    UPDATE nodes n SET current_revision=current_revision+1,apply_status='',apply_stage='',last_error='',updated_at=now()
    WHERE n.status='published' AND EXISTS(SELECT 1 FROM affected_policies p WHERE p.kernel=n.kernel_type AND p.id IN (n.route_policy_id,n.admin_route_policy_id,n.member_route_policy_id))
    RETURNING id,agent_id,machine_id,current_revision
  ) INSERT INTO control_changes(machine_id,node_id,event_type,revision,payload)
    SELECT machine_id,id,'node.spec.replace',current_revision,jsonb_build_object('node_id',agent_id) FROM changed RETURNING node_id`, kernels, oldTag, newTag)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := captureNodeSnapshot(ctx, tx, id, ""); err != nil {
			return err
		}
	}
	return nil
}
