package store

import (
	"context"
	"regexp"
	"strings"

	"cpanel/internal/domain"
	"github.com/jackc/pgx/v5"
)

const legacyBatchRetryLimit = 2

// The old clients flatten curl stderr and installer stdout into a single line.
// Consume only complete, recognized transport diagnostics. Any unknown text,
// including an installer or verification error after a timeout, is terminal.
var legacyCurlFailure = regexp.MustCompile(`^curl: (?:\(28\) (?:Operation timed out|Connection timed out|Timeout was reached)(?: after [0-9]+ milliseconds)?(?: with [0-9]+ (?:out of [0-9]+ )?bytes received)?|` +
	`\(35\) TLS connect error: error:[0-9A-Fa-f]+:SSL routines::unexpected eof while reading|` +
	`\(56\) Recv failure: Connection reset by peer|` +
	`\(52\) Empty reply from server|` +
	`\(6\) Could not resolve host: [a-zA-Z0-9.-]+|` +
	`\(22\) The requested URL returned error: (?:408|429|5[0-9]{2}))(?: |$)`)

var legacyFetchFailure = regexp.MustCompile(`^(?:GitHub|panel) download failed for (?:release-manifest\.sha256(?:\.sig)?|agent-version\.txt|corade-install\.sh|corade-offline-linux\.tar\.gz) \(curl (?:[567]|16|18|28|35|52|55|56|92), HTTP [0-9]{3}\)(?: |$)`)

func legacyDownloadRetryable(installed, target, message string) bool {
	v := normalizeAgentVersionForComparison(installed)
	if (v != "2.0.15" && v != "2.0.16") || !fixedAgentBuild.MatchString(target) || !InstalledAgentIsNewer(target, installed) {
		return false
	}
	rest := strings.Join(strings.Fields(message), " ")
	// Truncated free-form logs are ambiguous. Fail closed unless every token
	// describes a known pre-install stage, ending in an explicit network error.
	for _, prefix := range []string{"[corade] detected init system: systemd ", "[corade] detected init system: openrc ", "[corade] downloading ClaraCora/CPP release " + target + " "} {
		rest = strings.TrimPrefix(rest, prefix)
	}
	networkFailure := false
	for rest != "" {
		match := legacyCurlFailure.FindString(rest)
		if match == "" {
			match = legacyFetchFailure.FindString(rest)
		}
		if match != "" {
			networkFailure = true
			rest = strings.TrimSpace(rest[len(match):])
			continue
		}
		prefix := "GitHub download unavailable; switching to the panel's signed CPP package for " + target + " "
		if after, ok := strings.CutPrefix(strings.TrimPrefix(rest, "[corade] "), prefix); ok {
			rest, networkFailure = after, false // Require evidence of a failure on this source.
			continue
		}
		return networkFailure && rest == "[corade] ERROR: panel upgrade failed; see the installer result above"
	}
	return networkFailure
}

// The authenticated heartbeat holds the machine row lock. Preserve every
// batch sharing its task and charge the attempts already recorded for those
// batches, including manual retries. A stand-alone task has no batch items.
// The caller validates the entire diagnostic against the legacy transport
// grammar before archiving it. URLs, credentials and arbitrary logs fail closed.
func retryLegacyBatchDownload(ctx context.Context, tx pgx.Tx, machine, task, target, diagnostic string) error {
	next := domain.MustID("upg")
	tag, err := tx.Exec(ctx, `WITH items AS (
		SELECT batch_id,machine_id,task_id,agent_version,status,updated_at FROM agent_upgrade_batch_items
		WHERE task_id=$2 AND machine_id=$1 AND status='failed'
	), archived AS (
		INSERT INTO agent_upgrade_previous_attempts(batch_id,machine_id,task_id,agent_version,status,error,ended_at)
		SELECT batch_id,machine_id,task_id,agent_version,status,$5,updated_at FROM items
		WHERE NOT EXISTS (SELECT 1 FROM items i JOIN agent_upgrade_previous_attempts a USING(batch_id,machine_id)
			GROUP BY i.batch_id,i.machine_id HAVING count(*) >= $4)
		RETURNING batch_id,machine_id
	) UPDATE agent_upgrade_batch_items i SET task_id=$3,status='queued',error='',updated_at=now()
		FROM archived a WHERE i.batch_id=a.batch_id AND i.machine_id=a.machine_id`, machine, task, next, legacyBatchRetryLimit, diagnostic)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, queueUpgradeSQL, machine, next, target)
	return err
}
