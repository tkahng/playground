import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ListPagination } from "@/components/list-pagination";
import { render } from "@/test/test-utils";

// Shows a list of 10 rows a page, with `pageCount` pages, open at `page`.
// Pages start at 1 here, as the user sees them.
function show(page: number, pageCount: number) {
  const onPageChange = vi.fn();
  render(
    <ListPagination
      pageIndex={page - 1}
      pageSize={10}
      total={pageCount * 10}
      onPageChange={onPageChange}
    />,
  );
  return onPageChange;
}

// What the user reads between Previous and Next, with … for skipped pages.
function shownPages() {
  return within(screen.getByRole("navigation"))
    .getAllByRole("listitem")
    .slice(1, -1)
    .map((item) => (item.querySelector("button") ? item.textContent : "…"))
    .join(" ");
}

// Every admin list uses these controls. An admin must be able to see how many
// pages there are, and to open any page that is shown with one click.
describe("ListPagination", () => {
  it.each([
    [1, 2, "1 2"],
    [4, 7, "1 2 3 4 5 6 7"],
    [1, 19, "1 2 3 4 5 … 19"],
    [4, 19, "1 2 3 4 5 … 19"],
    [5, 19, "1 … 4 5 6 … 19"],
    [15, 19, "1 … 14 15 16 … 19"],
    [16, 19, "1 … 15 16 17 18 19"],
    [19, 19, "1 … 15 16 17 18 19"],
  ])("on page %i of %i shows %s", (page, pageCount, expected) => {
    show(page, pageCount);
    expect(shownPages()).toBe(expected);
  });

  it("counts a last page that isn't full", () => {
    render(
      <ListPagination pageIndex={0} pageSize={10} total={21} onPageChange={vi.fn()} />,
    );
    expect(shownPages()).toBe("1 2 3");
  });

  it("opens the chosen, previous and next page", () => {
    const onPageChange = show(5, 19);

    fireEvent.click(screen.getByRole("button", { name: "Go to page 19" }));
    fireEvent.click(screen.getByRole("button", { name: "Go to previous page" }));
    fireEvent.click(screen.getByRole("button", { name: "Go to next page" }));

    // The list counts its pages from 0.
    expect(onPageChange.mock.calls).toEqual([[18], [3], [5]]);
  });

  it("marks the current page, also for screen readers", () => {
    show(5, 19);
    expect(screen.getByRole("button", { current: "page" })).toHaveTextContent("5");
  });

  it("stops at the first and the last page", () => {
    show(1, 2);
    expect(screen.getByRole("button", { name: "Go to previous page" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Go to next page" })).toBeEnabled();
  });

  it("is hidden when there is only one page", () => {
    show(1, 1);
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
  });

  // This happens after rows are deleted, or with an old link. Without a way
  // back, the user would be stuck on an empty list.
  it("leads back from a page that no longer exists", () => {
    const onPageChange = show(9, 1);

    expect(shownPages()).toBe("1");
    expect(screen.getByRole("button", { name: "Go to next page" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Go to previous page" }));

    expect(onPageChange).toHaveBeenCalledWith(0);
  });
});
