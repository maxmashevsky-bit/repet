import type { Metadata } from "next";
import { connection } from "next/server";
import { htmlPreviewOrigin, workspaceFramePolicy } from "../shared/lib/content-security-policy";
import "./styles.css";
import "./interface.css";

export const metadata: Metadata = {
  title: "Репет",
  description: "Спокойный кабинет для занятий, заданий и общения"
};

export default async function RootLayout({
  children
}: Readonly<{
  children: React.ReactNode;
}>) {
  // The document and its scripts use a nonce generated for this request.
  await connection();
  return (
    <html lang="ru">
      <head>
        {/* The document enforces frame rules while Next reads the full reporting policy for its nonce. */}
        {process.env.WEB_CSP_MODE === "enforce" ? null : (
          <meta httpEquiv="Content-Security-Policy" content={workspaceFramePolicy(htmlPreviewOrigin())} />
        )}
      </head>
      <body>{children}</body>
    </html>
  );
}
