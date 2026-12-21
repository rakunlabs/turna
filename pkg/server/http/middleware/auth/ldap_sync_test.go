package auth

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/ldap"
)

func TestLDAPProfileIntegration(t *testing.T) {
	s := newLDAPTestStore(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PutLDAPConfig(ctx, "dir", json.RawMessage(`{"profile_sync_duration":"-2h"}`), true, "admin"); err == nil {
		t.Fatal("accepted negative refresh interval")
	}
	_, err := s.PutLDAPConfig(ctx, "dir", json.RawMessage(`{"addr":"ldap://test"}`), true, "admin")
	must(err)
	m := &Auth{store: s, cache: NewCache(s), instanceID: "test"}
	must(m.cache.Reload(ctx))
	source := m.ldapSources()[0]
	entry := ldap.LdapUser{DN: "uid=alice,ou=staff", UID: "alice", Name: "Original", Source: source.key}
	id, err := s.CreateUser(ctx, data.User{Alias: []string{"alice", "manual"}, Details: ldapDetails(nil, entry)})
	must(err)
	calls := 0
	sync := func(force bool) *data.User {
		t.Helper()
		must(m.syncLDAPMembers(ctx, source, true, force, "", ldapInventory{
			members: map[string][]string{entry.UID: {"team"}}, groups: []data.LMapCheckCreate{{Name: "team"}}, complete: true,
			lookup: func(member string) ([]ldap.LdapUser, error) { calls++; return []ldap.LdapUser{entry}, nil },
		}))
		u := m.cache.Snapshot().Users[id]
		if u == nil || len(u.SyncRoleIDs) != 1 || !slices.Contains(u.Alias, "manual") {
			t.Fatalf("lost user, membership or manual alias: %+v", u)
		}
		return u
	}
	entry.Email = "alice@example.org"
	entry.Name = "New"
	u := sync(false)
	if u.Details["email"] != entry.Email || !slices.Contains(u.Alias, entry.Email) || u.Details["name"] != "Original" {
		t.Fatalf("identity fill: %+v", u)
	}
	sync(false)
	if calls != 1 {
		t.Fatalf("complete profile queried again: %d calls", calls)
	}
	source.cfg.ProfileSyncDuration = "24h"
	if sync(false).Details["name"] != "New" {
		t.Fatal("initial refresh did not update name")
	}
	entry.Name = "Later"
	if sync(false).Details["name"] != "New" || calls != 2 {
		t.Fatal("refreshed before interval elapsed")
	}
	_, err = s.db.Exec(`UPDATE auth_sync_locks SET acquired_at=now()-interval '25 hours'`)
	must(err)
	if sync(false).Details["name"] != "Later" {
		t.Fatal("scheduled refresh did not run")
	}
	entry.Name = "Forced"
	if sync(true).Details["name"] != "Forced" {
		t.Fatal("force ignored")
	}
	entry.UID = "renamed"
	entry.DN = "uid=renamed,ou=staff"
	u = sync(false)
	if u.Details["uid"] != entry.UID || slices.Contains(u.Alias, "alice") || m.cache.Snapshot().UserByAlias(entry.UID) != u {
		t.Fatalf("UID change did not preserve the account: %+v", u)
	}

	// An email-only account can gain its first UID without a name refresh.
	entry = ldap.LdapUser{DN: "mail=bob@example.org,ou=staff", Email: "bob@example.org", Name: "Bob", Source: source.key}
	id, err = s.CreateUser(ctx, data.User{Alias: []string{entry.Email, "manual-bob"}, Details: ldapDetails(nil, entry)})
	must(err)
	entry.UID, entry.Name = "bob", "Updated"
	entry.DN = "uid=bob,ou=staff"
	must(m.syncLDAPMembers(ctx, source, true, false, "", ldapInventory{
		members: map[string][]string{"bob": {"team"}}, groups: []data.LMapCheckCreate{{Name: "team"}}, complete: true,
		lookup: func(string) ([]ldap.LdapUser, error) { return []ldap.LdapUser{entry}, nil },
	}))
	u = m.cache.Snapshot().UserByAlias("bob")
	if u == nil || u.ID != id || u.Details["uid"] != "bob" || u.Details[ldapDNKey] != entry.DN || u.Details["name"] != "Bob" || !slices.Contains(u.Alias, "manual-bob") {
		t.Fatalf("UID backfill did not preserve email-only account: %+v", u)
	}
}

func TestLDAPBackfill(t *testing.T) {
	u := &data.User{ID: "one", Alias: []string{"alice@example.org"}, Details: map[string]any{"email": "alice@example.org"}}
	sn := ldapTestSnapshot(u, &data.User{ID: "two", Alias: []string{"taken"}})
	aliases, patch := ldapBackfill(sn, u, ldap.LdapUser{DN: "uid=alice,ou=staff", UID: "alice", Email: "changed@example.org"})
	if !slices.Equal(aliases, []string{"alice@example.org", "alice"}) || patch["uid"] != "alice" || patch[ldapDNKey] == nil || patch["email"] != nil {
		t.Fatalf("unexpected backfill: %v %v", aliases, patch)
	}
	aliases, patch = ldapBackfill(sn, u, ldap.LdapUser{UID: "taken"})
	if len(patch) != 0 || !slices.Equal(aliases, u.Alias) {
		t.Fatal("copied another user's UID")
	}
}

func ldapTestSnapshot(users ...*data.User) *Snapshot {
	sn := &Snapshot{Users: map[string]*data.User{}, Alias: map[string]string{}}
	for _, u := range users {
		sn.Users[u.ID] = u
		sn.UserIDs = append(sn.UserIDs, u.ID)
		for _, a := range u.Alias {
			sn.Alias[a] = u.ID
		}
	}

	return sn
}

func TestLDAPUserIndexFind(t *testing.T) {
	t.Parallel()

	// synced before the mail attribute existed: only the uid is an alias
	byUID := &data.User{ID: "u1", Alias: []string{"jdoe"}, Details: map[string]any{"uid": "jdoe"}}
	byDN := &data.User{ID: "u2", Alias: []string{"old-uid"}, Details: map[string]any{ldapDNKey: "uid=renamed,ou=people,dc=example"}}
	service := &data.User{ID: "s1", Alias: []string{"svc"}, ServiceAccount: true}

	index := newLDAPUserIndex(ldapTestSnapshot(byUID, byDN, service))

	tests := []struct {
		name   string
		member string
		entry  *ldap.LdapUser
		want   string
	}{
		{
			name:   "email lookup resolves user stored under uid",
			member: "jdoe@example.com",
			entry:  &ldap.LdapUser{DN: "uid=jdoe,ou=people,dc=example", UID: "jdoe", Email: "jdoe@example.com"},
			want:   "u1",
		},
		{
			name:   "member key without entry",
			member: "jdoe",
			want:   "u1",
		},
		{
			name:   "dn match survives a uid rename",
			member: "renamed",
			entry:  &ldap.LdapUser{DN: "UID=renamed,ou=people,dc=example", UID: "renamed"},
			want:   "u2",
		},
		{
			name:   "service accounts are never matched",
			member: "svc",
			entry:  &ldap.LdapUser{UID: "svc"},
		},
		{
			name:   "unknown user",
			member: "nobody@example.com",
			entry:  &ldap.LdapUser{UID: "nobody", Email: "nobody@example.com"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := index.find(tt.member, tt.entry)
			gotID := ""
			if got != nil {
				gotID = got.ID
			}

			if gotID != tt.want {
				t.Fatalf("find() = %q, want %q", gotID, tt.want)
			}
		})
	}
}

func TestLDAPMergeAliases(t *testing.T) {
	t.Parallel()

	other := &data.User{ID: "other", Alias: []string{"taken@example.com"}}

	tests := []struct {
		name          string
		user          *data.User
		entry         ldap.LdapUser
		want          []string
		wantConflicts []string
	}{
		{
			name:  "mail added later is appended",
			user:  &data.User{ID: "u", Alias: []string{"jdoe"}, Details: map[string]any{"uid": "jdoe", "email": ""}},
			entry: ldap.LdapUser{UID: "jdoe", Email: "jdoe@example.com"},
			want:  []string{"jdoe", "jdoe@example.com"},
		},
		{
			name:  "manual aliases are kept",
			user:  &data.User{ID: "u", Alias: []string{"jdoe", "john"}, Details: map[string]any{"uid": "jdoe"}},
			entry: ldap.LdapUser{UID: "jdoe", Email: "jdoe@example.com"},
			want:  []string{"jdoe", "john", "jdoe@example.com"},
		},
		{
			name:  "changed mail replaces the previously synced one",
			user:  &data.User{ID: "u", Alias: []string{"old@example.com", "jdoe"}, Details: map[string]any{"uid": "jdoe", "email": "old@example.com"}},
			entry: ldap.LdapUser{UID: "jdoe", Email: "new@example.com"},
			want:  []string{"jdoe", "new@example.com"},
		},
		{
			name:          "alias owned by another user is skipped",
			user:          &data.User{ID: "u", Alias: []string{"jdoe"}, Details: map[string]any{"uid": "jdoe"}},
			entry:         ldap.LdapUser{UID: "jdoe", Email: "taken@example.com"},
			want:          []string{"jdoe"},
			wantConflicts: []string{"taken@example.com"},
		},
		{
			name:  "no change",
			user:  &data.User{ID: "u", Alias: []string{"jdoe@example.com", "jdoe"}, Details: map[string]any{"uid": "jdoe", "email": "jdoe@example.com"}},
			entry: ldap.LdapUser{UID: "jdoe", Email: "jdoe@example.com"},
			want:  []string{"jdoe@example.com", "jdoe"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sn := ldapTestSnapshot(tt.user, other)

			got, conflicts := ldapMergeAliases(sn, tt.user, tt.entry)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("aliases = %v, want %v", got, tt.want)
			}
			if !slices.Equal(conflicts, tt.wantConflicts) {
				t.Fatalf("conflicts = %v, want %v", conflicts, tt.wantConflicts)
			}
		})
	}
}

func TestLDAPDetailsDoesNotMutateInput(t *testing.T) {
	t.Parallel()

	in := map[string]any{"email": "", "custom": "keep"}
	out := ldapDetails(in, ldap.LdapUser{DN: "uid=jdoe,dc=example", UID: "jdoe", Email: "jdoe@example.com"})

	if in["email"] != "" {
		t.Fatal("input details were mutated")
	}
	if out["email"] != "jdoe@example.com" || out["custom"] != "keep" || out[ldapDNKey] != "uid=jdoe,dc=example" {
		t.Fatalf("unexpected details: %v", out)
	}
}

func TestLDAPManagedUser(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		user *data.User
		want bool
	}{
		{"ldap", &data.User{Details: map[string]any{ldapDNKey: "uid=jdoe,dc=example"}}, true},
		{"federated", &data.User{Details: map[string]any{"email": "a@example.com"}}, false},
		{"local", &data.User{Local: true, Details: map[string]any{ldapDNKey: "uid=x"}}, false},
		{"service", &data.User{ServiceAccount: true}, false},
	}

	for _, tt := range tests {
		if got := ldapManagedUser(tt.user); got != tt.want {
			t.Errorf("%s: ldapManagedUser() = %v, want %v", tt.name, got, tt.want)
		}
	}
}
