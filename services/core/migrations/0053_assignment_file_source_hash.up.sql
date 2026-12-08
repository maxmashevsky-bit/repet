alter table assignment_files add column source_sha256 text
    check (source_sha256 is null or (purpose='submission' and source_sha256 ~ '^[0-9a-f]{64}$'));
