// Package authz provides role-based access control with tenant isolation.
// This file provides shared organization membership authorization helpers.

package authz

import (
	"context"

	"github.com/bdsplatform/platform/backend/libs/database"
	"github.com/bdsplatform/platform/backend/libs/errors"
)

// OrgMember represents an organization membership.
type OrgMember struct {
	OrgID  string
	UserID string
	Role   OrgRole
	Status string
}

// ProjectMember represents a project membership.
type ProjectMember struct {
	OrgID     string
	ProjectID string
	UserID    string
	Role      ProjectRole
}

// OrgMemberStore retrieves organization membership. Used by authorization helpers.
type OrgMemberStore interface {
	GetOrgMember(ctx context.Context, userID string) (*OrgMember, error)
}

// ProjectMemberStore retrieves project membership. Used by authorization helpers.
type ProjectMemberStore interface {
	GetProjectMember(ctx context.Context, projectID, userID string) (*ProjectMember, error)
}

// TenantRunner runs functions within a tenant-scoped transaction.
type TenantRunner interface {
	WithTenant(ctx context.Context, orgID string, fn database.TxFunc) error
}

// AuthorizationService provides reusable authorization methods.
type AuthorizationService struct {
	tenant         TenantRunner
	orgMembers     OrgMemberStore
	projectMembers ProjectMemberStore
	authorizer     Authorizer
}

// NewAuthorizationService creates a new authorization service.
func NewAuthorizationService(tenant TenantRunner, orgMembers OrgMemberStore, authorizer Authorizer) *AuthorizationService {
	if authorizer == nil {
		authorizer = NewPolicyAuthorizer()
	}
	return &AuthorizationService{
		tenant:     tenant,
		orgMembers: orgMembers,
		authorizer: authorizer,
	}
}

// WithProjectMembers adds project member lookup capability.
func (s *AuthorizationService) WithProjectMembers(pm ProjectMemberStore) *AuthorizationService {
	s.projectMembers = pm
	return s
}

// AuthorizeOrgMember verifies the caller is a member of the organization and has
// the required permission for the action. Returns the member's role on success.
//
// This is the primary authorization entry point for org-scoped operations.
// It enforces:
//  1. Caller is an org member (membership check within tenant context)
//  2. Caller has sufficient role for the action (RBAC check)
//  3. Tenant isolation (orgID matches throughout)
func (s *AuthorizationService) AuthorizeOrgMember(ctx context.Context, orgID, userID string, action Action) (OrgRole, error) {
	if orgID == "" {
		return "", errors.Validation("organization ID is required")
	}
	if userID == "" {
		return "", errors.Validation("user ID is required")
	}
	if role, handled, err := authorizeServiceAccount(ctx, orgID, userID, action); handled {
		return role, err
	}

	var member *OrgMember
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		m, err := s.orgMembers.GetOrgMember(ctx, userID)
		if err != nil {
			if database.IsNotFound(err) {
				return errors.Forbidden("not a member of this organization")
			}
			return err
		}
		member = m
		return nil
	})
	if err != nil {
		return "", err
	}

	// Verify member status is active
	if member.Status != "active" {
		return "", errors.Forbidden("membership is suspended")
	}

	// Build principal and check authorization
	principal := Principal{
		UserID:   userID,
		OrgID:    orgID,
		OrgRoles: []OrgRole{member.Role},
	}
	if err := s.authorizer.Authorize(ctx, principal, AccessRequest{Action: action, OrgID: orgID}); err != nil {
		return member.Role, err
	}

	return member.Role, nil
}

// AuthorizeOrgRead is a convenience wrapper for read-only org operations.
// It verifies org membership but does not require a specific action - any member can read.
func (s *AuthorizationService) AuthorizeOrgRead(ctx context.Context, orgID, userID string) (OrgRole, error) {
	if orgID == "" {
		return "", errors.Validation("organization ID is required")
	}
	if userID == "" {
		return "", errors.Validation("user ID is required")
	}
	if role, handled, err := authorizeServiceAccount(ctx, orgID, userID, "org:read"); handled {
		return role, err
	}

	var member *OrgMember
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		m, err := s.orgMembers.GetOrgMember(ctx, userID)
		if err != nil {
			if database.IsNotFound(err) {
				return errors.Forbidden("not a member of this organization")
			}
			return err
		}
		member = m
		return nil
	})
	if err != nil {
		return "", err
	}

	// Verify member status is active
	if member.Status != "active" {
		return "", errors.Forbidden("membership is suspended")
	}

	return member.Role, nil
}

// AuthorizeProjectMember verifies the caller can perform the action on a project.
// It checks org-level roles first (OrgOwner/OrgAdmin can access any project), then
// falls back to project-level roles if the user has project membership.
//
// Returns the user's project role (empty string if authorized via org role only).
//
// This is the primary authorization entry point for project-scoped operations.
// It enforces:
//  1. Caller is an org member (membership check within tenant context)
//  2. Caller has sufficient org role OR project role for the action (RBAC check)
//  3. Tenant isolation (orgID matches throughout)
func (s *AuthorizationService) AuthorizeProjectMember(ctx context.Context, orgID, projectID, userID string, action Action) (ProjectRole, error) {
	if orgID == "" {
		return "", errors.Validation("organization ID is required")
	}
	if projectID == "" {
		return "", errors.Validation("project ID is required")
	}
	if userID == "" {
		return "", errors.Validation("user ID is required")
	}
	if _, handled, err := authorizeServiceAccount(ctx, orgID, userID, action); handled {
		return "", err
	}

	var orgMember *OrgMember
	var projectMember *ProjectMember
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		// Get org membership (required)
		m, err := s.orgMembers.GetOrgMember(ctx, userID)
		if err != nil {
			if database.IsNotFound(err) {
				return errors.Forbidden("not a member of this organization")
			}
			return err
		}
		orgMember = m

		// Get project membership (optional - OrgOwner/OrgAdmin don't need it)
		if s.projectMembers != nil {
			pm, err := s.projectMembers.GetProjectMember(ctx, projectID, userID)
			if err != nil && !database.IsNotFound(err) {
				return err
			}
			projectMember = pm // nil if not a project member
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	// Verify org member status is active
	if orgMember.Status != "active" {
		return "", errors.Forbidden("membership is suspended")
	}

	// Build principal with org roles and project roles (if any)
	principal := Principal{
		UserID:   userID,
		OrgID:    orgID,
		OrgRoles: []OrgRole{orgMember.Role},
	}
	if projectMember != nil {
		principal.ProjectRoles = map[string]ProjectRole{projectID: projectMember.Role}
	}

	// Authorize - PolicyAuthorizer checks org roles first, then project roles
	if err := s.authorizer.Authorize(ctx, principal, AccessRequest{
		Action:    action,
		OrgID:     orgID,
		ProjectID: projectID,
	}); err != nil {
		return "", err
	}

	// Return project role (empty if authorized via org role only)
	if projectMember != nil {
		return projectMember.Role, nil
	}
	return "", nil
}

func authorizeServiceAccount(ctx context.Context, orgID, userID string, action Action) (OrgRole, bool, error) {
	principal, ok := PrincipalFromContext(ctx)
	if !ok || !principal.ServiceAccount {
		return "", false, nil
	}
	if principal.UserID != userID || principal.OrgID == "" || principal.OrgID != orgID {
		return "", true, errors.Forbidden("service account is not authorized for this organization")
	}
	for _, scope := range principal.Scopes {
		if scope == "*" || scope == string(action) {
			return OrgAdmin, true, nil
		}
	}
	return "", true, errors.Forbidden("service account token lacks required scope")
}

// OrgMemberRepo implements OrgMemberStore using PostgreSQL.
type OrgMemberRepo struct {
	db *database.DB
}

// NewOrgMemberRepo creates a new org member repository.
func NewOrgMemberRepo(db *database.DB) *OrgMemberRepo {
	return &OrgMemberRepo{db: db}
}

// GetOrgMember retrieves org membership by user ID (must run within tenant context).
func (r *OrgMemberRepo) GetOrgMember(ctx context.Context, userID string) (*OrgMember, error) {
	const sql = `
		SELECT org_id, user_id, role, status
		FROM organization_members
		WHERE user_id = $1`

	row := r.db.Conn(ctx).QueryRow(ctx, sql, userID)

	var m OrgMember
	var rawRole string
	err := row.Scan(&m.OrgID, &m.UserID, &rawRole, &m.Status)
	if err != nil {
		return nil, database.MapError(err)
	}
	m.Role = normalizeOrgRole(rawRole)
	return &m, nil
}

// normalizeOrgRole maps the tenant service's stored membership role (which
// uses "owner"/"admin"/"developer"/"viewer", see services/tenant/internal
// Role) onto the shared RBAC matrix's OrgRole values (which use "member" and
// "auditor" for the two non-privileged tiers). Without this mapping, callers
// reading organization_members.role directly -- as this adapter does, via a
// shared DB connection rather than the tenant service's own API -- would
// compare "developer"/"viewer" against a policy matrix that only knows
// "member"/"auditor" and silently deny every action for non-admin members.
// This must stay in lockstep with tenant's own Role.toAuthzRole mapping.
func normalizeOrgRole(raw string) OrgRole {
	switch raw {
	case string(OrgOwner):
		return OrgOwner
	case string(OrgAdmin):
		return OrgAdmin
	case "developer":
		return RoleMember
	default:
		// "viewer", or any other non-privileged/unrecognized role, maps onto
		// the read-only Auditor bucket -- matching tenant's default case.
		return OrgAuditor
	}
}

// ProjectMemberRepo implements ProjectMemberStore using PostgreSQL.
type ProjectMemberRepo struct {
	db *database.DB
}

// NewProjectMemberRepo creates a new project member repository.
func NewProjectMemberRepo(db *database.DB) *ProjectMemberRepo {
	return &ProjectMemberRepo{db: db}
}

// GetProjectMember retrieves project membership (must run within tenant context).
func (r *ProjectMemberRepo) GetProjectMember(ctx context.Context, projectID, userID string) (*ProjectMember, error) {
	const sql = `
		SELECT org_id, project_id, user_id, role
		FROM project_members
		WHERE project_id = $1 AND user_id = $2`

	row := r.db.Conn(ctx).QueryRow(ctx, sql, projectID, userID)

	var m ProjectMember
	err := row.Scan(&m.OrgID, &m.ProjectID, &m.UserID, &m.Role)
	if err != nil {
		return nil, database.MapError(err)
	}
	return &m, nil
}
