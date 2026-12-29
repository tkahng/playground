import { describe, expect, it } from "vitest";
import { getPagination, parseSearchParams } from "@/lib/search-params";

// The router puts quotes around text that looks like a number or other JSON.
// The rest of the address must be read as it is.
describe("parseSearchParams", () => {
  it("removes the router's quotes", () => {
    expect(parseSearchParams("?page=%221%22").get("page")).toBe("1");
  });

  it("leaves other values alone", () => {
    const params = parseSearchParams("?page=2&q=abc&open=%22&id=12345678901234567890");

    expect(params.get("page")).toBe("2");
    expect(params.get("q")).toBe("abc");
    // One quote is not valid JSON, and must not stop the page from loading.
    expect(params.get("open")).toBe('"');
    // As a number, this would lose its last digits.
    expect(params.get("id")).toBe("12345678901234567890");
  });
});

// Anyone can edit the address or open an old link. The server refuses a page
// that isn't a number and more than 100 rows, so a list falls back instead.
describe("getPagination", () => {
  const read = (search: string, defaultPageSize?: number) =>
    getPagination(new URLSearchParams(search), defaultPageSize);

  it("reads the page and its size", () => {
    expect(read("page=3&per_page=25")).toEqual({ pageIndex: 3, pageSize: 25 });
  });

  it("uses the first page and the list's own size by default", () => {
    expect(read("")).toEqual({ pageIndex: 0, pageSize: 10 });
    expect(read("", 6)).toEqual({ pageIndex: 0, pageSize: 6 });
  });

  it.each(["NaN", "-1", "1.5", "abc", "1e3"])("ignores the page %s", (page) => {
    expect(read(`page=${page}`).pageIndex).toBe(0);
  });

  it.each(["NaN", "0", "-5", "101"])("ignores the size %s", (size) => {
    expect(read(`per_page=${size}`).pageSize).toBe(10);
  });
});
