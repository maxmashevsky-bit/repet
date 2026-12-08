drop trigger revoke_sessions_on_role_change on users;
drop function revoke_sessions_on_role_change();
drop table account_mfa_recovery_codes;
drop table account_totp;
alter table sessions drop column mfa_verified_at;
