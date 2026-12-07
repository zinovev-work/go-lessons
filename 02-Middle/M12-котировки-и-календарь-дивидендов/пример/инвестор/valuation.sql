.bail on
.read labs/m07/month.sql
.nullvalue NULL
CREATE TEMP TABLE snapshot AS
SELECT CAST(readfile('labs/m12/market.json') AS TEXT) AS doc;
CREATE TEMP VIEW quotes AS
SELECT value->>'symbol' AS symbol, value->>'date' AS day,
       value->>'price_kopecks' AS kopecks
FROM snapshot,json_each(doc,'$.quotes') WHERE doc->>'currency'='RUB';
CREATE TEMP VIEW history AS
SELECT 'M03' AS edition,account,day,kind,symbol,qty,cash,fee FROM observations
WHERE source='demo' AND path='labs/m03/broker-a.csv' AND version='A'
UNION ALL
SELECT 'M07',account,day,kind,symbol,qty,cash,fee FROM current_ops WHERE source='demo';
CREATE TEMP VIEW positions AS
WITH days(day) AS (VALUES ('2025-02-27'),('2025-02-28'))
SELECT h.edition,h.account,d.day,SUM(h.cash-h.fee) AS balance,
       SUM(CASE WHEN h.symbol='AAA' AND h.kind='buy' THEN h.qty
                WHEN h.symbol='AAA' AND h.kind='sell' THEN -h.qty ELSE 0 END) AS shares
FROM history h JOIN days d ON h.day<=d.day GROUP BY h.edition,h.account,d.day;
CREATE TEMP VIEW valued AS
SELECT p.*,q.day AS quote_day,q.kopecks,
       CASE WHEN p.shares=0 THEN p.balance
            WHEN q.kopecks IS NOT NULL THEN p.balance+p.shares*q.kopecks END AS total
FROM positions p LEFT JOIN quotes q ON q.symbol='AAA' AND q.day=(
    SELECT MAX(x.day) FROM quotes x WHERE x.symbol='AAA' AND x.day<=p.day
);
SELECT edition,account,day,balance,shares,quote_day,total FROM valued ORDER BY edition,account,day;
CREATE TEMP TABLE events (
    id TEXT PRIMARY KEY,symbol TEXT,record_day TEXT,pay_day TEXT,per_share INTEGER
);
INSERT INTO events SELECT 'F',value->>'symbol',value->>'record_date',value->>'payment_date',
       value->>'per_share_kopecks' FROM snapshot,json_each(doc,'$.dividends');
INSERT INTO events VALUES ('C','AAA','2025-02-21','2025-03-05',25);
CREATE TEMP TABLE notices(id TEXT,day TEXT,status TEXT,PRIMARY KEY(id,day));
INSERT INTO notices SELECT 'F','2025-02-01',value->>'status' FROM snapshot,json_each(doc,'$.dividends');
INSERT INTO notices VALUES ('C','2025-02-15','announced'),('C','2025-02-24','cancelled');
CREATE TEMP TABLE postings (
    evidence TEXT PRIMARY KEY, event_id TEXT, account TEXT, day TEXT, kopecks INTEGER
);
INSERT INTO postings
SELECT 'statement-1','F',value->>'account',value->>'date',value->>'cash_kopecks'
FROM snapshot,json_each(doc,'$.cash_statement') WHERE value->>'kind'='dividend';
CREATE TEMP VIEW entitled AS
SELECT h.edition,e.id,e.record_day,e.pay_day,e.per_share,
       SUM(CASE h.kind WHEN 'buy' THEN h.qty WHEN 'sell' THEN -h.qty ELSE 0 END) AS shares
FROM events e JOIN history h ON h.account='P1' AND h.symbol=e.symbol AND h.day<=e.record_day
GROUP BY h.edition,e.id;
CREATE TEMP VIEW settlement AS
WITH cuts(day) AS (VALUES ('2025-02-22'),('2025-03-05'),('2025-03-06'))
SELECT e.*,c.day AS as_of,
       (SELECT status FROM notices n WHERE n.id=e.id AND n.day<=c.day ORDER BY day DESC LIMIT 1) AS status,
       (SELECT SUM(kopecks) FROM postings p WHERE p.account='P1' AND p.event_id=e.id AND p.day<=c.day) AS paid,
       (SELECT MAX(day) FROM postings p WHERE p.account='P1' AND p.event_id=e.id AND p.day<=c.day) AS booked
FROM entitled e CROSS JOIN cuts c;
CREATE TEMP VIEW reconciliation AS
SELECT *, CASE status WHEN 'announced' THEN shares*per_share WHEN 'cancelled' THEN 0 END AS expected
FROM settlement;
SELECT edition,id,record_day,shares,pay_day,status,expected,booked,paid,
       COALESCE(paid,0)-expected AS difference
FROM reconciliation WHERE as_of='2025-03-06' ORDER BY edition,id;
SELECT as_of,id,status,expected,booked,paid FROM reconciliation
WHERE edition='M07' ORDER BY as_of,id;
SELECT edition,account,day,'AAA', 'нет котировки'
FROM valued WHERE shares<>0 AND kopecks IS NULL ORDER BY edition,account,day;
