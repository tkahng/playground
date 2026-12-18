import { TeamMember } from "@/schema.types";

// Matches the API: the owner role carries the billing permission, and the
// member must also hold billing access.
export function canManageBilling(member: TeamMember | null) {
  return member?.role === "owner" && member.has_billing_access;
}
