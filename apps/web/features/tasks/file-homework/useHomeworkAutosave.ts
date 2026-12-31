"use client";

import { useCallback, useEffect, useRef, useState } from "react";

export function useHomeworkAutosave(dirty: boolean, enabled: boolean, save: () => Promise<void>, change: unknown) {
  const running = useRef(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  const flush = useCallback(async () => {
    if (running.current) return false;
    if (!dirty) return true;
    running.current = true;
    setSaving(true);
    setError("");
    try {
      await save();
      return true;
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Не удалось сохранить черновик.");
      return false;
    } finally {
      running.current = false;
      setSaving(false);
    }
  }, [dirty, save]);

  useEffect(() => {
    if (!dirty || !enabled || saving || error) return;
    const timeout = window.setTimeout(() => void flush(), 850);
    return () => window.clearTimeout(timeout);
  }, [change, dirty, enabled, error, flush, saving]);

  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  return { saving, error, flush, clearError: () => setError("") };
}
