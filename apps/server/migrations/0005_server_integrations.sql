CREATE TABLE calendar_oauth_nonces (
  nonce text PRIMARY KEY,
  expires_at timestamptz NOT NULL
);
CREATE INDEX calendar_oauth_nonces_expiry_idx ON calendar_oauth_nonces(expires_at);

ALTER TABLE calendar_connections ADD COLUMN transition_id uuid;
ALTER TABLE plan_cards ADD COLUMN phone text;

ALTER TABLE outbox_jobs ADD COLUMN trip_id uuid;
ALTER TABLE outbox_jobs ALTER COLUMN max_attempts SET DEFAULT 6;
UPDATE outbox_jobs SET max_attempts=6 WHERE max_attempts=5 AND status IN ('queued','running');
CREATE INDEX outbox_dead_trip_idx ON outbox_jobs (trip_id, updated_at DESC, id) WHERE status='dead';

UPDATE outbox_jobs j SET trip_id=m.trip_id FROM media_items m
WHERE j.job_type IN ('media.extract_exif','media.analyze') AND j.payload=to_jsonb(m.id);
UPDATE outbox_jobs j SET trip_id=c.trip_id FROM plan_cards c
WHERE j.job_type='calendar.sync_card' AND j.payload->>'CardID'=c.id::text;
UPDATE outbox_jobs j SET trip_id=t.id FROM trips t
WHERE (j.job_type='media.curate_album' AND j.payload=to_jsonb(t.id))
   OR (j.job_type='media.curate_result' AND j.payload->>'TripID'=t.id::text);

CREATE TABLE push_devices (
  id uuid PRIMARY KEY,
  user_sub text NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  provider text NOT NULL CHECK (provider IN ('fcm','web_push')),
  endpoint text NOT NULL,
  p256dh text,
  auth text,
  UNIQUE (provider, endpoint),
  CHECK ((provider='web_push') = (p256dh IS NOT NULL AND auth IS NOT NULL))
);
CREATE INDEX push_devices_user_idx ON push_devices(user_sub);

CREATE INDEX outbox_calendar_transition_idx ON outbox_jobs ((payload->>'TransitionID'))
WHERE job_type='calendar.move_event' AND status<>'done';

CREATE TABLE push_device_sessions (
  device_id uuid NOT NULL REFERENCES push_devices(id) ON DELETE CASCADE,
  session_id text NOT NULL,
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (device_id, session_id)
);

DELETE FROM provider_cache WHERE provider IN ('transit.routes','transit.stations');

ALTER TABLE calendar_event_mappings ADD COLUMN trip_id uuid;
UPDATE calendar_event_mappings m SET trip_id=c.trip_id FROM plan_cards c WHERE c.id=m.card_id;
ALTER TABLE calendar_event_mappings ALTER COLUMN trip_id SET NOT NULL;
ALTER TABLE calendar_event_mappings DROP CONSTRAINT calendar_event_mappings_card_id_fkey;
CREATE INDEX calendar_event_mappings_target_idx ON calendar_event_mappings(calendar_id);

CREATE INDEX provider_cache_expires_idx ON provider_cache(expires_at);
