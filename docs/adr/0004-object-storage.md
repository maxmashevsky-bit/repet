# ADR 0004: Object Storage Boundary

## Status

Accepted.

## Decision

Expose object storage through an `ObjectStorage` interface. Production target is S3-compatible private storage. Local development may use a filesystem adapter after upload scanning controls are implemented.

## Consequences

File lifecycle, malware scanning, signed URLs, quotas, and audit can be enforced by our backend regardless of storage provider.

## Restricted Chat Upload Policy (2026-10-30)

Chat v1 uses positive content validation and content disarm/reconstruction rather than accepting arbitrary documents: only bounded PNG/JPEG are decoded and re-encoded without source metadata/trailing bytes; UTF-8 TXT rejects binary/control/format characters and is downloaded as plain text with attachment disposition. Original image bytes never enter storage. This is a scanning control for this narrow allowlist, NOT a general-purpose antivirus guarantee. PDF, office files, SVG/HTML, executables and archives remain rejected until a quarantine/scanner policy exists for them. Do not broaden the allowlist with MIME sniffing alone.

Chat and PDF imports keep their objects behind the private storage interface. Chat downloads recheck the active conversation and use no-store, nosniff and a sandbox policy. Chat uploads have a per-owner limit of 50 MiB and 100 files, with at most 4 MiB per file and 4 million pixels per image. Unsent files expire after 24 hours. The worker releases the storage quota, schedules the private object for deletion and retries after a storage failure. Published attachments remain immutable.

Migration `0050_attachment_quota` counts existing and new chat files, assignment attachments, receipt images, PDF originals and PDF figures together. The limit is 256 MiB and 500 files per account and 2 GiB and 5000 files per organization. Usage already above a limit can decrease. Assignment files use a 5 MiB total request limit. The server reconstructs PNG/JPEG and sends PDFs through the private Poppler worker for validation. For a submission photo changed by normalization, migration `0053_assignment_file_source_hash` stores the original checksum. Only the submitting student receives it to confirm a retry after a lost response. New PDF imports make their originals downloadable after successful processing and an owner check.

Uploading and deleting attachments records audit events in the metadata transaction. Authenticated downloads record access. After an uncertain database commit, object cleanup checks for a recorded reference before removing data. Retention of sent files, receipts and rejected PDF imports requires an owner policy.
