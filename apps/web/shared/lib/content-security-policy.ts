export function htmlPreviewOrigin() {
  return new URL(process.env.HTML_PREVIEW_PUBLIC_URL ?? "http://html.localhost:8081").origin;
}

export function workspaceFramePolicy(previewOrigin: string) {
  return `frame-src ${previewOrigin}; object-src 'none'; base-uri 'self'`;
}

export function workspaceContentSecurityPolicy(nonce: string, previewOrigin: string, development: boolean) {
  return [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${development ? " 'unsafe-eval'" : ""}`,
    "script-src-attr 'none'",
    "style-src 'self' 'unsafe-inline'",
    "img-src 'self' data: blob:",
    "font-src 'self' data:",
    development ? "connect-src 'self' ws: wss:" : "connect-src 'self'",
    "worker-src 'self' blob:",
    "frame-ancestors 'none'",
    "form-action 'self'",
    workspaceFramePolicy(previewOrigin)
  ].join("; ");
}
