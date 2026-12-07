CREATE TABLE import_line (
    batch_id text NOT NULL,
    line_no integer NOT NULL CHECK (line_no > 0),
    revision integer NOT NULL CHECK (revision > 0),
    amount bigint NOT NULL CHECK (amount > 0),
    posted_revision integer CHECK (posted_revision = revision),
    acknowledged boolean NOT NULL DEFAULT false,
    CHECK (NOT acknowledged OR posted_revision IS NOT NULL),
    PRIMARY KEY (batch_id, line_no)
);

CREATE TABLE review_decision (
    batch_id text NOT NULL,
    line_no integer NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    reviewer text NOT NULL,
    PRIMARY KEY (batch_id, line_no, revision),
    FOREIGN KEY (batch_id, line_no) REFERENCES import_line (batch_id, line_no)
);

CREATE TABLE ledger (
    batch_id text NOT NULL,
    line_no integer NOT NULL,
    revision integer NOT NULL,
    amount bigint NOT NULL CHECK (amount > 0),
    PRIMARY KEY (batch_id, line_no),
    FOREIGN KEY (batch_id, line_no, revision)
        REFERENCES review_decision (batch_id, line_no, revision)
);
