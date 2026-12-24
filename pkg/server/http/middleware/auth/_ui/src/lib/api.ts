export type ApiResponse<T> = {
  payload: T;
  // Server-side `omitempty`: zero-valued fields are absent from the JSON.
  meta?: {
    offset?: number;
    limit?: number;
    total_item_count?: number;
    version?: number;
  };
  message?: { text?: string; error?: string };
};

export type Row = {
  revision?: string;
  id: string;
  sub: string;
  enabled: boolean;
  updated: string;
};

export type AnyRecord = Record<string, unknown>;

export type InfoPayload = {
  prefix_path: string;
  version: number;
  storage: string;
  oauth2: {
    configured_base_url: string;
    effective_base_url: string;
    issuer_url: string;
    openid_configuration_url: string;
    authorization_server_metadata_url: string;
    token_url: string;
    jwks_url: string;
    callback_url_pattern: string;
    replacement_from: string;
    replacement_to: string;
  };
};

/**
 * Settings this instance takes from its static config instead of PostgreSQL,
 * from GET /v1/instance-config (admin only). Secrets are reported as set or
 * not, never returned.
 */
export type InstanceConfig = {
  cache: {
    code_store: {
      pinned: boolean;
      active?: string;
      key_prefix?: string;
      redis?: {
        address: string[] | null;
        username: string;
        password_set: boolean;
        client_name: string;
        cluster: boolean;
        gcp_iam?: boolean;
        tls: { enabled: boolean; cert_file: string; key_file: string; ca_file: string };
      };
    };
  };
  ldap: {
    addr: string;
    disable_sync: boolean;
    configs?: string[] | null;
    disable_configs?: string[] | null;
    addrs?: Record<string, string> | null;
    /** Every stored LDAP config with its source key and its role here. */
    sources?: LDAPSourceInfo[];
  };
};

export type LDAPSourceInfo = {
  id: string;
  key: string;
  /** Used on this instance (not filtered out by ldap.configs / disable_configs). */
  enabled: boolean;
  /** The config that runs the periodic sync of its key on this instance. */
  syncs: boolean;
};

export type Dashboard = {
  total_roles: number;
  total_permissions: number;
  total_users: number;
  total_service_accounts: number;
};

/**
 * What this request is allowed to do, from GET /v1/capabilities. The console
 * hides admin surfaces rather than disabling them: a self-service visitor
 * should not learn that an admin plane is there.
 */
export type Capabilities = {
  is_admin: boolean;
  anonymous_admin: boolean;
  bootstrap_admin: boolean;
  self_service: boolean;
  api_key_self_service: boolean;
  admin_permission: string;
  admin_permission_configured: boolean;
  allow_missing_x_user: boolean;
  x_user?: string;
  locale?: string;
  authorization_error?: string;
};

export type ResourceKind =
  | "settings"
  | "clients"
  | "providers"
  | "saml"
  | "ldap"
  | "users"
  | "service-accounts"
  | "roles"
  | "permissions"
  | "lmaps";

/** An extra server-side filter rendered beside a paginated register's search box. */
export type ListFilter = {
  /** Query parameter sent to the list endpoint. */
  param: string;
  label: string;
  placeholder: string;
  hint: string;
  /** Render in the serial (mono) face — paths, verbs. */
  mono?: boolean;
  /** Datalist suggestions; free text is still accepted. */
  options?: string[];
};

export type KindSpec = {
  title: string;
  description: string;
  cta: string;
  /** Lowercase singular noun for this record kind, used in titles and prose. */
  singular: string;
  primaryLabel: string;
  secondaryLabel: string;
  listPath: string;
  idField: string;
  // settings wrap {value}, config wraps {enabled, config}, iam sends the raw JSON document
  body: "value" | "config" | "raw";
  /**
   * IAM registers can hold thousands of records, so their list endpoints are
   * read one page at a time with `_limit`/`_offset` and searched server-side
   * with `search`. Everything else is short enough to fetch whole.
   */
  paginated?: boolean;
  /** Extra server-side list filters (paginated kinds only). */
  extraFilters?: ListFilter[];
  canCreate: boolean;
  example: unknown;
  // per-namespace JSON templates (settings only)
  namespaceExamples?: Record<string, unknown>;
};

export const settingTemplates = {
  token: {
    token_lifetime: "15m",
    refresh_lifetime: "24h",
    refresh_absolute_lifetime: "720h",
    remember_idle_lifetime: "168h",
    refresh_reuse_grace: "",
  },
  admin: {
    permission: "",
    allow_missing_x_user: true,
  },
  oauth2: {
    base_url: "",
    schema: "https",
    insecure_skip_verify: false,
  },
  authorize: {
    disabled: false,
    flow_lifetime: "10m",
    login_url: "",
  },
  registration: {
    enabled: false,
    client_lifetime: "720h",
    default_scope: [],
    max_clients: 1000,
    client_metadata_disabled: false,
  },
  check: {
    default_hosts: [],
    no_host_check: false,
  },
  password: {
    disabled: false,
    local_disabled: false,
    ldap_disabled: false,
    ldap_register_disabled: false,
  },
  passkey: {
    disabled: false,
    rp_id: "",
    rp_display_name: "",
    origins: [],
    related_origins: [],
    sites: [],
    user_verification: "preferred",
    enrollment: {
      enabled: false,
      methods: [],
      prompt_when_registered: false,
      snooze_duration: "720h",
    },
  },
  jwt: {
    kid: "",
    private_key: "",
  },
  cache: {
    poll_interval: "5s",
    code_store: {
      active: "database",
      key_prefix: "",
      redis: {
        address: ["127.0.0.1:6379"],
        username: "",
        password: "",
        client_name: "turna-auth",
        cluster: false,
        tls: {
          enabled: false,
          cert_file: "",
          key_file: "",
          ca_file: "",
        },
      },
    },
  },
  api_key: {
    disabled: false,
    self_service: false,
    max_lifetime: "",
  },
  device: {
    disabled: false,
    code_lifetime: "10m",
    interval: 5,
    verification_uri: "",
  },
  token_exchange: {
    disabled: false,
    allowed_clients: [],
  },
  totp: {
    disabled: false,
    issuer: "Turna Auth",
    skew: 1,
  },
  scim: {
    enabled: false,
    bearer_token: "",
    delete_disables: false,
  },
  audit: {
    disabled: false,
    retention: "90d",
    webhook_url: "",
    webhook_secret: "",
    webhook_events: [] as string[],
  },
  signup: {
    enabled: false,
    email_verification: true,
    password_reset: false,
    default_role_ids: [],
    password_min_length: 8,
    code_lifetime: "1h",
    verify_subject: "",
    verify_body_template: "",
    reset_subject: "",
    reset_body_template: "",
  },
  email: {
    disabled: false,
    magic_link: true,
    from: "",
    subject: "",
    body_template: "",
    magic_link_subject: "",
    magic_link_body_template: "",
    code_lifetime: "15m",
    smtp: {
      host: "",
      port: 587,
      username: "",
      password: "",
      no_auth: false,
      starttls: true,
      tls: false,
      insecure_skip_verify: false,
    },
  },
  mtls: {
    enabled: false,
    cert_header: "",
    cert_verify_header: "",
    cert_verify_value: "SUCCESS",
    trusted_proxy_cidrs: [],
  },
  custom_info: {
    disabled: false,
    sets: {
      example: {
        claims: {
          preferred_username: "{{ .claims.email }}",
          full_name: "{{ .claims.given_name }} {{ .claims.family_name }}",
        },
      },
    },
  },
  session_providers: {
    providers: {},
  },
} as const;

// settings namespaces listed and editable on the Settings tab
export const editableSettingNamespaces = [
  "admin",
  "cache",
  "device",
  "token_exchange",
  "totp",
] as const;

export type SettingNamespace = keyof typeof settingTemplates;

export const kindSpecs: Record<ResourceKind, KindSpec> = {
  settings: {
    title: "Runtime Settings",
    description:
      "Encrypted system namespaces. OAuth2, access check, API key, email and mTLS settings live on their own pages.",
    cta: "Reserved setting",
    singular: "settings namespace",
    primaryLabel: "Namespace",
    secondaryLabel: "Updated by",
    listPath: "settings",
    idField: "namespace",
    body: "value",
    canCreate: false,
    example: settingTemplates.cache,
    namespaceExamples: {
      admin: settingTemplates.admin,
      cache: settingTemplates.cache,
      device: settingTemplates.device,
      token_exchange: settingTemplates.token_exchange,
      totp: settingTemplates.totp,
    },
  },
  clients: {
    title: "OAuth Server Clients",
    description:
      "OAuth2 server-side clients accepted by the token endpoint (password / authorization_code / refresh grants).",
    cta: "New server client",
    singular: "server client",
    primaryLabel: "Client ID",
    secondaryLabel: "Updated by",
    listPath: "oauth/clients",
    idField: "id",
    body: "config",
    canCreate: true,
    example: {
      client_secret: "",
      scope: ["openid", "profile"],
      whitelist_urls: [],
      resources: [],
      skip_consent: false,
    },
  },
  providers: {
    title: "OAuth Providers",
    description:
      "Encrypted upstream identity providers used by /oauth2/auth/{provider} and /oauth2/code/{provider}.",
    cta: "New provider",
    singular: "OAuth provider",
    primaryLabel: "Provider ID",
    secondaryLabel: "Updated by",
    listPath: "oauth/providers",
    idField: "id",
    body: "config",
    canCreate: true,
    example: {
      client_id: "turna",
      client_secret: "change-me",
      scopes: ["openid", "profile", "email"],
      auth_url: "https://idp.example.com/auth",
      token_url: "https://idp.example.com/token",
      cert_url: "https://idp.example.com/certs",
      claim_mapping: {
        roles_claim: "",
        use_lmap: false,
        role_map: {},
        register: false,
        link_local_users: false,
        require_email_verified: false,
        subject_claim: "",
      },
    },
  },
  saml: {
    title: "SAML Providers",
    description:
      "SAML 2.0 identity providers. SP metadata lives at /saml/{id}/metadata; logins start at /saml/{id}/login and end with a standard authorization code.",
    cta: "New SAML provider",
    singular: "SAML provider",
    primaryLabel: "Provider ID",
    secondaryLabel: "Updated by",
    listPath: "saml/providers",
    idField: "id",
    body: "config",
    canCreate: true,
    example: {
      metadata_url: "https://idp.example.com/metadata",
      metadata_xml: "",
      entity_id: "",
      alias_attribute: "",
      sign_requests: false,
      claim_mapping: {
        roles_claim: "",
        use_lmap: false,
        role_map: {},
        register: false,
        link_local_users: false,
        require_email_verified: false,
        subject_claim: "",
      },
    },
  },
  ldap: {
    title: "LDAP Configs",
    description:
      "Encrypted LDAP connections used for password checks and group sync. Every enabled config is used, ordered by priority; users are checked against the directory they were synced from, new users against each config in order.",
    cta: "New LDAP config",
    singular: "LDAP config",
    primaryLabel: "Config ID",
    secondaryLabel: "Updated by",
    listPath: "ldap/configs",
    idField: "id",
    body: "config",
    canCreate: true,
    example: {
      addr: "ldap://ldap.example.com:389",
      priority: 0,
      disable_groups: false,
      disable_register: false,
      bind: { mode: "simple", username: "cn=readonly,dc=example,dc=com", password: "change-me" },
      user_base_dn: "ou=people,dc=example,dc=com",
      groups: [
        {
          base_dn: "ou=groups,dc=example,dc=com",
          filter: "(objectClass=groupOfUniqueNames)",
          attributes: ["cn", "uniqueMember", "description"],
        },
      ],
      sync_duration: "10m",
      profile_sync_duration: "",
      prune_groups: false,
      prune_roles: false,
      prune_after: "24h",
      disable_sync: false,
    },
  },
  users: {
    title: "Users",
    description: "IAM users stored in PostgreSQL. Details are encrypted at rest; passwords are bcrypt hashed.",
    cta: "New user",
    singular: "user",
    primaryLabel: "User ID",
    secondaryLabel: "Aliases",
    listPath: "users",
    idField: "id",
    body: "raw",
    paginated: true,
    canCreate: true,
    example: {
      alias: [],
      details: {},
      role_ids: [],
      sync_role_ids: [],
      permission_ids: [],
      tmp_role_ids: [],
      tmp_permission_ids: [],
      local: true,
      is_active: true,
    },
  },
  "service-accounts": {
    title: "Service Accounts",
    description: "Machine identities for client_credentials. The `name` detail identifies the account; `secret` acts as the client secret.",
    cta: "New service account",
    singular: "service account",
    primaryLabel: "Account ID",
    secondaryLabel: "Aliases",
    listPath: "service-accounts",
    idField: "id",
    body: "raw",
    paginated: true,
    canCreate: true,
    example: {
      alias: [],
      description: "",
      details: { scope: "openid" },
      role_ids: [],
      sync_role_ids: [],
      permission_ids: [],
      tmp_role_ids: [],
      tmp_permission_ids: [],
      is_active: true,
    },
  },
  roles: {
    title: "Roles",
    description: "Roles bundle permissions and can contain other roles (virtual roles).",
    cta: "New role",
    singular: "role",
    primaryLabel: "Role ID",
    secondaryLabel: "Name",
    listPath: "roles",
    idField: "id",
    body: "raw",
    paginated: true,
    canCreate: true,
    example: {
      name: "my-role",
      description: "",
      permission_ids: [],
      role_ids: [],
      data: {},
    },
  },
  permissions: {
    title: "Permissions",
    description: "Permissions match host/path/method resources, optionally carrying data and scope-role mappings.",
    cta: "New permission",
    singular: "permission",
    primaryLabel: "Permission ID",
    secondaryLabel: "Name",
    listPath: "permissions",
    idField: "id",
    body: "raw",
    paginated: true,
    extraFilters: [
      {
        param: "path",
        label: "Path",
        placeholder: "/api/users",
        hint: "Permissions whose path patterns cover this request path.",
        mono: true,
      },
      {
        param: "method",
        label: "Method",
        placeholder: "GET",
        hint: "Permissions whose methods allow this verb.",
        mono: true,
        options: ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"],
      },
      {
        param: "description",
        label: "Description",
        placeholder: "contains text",
        hint: "Case-insensitive match inside the description.",
      },
    ],
    canCreate: true,
    example: {
      name: "my-permission",
      description: "",
      resources: [
        {
          hosts: [],
          paths: ["/api/**"],
          methods: ["GET", "POST"],
        },
      ],
      data: {},
      scope: {},
    },
  },
  lmaps: {
    title: "LDAP Maps",
    description:
      "Maps LDAP group names to role IDs. Sync auto-creates a role named after each LDAP group and links it here; group members receive the mapped roles as sync roles.",
    cta: "New LDAP map",
    singular: "LDAP map",
    primaryLabel: "LDAP Group",
    secondaryLabel: "Role IDs",
    listPath: "lmaps",
    idField: "name",
    body: "raw",
    canCreate: true,
    example: {
      name: "ldap-group",
      role_ids: [],
    },
  },
};

// permissionPresets returns ready-to-edit permission documents whose resources
// are scoped to the live auth prefix (derived from the API base). auth_admin
// grants full management access; auth_user grants only self-service surfaces.
export function permissionPresets(prefix: string): Record<string, AnyRecord> {
  const p = prefix.replace(/\/+$/, "");

  return {
    auth_admin: {
      name: "auth_admin",
      description: "Full administrative access to the Turna auth API and UI.",
      resources: [
        { hosts: [], paths: [`${p}/v1/**`], methods: ["GET", "POST", "PUT", "PATCH", "DELETE"] },
        { hosts: [], paths: [`${p}/ui/**`, `${p}/swagger/**`], methods: ["GET"] },
      ],
      data: {},
      scope: {},
    },
    auth_user: {
      name: "auth_user",
      description: "Self-service account access: profile, password, passkey, TOTP and device approval.",
      resources: [
        { hosts: [], paths: [`${p}/v1/me`, `${p}/v1/me/password`], methods: ["GET", "POST"] },
        { hosts: [], paths: [`${p}/v1/passkey/**`, `${p}/v1/totp`, `${p}/v1/totp/**`, `${p}/v1/device`, `${p}/v1/device/**`], methods: ["GET", "POST", "DELETE"] },
        { hosts: [], paths: [`${p}/info`, `${p}/ui/**`, `${p}/oauth2/**`], methods: ["GET", "POST"] },
      ],
      data: {},
      scope: {},
    },
  };
}

export function rowFromItem(kind: ResourceKind, item: Record<string, unknown>): Row {
  switch (kind) {
    case "settings":
      return {
        id: String(item.namespace ?? ""),
        revision: typeof item.revision === "string" ? item.revision : undefined,
        sub: `by ${item.updated_by ?? "unknown"}`,
        enabled: true,
        updated: String(item.updated_at ?? ""),
      };
    case "clients":
    case "providers":
    case "saml":
    case "ldap":
      return {
        id: String(item.id ?? ""),
        revision: typeof item.revision === "string" ? item.revision : undefined,
        sub: `by ${item.updated_by ?? "unknown"}`,
        enabled: Boolean(item.enabled),
        updated: String(item.updated_at ?? ""),
      };
    case "users":
    case "service-accounts": {
      const alias = Array.isArray(item.alias) ? (item.alias as string[]).join(", ") : "";
      return {
        id: String(item.id ?? ""),
        sub: alias,
        revision: typeof item.revision === "string" ? item.revision : undefined,
        enabled: Boolean(item.is_active),
        updated: String(item.updated_at ?? ""),
      };
    }
    case "roles":
    case "permissions":
      return {
        id: String(item.id ?? ""),
        sub: String(item.name ?? ""),
        revision: typeof item.revision === "string" ? item.revision : undefined,
        enabled: true,
        updated: String(item.updated_at ?? ""),
      };
    case "lmaps":
      return {
        id: String(item.name ?? ""),
        revision: typeof item.revision === "string" ? item.revision : undefined,
        sub: Array.isArray(item.role_ids) ? (item.role_ids as string[]).join(", ") : "",
        enabled: true,
        updated: String(item.updated_at ?? ""),
      };
  }
}
