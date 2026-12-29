alter table tutor_applications
    drop constraint tutor_application_consent_complete,
    drop column consent_version,
    drop column consent_channel,
    drop column consent_received_at;
