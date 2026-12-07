CREATE TABLE IF NOT EXISTS products (
    sku text PRIMARY KEY,
    price_kopecks bigint NOT NULL CHECK (price_kopecks >= 0),
    stock bigint NOT NULL CHECK (stock >= 0)
);

CREATE TABLE IF NOT EXISTS sales (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sku text NOT NULL REFERENCES products (sku),
    amount bigint NOT NULL CHECK (amount >= 0)
);
