-- Начальная миграция: создание таблицы кошельков.
-- id: уникальный идентификатор кошелька в формате UUID (первичный ключ).
-- balance: текущий баланс в минимальных неделимых единицах (целое число BIGINT, не может быть меньше 0).
-- created_at: время создания записи кошелька с часовым поясом.
-- updated_at: время последнего изменения баланса кошелька.
CREATE TABLE IF NOT EXISTS wallets (
    id UUID PRIMARY KEY,
    balance BIGINT NOT NULL DEFAULT 0 CHECK (balance >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
