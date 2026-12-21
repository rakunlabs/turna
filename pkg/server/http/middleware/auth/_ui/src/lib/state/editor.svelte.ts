import { kindSpecs, permissionPresets, type AnyRecord, type KindSpec, type ResourceKind } from "../api";
import {
  cloneRecord,
  custodyLine,
  fieldList,
  fieldText,
  joinValues,
  pretty,
  splitValues,
  validateJSON,
  validLDAPDuration,
} from "../records";
import { docket, session, statusOf } from "./session.svelte";
import { recordRevision, revisionHeaders } from "../revisions";
import { registry } from "./registry.svelte";
import { editableUserRecord, userPatch } from "../user-patch";
import { missingStoredSecrets, sameRecord, withoutSecretValues } from "../settings-record";

/**
 * The editor drafts one instrument at a time. The draft is always the raw JSON
 * document — the simple form is a set of views onto it — so the raw exhibit
 * stays an escape hatch that can never disagree with what will be committed.
 */
class Editor {
  kind = $state<ResourceKind>("settings");
  open = $state(false);
  id = $state("");
  loadedID = $state("");
  enabled = $state(true);
  json = $state(pretty(kindSpecs.settings.example));
  advanced = $state(false);
  /** Who last amended the loaded record, and when. Empty for a new draft. */
  custody = $state("");
  revision = $state("");
  conflict = $state(false);
  /** Field-level JSON that did not parse; held here so Commit cannot drop it silently. */
  invalidFields = $state<Record<string, string>>({});

  temp = $state({
    roleIDs: "",
    permissionIDs: "",
    startsAt: "",
    expiresIn: "1h",
    expiresAt: "",
  });

  spec = $derived<KindSpec>(kindSpecs[this.kind]);
  jsonError = $derived(validateJSON(this.json));
  isNew = $derived(!this.loadedID);

  simpleFormAvailable = $derived(
    this.kind !== "settings" ? true : this.isReservedNamespace(this.loadedID || this.id),
  );

  namespaceAllowed = $derived(
    this.kind !== "settings" || Boolean(this.loadedID) || this.isReservedNamespace(this.id),
  );

  requirementError = $derived(this.#requirementError());

  canCommit = $derived(
      !session.busy &&
      !this.conflict &&
      !this.jsonError &&
      !this.requirementError &&
      Object.keys(this.invalidFields).length === 0 &&
      this.namespaceAllowed &&
      (this.advanced || this.simpleFormAvailable) &&
      (this.spec.body === "raw" || Boolean(this.id.trim())),
  );

  tempSelected = $derived(
    splitValues(this.temp.roleIDs).length > 0 || splitValues(this.temp.permissionIDs).length > 0,
  );

  canGrantTemp = $derived(
    !session.busy &&
      !this.jsonError &&
      Boolean(this.loadedID) &&
      this.tempSelected &&
      Boolean(this.temp.expiresIn.trim() || this.temp.expiresAt.trim()),
  );

  canRemoveTemp = $derived(!session.busy && !this.jsonError && Boolean(this.loadedID) && this.tempSelected);

  isReservedNamespace(id: string) {
    return Boolean(kindSpecs.settings.namespaceExamples?.[id.trim()]);
  }

  /* --- draft document ---------------------------------------------------- */

  record(): AnyRecord {
    try {
      const parsed = JSON.parse(this.json);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) return { ...(parsed as AnyRecord) };
    } catch {
      // fall through to the template
    }

    return cloneRecord(this.#template());
  }

  setRecord(next: AnyRecord) {
    this.json = pretty(next);
  }

  #template() {
    const namespaceTemplate = this.isNew ? this.spec.namespaceExamples?.[this.id.trim()] : undefined;
    return namespaceTemplate ?? this.spec.example;
  }

  /**
   * Fields the API will reject anyway, caught here so the operator learns the
   * problem beside the field instead of as a 400 after commit.
   */
  #requirementError() {
    if (this.jsonError) return "";

    let record: AnyRecord;
    try {
      const parsed = JSON.parse(this.json);
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return "";
      record = parsed as AnyRecord;
    } catch {
      return "";
    }

    if (this.spec.body === "config" && this.loadedID && this.id.trim() !== this.loadedID && missingStoredSecrets(record, {}).length) {
      return "Re-enter stored credentials before copying this record to another identifier; blank secrets can only be retained on the original record";
    }

    if (this.kind === "ldap") {
      if (record.prune_roles && !record.prune_groups) return "Enable group map cleanup before removing unused roles.";
      if (record.priority != null && !Number.isSafeInteger(record.priority)) return "LDAP priority must be a whole number.";
      for (const [key, label] of [["sync_duration", "Sync duration"], ["profile_sync_duration", "Profile sync duration"], ["prune_after", "Removal delay"]]) {
        if (!validLDAPDuration(record[key])) {
          return `${label} must be a positive duration, for example 30m or 24h. Clear it to use the default.`;
        }
      }
    }

    if (this.kind === "clients") {
      if (record.client_secret != null && typeof record.client_secret !== "string") return "Client secret must be a string.";
      const retained = this.loadedID && this.id.trim() === this.loadedID && record.client_secret !== null && JSON.parse(this.#loadedJSON).client_secret_set === true;
      if (record.public === true && (retained || record.client_secret)) {
        return "Public clients cannot use a secret. Set client_secret to null in the raw document to clear a stored secret.";
      }
      if (this.enabled && record.public !== true && !/^https:\/\//i.test(this.id.trim()) && !retained && !record.client_secret) {
        return "Enter a secret for this confidential client, or set public to true in the raw document for a public client.";
      }
    }

    const detailsValue = record.details;
    const details =
      detailsValue && typeof detailsValue === "object" && !Array.isArray(detailsValue)
        ? (detailsValue as AnyRecord)
        : ({} as AnyRecord);

    if (this.kind === "users") {
      if (fieldList(record.alias).length === 0) return "An alias is required — it is what the user logs in with";
      if (!this.loadedID && record.local !== false && fieldText(details.name) === "") return "Local users need a name";
      if (record.local !== false && fieldText(details.password) === "" && details.password_set !== true) return "Local users need a password";
    }

    if (this.kind === "service-accounts") {
      if (fieldList(record.alias).length === 0) return "An alias is required — the first one becomes the client ID";
      if (!this.loadedID && fieldText(details.name) === "") return "Service accounts need a name";
      if (
        fieldText(details.secret) === "" &&
        details.secret_set !== true &&
        fieldText(details.cert_fingerprint) === "" &&
        fieldText(details.cert_subject) === ""
      ) {
        return "Give the account a client secret or an mTLS certificate binding";
      }
    }

    return "";
  }

  /* --- flat fields ------------------------------------------------------- */

  getString(key: string) {
    const value = this.record()[key];
    if (value === undefined || value === null) return "";
    return typeof value === "string" ? value : String(value);
  }

  setString(key: string, value: string) {
    this.setRecord({ ...this.record(), [key]: value });
  }

  getBool(key: string, fallback = false) {
    const value = this.record()[key];
    return typeof value === "boolean" ? value : fallback;
  }

  setBool(key: string, value: boolean) {
    this.setRecord({ ...this.record(), [key]: value });
  }

  getList(key: string) {
    return joinValues(this.record()[key]);
  }

  /** A list shown one per line, for the fields whose hint says so. */
  getLines(key: string) {
    const value = this.record()[key];
    return Array.isArray(value) ? value.map(String).join("\n") : joinValues(value);
  }

  setList(key: string, value: string) {
    this.setRecord({ ...this.record(), [key]: splitValues(value) });
  }

  getJSON(key: string) {
    const value = this.record()[key];
    if (value === undefined || value === null) return "{}";
    return pretty(value);
  }

  setJSON(key: string, value: string) {
    const { [key]: _, ...rest } = this.invalidFields;
    try {
      const parsed = JSON.parse(value.trim() || "{}");
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        throw new Error("must be a JSON object");
      }
      this.invalidFields = rest;
      this.setRecord({ ...this.record(), [key]: parsed });
    } catch (err) {
      this.invalidFields = {
        ...rest,
        [key]: err instanceof Error ? `Invalid ${key} JSON — ${err.message}` : `Invalid ${key} JSON`,
      };
    }
  }

  /** A non-local user authenticates upstream; a stored password would be a lie. */
  setLocalUser(value: boolean) {
    const next = this.record();
    next.local = value;

    if (!value) {
      const details = this.nested("details");
      delete details.password;
      next.details = details;
    }

    this.setRecord(next);
  }

  /* --- nested paths ------------------------------------------------------ */

  pathValue(path: string[]) {
    let value: unknown = this.record();
    for (const key of path) {
      if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
      value = (value as AnyRecord)[key];
    }

    return value;
  }

  setPathValue(path: string[], value: unknown) {
    const next = this.record();
    let cursor = next;

    for (const key of path.slice(0, -1)) {
      const current = cursor[key];
      const child =
        current && typeof current === "object" && !Array.isArray(current)
          ? { ...(current as AnyRecord) }
          : ({} as AnyRecord);
      cursor[key] = child;
      cursor = child;
    }

    cursor[path[path.length - 1]] = value;
    this.setRecord(next);
  }

  getPathString(path: string[]) {
    const value = this.pathValue(path);
    if (value === undefined || value === null) return "";
    return typeof value === "string" ? value : String(value);
  }

  getPathBool(path: string[], fallback = false) {
    const value = this.pathValue(path);
    return typeof value === "boolean" ? value : fallback;
  }

  getPathNumber(path: string[], fallback = 0) {
    const value = this.pathValue(path);
    if (typeof value === "number") return value;
    if (typeof value === "string") {
      const parsed = Number(value);
      if (Number.isFinite(parsed)) return parsed;
    }

    return fallback;
  }

  setPathNumber(path: string[], value: string) {
    if (value.trim() === "") {
      this.setPathValue(path, undefined);
      return;
    }
    const parsed = Number(value);
    if (Number.isFinite(parsed)) this.setPathValue(path, parsed);
  }

  getPathList(path: string[]) {
    return joinValues(this.pathValue(path));
  }

  setPathList(path: string[], value: string) {
    this.setPathValue(path, splitValues(value));
  }

  /* --- nested objects and first-of-array shortcuts ----------------------- */

  nested(parent: string): AnyRecord {
    const value = this.record()[parent];
    if (!value || typeof value !== "object" || Array.isArray(value)) return {} as AnyRecord;
    return { ...(value as AnyRecord) };
  }

  getNestedString(parent: string, key: string) {
    const value = this.nested(parent)[key];
    if (value === undefined || value === null) return "";
    return typeof value === "string" ? value : String(value);
  }

  setNestedString(parent: string, key: string, value: string) {
    const nested = { ...this.nested(parent), [key]: value };
    // An emptied password or client secret means "keep the stored one".
    if (parent === "details" && (key === "password" || key === "secret") && value === "") delete nested[key];
    this.setRecord({ ...this.record(), [parent]: nested });
  }

  firstOf(parent: string): AnyRecord {
    const items = this.record()[parent];
    if (!Array.isArray(items)) return {} as AnyRecord;
    const first = items[0];
    if (!first || typeof first !== "object" || Array.isArray(first)) return {} as AnyRecord;
    return { ...(first as AnyRecord) };
  }

  getFirstString(parent: string, key: string) {
    const value = this.firstOf(parent)[key];
    if (value === undefined || value === null) return "";
    return typeof value === "string" ? value : String(value);
  }

  #setFirst(parent: string, key: string, value: unknown) {
    const next = this.record();
    const items = Array.isArray(next[parent]) ? [...(next[parent] as unknown[])] : [];
    items[0] = { ...this.firstOf(parent), [key]: value };
    next[parent] = items;
    this.setRecord(next);
  }

  setFirstString(parent: string, key: string, value: string) {
    this.#setFirst(parent, key, value);
  }

  getFirstList(parent: string, key: string) {
    return joinValues(this.firstOf(parent)[key]);
  }

  setFirstList(parent: string, key: string, value: string) {
    this.#setFirst(parent, key, splitValues(value));
  }

  /* --- permission resources ---------------------------------------------- */

  resources(): AnyRecord[] {
    const resources = this.record().resources;
    if (!Array.isArray(resources)) return [];

    return resources.map((resource) =>
      resource && typeof resource === "object" && !Array.isArray(resource)
        ? { ...(resource as AnyRecord) }
        : ({} as AnyRecord),
    );
  }

  resourceAt(index: number) {
    return this.resources()[index] ?? ({} as AnyRecord);
  }

  getResourceList(index: number, key: string) {
    const resource = this.resourceAt(index);
    const value = joinValues(resource[key]);

    if (key === "paths" && !value.trim()) return fieldText(resource.path);

    return value;
  }

  setResourceList(index: number, key: string, value: string) {
    const next = this.record();
    const resources = this.resources();
    const resource = { ...this.resourceAt(index), [key]: splitValues(value) };

    if (key === "paths") delete resource.path;

    resources[index] = resource;
    next.resources = resources;
    this.setRecord(next);
  }

  addResource() {
    this.setRecord({
      ...this.record(),
      resources: [...this.resources(), { hosts: [], paths: ["/api/**"], methods: ["GET"] }],
    });
  }

  removeResource(index: number) {
    this.setRecord({
      ...this.record(),
      resources: this.resources().filter((_, i) => i !== index),
    });
  }

  excludedResources(resourceIndex: number): AnyRecord[] {
    const excluded = this.resourceAt(resourceIndex).excluded;
    if (!Array.isArray(excluded)) return [];

    return excluded.map((resource) =>
      resource && typeof resource === "object" && !Array.isArray(resource)
        ? { ...(resource as AnyRecord) }
        : ({} as AnyRecord),
    );
  }

  excludedResourceAt(resourceIndex: number, excludedIndex: number) {
    return this.excludedResources(resourceIndex)[excludedIndex] ?? ({} as AnyRecord);
  }

  getExcludedResourceList(resourceIndex: number, excludedIndex: number, key: string) {
    const resource = this.excludedResourceAt(resourceIndex, excludedIndex);
    const value = joinValues(resource[key]);

    if (key === "paths" && !value.trim()) return fieldText(resource.path);

    return value;
  }

  setExcludedResourceList(resourceIndex: number, excludedIndex: number, key: string, value: string) {
    const next = this.record();
    const resources = this.resources();
    const resource = this.resourceAt(resourceIndex);
    const excluded = this.excludedResources(resourceIndex);
    const excludedResource = {
      ...this.excludedResourceAt(resourceIndex, excludedIndex),
      [key]: splitValues(value),
    };

    if (key === "paths") delete excludedResource.path;

    excluded[excludedIndex] = excludedResource;
    resources[resourceIndex] = { ...resource, excluded };
    next.resources = resources;
    this.setRecord(next);
  }

  addExcludedResource(resourceIndex: number) {
    const next = this.record();
    const resources = this.resources();
    resources[resourceIndex] = {
      ...this.resourceAt(resourceIndex),
      excluded: [
        ...this.excludedResources(resourceIndex),
        { hosts: [], paths: ["/**"], methods: ["*"] },
      ],
    };
    next.resources = resources;
    this.setRecord(next);
  }

  removeExcludedResource(resourceIndex: number, excludedIndex: number) {
    const next = this.record();
    const resources = this.resources();
    resources[resourceIndex] = {
      ...this.resourceAt(resourceIndex),
      excluded: this.excludedResources(resourceIndex).filter((_, i) => i !== excludedIndex),
    };
    next.resources = resources;
    this.setRecord(next);
  }

  /* --- temporary access -------------------------------------------------- */

  resetTemp() {
    this.temp = { roleIDs: "", permissionIDs: "", startsAt: "", expiresIn: "1h", expiresAt: "" };
  }

  temporaryItems(key: "tmp_role_ids" | "tmp_permission_ids"): AnyRecord[] {
    const value = this.record()[key];
    if (!Array.isArray(value)) return [];

    return value
      .filter((item) => item && typeof item === "object" && !Array.isArray(item))
      .map((item) => item as AnyRecord);
  }

  async patchTemporaryAccess(remove = false) {
    if (!this.loadedID || (this.kind !== "users" && this.kind !== "service-accounts")) return;
    if (this.jsonError) { docket.reject("Fix the raw record JSON before changing temporary access"); return; }

    const roleIDs = splitValues(this.temp.roleIDs);
    const permissionIDs = splitValues(this.temp.permissionIDs);
    if (roleIDs.length === 0 && permissionIDs.length === 0) {
      docket.reject("Name at least one role or permission to grant");
      return;
    }

    if (!remove && !this.temp.expiresIn.trim() && !this.temp.expiresAt.trim()) {
      docket.reject("Temporary access needs an expiry — either a duration or an exact time");
      return;
    }

    const body: AnyRecord = { role_ids: roleIDs, permission_ids: permissionIDs };

    if (!remove) {
      if (this.temp.startsAt.trim()) body.starts_at = new Date(this.temp.startsAt).toISOString();
      if (this.temp.expiresIn.trim()) body.expires_in = this.temp.expiresIn.trim();
      else if (this.temp.expiresAt.trim()) body.expires_at = new Date(this.temp.expiresAt).toISOString();
    }

    const kind = this.kind;
    const id = this.loadedID;
    const sequence = this.#loadSeq;

    const ok = await session.run(async () => {
      await session.request(`${this.spec.listPath}/${encodeURIComponent(id)}/access`, {
        method: "POST",
        body: JSON.stringify(body),
      });

      await registry.loadKind(kind);
    });

    if (ok && sequence === this.#loadSeq) {
      if (this.dirty) {
        // Keep the operator's other edits; only the grants changed on the server.
        await this.#mergeTemporaryAccess(kind, id);
      } else {
        await this.load(kind, id);
      }
      this.resetTemp();
      docket.commit(remove ? "Temporary access withdrawn" : "Temporary access granted");
    }
  }

  async #mergeTemporaryAccess(kind: ResourceKind, id: string) {
    const sequence = this.#loadSeq;
    await session.run(async () => {
      const res = await session.request<Record<string, unknown>>(
        `${kindSpecs[kind].listPath}/${encodeURIComponent(id)}`,
      );
      if (this.loadedID !== id || this.kind !== kind || sequence !== this.#loadSeq) return;
      if (this.jsonError) {
        docket.reject("Temporary access was saved. Fix the raw JSON, then reload to read the updated access; your draft was kept.");
        return;
      }
      const payload = res.payload ?? {};
      // A temporary grant made by this editor also advances the revision. It
      // is safe to adopt that revision only if every other editable field is
      // unchanged from our baseline; otherwise keep the stale condition.
      const withoutTemporary = (record: AnyRecord) => {
        const { tmp_role_ids: _roles, tmp_permission_ids: _permissions, ...rest } = editableUserRecord(record);
        return rest;
      };
      const baseline = JSON.parse(this.#loadedJSON) as AnyRecord;
      if (sameRecord(withoutTemporary(baseline), withoutTemporary(payload))) this.revision = recordRevision(payload);
      const pick = (record: AnyRecord) => ({
        ...record,
        tmp_role_ids: payload.tmp_role_ids,
        tmp_permission_ids: payload.tmp_permission_ids,
      });
      this.json = pretty(pick(this.record()));
      try {
        this.#loadedJSON = pretty(pick(JSON.parse(this.#loadedJSON) as AnyRecord));
      } catch {
        // the baseline is always produced by pretty(); nothing to merge into otherwise
      }
    });
  }

  /* --- lifecycle ---------------------------------------------------------- */

  reset(kind: ResourceKind) {
    ++this.#loadSeq;
    const spec = kindSpecs[kind];
    this.kind = kind;
    this.loadedID = "";
    this.id = spec.idField === "namespace" ? (Object.keys(spec.namespaceExamples ?? {})[0] ?? "") : "";
    this.enabled = true;
    this.advanced = false;
    this.custody = "";
    this.revision = "";
    this.conflict = false;
    this.json = pretty(spec.example);
    this.invalidFields = {};
    this.resetTemp();
    this.applyNamespaceExample();
    this.#loadedJSON = this.json;
    this.#loadedID = this.id;
    this.#loadedEnabled = this.enabled;
  }

  startCreate(kind: ResourceKind) {
    this.reset(kind);
    this.open = true;
    docket.clearRejections();
  }

  close() {
    this.open = false;
    docket.clearRejections();
    this.reset(this.kind);
  }

  setAdvanced(enabled: boolean) {
    // The form cannot read an unparseable document, and swapping in the
    // template would let Commit overwrite a loaded record with the example.
    if (!enabled && this.jsonError) {
      docket.reject("Fix the JSON before switching back to the form — it does not parse");
      return;
    }
    this.advanced = enabled;
  }

  loadTemplate() {
    this.json = pretty(this.#template());
    docket.clearRejections();
  }

  formatJSON() {
    try {
      this.json = pretty(JSON.parse(this.json));
      docket.clearRejections();
    } catch (err) {
      docket.reject(err instanceof Error ? `Invalid JSON — ${err.message}` : "Invalid JSON");
    }
  }

  applyNamespaceExample(id = this.id) {
    const nextID = id.trim();
    const example = this.spec.namespaceExamples?.[nextID];
    if (this.isNew && example !== undefined) {
      this.id = nextID;
      this.json = pretty(example);
      this.#loadedJSON = this.json;
      this.#loadedID = this.id;
      this.#loadedEnabled = this.enabled;
    }
  }

  /** Ready-made permission documents scoped to this instance's live prefix. */
  applyPermissionPreset(name: string) {
    if (this.kind !== "permissions" || this.loadedID) return;

    const preset = permissionPresets(session.oauthBase)[name];
    if (!preset) return;

    this.advanced = false;
    this.json = pretty(preset);
    this.#loadedJSON = this.json;
    docket.clearRejections();
  }

  #loadSeq = 0;

  async load(kind: ResourceKind, id: string) {
    const spec = kindSpecs[kind];
    const seq = ++this.#loadSeq;
    let current = false;

    const ok = await session.run(async () => {
      const query = kind === "users" || kind === "service-accounts" ? "?add_roles=false&add_permissions=false" : "";
      const res = await session.request<Record<string, unknown>>(
        `${spec.listPath}/${encodeURIComponent(id)}${query}`,
      );

      // A later load (double click, hash change) owns the draft now.
      if (seq !== this.#loadSeq) return;
      current = true;

      const payload = res.payload as Record<string, unknown>;

      this.kind = kind;
      this.id = id;
      this.loadedID = id;
      this.advanced = false;
      this.custody = custodyLine(payload);
      this.revision = recordRevision(payload);
      this.conflict = false;
      this.resetTemp();

      if (spec.body === "value") {
        this.json = pretty(payload.value);
      } else if (spec.body === "config") {
        this.enabled = Boolean(payload.enabled);
        this.json = pretty(payload.config);
      } else {
        const { revision: _revision, ...editable } = payload;
        this.json = pretty(kind === "users" || kind === "service-accounts" ? editableUserRecord(payload) : editable);
      }
      this.#loadedJSON = this.json;
      this.invalidFields = {};
      this.#loadedID = this.id;
      this.#loadedEnabled = this.enabled;
    });

    if (ok && current) this.open = true;
    // A failed load for another register must not leave the previous record's
    // editor open under the new tab, where Commit would write the old kind.
    if (!ok && seq === this.#loadSeq && this.kind !== kind) this.open = false;
  }

  /* --- unsaved changes ----------------------------------------------------- */

  #loadedJSON = $state("");
  #loadedID = $state("");
  #loadedEnabled = $state(true);

  /** True when the draft differs from what was loaded (or from the blank template). */
  get dirty() {
    if (!this.open) return false;
    return this.json !== this.#loadedJSON || this.id !== this.#loadedID || this.enabled !== this.#loadedEnabled;
  }

  /** Ask before a navigation throws an edited draft away. */
  confirmDiscard() {
    return !this.dirty || window.confirm("Discard the changes you have not committed?");
  }

  async commit(onCommitted: () => Promise<void>) {
    if (session.busy) return;
    const spec = this.spec;
    const sequence = this.#loadSeq;
    if (this.conflict) { docket.reject("This record changed on the server. Reload it and review your edits before saving."); return; }
    if (this.jsonError) { docket.reject(this.jsonError); return; }

    let parsed: unknown;
    try {
      parsed = JSON.parse(this.json);
    } catch (err) {
      docket.reject(err instanceof Error ? `Invalid JSON — ${err.message}` : "Invalid JSON");
      return;
    }

    if (this.requirementError) {
      docket.reject(this.requirementError);
      return;
    }

    if (spec.body !== "raw" && !this.id.trim()) {
      docket.reject(`${spec.primaryLabel} is required`);
      return;
    }

    if (this.kind === "settings" && this.isNew && !this.isReservedNamespace(this.id)) {
      docket.reject("Settings namespaces are reserved — pick one of the known namespaces");
      return;
    }

    if (Object.keys(this.invalidFields).length) {
      docket.reject(`Fix ${Object.keys(this.invalidFields).join(", ")} before committing`);
      return;
    }

    const created = this.isNew;

    const ok = await session.run(async () => {
      try {
      if (spec.body === "raw") {
        const patchUser = Boolean(this.loadedID) && (this.kind === "users" || this.kind === "service-accounts");
        const body = patchUser ? userPatch(JSON.parse(this.#loadedJSON), parsed as AnyRecord) : parsed;
        await session.request(
          this.loadedID ? `${spec.listPath}/${encodeURIComponent(this.loadedID)}` : spec.listPath,
          { method: this.loadedID ? (patchUser ? "PATCH" : "PUT") : "POST", headers: revisionHeaders(this.loadedID ? this.revision : undefined), body: JSON.stringify(body) },
        );
      } else {
        const body = spec.body === "value" ? { value: parsed } : { enabled: this.enabled, config: parsed };
        await session.request(`${spec.listPath}/${encodeURIComponent(this.id.trim())}`, {
          method: "PUT",
          headers: revisionHeaders(this.loadedID && this.id.trim() === this.loadedID ? this.revision : "absent"),
          body: JSON.stringify(body),
        });
      }
      } catch (err) {
        if (statusOf(err) === 412 && sequence === this.#loadSeq) this.conflict = true;
        throw err;
      }
    });

    if (!ok) return;

    // The write landed. Close before re-reading, so a failed reload cannot leave
    // a "new" draft open whose second Commit would issue a duplicate record.
    if (sequence === this.#loadSeq) {
      this.open = false;
      if (spec.body === "config") this.json = pretty(withoutSecretValues(parsed as AnyRecord));
      this.#loadedJSON = this.json;
      this.#loadedID = this.id;
      this.#loadedEnabled = this.enabled;
    }
    docket.commit(created ? `${spec.title} record issued` : `${spec.title} record amended`);
    await session.run(onCommitted, "Committed, but the register could not be re-read");
  }

  async remove(kind: ResourceKind, id: string, onRemoved: () => Promise<void>) {
    const revision = registry.rows(kind).find((row) => row.id === id)?.revision;
    const ok = await session.run(async () => {
      await session.request(`${kindSpecs[kind].listPath}/${encodeURIComponent(id)}`, { method: "DELETE", headers: revisionHeaders(revision) });
      await onRemoved();
    });

    if (ok) docket.commit(`${id} revoked`);
  }
}

export const editor = new Editor();
