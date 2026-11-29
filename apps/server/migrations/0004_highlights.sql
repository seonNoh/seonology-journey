CREATE TABLE trip_highlights (
  trip_id uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
  media_id uuid NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
  position integer NOT NULL CHECK (position >= 0),
  PRIMARY KEY (trip_id, media_id),
  UNIQUE (trip_id, position)
);
