var $ = Object.defineProperty;
var M = (r, e, t) => e in r ? $(r, e, { enumerable: !0, configurable: !0, writable: !0, value: t }) : r[e] = t;
var l = (r, e, t) => M(r, typeof e != "symbol" ? e + "" : e, t);
function d(r) {
  const e = r instanceof Uint8Array ? r : new Uint8Array(r);
  let t = "";
  for (let n = 0; n < e.length; n++) t += String.fromCharCode(e[n]);
  return btoa(t).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
function w(r) {
  const e = r.replace(/-/g, "+").replace(/_/g, "/").padEnd(r.length + (4 - r.length % 4) % 4, "="), t = atob(e), n = new ArrayBuffer(t.length), a = new Uint8Array(n);
  for (let o = 0; o < t.length; o++) a[o] = t.charCodeAt(o);
  return a;
}
function h() {
  return typeof window < "u" && typeof window.PublicKeyCredential < "u";
}
async function T(r) {
  if (!h()) throw new Error("webauthn not supported");
  const e = {
    challenge: w(r.challenge),
    timeout: r.timeout,
    rpId: r.rpId,
    allowCredentials: (r.allowCredentials ?? []).map((a) => ({
      type: a.type,
      id: w(a.id),
      transports: a.transports
    })),
    userVerification: r.userVerification
  }, t = await navigator.credentials.get({ publicKey: e });
  if (!t) return null;
  const n = t.response;
  return {
    id: t.id,
    rawId: d(t.rawId),
    type: "public-key",
    response: {
      clientDataJSON: d(n.clientDataJSON),
      authenticatorData: d(n.authenticatorData),
      signature: d(n.signature),
      userHandle: n.userHandle ? d(n.userHandle) : void 0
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
    excludeCredentials: (r.excludeCredentials ?? []).map((a) => ({
      type: a.type,
      id: w(a.id),
      transports: a.transports
    })),
    authenticatorSelection: r.authenticatorSelection,
    attestation: r.attestation
  }, t = await navigator.credentials.create({ publicKey: e });
  if (!t) throw new Error("registration was cancelled");
  const n = t.response;
  return {
    id: t.id,
    rawId: d(t.rawId),
    type: "public-key",
    response: {
      clientDataJSON: d(n.clientDataJSON),
      attestationObject: d(n.attestationObject),
      transports: typeof n.getTransports == "function" ? n.getTransports() : void 0
    },
    authenticatorAttachment: t.authenticatorAttachment
  };
}
class s extends Error {
  constructor(t, n) {
    super(t);
    /** HTTP status when the failure came from a response. */
    l(this, "status");
    /** True for wrong username/password/secret style failures. */
    l(this, "credentials");
    /** True when the account needs a second factor; retry with `totp`. */
    l(this, "mfaRequired");
    this.name = "LoginError", this.status = n?.status, this.credentials = n?.credentials ?? !1, this.mfaRequired = n?.mfaRequired ?? !1;
  }
}
const N = ["password not match", "user not found", "secret not match"], L = "Invalid username or password", C = "turna:login:success", E = "turna_popup", O = "turna_flow", D = "auth_verify", U = "turna:passkey-enrollment:", q = async (r) => {
  let e, t;
  try {
    const n = await r.json();
    n && typeof n == "object" ? (e = n.message ?? n.error_description ?? n.error, t = n.error) : typeof n == "string" && (e = n);
  } catch {
  }
  if (typeof e == "string" && e.trim().startsWith("{"))
    try {
      const n = JSON.parse(e);
      e = n.error_description ?? n.message ?? n.error ?? e;
    } catch {
    }
  return t === "mfa_required" ? new s("Enter the code from your authenticator app", {
    status: r.status,
    mfaRequired: !0
  }) : typeof e == "string" && e ? N.includes(e.toLowerCase()) ? new s(L, { status: r.status, credentials: !0 }) : new s(e, { status: r.status }) : r.status === 401 ? new s(L, { status: 401, credentials: !0 }) : new s(`Request failed with status ${r.status}`, {
    status: r.status
  });
}, c = (r) => r instanceof s ? r : r instanceof Error ? r.name === "NotAllowedError" ? new s("Passkey was cancelled or timed out") : r.name === "SecurityError" ? new s(
  "This browser cannot use this site's passkeys here. Update the browser, or sign in another way."
) : new s(r.message) : new s(String(r)), g = async (r, e) => {
  let t;
  try {
    t = await fetch(r, { credentials: "same-origin", ...e });
  } catch (n) {
    throw c(n);
  }
  if (!t.ok)
    throw await q(t);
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
}, x = (r) => {
  for (const e of document.cookie.split("; ")) {
    const t = e.indexOf("=");
    if (t > 0 && e.slice(0, t) === r)
      return decodeURIComponent(e.slice(t + 1));
  }
}, S = (r) => {
  document.cookie = `${r}=; Max-Age=0; path=/; SameSite=Lax`;
}, j = () => {
  const t = window.outerWidth || screen.width, n = window.outerHeight || screen.height, a = window.screenX ?? 0, o = window.screenY ?? 0, u = Math.max(0, Math.round(a + (t - 520) / 2)), p = Math.max(0, Math.round(o + (n - 720) / 2));
  return `popup=yes,width=520,height=720,left=${u},top=${p}`;
}, W = () => {
  const r = new Uint8Array(16);
  if (globalThis.crypto?.getRandomValues)
    globalThis.crypto.getRandomValues(r);
  else
    for (let e = 0; e < r.length; e += 1) r[e] = Math.floor(Math.random() * 256);
  return Array.from(r, (e) => e.toString(16).padStart(2, "0")).join("");
}, v = (r) => `${window.location.origin}${window.location.pathname}?flow=${r}`, H = () => new URLSearchParams(window.location.search).get("response_type") === "code", A = () => {
  const r = new URLSearchParams(window.location.search).get("redirect_path");
  if (r?.startsWith("/") && !r.startsWith("//"))
    try {
      const e = new URL(r, window.location.origin), t = e.pathname.replace(/\/+$/, "") || "/", n = window.location.pathname.replace(/\/+$/, "") || "/";
      if (e.origin === window.location.origin && t !== n)
        return `${e.pathname}${e.search}${e.hash}`;
    } catch {
    }
}, V = () => A() ?? "/", z = () => {
  const r = new URLSearchParams(window.location.search), e = r.get("flow");
  return e !== "verify" && e !== "reset" ? null : { flow: e, code: r.get("code") ?? "" };
}, J = () => {
  if (new URLSearchParams(window.location.search).get(E) !== "1") return !1;
  const r = window.opener;
  if (!r || r.closed) return !1;
  try {
    if (r.location.origin !== window.location.origin) return !1;
  } catch {
    return !1;
  }
  return r.postMessage(C, window.location.origin), r.focus(), window.close(), !0;
};
class F {
  constructor(e) {
    l(this, "base");
    if (e?.base) {
      const n = new URL(e.base, window.location.origin);
      n.pathname.endsWith("/") || (n.pathname += "/"), this.base = n;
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
    } catch (n) {
      throw c(n);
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
      throw new s("Passkeys are not supported in this browser");
    const n = t?.rememberMe ?? !1;
    try {
      const a = await i(
        e.url,
        {
          ...t?.username ? { username: t.username } : {},
          remember_me: n
        }
      ), o = await T(a.options);
      if (!o)
        throw new s("Passkey ceremony was cancelled");
      await i(e.url, {
        session_id: a.session_id,
        assertion: o,
        remember_me: n
      });
    } catch (a) {
      throw c(a);
    }
  }
  /** Return Auth's post-login enrollment decision, honoring this browser's
   * optional snooze marker. A policy/storage failure never changes session
   * validity; callers may simply finish the successful login. */
  async passkeyEnrollmentStatus() {
    if (!h()) return { prompt: !1 };
    const t = await (await g(this.enrollmentURL())).json(), n = t?.payload ?? t;
    if (!n.prompt || !n.prompt_id) return n;
    try {
      const a = Number(localStorage.getItem(U + n.prompt_id));
      if (Number.isFinite(a) && a > Date.now())
        return { ...n, prompt: !1 };
    } catch {
    }
    return n;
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
      throw new s("Passkeys are not supported in this browser");
    try {
      const t = await i(this.enrollmentURL(), {}), n = t?.payload ?? t, a = await I(n.options);
      await i(this.enrollmentURL(), {
        session_id: n.session_id,
        name: e?.name?.trim() ?? "",
        credential: a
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
    const n = W(), a = `${D}_${n}`, o = new URL(e.url, window.location.origin);
    t?.rememberMe && o.searchParams.set("remember_me", "true"), o.searchParams.set(E, "1"), o.searchParams.set(O, n);
    const u = window.open(
      o.toString(),
      t?.target ?? "_blank",
      t?.features ?? j()
    );
    return u ? new Promise((p, k) => {
      let m;
      const y = () => {
        m && clearInterval(m), window.removeEventListener("message", _), t?.signal?.removeEventListener("abort", R);
      }, b = () => {
        if (x(a) !== "true") return !1;
        y(), S(a), u.close();
        try {
          window.focus();
        } catch {
        }
        return p(), !0;
      }, _ = (f) => {
        f.origin !== window.location.origin || f.source !== u || f.data !== C || b();
      }, R = () => {
        y(), S(a), u.close(), k(new s("Sign-in was aborted"));
      };
      window.addEventListener("message", _), t?.signal?.addEventListener("abort", R);
      let P = 0;
      m = setInterval(() => {
        b() || u.closed && (P += 1, P === 10 && t?.onPopupClosed?.());
      }, 500);
    }) : Promise.reject(
      new s("The sign-in window was blocked. Allow pop-ups and try again.")
    );
  }
  /** Self-registration through the provider's `signup_url`. */
  async signup(e, t) {
    if (!e.signup_url)
      throw new s("Provider does not support signup");
    try {
      const a = (await i(e.signup_url, {
        name: t.name,
        email: t.email,
        password: t.password,
        redirect_uri: t.redirectUri ?? v("verify")
      }))?.payload ?? {};
      return {
        message: a.message ?? "Account request accepted",
        verificationRequired: !!a.verification_required
      };
    } catch (n) {
      throw c(n);
    }
  }
  /** Confirm an emailed signup verification code. */
  async signupVerify(e, t) {
    if (!e.signup_verify_url)
      throw new s("Provider does not support signup verification");
    try {
      return (await i(e.signup_verify_url, { code: t }))?.payload?.message ?? "Email verified";
    } catch (n) {
      throw c(n);
    }
  }
  /** Request a forgot-password mail through `password_reset_url`. */
  async resetRequest(e, t) {
    if (!e.password_reset_url)
      throw new s("Provider does not support password reset");
    try {
      return (await i(e.password_reset_url, {
        email: t.email,
        redirect_uri: t.redirectUri ?? v("reset")
      }))?.payload?.message ?? "Check your email";
    } catch (n) {
      throw c(n);
    }
  }
  /** Set a new password with an emailed reset code. */
  async resetConfirm(e, t, n) {
    if (!e.password_reset_confirm_url)
      throw new s("Provider does not support password reset");
    try {
      return (await i(e.password_reset_confirm_url, { code: t, password: n }))?.payload?.message ?? "Password updated";
    } catch (a) {
      throw c(a);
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
    if (H()) {
      window.location.replace(window.location.href);
      return;
    }
    const e = A();
    if (e) {
      window.location.assign(e);
      return;
    }
    J() || window.location.assign("/");
  }
}
const B = (r) => new F(r);
export {
  s as LoginError,
  F as TurnaLogin,
  B as createLogin,
  z as flowFromURL,
  V as getRedirectPath,
  H as isResponseTypeCode,
  h as isWebAuthnSupported
};
