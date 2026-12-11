"use client";

import * as React from "react";
import { ShieldAlert } from "lucide-react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Textarea } from "@/components/ui/textarea";
import { Label } from "@/components/ui/label";
import { ApiClientError } from "@/lib/api/client";

/**
 * OrgAdminOverrideBanner flags that the current action is only possible
 * because the viewer is acting as an org owner/admin on a project they do
 * not own or belong to -- every such action is server-side audited.
 */
export function OrgAdminOverrideBanner({ className = "" }: { className?: string }) {
  return (
    <div
      className={`flex items-start gap-2 rounded-md border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900 dark:border-amber-900 dark:bg-amber-950 dark:text-amber-200 ${className}`}
      role="alert"
    >
      <ShieldAlert className="mt-0.5 h-4 w-4 flex-shrink-0" />
      <div>
        <p className="font-medium">You&apos;re viewing this as an org admin override</p>
        <p className="text-amber-800/90 dark:text-amber-300/80">
          You are not a member of this private project. Any changes you make here require a
          reason and are recorded in the audit log.
        </p>
      </div>
    </div>
  );
}

/**
 * OverrideReasonDialog prompts for an audit reason before confirming a
 * destructive or member-management action taken via the org-admin override.
 * Render it once per page/section and drive it with `open`/`onOpenChange`.
 */
export function OverrideReasonDialog({
  open,
  onOpenChange,
  onConfirm,
  title = "Confirm override action",
  description = "You are acting as an org admin override on a project you are not a member of. Enter a reason -- this is recorded in the audit log.",
  isLoading = false,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (reason: string) => void;
  title?: string;
  description?: string;
  isLoading?: boolean;
}) {
  const [reason, setReason] = React.useState("");

  React.useEffect(() => {
    if (!open) setReason("");
  }, [open]);

  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle className="flex items-center gap-2">
            <ShieldAlert className="h-5 w-5 text-amber-600" />
            {title}
          </AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        <div className="space-y-2">
          <Label htmlFor="override-reason">Reason</Label>
          <Textarea
            id="override-reason"
            placeholder="e.g. customer escalation #881, compliance request, offboarding..."
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            disabled={isLoading}
            autoFocus
          />
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={isLoading}>Cancel</AlertDialogCancel>
          <AlertDialogAction
            disabled={!reason.trim() || isLoading}
            onClick={(e) => {
              e.preventDefault();
              onConfirm(reason.trim());
            }}
          >
            {isLoading ? "Submitting..." : "Confirm with reason"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/** Reports whether an error is the backend's "reason is required" 422. */
export function isOverrideReasonRequiredError(error: unknown): boolean {
  return ApiClientError.isReasonRequiredError(error);
}
