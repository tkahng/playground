import { useNavigate, useRouterState } from "@tanstack/react-router";
import { parseSearchParams } from "@/lib/search-params";

export function useTabs<T extends string = string>(
  defaultValue: T,
  allowed: readonly T[]
) {
  const navigate = useNavigate();
  const search = useRouterState({ select: (s) => s.location.searchStr });
  const searchParams = parseSearchParams(search);
  const value = searchParams.get("tab");

  const tab = allowed.includes(value as T) ? (value as T) : defaultValue;

  const onClick = (next: T) => {
    const params = parseSearchParams(search);
    params.set("tab", next);
    // @ts-expect-error – search schema not declared per-route; runtime is correct
    navigate({ search: () => Object.fromEntries(params.entries()), replace: true });
  };

  return { tab, onClick };
}
