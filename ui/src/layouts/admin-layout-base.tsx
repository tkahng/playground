import { useAuthProvider } from "@/hooks/use-auth-provider";
import { Navigate, Outlet, useRouterState } from "@tanstack/react-router";
import { toast } from "sonner";

export default function AdminLayoutBase() {
  const location = useRouterState({ select: (s) => s.location });
  const { user } = useAuthProvider();

  if (!user || !user.permissions?.includes("superuser")) {
    // This layout stays mounted until the sign-in page has loaded. Redirecting
    // again from there would nest redirect_to forever.
    if (location.pathname === "/signin") {
      return null;
    }
    toast.error("Unauthorized", {
      description: "You are not an admin",
      action: {
        label: "Close",
        onClick: () => console.log("Close"),
      },
    });
    const redirectTo = location.pathname + (location.searchStr || "");
    return (
      <Navigate to="/signin" search={{ redirect_to: redirectTo }} />
    );
  }
  return <Outlet />;
}
