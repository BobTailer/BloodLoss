-- Run these SELECTs in Adminer after exercising the Postman collection.

-- User table (password_hash intentionally omitted).
SELECT id, name, username, created_at, updated_at
FROM users
ORDER BY id;

-- Draft, published, and soft-deleted services, including stored MinIO object keys.
SELECT id, name, short_description, status, image_url, video_url,
       hb_before, hb_after, date_created, date_formation, created_by, updated_at
FROM services
ORDER BY id;

-- Likes and their associated resources.
SELECT l.id AS like_id, l.user_id, u.username,
       l.service_id, s.name AS service_name, l.created_at
FROM likes AS l
JOIN users AS u ON u.id = l.user_id
JOIN services AS s ON s.id = l.service_id
ORDER BY l.id;

-- Check the one-draft-per-user invariant.
SELECT created_by, COUNT(*) AS draft_count
FROM services
WHERE status = 'черновик'
GROUP BY created_by;
