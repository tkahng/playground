import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { useTeam } from "@/hooks/use-team";
import {
  createTeamBillingPortalSession,
  getProductsWithPrices,
} from "@/lib/api";
import { canManageBilling } from "@/lib/billing";
import { SubscriptionWithPrice } from "@/schema.types";
import { useMutation, useQuery } from "@tanstack/react-query";
import { AlertCircle, CalendarX } from "lucide-react";
import { ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { toast } from "sonner";
import PricingMini from "./pricing/pricing-mini";
import { CenteredSpinner } from "./centered-spinner";

type SubscriptionWithPriceAndProduct = SubscriptionWithPrice;

interface Props {
  subscription: SubscriptionWithPriceAndProduct | null;
}

export default function TeamCustomerForm({ subscription }: Props) {
  //   const router = useRouter();
  const { user } = useAuthProvider();
  const { team, teamMember } = useTeam();
  const {
    data: products,
    isPending: isPendingProducts,
    isError: isErrorProducts,
    error: errorProducts,
  } = useQuery({
    queryKey: ["team-stripe-products-with-prices"],
    queryFn: async () => {
      const products = await getProductsWithPrices(undefined, "subscription");
      return { products };
    },
  });
  // const { pathname: currentPath } = useLocation();
  const portalMutation = useMutation({
    mutationFn: async () => {
      if (!user) {
        throw new Error("Please login to open the customer portal.");
      }
      if (!team) {
        throw new Error("Please join a team to open the customer portal.");
      }
      return createTeamBillingPortalSession(user.tokens.access_token, team.id);
    },
    onSuccess: (redirectUrl) => {
      window.location.href = redirectUrl;
    },
    onError: (error: Error) => {
      toast.error(error.message);
    },
  });

  const subscriptionPrice =
    subscription &&
    new Intl.NumberFormat("en-US", {
      style: "currency",
      currency: subscription?.price?.currency,
      minimumFractionDigits: 0,
    }).format((subscription?.price?.unit_amount || 0) / 100);

  const planName = subscription?.price?.product?.name;
  const paymentProblem =
    subscription?.status === "past_due"
      ? `You keep the ${planName} plan for now, but you lose it if the payment keeps failing.`
      : subscription?.status === "unpaid"
        ? `The ${planName} plan is off until the open invoice is paid.`
        : null;
  // Stripe sets cancel_at, cancel_at_period_end or both, depending on how the
  // plan was cancelled.
  const endsAt =
    subscription?.cancel_at ??
    (subscription?.cancel_at_period_end
      ? subscription.current_period_end
      : null);
  // An unpaid or paused subscription still exists, but doesn't give the plan.
  const hasPlan =
    subscription?.status !== "unpaid" && subscription?.status !== "paused";

  if (isPendingProducts) {
    return <CenteredSpinner />;
  }
  if (isErrorProducts) {
    return <div>{errorProducts.message}</div>;
  }
  return (
    <div>
      {!subscription && (
        <PricingMini
          user={user?.user}
          products={products?.products.data || []}
          subscription={null}
        />
      )}
      {subscription && (
        <Card
          title="Your Plan"
          description={
            hasPlan
              ? `You are currently on the ${planName} plan.`
              : `Your ${planName} subscription is ${subscription.status}.`
          }
          footer={
            subscription &&
            canManageBilling(teamMember) && (
              <div className="flex flex-col items-start justify-between sm:flex-row sm:items-center">
                <p className="pb-4 sm:pb-0">
                  Manage your subscription on Stripe.
                </p>
                <Button
                  // variant="slim"
                  onClick={() => portalMutation.mutate()}
                  disabled={portalMutation.isPending}
                >
                  Open customer portal
                </Button>
              </div>
            )
          }
        >
          {paymentProblem && (
            <Alert variant="destructive" className="mt-4">
              <AlertCircle className="h-4 w-4" />
              <AlertTitle>The last payment failed</AlertTitle>
              <AlertDescription>
                <p>
                  {paymentProblem}{" "}
                  {canManageBilling(teamMember)
                    ? "Open the customer portal to pay or to change the card."
                    : "Ask the billing owner to fix the payment."}
                </p>
              </AlertDescription>
            </Alert>
          )}
          {endsAt && (
            <Alert className="mt-4">
              <CalendarX className="h-4 w-4" />
              <AlertTitle>The plan is cancelled</AlertTitle>
              <AlertDescription>
                <p>
                  The {planName} plan ends on{" "}
                  {new Date(endsAt).toLocaleDateString("en-US", {
                    year: "numeric",
                    month: "long",
                    day: "numeric",
                  })}
                  .{" "}
                  {canManageBilling(teamMember)
                    ? "Open the customer portal to keep it."
                    : "Ask the billing owner to keep it."}
                </p>
              </AlertDescription>
            </Alert>
          )}
          <div className="mt-8 mb-4 text-xl font-semibold">
            {subscription ? (
              `$${
                ((subscription.price?.unit_amount || 0) *
                  subscription.quantity) /
                100
              }: ${subscriptionPrice} x ${subscription.quantity} users / ${
                subscription?.price?.interval
              }`
            ) : (
              <Link to="/pricing">Choose your plan</Link>
            )}
          </div>
        </Card>
      )}
    </div>
  );
}

interface CardProps {
  title: string;
  description?: string;
  footer?: ReactNode;
  children: ReactNode;
}

export function Card({ title, description, footer, children }: CardProps) {
  return (
    <div className="w-full max-w-3xl m-auto my-8 border rounded-md p border-zinc-700">
      <div className="px-5 py-4">
        <h3 className="mb-1 text-2xl font-medium">{title}</h3>
        <p className="text-zinc-300">{description}</p>
        {children}
      </div>
      {footer && (
        <div className="p-4 border-t rounded-b-md border-zinc-700 bg-zinc-900 text-zinc-500">
          {footer}
        </div>
      )}
    </div>
  );
}
