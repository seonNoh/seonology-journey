CREATE TABLE provider_quota (
  provider text NOT NULL,
  kst_date date NOT NULL,
  count integer NOT NULL CHECK (count > 0),
  PRIMARY KEY (provider, kst_date)
);
