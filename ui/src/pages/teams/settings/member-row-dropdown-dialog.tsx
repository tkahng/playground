"use client";

import { MoreHorizontalIcon } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useTeam } from "@/hooks/use-team";
import { useTeamPermission } from "@/hooks/use-team-permission";
import { GetError } from "@/lib/error";
import {
  deleteMember,
  reassignBillingAccess,
  updateTeamMember,
} from "@/lib/team-queries";
import { TeamMember, TeamMemberRole } from "@/schema.types";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Controller, useForm } from "react-hook-form";
import { toast } from "sonner";
import z from "zod";

const roles = [
  { value: "owner", label: "Owner" },
  { value: "member", label: "Member" },
  { value: "guest", label: "Guest" },
];

const updateFormSchema = z.object({
  role: z.enum(["owner", "member", "guest"]),
});

export function MemberRowDropdownMenuDialog({
  member,
}: {
  member: TeamMember;
}) {
  const [showEditDialog, setShowEditDialog] = useState(false);
  const [showDeleteDialog, setShowDeleteDialog] = useState(false);
  const [showReassignBillingAccessDialog, setshowReassignBillingAccessDialog] =
    useState(false);
  const { user } = useAuthProvider();
  const { team, setTeam } = useTeam();
  const canManageMembers = useTeamPermission("manageMembers");
  const enableReassign =
    member.role === "owner" && team?.member?.has_billing_access;
  const queryClient = useQueryClient();

  const updateMutation = useMutation({
    mutationFn: async ({ role }: { role: TeamMemberRole }) => {
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token");
      }
      await updateTeamMember({
        memberId: member.id,
        token: user.tokens.access_token,
        role,
      });
    },
    onSuccess: async () => {
      // Until the list is loaded again, "member" has the old role, and opening
      // the dialog would start from it.
      await queryClient.invalidateQueries({
        queryKey: [{ key: "team-team-members" }],
      });
      setShowEditDialog(false);
      toast.success("Member updated successfully");
    },
    onError: (error) => {
      toast.error("Failed to update member", {
        description: GetError(error).detail,
      });
    },
  });
  const reassignBillingMutation = useMutation({
    mutationFn: async ({ memberId }: { memberId: string }) => {
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token");
      }
      await reassignBillingAccess({
        memberId,
        token: user.tokens.access_token,
      });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [{ key: "team-team-members" }],
      });
      if (team?.member) {
        setTeam({
          ...team,
          member: { ...team.member, has_billing_access: false },
        });
      }
      toast.success("Billing access reassigned successfully");
    },
    onError: (error) => {
      console.error(error);
      toast.error("Failed to reassign billing access");
    },
  });
  const updateForm = useForm<z.infer<typeof updateFormSchema>>({
    resolver: zodResolver(updateFormSchema),
    defaultValues: {
      role: member.role,
    },
  });
  function onUpdateSubmit(data: z.infer<typeof updateFormSchema>) {
    updateMutation.mutate(data);
  }
  const deleteMutation = useMutation({
    mutationFn: async () => {
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token");
      }
      await deleteMember({
        memberId: member.id,
        token: user.tokens.access_token,
      });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: [{ key: "team-team-members" }],
      });
      toast.success("Member deleted successfully");
    },
    onError: (error) => {
      const err = GetError(error);
      toast.error("Failed to delete member", {
        description: err?.detail,
      });
    },
  });
  const onDeleteSubmit = () => {
    deleteMutation.mutate();
  };
  const onReassignSubmit = () => {
    reassignBillingMutation.mutate({ memberId: member.id });
  };
  if (!team) {
    return <p>No team.</p>;
  }
  if (!canManageMembers) {
    return null;
  }
  return (
    <>
      {/* dropdown */}
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button
            variant="ghost"
            aria-label="Open menu"
            className="data-[state=open]:bg-muted"
            size="icon-sm"
          >
            <MoreHorizontalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent className="w-[160px]" align="end">
          <DropdownMenuItem
            disabled={updateMutation.isPending}
            onSelect={() => {
              // The form may still hold a cancelled choice or an older role.
              updateForm.reset({ role: member.role });
              setShowEditDialog(true);
            }}
          >
            Edit
          </DropdownMenuItem>
          {enableReassign && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onSelect={() => setshowReassignBillingAccessDialog(true)}
              >
                Reassign Billing Access
              </DropdownMenuItem>
            </>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem
            onSelect={() => setShowDeleteDialog(true)}
            variant="destructive"
          >
            Delete
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {/* edit dialog */}
      <Dialog open={showEditDialog} onOpenChange={setShowEditDialog}>
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>Edit Member</DialogTitle>
            <DialogDescription>
              Make changes to your member here. Click save when you&apos;re
              done.
            </DialogDescription>
          </DialogHeader>
          <form
            id="form-update-team-member"
            onSubmit={updateForm.handleSubmit(onUpdateSubmit)}
          >
            <Controller
              name="role"
              control={updateForm.control}
              render={({ field, fieldState }) => {
                return (
                  <FieldGroup className="pb-3">
                    <Field>
                      <FieldContent>
                        <FieldLabel htmlFor="form-rhf-select-language">
                          Role
                        </FieldLabel>
                        <FieldDescription>
                          Select a role for this member
                        </FieldDescription>
                        {fieldState.invalid && (
                          <FieldError errors={[fieldState.error]} />
                        )}
                      </FieldContent>
                      <Select
                        name={field.name}
                        value={field.value}
                        onValueChange={field.onChange}
                      >
                        <SelectTrigger
                          id="form-rhf-select-language"
                          aria-invalid={fieldState.invalid}
                          className="min-w-[120px]"
                        >
                          <SelectValue placeholder="Select" />
                        </SelectTrigger>
                        <SelectContent position="item-aligned">
                          {roles.map((language) => (
                            <SelectItem
                              key={language.value}
                              value={language.value}
                            >
                              {language.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </Field>
                  </FieldGroup>
                );
              }}
            />
          </form>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="outline">Cancel</Button>
            </DialogClose>
            <Button
              type="submit"
              form="form-update-team-member"
              disabled={updateMutation.isPending}
            >
              Save
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {/* delete dialog */}
      <Dialog open={showDeleteDialog} onOpenChange={setShowDeleteDialog}>
        <DialogContent className="sm:max-w-[425px]">
          <DialogHeader>
            <DialogTitle>Delete Member</DialogTitle>
            <DialogDescription>
              Are you sure you want to do this?
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="outline">Cancel</Button>
            </DialogClose>
            <Button variant="destructive" onClick={onDeleteSubmit}>
              Delete
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {/* Reassign Billing Access dialog */}
      {enableReassign && (
        <Dialog
          open={showReassignBillingAccessDialog}
          onOpenChange={setshowReassignBillingAccessDialog}
        >
          <DialogContent className="sm:max-w-[425px]">
            <DialogHeader>
              <DialogTitle>Reassign Billing Access</DialogTitle>
              <DialogDescription>
                Are you sure you want to do this?
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="outline">Cancel</Button>
              </DialogClose>
              <Button variant="destructive" onClick={onReassignSubmit}>
                Reassign
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </>
  );
}
