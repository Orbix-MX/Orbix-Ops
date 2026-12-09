-- name: CreateApplicationDomain :one
INSERT INTO application_domains (
    id, app_id, hostname, cloudflare_zone_id, cloudflare_record_id,
    tunnel_route_status, tls_verified, last_error,
    expose_mode, dns_provider, public_ip,
    created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?,
    ?, ?, ?,
    ?, ?
)
RETURNING *;

-- name: GetApplicationDomainByHostname :one
SELECT * FROM application_domains WHERE hostname = ? LIMIT 1;

-- name: ListAllApplicationDomains :many
SELECT * FROM application_domains ORDER BY hostname ASC;

-- name: ListApplicationDomainsByApp :many
SELECT * FROM application_domains WHERE app_id = ? ORDER BY hostname ASC;

-- name: UpdateApplicationDomain :one
UPDATE application_domains
SET cloudflare_zone_id = ?,
    cloudflare_record_id = ?,
    tunnel_route_status = ?,
    tls_verified = ?,
    last_error = ?,
    expose_mode = ?,
    dns_provider = ?,
    public_ip = ?,
    updated_at = ?
WHERE id = ?
RETURNING *;

-- name: DeleteApplicationDomainByHostname :execrows
DELETE FROM application_domains WHERE hostname = ?;
