import "@/lib/zod-messages";
import { describe, expect, it } from "vitest";
import { z } from "zod";

const message = (schema: z.ZodType, value: unknown) =>
  schema.safeParse(value).error?.issues[0]?.message;

const text = z.string();
const list = z.array(z.string());
const number = z.coerce.number();

describe("default form messages", () => {
  it.each<[string, z.ZodType, unknown, string]>([
    ["missing text", text, undefined, "Required"],
    ["missing choice", z.enum(["todo", "done"]), undefined, "Required"],
    ["short text", text.min(1), "", "String must contain at least 1 character(s)"],
    ["long text", text.max(3), "abcd", "String must contain at most 3 character(s)"],
    ["short list", list.min(1), [], "Array must contain at least 1 element(s)"],
    ["long list", list.max(1), ["a", "b"], "Array must contain at most 1 element(s)"],
    ["fraction", number.int(), "1.5", "Must be a whole number"],
    ["not a number", number.int(), "abc", "Must be a number"],
    ["below minimum", number.min(0), "-1", "Number must be greater than or equal to 0"],
    ["at exclusive minimum", number.gt(0), "0", "Number must be greater than 0"],
    ["above maximum", number.max(5), "6", "Number must be less than or equal to 5"],
    ["at exclusive maximum", number.lt(5), "5", "Number must be less than 5"],
    ["email", text.email(), "x", "Invalid email address"],
    ["url", text.url(), "x", "Invalid URL"],
  ])("%s", (_name, schema, value, expected) => {
    expect(message(schema, value)).toBe(expected);
  });

  it("keeps the message a schema sets itself", () => {
    expect(message(z.string().min(3, "Team name is required"), "")).toBe(
      "Team name is required",
    );
  });
});
