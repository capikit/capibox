package domain

import "time"

// Actors of audit events.
const (
	ActorUser   = "user"   // a person, through the UI or an API key
	ActorAgent  = "agent"  // an agent acting for a person
	ActorSystem = "system" // capibox itself (updates, backups, manifests)
)

// AuditEvent records who did what, where.
type AuditEvent struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspaceId"`
	ProjectID   string         `json:"projectId,omitempty"`
	UserID      string         `json:"userId,omitempty"`
	UserName    string         `json:"userName,omitempty"`
	Actor       string         `json:"actor"`
	Action      string         `json:"action"`
	Target      string         `json:"target,omitempty"`
	TargetName  string         `json:"targetName,omitempty"`
	IP          string         `json:"ip,omitempty"`
	Via         string         `json:"via,omitempty"` // ui | api-key | mcp
	Details     map[string]any `json:"details,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
}

// AuditQuery filters audit events. Zero values mean "any".
type AuditQuery struct {
	WorkspaceID  string
	ProjectID    string
	Actor        string
	ActionPrefix string // e.g. "container." or "user."; several with commas
	Before       time.Time
	Limit        int
}
