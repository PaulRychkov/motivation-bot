CREATE TABLE brand_foods (
    key text PRIMARY KEY,
    brand text NOT NULL DEFAULT '',
    product text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    kcal double precision NOT NULL DEFAULT 0,
    protein double precision NOT NULL DEFAULT 0,
    fat double precision NOT NULL DEFAULT 0,
    carbs double precision NOT NULL DEFAULT 0,
    fiber double precision NOT NULL DEFAULT 0,
    pack_grams double precision NOT NULL DEFAULT 0,
    piece_grams double precision NOT NULL DEFAULT 0,
    pieces integer NOT NULL DEFAULT 0,
    source text NOT NULL DEFAULT '',
    sources jsonb NOT NULL DEFAULT '[]',
    missing boolean NOT NULL DEFAULT false,
    found_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX brand_foods_found_idx ON brand_foods (found_at DESC);
