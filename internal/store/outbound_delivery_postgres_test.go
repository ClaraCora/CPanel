package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"cpanel/internal/domain"
)

func TestOutboundDeliveryUsesEffectiveDependenciesPostgres(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	s := New(pool)
	_, err := pool.Exec(ctx, `
 INSERT INTO machines(id,name) VALUES ('m','Test');
 INSERT INTO outbounds(id,name,tag,protocol,kernel_support,settings) VALUES
 ('root','Jump','jump','socks',ARRAY['xray'],'{"servers":[{"port":1080,"address":"old.test"}]}'),
 ('unused','Unused','unused','socks',ARRAY['xray'],'{}');
 INSERT INTO outbounds(id,name,tag,protocol,kernel_support,proxy_tag) VALUES ('child','Child','child','socks',ARRAY['xray'],'jump');
 INSERT INTO route_policies(id,name,scope,status,default_outbound_tag,current_revision) VALUES
 ('r1','Direct','default','published','jump',1), ('r2','Member','member','published','child',1),
 ('r3','Admin','admin','published','direct',1);
 INSERT INTO route_policy_revisions(id,route_policy_id,revision,rules) VALUES
 ('rr1','r1',1,'[]'),('rr2','r2',1,'[]'),
 ('rr3','r3',1,'[{"disabled":true,"action":{"type":"route","target":"jump"}}]');
 INSERT INTO nodes(id,machine_id,name,protocol,server_port,status,current_revision,route_policy_id,member_route_policy_id,admin_route_policy_id) VALUES
 ('direct','m','Direct','socks',1000,'published',4,'r1','r2',NULL),
 ('chain','m','Chain','socks',1100,'published',4,NULL,'r2',NULL),
 ('unrelated','m','Unrelated','socks',1200,'published',4,NULL,NULL,'r3');
 UPDATE nodes SET attempted_revision=4,apply_status='failed',last_error='previous failure';`)
	if err != nil {
		t.Fatal(err)
	}
	name, tag, protocol, proxy, status := "New name", "jump", "socks", "", "active"
	kernels := []string{"XRAY", "xray"}
	input := domain.OutboundUpdate{Name: &name, Tag: &tag, Protocol: &protocol, ProxyTag: &proxy, KernelSupport: &kernels, Status: &status}
	same := json.RawMessage(`{"servers":[{"address":"old.test","port":1080.0,"unused":null}]}`)
	input.Settings = &same
	for range 2 {
		if _, err = s.UpdateOutbound(ctx, "root", input); err != nil {
			t.Fatal(err)
		}
	}
	// Adding support for an unused kernel cannot change any Xray specification.
	kernels = []string{"singbox", "xray"}
	if _, err = s.UpdateOutbound(ctx, "root", input); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveOutbound(ctx, "unused"); err != nil {
		t.Fatal(err)
	}
	var events int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM control_changes WHERE event_type='node.spec.replace'`).Scan(&events); err != nil || events != 0 {
		t.Fatalf("equivalent save, rename or archive sent %d events: %v", events, err)
	}
	next := json.RawMessage(`{"servers":[{"address":"new.test","port":1080}]}`)
	input.Settings = &next
	if _, err = s.UpdateOutbound(ctx, "root", input); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"direct", "chain", "unrelated"} {
		var revision, count int
		var status, message string
		if err = pool.QueryRow(ctx, `SELECT current_revision,apply_status,last_error,(SELECT count(*) FROM control_changes WHERE node_id=n.id AND event_type='node.spec.replace') FROM nodes n WHERE id=$1`, id).Scan(&revision, &status, &message, &count); err != nil {
			t.Fatal(err)
		}
		if id == "unrelated" {
			if count != 0 || revision != 4 || status != "failed" || message != "previous failure" {
				t.Fatalf("unrelated node changed: %d %d %q %q", count, revision, status, message)
			}
			continue
		}
		if count != 1 || revision != 5 || status != "" || message != "" {
			t.Fatalf("incorrect delivery for %s: %d %d %q %q", id, count, revision, status, message)
		}
		revisions, err := s.ListNodeRevisions(ctx, id)
		if err != nil || len(revisions) != 1 || !bytes.Contains(revisions[0].Snapshot, []byte("new.test")) || bytes.Contains(revisions[0].Snapshot, []byte("old.test")) {
			t.Fatalf("incorrect outbound snapshot for %s: %+v %v", id, revisions, err)
		}
	}
	disabled := "disabled"
	if _, err := s.UpdateOutbound(ctx, "root", domain.OutboundUpdate{Status: &disabled}); !errors.Is(err, ErrOutboundInUse) {
		t.Fatalf("disabled required upstream: %v", err)
	}
}

func TestDraftPolicyBindingsProtectAllSlotsPostgres(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	s := New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO admins(id,email,name,password_hash) VALUES('a','draft@example.test','Test','unused'); INSERT INTO machines(id,name) VALUES('m','Machine');`); err != nil {
		t.Fatal(err)
	}
	xray, err := s.CreateOutbound(ctx, domain.Outbound{Name: "Xray only", Tag: "only-xray", Protocol: "socks", Settings: json.RawMessage(`{"servers":[{"address":"proxy.test","port":1080}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	node, err := s.CreateNode(ctx, domain.NodeCreate{Name: "Live name", MachineID: "m", Protocol: "socks", ServerPort: 1080})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishNode(ctx, node.ID, "a"); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []string{"default", "admin", "member"} {
		t.Run(slot, func(t *testing.T) {
			policy, err := s.CreateRoutePolicy(ctx, slot, "", slot, "direct", "a", nil)
			if err != nil {
				t.Fatal(err)
			}
			edit := func(binding, kernel, name string) {
				t.Helper()
				update := domain.NodeUpdate{KernelType: &kernel, Name: &name}
				switch slot {
				case "default":
					update.RoutePolicyID = &binding
				case "admin":
					update.AdminRoutePolicyID = &binding
				case "member":
					update.MemberRoutePolicyID = &binding
				}
				if _, err := s.UpdateNode(ctx, node.ID, update); err != nil {
					t.Fatal(err)
				}
			}
			edit(policy.ID, "singbox", "Draft name")
			var bound *PolicyBindingError
			if err := s.ArchiveRoutePolicy(ctx, policy.ID); !errors.Is(err, ErrRoutePolicyInUse) || !errors.As(err, &bound) || len(bound.Nodes) != 1 {
				t.Fatalf("missing draft reference: %v", err)
			}
			if !slices.Contains(bound.Nodes, "Draft name（草稿）") {
				t.Fatalf("missing reference detail: %v", bound.Nodes)
			}
			scope := "member"
			if slot == "member" {
				scope = "admin"
			}
			disabled := "disabled"
			if _, err = s.UpdateRoutePolicy(ctx, policy.ID, "a", domain.RoutePolicyUpdate{Scope: &scope}); !errors.Is(err, ErrRoutePolicyScopeMismatch) {
				t.Fatalf("changed draft scope: %v", err)
			}
			if _, err = s.UpdateRoutePolicy(ctx, policy.ID, "a", domain.RoutePolicyUpdate{Status: &disabled}); !errors.Is(err, ErrRoutePolicyInUse) {
				t.Fatalf("disabled draft policy: %v", err)
			}
			if _, err = s.UpdateRoutePolicy(ctx, policy.ID, "a", domain.RoutePolicyUpdate{DefaultOutboundTag: &xray.Tag}); !errors.Is(err, ErrOutboundKernelUnsupported) {
				t.Fatalf("invalidated draft kernel: %v", err)
			}
			if _, err := s.PublishNode(ctx, node.ID, "a"); err != nil {
				t.Fatal(err)
			}
			edit("", "xray", "New draft")
			if err := s.ArchiveRoutePolicy(ctx, policy.ID); !errors.Is(err, ErrRoutePolicyInUse) {
				t.Fatalf("removed live reference while draft unbound: %v", err)
			}
			if _, err := s.PublishNode(ctx, node.ID, "a"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.UpdateRoutePolicy(ctx, policy.ID, "a", domain.RoutePolicyUpdate{Status: &disabled, Scope: &scope}); err != nil {
				t.Fatalf("unbound: %v", err)
			}
			if err := s.ArchiveRoutePolicy(ctx, policy.ID); err != nil {
				t.Fatalf("unbound archive: %v", err)
			}
		})
	}
}
