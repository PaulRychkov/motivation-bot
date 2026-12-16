ALTER TABLE agent_steps
    DROP COLUMN IF EXISTS truncated,
    DROP COLUMN IF EXISTS raw_error,
    DROP COLUMN IF EXISTS response,
    DROP COLUMN IF EXISTS request,
    DROP COLUMN IF EXISTS side_effect,
    DROP COLUMN IF EXISTS attempts,
    DROP COLUMN IF EXISTS reasoning_tokens,
    DROP COLUMN IF EXISTS model,
    DROP COLUMN IF EXISTS summary,
    DROP COLUMN IF EXISTS title;

DROP INDEX IF EXISTS agent_runs_change_idx;
DROP INDEX IF EXISTS agent_runs_kind_idx;

ALTER TABLE agent_runs
    DROP COLUMN IF EXISTS data,
    DROP COLUMN IF EXISTS last_at,
    DROP COLUMN IF EXISTS repeats,
    DROP COLUMN IF EXISTS reasoning_tokens;
