package project

import (
	"time"

	"github.com/bdsplatform/platform/backend/libs/authz"
	"github.com/bdsplatform/platform/backend/libs/database"
)

// Role is a project membership role. ProjectAdmin manages the project and its
// members; Developer can deploy workloads; Viewer is read-only.
type Role string

const (
	RoleAdmin     Role = "admin"
	RoleDeveloper Role = "developer"
	RoleViewer    Role = "viewer"
)

// Valid reports whether r is a known project role. "deployer" is accepted as
// an alias of "developer" (see Normalize) so API callers using either name work.
func (r Role) Valid() bool {
	switch r {
	case RoleAdmin, RoleDeveloper, RoleViewer:
		return true
	default:
		return false
	}
}

// Normalize maps API-facing role aliases onto the canonical stored role.
// "deployer" is accepted as a synonym for "developer".
func (r Role) Normalize() Role {
	if r == "deployer" {
		return RoleDeveloper
	}
	return r
}

// Visibility controls who can see a project besides its owner/members.
type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityOrg     Visibility = "org"
)

func (v Visibility) Valid() bool {
	switch v {
	case VisibilityPrivate, VisibilityOrg, "":
		return true
	default:
		return false
	}
}

// toAuthzRole maps a project membership role to the platform RBAC project role.
func (r Role) toAuthzRole() authz.ProjectRole {
	switch r.Normalize() {
	case RoleAdmin:
		return authz.ProjectAdmin
	case RoleDeveloper:
		return authz.ProjectDeveloper
	default:
		return authz.ProjectViewer
	}
}

// fromAuthzRole maps the platform RBAC project role back to the project
// service's own Role type (used when a membership row's role is loaded
// through the shared authz package).
func fromAuthzRole(r authz.ProjectRole) Role {
	switch r {
	case authz.ProjectAdmin:
		return RoleAdmin
	case authz.ProjectDeveloper:
		return RoleDeveloper
	default:
		return RoleViewer
	}
}

// Project statuses.
const (
	ProjectStatusActive   = "active"
	ProjectStatusArchived = "archived"
)

// Project is a development workspace within an organization.
type Project struct {
	database.TenantModel
	Name        string  `db:"name"`
	Slug        string  `db:"slug"`
	Description *string `db:"description"`
	Status      string  `db:"status"`
	CreatedBy   *string `db:"created_by"`
	// OwnerID is the user who owns this project/workspace. Backfilled from
	// CreatedBy for pre-existing rows (migration 0005).
	OwnerID *string `db:"owner_id"`
	// Visibility controls whether other org members (who are not the owner or
	// an explicit project member) can see this project. New projects default
	// to "private"; projects that existed before this feature were backfilled
	// to "org" so nothing already shared becomes invisible.
	Visibility string `db:"visibility"`
}

// Member is a user's membership in a project.
type Member struct {
	database.TenantModel
	ProjectID string  `db:"project_id"`
	UserID    string  `db:"user_id"`
	Role      Role    `db:"role"`
	AddedBy   *string `db:"added_by"`
}

// ----------------------------------------------------------------------------
// Request / response DTOs
// ----------------------------------------------------------------------------

type CreateProjectRequest struct {
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description,omitempty"`
	// Visibility defaults to "private" (the caller's own workspace) when omitted.
	Visibility Visibility `json:"visibility,omitempty"`
}

type UpdateProjectRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	// Reason is required when the caller is authorized only via an org-role
	// override (i.e. has no project membership of their own).
	Reason *string `json:"reason,omitempty"`
}

type AddMemberRequest struct {
	UserID string  `json:"userId"`
	Role   Role    `json:"role"`
	Reason *string `json:"reason,omitempty"`
}

type ChangeRoleRequest struct {
	Role   Role    `json:"role"`
	Reason *string `json:"reason,omitempty"`
}

// ProjectView is the public projection of a project.
type ProjectView struct {
	ID          string    `json:"id"`
	OrgID       string    `json:"organizationId"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	OwnerID     string    `json:"ownerId,omitempty"`
	Visibility  string    `json:"visibility"`
	CreatedAt   time.Time `json:"createdAt"`
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func toProjectView(p *Project) ProjectView {
	return ProjectView{
		ID:          p.ID,
		OrgID:       p.OrgID,
		Name:        p.Name,
		Slug:        p.Slug,
		Description: deref(p.Description),
		Status:      p.Status,
		OwnerID:     deref(p.OwnerID),
		Visibility:  p.Visibility,
		CreatedAt:   p.CreatedAt,
	}
}

// MemberView is the public projection of a project membership.
type MemberView struct {
	UserID    string    `json:"userId"`
	Role      Role      `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
}

func toMemberView(m Member) MemberView {
	return MemberView{UserID: m.UserID, Role: m.Role, CreatedAt: m.CreatedAt}
}
