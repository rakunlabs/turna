package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"time"

	"github.com/lib/pq"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
	"github.com/xhit/go-str2duration/v2"
)

var errLDAPConfig = errors.New("invalid LDAP settings")

func (cfg LDAPSettings) pruneDelay() (time.Duration, error) {
	if cfg.PruneRoles && !cfg.PruneGroups {
		return 0, fmt.Errorf("prune_roles requires prune_groups: %w", errLDAPConfig)
	}
	if cfg.PruneAfter == "" {
		return 24 * time.Hour, nil
	}
	d, err := str2duration.ParseDuration(cfg.PruneAfter)
	if err != nil || d < time.Microsecond {
		return 0, fmt.Errorf("prune_after must be a positive duration (e.g. 24h): %w", errLDAPConfig)
	}
	return d, nil
}

// Only a successful, non-empty full inventory can establish absence. A second
// inventory after the delay must confirm it for every source that saw the map.
func (s *Store) pruneLDAPGroups(ctx context.Context, cfg LDAPSettings, groups []data.LMapCheckCreate) error {
	if !cfg.PruneGroups || cfg.DisableGroups {
		return nil
	}
	key := cfg.sourceKey()
	if len(groups) == 0 {
		slog.Warn("LDAP cleanup skipped: empty inventory", "source", key)
		return nil
	}
	delay, err := cfg.pruneDelay()
	if err != nil {
		return err
	}
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = g.Name
	}
	var removed map[string]string
	_, err = s.writeTx(ctx, "lmaps", "prune", key, func(tx *sql.Tx) error {
		// Serialize with ensureLDAPMaps, including single-user logins on other instances.
		if _, err := tx.ExecContext(ctx, `LOCK TABLE auth_lmaps IN SHARE ROW EXCLUSIVE MODE;
			LOCK TABLE auth_ldap_configs IN SHARE MODE`); err != nil {
			return err
		}
		var rev, encrypted string
		err := tx.QueryRowContext(ctx, `SELECT revision,config_encrypted FROM auth_ldap_configs WHERE id=$1 AND enabled`, cfg.ID).Scan(&rev, &encrypted)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoStoreChange
		}
		if err != nil {
			return err
		}
		plain, err := s.cipher.DecryptString(encrypted)
		if err != nil {
			return err
		}
		var current LDAPSettings
		if err := json.Unmarshal([]byte(plain), &current); err != nil {
			return err
		}
		current.ID, current.Addr = cfg.ID, cfg.Addr // instance-local address override
		if !reflect.DeepEqual(current, cfg) {
			return errNoStoreChange
		}

		// A changed configuration starts a new grace period. Do not write or
		// invalidate the cache on each tick while waiting for the deadline.
		res, err := tx.ExecContext(ctx, `UPDATE auth_ldap_groups SET
			missing_since=CASE WHEN config_revision=$3 THEN missing_since ELSE now() END,
			confirmed=COALESCE(config_revision=$3,false), config_revision=$3, prune_role=$4
			WHERE source_key=$1 AND NOT(name=ANY($2)) AND
			(config_revision IS DISTINCT FROM $3 OR (NOT confirmed AND missing_since <= now()-$5::bigint*interval '1 microsecond'))`, key, pq.Array(names), rev, cfg.PruneRoles, delay.Microseconds())
		if err != nil {
			return err
		}
		changed, err := res.RowsAffected()
		if err != nil {
			return err
		}
		removed, err = s.deleteMissingLDAPMaps(ctx, tx, key, names)
		if err != nil {
			return err
		}
		if changed == 0 && len(removed) == 0 {
			return errNoStoreChange
		}
		return nil
	})
	if err == nil {
		for name, result := range removed {
			slog.Info("LDAP map pruned", "source", key, "group", name, "role", result)
		}
	}
	return err
}

func (s *Store) deleteMissingLDAPMaps(ctx context.Context, tx *sql.Tx, key string, present []string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT g.name, max(g.map_revision), coalesce(max(g.role_revision),''), bool_and(g.prune_role)
			FROM auth_ldap_groups g LEFT JOIN auth_ldap_configs c ON c.revision=g.config_revision AND c.enabled
			WHERE NOT (g.name=ANY($2))
			GROUP BY g.name HAVING bool_or(g.source_key=$1) AND bool_and(g.confirmed AND c.id IS NOT NULL)`, key, pq.Array(present))
	if err != nil {
		return nil, err
	}
	candidates := make(map[string]ldapPruneCandidate)
	var revisions []string
	for rows.Next() {
		var c ldapPruneCandidate
		if err := rows.Scan(&c.name, &c.mapRev, &c.roleRev, &c.pruneRole); err != nil {
			rows.Close()
			return nil, err
		}
		candidates[c.name] = c
		revisions = append(revisions, c.mapRev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(candidates) == 0 {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `LOCK TABLE auth_oauth_providers,auth_saml_providers,auth_settings IN SHARE MODE`); err != nil {
		return nil, err
	}
	shared, protected, err := s.ldapConfigReferences(ctx, tx)
	if err != nil {
		return nil, err
	}
	if shared {
		slog.Info("LDAP cleanup skipped: federated use_lmap", "source", key, "groups", len(candidates))
		return nil, nil
	}
	// Revisions are unique across all writes, including delete/recreate.
	rows, err = tx.QueryContext(ctx, `DELETE FROM auth_lmaps WHERE revision=ANY($1) RETURNING name,role_ids[1]`, pq.Array(revisions))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	removed := make(map[string]string)
	var roles []string
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return nil, err
		}
		c := candidates[name]
		switch {
		case !c.pruneRole:
			removed[name] = "cleanup disabled"
		case c.roleRev == "":
			removed[name] = "pre-existing"
		case protected[id] || protected[name]:
			removed[name] = "referenced by configuration"
		default:
			removed[name] = "edited or referenced"
			roles = append(roles, c.roleRev)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for name := range candidates {
		if _, ok := removed[name]; !ok {
			slog.Info("LDAP map retained: customized", "group", name)
		}
	}
	if len(roles) > 0 {
		if err := deleteUnusedLDAPRoles(ctx, tx, roles, removed); err != nil {
			return nil, err
		}
	}
	return removed, nil
}

type ldapPruneCandidate struct {
	name, mapRev, roleRev string
	pruneRole             bool
}

// Unlike DeleteRole, never cascade through assignments. Collect all references
// once per batch while concurrent changes are excluded.
func deleteUnusedLDAPRoles(ctx context.Context, tx *sql.Tx, revisions []string, result map[string]string) error {
	if _, err := tx.ExecContext(ctx, `LOCK TABLE auth_roles IN SHARE ROW EXCLUSIVE MODE;
		LOCK TABLE auth_users,auth_api_keys IN SHARE MODE`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `WITH refs(id) AS MATERIALIZED (
		SELECT unnest(role_ids) FROM auth_lmaps
		UNION ALL SELECT jsonb_array_elements_text(nullif(config->'role_ids','null')) FROM auth_roles
		UNION ALL SELECT jsonb_array_elements_text(nullif(role_ids,'null')) FROM auth_api_keys
		UNION ALL SELECT jsonb_array_elements_text(
			coalesce(nullif(doc->'role_ids','null'),'[]') || coalesce(nullif(doc->'sync_role_ids','null'),'[]') ||
			jsonb_path_query_array(doc,'$.tmp_role_ids[*].id')) FROM auth_users
	) DELETE FROM auth_roles r WHERE revision=ANY($1) AND NOT EXISTS (SELECT FROM refs WHERE refs.id=r.id) RETURNING name`, pq.Array(revisions))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		result[name] = "deleted"
	}
	return rows.Err()
}

// Claim values are dynamic: use_lmap can address any group. Explicit role_map
// entries and signup defaults protect just the named roles and IDs.
func (s *Store) ldapConfigReferences(ctx context.Context, tx *sql.Tx) (bool, map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT config_encrypted FROM auth_oauth_providers
		UNION ALL SELECT config_encrypted FROM auth_saml_providers
		UNION ALL SELECT value_encrypted FROM auth_settings WHERE namespace='signup'`)
	if err != nil {
		return false, nil, err
	}
	defer rows.Close()
	roles := make(map[string]bool)
	for rows.Next() {
		var encrypted string
		if err := rows.Scan(&encrypted); err != nil {
			return false, nil, err
		}
		plain, err := s.cipher.DecryptString(encrypted)
		if err != nil {
			return false, nil, err
		}
		var config struct {
			Mapping        ClaimMapping `json:"claim_mapping"`
			DefaultRoleIDs []string     `json:"default_role_ids"`
		}
		if err := json.Unmarshal([]byte(plain), &config); err != nil {
			return false, nil, err
		}
		if config.Mapping.UseLMap {
			return true, nil, nil
		}
		for _, id := range config.DefaultRoleIDs {
			roles[id] = true
		}
		for _, refs := range config.Mapping.RoleMap {
			for _, ref := range refs {
				roles[ref] = true
			}
		}
	}
	return false, roles, rows.Err()
}
