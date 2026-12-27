create table if not exists users (
 username text primary key,
 password bytea not null,
 admin boolean not null default false
);
create table if not exists groups (
 name text primary key,
 token bytea,
 secret text
);
create table if not exists memberships (
 username text references users,
 team text references groups,
 role text not null check(role in ('viewer','operator')),
 primary key(username,team)
);
create table if not exists sessions (
 digest bytea primary key,
 username text not null references users,
 expires timestamptz not null default now()+interval '8 hours'
);
create table if not exists invites (
 digest bytea primary key,
 team text not null references groups,
 issuer text not null references users,
 expires timestamptz not null default now()+interval '10 minutes'
);
create table if not exists devices (
 id bigint generated always as identity primary key,
 uid text,
 team text not null references groups,
 digest bytea unique not null,
 host text not null,
 os text not null,
 arch text not null,
 cpus integer not null,
 username text,
 memory bigint,
 version text,
 lastip text,
 seen timestamptz not null default now()
);

-- Idempotent upgrades for databases created by earlier builds.
alter table groups add column if not exists token bytea;
alter table groups add column if not exists secret text;
create unique index if not exists groups_token_key on groups(token) where token is not null;
alter table devices add column if not exists uid text;
alter table devices add column if not exists username text;
alter table devices add column if not exists memory bigint;
alter table devices add column if not exists version text;
alter table devices add column if not exists lastip text;
alter table devices add column if not exists notes text not null default '';
create unique index if not exists devices_uid_key on devices(uid) where uid is not null;

alter table devices add column if not exists report jsonb;
create table if not exists audio_settings (
 device bigint references devices on delete cascade,
 output text not null,
 setting jsonb not null,
 issuer text not null references users,
 expires timestamptz not null,
 primary key(device,output)
);

create table if not exists audit (
 id bigint generated always as identity primary key,
 at timestamptz not null default now(),
 username text not null,
 device bigint not null,
 action text not null,
 session text not null
);

alter table audit add column if not exists result text not null default 'ok';
alter table audit add column if not exists error text not null default '';
alter table audit add column if not exists prev_hash text not null default '';
alter table audit add column if not exists record_hash text not null default '';
alter table audit add column if not exists category text not null default 'audit';
alter table audit add column if not exists severity text not null default 'INFO';
alter table audit add column if not exists request_id text not null default '';
alter table audit add column if not exists trace_id text not null default '';
alter table audit add column if not exists duration_ms bigint not null default 0;
alter table audit add column if not exists metadata jsonb not null default '{}'::jsonb;
create index if not exists audit_category_at on audit(category, at desc);
create index if not exists audit_trace_id on audit(trace_id) where trace_id <> '';
create index if not exists audit_at_desc on audit(at desc);
create index if not exists audit_device_at on audit(device, at desc);
create index if not exists audit_username_at on audit(username, at desc);

alter table devices add column if not exists first_seen timestamptz not null default now();
alter table devices add column if not exists revoked_at timestamptz;

create table if not exists connection_events (
 id bigint generated always as identity primary key,
 device bigint not null references devices on delete cascade,
 event text not null,
 at timestamptz not null default now(),
 duration_s bigint not null default 0,
 version text not null default '',
 ip text not null default ''
);
create index if not exists connection_events_device_at on connection_events(device, at desc);

create table if not exists metrics_history (
 id bigint generated always as identity primary key,
 device bigint not null references devices on delete cascade,
 at timestamptz not null default now(),
 cpu_pct double precision not null default 0,
 mem_pct double precision not null default 0,
 disk_pct double precision not null default 0,
 net_rx_bps bigint not null default 0,
 net_tx_bps bigint not null default 0,
 battery_pct integer not null default -1,
 temp_c double precision not null default 0
);
create index if not exists metrics_history_device_at on metrics_history(device, at desc);

create table if not exists user_presets (
 id bigint generated always as identity primary key,
 username text not null references users on delete cascade,
 kind text not null constraint user_presets_kind_supported check(kind in ('popup', 'command', 'website')),
 name text not null,
 payload jsonb not null,
 updated timestamptz not null default now(),
 unique(username, kind, name)
);

do $$
begin
 if not exists (select 1 from pg_constraint where conrelid = 'user_presets'::regclass and conname = 'user_presets_kind_supported') then
  alter table user_presets add constraint user_presets_kind_supported check(kind in ('popup', 'command', 'website'));
  alter table user_presets drop constraint if exists user_presets_kind_check;
 end if;
end $$;

-- Enterprise IAM (Accounts, Account Groups with nesting, Custom Roles, Scoped Policies, Direct Permissions)
alter table users add column if not exists display_name text not null default '';
alter table users add column if not exists email text not null default '';
alter table users add column if not exists status text not null default 'active';
alter table users add column if not exists notes text not null default '';
alter table users add column if not exists created_at timestamptz not null default now();
alter table users add column if not exists last_login timestamptz;
alter table users add column if not exists last_activity timestamptz;
alter table users add column if not exists expires_at timestamptz;

create table if not exists account_groups (
 id bigint generated always as identity primary key,
 name text unique not null,
 description text not null default '',
 parent_id bigint references account_groups(id) on delete set null,
 owner text not null default '',
 created_at timestamptz not null default now()
);

create table if not exists account_group_members (
 group_id bigint not null references account_groups(id) on delete cascade,
 username text not null references users(username) on delete cascade,
 primary key(group_id, username)
);

create table if not exists roles (
 id bigint generated always as identity primary key,
 name text unique not null,
 description text not null default '',
 system boolean not null default false,
 permissions jsonb not null default '[]'::jsonb,
 created_at timestamptz not null default now()
);

create table if not exists user_roles (
 username text not null references users(username) on delete cascade,
 role_id bigint not null references roles(id) on delete cascade,
 scope_type text not null default 'global',
 scope_id text not null default '',
 primary key(username, role_id, scope_type, scope_id)
);

create table if not exists group_roles (
 group_id bigint not null references account_groups(id) on delete cascade,
 role_id bigint not null references roles(id) on delete cascade,
 scope_type text not null default 'global',
 scope_id text not null default '',
 primary key(group_id, role_id, scope_type, scope_id)
);

create table if not exists user_permissions (
 username text not null references users(username) on delete cascade,
 permission text not null,
 effect text not null check(effect in ('allow','deny')),
 scope_type text not null default 'global',
 scope_id text not null default '',
 primary key(username, permission, scope_type, scope_id)
);

create table if not exists policies (
 id bigint generated always as identity primary key,
 name text unique not null,
 description text not null default '',
 effect text not null check(effect in ('allow','deny')),
 permissions jsonb not null default '[]'::jsonb,
 scope_type text not null default 'global',
 scope_id text not null default '',
 conditions jsonb not null default '{}'::jsonb,
 priority integer not null default 100,
 enabled boolean not null default true,
 created_by text not null default '',
 updated_at timestamptz not null default now()
);

create table if not exists policy_bindings (
 policy_id bigint not null references policies(id) on delete cascade,
 subject_type text not null check(subject_type in ('user','group','role')),
 subject_id text not null,
 primary key(policy_id, subject_type, subject_id)
);

-- Persistent Task Scheduler
create table if not exists scheduled_jobs (
 id bigint generated always as identity primary key,
 name text not null,
 description text not null default '',
 action_id text not null,
 params jsonb not null default '{}'::jsonb,
 target_group text not null default '',
 target_devices jsonb not null default '[]'::jsonb,
 schedule_type text not null default 'interval',
 schedule_expr text not null default '1h',
 timezone text not null default 'UTC',
 max_runs integer not null default 0,
 run_count integer not null default 0,
 status text not null default 'active' check(status in ('active','paused','completed')),
 next_run_at timestamptz,
 last_run_at timestamptz,
 created_by text not null default '',
 updated_at timestamptz not null default now()
);
create index if not exists scheduled_jobs_due on scheduled_jobs(status, next_run_at);

create table if not exists scheduled_runs (
 id bigint generated always as identity primary key,
 job_id bigint not null references scheduled_jobs(id) on delete cascade,
 started_at timestamptz not null default now(),
 finished_at timestamptz,
 status text not null default 'running',
 summary text not null default '',
 results jsonb not null default '[]'::jsonb
);
create index if not exists scheduled_runs_job on scheduled_runs(job_id, id desc);

create table if not exists port_forward_rules (
 id bigint generated always as identity primary key,
 device_id bigint not null references devices(id) on delete cascade,
 name text not null default '',
 local_port integer not null default 0,
 remote_host text not null default '127.0.0.1',
 remote_port integer not null,
 active boolean not null default false,
 created_by text not null default '',
 updated_at timestamptz not null default now()
);
alter table port_forward_rules add column if not exists activated_for_admin boolean not null default false;
alter table port_forward_rules add column if not exists activated_by_groups jsonb not null default '[]'::jsonb;
alter table port_forward_rules add column if not exists activated_by_devices jsonb not null default '[]'::jsonb;
create index if not exists port_forward_rules_dev on port_forward_rules(device_id, id);

create table if not exists vpn_route_rules (
 id bigint generated always as identity primary key,
 device_id bigint not null references devices(id) on delete cascade,
 name text not null default '',
 cidr text not null,
 active boolean not null default false,
 activated_for_admin boolean not null default false,
 activated_by_groups jsonb not null default '[]'::jsonb,
 activated_by_devices jsonb not null default '[]'::jsonb,
 created_by text not null default '',
 updated_at timestamptz not null default now()
);
alter table vpn_route_rules add column if not exists activated_for_admin boolean not null default false;
alter table vpn_route_rules add column if not exists activated_by_groups jsonb not null default '[]'::jsonb;
create index if not exists vpn_route_rules_dev on vpn_route_rules(device_id, id);

create table if not exists peripheral_claims (
 id bigint generated always as identity primary key,
 device_id bigint not null references devices(id) on delete cascade,
 peripheral_id text not null,
 peripheral_name text not null default '',
 kind text not null default 'storage',
 direction text not null default 'remote_to_local',
 mount_point text not null default '',
 claimed_by text not null,
 claimed_at timestamptz not null default now()
);
create unique index if not exists peripheral_claims_unique on peripheral_claims(device_id, peripheral_id);
create index if not exists peripheral_claims_dev on peripheral_claims(device_id, id);

-- Agent Profiles & Revisions
create table if not exists agent_profiles (
 id bigint generated always as identity primary key,
 group_name text not null references groups(name) on delete cascade,
 name text not null,
 description text not null default '',
 version integer not null default 1,
 settings jsonb not null default '{}'::jsonb,
 created_by text not null default '',
 created_at timestamptz not null default now(),
 updated_at timestamptz not null default now(),
 deleted_at timestamptz
);
create index if not exists agent_profiles_group on agent_profiles(group_name) where deleted_at is null;

create table if not exists agent_profile_revisions (
 id bigint generated always as identity primary key,
 profile_id bigint not null references agent_profiles(id) on delete cascade,
 version integer not null,
 settings jsonb not null default '{}'::jsonb,
 note text not null default '',
 created_by text not null default '',
 created_at timestamptz not null default now(),
 unique(profile_id, version)
);

alter table devices add column if not exists profile_id bigint references agent_profiles(id) on delete set null;
alter table devices add column if not exists profile_version integer not null default 0;
alter table devices add column if not exists install_id text not null default '';
update devices set install_id=gen_random_uuid()::text where install_id='' and uid is null;
alter table devices add column if not exists config_overrides jsonb;
alter table devices add column if not exists applied_config jsonb;
alter table devices add column if not exists config_sync_status text not null default 'synced';
alter table devices add column if not exists config_sync_error text not null default '';
alter table devices add column if not exists config_synced_at timestamptz;
create index if not exists devices_profile on devices(profile_id) where profile_id is not null;

-- Activity Logging (Applications, Disk Activity, Screenshots)
create table if not exists app_activity_logs (
 id bigint generated always as identity primary key,
 device_id bigint not null references devices(id) on delete cascade,
 app_name text not null default '',
 window_title text not null default '',
 started_at timestamptz not null,
 duration_s bigint not null default 0,
 username text not null default '',
 log_date text not null
);
create index if not exists app_activity_device_date on app_activity_logs(device_id, log_date, started_at desc);

create table if not exists disk_activity_logs (
 id bigint generated always as identity primary key,
 device_id bigint not null references devices(id) on delete cascade,
 event_time timestamptz not null,
 event_type text not null check(event_type in ('created','moved','renamed','deleted')),
 username text not null default '',
 path1 text not null default '',
 path2 text not null default '',
 log_date text not null
);
create index if not exists disk_activity_device_date on disk_activity_logs(device_id, log_date, event_time desc);

create table if not exists screenshot_logs (
 id bigint generated always as identity primary key,
 device_id bigint not null references devices(id) on delete cascade,
 captured_at timestamptz not null,
 size_bytes bigint not null default 0,
 log_date text not null,
 file_path text not null
);
create index if not exists screenshot_logs_device_date on screenshot_logs(device_id, log_date, captured_at desc);
