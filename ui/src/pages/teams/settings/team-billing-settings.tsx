import { CenteredSpinner } from "@/components/centered-spinner";
import { DashboardSidebar } from "@/components/dashboard-sidebar";
import { teamSettingLinks } from "@/components/links";
import TeamCustomerForm from "@/components/team-customer-form";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useTeam } from "@/hooks/use-team";
import { getTeamSubscriptions } from "@/lib/api";
import { useQuery } from "@tanstack/react-query";

export default function TeamBillingSettingPage() {
  const { user } = useAuthProvider();
  const { team } = useTeam();
  const { data, isPending, isError, error } = useQuery({
    queryKey: ["team-billing-settings", team?.id],
    queryFn: async () => {
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token");
      }
      if (!team?.id) {
        throw new Error("Current team member team ID is required");
      }
      try {
        return getTeamSubscriptions(user.tokens.access_token, team.id);
      } catch {
        return null;
      }
    },
    retry: false,
  });
  if (isPending) {
    return <CenteredSpinner />;
  }
  if (isError) {
    return <div>Error: {error.message}</div>;
  }
  if (!team?.id) {
    return <div>Error: Team ID is required</div>;
  }
  return (
    <div className="flex">
      <DashboardSidebar links={teamSettingLinks(team.slug)} />
      <div className="flex-1 space-y-6 p-12 w-full">
        <TeamCustomerForm subscription={data as null} />
      </div>
    </div>
  );
}
