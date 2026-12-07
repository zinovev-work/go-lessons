CREATE TABLE IF NOT EXISTS attempts (
    buyer_id text NOT NULL,
    request_key text NOT NULL CHECK (request_key <> ''),
    sku text NOT NULL,
    quantity bigint NOT NULL CHECK (quantity > 0),
    order_id bigint UNIQUE REFERENCES api_orders(id),
    PRIMARY KEY (buyer_id, request_key)
);
