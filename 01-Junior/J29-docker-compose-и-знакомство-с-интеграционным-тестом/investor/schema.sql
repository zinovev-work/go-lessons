CREATE TABLE accounts (
    id integer PRIMARY KEY,
    currency text NOT NULL DEFAULT 'RUB'
);
CREATE TABLE operations (
    id integer PRIMARY KEY,
    account_id integer NOT NULL REFERENCES accounts(id),
    fee_kopecks bigint NOT NULL CHECK (fee_kopecks >= 0)
);
INSERT INTO accounts (id) VALUES (1);
