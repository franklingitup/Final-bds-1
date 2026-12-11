package project

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/bdsplatform/platform/backend/libs/authz"
	"github.com/bdsplatform/platform/backend/libs/database"
	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
	"github.com/bdsplatform/platform/backend/libs/events"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

// Deps are the project service dependencies.
type Deps struct {
	Projects   ProjectStore
	Members    MemberStore
	OrgMembers authz.OrgMemberStore // For org membership authorization
	Outbox     events.Outbox
	Tenant     TenantRunner
	Authorizer authz.Authorizer
	Logger     *slog.Logger
	Now        func() time.Time
}

// Service implements the project domain logic.
type Service struct {
	projects   ProjectStore
	members    MemberStore
	orgMembers authz.OrgMemberStore
	outbox     events.Outbox
	tenant     TenantRunner
	authorizer authz.Authorizer
	authSvc    *authz.AuthorizationService
	log        *slog.Logger
	now        func() time.Time
}

// NewService wires a project Service.
func NewService(d Deps) *Service {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Authorizer == nil {
		d.Authorizer = authz.NewPolicyAuthorizer()
	}
	authSvc := authz.NewAuthorizationService(d.Tenant, d.OrgMembers, d.Authorizer).
		WithProjectMembers(&memberStoreAdapter{members: d.Members})
	return &Service{
		projects:   d.Projects,
		members:    d.Members,
		orgMembers: d.OrgMembers,
		outbox:     d.Outbox,
		tenant:     d.Tenant,
		authorizer: d.Authorizer,
		authSvc:    authSvc,
		log:        d.Logger,
		now:        d.Now,
	}
}

// memberStoreAdapter adapts the project service's own MemberStore to the
// authz.ProjectMemberStore interface, so AuthorizeProjectMember can see
// project-level roles without a second, separate store implementation.
type memberStoreAdapter struct{ members MemberStore }

func (a *memberStoreAdapter) GetProjectMember(ctx context.Context, projectID, userID string) (*authz.ProjectMember, error) {
	m, err := a.members.GetByUser(ctx, projectID, userID)
	if err != nil {
		return nil, err
	}
	return &authz.ProjectMember{OrgID: m.OrgID, ProjectID: m.ProjectID, UserID: m.UserID, Role: m.Role.toAuthzRole()}, nil
}

// ----------------------------------------------------------------------------
// Projects
// ----------------------------------------------------------------------------

// CreateProject creates a project and makes the caller its admin/owner.
// SECURITY: Any active org member may create a project -- it becomes their
// own private workspace by default (visibility="private"), so this does not
// grant access to anyone else's resources. Org owners/admins may still
// optionally create an org-visible project by passing visibility="org".
func (s *Service) CreateProject(ctx context.Context, orgID, userID string, req CreateProjectRequest) (*Project, error) {
	// SECURITY: Verify caller is an active org member who may create projects.
	if _, err := s.authSvc.AuthorizeOrgMember(ctx, orgID, userID, authz.ActionCreateProject); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	if err := validateName(name); err != nil {
		return nil, err
	}
	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	if !slugPattern.MatchString(slug) {
		return nil, apperrors.Validation("slug must be 2-64 chars of lowercase letters, digits, or hyphens")
	}
	if !req.Visibility.Valid() {
		return nil, apperrors.Validation("visibility must be \"private\" or \"org\"")
	}
	visibility := req.Visibility
	if visibility == "" {
		visibility = VisibilityPrivate
	}

	p := &Project{
		Name:       name,
		Slug:       slug,
		Status:     ProjectStatusActive,
		CreatedBy:  &userID,
		OwnerID:    &userID,
		Visibility: string(visibility),
	}
	p.OrgID = orgID
	if req.Description != nil {
		d := strings.TrimSpace(*req.Description)
		p.Description = &d
	}

	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		if err := s.projects.Create(ctx, p); err != nil {
			if apperrors.From(err).Code == apperrors.CodeConflict {
				return errSlugTaken
			}
			return err
		}
		// Creator becomes project admin.
		member := &Member{ProjectID: p.ID, UserID: userID, Role: RoleAdmin, AddedBy: &userID}
		member.OrgID = orgID
		if err := s.members.Create(ctx, member); err != nil {
			return err
		}
		return s.enqueue(ctx, EventProjectCreated, orgID, projectCreatedPayload{
			ProjectID: p.ID, Name: p.Name, Slug: p.Slug, Description: deref(p.Description), CreatedBy: userID,
			Visibility: p.Visibility,
		}, events.WithActor(events.Actor{Type: "user", ID: userID}),
			events.WithResource(events.Resource{Type: "project", ID: p.ID}))
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// GetProject returns a project.
// SECURITY: Requires org membership. A private project is only readable by
// its owner, an explicit project member, or an org owner/admin acting via the
// audited override (logged, no reason required for reads).
func (s *Service) GetProject(ctx context.Context, orgID, userID, projectID string) (*Project, error) {
	orgRole, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID)
	if err != nil {
		return nil, err
	}

	var p *Project
	err = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		p, err = s.projects.GetByID(ctx, projectID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.checkReadAccess(ctx, orgID, userID, orgRole, p); err != nil {
		return nil, err
	}
	return p, nil
}

// GetProjectBySlug returns a project by its slug within an organization.
// SECURITY: see GetProject.
func (s *Service) GetProjectBySlug(ctx context.Context, orgID, userID, slug string) (*Project, error) {
	orgRole, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID)
	if err != nil {
		return nil, err
	}

	var p *Project
	err = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		p, err = s.projects.GetBySlug(ctx, slug)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.checkReadAccess(ctx, orgID, userID, orgRole, p); err != nil {
		return nil, err
	}
	return p, nil
}

// checkReadAccess enforces visibility on a single project read. Org-visible
// projects are always readable by any active org member. Private projects are
// readable by their owner, any explicit project member, or an org owner/admin
// via the override (which is logged but requires no reason, per design).
func (s *Service) checkReadAccess(ctx context.Context, orgID, userID string, orgRole authz.OrgRole, p *Project) error {
	if p.Visibility != string(VisibilityPrivate) {
		return nil
	}
	if p.OwnerID != nil && *p.OwnerID == userID {
		return nil
	}
	var isMember bool
	_ = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		if _, err := s.members.GetByUser(ctx, p.ID, userID); err == nil {
			isMember = true
		}
		return nil
	})
	if isMember {
		return nil
	}
	if orgRole != authz.OrgOwner && orgRole != authz.OrgAdmin {
		return apperrors.NotFound("project not found")
	}
	// Org-role override read: allowed, logged, no reason required.
	_ = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		return s.enqueue(ctx, EventProjectReadOverride, orgID, projectReadOverridePayload{
			ProjectID: p.ID, ReadBy: userID, ActorRole: orgRole,
		}, events.WithActor(events.Actor{Type: "user", ID: userID}),
			events.WithResource(events.Resource{Type: "project", ID: p.ID}))
	})
	return nil
}

// ListProjects returns a paginated list of projects visible to the caller:
// org-visible projects, plus any private project the caller owns or belongs
// to. Other members' private projects/workspaces do not appear.
func (s *Service) ListProjects(ctx context.Context, orgID, userID string, page database.PageRequest) (database.Page[Project], error) {
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return database.Page[Project]{}, err
	}

	var out database.Page[Project]
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		out, err = s.projects.List(ctx, userID, page)
		return err
	})
	return out, err
}

// UpdateProject updates mutable project fields. Requires project:manage,
// either via direct project membership or an audited org-admin override
// (which requires req.Reason).
func (s *Service) UpdateProject(ctx context.Context, orgID, userID, projectID string, req UpdateProjectRequest) (*Project, error) {
	auth, err := s.authorize(ctx, orgID, userID, projectID, authz.ActionManageProject)
	if err != nil {
		return nil, err
	}
	if auth.IsOverride && !hasReason(req.Reason) {
		return nil, errReasonRequired
	}

	var p *Project
	err = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		p, err = s.projects.GetByID(ctx, projectID)
		if err != nil {
			return err
		}
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if err := validateName(name); err != nil {
				return err
			}
			p.Name = name
		}
		if req.Description != nil {
			d := strings.TrimSpace(*req.Description)
			p.Description = &d
		}
		if err := s.projects.Update(ctx, p); err != nil {
			return err
		}
		return s.enqueue(ctx, EventProjectUpdated, orgID, projectUpdatedPayload{
			ProjectID: p.ID, Name: p.Name, Description: deref(p.Description),
			Override: auth.toOverridePayload(req.Reason),
		}, events.WithActor(events.Actor{Type: "user", ID: userID}),
			events.WithResource(events.Resource{Type: "project", ID: p.ID}))
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// DeleteProject deletes a project. Requires project:manage, either via direct
// project membership or an audited org-admin override (which requires reason).
func (s *Service) DeleteProject(ctx context.Context, orgID, userID, projectID, reason string) error {
	auth, err := s.authorize(ctx, orgID, userID, projectID, authz.ActionManageProject)
	if err != nil {
		return err
	}
	if auth.IsOverride && !hasReason(&reason) {
		return errReasonRequired
	}
	return s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		if err := s.projects.Delete(ctx, projectID); err != nil {
			return err
		}
		return s.enqueue(ctx, EventProjectDeleted, orgID, projectDeletedPayload{
			ProjectID: projectID, DeletedBy: userID,
			Override: auth.toOverridePayload(&reason),
		}, events.WithActor(events.Actor{Type: "user", ID: userID}),
			events.WithResource(events.Resource{Type: "project", ID: projectID}))
	})
}

// ----------------------------------------------------------------------------
// Memberships
// ----------------------------------------------------------------------------

// AddMember adds a user to the project. Requires project:manage, either via
// direct project membership or an audited org-admin override (which requires
// req.Reason). "deployer" is accepted as an alias for "developer".
func (s *Service) AddMember(ctx context.Context, orgID, callerID, projectID string, req AddMemberRequest) (*Member, error) {
	auth, err := s.authorize(ctx, orgID, callerID, projectID, authz.ActionManageProject)
	if err != nil {
		return nil, err
	}
	if auth.IsOverride && !hasReason(req.Reason) {
		return nil, errReasonRequired
	}
	req.Role = req.Role.Normalize()
	if !req.Role.Valid() {
		return nil, apperrors.Validation("invalid role")
	}

	m := &Member{ProjectID: projectID, UserID: req.UserID, Role: req.Role, AddedBy: &callerID}
	m.OrgID = orgID

	err = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		if err := s.members.Create(ctx, m); err != nil {
			if apperrors.From(err).Code == apperrors.CodeConflict {
				return errMemberExists
			}
			return err
		}
		return s.enqueue(ctx, EventMemberAdded, orgID, memberAddedPayload{
			ProjectID: projectID, UserID: req.UserID, Role: req.Role, AddedBy: callerID,
			Override: auth.toOverridePayload(req.Reason),
		}, events.WithActor(events.Actor{Type: "user", ID: callerID}),
			events.WithResource(events.Resource{Type: "project_member", ID: m.ID}))
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// RemoveMember removes a user from the project. Requires project:manage,
// either via direct project membership or an audited org-admin override
// (which requires reason). The last admin cannot be removed.
func (s *Service) RemoveMember(ctx context.Context, orgID, callerID, projectID, targetUserID, reason string) error {
	auth, err := s.authorize(ctx, orgID, callerID, projectID, authz.ActionManageProject)
	if err != nil {
		return err
	}
	if auth.IsOverride && !hasReason(&reason) {
		return errReasonRequired
	}
	return s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		target, err := s.members.GetByUser(ctx, projectID, targetUserID)
		if err != nil {
			if database.IsNotFound(err) {
				return apperrors.NotFound("member not found")
			}
			return err
		}
		// Prevent removing the last admin.
		if target.Role == RoleAdmin {
			page, err := s.members.List(ctx, projectID, database.PageRequest{Limit: 100})
			if err != nil {
				return err
			}
			adminCount := 0
			for _, m := range page.Items {
				if m.Role == RoleAdmin {
					adminCount++
				}
			}
			if adminCount <= 1 {
				return errLastAdmin
			}
		}
		if err := s.members.Delete(ctx, projectID, targetUserID); err != nil {
			return err
		}
		return s.enqueue(ctx, EventMemberRemoved, orgID, memberRemovedPayload{
			ProjectID: projectID, UserID: targetUserID, RemovedBy: callerID,
			Override: auth.toOverridePayload(&reason),
		}, events.WithActor(events.Actor{Type: "user", ID: callerID}),
			events.WithResource(events.Resource{Type: "project_member", ID: target.ID}))
	})
}

// ChangeRole changes a member's role. Requires project:manage, either via
// direct project membership or an audited org-admin override (which requires
// reason). The last admin cannot be demoted. "deployer" is accepted as an
// alias for "developer".
func (s *Service) ChangeRole(ctx context.Context, orgID, callerID, projectID, targetUserID string, newRole Role, reason string) (*Member, error) {
	newRole = newRole.Normalize()
	if !newRole.Valid() {
		return nil, apperrors.Validation("invalid role")
	}
	auth, err := s.authorize(ctx, orgID, callerID, projectID, authz.ActionManageProject)
	if err != nil {
		return nil, err
	}
	if auth.IsOverride && !hasReason(&reason) {
		return nil, errReasonRequired
	}

	var updated *Member
	err = s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		target, err := s.members.GetByUser(ctx, projectID, targetUserID)
		if err != nil {
			if database.IsNotFound(err) {
				return apperrors.NotFound("member not found")
			}
			return err
		}
		oldRole := target.Role
		if oldRole == newRole {
			updated = target
			return nil
		}
		// Prevent demoting the last admin.
		if oldRole == RoleAdmin && newRole != RoleAdmin {
			page, err := s.members.List(ctx, projectID, database.PageRequest{Limit: 100})
			if err != nil {
				return err
			}
			adminCount := 0
			for _, m := range page.Items {
				if m.Role == RoleAdmin {
					adminCount++
				}
			}
			if adminCount <= 1 {
				return errLastAdmin
			}
		}
		if err := s.members.UpdateRole(ctx, projectID, targetUserID, newRole); err != nil {
			return err
		}
		target.Role = newRole
		updated = target
		return s.enqueue(ctx, EventRoleChanged, orgID, roleChangedPayload{
			ProjectID: projectID, UserID: targetUserID, OldRole: oldRole, NewRole: newRole, ChangedBy: callerID,
			Override: auth.toOverridePayload(&reason),
		}, events.WithActor(events.Actor{Type: "user", ID: callerID}),
			events.WithResource(events.Resource{Type: "project_member", ID: target.ID}))
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// ListMembers returns a paginated list of project members.
// SECURITY: Requires org membership to list project members.
func (s *Service) ListMembers(ctx context.Context, orgID, userID, projectID string, page database.PageRequest) (database.Page[Member], error) {
	// SECURITY: Verify caller is org member
	if _, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID); err != nil {
		return database.Page[Member]{}, err
	}

	var out database.Page[Member]
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		var err error
		out, err = s.members.List(ctx, projectID, page)
		return err
	})
	return out, err
}

// ----------------------------------------------------------------------------
// Authorization helpers
// ----------------------------------------------------------------------------

// authResult captures the outcome of a project authorization check: the
// caller's direct project role (if any) and the org role that was consulted,
// plus whether the action was only authorized through the org-admin override
// (i.e. the caller has no project membership row of their own).
type authResult struct {
	ProjectRole Role
	OrgRole     authz.OrgRole
	IsOverride  bool
}

// toOverridePayload builds the audit payload fragment for an action,
// capturing the reason only when this was in fact an override.
func (a authResult) toOverridePayload(reason *string) override {
	if !a.IsOverride {
		return override{}
	}
	return override{IsOverride: true, ActorRole: a.OrgRole, Reason: deref(reason)}
}

func hasReason(reason *string) bool {
	return reason != nil && strings.TrimSpace(*reason) != ""
}

// authorize checks whether userID may perform action on projectID.
//
// SECURITY (fix): this delegates to authz.AuthorizeProjectMember, which
// consults the caller's ORG role (OrgOwner/OrgAdmin) before falling back to
// their direct project membership role. Previously this method only checked
// project_members and returned errNotMember immediately when no row existed,
// so org owners/admins without a project_members row could never manage a
// project they did not create -- that bug is what this fixes. Callers that
// are authorized purely via their org role, with no project membership row
// of their own, are reported back as IsOverride=true so the caller can
// enforce the audited-reason requirement and tag the resulting event.
func (s *Service) authorize(ctx context.Context, orgID, userID, projectID string, action authz.Action) (authResult, error) {
	var res authResult
	// Look up direct project membership (if any) first, purely for override
	// detection and audit metadata -- NOT as the sole authorization check.
	err := s.tenant.WithTenant(ctx, orgID, func(ctx context.Context) error {
		m, err := s.members.GetByUser(ctx, projectID, userID)
		if err == nil {
			res.ProjectRole = m.Role
			return nil
		}
		if database.IsNotFound(err) {
			return nil
		}
		return err
	})
	if err != nil {
		return authResult{}, err
	}

	// Confirms active org membership and records the org role for auditing,
	// independent of whether it ends up granting the action.
	orgRole, err := s.authSvc.AuthorizeOrgRead(ctx, orgID, userID)
	if err != nil {
		return authResult{}, err
	}
	res.OrgRole = orgRole

	// The real authorization decision: org role first, project role fallback.
	if _, err := s.authSvc.AuthorizeProjectMember(ctx, orgID, projectID, userID, action); err != nil {
		return authResult{}, err
	}
	res.IsOverride = res.ProjectRole == ""
	return res, nil
}

func validateName(name string) error {
	if l := len(name); l < 2 || l > 64 {
		return apperrors.Validation("name must be between 2 and 64 characters")
	}
	return nil
}
