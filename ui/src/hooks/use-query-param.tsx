import { useNavigate, useRouterState } from "@tanstack/react-router";
import { parseSearchParams } from "@/lib/search-params";

export function useQueryParams(name: string) {
  const navigate = useNavigate();
  const search = useRouterState({ select: (s) => s.location.searchStr });
  const searchParams = parseSearchParams(search);
  const value = searchParams.get(name);

  const onClick = (next: string | null) => {
    const params = parseSearchParams(search);
    if (next) {
      params.set(name, next);
    } else {
      params.delete(name);
    }
    // @ts-expect-error – search schema not declared per-route; runtime is correct
    navigate({ search: () => Object.fromEntries(params.entries()), replace: true });
  };

  return { param: value, onClick };
}
