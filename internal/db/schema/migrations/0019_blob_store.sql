-- Where a blob's bytes are (internal/db/objects.go): 'db' in blob_chunks, as every blob written so far; 'r2' in the
-- Cloudflare R2 bucket under blobs/<sha256>, with no chunks. Neon's free plan allows 5 GB of network transfer a
-- month and blob reads were about 40% of it; R2 charges nothing for reads.
ALTER TABLE blobs ADD COLUMN IF NOT EXISTS store text NOT NULL DEFAULT 'db';
