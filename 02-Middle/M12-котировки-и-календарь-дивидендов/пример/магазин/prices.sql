.bail on
PRAGMA foreign_keys=ON;
CREATE TABLE prices (
    sku TEXT, effective TEXT, version INTEGER, known TEXT NOT NULL,
    kopecks INTEGER NOT NULL CHECK (kopecks >= 0),
    PRIMARY KEY (sku,effective,version)
) STRICT;
INSERT INTO prices VALUES
    ('A','2025-02-09',1,'2025-02-09',100),
    ('A','2025-02-11',1,'2025-02-11',110);
CREATE TABLE coupons (
    code TEXT PRIMARY KEY, starts TEXT NOT NULL, ends TEXT NOT NULL,
    discount INTEGER NOT NULL CHECK (discount >= 0), CHECK (starts < ends)
) STRICT;
INSERT INTO coupons VALUES
    ('STOP','2025-02-09','2025-02-12',15),
    ('USE','2025-02-09','2025-02-12',15);
CREATE TABLE changes (
    code TEXT REFERENCES coupons, day TEXT, version INTEGER,
    status TEXT NOT NULL CHECK(status IN ('объявлена','отменена','применена')),
    used_by TEXT, PRIMARY KEY(code,day,version),
    CHECK ((status='применена') = (used_by IS NOT NULL))
) STRICT;
INSERT INTO changes VALUES
    ('STOP','2025-02-08',1,'объявлена',NULL),
    ('STOP','2025-02-10',1,'отменена',NULL),
    ('USE','2025-02-08',1,'объявлена',NULL),
    ('USE','2025-02-10',1,'применена','O3');
CREATE TABLE checks (
    id TEXT PRIMARY KEY, sku TEXT NOT NULL, day TEXT NOT NULL, as_of TEXT NOT NULL,
    coupon TEXT REFERENCES coupons
) STRICT;
INSERT INTO checks VALUES
    ('O0','A','2025-02-08','2025-02-12',NULL),
    ('O1','A','2025-02-09','2025-02-12','STOP'),
    ('O2','A','2025-02-10','2025-02-12','STOP'),
    ('O3','A','2025-02-10','2025-02-12','USE'),
    ('O4','A','2025-02-11','2025-02-12','USE'),
    ('O5','A','2025-02-12','2025-02-12','USE');
CREATE VIEW selected AS
SELECT o.*, p.effective, p.kopecks, c.starts, c.ends, c.discount, e.status, e.used_by
FROM checks o
LEFT JOIN prices p ON p.rowid=(
    SELECT x.rowid FROM prices x WHERE x.sku=o.sku
      AND x.effective<=o.day AND x.known<=o.as_of
    ORDER BY x.effective DESC,x.version DESC LIMIT 1
)
LEFT JOIN coupons c ON c.code=o.coupon
LEFT JOIN changes e ON e.rowid=(
    SELECT h.rowid FROM changes h WHERE h.code=o.coupon AND h.day<=o.day
    ORDER BY h.day DESC,h.version DESC LIMIT 1
);
CREATE VIEW receipts AS
SELECT id,day,effective,kopecks,status,
    CASE WHEN coupon IS NULL THEN 'без акции'
         WHEN day<starts OR day>=ends THEN 'вне срока'
         WHEN status='применена' AND used_by=id THEN 'скидка'
         ELSE 'без скидки' END AS rule,
    CASE WHEN day>=starts AND day<ends AND status='применена' AND used_by=id
         THEN MAX(0,kopecks-discount) ELSE kopecks END AS total
FROM selected;
.nullvalue NULL
SELECT id,effective,kopecks,status,rule,total FROM receipts ORDER BY id;
INSERT INTO prices VALUES ('A','2025-02-13',1,'2025-02-12',130);
SELECT id,effective,total FROM receipts WHERE id='O2';
WITH days(day) AS (VALUES ('2025-02-08'),('2025-02-09'),('2025-02-11'),('2025-02-12'))
SELECT day,day>=starts AND day<ends AS inside
FROM days JOIN coupons ON code='USE' ORDER BY day;
BEGIN;
INSERT INTO prices VALUES ('A','2025-02-09',2,'2025-02-14',105);
SELECT id,as_of,kopecks FROM selected WHERE id='O2';
UPDATE checks SET as_of='2025-02-14' WHERE id='O2';
SELECT id,as_of,kopecks FROM selected WHERE id='O2';
ROLLBACK;
SELECT id,as_of,kopecks FROM selected WHERE id='O2';
