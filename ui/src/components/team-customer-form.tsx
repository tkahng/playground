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
import { useQuery } from "@tanstack/react-query";
import { AlertCircle } from "lucide-react";
import { ReactNode, useState } from "react";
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
  const [isSubmitting, setIsSubmitting] = useState(false);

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
  // An unpaid or paused subscription still exists, but doesn't give the plan.
  const hasPlan =
    subscription?.status !== "unpaid" && subscription?.status !== "paused";

  const handleStripePortalRequest = async () => {
    setIsSubmitting(true);
    if (!user) {
      setIsSubmitting(false);
      toast.error("Please login to open the customer portal.");
      return;
    }
    if (!team) {
      setIsSubmitting(false);
      toast.error("Please join a team to open the customer portal.");
      return;
    }
    const redirectUrl = await createTeamBillingPortalSession(
      user.tokens.access_token,
      team?.id,
    );
    window.location.href = redirectUrl;
    setIsSubmitting(false);
  };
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
                  onClick={handleStripePortalRequest}
                  // loading={isSubmitting}
                  disabled={isSubmitting}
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
