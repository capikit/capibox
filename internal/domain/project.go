package domain

import (
	"strings"
	"time"
)

// Project groups what belongs together inside a workspace: the containers,
// domains and volumes of one product, for example.
type Project struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// NoProject, in the place of a project's name, is no project.
const NoProject = "none"

// ValidName checks a project's name.
func ValidName(field, name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", Invalid(field, "required")
	case len(name) > 200:
		return "", Invalid(field, "too long")
	case strings.ContainsAny(name, "/\\"):
		return "", Invalid(field, "cannot contain / or \\")
	case strings.EqualFold(name, NoProject):
		return "", Invalid(field, "none is what something in no project says; choose another name")
	}
	return name, nil
}
