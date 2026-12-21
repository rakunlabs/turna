-- Only maps created by LDAP after this migration are eligible. The creating
-- source records the original revisions; any subsequent edit relinquishes
-- ownership. Other sources sharing the same map record presence only.
CREATE TABLE auth_ldap_groups (
    source_key text NOT NULL,
    name text NOT NULL REFERENCES auth_lmaps(name) ON DELETE CASCADE,
    map_revision text,
    role_revision text,
    missing_since timestamptz,
    config_revision text,
    confirmed boolean NOT NULL DEFAULT false,
    prune_role boolean NOT NULL DEFAULT false,
    PRIMARY KEY (source_key, name)
);
CREATE INDEX auth_ldap_groups_name_idx ON auth_ldap_groups(name);
