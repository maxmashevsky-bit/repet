import { NextRequest, NextResponse } from "next/server";
import { htmlPreviewOrigin, workspaceContentSecurityPolicy } from "./shared/lib/content-security-policy";

const workspaceRoute = /^\/(?:messages|calendar|tasks|family|settings|teaching)(?:\/|$)/;

export function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;
  if ((pathname === "/dashboard" || workspaceRoute.test(pathname)) && !request.cookies.has("repet_session")) {
    const loginURL = new URL("/login", request.url);
    loginURL.searchParams.set("returnTo", pathname + request.nextUrl.search);
    return NextResponse.redirect(loginURL);
  }
  const nonce = Buffer.from(crypto.randomUUID()).toString("base64");
  const policy = workspaceContentSecurityPolicy(nonce, htmlPreviewOrigin(), process.env.NODE_ENV === "development");
  const headers = new Headers(request.headers);
  // Next reads the request policy to attach the nonce to its own scripts.
  headers.set("Content-Security-Policy", policy);
  const response = NextResponse.next({ request: { headers } });
  if (process.env.WEB_CSP_MODE === "enforce") {
    response.headers.set("Content-Security-Policy", policy);
  } else {
    response.headers.set("Content-Security-Policy-Report-Only", policy);
  }
  return response;
}

export const config = {
  matcher: ["/((?!api/|_next/|fonts/|readyz$|favicon.ico$|icon.svg$|tutor-portrait.webp$|robots.txt$|sitemap.xml$).*)"]
};
