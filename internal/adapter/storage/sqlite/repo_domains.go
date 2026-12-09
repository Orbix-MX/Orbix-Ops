package sqlite

import (
	"context"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite/sqlcgen"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func (s *Store) CreateApplicationDomain(ctx context.Context, d core.DomainBinding) (core.DomainBinding, error) {
	mode := string(d.ExposeMode)
	if mode == "" {
		mode = string(core.ExposeCloudflareTunnel)
	}
	row, err := s.q.CreateApplicationDomain(ctx, sqlcgen.CreateApplicationDomainParams{
		ID:                 d.ID,
		AppID:              d.AppID,
		Hostname:           d.Hostname,
		CloudflareZoneID:   d.CloudflareZoneID,
		CloudflareRecordID: d.CloudflareRecordID,
		TunnelRouteStatus:  string(d.TunnelRouteStatus),
		TlsVerified:        boolToInt(d.TLSVerified),
		LastError:          d.LastError,
		ExposeMode:         mode,
		DnsProvider:        d.DNSProvider,
		PublicIp:           d.PublicIP,
		CreatedAt:          formatTime(d.CreatedAt),
		UpdatedAt:          formatTime(d.UpdatedAt),
	})
	if err != nil {
		return core.DomainBinding{}, mapSQLiteError(err)
	}
	return toCoreDomainBinding(row)
}

func (s *Store) GetApplicationDomainByHostname(ctx context.Context, hostname string) (core.DomainBinding, error) {
	row, err := s.q.GetApplicationDomainByHostname(ctx, hostname)
	if err != nil {
		return core.DomainBinding{}, mapSQLiteError(err)
	}
	return toCoreDomainBinding(row)
}

func (s *Store) ListAllApplicationDomains(ctx context.Context) ([]core.DomainBinding, error) {
	rows, err := s.q.ListAllApplicationDomains(ctx)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	return mapDomainRows(rows)
}

func (s *Store) ListApplicationDomainsByApp(ctx context.Context, appID string) ([]core.DomainBinding, error) {
	rows, err := s.q.ListApplicationDomainsByApp(ctx, appID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	return mapDomainRows(rows)
}

func (s *Store) UpdateApplicationDomain(ctx context.Context, d core.DomainBinding) (core.DomainBinding, error) {
	mode := string(d.ExposeMode)
	if mode == "" {
		mode = string(core.ExposeCloudflareTunnel)
	}
	row, err := s.q.UpdateApplicationDomain(ctx, sqlcgen.UpdateApplicationDomainParams{
		CloudflareZoneID:   d.CloudflareZoneID,
		CloudflareRecordID: d.CloudflareRecordID,
		TunnelRouteStatus:  string(d.TunnelRouteStatus),
		TlsVerified:        boolToInt(d.TLSVerified),
		LastError:          d.LastError,
		ExposeMode:         mode,
		DnsProvider:        d.DNSProvider,
		PublicIp:           d.PublicIP,
		UpdatedAt:          formatTime(d.UpdatedAt),
		ID:                 d.ID,
	})
	if err != nil {
		return core.DomainBinding{}, mapSQLiteError(err)
	}
	return toCoreDomainBinding(row)
}

func (s *Store) DeleteApplicationDomainByHostname(ctx context.Context, hostname string) error {
	affected, err := s.q.DeleteApplicationDomainByHostname(ctx, hostname)
	if err != nil {
		return mapSQLiteError(err)
	}
	if affected == 0 {
		return core.ErrNotFound
	}
	return nil
}

func (s *Store) UpsertSystemSetting(ctx context.Context, key, value string, now string) error {
	return s.q.UpsertSystemSetting(ctx, sqlcgen.UpsertSystemSettingParams{
		Key:       key,
		Value:     value,
		UpdatedAt: now,
	})
}

func (s *Store) GetSystemSetting(ctx context.Context, key string) (string, error) {
	row, err := s.q.GetSystemSetting(ctx, key)
	if err != nil {
		return "", mapSQLiteError(err)
	}
	return row.Value, nil
}

func mapDomainRows(rows []sqlcgen.ApplicationDomain) ([]core.DomainBinding, error) {
	out := make([]core.DomainBinding, 0, len(rows))
	for _, r := range rows {
		d, err := toCoreDomainBinding(r)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func toCoreDomainBinding(r sqlcgen.ApplicationDomain) (core.DomainBinding, error) {
	createdAt, err := parseTime(r.CreatedAt)
	if err != nil {
		return core.DomainBinding{}, err
	}
	updatedAt, err := parseTime(r.UpdatedAt)
	if err != nil {
		return core.DomainBinding{}, err
	}
	return core.DomainBinding{
		ID:                 r.ID,
		AppID:              r.AppID,
		Hostname:           r.Hostname,
		ExposeMode:         core.ExposeMode(r.ExposeMode),
		DNSProvider:        r.DnsProvider,
		PublicIP:           r.PublicIp,
		CloudflareZoneID:   r.CloudflareZoneID,
		CloudflareRecordID: r.CloudflareRecordID,
		TunnelRouteStatus:  core.TunnelRouteStatus(r.TunnelRouteStatus),
		TLSVerified:        r.TlsVerified == 1,
		LastError:          r.LastError,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
	}, nil
}
