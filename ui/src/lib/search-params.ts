/**
 * Reads the address's search string. The router puts quotes around text that
 * looks like a number or other JSON (`?page=%221%22`), and this removes them.
 */
export function parseSearchParams(search: string): URLSearchParams {
  const params = new URLSearchParams(search);
  for (const [key, value] of [...params]) {
    if (!value.startsWith('"')) continue;
    try {
      const text: unknown = JSON.parse(value);
      if (typeof text === "string") params.set(key, text);
    } catch {
      // Not written by the router, so it stays as it is.
    }
  }
  return params;
}

/** The most rows the API returns for one page. */
const MAX_PAGE_SIZE = 100;

/** Reads a list's page, which starts at 0. Invalid values get the default. */
export function getPagination(params: URLSearchParams, defaultPageSize = 10) {
  const page = params.get("page") ?? "";
  const pageSize = Number(params.get("per_page"));
  return {
    pageIndex: /^\d+$/.test(page) ? Number(page) : 0,
    pageSize:
      Number.isInteger(pageSize) && pageSize > 0 && pageSize <= MAX_PAGE_SIZE
        ? pageSize
        : defaultPageSize,
  };
}
