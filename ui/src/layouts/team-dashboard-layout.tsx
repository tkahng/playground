import { CenteredSpinner } from "@/components/centered-spinner";
import { teamLinks } from "@/components/links";
import { MainNav } from "@/components/main-nav";
import { PlaygroundMinimalFooter } from "@/components/playground-minimal-footer";
import { TeamHeader } from "@/components/team-header";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useTeam } from "@/hooks/use-team";
import { errorStatus, teamAccessQuery } from "@/lib/team-access";
import { useQuery } from "@tanstack/react-query";
import { Navigate, Outlet, useParams, useRouterState } from "@tanstack/react-router";
import { useEffect } from "react";
import { toast } from "sonner";

export default function TeamDashboardLayout() {
  const { user } = useAuthProvider();
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const { teamSlug = "" } = useParams({ strict: false });
  const { setTeam, team, teamMember } = useTeam();
  const { data, error, isFetching } = useQuery({
    ...teamAccessQuery(user, teamSlug),
    enabled: !!user && !!teamSlug,
    // Loading the team replaces the saved one, which resets open forms.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  // The saved team can belong to another page or another account.
  const isCurrentTeam =
    !!team && team.slug === teamSlug && teamMember?.user_id === user?.user.id;
  const failure = isFetching ? null : error;
  const isRefused = errorStatus(failure) === 403;

  useEffect(() => {
    if (data) setTeam({ ...data.team, member: data.member });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data]);

  useEffect(() => {
    if (!failure) return;
    // Development mode runs effects twice, and the ID keeps one message.
    const id = `team-access-${teamSlug}`;
    if (isRefused && isCurrentTeam) {
      setTeam(null);
      toast.error(`You no longer have access to ${team.name}`, { id });
    } else if (isRefused) {
      toast.error("You don't have access to this team", { id });
    } else if (!isCurrentTeam) {
      toast.error("Could not load the team", {
        id,
        description: "Please try again",
      });
    }
    // Only a new failure needs a message, not the changes it causes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [failure]);

  if (!user) {
    return <div>No user found.</div>;
  }
  if (failure && (isRefused || !isCurrentTeam)) {
    return <Navigate to="/teams" />;
  }
  if (!isCurrentTeam) {
    return <CenteredSpinner />;
  }
  if (pathname === "/teams/settings/billing") {
    return <Navigate to="/teams/$teamSlug/settings/billing" params={{ teamSlug: team.slug }} />;
  }
  return (
    <div className="min-h-screen flex flex-col">
      <div className="px-4 md:px-6 lg:px-8 py-2 items-center sticky top-0 z-50 w-full bg-background shadow-sm border-b">
        <TeamHeader />
        <MainNav links={teamLinks(team.slug)} />
      </div>
      <main className="flex-1">
        <Outlet />
      </main>
      <PlaygroundMinimalFooter />
    </div>
  );
}
