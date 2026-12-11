package project

import apperrors "github.com/bdsplatform/platform/backend/libs/errors"

var (
	errInvalidToken = apperrors.Unauthorized("invalid or expired token")
	errOrgRequired  = apperrors.Validation("organization ID required")
	errSlugTaken    = apperrors.Conflict("project slug already taken")
	errMemberExists = apperrors.Conflict("user is already a member")
	errNotMember    = apperrors.Forbidden("not a project member")
	errLastAdmin    = apperrors.Validation("cannot remove or demote the last admin")
	// errReasonRequired is returned when an org owner/admin performs a
	// destructive or member-management action on a project via the org-role
	// override (i.e. without being a project member themselves) and omitted
	// the required "reason" field.
	errReasonRequired = apperrors.Validation(`"reason" is required when acting as an org admin override on a project you are not a member of`)
)
