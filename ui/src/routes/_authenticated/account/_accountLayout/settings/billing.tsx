import { RouteMap } from "@/components/route-map";
import { createFileRoute, redirect } from "@tanstack/react-router";

// Plans belong to teams. This keeps old links to the personal billing page working.
export const Route = createFileRoute(
  "/_authenticated/account/_accountLayout/settings/billing"
)({
  beforeLoad: () => {
    throw redirect({ to: RouteMap.ACCOUNT_OVERVIEW_TEAMS, replace: true });
  },
});
