import { RouteMap } from "@/components/route-map";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { ApiError, GetError } from "@/lib/error";
import {
  acceptInvitation,
  declineInvitation,
  getTeamInvitationByToken,
} from "@/lib/team-queries";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Navigate, useNavigate, useRouterState } from "@tanstack/react-router";
import { ArrowRight, Check, Home } from "lucide-react";
import { toast } from "sonner";

/**
 * Whether asking again can't change the answer, as for an unknown or expired invitation. A timeout
 * (408) and too many requests (429) can pass.
 */
function isFinal(error: unknown) {
  if (!ApiError.isApiError(error) || !error.status) return false;
  const { status } = error;
  return status >= 400 && status < 500 && status !== 408 && status !== 429;
}

export default function UserTeamInvitationRedirectPage() {
  const location = useRouterState({ select: (s) => s.location });
  const params = new URLSearchParams(location.search);
  const navigate = useNavigate();
  const { user } = useAuthProvider();
  const token = params.get("token");
  const { data, isPending, error } = useQuery({
    queryKey: [{ key: "team-invitation-by-token", token }],
    queryFn: async () => {
      if (!token) {
        throw new ApiError("Missing token");
      }
      return getTeamInvitationByToken(token);
    },
    enabled: !!token,
    retry: (failures, error) => !isFinal(error) && failures < 3,
  });

  const acceptMutation = useMutation({
    mutationFn: async (token?: string) => {
      if (!user?.tokens.access_token) {
        throw new ApiError("Missing access token");
      }
      if (!token) {
        throw new ApiError("Missing invitation token");
      }
      const result = await acceptInvitation(user.tokens.access_token, token);
      if (!result) {
        throw new ApiError("Failed to accept invitation");
      }
      return result;
    },
    onSuccess: () => {
      toast.success("Invitation accepted successfully");
      navigate({ to: `/teams/${data?.team?.slug}/dashboard` });
    },
    onError: (err) => {
      const error = GetError(err);
      toast.error(`Failed to accept invitation: ${error?.detail}`);
    },
  });
  const declineMutation = useMutation({
    mutationFn: async (token?: string) => {
      if (!user?.tokens.access_token) {
        throw new ApiError("Missing access token");
      }
      if (!token) {
        throw new ApiError("Missing invitation token");
      }
      const result = await declineInvitation(user.tokens.access_token, token);
      if (!result) {
        throw new ApiError("Failed to decline invitation");
      }
      return result;
    },
    onSuccess: () => {
      toast.success("Invitation declined successfully");
      navigate({ to: RouteMap.ACCOUNT_OVERVIEW_TEAMS_INVITATION });
    },
    onError: (err) => {
      toast.error(`Failed to decline role: ${err.message}`);
    },
  });
  const disabled = acceptMutation.isPending || declineMutation.isPending;
  function onAccept() {
    acceptMutation.mutate(token!);
  }
  function onDecline() {
    declineMutation.mutate(token!);
  }
  // This page stays mounted until the next page has loaded, and the token is
  // already gone then. Redirecting to sign-up again from there would never end.
  if (!location.pathname.startsWith("/team-invitation")) {
    return null;
  }
  if (!token) {
    return (
      <div>
        <p>Error: Missing token</p>
      </div>
    );
  }
  if (isPending) {
    return (
      <div>
        <p>Loading...</p>
      </div>
    );
  }

  if (error) {
    return (
      <div>
        <p>Error: {error.message}</p>
      </div>
    );
  }
  if (!data?.team) {
    return (
      <div>
        <p>Error: Team not found</p>
      </div>
    );
  }
  if (!user) {
    return (
      <Navigate
        to={RouteMap.SIGNUP}
        search={{
          redirect_to: location.pathname + location.searchStr,
          email: data.email,
        }}
      />
    );
  }

  return (
    <div className="flex min-h-screen flex-col">
      <div className="flex flex-1 items-center justify-center">
        <Card className="max-w-md w-full">
          <CardHeader className="text-center">
            <div className="mx-auto rounded-full w-12 h-12 bg-green-100 dark:bg-green-900 flex items-center justify-center mb-4">
              <Check className="h-6 w-6 text-green-600 dark:text-green-300" />
            </div>
            <CardTitle className="text-2xl">Team Invitation</CardTitle>
            <CardDescription>
              You have been invited to join the team: {data.team.name}
            </CardDescription>
          </CardHeader>
          <CardContent className="text-center">
            <p className="text-muted-foreground">
              by {data.inviter_member?.user?.email}
            </p>
          </CardContent>
          <CardFooter className="flex flex-col space-y-2">
            <Button className="w-full" disabled={disabled} onClick={onAccept}>
              <ArrowRight className="mr-2 h-4 w-4" />
              Accept
            </Button>
            <Button
              variant="outline"
              className="w-full"
              disabled={disabled}
              onClick={onDecline}
            >
              <Home className="mr-2 h-4 w-4" />
              Decline
            </Button>
          </CardFooter>
        </Card>
      </div>
    </div>
  );
}
