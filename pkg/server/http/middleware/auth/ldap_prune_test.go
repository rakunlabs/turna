package auth

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
)

func TestLDAPPruneSettings(t *testing.T) {
	if delay, err := (LDAPSettings{}).pruneDelay(); err != nil || delay != 24*time.Hour {
		t.Fatalf("default delay %v: %v", delay, err)
	}
	for _, cfg := range []LDAPSettings{{PruneRoles: true}, {PruneAfter: "0s"}, {PruneAfter: "-1h"}, {PruneAfter: "bad"}} {
		if _, err := cfg.pruneDelay(); err == nil {
			t.Errorf("accepted %+v", cfg)
		}
	}
}

func newLDAPTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("AUTH_TEST_DSN")
	if dsn == "" {
		t.Skip("AUTH_TEST_DSN is not set")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("pgx", dsn)
	must(err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	schema := fmt.Sprintf("ldap_test_%d", time.Now().UnixNano())
	_, err = db.Exec(`CREATE SCHEMA ` + schema + `; SET search_path TO ` + schema)
	must(err)
	t.Cleanup(func() {
		if _, err := db.Exec(`DROP SCHEMA ` + schema + ` CASCADE`); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	must(migrate(ctx, db, Migration{}))
	cipher, err := NewCipher("integration-test-key")
	must(err)
	return NewStore(db, cipher)
}

func TestLDAPPruneIntegration(t *testing.T) {
	s := newLDAPTestStore(t)
	db, ctx := s.db, t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := LDAPSettings{ID: "a", Key: "one", Addr: "ldap://a", PruneGroups: true, PruneRoles: true}
	b := LDAPSettings{ID: "b", Key: "two", Addr: "ldap://b", PruneGroups: true}
	for _, cfg := range []LDAPSettings{a, b} {
		raw, err := json.Marshal(cfg)
		must(err)
		_, err = s.PutLDAPConfig(ctx, cfg.ID, raw, true, "test")
		must(err)
	}
	seen := func(source string, names ...string) {
		t.Helper()
		var groups []data.LMapCheckCreate
		for _, name := range names {
			groups = append(groups, data.LMapCheckCreate{Name: name})
		}
		must(s.ensureLDAPMaps(ctx, source, groups))
	}
	check := func(name string, wantMap, wantRole bool) {
		t.Helper()
		var m, r bool
		must(db.QueryRow(`SELECT EXISTS(SELECT FROM auth_lmaps WHERE name=$1), EXISTS(SELECT FROM auth_roles WHERE name=$1)`, name).Scan(&m, &r))
		if m != wantMap || r != wantRole {
			t.Fatalf("%s: map=%t role=%t, want %t %t", name, m, r, wantMap, wantRole)
		}
	}
	age := func() {
		_, err := db.Exec(`UPDATE auth_ldap_groups SET missing_since=now()-interval '25 hours' WHERE missing_since IS NOT NULL`)
		must(err)
	}
	_, err := s.CreateRole(ctx, data.Role{Name: "manual"})
	must(err)
	must(s.EnsureLMaps(ctx, []data.LMapCheckCreate{{Name: "legacy"}}))
	seen(a.Key, "remove", "manual", "legacy", "edited", "custom", "shared", "returning", "assigned", "other-map", "claim", "keep", "signup", "nested", "temporary", "synced", "api-key")
	seen(b.Key, "shared")
	_, err = db.Exec(`UPDATE auth_roles SET config=config WHERE name='edited'; UPDATE auth_lmaps SET doc=doc WHERE name='custom'`)
	must(err)
	roleID := func(name string) string {
		t.Helper()
		var id string
		must(db.QueryRow(`SELECT id FROM auth_roles WHERE name=$1`, name).Scan(&id))
		return id
	}
	uid, err := s.CreateUser(ctx, data.User{Alias: []string{"user"}, RoleIDs: []string{roleID("assigned")},
		SyncRoleIDs: []string{roleID("synced")}})
	must(err)
	duration := "1h"
	must(s.PatchUserAccess(ctx, uid, data.UserAccess{RoleIDs: []string{roleID("temporary")}, ExpiresIn: &duration}))
	_, err = db.Exec(`INSERT INTO auth_api_keys(id,user_id,key_hash,role_ids) VALUES ('key',$1,'test',jsonb_build_array($2::text))`, uid, roleID("api-key"))
	must(err)
	_, err = s.CreateRole(ctx, data.Role{Name: "parent", RoleIDs: []string{roleID("nested")}})
	must(err)
	defaults, err := json.Marshal(SignupSettings{DefaultRoleIDs: []string{roleID("signup")}})
	must(err)
	_, err = s.PutSetting(ctx, "signup", defaults, "test")
	must(err)
	must(s.CreateLMap(ctx, data.LMap{Name: "another", RoleIDs: []string{roleID("other-map")}}))
	_, err = s.PutOAuthProvider(ctx, "provider", json.RawMessage(`{"claim_mapping":{"role_map":{"group":["claim"]}}}`), true, "test")
	must(err)
	inventory := []data.LMapCheckCreate{{Name: "keep"}}
	must(s.pruneLDAPGroups(ctx, a, inventory))
	must(s.pruneLDAPGroups(ctx, a, inventory))
	check("remove", true, true)
	age()
	seen(a.Key, "returning")
	must(s.pruneLDAPGroups(ctx, a, nil))
	check("remove", true, true)
	_, err = s.PutSAMLProvider(ctx, "saml", json.RawMessage(`{"claim_mapping":{"use_lmap":true}}`), true, "test")
	must(err)
	must(s.pruneLDAPGroups(ctx, a, inventory))
	check("remove", true, true)
	_, err = s.DeleteSAMLProvider(ctx, "saml")
	must(err)
	must(s.pruneLDAPGroups(ctx, a, inventory))
	check("remove", false, false)
	for _, name := range []string{"manual", "edited", "assigned", "other-map", "claim", "signup", "nested", "temporary", "synced", "api-key"} {
		check(name, false, true)
	}
	for _, name := range []string{"keep", "legacy", "custom", "shared", "returning"} {
		check(name, true, true)
	}
	must(s.pruneLDAPGroups(ctx, b, inventory))
	age()
	must(s.pruneLDAPGroups(ctx, b, inventory))
	check("shared", false, true)

	// The admin view must distinguish a retained customized map from a
	// group that reappeared and then started a fresh grace period.
	w := httptest.NewRecorder()
	(&Auth{store: s}).ldapMissingGroupsAPI(w, httptest.NewRequest("GET", "/v1/ldap/missing-groups", nil))
	var response data.Response[[]LDAPMissingGroup]
	must(json.Unmarshal(w.Body.Bytes(), &response))
	if w.Code != 200 || len(response.Payload) != 2 {
		t.Fatalf("missing groups: %d %s", w.Code, w.Body.String())
	}
	custom, returning := response.Payload[0], response.Payload[1]
	if custom.Name != "custom" || !custom.Customized || !custom.Confirmed || returning.Name != "returning" || returning.Confirmed || returning.Source != a.Key {
		t.Fatalf("unexpected tracking state: %+v", response.Payload)
	}

	// Saving a new policy invalidates previous observations, including when
	// the worker that read the old config finishes after the update.
	updated := a
	updated.PruneAfter = "2h"
	raw, err := json.Marshal(updated)
	must(err)
	_, err = s.PutLDAPConfig(ctx, a.ID, raw, true, "test")
	must(err)
	must(s.pruneLDAPGroups(ctx, a, inventory))
	must(s.pruneLDAPGroups(ctx, updated, inventory))
	check("returning", true, true)
}
