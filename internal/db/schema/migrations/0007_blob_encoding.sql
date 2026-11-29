-- Blob chunks may be stored gzip-compressed. sha256 in blobs and blob_chunks stays over the raw bytes, so every
-- Ref still verifies; only the stored form of a chunk changes.
--
-- encoding: how data is stored ('identity' = raw bytes, 'gzip' = gzip of the raw chunk).
-- gzip_tried: compression was considered and did not save enough, so compaction need not look again.
ALTER TABLE blob_chunks
    ADD COLUMN encoding   text NOT NULL DEFAULT 'identity' CHECK (encoding IN ('identity', 'gzip')),
    ADD COLUMN gzip_tried boolean NOT NULL DEFAULT false;
-- Chunks still waiting to be looked at by `t12 db compact`.
CREATE INDEX blob_chunks_uncompacted_idx ON blob_chunks (sha256, idx) WHERE encoding = 'identity' AND NOT gzip_tried;
