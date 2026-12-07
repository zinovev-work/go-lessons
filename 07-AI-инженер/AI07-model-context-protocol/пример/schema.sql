CREATE ROLE course_reader LOGIN PASSWORD 'local-reader';
CREATE TABLE records (
    project text NOT NULL,
    kind text NOT NULL,
    owner_id text NOT NULL,
    id text NOT NULL,
    value text NOT NULL,
    PRIMARY KEY (project, kind, owner_id, id)
);
INSERT INTO records VALUES
    ('marketplace', 'stock', 'reader', 'M17', 'available=4'),
    ('marketplace', 'order', 'reader', 'O7', 'status=paid'),
    ('marketplace', 'order', 'another', 'O9', 'status=private'),
    ('investor', 'position', 'reader', 'P1', 'shares=12'),
    ('investor', 'price', 'reader', 'ALFA', 'price_kopecks=24400');
GRANT USAGE ON SCHEMA public TO course_reader;
GRANT SELECT ON TABLE records TO course_reader;
