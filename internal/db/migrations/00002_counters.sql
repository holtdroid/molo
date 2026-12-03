-- +goose Up
CREATE TABLE counter_days (
    date TEXT NOT NULL,
    key TEXT NOT NULL,
    value INTEGER NOT NULL,
    PRIMARY KEY (date, key)
);

CREATE TABLE online_days (
    date TEXT PRIMARY KEY
);

CREATE TABLE reminder_milestones (
    variant INTEGER PRIMARY KEY,
    at TIMESTAMP NOT NULL,
    device TEXT
);

-- +goose Down
DROP TABLE reminder_milestones;
DROP TABLE online_days;
DROP TABLE counter_days;
