-- Parameterized, idempotent database seeder across ALL public tables.
-- Parameter $1: target total number of users (minimum 4; e.g., 100, 1000, 10000).
-- Run with MIGRATION_DATABASE_URL (never with api_app).

-- 1. Core demo users (4 fixed accounts)
INSERT INTO public.users (id, username, email, display_name, birthdate, role)
VALUES
  ('11111111-1111-4111-8111-111111111101', 'admin', 'admin@example.com', 'System Admin', '1990-01-01', 'admin'),
  ('11111111-1111-4111-8111-111111111102', 'alice', 'alice@example.com', 'Alice Smith',  '1995-05-15', 'user'),
  ('11111111-1111-4111-8111-111111111103', 'bob',   'bob@example.com',   'Bob Jones',    '1998-08-20', 'user'),
  ('11111111-1111-4111-8111-111111111104', 'eman',  'eman@example.com',  'Eman Aggan',   '2004-02-04', 'user')
ON CONFLICT (id) DO NOTHING;

-- 2. Dynamic generated users from 5 up to $1 (supports user_00005 .. user_10000+)
INSERT INTO public.users (id, username, email, display_name, birthdate, role)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-user-' || g),
  'user_' || lpad(g::text, 5, '0'),
  'user_' || lpad(g::text, 5, '0') || '@example.com',
  'Demo User ' || lpad(g::text, 5, '0'),
  (date '1991-01-01' + ((g * 37) % 4000)),
  'user'
FROM generate_series(5, GREATEST($1::int, 4)) AS g
ON CONFLICT (id) DO NOTHING;

-- 3. Assets: Avatar assets (1 ready avatar for each of the first $1 users)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn
  FROM public.users
  LIMIT $1::int
)
INSERT INTO public.assets (
  id, owner_id, kind, storage_bucket, storage_key, original_filename,
  mime_type, size_bytes, width_px, height_px, sha256, status, completed_at
)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-avatar-asset-' || u.id::text),
  u.id,
  'avatar',
  'media',
  'u/' || u.id::text || '/' || extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-avatar-file-' || u.id::text)::text || '.webp',
  'avatar_' || u.rn || '.webp',
  'image/webp',
  102400 + ((u.rn * 137) % 400000),
  512,
  512,
  encode(extensions.digest('avatar-sha-' || u.id::text, 'sha256'), 'hex'),
  'ready',
  now()
FROM target_users u
ON CONFLICT (id) DO NOTHING;

-- Attach ready avatars to users (satisfies trg_users_avatar_guard)
WITH target_users AS (
  SELECT id
  FROM public.users
  LIMIT $1::int
)
UPDATE public.users usr
SET avatar_asset_id = extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-avatar-asset-' || u.id::text)
FROM target_users u
WHERE usr.id = u.id
  AND usr.avatar_asset_id IS NULL;

-- 4. Assets: Post image assets (1 ready post_image per user for the first $1 users)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn
  FROM public.users
  LIMIT $1::int
)
INSERT INTO public.assets (
  id, owner_id, kind, storage_bucket, storage_key, original_filename,
  mime_type, size_bytes, width_px, height_px, sha256, status, completed_at
)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-asset-' || u.id::text),
  u.id,
  'post_image',
  'media',
  'u/' || u.id::text || '/' || extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-file-' || u.id::text)::text || '.jpg',
  'photo_' || u.rn || '.jpg',
  'image/jpeg',
  245760 + ((u.rn * 251) % 900000),
  1280,
  720,
  encode(extensions.digest('post-img-sha-' || u.id::text, 'sha256'), 'hex'),
  'ready',
  now()
FROM target_users u
ON CONFLICT (id) DO NOTHING;

-- 5. Follows (2 follows per user; trg_follows_counter updates counts)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn, count(*) OVER () AS total
  FROM public.users
  LIMIT $1::int
)
INSERT INTO public.follows (follower_id, followee_id)
SELECT u1.id, u2.id
FROM target_users u1
JOIN target_users u2
  ON u2.rn IN (((u1.rn) % u1.total) + 1, ((u1.rn + 2) % u1.total) + 1)
WHERE u1.id <> u2.id
ON CONFLICT (follower_id, followee_id) DO NOTHING;

-- 6. Posts (2 posts per user; GIN search_vector maintained automatically)
WITH target_users AS (
  SELECT id, username, row_number() OVER (ORDER BY id) AS rn, count(*) OVER () AS total
  FROM public.users
  LIMIT $1::int
),
topics AS (
  SELECT ARRAY[
    'Building scalable REST APIs in Go with PostgreSQL 16 and GIN inverted indexes.',
    'Docker Compose, structured slog JSON logging, and Prometheus metrics for observability.',
    'Passwordless OTP authentication with HMAC-SHA256 hashes and refresh token rotation.',
    'Keyset pagination feeds beat OFFSET pagination on large social media timelines.',
    'Database triggers keep like_count, comment_count, share_count, and follower_count consistent.',
    'Performance testing and EXPLAIN ANALYZE plans verify index-only and GIN bitmap scans.'
  ] AS arr
),
post_nums AS (
  SELECT g, (SELECT total FROM target_users LIMIT 1) AS total
  FROM generate_series(1, GREATEST($1::int, 4) * 2) AS g
)
INSERT INTO public.posts (id, author_id, body, created_at)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-' || p.g),
  u.id,
  'Post #' || p.g || ' by @' || u.username || ': ' || t.arr[((p.g - 1) % array_length(t.arr, 1)) + 1],
  now() - (((p.total * 2) - p.g) * interval '10 seconds')
FROM post_nums p
JOIN target_users u ON u.rn = ((p.g - 1) % p.total) + 1
CROSS JOIN topics t
ON CONFLICT (id) DO NOTHING;

-- 7. Post Assets (attach each user's own ready post_image to their first seeded post; guaranteed same owner/author)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn
  FROM public.users
  LIMIT $1::int
)
INSERT INTO public.post_assets (post_id, asset_id, position)
SELECT
  p.id,
  a.id,
  0
FROM target_users u
JOIN public.posts p
  ON p.id = extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-' || u.rn)
 AND p.author_id = u.id
JOIN public.assets a
  ON a.id = extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-asset-' || u.id::text)
 AND a.owner_id = u.id
ON CONFLICT DO NOTHING;

-- 8. Comments (2 comments per user; trg_comments_counter_row updates comment_count)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn, count(*) OVER () AS total
  FROM public.users
  LIMIT $1::int
),
comment_nums AS (
  SELECT g, (SELECT total FROM target_users LIMIT 1) AS total
  FROM generate_series(1, GREATEST($1::int, 4) * 2) AS g
)
INSERT INTO public.comments (id, post_id, author_id, body, created_at)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-comment-' || c.g),
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-' || (((c.g - 1) % (c.total * 2)) + 1)),
  u.id,
  'Comment #' || c.g || ': Verified full-text search index and feed performance at scale.',
  now() - (((c.total * 2) - c.g) * interval '5 seconds')
FROM comment_nums c
JOIN target_users u ON u.rn = ((c.g + 3) % c.total) + 1
ON CONFLICT (id) DO NOTHING;

-- 9. Likes (3 likes per user; trg_likes_counter updates like_count)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn, count(*) OVER () AS total
  FROM public.users
  LIMIT $1::int
),
like_nums AS (
  SELECT g, (SELECT total FROM target_users LIMIT 1) AS total
  FROM generate_series(1, GREATEST($1::int, 4) * 3) AS g
)
INSERT INTO public.likes (user_id, post_id)
SELECT
  u.id,
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-' || (((l.g - 1) % (l.total * 2)) + 1))
FROM like_nums l
JOIN target_users u ON u.rn = ((l.g * 3) % l.total) + 1
ON CONFLICT (user_id, post_id) DO NOTHING;

-- 10. Shares (1 share per user; trg_shares_counter updates share_count)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn, count(*) OVER () AS total
  FROM public.users
  LIMIT $1::int
)
INSERT INTO public.shares (id, user_id, post_id, quote)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-share-' || u.id::text),
  u.id,
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-post-' || u.rn),
  'Sharing post #' || u.rn || ' — benchmarking Spill at scale.'
FROM target_users u
ON CONFLICT (user_id, post_id) DO NOTHING;

-- 11. Login Codes (1 sample consumed OTP record per user)
WITH target_users AS (
  SELECT email, row_number() OVER (ORDER BY id) AS rn
  FROM public.users
  LIMIT $1::int
)
INSERT INTO public.login_codes (id, email, code_hash, attempts, expires_at, consumed_at, created_at)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-otp-' || u.rn),
  u.email,
  encode(extensions.digest('seed-otp-' || u.rn, 'sha256'), 'hex'),
  1,
  now() + interval '10 minutes',
  now(),
  now() - interval '1 minute'
FROM target_users u
ON CONFLICT (id) DO NOTHING;

-- 12. Refresh Tokens (1 sample token record per user)
WITH target_users AS (
  SELECT id, row_number() OVER (ORDER BY id) AS rn
  FROM public.users
  LIMIT $1::int
)
INSERT INTO public.refresh_tokens (id, user_id, token_hash, user_agent, expires_at, last_used_at)
SELECT
  extensions.uuid_generate_v5('6ba7b810-9dad-11d1-80b4-00c04fd430c8'::uuid, 'spill-refresh-' || u.id::text),
  u.id,
  encode(extensions.digest('seed-refresh-' || u.id::text, 'sha256'), 'hex'),
  'SpillSeedCLI/1.0',
  now() + interval '30 days',
  now()
FROM target_users u
ON CONFLICT (id) DO NOTHING;