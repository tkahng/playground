import { useSearchParams } from "@/hooks/use-search-params";
import { CenteredSpinner } from "@/components/centered-spinner";
import { PlaygroundLandingHeader } from "@/components/playground-landing-header";
import { PlaygroundMinimalFooter } from "@/components/playground-minimal-footer";
import { Button } from "@/components/ui/button";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { getCheckoutSession } from "@/lib/api";
import { GetError } from "@/lib/error";
import { useQuery } from "@tanstack/react-query";
import { CheckCircle, Home, Settings } from "lucide-react";
import { Link } from "@tanstack/react-router";

const isOtherAccount = (error: Error) => GetError(error).status === 403;

export default function PaymentSuccessPage() {
  const { user, logout } = useAuthProvider();
  const [searchParams] = useSearchParams();
  const sessionId = searchParams.get("sessionId");
  const { data, isPending, isError, error } = useQuery({
    queryKey: ["subscription-by-session-id", sessionId],
    queryFn: async () => {
      if (!sessionId) {
        throw new Error("Missing session ID");
      }
      if (!user?.tokens.access_token) {
        throw new Error("Missing access token");
      }
      const sub = await getCheckoutSession(user.tokens.access_token, sessionId);
      return sub;
    },
    // Trying again doesn't help when the payment belongs to another account.
    retry: (count, error) => !isOtherAccount(error) && count < 3,
  });
  if (isPending) {
    return <CenteredSpinner />;
  }

  if (isError && isOtherAccount(error)) {
    return (
      <main className="flex min-h-screen items-center justify-center p-4">
        <div className="max-w-md space-y-4 text-center">
          <h1 className="text-2xl font-bold">
            This payment belongs to another account
          </h1>
          <p className="text-muted-foreground">
            You are signed in as {user?.user.email}, which can&apos;t see this
            payment. It doesn&apos;t mean that the payment failed, so please
            don&apos;t pay again. Sign in with the account that paid to see it.
          </p>
          {/* Signing out here leads to the sign-in page, and then back to this one. */}
          <Button onClick={logout}>Switch account</Button>
        </div>
      </main>
    );
  }

  if (isError) {
    const err = GetError(error);
    return <div>Error: {err?.detail}</div>;
  }

  if (!data) {
    return <div>No data</div>;
  }
  const team = data?.stripe_customer?.team;
  if (!team) {
    return <div>No team</div>;
  }
  return (
    <div className="flex flex-col min-h-screen ">
      <div className="px-4 md:px-6 lg:px-8 py-2 items-center sticky top-0 z-50 w-full bg-background shadow-sm border-b">
        <PlaygroundLandingHeader />
      </div>
      <main className="flex-1 flex items-center justify-center p-4">
        <div className="max-w-md w-full space-y-8">
          <div className="text-center">
            <div className="inline-flex items-center justify-center w-16 h-16 rounded-full bg-green-100 dark:bg-green-900 mb-4">
              <CheckCircle className="h-8 w-8 text-green-600 dark:text-green-300" />
            </div>
            <h1 className="text-3xl font-bold">Payment Successful!</h1>
            <p className="text-muted-foreground mt-2">
              Thank you for your payment. Your transaction has been completed.
            </p>
          </div>

          <div className="flex flex-col sm:flex-row gap-2">
            <Button variant="outline" className="flex-1" asChild>
              <Link to="/teams/$teamSlug/dashboard" params={{ teamSlug: team?.slug ?? '' }}>
                <Home className="mr-2 h-4 w-4" />
                Dashboard
              </Link>
            </Button>
            <Button className="flex-1" asChild>
              <Link to="/teams/$teamSlug/settings/billing" params={{ teamSlug: team?.slug ?? '' }}>
                <Settings className="mr-2 h-4 w-4" />
                Manage Subscription
              </Link>
            </Button>
          </div>
        </div>
      </main>
      <PlaygroundMinimalFooter />
    </div>
  );
}
