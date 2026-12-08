-- Previously issued links have no issuing session and cannot be migrated safely.
delete from html_preview_grants;

alter table html_preview_grants
    add column session_id uuid not null references sessions(id) on delete cascade;
create index html_preview_session_idx on html_preview_grants(session_id);
