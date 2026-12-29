# Third Party Notices

This file records third-party dependencies used by the application and its container images.

| Name | Source | Version | License | Use | Distributed with product | Risk | Alternative |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Go | https://go.dev | local toolchain | BSD-3-Clause | compiler/runtime | runtime-linked | low | none |
| go-chi/chi | https://github.com/go-chi/chi | v5.2.2 | MIT | HTTP routing | yes, library | low | stdlib router |
| jackc/pgx | https://github.com/jackc/pgx | v5.9.2 | MIT | PostgreSQL driver/pool | yes, library | low | database/sql driver |
| golang.org/x/crypto | https://cs.opensource.google/go/x/crypto | v0.59.0 | BSD-3-Clause | bcrypt password hashing | yes, library | low | Argon2id package after parameter review |
| golang.org/x/net | https://cs.opensource.google/go/x/net | v0.63.0 | BSD-3-Clause | HTML tokenization | yes, library | low | none |
| Next.js | https://github.com/vercel/next.js | 16.4.5 | MIT | frontend framework | yes, library | low | Remix |
| React | https://github.com/facebook/react | 19.2.7 | MIT | UI library | yes, library | low | Preact |
| sharp-libvips | https://sharp.pixelplumbing.com | 1.3.4 (libvips 8.18.7 in the Linux arm64 web image) | LGPL-3.0-or-later | Next.js image processing | yes, shared library | distribution terms to review | none recorded |
| caniuse-lite | https://github.com/browserslist/caniuse-lite | 1.0.30001805 in the Linux arm64 web image | CC-BY-4.0 | browser compatibility data | yes, web image | attribution to verify | none recorded |
| TypeScript | https://github.com/microsoft/TypeScript | 5.9.3 | Apache-2.0 | type checking | no runtime | low | none |
| Poppler and poppler-utils | https://poppler.freedesktop.org | 25.12.0-r1 in the Linux arm64 PDF worker image | GPL-2.0-or-later (Alpine package metadata) | PDF extraction commands | yes, worker image | distribution terms to review | none recorded |
| PostgreSQL image | https://github.com/docker-library/postgres | 16.16-alpine | PostgreSQL License | database service | server image | low | managed PostgreSQL |
| gosu | https://github.com/tianon/gosu | 1.20, commit `29b939aa5bd4` | Apache-2.0 | PostgreSQL container entrypoint | server image | low | none |
| Caddy | https://github.com/caddyserver/caddy | v2.11.9 | Apache-2.0 | HTTPS reverse proxy | server image | low | none |
| Valkey image | https://github.com/valkey-io/valkey | 7-alpine | BSD-3-Clause | local Docker service | no | low | Redis-compatible managed service |
| Mailpit image | https://github.com/axllent/mailpit | v1.20 | MIT | local email testing | no | low | MailHog |
| Manrope | https://github.com/googlefonts/manrope | variable font | OFL-1.1 | cabinet typography | yes, web font | low | system font stack |
