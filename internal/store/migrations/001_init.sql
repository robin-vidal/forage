CREATE TABLE articles (
    id           TEXT PRIMARY KEY,
    url          TEXT,
    title        TEXT,
    category     TEXT,
    source       TEXT,
    published_at INTEGER,
    content      TEXT,
    word_count   INTEGER,
    collected_at INTEGER
);

CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT
);
