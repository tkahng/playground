import {
  ProviderConnectionForm,
  providerNames,
} from "@/components/connections";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useAuthProvider } from "@/hooks/use-auth-provider";
import { ApiError } from "@/lib/error";
import { SignupInput } from "@/schema.types";
import { Link, useRouterState } from "@tanstack/react-router";
import { Lock } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

export default function SignupPage() {
  const { user } = useAuthProvider();
  const [input, setInput] = useState<SignupInput>({
    email: "",
    password: "",
    name: "",
  });
  const [loading, setLoading] = useState(false);
  const [sentTo, setSentTo] = useState<string>();
  const { signUp } = useAuthProvider();

  const location = useRouterState({ select: (s) => s.location });
  const params = new URLSearchParams(location.search);
  const redirectTo = params.get("redirect_to");
  const email = params.get("email");

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    setLoading(true);

    try {
      await signUp({
        email: email || input.email,
        password: input.password,
        name: input.name,
      });
      setLoading(false);
      setSentTo(email || input.email);
    } catch (error) {
      if (ApiError.isApiError(error)) {
        toast.error(error.detail, {
          description: "Please try again",
        });
      } else if (error instanceof Error) {
        toast.error(error.message, {
          description: "Please try again",
        });
      } else {
        console.error(error);
        toast.error("unknown error", {
          description: "Please try again",
        });
      }
      setLoading(false);
    }
  };

  function handleChange(e: React.ChangeEvent<HTMLInputElement>) {
    const key = e.target.id;
    const value = e.target.value;
    setInput((values) => ({
      ...values,
      [key]: value,
    }));
  }
  if (user) {
    return (
      <div className="flex min-h-screen flex-col">
        <div className="flex flex-1 items-center justify-center ">
          <Card className="w-full max-w-md">
            <CardHeader className="">
              <CardTitle className="text-center text-2xl font-bold">
                You are already logged in
              </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col">
              <Button asChild>
                <Link to={RouteMap.ACCOUNT_DASHBOARD}>Go to Dashboard</Link>
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    );
  }
  if (sentTo) {
    // After signing in, people enter the code, and then go to the page they came for.
    const verifyEmail = redirectTo
      ? `${RouteMap.VERIFY_EMAIL}?${new URLSearchParams({ redirect_to: redirectTo })}`
      : RouteMap.VERIFY_EMAIL;
    return (
      <div className="flex min-h-screen flex-col">
        <div className="flex flex-1 items-center justify-center">
          <Card className="w-full max-w-md">
            <CardHeader>
              <CardTitle className="text-center text-2xl font-bold">
                Check your email to continue
              </CardTitle>
              <CardDescription className="text-center">
                We sent an email to {sentTo}. It tells you what to do next. If it
                contains a code, sign in to enter it.
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col">
              <Button asChild>
                <Link
                  to={RouteMap.SIGNIN}
                  search={{ redirect_to: verifyEmail, email: sentTo }}
                >
                  Sign in
                </Link>
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    );
  }
  return (
    <div className="flex min-h-screen flex-col">
      <div className="flex flex-1 items-center justify-center">
        <Card className="w-full max-w-md">
          <CardHeader className="space-y-1">
            <CardTitle className="text-center text-2xl font-bold">
              Create your account
            </CardTitle>
            <CardDescription className="text-center">
              Enter your details to get started with Playground
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-1">
            <form onSubmit={handleSubmit} className="space-y-4">
              <div className="space-y-2">
                <div className="space-y-4">
                  <Label htmlFor="name">Full Name</Label>
                  <Input
                    id="name"
                    placeholder="John Doe"
                    required
                    name="name"
                    type="text"
                    onChange={handleChange}
                  />
                </div>
                <div className="space-y-4">
                  <Label htmlFor="email">Email</Label>
                  <Input
                    id="email"
                    placeholder={email || "tkahng+01@gmail.com"}
                    required
                    disabled={!!email}
                    name="email"
                    type="email"
                    onChange={handleChange}
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="password">Password</Label>
                  <Input
                    id="password"
                    required
                    name="password"
                    pattern=".{8,100}"
                    title="Use 8 to 100 characters"
                    placeholder="Password123!"
                    type="password"
                    onChange={handleChange}
                  />
                </div>
              </div>
              <Button className="w-full" type="submit" disabled={loading}>
                <Lock className="mr-2 h-4 w-4" /> Create account
              </Button>
            </form>
          </CardContent>
          <CardFooter className="flex flex-col space-y-4">
            <div className="text-center text-sm text-gray-500 dark:text-gray-400">
              Already have an account?{" "}
              <Link
                className="text-primary underline-offset-4 hover:underline"
                to={RouteMap.SIGNIN}
                search={location.search ? Object.fromEntries(params.entries()) : {}}
              >
                Sign in
              </Link>
            </div>
            <div className="relative">
              <div className="relative flex justify-center text-xs uppercase">
                <span className="px-2 text-muted-foreground">
                  Or continue with
                </span>
              </div>
            </div>
            <div className="flex flex-row justify-center space-x-4">
              <ul className="flex flex-row justify-center space-x-4">
                {providerNames.map((providerName) => (
                  <li key={providerName}>
                    <ProviderConnectionForm
                      type="Login"
                      providerName={providerName}
                      redirectTo={redirectTo}
                      email={email || undefined}
                    />
                  </li>
                ))}
              </ul>
            </div>
          </CardFooter>
        </Card>
      </div>
    </div>
  );
}
