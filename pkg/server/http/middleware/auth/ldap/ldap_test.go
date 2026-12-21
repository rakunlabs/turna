package ldap

import (
	"testing"

	"github.com/go-ldap/ldap/v3"
)

func TestGroupInventoryCompleteness(t *testing.T) {
	group := ldap.NewEntry("cn=team,dc=test", map[string][]string{"CN": {"team"}, "uniquemember": {"uid=alice,dc=test"}})
	result := &ldap.SearchResult{Entries: []*ldap.Entry{group}}
	groups, complete := parseGroupInventory(result)
	if !complete || len(groups) != 1 || groups[0].Name != "team" || len(groups[0].Members) != 1 || groups[0].Members[0] != "alice" {
		t.Fatalf("complete inventory: %+v, complete=%v", groups, complete)
	}
	result.Referrals = []string{"ldap://other"}
	if _, complete := parseGroupInventory(result); complete {
		t.Fatal("unresolved referral treated as a full inventory")
	}
	result.Referrals = nil
	result.Entries = append(result.Entries, ldap.NewEntry("cn=hidden,dc=test", nil))
	if groups, complete := parseGroupInventory(result); complete || len(groups) != 1 {
		t.Fatal("missing cn should prevent pruning without hiding readable groups")
	}
}

func TestGroupMemberAlias(t *testing.T) {
	for dn, want := range map[string]string{
		`UID=alice,ou=staff`:                    "alice",
		`mail=bob@example.org,ou=staff`:         "bob@example.org",
		`mail=bob@example.org+uid=bob,ou=staff`: "bob",
		`uid=last\,first,ou=staff`:              "last,first",
		`cn=notuid=bob,ou=staff`:                "",
	} {
		if got := groupMemberAlias(dn); got != want {
			t.Errorf("%q: got %q, want %q", dn, got, want)
		}
	}
}

func TestLDAPUserFilterEscapesValues(t *testing.T) {
	t.Parallel()

	got := ldapUserFilter([]string{"*)(objectClass=*"})
	want := `(|(uid=\2a\29\28objectClass=\2a)(mail=\2a\29\28objectClass=\2a))`
	if got != want {
		t.Fatalf("ldapUserFilter() = %q, want %q", got, want)
	}
}

func TestLDAPUserDNEscapesRDNValue(t *testing.T) {
	t.Parallel()

	got := ldapUserDN(`alice,ou=admins`, `ou=users,dc=example,dc=com`)
	want := `uid=alice\,ou=admins,ou=users,dc=example,dc=com`
	if got != want {
		t.Fatalf("ldapUserDN() = %q, want %q", got, want)
	}
}

func TestLDAPGroupMemberFilterEscapesUserDN(t *testing.T) {
	t.Parallel()

	got := ldapGroupMemberFilter("(objectClass=groupOfUniqueNames)", `uid=alice*)(objectClass=*,ou=people,dc=example`)
	want := `(&(objectClass=groupOfUniqueNames)(uniqueMember=uid=alice\2a\29\28objectClass=\2a,ou=people,dc=example))`
	if got != want {
		t.Fatalf("ldapGroupMemberFilter() = %q, want %q", got, want)
	}
}
