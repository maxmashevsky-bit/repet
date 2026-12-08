do $$
begin
  if exists(select 1 from password_reset_tokens group by user_id having count(*)>1) then
    raise exception '0026 downgrade requires an explicit reset-token retention decision';
  end if;
end $$;
drop table auth_rate_limits;
drop index password_reset_tokens_user_created_idx;
alter table password_reset_tokens add constraint password_reset_tokens_user_id_key unique(user_id);
