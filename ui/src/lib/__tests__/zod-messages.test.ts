import "@/lib/zod-messages";
import { describe, expect, it } from "vitest";
import { z } from "zod";

const message = (schema: z.ZodType, value: unknown) =>
  schema.safeParse(value).error?.issues[0]?.message;

describe("default form messages", () => {
  it.each([
    [z.string(), undefined, "Required"],
    [z.enum(["todo", "done"]), undefined, "Required"],
    [z.string().min(1), "", "String must contain at least 1 character(s)"],
    [z.string().max(3), "abcd", "String must contain at most 3 character(s)"],
    [z.array(z.string()).min(1), [], "Array must contain at least 1 element(s)"],
    [z.coerce.number().int(), "1.5", "Must be a whole number"],
    [z.coerce.number().int(), "abc", "Must be a number"],
    [z.coerce.number().min(0), "-1", "Number must be greater than or equal to 0"],
    [z.string().email(), "x", "Invalid email address"],
  ])("%#: %s", (schema, value, expected) => {
    expect(message(schema, value)).toBe(expected);
  });

  it("keeps the message a schema sets itself", () => {
    expect(message(z.string().min(3, "Team name is required"), "")).toBe(
      "Team name is required",
    );
  });
});
