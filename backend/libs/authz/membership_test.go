package authz

import (
	"context"
	"testing"

	"github.com/bdsplatform/platform/backend/libs/database"
	"github.com/bdsplatform/platform/backend/libs/errors"
)

// fakeTenantRunner implements TenantRunner for testing.
type fakeTenantRunner struct{}

func (f *fakeTenantRunner) WithTenant(ctx context.Context, orgID string, fn database.TxFunc) error {
	return fn(ctx)
}

// fakeOrgMemberStore implements OrgMemberStore for testing.
type fakeOrgMemberStore struct {
	members map[string]*OrgMember // userID -> member
}

func newFakeOrgMemberStore() *fakeOrgMemberStore {
	return &fakeOrgMemberStore{members: make(map[string]*OrgMember)}
}

func (f *fakeOrgMemberStore) GetOrgMember(ctx context.Context, userID string) (*OrgMember, error) {
	m, ok := f.members[userID]
	if !ok {
		return nil, errors.NotFound("member not found")
	}
	return m, nil
}

func (f *fakeOrgMemberStore) addMember(userID, orgID string, role OrgRole, status string) {
	f.members[userID] = &OrgMember{
		OrgID:  orgID,
		UserID: userID,
		Role:   role,
		Status: status,
	}
}

type fakeProjectMemberStore struct {
	members map[string]*ProjectMember
}

func (f *fakeProjectMemberStore) GetProjectMember(_ context.Context, projectID, userID string) (*ProjectMember, error) {
	member, ok := f.members[projectID+"/"+userID]
	if !ok {
		return nil, errors.NotFound("project member not found")
	}
	return member, nil
}

func TestAuthorizeOrgMember_Success(t *testing.T) {
	store := newFakeOrgMemberStore()
	store.addMember("user-1", "org-1", OrgAdmin, "active")

	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	role, err := svc.AuthorizeOrgMember(context.Background(), "org-1", "user-1", ActionManageClusters)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if role != OrgAdmin {
		t.Errorf("expected OrgAdmin, got %v", role)
	}
}

func TestAuthorizeOrgMember_NotMember(t *testing.T) {
	store := newFakeOrgMemberStore()
	// No member added

	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	_, err := svc.AuthorizeOrgMember(context.Background(), "org-1", "user-1", ActionManageClusters)
	if err == nil {
		t.Fatal("expected error for non-member")
	}
	if errors.From(err).Code != errors.CodeForbidden {
		t.Errorf("expected forbidden error, got: %v", err)
	}
}

func TestAuthorizeOrgMember_SuspendedMember(t *testing.T) {
	store := newFakeOrgMemberStore()
	store.addMember("user-1", "org-1", OrgAdmin, "suspended")

	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	_, err := svc.AuthorizeOrgMember(context.Background(), "org-1", "user-1", ActionManageClusters)
	if err == nil {
		t.Fatal("expected error for suspended member")
	}
	if errors.From(err).Code != errors.CodeForbidden {
		t.Errorf("expected forbidden error, got: %v", err)
	}
}

func TestAuthorizeOrgMember_InsufficientRole(t *testing.T) {
	store := newFakeOrgMemberStore()
	store.addMember("user-1", "org-1", RoleMember, "active") // RoleMember cannot ManageClusters

	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	_, err := svc.AuthorizeOrgMember(context.Background(), "org-1", "user-1", ActionManageClusters)
	if err == nil {
		t.Fatal("expected error for insufficient role")
	}
	if errors.From(err).Code != errors.CodeForbidden {
		t.Errorf("expected forbidden error, got: %v", err)
	}
}

func TestAuthorizeOrgMember_EmptyOrgID(t *testing.T) {
	store := newFakeOrgMemberStore()
	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	_, err := svc.AuthorizeOrgMember(context.Background(), "", "user-1", ActionManageClusters)
	if err == nil {
		t.Fatal("expected error for empty orgID")
	}
}

func TestAuthorizeOrgMember_EmptyUserID(t *testing.T) {
	store := newFakeOrgMemberStore()
	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	_, err := svc.AuthorizeOrgMember(context.Background(), "org-1", "", ActionManageClusters)
	if err == nil {
		t.Fatal("expected error for empty userID")
	}
}

func TestAuthorizeOrgRead_Success(t *testing.T) {
	store := newFakeOrgMemberStore()
	store.addMember("user-1", "org-1", OrgAuditor, "active") // Even auditor can read

	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	role, err := svc.AuthorizeOrgRead(context.Background(), "org-1", "user-1")
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if role != OrgAuditor {
		t.Errorf("expected OrgAuditor, got %v", role)
	}
}

func TestAuthorizeOrgRead_NotMember(t *testing.T) {
	store := newFakeOrgMemberStore()
	svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

	_, err := svc.AuthorizeOrgRead(context.Background(), "org-1", "user-1")
	if err == nil {
		t.Fatal("expected error for non-member")
	}
}

func TestAuthorizeServiceAccount_WithMatchingScope(t *testing.T) {
	svc := NewAuthorizationService(&fakeTenantRunner{}, newFakeOrgMemberStore(), nil)
	ctx := WithPrincipal(context.Background(), Principal{
		UserID: "service-account-1", OrgID: "org-1",
		ServiceAccount: true, Scopes: []string{string(ActionReadClusters)},
	})

	role, err := svc.AuthorizeOrgMember(ctx, "org-1", "service-account-1", ActionReadClusters)
	if err != nil {
		t.Fatalf("expected service account authorization, got: %v", err)
	}
	if role != OrgAdmin {
		t.Fatalf("role = %q, want %q", role, OrgAdmin)
	}
}

func TestAuthorizeServiceAccount_RejectsWrongOrgOrScope(t *testing.T) {
	svc := NewAuthorizationService(&fakeTenantRunner{}, newFakeOrgMemberStore(), nil)
	ctx := WithPrincipal(context.Background(), Principal{
		UserID: "service-account-1", OrgID: "org-1",
		ServiceAccount: true, Scopes: []string{string(ActionReadClusters)},
	})

	if _, err := svc.AuthorizeOrgMember(ctx, "org-2", "service-account-1", ActionReadClusters); err == nil {
		t.Fatal("expected wrong organization to be rejected")
	}
	if _, err := svc.AuthorizeOrgMember(ctx, "org-1", "service-account-1", ActionDeploy); err == nil {
		t.Fatal("expected missing scope to be rejected")
	}
}

func TestAuthorizeServiceAccount_WildcardSupportsReadAndProjectActions(t *testing.T) {
	svc := NewAuthorizationService(&fakeTenantRunner{}, newFakeOrgMemberStore(), nil)
	ctx := WithPrincipal(context.Background(), Principal{
		UserID: "service-account-1", OrgID: "org-1",
		ServiceAccount: true, Scopes: []string{"*"},
	})

	if _, err := svc.AuthorizeOrgRead(ctx, "org-1", "service-account-1"); err != nil {
		t.Fatalf("org read: %v", err)
	}
	if _, err := svc.AuthorizeProjectMember(ctx, "org-1", "project-1", "service-account-1", ActionDeploy); err != nil {
		t.Fatalf("project deploy: %v", err)
	}
}

func TestAuthorizeProjectMember_ProjectDeveloperCanDeploy(t *testing.T) {
	orgs := newFakeOrgMemberStore()
	orgs.addMember("user-1", "org-1", RoleMember, "active")
	projects := &fakeProjectMemberStore{members: map[string]*ProjectMember{
		"project-1/user-1": {
			OrgID: "org-1", ProjectID: "project-1", UserID: "user-1", Role: ProjectDeveloper,
		},
	}}
	svc := NewAuthorizationService(&fakeTenantRunner{}, orgs, nil).WithProjectMembers(projects)

	role, err := svc.AuthorizeProjectMember(context.Background(), "org-1", "project-1", "user-1", ActionDeploy)
	if err != nil {
		t.Fatalf("expected project developer to deploy, got: %v", err)
	}
	if role != ProjectDeveloper {
		t.Fatalf("expected project developer role, got %q", role)
	}
}

func TestAuthorizeProjectMember_OrgAdminDoesNotNeedProjectMembership(t *testing.T) {
	orgs := newFakeOrgMemberStore()
	orgs.addMember("user-1", "org-1", OrgAdmin, "active")
	svc := NewAuthorizationService(&fakeTenantRunner{}, orgs, nil).
		WithProjectMembers(&fakeProjectMemberStore{members: map[string]*ProjectMember{}})

	role, err := svc.AuthorizeProjectMember(context.Background(), "org-1", "project-1", "user-1", ActionDeploy)
	if err != nil {
		t.Fatalf("expected org admin to deploy without project membership, got: %v", err)
	}
	if role != "" {
		t.Fatalf("expected no project role for org-only authorization, got %q", role)
	}
}

func TestAuthorizeOrgMember_AllRolesMatrix(t *testing.T) {
	tests := []struct {
		name    string
		role    OrgRole
		action  Action
		wantErr bool
	}{
		// OrgOwner can do everything
		{"owner can manage org", OrgOwner, ActionManageOrg, false},
		{"owner can manage clusters", OrgOwner, ActionManageClusters, false},
		{"owner can read audit", OrgOwner, ActionReadAudit, false},

		// OrgAdmin can manage most things but not org itself
		{"admin cannot manage org", OrgAdmin, ActionManageOrg, true},
		{"admin can manage clusters", OrgAdmin, ActionManageClusters, false},
		{"admin can manage members", OrgAdmin, ActionManageMembers, false},
		{"admin can read audit", OrgAdmin, ActionReadAudit, false},

		// RoleMember has read access only
		{"member cannot manage clusters", RoleMember, ActionManageClusters, true},
		{"member can read clusters", RoleMember, ActionReadClusters, false},
		{"member can read deployments", RoleMember, ActionReadDeployment, false},

		// OrgAuditor has audit read access
		{"auditor can read audit", OrgAuditor, ActionReadAudit, false},
		{"auditor cannot manage clusters", OrgAuditor, ActionManageClusters, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeOrgMemberStore()
			store.addMember("user-1", "org-1", tt.role, "active")

			svc := NewAuthorizationService(&fakeTenantRunner{}, store, nil)

			_, err := svc.AuthorizeOrgMember(context.Background(), "org-1", "user-1", tt.action)
			if (err != nil) != tt.wantErr {
				t.Errorf("AuthorizeOrgMember() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
