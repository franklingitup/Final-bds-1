"use client";

import * as React from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { FolderKanban, MoreHorizontal, Plus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { PageHeader } from "@/components/shared/page-header";
import { EmptyState } from "@/components/shared/empty-state";
import { LoadingState } from "@/components/shared/loading-state";
import { ErrorState } from "@/components/shared/error-state";
import { ConfirmDialog } from "@/components/shared/confirm-dialog";
import { useDeleteProject, useProjects } from "@/hooks/use-projects";
import { useOrganization } from "@/providers/organization-provider";
import { useAuth } from "@/providers/auth-provider";
import { formatRelativeTime } from "@/lib/utils";
import { CreateProjectDialog } from "@/components/projects/create-project-dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Badge } from "@/components/ui/badge";
import {
  OverrideReasonDialog,
  isOverrideReasonRequiredError,
} from "@/components/shared/override-reason-dialog";
import type { Project } from "@/types/api";

export default function ProjectsPage() {
  const params = useParams();
  const orgSlug = params.orgSlug as string;
  const { organization } = useOrganization();
  const { user } = useAuth();
  const orgId = organization?.id || "";
  const { data, isLoading, error, refetch } = useProjects(orgId);
  const deleteProject = useDeleteProject(orgId);
  const [createDialogOpen, setCreateDialogOpen] = React.useState(false);
  const [scope, setScope] = React.useState<"mine" | "all">("mine");
  const [overrideTarget, setOverrideTarget] = React.useState<Project | null>(null);

  if (isLoading) {
    return <LoadingState message="Loading projects..." />;
  }

  if (error) {
    return <ErrorState onRetry={() => refetch()} />;
  }

  const allProjects = data?.items || [];
  // "My projects" is anything the viewer owns; everything the backend
  // returned (org-visible + the viewer's own) counts as "All projects" --
  // other members' *private* projects never appear in either list, since
  // the API itself hides them (see Step 3: visibility filtering).
  const myProjects = allProjects.filter((p) => p.ownerId === user?.id);
  const projects = scope === "mine" ? myProjects : allProjects;

  async function handleDelete(project: Project, reason?: string) {
    try {
      await deleteProject.mutateAsync({ projectId: project.id, reason });
      setOverrideTarget(null);
    } catch (err) {
      if (!reason && isOverrideReasonRequiredError(err)) {
        setOverrideTarget(project);
        return;
      }
      throw err;
    }
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Projects"
        description="Manage your applications and deployments"
        action={
          <Button onClick={() => setCreateDialogOpen(true)}>
            <Plus className="mr-2 h-4 w-4" />
            New Project
          </Button>
        }
      />

      <Tabs value={scope} onValueChange={(v) => setScope(v as "mine" | "all")}>
        <TabsList>
          <TabsTrigger value="mine">
            My projects
            <Badge variant="secondary" className="ml-2">
              {myProjects.length}
            </Badge>
          </TabsTrigger>
          <TabsTrigger value="all">
            All projects
            <Badge variant="secondary" className="ml-2">
              {allProjects.length}
            </Badge>
          </TabsTrigger>
        </TabsList>
        <TabsContent value={scope} className="mt-4">
          {projects.length === 0 ? (
            <EmptyState
              icon={<FolderKanban className="h-6 w-6" />}
              title={scope === "mine" ? "No projects of your own yet" : "No projects yet"}
              description="Create your first project to start deploying applications"
              action={
                <Button onClick={() => setCreateDialogOpen(true)}>
                  <Plus className="mr-2 h-4 w-4" />
                  Create Project
                </Button>
              }
            />
          ) : (
            <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
              {projects.map((project) => {
                const isMine = project.ownerId === user?.id;
                return (
                  <Card key={project.id} className="relative transition-colors hover:bg-accent/50">
                    <Link href={`/${orgSlug}/projects/${project.slug}`} className="block">
                      <CardHeader>
                        <CardTitle className="flex items-center gap-2 pr-10">
                          <FolderKanban className="h-5 w-5 text-muted-foreground" />
                          {project.name}
                          {project.visibility === "private" && (
                            <Badge variant={isMine ? "default" : "outline"} className="text-xs">
                              {isMine ? "Private" : "Private (admin override)"}
                            </Badge>
                          )}
                        </CardTitle>
                        {project.description && (
                          <CardDescription className="line-clamp-2">
                            {project.description}
                          </CardDescription>
                        )}
                      </CardHeader>
                      <CardContent>
                        <p className="text-sm text-muted-foreground">
                          Created {formatRelativeTime(project.createdAt)}
                        </p>
                      </CardContent>
                    </Link>
                    <div className="absolute right-3 top-3">
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={`Actions for ${project.name}`}
                            disabled={deleteProject.isPending}
                          >
                            <MoreHorizontal className="h-4 w-4" />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <ConfirmDialog
                            trigger={
                              <DropdownMenuItem
                                className="text-destructive focus:text-destructive"
                                onSelect={(event) => event.preventDefault()}
                                disabled={deleteProject.isPending}
                              >
                                <Trash2 className="h-4 w-4" />
                                {deleteProject.isPending ? "Deleting..." : "Delete"}
                              </DropdownMenuItem>
                            }
                            title="Delete Project"
                            description={
                              isMine
                                ? `Delete ${project.name}? This will permanently delete the project and its associated data.`
                                : `Delete ${project.name}? You are not a member of this project -- this uses the org admin override and will prompt for a reason.`
                            }
                            confirmLabel="Delete"
                            variant="destructive"
                            isLoading={deleteProject.isPending}
                            onConfirm={() => handleDelete(project)}
                          />
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </div>
                  </Card>
                );
              })}
            </div>
          )}
        </TabsContent>
      </Tabs>

      <OverrideReasonDialog
        open={overrideTarget !== null}
        onOpenChange={(open) => !open && setOverrideTarget(null)}
        onConfirm={(reason) => {
          if (overrideTarget) void handleDelete(overrideTarget, reason);
        }}
        isLoading={deleteProject.isPending}
      />

      <CreateProjectDialog
        open={createDialogOpen}
        onOpenChange={setCreateDialogOpen}
        orgId={organization?.id || ""}
        orgSlug={orgSlug}
      />
    </div>
  );
}
