import React from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useTeam } from "@/hooks/use-team";
import { GetError } from "@/lib/error";
import { createTeam } from "@/lib/team-queries";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { useNavigate } from "@tanstack/react-router";
import { toast } from "sonner";
import { z } from "zod";

const formSchema = z.object({
  name: z.string().min(3, "Team name is required"),
});

export function CreateTeamDialog({
  trigger,
}: {
  trigger?: React.ReactNode;
}) {
  const { user } = useAuthProvider();
  const isUserVerified = !!user?.user?.email_verified_at;
  const { setTeam } = useTeam();
  const navigate = useNavigate();
  const [isDialogOpen, setDialogOpen] = useState(false);
  const queryClient = useQueryClient();

  const mutation = useMutation({
    mutationFn: async (values: z.infer<typeof formSchema>) => {
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token or user ID");
      }
      return await createTeam(user.tokens.access_token, {
        name: values.name,
      });
    },
    onSuccess: (data) => {
      queryClient.invalidateQueries({
        queryKey: [{ key: "get-user-team-members" }],
      });
      setDialogOpen(false);
      setTeam(data);
      toast.success("Team created!", {
        description: "Add your first project — click 'New Project' to get started.",
      });
      navigate({ to: '/teams/$teamSlug/dashboard', params: { teamSlug: data.slug } });
    },
    onError: (error) => {
      const err = GetError(error);
      toast.error(err?.detail);
    },
  });
  const form = useForm<z.infer<typeof formSchema>>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      name: "",
    },
  });

  const onSubmit = (values: z.infer<typeof formSchema>) => {
    mutation.mutate(values);
  };

  return (
    <Dialog open={isDialogOpen} onOpenChange={setDialogOpen}>
      <DialogTrigger asChild>
        {trigger ?? (
          <Button variant="outline" disabled={!isUserVerified}>
            Create Team
          </Button>
        )}
      </DialogTrigger>
      <DialogContent className="sm:max-w-[425px]">
        <DialogHeader>
          <DialogTitle>Create Team</DialogTitle>
          <DialogDescription>Create a new team.</DialogDescription>
        </DialogHeader>
        <form
          id="form-create-team-dialog"
          onSubmit={form.handleSubmit(onSubmit)}
        >
          <FieldGroup>
            <div className="grid">
              <div className="space-y-4">
                <Controller
                  control={form.control}
                  name="name"
                  render={({ field, fieldState }) => (
                    <Field>
                      <FieldLabel htmlFor="form-create-team-dialog-name">
                        Name
                      </FieldLabel>
                      <Input
                        {...field}
                        id="form-create-team-dialog-name"
                        aria-invalid={fieldState.invalid}
                        placeholder="Name"
                      />
                      {fieldState.invalid && (
                        <FieldError errors={[fieldState.error]} />
                      )}
                    </Field>
                  )}
                />

<DialogFooter>
                  <Button type="submit" form="form-create-team-dialog">
                    Create Team
                  </Button>
                </DialogFooter>
              </div>
            </div>
          </FieldGroup>
        </form>
      </DialogContent>
    </Dialog>
  );
}
