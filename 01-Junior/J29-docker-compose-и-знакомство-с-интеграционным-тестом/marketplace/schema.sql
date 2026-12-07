CREATE TABLE IF NOT EXISTS products (
    sku text PRIMARY KEY,
    price_kopecks bigint NOT NULL CHECK (price_kopecks >= 0),
    stock bigint NOT NULL CHECK (stock >= 0)
);
CREATE TABLE IF NOT EXISTS sales (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sku text NOT NULL REFERENCES products,
    amount bigint NOT NULL CHECK (amount >= 0)
);
INSERT INTO products VALUES ('A', 125, 10), ('B', 200, 3)
ON CONFLICT (sku) DO NOTHING;
