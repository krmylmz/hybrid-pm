-- 0008_fx_rate_updated: when a manual exchange rate was last entered (FR-606).

ALTER TABLE fx_rate ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
