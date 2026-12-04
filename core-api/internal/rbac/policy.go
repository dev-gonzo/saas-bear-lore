package rbac

const (
	RoleOwner    = "OWNER"
	RoleEditor   = "EDITOR"
	RoleReviewer = "REVIEWER"
	RoleViewer   = "VIEWER"
)

const (
	CapabilityWorkspaceSelect = "workspace.select"
	CapabilityWorkspaceRename = "workspace.rename"
	CapabilityContentRead     = "content.read"
	CapabilityContentWrite    = "content.write"
	CapabilityReviewWrite     = "review.write"
	CapabilityMembersManage   = "members.manage"
)

var capabilities = map[string]map[string]bool{
	RoleOwner: {
		CapabilityWorkspaceSelect: true,
		CapabilityWorkspaceRename: true,
		CapabilityContentRead:     true,
		CapabilityContentWrite:    true,
		CapabilityReviewWrite:     true,
		CapabilityMembersManage:   true,
	},
	RoleEditor: {
		CapabilityWorkspaceSelect: true,
		CapabilityContentRead:     true,
		CapabilityContentWrite:    true,
		CapabilityReviewWrite:     true,
	},
	RoleReviewer: {
		CapabilityWorkspaceSelect: true,
		CapabilityContentRead:     true,
		CapabilityReviewWrite:     true,
	},
	RoleViewer: {
		CapabilityWorkspaceSelect: true,
		CapabilityContentRead:     true,
	},
}

func Allows(role, capability string) bool {
	return capabilities[role][capability]
}
