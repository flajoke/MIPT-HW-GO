-- +goose Up
CREATE TABLE user_cache_versions (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    version BIGINT NOT NULL CHECK (version >= 0)
);

-- +goose Down
DROP TABLE user_cache_versions;
