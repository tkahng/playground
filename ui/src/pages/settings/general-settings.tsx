import { CenteredSpinner } from "@/components/centered-spinner";
import { DashboardSidebar } from "@/components/dashboard-sidebar";
import { settingsSidebarLinks } from "@/components/links";
import { RouteMap } from "@/components/route-map";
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
import {
  deleteUser,
  requestVerification,
  resetPassword,
  updateMe,
} from "@/lib/api";
import { GetError } from "@/lib/error";
import { useMeQuery } from "@/lib/queries";
import { replaceSession } from "@/lib/session";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { CheckCircle } from "lucide-react";
import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

const formSchema = z.object({
  name: z.string().min(1).optional(),
});

const resetPasswordSchema = z.object({
  currentPassword: z.string().min(1, "Current password is required"),
  newPassword: z.string().min(8).max(100),
});

export default function AccountSettingsPage() {
  const [, setIsPending] = useState(false);
  const { user, logout } = useAuthProvider();
  const navigate = useNavigate();
  const deleteDialog = useDialog();
  const { data, isLoading, isError, error } = useMeQuery();
  const credentialsAccount = data?.accounts?.find(
    (account) => account.provider === "credentials",
  );
  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationFn: async (formData: z.infer<typeof formSchema>) => {
      if (!user) {
        throw new Error("User not found");
      }
      await updateMe(user.tokens.access_token, {
        name: formData.name ?? null,
        image: user.user.image,
      });
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: [{ key: "me" }],
      });
      toast.success("Profile updated successfully");
    },
    onError: (error) => {
      toast.error(`Failed to update Profile: ${error.message}`);
    },
  });
  const deleteUserMutation = useMutation({
    mutationFn: async () => {
      if (!user) {
        throw new Error("User not found");
      }
      await deleteUser(user.tokens.access_token);
    },
    onError: (error) => {
      const err = GetError(error);
      toast.error(err.detail || err.title || "Failed to delete account");
    },
    onSuccess: async () => {
      toast.success("Account deleted successfully");
      // Leave first: signing out here would redirect to the sign-in page.
      await navigate({ to: RouteMap.HOME });
      await logout();
    },
  });
  const resetPasswordMutation = useMutation({
    mutationFn: async (formData: z.infer<typeof resetPasswordSchema>) => {
      await replaceSession((token, signal) =>
        resetPassword(
          token,
          formData.currentPassword,
          formData.newPassword,
          signal,
        ),
      );
      toast.success("Password reset successfully");
    },
    onError: (error) => {
      const err = GetError(error);
      if (err) {
        toast.error(`${err.detail || err.title}`);
      } else {
        toast.error(`Failed to reset password: ${error.message}`);
      }
      // toast.error(`Failed to reset password: ${error.message}`);
    },
    onSuccess: async () => {
      setIsPending(true);
      await queryClient.invalidateQueries({
        queryKey: [{ key: "me" }],
      });
      resetPasswordForm.reset();
    },
  });
  const requestVerificationEmailMutation = useMutation({
    mutationFn: async () => {
      if (!user) {
        throw new Error("User not found");
      }
      await requestVerification(user.tokens.access_token);
    },
    onSuccess: async () => {
      setIsPending(false);
      await queryClient.invalidateQueries({
        queryKey: [{ key: "me" }],
      });
      toast.success("Verification email sent successfully");
    },
    onError: (error) => {
      setIsPending(false);
      const err = GetError(error);
      if (err) {
        toast.error(`${err.detail || err.title}`);
      } else {
        toast.error(`Failed to send verification email: ${error.message}`);
      }
    },
  });

  const requestVerificationEmail = () => {
    setIsPending(true);
    requestVerificationEmailMutation.mutate();
  };

  const resetPasswordForm = useForm<z.infer<typeof resetPasswordSchema>>({
    resolver: zodResolver(resetPasswordSchema),
    defaultValues: {
      currentPassword: undefined,
      newPassword: undefined,
    },
  });

  const form = useForm<z.infer<typeof formSchema>>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      name: data?.name ?? undefined,
    },
  });
  const onResetPasswordSubmut = (
    values: z.infer<typeof resetPasswordSchema>,
  ) => {
    resetPasswordMutation.mutate(values);
  };
  const onSubmit = (values: z.infer<typeof formSchema>) => {
    mutation.mutate(values);
  };
  useEffect(() => {
    form.reset({
      name: data?.name || "",
    });
  }, [data, form]);
  if (isLoading) return <CenteredSpinner />;
  if (isError) return <p>Error: {error.message}</p>;
  if (!data) return <p>User not found</p>;
  return (
    <div className="flex">
      <DashboardSidebar links={settingsSidebarLinks} />
      <div className="flex-1 space-y-6 p-12 w-full">
        <div>
          <h3 className="text-lg font-medium">Profile</h3>
          <p className="text-sm text-muted-foreground">
            This is how others will see you on the site.
          </p>
        </div>
        <Separator />
        <div className="flex flex-row w-full justify-between">
          <div className="flex items-center space-x-4">
            <h1>Email </h1>
            <p className="text-sm text-muted-foreground">{data.email}</p>
          </div>

          {data.email_verified_at ? (
            <div>
              <CheckCircle className="h-8 w-8 text-green-600 dark:text-green-300" />
            </div>
          ) : (
            <Button onClick={requestVerificationEmail}>
              Send Verification Email
            </Button>
          )}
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
                    <Input {...field} placeholder="Name" />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Button type="submit" disabled={!form.formState.isDirty}>
              Save
            </Button>
          </form>
        </Form>
        <Separator />
        {credentialsAccount && (
          <Form {...resetPasswordForm}>
            <h1>Reset Password</h1>
            <form
              onSubmit={resetPasswordForm.handleSubmit(onResetPasswordSubmut)}
              className="space-y-8"
            >
              <FormField
                control={resetPasswordForm.control}
                name="currentPassword"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Current Password</FormLabel>
                    <FormControl>
                      <Input
                        {...field}
                        placeholder="Current Password"
                        type="password"
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={resetPasswordForm.control}
                name="newPassword"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>New Password</FormLabel>
                    <FormControl>
                      <Input
                        {...field}
                        placeholder="New Password"
                        type="password"
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <Button
                type="submit"
                disabled={!resetPasswordForm.formState.isDirty}
              >
                Save
              </Button>
            </form>
          </Form>
        )}
        <Separator />
        <div className="space-y-2">
          <h3 className="text-lg font-medium">Danger Zone</h3>
          <p className="text-sm text-destructive">
            This section is for actions that cannot be undone.
          </p>
          <Button
            variant="destructive"
            onClick={deleteDialog.trigger}
            disabled={deleteUserMutation.isPending}
          >
            Delete Account
          </Button>
          <ConfirmDialog dialogProps={deleteDialog.props}>
            <DialogHeader>
              <DialogTitle>Delete your account?</DialogTitle>
            </DialogHeader>
            <DialogDescription>
              This deletes your account and any blog posts you wrote, and
              removes you from your teams. The teams and their projects stay. It
              cannot be undone.
            </DialogDescription>
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="outline">Cancel</Button>
              </DialogClose>
              <DialogClose asChild>
                <Button
                  variant="destructive"
                  onClick={() => deleteUserMutation.mutate()}
                >
                  Delete
                </Button>
              </DialogClose>
            </DialogFooter>
          </ConfirmDialog>
        </div>
      </div>
    </div>
  );
}
