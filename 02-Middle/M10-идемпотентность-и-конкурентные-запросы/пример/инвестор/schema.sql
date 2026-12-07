CREATE TABLE IF NOT EXISTS import_jobs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    account text NOT NULL, request_key text NOT NULL, digest bytea NOT NULL,
    UNIQUE (account, request_key)
);
CREATE TABLE IF NOT EXISTS imported_cash (
    source text NOT NULL, account text NOT NULL, op_id text NOT NULL,
    cash_kopecks bigint NOT NULL CHECK (cash_kopecks > 0),
    PRIMARY KEY (source, account, op_id)
);
