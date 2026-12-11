"use client";

import * as React from "react";
import { Plus, Trash2, UserCog } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Badge } from "@/components/ui/badge";
import { ConfirmDialog } from "@/components/shared/confirm-dialog";
import { LoadingState } from "@/components/shared/loading-state";
import { EmptyState } from "@/components/shared/empty-state";
import {
  OrgAdminOverrideBanner,
  OverrideReasonDialog,
  isOverrideReasonRequiredError,
} from "@/components/shared/override-reason-dialog";
import {
  useProjectMembers,
  useAddProjectMember,
  useUpdateProjectMemberRole,
  useRemoveProjectMember,
} from "@/hooks/use-projects";
import type { Project, ProjectRole } from "@/types/api";

const ROLE_OPTIONS: { value: ProjectRole; label: string }[] = [
  { value: "admin", label: "Admin" },
  { value: "deployer", label: "Deployer" },
  { value: "viewer", label: "Viewer" },
];

function roleLabel(role: string): string {
  if (role === "developer") return "Deployer"; // backend alias
  return ROLE_OPTIONS.find((r) => r.value === role)?.label ?? role;
}

type PendingAction =
  | { type: "add"; userId: string; role: ProjectRole }
  | { type: "role"; memberId: string; role: ProjectRole }
  | { type: "remove"; memberId: string };

/**
 * ProjectMembersPanel: add members by user ID (or email once lookup exists),
 * change their role, and remove them. If the current viewer is acting as an
 * org admin/owner override (not a member of this project themselves), every
 * mutation here is gated behind a reason prompt matching the backend's
 * audited-override requirement.
 */
export function ProjectMembersPanel({
  orgId,
  project,
  currentUserId,
}: {
  orgId: string;
  project: Project;
  currentUserId?: string;
}) {
  const { data, isLoading, error, refetch } = useProjectMembers(orgId, project.id);
  const addMember = useAddProjectMember(orgId, project.id);
  const updateRole = useUpdateProjectMemberRole(orgId, project.id);
  const removeMember = useRemoveProjectMember(orgId, project.id);

  const [newUserId, setNewUserId] = React.useState("");
  const [newRole, setNewRole] = React.useState<ProjectRole>("deployer");
  const [pending, setPending] = React.useState<PendingAction | null>(null);

  const members = data?.items ?? [];
  const isMember = members.some((m) => m.userId === currentUserId);
  const isOwner = project.ownerId === currentUserId;
  const actingAsOverride = project.visibility === "private" && !isMember && !isOwner;

  async function runWithOverrideHandling(action: PendingAction, reason?: string) {
    try {
      if (action.type === "add") {
        await addMember.mutateAsync({ userId: action.userId, role: action.role, reason });
        setNewUserId("");
      } else if (action.type === "role") {
        await updateRole.mutateAsync({ memberId: action.memberId, role: action.role, reason });
      } else {
        await removeMember.mutateAsync({ memberId: action.memberId, reason });
      }
      setPending(null);
    } catch (err) {
      if (!reason && isOverrideReasonRequiredError(err)) {
        // Server requires an override reason -- prompt for it and retry.
        setPending(action);
        return;
      }
      setPending(null);
      throw err;
    }
  }

  if (isLoading) return <LoadingState message="Loading members..." />;
  if (error) return <EmptyState title="Failed to load members" description="Try refreshing the page." />;

  return (
    <div className="space-y-4">
      {actingAsOverride && <OrgAdminOverrideBanner />}

      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (!newUserId.trim()) return;
          void runWithOverrideHandling({ type: "add", userId: newUserId.trim(), role: newRole });
        }}
      >
        <div className="space-y-1">
          <Label htmlFor="member-user-id">User ID or email</Label>
          <Input
            id="member-user-id"
            placeholder="user@example.com or user ID"
            value={newUserId}
            onChange={(e) => setNewUserId(e.target.value)}
            className="w-64"
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="member-role">Role</Label>
          <Select value={newRole} onValueChange={(v) => setNewRole(v as ProjectRole)}>
            <SelectTrigger id="member-role" className="w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {ROLE_OPTIONS.map((r) => (
                <SelectItem key={r.value} value={r.value}>
                  {r.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <Button type="submit" disabled={!newUserId.trim() || addMember.isPending}>
          <Plus className="mr-2 h-4 w-4" />
          Add member
        </Button>
      </form>

      {members.length === 0 ? (
        <EmptyState
          icon={<UserCog className="h-6 w-6" />}
          title="No members yet"
          description="Add a member to let them deploy into this project."
        />
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Member</TableHead>
              <TableHead>Role</TableHead>
              <TableHead className="w-[160px]">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {members.map((m) => (
              <TableRow key={m.id}>
                <TableCell>
                  <div className="flex items-center gap-2">
                    {m.user?.name || m.user?.email || m.userId}
                    {m.userId === project.ownerId && (
                      <Badge variant="secondary" className="text-xs">
                        Owner
                      </Badge>
                    )}
                  </div>
                </TableCell>
                <TableCell>
                  <Select
                    value={m.role === "developer" ? "deployer" : m.role}
                    onValueChange={(v) =>
                      void runWithOverrideHandling({
                        type: "role",
                        memberId: m.userId,
                        role: v as ProjectRole,
                      })
                    }
                    disabled={updateRole.isPending}
                  >
                    <SelectTrigger className="w-32">
                      <SelectValue>{roleLabel(m.role)}</SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                      {ROLE_OPTIONS.map((r) => (
                        <SelectItem key={r.value} value={r.value}>
                          {r.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </TableCell>
                <TableCell>
                  <ConfirmDialog
                    trigger={
                      <Button
                        variant="ghost"
                        size="sm"
                        className="text-destructive"
                        disabled={removeMember.isPending}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    }
                    title="Remove member"
                    description={`Remove ${m.user?.name || m.user?.email || m.userId} from ${project.name}?`}
                    confirmLabel="Remove"
                    variant="destructive"
                    onConfirm={() =>
                      runWithOverrideHandling({ type: "remove", memberId: m.userId })
                    }
                  />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      <OverrideReasonDialog
        open={pending !== null}
        onOpenChange={(open) => !open && setPending(null)}
        onConfirm={(reason) => {
          if (pending) void runWithOverrideHandling(pending, reason);
        }}
        isLoading={addMember.isPending || updateRole.isPending || removeMember.isPending}
      />
    </div>
  );
}
