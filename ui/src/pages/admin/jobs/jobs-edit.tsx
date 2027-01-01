import { CenteredSpinner } from "@/components/centered-spinner";
import { RouteMap } from "@/components/route-map";
import { Button } from "@/components/ui/button";
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { adminJobQueries } from "@/lib/api";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft } from "lucide-react";
import { useEffect } from "react";
import { useForm } from "react-hook-form";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { toast } from "sonner";
import { z } from "zod";

const formSchema = z.object({
  kind: z.string(),
  unique_key: z.string().nullable(),
  status: z.enum(["pending", "processing", "done", "failed"]),
  //   attempts: number;
  // kind: string;
  // last_error: string | null;
  last_error: z.string().nullable(),
  // max_attempts: number;
  max_attempts: z.number(),
  payload: z.string(),
  attempts: z.number(),
  // run_after: string;
  run_after: z.string(),
  // unique_key: string | null;
});
export default function JobsEdit() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { user } = useAuthProvider();
  const { jobId } = useParams({ strict: false });
  const {
    data: job,
    isLoading: loading,
    error,
  } = useQuery({
    queryKey: ["get-job", jobId],
    queryFn: async () => {
      if (!user?.tokens.access_token || !jobId) {
        throw new Error("Missing access token or job ID");
      }

      return adminJobQueries.getJob(user.tokens.access_token, jobId);
    },
  });
  const mutation = useMutation({
    mutationFn: (values: z.infer<typeof formSchema>) => {
      if (!user?.tokens.access_token || !jobId) {
        throw new Error("Missing access token or job ID");
      }
      if (!job) {
        throw new Error("Job not found");
      }
      return adminJobQueries.updateJob(user.tokens.access_token, jobId, {
        ...values,
        kind: job.kind,
        unique_key: job.unique_key,
      });
    },
    onSuccess: async () => {
      const updatedRole = await queryClient.fetchQuery({
        queryKey: ["get-job", jobId],
        queryFn: () =>
          adminJobQueries.getJob(user!.tokens.access_token, jobId!),
      });
      form.reset({ status: updatedRole.status });
      toast.success("Job updated!");
    },
    onError: (err) => {
      toast.error(`Failed to update job: ${err.message}`);
    },
  });
  const form = useForm<z.infer<typeof formSchema>>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      status: job?.status || "pending",
      attempts: job?.attempts || 0,
      kind: job?.kind || "",
      unique_key: job?.unique_key || null,
      last_error: job?.last_error || null,
      max_attempts: job?.max_attempts || 0,
      payload: job?.payload || "",
      run_after: job?.run_after || "",
    },
  });
  function onSubmit(values: z.infer<typeof formSchema>) {
    mutation.mutate(values);
  }

  useEffect(() => {
    if (job) {
      form.reset(job);
    }
  }, [job, form]);
  if (!user) {
    navigate({ to: RouteMap.SIGNIN });
  }
  if (loading) return <CenteredSpinner />;
  if (error) return <p>Error: {error.message}</p>;
  if (!job) return <p>Job not found</p>;

  return (
    <div className="space-y-6">
      <Link
        to={RouteMap.ADMIN_JOBS}
        className="flex items-center gap-2 text-sm text-muted-foreground"
      >
        <ChevronLeft className="h-4 w-4" />
        Back to jobs
      </Link>
      <h1 className="text-2xl font-bold">{job.id}</h1>
      <Form {...form}>
        <form onSubmit={form.handleSubmit(onSubmit)} className="space-y-8">
          <FormField
            control={form.control}
            name="kind"
            disabled
            render={({ field }) => (
              <FormItem>
                <FormLabel>Kind</FormLabel>
                <FormControl>
                  <Input {...field} value={field.value} />
                </FormControl>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name="unique_key"
            disabled
            render={({ field }) => (
              <FormItem>
                <FormLabel>Unique Key</FormLabel>
                <FormControl>
                  <Input {...field} value={field.value || ""} />
                </FormControl>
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
                  // When the job loads, the list reports an empty choice first.
                  onValueChange={(status) => status && field.onChange(status)}
                  value={field.value}
                >
                  <FormControl {...field}>
                    <SelectTrigger>
                      <SelectValue placeholder="Select Job status Status" />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value="pending">Pending</SelectItem>
                    <SelectItem value="processing">Processing</SelectItem>
                    <SelectItem value="done">Done</SelectItem>
                    <SelectItem value="failed">Failed</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )}
          />

          <Button type="submit" disabled={!form.formState.isDirty}>
            Submit
          </Button>
        </form>
      </Form>
    </div>
  );
}
