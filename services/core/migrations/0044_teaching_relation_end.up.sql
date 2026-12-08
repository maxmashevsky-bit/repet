alter table relations add column ended_at timestamptz;
-- Previously ended rows have no recorded cutoff for outstanding invitations.
update relations set ended_at=clock_timestamp() where status='ended';
