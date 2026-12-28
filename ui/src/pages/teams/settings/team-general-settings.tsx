import { DashboardSidebar } from "@/components/dashboard-sidebar";
import { teamSettingLinks } from "@/components/links";
import { Button } from "@/components/ui/button";
import {
  DialogClose,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { ConfirmDialog, useDialog } from "@/hooks/use-dialog";
import { useTeam } from "@/hooks/use-team";
import { useTeamPermission } from "@/hooks/use-team-permission";
import { GetError } from "@/lib/error";
import { deleteTeam, updateTeam } from "@/lib/team-queries";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

const formSchema = z.object({
  name: z.string().min(1).optional(),
});

export default function TeamSettingsPage() {
  const { user } = useAuthProvider();
  const { team: data, setTeam } = useTeam();
  const canManageTeam = useTeamPermission("manageTeam");
  const navigate = useNavigate();
  const deleteDialog = useDialog();
  const disabled = !user?.tokens.access_token || !canManageTeam;

  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationFn: async (formData: z.infer<typeof formSchema>) => {
      if (!user) {
        throw new Error("User not found");
      }
      if (!data) {
        throw new Error("Team not found");
      }
      if (!formData.name) {
        throw new Error("Name is required");
      }
      await updateTeam(user.tokens.access_token, data.id, {
        name: formData.name,
        slug: data.slug,
      });
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: [{ key: "team-by-slug-layout" }],
      });
      toast.success("Profile updated successfully");
    },
    onError: (error) => {
      toast.error(`Failed to update Profile: ${error.message}`);
    },
  });
  const deleteTeamMutation = useMutation({
    mutationFn: async () => {
      if (!user) {
        throw new Error("User not found");
      }
      if (!data) {
        throw new Error("Team not found");
      }
      await deleteTeam(user.tokens.access_token, data.id);
    },
    onError: (error) => {
      const err = GetError(error);
      toast.error(err.detail || err.title || "Failed to delete team");
    },
    onSuccess: async () => {
      toast.success("Team deleted successfully");
      await navigate({ to: "/teams" });
      setTeam(null);
      await queryClient.invalidateQueries({
        queryKey: [{ key: "get-user-team-members" }],
      });
    },
  });

  const form = useForm<z.infer<typeof formSchema>>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      name: data?.name ?? undefined,
    },
  });

  const onSubmit = (values: z.infer<typeof formSchema>) => {
    mutation.mutate(values);
  };
  // Only for a new name: the team is loaded again whenever the user comes back
  // to the page, which must not undo what they typed.
  const savedName = data?.name;
  useEffect(() => {
    form.reset({ name: savedName || "" });
  }, [savedName, form]);
  if (!data) return <p>User not found</p>;
  return (
    <div className="flex">
      <DashboardSidebar links={teamSettingLinks(data.slug)} />
      <div className="flex-1 space-y-6 p-12 w-full">
        <div>
          <h3 className="text-lg font-medium">Team Profile</h3>
          <p className="text-sm text-muted-foreground">
            {canManageTeam
              ? "Update your team's profile information"
              : "Your team's profile information"}
          </p>
        </div>

        <Separator />
        <Form {...form}>
          <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-8">
            <FormField
              control={form.control}
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Name</FormLabel>
                  <FormControl>
                    <Input {...field} placeholder="Name" disabled={disabled} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            {canManageTeam && (
              <Button type="submit" disabled={!form.formState.isDirty}>
                Save
              </Button>
            )}
          </form>
        </Form>

        {canManageTeam && (
          <>
            <Separator />
            <div className="space-y-2">
              <h3 className="text-lg font-medium">Danger Zone</h3>
              <p className="text-sm text-destructive">
                This section is for actions that cannot be undone.
              </p>
              <Button
                variant="destructive"
                onClick={deleteDialog.trigger}
                disabled={disabled || deleteTeamMutation.isPending}
              >
                Delete Team
              </Button>
              <ConfirmDialog dialogProps={deleteDialog.props}>
                <DialogHeader>
                  <DialogTitle>Delete {data.name}?</DialogTitle>
                </DialogHeader>
                <DialogDescription>
                  This deletes the team and everything in it for all members. It
                  cannot be undone.
                </DialogDescription>
                <DialogFooter>
                  <DialogClose asChild>
                    <Button variant="outline">Cancel</Button>
                  </DialogClose>
                  <DialogClose asChild>
                    <Button
                      variant="destructive"
                      onClick={() => deleteTeamMutation.mutate()}
                    >
                      Delete
                    </Button>
                  </DialogClose>
                </DialogFooter>
              </ConfirmDialog>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
