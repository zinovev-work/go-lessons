-- name: ListOrdersPage :many
SELECT id, sku, price_kopecks, created_at
FROM orders
WHERE (created_at, id) < ($1, $2)
ORDER BY created_at DESC, id DESC
LIMIT $3;

-- name: InsertOrderBatch :batchexec
INSERT INTO orders (id, sku, price_kopecks, created_at)
VALUES ($1, $2, $3, $4);
