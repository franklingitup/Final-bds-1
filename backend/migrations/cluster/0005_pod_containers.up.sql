ALTER TABLE cluster_pods ADD COLUMN containers JSONB NOT NULL DEFAULT '[]'::jsonb;
