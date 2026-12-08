"use client";

import Link from "next/link";
import { useLayoutEffect, type ReactNode } from "react";

export function PrivacyPolicyLink({ children }: { children: ReactNode }) {
  useLayoutEffect(() => {
    const scrollY = window.history.state?.repetPrivacyScrollY;
    if (typeof scrollY !== "number") return;

    const interaction = new AbortController();
    const observer = new ResizeObserver(restore);
    const frame = window.requestAnimationFrame(() => {
      observer.observe(document.body);
      restore();
    });
    function stop() {
      window.cancelAnimationFrame(frame);
      observer.disconnect();
      interaction.abort();
    }
    function restore() {
      if (window.history.state?.repetPrivacyScrollY !== scrollY) {
        stop();
        return;
      }
      // The settings page can grow after the browser restores its history entry.
      window.scrollTo({ top: scrollY, behavior: "instant" });
      if (Math.abs(window.scrollY - scrollY) <= 1) stop();
    }
    for (const event of ["wheel", "touchmove", "pointerdown", "keydown"]) {
      window.addEventListener(event, stop, { passive: true, signal: interaction.signal });
    }
    return stop;
  }, []);

  return (
    <Link href="/privacy" onNavigate={() => {
      // The browser can restore the entry before Next.js has rendered its page.
      window.history.replaceState({ ...window.history.state, repetPrivacyScrollY: window.scrollY }, "");
    }}>
      {children}
    </Link>
  );
}
