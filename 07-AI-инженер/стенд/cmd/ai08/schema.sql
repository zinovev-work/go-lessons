CREATE EXTENSION IF NOT EXISTS vector;
CREATE TABLE fragments (
    id integer PRIMARY KEY,
    body text NOT NULL,
    embedding vector(40) NOT NULL
);
