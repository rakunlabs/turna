import en from "../../locales/en.json";
import { HttpError, messageOf } from "./session.svelte";
import { route } from "./route.svelte";

export type TextKey = keyof typeof en;
type Texts = Record<string, string>;

// English is part of the bundle, the other languages load on demand.
const locales = import.meta.glob<Texts>(["../../locales/*.json", "!../../locales/en.json"], {
  import: "default",
});

const fileOf = (code: string) => `../../locales/${code}.json`;

export const uiLanguages = [
  "en",
  ...Object.keys(locales).map((path) => path.replace(/^.*\/|\.json$/g, "")),
];

/** Closest language of the page: exact, same script (zh-HK → zh-TW), same language. */
export function matchLanguage(tag: string): string | undefined {
  const exact = uiLanguages.find((code) => code.toLowerCase() === tag.toLowerCase());
  if (exact) return exact;

  try {
    const wanted = new Intl.Locale(tag).maximize();
    const related = uiLanguages
      .map((code) => ({ code, locale: new Intl.Locale(code).maximize() }))
      .filter(({ locale }) => locale.language === wanted.language);

    return (related.find(({ locale }) => locale.script === wanted.script) ?? related[0])?.code;
  } catch {
    return undefined;
  }
}

/** The account wins, then the choice on the sign-in page, then the browser. */
export function pickLanguage(account: string) {
  let signIn = "";
  try {
    signIn = localStorage.getItem("login-lang") ?? "";
  } catch {
    // storage unavailable
  }

  for (const tag of [account, signIn, ...navigator.languages]) {
    const code = tag && matchLanguage(tag);
    if (code) return code;
  }

  return "en";
}

/**
 * Only the self-service pages are translated. The operator pages stay in
 * English, together with the shared controls shown on them, so that one page
 * never mixes two languages.
 */
class I18n {
  #code = $state("en");
  #texts = $state.raw<Texts>(en);
  #seq = 0;

  translated = $derived(route.isSelfService(route.tab));
  language = $derived(this.translated ? this.#code : "en");
  texts = $derived(this.translated ? this.#texts : (en as Texts));

  /** `account` is the stored locale of the user, empty when there is none. */
  async use(account: string) {
    const seq = ++this.#seq;
    const code = pickLanguage(account);
    let texts: Texts = {};
    try {
      texts = (await locales[fileOf(code)]?.()) ?? {};
    } catch (err) {
      // the page in English beats no page
      console.error(err);
    }

    if (seq !== this.#seq) return;
    this.#code = code;
    this.#texts = { ...en, ...texts };
  }
}

export const i18n = new I18n();

export function t(key: TextKey, vars: Record<string, string | number> = {}) {
  return i18n.texts[key].replace(/\{(\w+)\}/g, (match, name) =>
    name in vars ? String(vars[name]) : match,
  );
}

/** The text around `{value}`, for a value with its own markup. */
export function around(key: TextKey): [string, string] {
  const [before, after = ""] = i18n.texts[key].split("{value}");
  return [before, after];
}

export function duration(value: number, unit: "hour" | "day") {
  return new Intl.NumberFormat(i18n.language, { style: "unit", unit, unitDisplay: "long" }).format(value);
}

/** Known failures in the language of the page, others as the server sent them. */
export function errorOf(err: unknown, fallback?: string) {
  if (i18n.language === "en") return messageOf(err, fallback);

  const message = messageOf(err, fallback);
  if (err instanceof HttpError && err.status === 429) return t("error_too_many");
  if (message.includes("current password not match")) return t("error_current_password");
  if (message.includes("totp code invalid")) return t("error_totp");
  if ((err instanceof Error && err.name === "NotAllowedError") || message === "registration was cancelled") {
    return t("error_cancelled");
  }

  return message;
}

/** Work for `session.run` whose failure is reported in the page language. */
export function localized(work: () => Promise<void>) {
  return async () => {
    try {
      await work();
    } catch (err) {
      throw new Error(errorOf(err));
    }
  };
}
