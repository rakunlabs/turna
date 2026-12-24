var $ = Object.defineProperty;
var M = (r, e, t) => e in r ? $(r, e, { enumerable: !0, configurable: !0, writable: !0, value: t }) : r[e] = t;
var l = (r, e, t) => M(r, typeof e != "symbol" ? e + "" : e, t);
function d(r) {
  const e = r instanceof Uint8Array ? r : new Uint8Array(r);
  let t = "";
  for (let a = 0; a < e.length; a++) t += String.fromCharCode(e[a]);
  return btoa(t).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
function w(r) {
  const e = r.replace(/-/g, "+").replace(/_/g, "/").padEnd(r.length + (4 - r.length % 4) % 4, "="), t = atob(e), a = new ArrayBuffer(t.length), n = new Uint8Array(a);
  for (let s = 0; s < t.length; s++) n[s] = t.charCodeAt(s);
  return n;
}
function h() {
  return typeof window < "u" && typeof window.PublicKeyCredential < "u";
}
async function x(r) {
  if (!h()) throw new Error("webauthn not supported");
  const e = {
    challenge: w(r.challenge),
    timeout: r.timeout,
    rpId: r.rpId,
    allowCredentials: (r.allowCredentials ?? []).map((n) => ({
      type: n.type,
      id: w(n.id),
      transports: n.transports
    })),
    userVerification: r.userVerification
  }, t = await navigator.credentials.get({ publicKey: e });
  if (!t) return null;
  const a = t.response;
  return {
    id: t.id,
    rawId: d(t.rawId),
    type: "public-key",
    response: {
      clientDataJSON: d(a.clientDataJSON),
      authenticatorData: d(a.authenticatorData),
      signature: d(a.signature),
      userHandle: a.userHandle ? d(a.userHandle) : void 0
    },
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    authenticatorAttachment: t.authenticatorAttachment
  };
}
async function I(r) {
  if (!h()) throw new Error("webauthn not supported");
  const e = {
    challenge: w(r.challenge),
    rp: r.rp,
    user: {
      id: w(r.user.id),
      name: r.user.name,
      displayName: r.user.displayName
    },
    pubKeyCredParams: r.pubKeyCredParams,
    timeout: r.timeout,
    excludeCredentials: (r.excludeCredentials ?? []).map((n) => ({
      type: n.type,
      id: w(n.id),
      transports: n.transports
    })),
    authenticatorSelection: r.authenticatorSelection,
    attestation: r.attestation
  }, t = await navigator.credentials.create({ publicKey: e });
  if (!t) throw new Error("registration was cancelled");
  const a = t.response;
  return {
    id: t.id,
    rawId: d(t.rawId),
    type: "public-key",
    response: {
      clientDataJSON: d(a.clientDataJSON),
      attestationObject: d(a.attestationObject),
      transports: typeof a.getTransports == "function" ? a.getTransports() : void 0
    },
    authenticatorAttachment: t.authenticatorAttachment
  };
}
class o extends Error {
  constructor(t, a) {
    super(t);
    /** HTTP status when the failure came from a response. */
    l(this, "status");
    /** True for wrong username/password/secret style failures. */
    l(this, "credentials");
    /** True when the account needs a second factor; retry with `totp`. */
    l(this, "mfaRequired");
    /** Set for the failures the SDK can name; `message` is always set. */
    l(this, "code");
    this.name = "LoginError", this.status = a?.status, this.credentials = a?.credentials ?? !1, this.mfaRequired = a?.mfaRequired ?? !1, this.code = a?.code;
  }
}
const T = ["password not match", "user not found", "secret not match"], q = {
  "totp code invalid or already used": "invalid_totp",
  "code not found or expired": "code_expired",
  "account already exists": "account_exists"
}, L = "Invalid username or password", k = "turna:login:success", C = "turna_popup", N = "turna_flow", O = "auth_verify", U = "turna:passkey-enrollment:", D = async (r) => {
  let e, t;
  try {
    const a = await r.json();
    a && typeof a == "object" ? (e = a.message ?? a.error_description ?? a.error, t = a.error) : typeof a == "string" && (e = a);
  } catch {
  }
  if (typeof e == "string" && e.trim().startsWith("{"))
    try {
      const a = JSON.parse(e);
      e = a.error_description ?? a.message ?? a.error ?? e;
    } catch {
    }
  return t === "mfa_required" ? new o("Enter the code from your authenticator app", {
    status: r.status,
    mfaRequired: !0,
    code: "mfa_required"
  }) : typeof e == "string" && e ? T.includes(e.toLowerCase()) ? new o(L, {
    status: r.status,
    credentials: !0,
    code: "invalid_credentials"
  }) : new o(e, {
    status: r.status,
    code: r.status === 429 ? "too_many_requests" : q[e.toLowerCase()]
  }) : r.status === 401 ? new o(L, {
    status: 401,
    credentials: !0,
    code: "invalid_credentials"
  }) : new o(`Request failed with status ${r.status}`, {
    status: r.status,
    code: r.status === 429 ? "too_many_requests" : void 0
  });
}, c = (r) => r instanceof o ? r : r instanceof Error ? r.name === "NotAllowedError" ? new o("Passkey was cancelled or timed out", { code: "passkey_cancelled" }) : r.name === "SecurityError" ? new o(
  "This browser cannot use this site's passkeys here. Update the browser, or sign in another way.",
  { code: "passkey_unsupported" }
) : new o(r.message) : new o(String(r)), g = async (r, e) => {
  let t;
  try {
    t = await fetch(r, { credentials: "same-origin", ...e });
  } catch (a) {
    throw new o(c(a).message, { code: "network" });
  }
  if (!t.ok)
    throw await D(t);
  return t;
}, i = async (r, e) => {
  const t = await g(r, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(e)
  });
  if (t.status !== 204)
    return t.json().catch(() => {
    });
}, j = (r) => {
  for (const e of document.cookie.split("; ")) {
    const t = e.indexOf("=");
    if (t > 0 && e.slice(0, t) === r)
      return decodeURIComponent(e.slice(t + 1));
  }
}, v = (r) => {
  document.cookie = `${r}=; Max-Age=0; path=/; SameSite=Lax`;
}, W = () => {
  const t = window.outerWidth || screen.width, a = window.outerHeight || screen.height, n = window.screenX ?? 0, s = window.screenY ?? 0, u = Math.max(0, Math.round(n + (t - 520) / 2)), p = Math.max(0, Math.round(s + (a - 720) / 2));
  return `popup=yes,width=520,height=720,left=${u},top=${p}`;
}, H = () => {
  const r = new Uint8Array(16);
  if (globalThis.crypto?.getRandomValues)
    globalThis.crypto.getRandomValues(r);
  else
    for (let e = 0; e < r.length; e += 1) r[e] = Math.floor(Math.random() * 256);
  return Array.from(r, (e) => e.toString(16).padStart(2, "0")).join("");
}, S = (r, e) => `${window.location.origin}${window.location.pathname}?flow=${r}` + (e ? `&lang=${encodeURIComponent(e)}` : ""), J = () => new URLSearchParams(window.location.search).get("response_type") === "code", E = () => {
  const r = new URLSearchParams(window.location.search).get("redirect_path");
  if (r?.startsWith("/") && !r.startsWith("//"))
    try {
      const e = new URL(r, window.location.origin), t = e.pathname.replace(/\/+$/, "") || "/", a = window.location.pathname.replace(/\/+$/, "") || "/";
      if (e.origin === window.location.origin && t !== a)
        return `${e.pathname}${e.search}${e.hash}`;
    } catch {
    }
}, z = () => E() ?? "/", B = () => {
  const r = new URLSearchParams(window.location.search), e = r.get("flow");
  return e !== "verify" && e !== "reset" ? null : { flow: e, code: r.get("code") ?? "" };
}, F = () => {
  if (new URLSearchParams(window.location.search).get(C) !== "1") return !1;
  const r = window.opener;
  if (!r || r.closed) return !1;
  try {
    if (r.location.origin !== window.location.origin) return !1;
  } catch {
    return !1;
  }
  return r.postMessage(k, window.location.origin), r.focus(), window.close(), !0;
};
class K {
  constructor(e) {
    l(this, "base");
    if (e?.base) {
      const a = new URL(e.base, window.location.origin);
      a.pathname.endsWith("/") || (a.pathname += "/"), this.base = a;
      return;
    }
    const t = import.meta.url;
    this.base = new URL("../", t);
  }
  authURL(e) {
    return new URL(`auth/${e}`, this.base);
  }
  methodsURL() {
    const e = "__TURNA_METHODS_PATH__";
    return e.startsWith("__TURNA_") ? this.authURL("methods") : new URL(e, window.location.origin);
  }
  enrollmentURL() {
    return this.authURL("passkey/enrollment");
  }
  /**
   * Fetch the login method manifest. Render one control per link; `name`
   * is a display label and is not guaranteed to be unique.
   */
  async methods() {
    const t = await (await g(this.methodsURL())).json();
    return t?.payload ?? t;
  }
  /** Password sign-in. Resolves when the session cookie is set. */
  async password(e, t) {
    try {
      await i(e.url, {
        ...t.extra,
        username: t.username,
        password: t.password,
        ...t.totp ? { totp: t.totp } : {},
        remember_me: t.rememberMe ?? !1
      });
    } catch (a) {
      throw c(a);
    }
  }
  /**
   * Passkey (WebAuthn) sign-in: begin request, browser ceremony, finish
   * request. Without `username` the discoverable flow lets the browser
   * offer every resident passkey for this site — no account name typed.
   * Resolves when the session cookie is set.
   */
  async passkey(e, t) {
    if (!h())
      throw new o("Passkeys are not supported in this browser", {
        code: "passkey_unsupported"
      });
    const a = t?.rememberMe ?? !1;
    try {
      const n = await i(
        e.url,
        {
          ...t?.username ? { username: t.username } : {},
          remember_me: a
        }
      ), s = await x(n.options);
      if (!s)
        throw new o("Passkey ceremony was cancelled", { code: "passkey_cancelled" });
      await i(e.url, {
        session_id: n.session_id,
        assertion: s,
        remember_me: a
      });
    } catch (n) {
      throw c(n);
    }
  }
  /** Return Auth's post-login enrollment decision, honoring this browser's
   * optional snooze marker. A policy/storage failure never changes session
   * validity; callers may simply finish the successful login. */
  async passkeyEnrollmentStatus() {
    if (!h()) return { prompt: !1 };
    const t = await (await g(this.enrollmentURL())).json(), a = t?.payload ?? t;
    if (!a.prompt || !a.prompt_id) return a;
    try {
      const n = Number(localStorage.getItem(U + a.prompt_id));
      if (Number.isFinite(n) && n > Date.now())
        return { ...a, prompt: !1 };
    } catch {
    }
    return a;
  }
  /** Suppress this optional prompt for the duration selected by Auth. */
  snoozePasskeyEnrollment(e) {
    if (e.prompt_id)
      try {
        const t = Math.max(0, e.snooze_seconds ?? 0) * 1e3;
        localStorage.setItem(U + e.prompt_id, String(Date.now() + t));
      } catch {
      }
  }
  /** Register a passkey for the authenticated session. The login middleware
   * derives the target user from the validated token; no user id is sent. */
  async enrollPasskey(e) {
    if (!h())
      throw new o("Passkeys are not supported in this browser", {
        code: "passkey_unsupported"
      });
    try {
      const t = await i(this.enrollmentURL(), {}), a = t?.payload ?? t, n = await I(a.options);
      await i(this.enrollmentURL(), {
        session_id: a.session_id,
        name: e?.name?.trim() ?? "",
        credential: n
      });
    } catch (t) {
      throw c(t);
    }
  }
  /**
   * OAuth2 authorization-code sign-in through a popup window. Resolves
   * when the callback marks the login as complete, rejects when the popup
   * is blocked or `signal` aborts.
   *
   * A `turna:login:success` message from the exact popup triggers an
   * `auth_verify_<flow>` cookie check. Polling the same cookie keeps the
   * flow working when an upstream provider's COOP policy severs the
   * `window.opener` handle.
   *
   * The cookie is scoped to a per-call flow id: the popup may itself be a
   * login page that opens further popups, and a shared marker would let
   * such an inner sign-in resolve this call early, closing the popup while
   * it is still redirecting.
   */
  code(e, t) {
    const a = H(), n = `${O}_${a}`, s = new URL(e.url, window.location.origin);
    t?.rememberMe && s.searchParams.set("remember_me", "true"), s.searchParams.set(C, "1"), s.searchParams.set(N, a);
    const u = window.open(
      s.toString(),
      t?.target ?? "_blank",
      t?.features ?? W()
    );
    return u ? new Promise((p, A) => {
      let m;
      const y = () => {
        m && clearInterval(m), window.removeEventListener("message", b), t?.signal?.removeEventListener("abort", R);
      }, _ = () => {
        if (j(n) !== "true") return !1;
        y(), v(n), u.close();
        try {
          window.focus();
        } catch {
        }
        return p(), !0;
      }, b = (f) => {
        f.origin !== window.location.origin || f.source !== u || f.data !== k || _();
      }, R = () => {
        y(), v(n), u.close(), A(new o("Sign-in was aborted"));
      };
      window.addEventListener("message", b), t?.signal?.addEventListener("abort", R);
      let P = 0;
      m = setInterval(() => {
        _() || u.closed && (P += 1, P === 10 && t?.onPopupClosed?.());
      }, 500);
    }) : Promise.reject(
      new o("The sign-in window was blocked. Allow pop-ups and try again.", {
        code: "popup_blocked"
      })
    );
  }
  /** Self-registration through the provider's `signup_url`. */
  async signup(e, t) {
    if (!e.signup_url)
      throw new o("Provider does not support signup");
    try {
      const n = (await i(e.signup_url, {
        name: t.name,
        email: t.email,
        password: t.password,
        redirect_uri: t.redirectUri ?? S("verify", t.lang),
        ...t.lang ? { lang: t.lang } : {}
      }))?.payload ?? {};
      return {
        message: n.message ?? "Account request accepted",
        verificationRequired: !!n.verification_required
      };
    } catch (a) {
      throw c(a);
    }
  }
  /** Confirm an emailed signup verification code. */
  async signupVerify(e, t) {
    if (!e.signup_verify_url)
      throw new o("Provider does not support signup verification");
    try {
      return (await i(e.signup_verify_url, { code: t }))?.payload?.message ?? "Email verified";
    } catch (a) {
      throw c(a);
    }
  }
  /** Request a forgot-password mail through `password_reset_url`. */
  async resetRequest(e, t) {
    if (!e.password_reset_url)
      throw new o("Provider does not support password reset");
    try {
      return (await i(e.password_reset_url, {
        email: t.email,
        redirect_uri: t.redirectUri ?? S("reset", t.lang),
        ...t.lang ? { lang: t.lang } : {}
      }))?.payload?.message ?? "Check your email";
    } catch (a) {
      throw c(a);
    }
  }
  /** Set a new password with an emailed reset code. */
  async resetConfirm(e, t, a) {
    if (!e.password_reset_confirm_url)
      throw new o("Provider does not support password reset");
    try {
      return (await i(e.password_reset_confirm_url, { code: t, password: a }))?.payload?.message ?? "Password updated";
    } catch (n) {
      throw c(n);
    }
  }
  /**
   * Complete a successful sign-in: reload the page when it is part of
   * Turna's own authorization-code flow (so the middleware can return the
   * pending code), follow a safe `redirect_path`, or — for a login page
   * opened as a popup with nothing left to follow — relay completion to
   * its same-origin opener and close.
   */
  finish() {
    if (J()) {
      window.location.replace(window.location.href);
      return;
    }
    const e = E();
    if (e) {
      window.location.assign(e);
      return;
    }
    F() || window.location.assign("/");
  }
}
const X = (r) => new K(r);
export {
  o as LoginError,
  K as TurnaLogin,
  X as createLogin,
  B as flowFromURL,
  z as getRedirectPath,
  J as isResponseTypeCode,
  h as isWebAuthnSupported
};
