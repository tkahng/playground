import { RouteMap } from "@/components/route-map";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field";
import {
  InputOTP,
  InputOTPGroup,
  InputOTPSlot,
} from "@/components/ui/input-otp";
import { Spinner } from "@/components/ui/spinner";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { confirmVerificationOtp } from "@/lib/api";
import { decodeRedirectTo } from "@/lib/url";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation } from "@tanstack/react-query";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { REGEXP_ONLY_DIGITS } from "input-otp";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { toast } from "sonner";
import z from "zod";

const otpSchema = z.object({
  otp: z.string().length(6, "The code must be 6 digits"),
});

export default function VerifyEmailPage() {
  const { user, checkAuth } = useAuthProvider();
  const rawSearch = useRouterState({ select: (s) => s.location.searchStr });
  const searchParams = new URLSearchParams(rawSearch);
  const redirectTo = searchParams.get("redirect_to");
  const [isPending, setIsPending] = useState(false);
  const navigate = useNavigate();
  const form = useForm<z.infer<typeof otpSchema>>({
    resolver: zodResolver(otpSchema),
    defaultValues: {
      otp: "",
    },
  });
  const navigateTo = decodeRedirectTo(redirectTo, RouteMap.ACCOUNT_DASHBOARD);

  const mutation = useMutation({
    onMutate: () => {
      setIsPending(true);
    },
    mutationFn: async ({ otp }: { otp: string }) => {
      if (!user?.tokens.access_token) {
        throw new Error("User is not authenticated");
      }
      await confirmVerificationOtp(user.tokens.access_token, otp);
    },
    onSuccess: () => {
      toast.success("Email verified successfully!");
      navigate({
        to: navigateTo.pathname as "/" ,
        search: navigateTo.search
          ? Object.fromEntries(new URLSearchParams(navigateTo.search).entries())
          : {},
      });
      checkAuth().catch(() => {});
    },
    onError: (error) => {
      toast.error(`Failed to verify email: ${error.message}`);
    },
    onSettled: () => {
      form.reset();
      setIsPending(false);
    },
  });

  function onUpdateSubmit(data: z.infer<typeof otpSchema>) {
    mutation.mutate(data);
  }

  if (!user) {
    toast.error("User is not authenticated", {
      description: "Please sign in",
    });
    navigate({
      to: RouteMap.SIGNIN,
      search: rawSearch ? Object.fromEntries(searchParams.entries()) : {},
    });
    return;
  }

  if (user.user.email_verified_at) {
    toast.warning("Email already verified");
    navigate({ to: RouteMap.ACCOUNT_DASHBOARD });
    return;
  }

  return (
    <div className="flex-row">
      <div className="flex min-h-svh w-full items-center justify-center p-6 md:p-10">
        <div className="w-full max-w-xs">
          <Card>
            <CardHeader>
              <CardTitle>Enter verification code</CardTitle>
              <CardDescription>
                We sent a 6-digit code to your email.
              </CardDescription>
            </CardHeader>
            <CardContent>
              <form id="otp-form" onSubmit={form.handleSubmit(onUpdateSubmit)}>
                <Controller
                  name="otp"
                  control={form.control}
                  render={({ field, fieldState }) => {
                    return (
                      <FieldGroup>
                        <Field data-invalid={fieldState.invalid}>
                          <FieldLabel htmlFor="otp">
                            Verification code
                          </FieldLabel>
                          <InputOTP
                            inputMode="numeric"
                            autoComplete="one-time-code"
                            maxLength={6}
                            pattern={REGEXP_ONLY_DIGITS}
                            // A code copied from an email can have spaces around it
                            pasteTransformer={(text) => text.replace(/\D/g, "")}
                            id="otp"
                            required
                            aria-invalid={fieldState.invalid}
                            name={field.name}
                            value={field.value}
                            onChange={field.onChange}
                            onComplete={form.handleSubmit(onUpdateSubmit)}
                          >
                            <InputOTPGroup className="gap-2.5 *:data-[slot=input-otp-slot]:rounded-md *:data-[slot=input-otp-slot]:border">
                              <InputOTPSlot index={0} />
                              <InputOTPSlot index={1} />
                              <InputOTPSlot index={2} />
                              <InputOTPSlot index={3} />
                              <InputOTPSlot index={4} />
                              <InputOTPSlot index={5} />
                            </InputOTPGroup>
                          </InputOTP>
                          <FieldDescription>
                            Enter the 6-digit code sent to your email.
                          </FieldDescription>
                          {fieldState.invalid && (
                            <FieldError errors={[fieldState.error]} />
                          )}
                        </Field>
                      </FieldGroup>
                    );
                  }}
                />
              </form>
              <div className="flex flex-col items-center justify-center gap-2 pt-6">
                <Button
                  form="otp-form"
                  disabled={isPending}
                  type="submit"
                  className="w-full"
                >
                  {isPending ? <Spinner /> : "Verify"}
                </Button>
                <Link
                  to={RouteMap.SIGNIN}
                  className="text-sm text-primary hover:underline"
                >
                  Back to sign in
                </Link>
              </div>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}
