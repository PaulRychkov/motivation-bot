CREATE TABLE brand_foods (
    key text PRIMARY KEY,
    brand text NOT NULL DEFAULT '',
    product text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    kcal real NOT NULL DEFAULT 0,
    protein real NOT NULL DEFAULT 0,
    fat real NOT NULL DEFAULT 0,
    carbs real NOT NULL DEFAULT 0,
    fiber real NOT NULL DEFAULT 0,
    pack_grams real NOT NULL DEFAULT 0,
    piece_grams real NOT NULL DEFAULT 0,
    pieces integer NOT NULL DEFAULT 0,
    source text NOT NULL DEFAULT '',
    sources text NOT NULL DEFAULT '[]',
    missing boolean NOT NULL DEFAULT 0,
    found_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX brand_foods_found_idx ON brand_foods (found_at DESC);
