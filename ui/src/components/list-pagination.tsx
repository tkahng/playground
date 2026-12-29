import { ChevronLeft, ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Pagination,
  PaginationContent,
  PaginationEllipsis,
  PaginationItem,
} from "@/components/ui/pagination";

interface ListPaginationProps {
  /** Starts at 0, as in the API. */
  pageIndex: number;
  pageSize: number;
  /** The number of rows on all pages together. */
  total: number;
  onPageChange: (pageIndex: number) => void;
}

/**
 * The page numbers to show, starting at 1. More than 7 pages are shortened to
 * the first, the last and those around the current one, always in 7 places so
 * that the buttons don't move.
 */
function visiblePages(current: number, pageCount: number) {
  const range = (from: number, to: number) =>
    Array.from({ length: to - from + 1 }, (_, i) => from + i);

  if (pageCount <= 7) return range(1, pageCount);
  if (current <= 4) return [...range(1, 5), "end-gap", pageCount];
  if (current >= pageCount - 3)
    return [1, "start-gap", ...range(pageCount - 4, pageCount)];
  return [1, "start-gap", ...range(current - 1, current + 1), "end-gap", pageCount];
}

export function ListPagination({
  pageIndex,
  pageSize,
  total,
  onPageChange,
}: ListPaginationProps) {
  const pageCount = Math.max(1, Math.ceil(total / pageSize));

  // A page after the last one still needs a way back.
  if (pageCount === 1 && pageIndex === 0) return null;

  return (
    <Pagination className="justify-end">
      <PaginationContent className="flex-wrap">
        <PaginationItem>
          <Button
            variant="outline"
            size="sm"
            aria-label="Go to previous page"
            disabled={pageIndex === 0}
            onClick={() => onPageChange(Math.min(pageIndex, pageCount) - 1)}
          >
            <ChevronLeft />
            <span className="hidden sm:inline">Previous</span>
          </Button>
        </PaginationItem>
        {visiblePages(pageIndex + 1, pageCount).map((page) => (
          <PaginationItem key={page}>
            {typeof page === "number" ? (
              <Button
                variant={page === pageIndex + 1 ? "outline" : "ghost"}
                size="sm"
                className="min-w-8 px-2"
                aria-label={`Go to page ${page}`}
                aria-current={page === pageIndex + 1 ? "page" : undefined}
                onClick={() => onPageChange(page - 1)}
              >
                {page}
              </Button>
            ) : (
              <PaginationEllipsis className="size-8" />
            )}
          </PaginationItem>
        ))}
        <PaginationItem>
          <Button
            variant="outline"
            size="sm"
            aria-label="Go to next page"
            disabled={pageIndex + 1 >= pageCount}
            onClick={() => onPageChange(pageIndex + 1)}
          >
            <span className="hidden sm:inline">Next</span>
            <ChevronRight />
          </Button>
        </PaginationItem>
      </PaginationContent>
    </Pagination>
  );
}
