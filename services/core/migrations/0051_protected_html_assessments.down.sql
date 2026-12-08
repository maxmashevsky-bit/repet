do $$ begin
    if exists (select 1 from html_lessons where protected_assessment) then
        raise exception 'protected HTML sources require the private-source schema';
    end if;
end $$;

drop index html_protected_assessment_version_idx;
alter table html_conversions drop column protected_assessment;
alter table html_lessons drop constraint protected_html_source_is_private;
alter table html_lessons drop column protected_assessment;
