# Architecture Overview

For the pilot, Go core, PostgreSQL, Next.js, and Compose are the running stack. The API shares request limits through PostgreSQL, and the content listener delivers isolated HTML using short-lived grants. [P0 architecture and verification](../P0_HARDENING_PLAN.md)

P1 keeps this deployment shape. HTTP login delegates to the Identity application use case, with PostgreSQL behind its narrow repository contract. PostgreSQL also holds durable PDF leases and coordinates migrations. Optional telemetry runs on private networks. The long-term page-BFF and domain services remain documented separately. [P1 architecture](../P1_ARCHITECTURE_REFACTORING.md) · [V2 boundaries](V2_MICROSERVICES.md)

The platform starts as a modular monolith. Business modules share one deployment unit but expose explicit service boundaries and avoid direct access to each other's private data.

```mermaid
flowchart LR
  Web[Next.js Web App] --> API[Go HTTP API]
  API --> Auth[Auth Module]
  API --> Users[Users and Profiles]
  API --> Relations[Invitations and Relations]
  API --> Lessons[Lessons]
  API --> Audit[Audit Log]
  API --> DB[(PostgreSQL)]
  API -.future.-> Storage[ObjectStorage Interface]
  API -.future.-> Messenger[Messenger Interface]
  API -.future.-> Video[VideoProvider Interface]
  API -.future.-> Identity[IdentityProvider Interface]
```

## Containers

```mermaid
flowchart TB
  Browser[Browser] --> Next[Next.js app]
  Next --> Core[Go core API]
  Core --> Postgres[(PostgreSQL)]
  Core --> Valkey[(Valkey future cache/realtime)]
  Core --> Mailpit[Mailpit local email]
  Core -.future.-> S3[S3-compatible object storage]
  Core -.future.-> LiveKit[LiveKit]
  Core -.future.-> Kratos[Ory Kratos]
```

## Module Boundaries

```mermaid
flowchart LR
  Auth --> HTTP[HTTP handlers]
  Users --> HTTP
  Invitations --> HTTP
  Relations --> HTTP
  Lessons --> HTTP
  HTTP --> Access[Access Policy]
  HTTP --> Identity[Identity login use case]
  Identity --> LoginRepository[Login repository contract]
  LoginRepository --> Store
  HTTP --> Audit
  Access --> Store[Repository interfaces]
  Store --> DB[(PostgreSQL)]
```

