create index sessions_expiry_idx on sessions(expires_at);
create index sessions_active_user_idx on sessions(organization_id,user_id,created_at desc,id) where revoked_at is null;
create index password_reset_tokens_expiry_idx on password_reset_tokens(expires_at);
create index email_verification_tokens_expiry_idx on email_verification_tokens(expires_at);
