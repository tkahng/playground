import { ApiError, GetError } from "@/lib/error";
import { client } from "@/lib/client";
import { getTeamBySlug, getTeamTeamMembers } from "@/lib/team-queries";
import { afterEach, describe, expect, it, vi } from "vitest";

afterEach(() => vi.restoreAllMocks());

// Every message about a failed request goes through GetError. If it doesn't recognise the
// server's answer, the user sees an empty message.
describe("GetError", () => {
  it.each([
    // The API framework adds a link to the schema.
    [
      "the API framework",
      {
        $schema: "http://localhost/schemas/ErrorModel.json",
        title: "Unprocessable Entity",
        status: 422,
        detail: "validation failed",
      },
    ],
    // Middleware and our own service errors send the same fields without it.
    [
      "middleware",
      {
        title: "Forbidden",
        status: 403,
        detail: "you are not part of the task's team",
      },
    ],
  ])("keeps the message and status of an error from %s", (_, body) => {
    const error = GetError(body as unknown as Error);

    expect(error).toBeInstanceOf(ApiError);
    expect(error.detail).toBe(body.detail);
    expect(error.status).toBe(body.status);
  });

  // A failure in the browser, such as a lost connection, has only a message.
  it("keeps the message of an ordinary error", () => {
    const error = GetError(new TypeError("Failed to fetch"));

    expect(error.detail).toBe("Failed to fetch");
    expect(error.status).toBeUndefined();
  });
});

// Pages show error.message of a failed load directly, so these must throw a real error and not
// the plain answer from the server, which has no message.
describe("a refused team request", () => {
  it.each([
    ["getTeamBySlug", () => getTeamBySlug("token", "acme")],
    [
      "getTeamTeamMembers",
      () => getTeamTeamMembers({ token: "token", teamId: "team-1" }),
    ],
  ])("%s throws the server's message and status", async (_, load) => {
    vi.spyOn(client, "GET").mockResolvedValue({
      error: { title: "Forbidden", status: 403, detail: "not your team" },
    } as never);

    await expect(load()).rejects.toMatchObject({
      message: "not your team",
      status: 403,
    });
  });
});
