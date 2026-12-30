CREATE TABLE users (
    id text COLLATE "C" PRIMARY KEY,
    name bytea NOT NULL CHECK (octet_length(name) > 0),
    age bigint NOT NULL CHECK (age >= 0)
);
