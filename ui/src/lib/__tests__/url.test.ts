import { describe, expect, it } from "vitest";
import { decodeRedirectTo } from "../url";

const origin = window.location.origin;

describe("decodeRedirectTo", () => {
  it.each([
    ["a path", "/teams/a?tab=b", "/teams/a?tab=b"],
    ["an encoded value in a path", "/search?q=a%2Bb%26c", "/search?q=a%2Bb%26c"],
    ["a percent sign in a path", "/search?q=50%25", "/search?q=50%25"],
    ["a full address", `${origin}/teams/a?tab=b`, "/teams/a?tab=b"],
    ["an encoded path", encodeURIComponent("/teams/a?tab=b"), "/teams/a?tab=b"],
    [
      "an encoded full address",
      encodeURIComponent(`${origin}/teams/a?tab=b`),
      "/teams/a?tab=b",
    ],
  ])("reads %s", (_, value, want) => {
    expect(decodeRedirectTo(value).href).toBe(origin + want);
  });

  it.each(["/signin", "/signup", "/signin?redirect_to=%2Fsignin", encodeURIComponent("/signin")])(
    "never returns to %s",
    (value) => {
      expect(decodeRedirectTo(value, "/account").href).toBe(`${origin}/account`);
    },
  );

  it("uses the default without a value", () => {
    expect(decodeRedirectTo(null, "/account").href).toBe(`${origin}/account`);
  });
});
