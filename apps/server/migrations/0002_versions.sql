ALTER TABLE trip_days ADD COLUMN version integer NOT NULL DEFAULT 1;
ALTER TABLE media_items ADD COLUMN version integer NOT NULL DEFAULT 1;
ALTER TABLE expenses ADD COLUMN version integer NOT NULL DEFAULT 1;
ALTER TABLE checklists ADD COLUMN version integer NOT NULL DEFAULT 1;
