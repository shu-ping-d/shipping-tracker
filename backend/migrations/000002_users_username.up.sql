ALTER TABLE users
    ADD COLUMN username citext NOT NULL UNIQUE
    CHECK (char_length(username::text) BETWEEN 3 AND 30
       AND username::text ~ '^[a-zA-Z0-9_.-]+$');