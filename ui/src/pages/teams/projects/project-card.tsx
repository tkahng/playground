import { Link } from "@tanstack/react-router";
import { Clock, MoreHorizontal, Trash2 } from "lucide-react";

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Button } from "@/components/ui/button";
import { Project, Team } from "@/schema.types";
import { ConfirmDialog } from "@/hooks/use-dialog";
import { useTeamPermission } from "@/hooks/use-team-permission";
import {
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
  DialogClose,
} from "@/components/ui/dialog";
import { useState } from "react";
import { ProjectStatusBadge } from "./status";

interface ProjectCardProps {
  team: Team;
  project: Project;
  onDelete(projectId: string): void;
  isDeleting: boolean;
}

export function ProjectCard({
  project,
  team,
  onDelete,
  isDeleting,
}: ProjectCardProps) {
  const canDelete = useTeamPermission("deleteProject");
  const [dropdownOpen, setDropdownOpen] = useState(false);

  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);

  return (
    <>
      <Link to="/teams/$teamSlug/projects/$projectId" params={{ teamSlug: team?.slug ?? '', projectId: project.id }} className="block">
        <Card className="group cursor-pointer transition-all hover:shadow-md hover:border-primary/20">
          <CardHeader className="pb-3">
            <div className="flex items-start justify-between gap-2">
              <CardTitle className="text-base leading-snug line-clamp-2 flex-1">
                {project.name}
              </CardTitle>
              {canDelete && (
                <DropdownMenu open={dropdownOpen} onOpenChange={setDropdownOpen}>
                  <DropdownMenuTrigger asChild onClick={(e) => e.preventDefault()}>
                    <Button variant="ghost" size="icon" className="size-8 shrink-0">
                      <MoreHorizontal className="size-4" />
                      <span className="sr-only">Open menu</span>
                    </Button>
                  </DropdownMenuTrigger>
                  {/* React sends clicks in the menu to the link around the card */}
                  <DropdownMenuContent
                    align="end"
                    className="w-40"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <DropdownMenuItem
                      variant="destructive"
                      disabled={isDeleting}
                      onClick={(e) => {
                        e.preventDefault();
                        e.stopPropagation();
                        setDeleteConfirmOpen(true);
                        setDropdownOpen(false);
                      }}
                    >
                      <Trash2 className="size-4" />
                      Delete
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
            </div>
            <CardDescription className="flex items-center gap-4 pt-1">
              <ProjectStatusBadge status={project.status} />
            </CardDescription>
          </CardHeader>
          <CardContent className="pt-0">
            <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <Clock className="size-3.5" />
              Updated: {new Date(project.updated_at).toLocaleDateString()}
            </div>
          </CardContent>
        </Card>
      </Link>
      {/* Outside the link: a click in the dialog would otherwise open the project */}
      <ConfirmDialog
        dialogProps={{
          open: deleteConfirmOpen,
          onOpenChange: setDeleteConfirmOpen,
        }}
      >
        <DialogHeader>
          <DialogTitle>Are you absolutely sure?</DialogTitle>
        </DialogHeader>
        <DialogDescription>This action cannot be undone.</DialogDescription>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <DialogClose asChild>
            <Button
              variant="destructive"
              disabled={isDeleting}
              onClick={() => onDelete(project.id)}
            >
              Delete
            </Button>
          </DialogClose>
        </DialogFooter>
      </ConfirmDialog>
    </>
  );
}
