ALTER TABLE users ADD COLUMN immich_geo_window_minutes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN geo_cluster_radius_m INTEGER NOT NULL DEFAULT 0;
ALTER TABLE batches ADD COLUMN geo_confirmed INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_batch_assets_immich ON batch_assets (immich_asset_id);
