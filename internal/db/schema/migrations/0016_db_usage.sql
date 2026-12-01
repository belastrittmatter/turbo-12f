-- Database transfer the factory itself measured (internal/db/meter.go): Neon's free plan allows 5 GB of network
-- transfer a month and cuts the database off past it, so each process (source "ui" = the web server, "worker" = a
-- GitHub Actions run) adds the response bytes and HTTPS calls it has read to its row of the day about once a minute.
-- The Usage page sums the rows. A row is only ever added to, never read back by the writer.
CREATE TABLE IF NOT EXISTS db_usage (
    day    date   NOT NULL,
    source text   NOT NULL,
    bytes  bigint NOT NULL DEFAULT 0,
    calls  bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (day, source)
);
