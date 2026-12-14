-- +goose Up
CREATE TABLE users (
 id BIGSERIAL PRIMARY KEY,
 email VARCHAR(254) NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE budgets (
 user_id BIGINT NOT NULL REFERENCES users(id),
 category VARCHAR(100) NOT NULL,
 limit_cents BIGINT NOT NULL CHECK (limit_cents > 0 AND limit_cents <= 10000000000000),
 PRIMARY KEY(user_id,category)
);
CREATE TABLE transactions (
 id BIGSERIAL PRIMARY KEY,
 user_id BIGINT NOT NULL REFERENCES users(id),
 amount_cents BIGINT NOT NULL CHECK(amount_cents > 0 AND amount_cents <= 10000000000000),
 category VARCHAR(100) NOT NULL,
 description VARCHAR(500) NOT NULL DEFAULT '',
 date DATE NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX transactions_user_category ON transactions(user_id,category);
CREATE INDEX transactions_user_date ON transactions(user_id,date);

-- +goose Down
DROP TABLE transactions;
DROP TABLE budgets;
DROP TABLE users;
