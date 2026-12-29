alter table tutor_applications
    add column consent_version text,
    add column consent_channel text,
    add column consent_received_at timestamptz,
    add constraint tutor_application_consent_complete check (
        (consent_version is null and consent_channel is null and consent_received_at is null)
        or (consent_version is not null and length(consent_version) between 1 and 64
            and consent_channel is not null and consent_channel in ('web', 'telegram')
            and consent_received_at is not null)
    );
