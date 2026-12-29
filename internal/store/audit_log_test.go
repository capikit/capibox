package store

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/capikit/capibox/internal/domain"
)

// A name too long for its column is cut at a whole letter: the other databases
// refuse half of one, and the event with it.
func TestAuditLongNames(t *testing.T) { checkAuditLongNames(t, newStore(t)) }

func TestAuditLongNamesElsewhere(t *testing.T) { checkAuditLongNames(t, elsewhere(t)) }

func checkAuditLongNames(t *testing.T, st *Store) {
	ctx := context.Background()
	ws := "audit-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	fits, half := strings.Repeat("a", 198)+"é", strings.Repeat("a", 199)
	for name, want := range map[string]string{"Ana": "Ana", fits: fits, half + "é": half, half + "é and more": half} {
		must(t, st.Audit(ctx, domain.AuditEvent{WorkspaceID: ws, Action: "container.create", Target: name, TargetName: name}))
		got, err := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws, Limit: 1})
		if err != nil || len(got) != 1 || got[0].TargetName != want || got[0].Target != want {
			t.Errorf("%d bytes: %v %v", len(name), got, err)
		}
	}
}
