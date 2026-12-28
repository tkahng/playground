import { taskProjectGet } from "@/lib/task-queries";
import { taskQueryKeys } from "@/lib/task-query-keys";
import { useQuery } from "@tanstack/react-query";
import { useParams } from "@tanstack/react-router";
import { useAuthProvider } from "./use-auth-provider";

export function useProject() {
  const { user } = useAuthProvider();
  const { projectId } = useParams({ strict: false });
  return useQuery({
    queryKey: taskQueryKeys.project(projectId),
    queryFn: async () => {
      return await taskProjectGet(user!.tokens.access_token, projectId!);
    },
    enabled: !!user?.tokens.access_token && !!projectId,
  });
}
