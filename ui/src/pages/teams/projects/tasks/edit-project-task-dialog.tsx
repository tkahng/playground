import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import {
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Popover, PopoverTrigger } from "@/components/ui/popover";
import { PopoverContentNoPortal } from "@/components/ui/popover-noportal";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useDialog } from "@/hooks/use-dialog";
import { useTeam } from "@/hooks/use-team";
import { useTeamPermission } from "@/hooks/use-team-permission";
import { updateTask } from "@/lib/task-queries";
import { taskQueryKeys } from "@/lib/task-query-keys";
import { getTeamTeamMembers } from "@/lib/team-queries";
import { cn } from "@/lib/utils";
import { Task } from "@/schema.types";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { format } from "date-fns";
import { CalendarIcon, Check, ChevronsUpDown } from "lucide-react";
import { useForm } from "react-hook-form";
import { Link } from "@tanstack/react-router";
import { toast } from "sonner";
import { z } from "zod";
import { TaskDetails } from "./task-details";

const formSchema = z.object({
  name: z.string().min(1),
  description: z.string().min(0).optional(),
  status: z.enum(["todo", "in_progress", "done"]),
  assignee_id: z.string().nullable(),
  end_at: z.string().nullable(),
  parent_id: z.string().nullable(),
  position: z.number().optional(),
  rank: z.number().optional(),
  reporter_id: z.string().nullable(),
  start_at: z.string().nullable(),
});

export function EditProjectTaskDialog({
  task,
  props,
}: {
  task: Task;
  props?: {
    open: boolean;
    onOpenChange: React.Dispatch<React.SetStateAction<boolean>>;
  };
}) {
  const { user } = useAuthProvider();
  const { team, teamMember } = useTeam();
  const canEdit = useTeamPermission("editTask");
  const { data: members } = useQuery({
    queryKey: [
      {
        key: "team-team-members",
        team_id: team?.id,
        page: 0,
        per_page: 100,
        active: true,
      },
    ],
    queryFn: async () => {
      return await getTeamTeamMembers({
        token: user!.tokens.access_token,
        teamId: teamMember!.team_id,
        page: 0,
        perPage: 100,
        active: true,
      });
    },
    enabled: !!teamMember?.team_id && !!user?.tokens.access_token,
  });
  const endAtDialog = useDialog();
  const assigneeDialog = useDialog();

  const queryClient = useQueryClient();

  const form = useForm<z.infer<typeof formSchema>>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      name: task.name,
      description: task.description || "",
      status: task.status,
      assignee_id: task.assignee_id,

      end_at: task.end_at,
      parent_id: task.parent_id,

      rank: task.rank,
      reporter_id: task.reporter_id,
      start_at: task.start_at,
    },
  });

  const mutation = useMutation({
    mutationFn: async (values: z.infer<typeof formSchema>) => {
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token");
      }
      await updateTask(user.tokens.access_token, task.id, {
        name: values.name,
        status: values.status,
        description: values.description || null,
        assignee_id: values.assignee_id || null,
        end_at: values.end_at || null,
        parent_id: values.parent_id || null,
        reporter_id: values.reporter_id || null,
        start_at: values.start_at || null,
        workflow_status_id: null,
      });
    },
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: taskQueryKeys.projectTasks(task.project_id),
        }),
        queryClient.invalidateQueries({
          queryKey: taskQueryKeys.task(task.id),
        }),
      ]);
      toast.success("Task updated successfully");
      props?.onOpenChange(false);
    },
    onError: (error) => {
      toast.error(`Failed to create task: ${error.message}`);
    },
  });
  // useEffect(() => {
  //   form.reset({
  //     name: task.name,
  //     description: task.description || "",
  //     status: task.status,
  //     assignee_id: task.assignee_id,
  //     end_at: task.end_at,
  //     parent_id: task.parent_id,
  //     rank: task.rank,
  //     reporter_id: task.reporter_id,
  //     start_at: task.start_at,
  //   });
  // }, [task, form]);
  const onSubmit = (values: z.infer<typeof formSchema>) => {
    mutation.mutate(values);
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>
          {canEdit ? "Edit Task Details" : "Task Details"}
        </DialogTitle>
        <DialogDescription>{task.name}</DialogDescription>
        <Link
          to="/teams/$teamSlug/projects/$projectId/tasks/$taskId" params={{ teamSlug: team?.slug ?? '', projectId: task.project_id, taskId: task.id }}
        >
          View Task
        </Link>
      </DialogHeader>

      {canEdit ? (
        <Form {...form}>
          <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-8">
            <div className="grid gap-4 py-4">
              <div className="w-full px-4 md:px-10 space-y-4">
                <FormField
                  control={form.control}
                  name="name"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Name</FormLabel>
                      <FormControl>
                        <Input {...field} placeholder="Task Name" />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="description"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Description</FormLabel>
                      <FormControl>
                        <Input {...field} placeholder="Task Description" />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="status"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Status</FormLabel>
                      <Select
                        onValueChange={field.onChange}
                        defaultValue={field.value}
                      >
                        <FormControl {...field}>
                          <SelectTrigger>
                            <SelectValue placeholder="Select Task Status" />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="todo">Todo</SelectItem>
                          <SelectItem value="in_progress">In Progress</SelectItem>
                          <SelectItem value="done">Done</SelectItem>
                        </SelectContent>
                      </Select>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="end_at"
                  render={({ field }) => (
                    <FormItem className="flex flex-col">
                      <FormLabel>End Date</FormLabel>
                      <Popover {...endAtDialog.props}>
                        <PopoverTrigger asChild>
                          <FormControl>
                            <Button
                              variant={"outline"}
                              className={cn(
                                "w-[240px] pl-3 text-left font-normal",
                                !field.value && "text-muted-foreground"
                              )}
                            >
                              {field.value ? (
                                format(field.value, "PPP")
                              ) : (
                                <span>Pick a date</span>
                              )}
                              <CalendarIcon className="ml-auto h-4 w-4 opacity-50" />
                            </Button>
                          </FormControl>
                        </PopoverTrigger>
                        <PopoverContentNoPortal
                          className="w-auto p-0"
                          align="start"
                        >
                          <Calendar
                            mode="single"
                            selected={
                              field.value ? new Date(field.value) : undefined
                            }
                            onSelect={(selected) => {
                              field.onChange(selected?.toISOString());
                            }}
                            captionLayout="dropdown"
                          />
                        </PopoverContentNoPortal>
                      </Popover>
                      <FormDescription>
                        Set the due date for this task.
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="assignee_id"
                  render={({ field }) => (
                    <FormItem className="flex flex-col">
                      <FormLabel>Assignee</FormLabel>
                      <Popover {...assigneeDialog.props}>
                        <PopoverTrigger asChild>
                          <FormControl>
                            <Button
                              variant="outline"
                              role="combobox"
                              className={cn(
                                "w-[200px] justify-between",
                                !field.value && "text-muted-foreground"
                              )}
                            >
                              {field.value
                                ? members?.data?.find((member) => {
                                    return member.id === field.value;
                                  })?.user?.email
                                : "Select assignee"}
                              <ChevronsUpDown className="opacity-50" />
                            </Button>
                          </FormControl>
                        </PopoverTrigger>
                        <PopoverContentNoPortal
                          aria-modal={true}
                          className={cn("z-50 w-[200px] p-0")}
                          style={{ pointerEvents: "auto" }}
                        >
                          <Command>
                            <CommandInput
                              placeholder="Search assignee..."
                              className="h-9"
                            />
                            <CommandList>
                              <CommandEmpty>No assignee found.</CommandEmpty>
                              <CommandGroup>
                                <CommandItem
                                  value={"null"}
                                  key={"null"}
                                  onSelect={() => {
                                    form.setValue(field.name, null, {
                                      shouldDirty: true,
                                    });
                                    assigneeDialog.props.onOpenChange(false);
                                  }}
                                >
                                  None
                                  <Check
                                    className={cn(
                                      "ml-auto",
                                      !field.value ? "opacity-100" : "opacity-0"
                                    )}
                                  />
                                </CommandItem>
                                {members?.data?.map((member) => (
                                  <CommandItem
                                    value={member.user?.email}
                                    keywords={member.user?.name ? [member.user.name] : []}
                                    key={member.id}
                                    onSelect={() => {
                                      form.setValue(field.name, member.id, {
                                        shouldDirty: true,
                                      });
                                      assigneeDialog.props.onOpenChange(false);
                                    }}
                                  >
                                    {member.user?.email}
                                    <Check
                                      className={cn(
                                        "ml-auto",
                                        member.id === field.value
                                          ? "opacity-100"
                                          : "opacity-0"
                                      )}
                                    />
                                  </CommandItem>
                                ))}
                              </CommandGroup>
                            </CommandList>
                          </Command>
                        </PopoverContentNoPortal>
                      </Popover>
                      <FormDescription>
                        The team member who will work on this task.
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <DialogFooter>
                  <Button type="submit" disabled={!form.formState.isDirty}>
                    Update Task
                  </Button>
                </DialogFooter>
              </div>
            </div>
          </form>
        </Form>
      ) : (
        <>
          <p className="text-sm text-muted-foreground">
            {task.description || "No description"}
          </p>
          <TaskDetails task={task} members={members?.data} />
        </>
      )}
    </>
  );
}
