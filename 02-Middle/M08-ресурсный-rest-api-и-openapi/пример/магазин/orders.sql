CREATE TABLE IF NOT EXISTS api_orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sku text NOT NULL REFERENCES products,
    quantity bigint NOT NULL CHECK (quantity > 0)
);
