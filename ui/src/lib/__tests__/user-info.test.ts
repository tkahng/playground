import { afterEach, expect, it, vi } from "vitest";

vi.mock("@/lib/client", () => ({ client: { GET: vi.fn() } }));

import { getUserInfo } from "@/lib/api";
import { client } from "@/lib/client";

afterEach(() => vi.clearAllMocks());

// The admin page shows where each permission comes from, and only lets admins remove a direct
// one. The API sends the IDs of the roles, and the page needs their names.
it("lists a user's permissions with the roles that give them", async () => {
  const editor = { id: "role-1", name: "editor" };
  const answers: Record<string, unknown> = {
    "/api/admin/users/{user-id}": { id: "user-2" },
    "/api/admin/roles": { data: [editor, { id: "role-2", name: "writer" }] },
    "/api/admin/users/{user-id}/permissions": {
      data: [
        { id: "p-1", name: "read", is_directly_assigned: true, role_ids: null },
        {
          id: "p-2",
          name: "edit",
          is_directly_assigned: false,
          role_ids: ["role-1"],
        },
      ],
    },
  };
  vi.mocked(client.GET).mockImplementation((async (path: string) => ({
    data: answers[path] ?? { data: [] },
  })) as never);

  const { permissions } = await getUserInfo("token", "user-2");

  expect(permissions).toMatchObject([
    { name: "read", is_directly_assigned: true, roles: [] },
    { name: "edit", is_directly_assigned: false, roles: [editor] },
  ]);
});
