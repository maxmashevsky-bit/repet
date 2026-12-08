"use client";

import { useEffect, useState } from "react";
import { request } from "../../shared/api/client";
import type { AssignmentCard } from "../../shared/api/types";

type Page = { assignments: AssignmentCard[]; has_more: boolean; next_offset: number };

export function useAssignmentPage(userID: string, filter: string, query = "") {
  const [position, setPosition] = useState({ userID, filter, query, offset: 0 });
  const [revision, setRevision] = useState(0);
  const [loaded, setLoaded] = useState<{ key: string; page?: Page; error?: string }>();
  const offset = position.userID === userID && position.filter === filter && position.query === query ? position.offset : 0;
  const params = new URLSearchParams({ filter, q: query, offset: String(offset), view: "cards" }).toString();
  const key = `${userID}:${params}:${revision}`;
  useEffect(() => {
    const controller = new AbortController();
    request<Page>(`/api/v1/assignments?${params}`, { signal: controller.signal }).then(
      (page) => { if (!controller.signal.aborted) setLoaded({ key, page }); },
      (err: unknown) => {
        if (!controller.signal.aborted) setLoaded({ key, error: err instanceof Error ? err.message : "Не удалось загрузить задания" });
      }
    );
    return () => controller.abort();
  }, [key, params]);
  const current = loaded?.key === key ? loaded : undefined;
  return {
    items: current?.page?.assignments ?? [],
    loading: !current,
    error: current?.error,
    hasPrevious: offset > 0,
    hasNext: current?.page?.has_more === true,
    previous: () => setPosition({ userID, filter, query, offset: Math.max(0, offset - 100) }),
    next: () => {
      if (current?.page?.has_more) setPosition({ userID, filter, query, offset: current.page.next_offset });
    },
    reload: () => setRevision((value) => value + 1)
  };
}
