import { getTeamBySlug } from "@/lib/team-queries";
import { UserInfoTokens } from "@/schema.types";
import { queryOptions } from "@tanstack/react-query";

/** The HTTP status in an error body from the API, if there is one. */
export function errorStatus(error: unknown): number | undefined {
  if (typeof error !== "object" || error === null) return undefined;
  return "status" in error && typeof error.status === "number"
    ? error.status
    : undefined;
}

/**
 * Loads a team and the user's membership in it. The server answers 403 when the
 * user isn't a member.
 */
export function teamAccessQuery(user: UserInfoTokens | null, teamSlug: string) {
  return queryOptions({
    queryKey: [
      { key: "team-by-slug-layout", userId: user?.user.id, teamSlug },
    ] as const,
    queryFn: async () => {
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token");
      }
      return getTeamBySlug(user.tokens.access_token, teamSlug);
    },
    retry: (failures: number, error: unknown) =>
      errorStatus(error) !== 403 && failures < 3,
    // Access can change at any time, so never start from an old answer.
    gcTime: 0,
    staleTime: 0,
  });
}
